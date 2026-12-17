// Copyright 2023-2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"fmt"
	"os"

	"github.com/pb33f/libopenapi/what-changed/reports"
	"github.com/pb33f/openapi-changes/internal/changecounts"
	"github.com/pb33f/openapi-changes/model"
)

func createReport(commit *model.Commit) *model.Report {
	// The raw list retains its source paths. Derive section counts from
	// the same distinct edits and semantic owners as the human summary.
	changes := changecounts.Deduplicate(commit.AllChanges().GetAllChanges())
	summary := make(map[string]*reports.Changed)
	for _, section := range buildElementSummaries(changes, nil) {
		summary[section.name] = &reports.Changed{Total: section.total, Breaking: section.breaking}
	}
	return &model.Report{Summary: summary, Commit: commit}
}

func writeReportFile(reportFile string, report []byte, styles commandStyles) error {
	err := os.WriteFile(reportFile, report, 0644)
	if err != nil {
		return fmt.Errorf("failed to write report: %w", err)
	}
	fmt.Println(styles.success.Render(fmt.Sprintf("report written to '%s' (%dkb)", reportFile, len(report)/1024)))
	return nil
}
