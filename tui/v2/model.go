// Copyright 2023-2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: Apache-2.0

package v2

import (
	"fmt"
	"strings"
	"unicode/utf8"
	"weak"

	"charm.land/bubbles/v2/table"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/pb33f/doctor/changerator"
	"github.com/pb33f/doctor/changerator/renderer"
	v3 "github.com/pb33f/doctor/model/high/v3"
	"github.com/pb33f/doctor/terminal"
	whatChangedModel "github.com/pb33f/libopenapi/what-changed/model"
	"github.com/pb33f/openapi-changes/internal/changecounts"
	"github.com/pb33f/openapi-changes/model"
)

// PanelFocus tracks which panel currently has focus.
type PanelFocus int

const (
	FocusCommitTable PanelFocus = iota
	FocusTree
	FocusDiff
	FocusCodeModal
	FocusReportModal
)

// ConsoleModel is the top-level Bubbletea model for the console command.
type ConsoleModel struct {
	// Bubbles components
	commitTable  table.Model
	diffViewport viewport.Model

	// Custom tree
	tree treeModel

	// Code modal — key handlers and rendering both go through codeModal.vp
	// to avoid the value-copy divergence that would occur with a separate viewport field.
	codeModal codeModal

	// Report modal — glamour-rendered markdown report overlay
	reportModal     reportModal
	showReportModal bool

	// Data
	commits     []*model.Commit
	cache       *commitCache
	counts      map[string]commitCounts
	breakingCfg *whatChangedModel.BreakingRulesConfig
	runFn       RunChangeratorFn

	// UI state
	focus          PanelFocus
	prevFocus      PanelFocus // saved before opening code modal
	width          int
	height         int
	showDiff       bool
	pendingDiff    bool // diff content needs rendering once layout is ready
	showCodeModal  bool
	activeChange   *whatChangedModel.Change
	singleCommit   bool
	highlightedIdx int
	activeIdx      int
	emptyState     string

	// Diff panel summary header (rendered above viewport)
	diffSummary  string // pre-rendered diff summary for right panel fixed header
	diffSummaryH int    // line count of summary

	// Active commit hash — lines accessed via cache
	activeHash string

	// Styles
	styles  consoleStyles
	palette terminal.Palette
}

// commitCounts survives graph eviction without retaining a comparison report.
type commitCounts struct {
	total, breaking int
	owner           weak.Pointer[model.Commit]
	source          weak.Pointer[whatChangedModel.DocumentChanges]
}

func rememberCounts(cache map[string]commitCounts, c *model.Commit, n commitCounts) {
	if cache == nil || c.Hash == "" {
		return
	}
	n.owner = weak.Make(c)
	n.source = weak.Make(c.Changes)
	cache[c.Hash] = n
}

func countsForRow(cache map[string]commitCounts, c *model.Commit) (commitCounts, bool) {
	if n, ok := cache[c.Hash]; ok && c.Hash != "" && n.owner.Value() == c && (c.Changes == nil || n.source.Value() == c.Changes) {
		return n, true
	}
	if c.Changes == nil {
		return commitCounts{}, false
	}
	n := distinctCommitCounts(changecounts.Deduplicate(c.Changes.GetAllChanges()))
	rememberCounts(cache, c, n)
	return n, true
}

// Comparison is one changerator run with the sources its code views navigate.
type Comparison struct {
	Changerator                      *changerator.Changerator
	Root                             *v3.Node
	OriginalSources, ModifiedSources *model.SchemaSources
	Release                          func()
}

// RunChangeratorFn is the function signature for running the changerator.
// This is injected from the cmd package to avoid import cycles.
// A nil Comparison means the commit has no changes to show.
type RunChangeratorFn func(commit *model.Commit, breakingConfig *whatChangedModel.BreakingRulesConfig) (*Comparison, error)

// NewConsoleModel creates a new ConsoleModel and runs the changerator on the first commit.
func NewConsoleModel(commits []*model.Commit, breakingConfig *whatChangedModel.BreakingRulesConfig, themeArg any, _ string, runFn RunChangeratorFn) ConsoleModel {
	theme := terminal.ThemeDark
	switch v := themeArg.(type) {
	case terminal.ThemeName:
		theme = terminal.NormalizeThemeName(v)
	case bool:
		if v {
			theme = terminal.ThemeLight
		}
	}
	palette := terminal.PaletteForTheme(theme)
	styles := newConsoleStylesForPalette(palette)

	m := ConsoleModel{
		commits:     commits,
		cache:       newCommitCache(3),
		counts:      make(map[string]commitCounts),
		breakingCfg: breakingConfig,
		runFn:       runFn,
		styles:      styles,
		palette:     palette,
	}

	// Single commit mode
	if len(commits) <= 1 {
		m.singleCommit = true
	}
	m.focus = FocusTree

	// Build commit table (default width, resized on first WindowSizeMsg)
	m.commitTable = buildCommitTable(commits, 120, 0, styles, m.counts)

	// Initialize tree with placeholder height (will be recalculated on WindowSizeMsg)
	m.tree = newTreeModel(nil, 20)

	// Initialize diff viewport
	m.diffViewport = viewport.New(viewport.WithWidth(80), viewport.WithHeight(10))

	// Load first commit synchronously
	if len(commits) > 0 {
		m.activeIdx = 0
		m.highlightedIdx = 0
		m.activeHash = commits[0].Hash
		m.loadActiveCommit()
	} else {
		m.emptyState = "No commits to display"
	}

	return m
}

// Init implements tea.Model.
func (m ConsoleModel) Init() tea.Cmd {
	return nil
}

// Update implements tea.Model.
func (m ConsoleModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.recalculateLayout()
		return m, nil

	case tea.KeyPressMsg:
		if m.showReportModal {
			return m.handleReportModalKeys(msg)
		}
		if m.showCodeModal {
			return m.handleCodeModalKeys(msg)
		}
		switch m.focus {
		case FocusCommitTable:
			return m.handleCommitTableKeys(msg)
		case FocusTree:
			return m.handleTreeKeys(msg)
		case FocusDiff:
			return m.handleDiffKeys(msg)
		}
	}
	return m, nil
}

// View implements tea.Model.
func (m ConsoleModel) View() tea.View {
	v := tea.View{AltScreen: true}

	if m.width == 0 || m.height == 0 {
		v.Content = "Initializing..."
		return v
	}

	baseView := m.renderBaseView()

	if m.showReportModal {
		x, y := m.overlayPosition(m.reportModal.width, m.reportModal.height)
		v.Content = renderOverlay(baseView, m.reportModal.View(m.styles), x, y)
	} else if m.showCodeModal {
		x, y := m.overlayPosition(m.codeModal.width, m.codeModal.height)
		v.Content = renderOverlay(baseView, m.codeModal.View(m.styles), x, y)
	} else {
		v.Content = baseView
	}

	return v
}

// renderBaseView renders the main UI (commit table + tree + diff + nav bar).
func (m ConsoleModel) renderBaseView() string {
	var sb strings.Builder
	sb.Grow(m.width * m.height)

	// Commit table (unless single commit mode)
	if !m.singleCommit {
		tableH := m.tableHeight()
		panelStyle := m.panelBorder(FocusCommitTable)
		tableView := m.commitTable.View()
		sb.WriteString(panelStyle.Width(m.width).Height(tableH).Render(tableView))
		sb.WriteByte('\n')
	}

	// Tree + Diff side by side
	treeW, diffW := m.splitWidths()
	bottomH := m.bottomHeight()

	treePanelStyle := m.panelBorder(FocusTree)
	treeShowCursor := m.focus == FocusTree || m.focus == FocusDiff || m.showDiff
	treeContent := m.tree.View(treeW-2, treeShowCursor, m.styles)
	if m.emptyState != "" {
		treeContent = m.styles.grey.Render("  " + m.emptyState)
	}
	leftPanel := treePanelStyle.Width(treeW).Height(bottomH).Render(treeContent)

	diffPanelStyle := m.panelBorder(FocusDiff)
	var diffContent string
	if m.showDiff {
		var sb2 strings.Builder
		if m.diffSummary != "" {
			sb2.WriteString(m.diffSummary)
			sb2.WriteString(m.styles.grey.Render(strings.Repeat("─", diffW-2)))
			sb2.WriteByte('\n')
		}
		sb2.WriteString(m.diffViewport.View())
		diffContent = sb2.String()
	} else {
		diffContent = m.styles.grey.Render("  Select a change to view diff")
	}
	rightPanel := diffPanelStyle.Width(diffW).Height(bottomH).Render(diffContent)

	sb.WriteString(lipgloss.JoinHorizontal(lipgloss.Top, leftPanel, rightPanel))
	sb.WriteByte('\n')

	// Navigation bar
	sb.WriteString(m.styles.renderSeparator(m.width))
	sb.WriteByte('\n')
	sb.WriteString(m.renderNavBar())

	return sb.String()
}

// overlayPosition returns the X, Y position for a modal overlay,
// positioned on the right side with padding (matching vacuum's layout).
func (m ConsoleModel) overlayPosition(modalW, modalH int) (int, int) {
	x := m.width - modalW - modalRightPadding
	y := (m.height - modalH) / 2

	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	return x, y
}

func renderOverlay(baseView, modalView string, x, y int) string {
	base := lipgloss.NewLayer(baseView)
	overlay := lipgloss.NewLayer(modalView).X(x).Y(y).Z(1)
	return lipgloss.NewCompositor(base, overlay).Render()
}

// modalDimensions computes shared modal dimensions from terminal size.
func modalDimensions(termWidth, termHeight int) (modalW, modalH, contentW int) {
	modalW = termWidth - modalWidthReduction
	modalH = termHeight - modalHeightMargin
	if modalW < 30 {
		modalW = 30
	}
	if modalH < 10 {
		modalH = 10
	}
	contentW = modalW - 4 // border(2) + padding(2)
	return
}

// recalculateLayout updates all component dimensions based on terminal size.
// Height functions return the total height (for lipgloss Height()).
// Internal components need the content height = total - 2 (border top + bottom).
func (m *ConsoleModel) recalculateLayout() {
	if !m.singleCommit {
		tableContent := m.tableHeight() - 2
		m.commitTable.SetHeight(tableContent - 1) // -1 more for header row
		resizeCommitTable(&m.commitTable, m.commits, m.highlightedIdx, m.width, m.styles, m.counts)
	}

	bottomH := m.bottomHeight()
	m.tree.setHeight(bottomH - 2)

	_, diffW := m.splitWidths()
	vpH := bottomH - 2
	if m.diffSummaryH > 0 {
		vpH -= m.diffSummaryH + 1 // +1 for separator line
	}
	if vpH < 3 {
		vpH = 3
	}
	m.diffViewport.SetHeight(vpH)
	m.diffViewport.SetWidth(diffW - 2)

	// Render diff content that was deferred before layout was ready.
	if m.pendingDiff {
		m.pendingDiff = false
		m.updateDiffContent()
	}

	// Rebuild code modal if open (without touching focus state).
	if m.showCodeModal {
		m.rebuildCodeModal()
	}
}

// Layout: all height functions return the value passed to lipgloss Height(),
// which is the TOTAL height including top+bottom border (2 lines).
// Content area inside is Height() - 2.
const navBarHeight = 2 // separator + controls

func (m ConsoleModel) tableHeight() int {
	if m.singleCommit {
		return 0
	}
	// Fixed: content = header + rows + padding, plus 2 for border.
	h := len(m.commits) + 4 + 2
	if h < 10 {
		h = 10
	}
	if h > 18 {
		h = 18
	}
	return h
}

func (m ConsoleModel) bottomHeight() int {
	h := m.height - navBarHeight - m.tableHeight()
	if h < 10 {
		h = 10
	}
	return h
}

func (m ConsoleModel) splitWidths() (treeW, diffW int) {
	treeW = m.width / 2
	diffW = m.width - treeW // handles odd widths
	return
}

func (m ConsoleModel) panelBorder(panel PanelFocus) lipgloss.Style {
	if panel == m.focus {
		return m.styles.activePanel
	}
	return m.styles.inactivePanel
}

func (m ConsoleModel) renderNavBar() string {
	s := m.styles
	type hint struct{ key, label string }
	items := []hint{
		{"↑↓", "navigate"}, {"enter", "view"}, {"r", "report"},
		{"esc", "back"}, {"tab", "switch"}, {"q", "quit"},
	}

	var sb strings.Builder
	sb.WriteByte(' ')

	if len(m.commits) > 0 {
		sb.WriteString(s.nav.Render(fmt.Sprintf("%d/%d", m.activeIdx+1, len(m.commits))))
		sb.WriteString("  ")
	}

	for i, item := range items {
		if i > 0 {
			sb.WriteString("  ")
		}
		sb.WriteString(s.renderHotkey(item.key))
		sb.WriteString(s.renderLabel(item.label))
	}

	return sb.String()
}

// loadActiveCommit runs the changerator for the active commit and updates the tree.
func (m *ConsoleModel) loadActiveCommit() {
	if m.activeIdx < 0 || m.activeIdx >= len(m.commits) {
		m.emptyState = "No commit selected"
		return
	}

	commit := m.commits[m.activeIdx]

	// Check cache
	if entry := m.cache.get(commit.Hash); entry != nil {
		m.applyCache(entry)
		return
	}

	if m.runFn == nil {
		m.emptyState = "Changerator not configured"
		return
	}

	comparison, err := m.runFn(commit, m.breakingCfg)
	if err != nil {
		m.emptyState = fmt.Sprintf("Error: %s", err)
		m.tree = newTreeModel(nil, m.tree.height)
		m.showDiff = false
		m.diffSummary = ""
		m.diffSummaryH = 0
		return
	}
	if comparison == nil {
		m.emptyState = "No changes detected in this commit"
		if commit.Comparable() {
			rememberCounts(m.counts, commit, commitCounts{})
			m.refreshCommitRows()
		} else {
			m.emptyState = "No prior version to compare against"
		}
		m.tree = newTreeModel(nil, m.tree.height)
		m.showDiff = false
		m.diffSummary = ""
		m.diffSummaryH = 0
		return
	}
	ctr, root := comparison.Changerator, comparison.Root
	counts := distinctCommitCounts(ctr.DeduplicateChanges())
	rememberCounts(m.counts, commit, counts)
	m.refreshCommitRows()

	// Build node change tree
	ctr.BuildNodeChangeTree(root)
	stats := ctr.Calculatoratron()
	statsMap := make(map[*v3.Node]nodeStats)
	if root != nil {
		computeStats(root, statsMap)
	}

	// Cache the result
	entry := &cacheEntry{
		result: &changeratorResultV2{
			Changerator: ctr,
			RightRoot:   root,
			releaseFn:   comparison.Release,
		},
		treeRoot:        root,
		stats:           stats,
		nodeStatsCache:  statsMap,
		originalSources: comparison.OriginalSources,
		modifiedSources: comparison.ModifiedSources,
		newLines:        splitLines(commit.Data),
		oldLines:        splitLines(commit.OldData),
	}
	m.cache.put(commit.Hash, entry)
	m.applyCache(entry)
}

func (m *ConsoleModel) refreshCommitRows() {
	m.commitTable.SetRows(buildCommitRows(m.commits, m.highlightedIdx, m.styles, m.counts))
}

func (m *ConsoleModel) applyCache(entry *cacheEntry) {
	m.emptyState = ""
	m.tree = newTreeModel(entry.treeRoot, m.tree.height)
	// TODO: wire stats into renderNode for badge display on branch nodes.
	if entry.nodeStatsCache != nil {
		m.tree.statsCache = entry.nodeStatsCache
	} else {
		m.tree.statsCache = make(map[*v3.Node]nodeStats)
		if entry.treeRoot != nil {
			computeStats(entry.treeRoot, m.tree.statsCache)
		}
	}
	m.showDiff = false
	m.activeChange = nil
	m.diffSummary = ""
	m.diffSummaryH = 0
	// Auto-select first leaf change and render its diff.
	// syncDiffToTreeCursor is a no-op if tree has no leaves.
	m.syncDiffToTreeCursor()
}

// selectHighlightedCommit syncs activeIdx to the table cursor and loads the commit.
func (m *ConsoleModel) selectHighlightedCommit() {
	row := m.commitTable.Cursor()
	if row < 0 || row >= len(m.commits) {
		return
	}
	m.highlightedIdx = row
	m.refreshCommitRows()
	if row == m.activeIdx {
		return // already loaded
	}
	m.activeIdx = row
	m.activeHash = m.commits[row].Hash
	m.loadActiveCommit()
}

// syncDiffToTreeCursor updates the diff to show whichever change the tree cursor is on.
// If layout isn't ready yet (width == 0), it sets pendingDiff so recalculateLayout
// renders the content once dimensions are known.
func (m *ConsoleModel) syncDiffToTreeCursor() {
	entry := m.tree.selectedEntry()
	if entry == nil || entry.change == nil {
		return
	}
	m.activeChange = entry.change
	m.showDiff = true
	if m.width > 0 {
		m.updateDiffContent()
	} else {
		m.pendingDiff = true
	}
}

// updateDiffContent renders the diff for the active change into the diff viewport.
// When line info is available, it renders a summary header above a spec view
// centered on the highlight. Otherwise, falls back to renderDiff().
func (m *ConsoleModel) updateDiffContent() {
	if m.activeChange == nil {
		m.diffViewport.SetContent("")
		m.diffSummary = ""
		m.diffSummaryH = 0
		return
	}

	newLines, oldLines := m.cache.changeLines(m.activeHash, m.activeChange)
	lines, changeLn := resolveSpecAndLine(m.activeChange, newLines, oldLines)

	// Fallback: no spec lines or no line info — use renderDiff which includes its own header
	if len(lines) == 0 || changeLn == 0 {
		m.diffSummary = ""
		m.diffSummaryH = 0
		_, diffW := m.splitWidths()
		// Recalculate viewport height without summary
		bottomH := m.bottomHeight()
		vpH := bottomH - 2
		if vpH < 3 {
			vpH = 3
		}
		m.diffViewport.SetHeight(vpH)
		content := renderDiff(m.activeChange, newLines, oldLines, diffW-2, m.styles)
		m.diffViewport.SetContent(content)
		m.diffViewport.GotoTop()
		return
	}

	// Render summary header
	_, diffW := m.splitWidths()
	summary := renderDiffSummary(m.activeChange, diffW-2, m.styles)
	summaryH := strings.Count(summary, "\n")
	if summaryH > 0 {
		summaryH++ // +1 for separator
	}
	m.diffSummary = summary
	m.diffSummaryH = summaryH

	// Recalculate viewport height accounting for summary
	bottomH := m.bottomHeight()
	vpH := bottomH - 2
	if m.diffSummaryH > 0 {
		vpH -= m.diffSummaryH + 1
	}
	if vpH < 3 {
		vpH = 3
	}
	m.diffViewport.SetHeight(vpH)

	// Compute highlight range
	rangeStart, rangeEnd := computeBlockRangeForChange(lines, changeLn, m.activeChange)
	hl := highlightRange{start: rangeStart, end: rangeEnd}

	// Render spec lines
	contentW := diffW - 2
	content := renderSpecLines(lines, hl, m.activeChange.ChangeType, contentW, m.styles)
	m.diffViewport.SetContent(content)

	// Center viewport on highlight
	targetOffset := hl.start - vpH/2
	if targetOffset < 0 {
		targetOffset = 0
	}
	m.diffViewport.SetYOffset(targetOffset)
}

// openCodeModal opens the full-spec code modal for a change.
// For removals the relevant content is in the old spec; for additions/modifications
// it is in the new spec. The line number is chosen to match.
func (m *ConsoleModel) openCodeModal(ch *whatChangedModel.Change) {
	newLines, oldLines := m.cache.changeLines(m.activeHash, ch)
	lines, changeLn := resolveSpecAndLine(ch, newLines, oldLines)
	if len(lines) == 0 {
		return
	}

	rangeStart, rangeEnd := computeBlockRangeForChange(lines, changeLn, ch)
	hl := highlightRange{start: rangeStart, end: rangeEnd}
	m.codeModal = newCodeModal(lines, hl, ch, m.width, m.height, m.styles)
	m.showCodeModal = true
	m.prevFocus = m.focus
	m.focus = FocusCodeModal
}

// rebuildCodeModal rebuilds the code modal content and dimensions without
// touching focus state. Used during terminal resize to avoid overwriting
// prevFocus when the modal is already open.
func (m *ConsoleModel) rebuildCodeModal() {
	if m.activeChange == nil {
		return
	}
	newLines, oldLines := m.cache.changeLines(m.activeHash, m.activeChange)
	lines, changeLn := resolveSpecAndLine(m.activeChange, newLines, oldLines)
	if len(lines) == 0 {
		return
	}
	rangeStart, rangeEnd := computeBlockRangeForChange(lines, changeLn, m.activeChange)
	hl := highlightRange{start: rangeStart, end: rangeEnd}
	m.codeModal = newCodeModal(lines, hl, m.activeChange, m.width, m.height, m.styles)
}

// openReportModal opens the markdown report modal for the active commit.
func (m *ConsoleModel) openReportModal() {
	if m.showCodeModal {
		return
	}

	entry := m.cache.get(m.activeHash)
	if entry == nil {
		return
	}

	// Get or generate raw markdown
	if entry.markdown == "" {
		if entry.result == nil || entry.result.Changerator == nil {
			return
		}
		mdRenderer := renderer.NewMarkdownRenderer()
		md, err := entry.result.Changerator.GenerateReport(mdRenderer, renderer.OutputFormatMarkdown)
		if err != nil || md == "" {
			return
		}
		entry.markdown = md
	}

	modalW, modalH, contentW := modalDimensions(m.width, m.height)

	// Use cached rendered output if width hasn't changed
	rendered := entry.renderedMarkdown
	if rendered == "" || entry.renderedWidth != contentW {
		rendered = renderMarkdown(entry.markdown, contentW, m.palette)
		entry.renderedMarkdown = rendered
		entry.renderedWidth = contentW
	}

	commitMsg := ""
	if m.activeIdx >= 0 && m.activeIdx < len(m.commits) {
		commitMsg = m.commits[m.activeIdx].Message
	}

	m.reportModal = newReportModal(rendered, commitMsg, modalW, modalH, contentW, m.styles)
	m.showReportModal = true
	m.prevFocus = m.focus
	m.focus = FocusReportModal
}

const (
	dateColWidth     = 12
	hashColWidth     = 10
	changesColWidth  = 10
	breakingColWidth = 10
	colPadding       = 2 // cell padding per column (left + right)
	numColumns       = 5
)

// innerWidth returns the content width inside a border panel.
// In lipgloss v2, Width(n) is the total width including borders.
// A NormalBorder adds 1 char on each side, so the content area is n - 2.
// Use this for sizing content (table columns, tree lines) that goes inside a panel.
func innerWidth(termWidth int) int {
	return termWidth - 2
}

// buildCommitTable creates a bubbles table from the commit list.
// Message column fills all remaining width inside the border panel.
func buildCommitTable(commits []*model.Commit, termWidth int, highlightedIdx int, styles consoleStyles, counts map[string]commitCounts) table.Model {
	iw := innerWidth(termWidth)
	cols := commitColumns(iw)
	rows := buildCommitRows(commits, highlightedIdx, styles, counts)

	t := table.New(
		table.WithColumns(cols),
		table.WithRows(rows),
		table.WithHeight(5),
		table.WithFocused(true),
		table.WithWidth(iw),
		table.WithStyles(commitTableStyles(iw, styles)),
	)

	return t
}

// resizeCommitTable updates column widths and styles to fill the new terminal width.
func resizeCommitTable(t *table.Model, commits []*model.Commit, highlightedIdx int, termWidth int, styles consoleStyles, counts map[string]commitCounts) {
	iw := innerWidth(termWidth)
	t.SetColumns(commitColumns(iw))
	t.SetRows(buildCommitRows(commits, highlightedIdx, styles, counts))
	t.SetWidth(iw)
	t.SetStyles(commitTableStyles(iw, styles))
}

func commitColumns(iw int) []table.Column {
	msgWidth := iw - dateColWidth - hashColWidth - changesColWidth - breakingColWidth - (numColumns * colPadding)
	if msgWidth < 30 {
		msgWidth = 30
	}
	return []table.Column{
		{Title: "Date", Width: dateColWidth},
		{Title: "Hash", Width: hashColWidth},
		{Title: "Message", Width: msgWidth},
		{Title: centerColumnText("Changes", changesColWidth), Width: changesColWidth},
		{Title: centerColumnText("Breaking", breakingColWidth), Width: breakingColWidth},
	}
}

func buildCommitRows(commits []*model.Commit, highlightedIdx int, styles consoleStyles, counts map[string]commitCounts) []table.Row {
	rows := make([]table.Row, 0, len(commits))
	for i, c := range commits {
		date := c.CommitDate.Format("01/02/06")
		hash := c.Hash
		message := c.Message
		if len(hash) > 7 {
			hash = hash[:7]
		}
		changes := "-"
		breaking := "-"
		if count, ok := countsForRow(counts, c); ok {
			changes = fmt.Sprint(count.total)
			breaking = fmt.Sprint(count.breaking)
		}
		changes = centerColumnText(changes, changesColWidth)
		breaking = centerColumnText(breaking, breakingColWidth)
		if i != highlightedIdx {
			date = styles.detail.Render(date)
			hash = styles.detail.Render(hash)
			message = styles.detail.Render(message)
			changes = styles.detail.Render(changes)
			breaking = styles.detail.Render(breaking)
		}
		rows = append(rows, table.Row{date, hash, message, changes, breaking})
	}
	return rows
}

func centerColumnText(value string, width int) string {
	textWidth := utf8.RuneCountInString(value)
	if textWidth >= width {
		return value
	}
	leftPad := (width - textWidth) / 2
	rightPad := width - textWidth - leftPad
	return strings.Repeat(" ", leftPad) + value + strings.Repeat(" ", rightPad)
}

func commitTableStyles(iw int, styles consoleStyles) table.Styles {
	return table.Styles{
		Header: styles.helpKey.
			Bold(true).
			Padding(0, 1),
		Cell: lipgloss.NewStyle().
			Padding(0, 1),
		Selected: styles.selectedRow.Width(iw),
	}
}

func distinctCommitCounts(changes []*whatChangedModel.Change) commitCounts {
	counts := changecounts.FromChanges(changes)
	return commitCounts{total: counts.Total, breaking: counts.Breaking}
}
