// Copyright 2023-2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"time"

	whatChangedModel "github.com/pb33f/libopenapi/what-changed/model"
	"github.com/pb33f/openapi-changes/model"
	"github.com/spf13/cobra"
)

// changerateCommit runs the doctor changerator on a single commit to populate
// commit.Changes and returns the comparison bundle for downstream rendering.
func changerateCommit(commit *model.Commit, breakingConfig *whatChangedModel.BreakingRulesConfig) (*changeratorResult, error) {
	result, err := runChangerator(commit, breakingConfig)
	if err != nil {
		return nil, wrapCommitError(commit, err)
	}
	if result == nil {
		return nil, nil
	}
	commit.ChangeReport = result.DocChanges
	commit.Changes, _ = result.DocChanges.(*whatChangedModel.DocumentChanges)
	return result, nil
}

type historicalFlattenResult struct {
	Reports               []*model.FlatReport
	SkippedCommits        []string
	SuccessfulComparisons int
}

func changerateAndFlattenHistory(commits []*model.Commit, breakingConfig *whatChangedModel.BreakingRulesConfig) (*historicalFlattenResult, error) {
	defer releaseHistoryWindows(commits)
	reports := make([]*model.FlatReport, 0, len(commits))
	var renderErrors []error
	var skippedCommits []string
	skippedSeen := make(map[string]struct{})
	processedComparables := 0

	for _, commit := range commits {
		if commit == nil {
			continue
		}
		result, err := runChangerator(commit, breakingConfig)
		if err != nil {
			emitCommitWarning(commit, err)
			renderErrors = append(renderErrors, wrapCommitError(commit, err))
			addSkippedCommitHash(&skippedCommits, skippedSeen, commit.Hash)
			continue
		}
		if commit.Comparable() {
			processedComparables++
		}
		if result == nil {
			continue
		}
		commit.ChangeReport = result.DocChanges
		reports = append(reports, FlattenReportWithParameterNames(createReport(commit), result.Changerator.ParameterNames))
		commit.ChangeReport = nil
		result.Release()
	}
	if len(renderErrors) > 0 {
		if len(reports) == 0 && processedComparables == 0 {
			return nil, fmt.Errorf("all %d commits failed to render report data: %w", len(renderErrors), errors.Join(renderErrors...))
		}
		fmt.Fprintf(os.Stderr, "warning: %d commits failed to render report data\n", len(renderErrors))
	}
	return &historicalFlattenResult{
		Reports:               reports,
		SkippedCommits:        skippedCommits,
		SuccessfulComparisons: processedComparables,
	}, nil
}

func runLeftRightReport(left, right string, opts summaryOpts, breakingConfig *whatChangedModel.BreakingRulesConfig) (*model.FlatReport, error) {
	commit, err := buildLeftRightCommitAndSources(left, right, opts)
	if err != nil {
		return nil, err
	}
	flat, err := flattenDirectCommit(commit, breakingConfig)
	if err != nil || flat == nil {
		return nil, err
	}
	flat.OriginalPath = sourceLabelForReport(left)
	flat.ModifiedPath = sourceLabelForReport(right)
	return flat, nil
}

func flattenDirectCommit(commit *model.Commit, breakingConfig *whatChangedModel.BreakingRulesConfig) (*model.FlatReport, error) {
	defer releaseDirectInputs(commit)
	result, err := changerateCommit(commit, breakingConfig)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, nil
	}
	defer result.Release()
	flat := FlattenReportWithParameterNames(createReport(commit), result.Changerator.ParameterNames)
	flat.Commit = nil
	return flat, nil
}

func runGitHistoryReport(gitPath, filePath string, opts summaryOpts, breakingConfig *whatChangedModel.BreakingRulesConfig) (*model.FlatHistoricalReport, error) {
	loaded, err := loadGitHistoryCommitsDetailed(gitPath, filePath, opts, breakingConfig)
	if err != nil {
		return nil, err
	}
	return buildHistoricalReport(gitPath, filePath, loaded, breakingConfig)
}

func runGithubHistoryReport(rawURL string, opts summaryOpts, breakingConfig *whatChangedModel.BreakingRulesConfig) (*model.FlatHistoricalReport, error) {
	specURL, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	user, repo, filePath, err := ExtractGithubDetailsFromURL(specURL)
	if err != nil {
		return nil, fmt.Errorf("error extracting github details: %w", err)
	}

	loaded, err := loadGitHubCommitsDetailed(rawURL, opts, breakingConfig)
	if err != nil {
		return nil, err
	}
	return buildHistoricalReport(fmt.Sprintf("%s/%s", user, repo), filePath, loaded, breakingConfig)
}

func buildHistoricalReport(repoPath, filePath string, loaded *loadedHistoryResult,
	breakingConfig *whatChangedModel.BreakingRulesConfig,
) (*model.FlatHistoricalReport, error) {
	if loaded == nil {
		return nil, nil
	}
	if len(loaded.Commits) == 0 && len(loaded.SkippedCommits) == 0 {
		return nil, nil
	}

	history, err := changerateAndFlattenHistory(loaded.Commits, breakingConfig)
	if err != nil {
		return nil, err
	}
	skippedCommits := mergeSkippedCommitHashes(loaded.SkippedCommits, history.SkippedCommits)
	if len(history.Reports) == 0 && history.SuccessfulComparisons == 0 && len(skippedCommits) > 0 {
		return nil, fmt.Errorf("all %d candidate commits were skipped or failed to render", len(skippedCommits))
	}

	report := &model.FlatHistoricalReport{
		GitRepoPath:   repoPath,
		GitFilePath:   filePath,
		Filename:      path.Base(filePath),
		DateGenerated: time.Now().Format(time.RFC3339),
		Reports:       history.Reports,
	}
	if len(skippedCommits) > 0 {
		report.MetaData = &model.HistoricalReportMetaData{
			Partial:        true,
			SkippedCommits: skippedCommits,
		}
	}
	return report, nil
}

func addSkippedCommitHash(skippedCommits *[]string, seen map[string]struct{}, hash string) {
	if hash == "" {
		return
	}
	if _, ok := seen[hash]; ok {
		return
	}
	seen[hash] = struct{}{}
	*skippedCommits = append(*skippedCommits, hash)
}

func mergeSkippedCommitHashes(groups ...[]string) []string {
	var merged []string
	seen := make(map[string]struct{})
	for _, group := range groups {
		for _, hash := range group {
			addSkippedCommitHash(&merged, seen, hash)
		}
	}
	return merged
}

func printReportJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return fmt.Errorf("failed to marshal report: %w", err)
	}
	return nil
}

func readUseDetail(cmd *cobra.Command) (whatChangedModel.UseDetail, error) {
	value, err := cmd.Flags().GetString("uses")
	if err != nil {
		return "", err
	}
	detail := whatChangedModel.UseDetail(value)
	switch detail {
	case whatChangedModel.UsesAll, whatChangedModel.UsesSummary, whatChangedModel.UsesNone:
		return detail, nil
	}
	return "", fmt.Errorf("invalid --uses %q, expected all, summary or none", value)
}

// Apply only to flattened report copies. Impact hashes always cover all uses.
func printFlatJSON(report any, detail whatChangedModel.UseDetail, reproducible bool) error {
	if reproducible {
		makeReportOutputReproducible(report)
	}
	set := func(r *model.FlatReport) {
		if r == nil {
			return
		}
		for _, row := range r.Changes {
			if row != nil && row.Change != nil {
				row.UseDetail = detail
			}
		}
	}
	if detail != whatChangedModel.UsesAll {
		switch v := report.(type) {
		case *model.FlatReport:
			set(v)
		case *model.FlatHistoricalReport:
			if v != nil {
				for _, r := range v.Reports {
					set(r)
				}
			}
		}
	}
	return printReportJSON(report)
}

// GetReportCommand builds the JSON report command.
func GetReportCommand() *cobra.Command {
	cmd := &cobra.Command{
		SilenceUsage: true,
		Use:          "report",
		Short:        "Generate a machine readable report",
		Long:         "Generate a JSON report for what has changed between commits/specs",
		Example:      "openapi-changes report HEAD~1:openapi.yaml ./openapi.yaml",
		RunE: func(cmd *cobra.Command, args []string) error {
			opts, configFlag, err := readCommonFlags(cmd)
			if err != nil {
				return err
			}
			detail, err := readUseDetail(cmd)
			if err != nil {
				return err
			}
			reproducible, err := cmd.Flags().GetBool("reproducible")
			if err != nil {
				return err
			}

			if len(args) == 0 {
				maybePrintBanner(cmd, opts.palette)
				printCommandUsage("report",
					"The report command generates a machine-readable JSON report of document changes\nusing the doctor changerator engine.",
					opts.palette)
				return nil
			}

			if len(args) > 2 {
				return fmt.Errorf("too many arguments provided, expecting at most two (2)")
			}

			rules, err := loadComparisonRules(configFlag)
			if err != nil {
				PrintConfigError(err, opts.palette)
				return err
			}
			opts.rules = rules
			breakingConfig := rules.OpenAPI

			if len(args) == 1 {
				if err := validateGitHubURL(args[0]); err != nil {
					return err
				}

				flat, reportErr := runGithubHistoryReport(args[0], opts, breakingConfig)
				if reportErr != nil {
					return reportErr
				}
				return printFlatJSON(flat, detail, reproducible)
			}

			if comparisonMode(args, opts.schema) == localHistory {
				flat, err := runGitHistoryReport(args[0], args[1], opts, breakingConfig)
				if err != nil {
					return err
				}
				if flat == nil {
					printNoChangesJSON()
					return nil
				}
				return printFlatJSON(flat, detail, reproducible)
			}

			return printReportJSONOrNoChanges(args, opts, breakingConfig, reproducible, detail)
		},
	}
	addTerminalThemeFlags(cmd)
	cmd.Flags().String("uses", string(whatChangedModel.UsesAll), "Include affected uses (all, summary or none)")
	cmd.Flags().Bool("reproducible", false, "Omit generated timestamps from report JSON")
	return cmd
}

func printReportJSONOrNoChanges(args []string, opts summaryOpts, breakingConfig *whatChangedModel.BreakingRulesConfig, reproducible bool, detail whatChangedModel.UseDetail) error {
	flat, reportErr := runLeftRightReport(args[0], args[1], opts, breakingConfig)
	if reportErr != nil {
		return reportErr
	}
	if flat == nil {
		printNoChangesJSON()
		return nil
	}
	return printFlatJSON(flat, detail, reproducible)
}

func makeReportOutputReproducible(report any) {
	switch typed := report.(type) {
	case *model.FlatReport:
		if typed != nil {
			makeFlatReportReproducible(typed)
		}
	case *model.FlatHistoricalReport:
		if typed == nil {
			return
		}
		typed.DateGenerated = ""
		for _, item := range typed.Reports {
			makeFlatReportReproducible(item)
		}
	}
}

func makeFlatReportReproducible(report *model.FlatReport) {
	if report == nil {
		return
	}
	report.DateGenerated = ""
}
