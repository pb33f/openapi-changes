// Copyright 2023-2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"cmp"
	"sort"
	"strconv"
	"strings"
	"time"

	wcModel "github.com/pb33f/libopenapi/what-changed/model"
	"github.com/pb33f/openapi-changes/model"
)

func FlattenReport(report *model.Report) *model.FlatReport {
	return flattenReport(report, nil)
}

// FlattenReportWithParameterNames flattens a report and normalizes parameter paths
// using the name map from the changerator (keyed by full parameter JSONPath,
// e.g., "$.paths['/pets'].get.parameters[0]" → "petId").
func FlattenReportWithParameterNames(report *model.Report, parameterNames map[string]string) *model.FlatReport {
	return flattenReport(report, parameterNames)
}

func flattenReport(report *model.Report, parameterNames map[string]string) *model.FlatReport {
	flatReport := &model.FlatReport{}
	flatReport.Specification = report.Commit.Specification
	flatReport.Summary = report.Summary
	flatReport.DateGenerated = time.Now().Format(time.RFC3339)
	var changes []*model.HashedChange
	rpt := report.Commit.AllChanges()
	for _, change := range rpt.GetAllChanges() {
		rawPath := change.Path
		flattenedChange := cloneChange(change)
		if len(parameterNames) > 0 {
			flattenedChange.Path, rawPath = normalizeParameterPath(flattenedChange, parameterNames)
		}
		flattenedChange.OriginalObject = nil
		flattenedChange.NewObject = nil
		hashedChange := model.HashedChange{
			Change:  flattenedChange,
			RawPath: rawPathIfChanged(rawPath, flattenedChange.Path),
		}

		hashedChange.HashChange()

		changes = append(changes, &hashedChange)
	}
	sortFlatReportChanges(changes)
	flatReport.Changes = combineReportOccurrences(changes)

	// Copy the Commit information from the report to the flatReport and then delete the changes
	c := report.Commit
	flatReport.Commit = &model.Commit{Hash: c.Hash, Message: c.Message, Author: c.Author, AuthorEmail: c.AuthorEmail, CommitDate: c.CommitDate, Synthetic: c.Synthetic}

	return flatReport
}

// normalizeParameterPath replaces numeric parameter indices in a change's path
// with semantic names using the changerator's pre-resolved ParameterNames map.
// Returns (normalizedPath, rawPath).
func normalizeParameterPath(change *wcModel.Change, parameterNames map[string]string) (string, string) {
	if change == nil || change.Path == "" {
		return "", ""
	}

	prefix, idx, suffix, ok := splitParameterPath(change.Path)
	if !ok {
		return change.Path, change.Path
	}

	// Build the full parameter JSONPath that the changerator would have stored
	paramPath := prefix + "[" + strconv.Itoa(idx) + "]"
	name := parameterNames[paramPath]
	if name == "" {
		return change.Path, change.Path
	}

	normalizedPath := prefix + "['" + escapeJSONPathSingleQuote(name) + "']" + suffix
	return normalizedPath, change.Path
}

func splitParameterPath(path string) (string, int, string, bool) {
	if path == "" {
		return "", 0, "", false
	}
	idx := strings.LastIndex(path, "parameters[")
	if idx < 0 {
		return "", 0, "", false
	}
	indexEnd := strings.Index(path[idx:], "]")
	if indexEnd < 0 {
		return "", 0, "", false
	}
	indexEnd += idx
	index, err := strconv.Atoi(path[idx+len("parameters[") : indexEnd])
	if err != nil {
		return "", 0, "", false
	}
	return path[:idx] + "parameters", index, path[indexEnd+1:], true
}

func escapeJSONPathSingleQuote(value string) string {
	return strings.ReplaceAll(value, "'", "\\'")
}

func cloneChange(change *wcModel.Change) *wcModel.Change {
	if change == nil {
		return nil
	}
	cloned := *change
	if change.Context != nil {
		ctx := *change.Context
		// A line pointer can refer to a YAML node. Flat history outlives its parser.
		copyPosition := func(value *int) *int {
			if value == nil {
				return nil
			}
			return new(*value)
		}
		ctx.OriginalLine, ctx.OriginalColumn = copyPosition(ctx.OriginalLine), copyPosition(ctx.OriginalColumn)
		ctx.NewLine, ctx.NewColumn = copyPosition(ctx.NewLine), copyPosition(ctx.NewColumn)
		cloned.Context = &ctx
	}
	return &cloned
}

func rawPathIfChanged(rawPath, semanticPath string) string {
	if rawPath == "" || rawPath == semanticPath {
		return ""
	}
	return rawPath
}

func sortFlatReportChanges(changes []*model.HashedChange) {
	sort.SliceStable(changes, func(i, j int) bool {
		return compareHashedChanges(changes[i], changes[j]) < 0
	})
}

// A shared declaration can be visited through several references. Only
// combine identical, located observations. Hashes alone omit details such
// as the document and the per-use effects. Check the full payload only
// within a run of equal sort keys, which already include both paths.
func combineReportOccurrences(sorted []*model.HashedChange) []*model.HashedChange {
	out := sorted[:0]
	for start := 0; start < len(sorted); {
		end := start + 1
		for end < len(sorted) && compareHashedChanges(sorted[start], sorted[end]) == 0 {
			end++
		}
		group := sorted[start:end]
		start = end
		if len(group) == 1 {
			out = append(out, group[0])
			continue
		}
		seen := make(map[string]*model.HashedChange)
		for _, c := range group {
			ctx := c.Context
			if ctx == nil || ctx.OriginalLine == nil && ctx.NewLine == nil {
				out = append(out, c)
				continue
			}
			// Output detail is a display choice. Compare all evidence, even
			// if a library caller requested rollups before flattening.
			full := *c.Change
			full.UseDetail = wcModel.UsesAll
			data, err := full.MarshalJSON()
			if err != nil {
				// Leave the original payload for the report encoder to diagnose.
				out = append(out, c)
				continue
			}
			if first := seen[string(data)]; first != nil {
				first.Occurrences = max(1, first.Occurrences) + 1
				continue
			}
			seen[string(data)] = c
			out = append(out, c)
		}
	}
	clear(sorted[len(out):])
	return out
}

func compareHashedChanges(left, right *model.HashedChange) int {
	if left != nil && right != nil && left.Change != nil && right.Change != nil {
		if diff := cmp.Compare(left.SchemaResource, right.SchemaResource); diff != 0 {
			return diff
		}
		if diff := cmp.Compare(left.ParameterIn, right.ParameterIn); diff != 0 {
			return diff
		}
		if left.TupleIndex != nil || right.TupleIndex != nil {
			if left.TupleIndex == nil {
				return -1
			}
			if right.TupleIndex == nil {
				return 1
			}
			if diff := cmp.Compare(*left.TupleIndex, *right.TupleIndex); diff != 0 {
				return diff
			}
		}
	}
	if diff := cmp.Compare(changePath(left), changePath(right)); diff != 0 {
		return diff
	}
	if diff := cmp.Compare(changeRawPath(left), changeRawPath(right)); diff != 0 {
		return diff
	}
	if diff := cmp.Compare(changeType(left), changeType(right)); diff != 0 {
		return diff
	}
	if diff := cmp.Compare(changeProperty(left), changeProperty(right)); diff != 0 {
		return diff
	}
	if diff := cmp.Compare(changeKind(left), changeKind(right)); diff != 0 {
		return diff
	}
	if diff := cmp.Compare(changeBreaking(left), changeBreaking(right)); diff != 0 {
		return diff
	}
	if diff := cmp.Compare(changeOriginal(left), changeOriginal(right)); diff != 0 {
		return diff
	}
	if diff := cmp.Compare(changeNew(left), changeNew(right)); diff != 0 {
		return diff
	}
	if diff := cmp.Compare(changeOriginalEncoded(left), changeOriginalEncoded(right)); diff != 0 {
		return diff
	}
	if diff := cmp.Compare(changeNewEncoded(left), changeNewEncoded(right)); diff != 0 {
		return diff
	}
	if diff := cmp.Compare(changeReference(left), changeReference(right)); diff != 0 {
		return diff
	}
	return cmp.Compare(changeHash(left), changeHash(right))
}

func changePath(change *model.HashedChange) string {
	if change == nil || change.Change == nil {
		return ""
	}
	return change.Path
}

func changeRawPath(change *model.HashedChange) string {
	if change == nil {
		return ""
	}
	return change.RawPath
}

func changeType(change *model.HashedChange) string {
	if change == nil || change.Change == nil {
		return ""
	}
	return change.Type
}

func changeProperty(change *model.HashedChange) string {
	if change == nil || change.Change == nil {
		return ""
	}
	return change.Property
}

func changeKind(change *model.HashedChange) int {
	if change == nil || change.Change == nil {
		return 0
	}
	return change.ChangeType
}

func changeBreaking(change *model.HashedChange) int {
	if change == nil || change.Change == nil || !change.Breaking {
		return 0
	}
	return 1
}

func changeOriginal(change *model.HashedChange) string {
	if change == nil || change.Change == nil {
		return ""
	}
	return change.Original
}

func changeNew(change *model.HashedChange) string {
	if change == nil || change.Change == nil {
		return ""
	}
	return change.New
}

func changeOriginalEncoded(change *model.HashedChange) string {
	if change == nil || change.Change == nil {
		return ""
	}
	return change.OriginalEncoded
}

func changeNewEncoded(change *model.HashedChange) string {
	if change == nil || change.Change == nil {
		return ""
	}
	return change.NewEncoded
}

func changeReference(change *model.HashedChange) string {
	if change == nil || change.Change == nil {
		return ""
	}
	return change.Reference
}

func changeHash(change *model.HashedChange) string {
	if change == nil {
		return ""
	}
	return change.ChangeHash
}
