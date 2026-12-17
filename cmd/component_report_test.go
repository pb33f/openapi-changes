// Copyright 2023-2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	wcModel "github.com/pb33f/libopenapi/what-changed/model"
	"github.com/pb33f/testify/assert"
	"github.com/pb33f/testify/require"
)

func TestComponentReports_PreserveEachComponent(t *testing.T) {
	const base = "openapi: 3.2.0\ninfo: {title: Component regression, version: '1'}\npaths: {}\ncomponents:\n  schemas:\n    Existing: {type: boolean}\n"
	const components = `
    First: {type: string}
    Second: {type: integer}
  responses:
    First: {description: first response}
    Second: {description: second response}
  parameters:
    First: {name: first, in: query, schema: {type: string}}
    Second: {name: second, in: query, schema: {type: string}}
  mediaTypes:
    First: {schema: {type: string}}
    Second: {schema: {type: integer}}
`
	for _, removing := range []bool{false, true} {
		name := "additions"
		left, right := base, base+components
		if removing {
			name, left, right = "removals", right, left
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			leftPath, rightPath := filepath.Join(dir, "left.yaml"), filepath.Join(dir, "right.yaml")
			require.NoError(t, os.WriteFile(leftPath, []byte(left), 0600))
			require.NoError(t, os.WriteFile(rightPath, []byte(right), 0600))
			commits, err := loadLeftRightCommits(leftPath, rightPath, summaryOpts{noColor: true})
			require.NoError(t, err)
			items, err := buildHTMLReportItems(commits, nil)
			require.NoError(t, err)
			require.Len(t, items, 1)
			item := items[0]
			assert.Equal(t, 8, item.Summary.TotalChanges)
			if removing {
				assert.Equal(t, 8, item.Summary.Removals)
			} else {
				assert.Equal(t, 8, item.Summary.Additions)
			}
			var changes []*wcModel.Change
			require.NoError(t, json.Unmarshal(item.Graph.Changes, &changes))
			require.Len(t, changes, 8)
			paths := make([]string, 0, len(changes))
			for _, change := range changes {
				paths = append(paths, change.Path)
			}
			assert.ElementsMatch(t, []string{
				"$.components.schemas['First']", "$.components.schemas['Second']",
				"$.components.responses['First']", "$.components.responses['Second']",
				"$.components.parameters['First']", "$.components.parameters['Second']",
				"$.components.mediaTypes['First']", "$.components.mediaTypes['Second']",
			}, paths)
			assert.Contains(t, item.HtmlReport, "<td>8</td>")
			assert.Contains(t, item.HtmlReport, "<strong>8</strong> changes detected")
			assert.Contains(t, string(item.Graph.NodeChangeTree), "$.components")

			markdown, err := renderCommitMarkdown(commits[0], nil, false)
			require.NoError(t, err)
			assert.Contains(t, markdown, "**8** changes detected")
			assert.Contains(t, markdown, "| Component | 8 |")
			summary, _, _, err := renderSummary(commits, nil, false, true, false, summaryStyles{})
			require.NoError(t, err)
			assert.Contains(t, summary, "│ components       │             8 │")
		})
	}
}

func TestReportFormats_CountSeparateBranchesOnOneLine(t *testing.T) {
	dir := t.TempDir()
	spec := func(name, branches string) string {
		path := filepath.Join(dir, name+".json")
		doc := `{"openapi":"3.1.0","info":{"title":"Membership","version":"1"},"paths":{},"components":{"schemas":{"Member":{"anyOf":[{"type":"integer"}` + branches + `]}}}}`
		require.NoError(t, os.WriteFile(path, []byte(doc), 0600))
		return path
	}
	left, right := spec("before", `,{"type":"object"},{"type":"string"}`), spec("after", "")
	opts := summaryOpts{noColor: true}
	report, err := runLeftRightReport(left, right, opts, nil)
	require.NoError(t, err)
	require.Len(t, report.Changes, 2)
	require.Equal(t, 2, report.Summary["components"].Total)
	require.Equal(t, 2, report.Summary["components"].Breaking)
	require.NotEqual(t, *report.Changes[0].Context.OriginalColumn, *report.Changes[1].Context.OriginalColumn)
	commits, err := loadLeftRightCommits(left, right, opts)
	require.NoError(t, err)
	items, err := buildHTMLReportItems(commits, nil)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, 2, items[0].Summary.TotalChanges)
	require.Equal(t, 2, items[0].Summary.Removals)
	markdown, err := renderCommitMarkdown(commits[0], nil, false)
	require.NoError(t, err)
	require.Contains(t, markdown, "**2** changes detected, **2**")
	summary, _, _, err := renderSummary(commits, nil, false, true, false, summaryStyles{})
	require.NoError(t, err)
	require.Contains(t, summary, "2 Breaking changes out of 2")
}

func TestReportFormats_SameNameParameterImpacts(t *testing.T) {
	const query = `{"in":"query","name":"amount","description":"before","schema":{"type":"integer"}}`
	const header = `{"in":"header","name":"amount","description":"before","schema":{"type":"integer"}}`
	var first map[string]string
	for _, params := range []string{query + "," + header, header + "," + query} {
		dir := t.TempDir()
		before := `{"openapi":"3.1.0","info":{"title":"Ledger","version":"1"},"paths":{"/ledger":{"parameters":[` + params + `],"get":{"responses":{"200":{"description":"OK"}}}}}}`
		left, right := filepath.Join(dir, "before.json"), filepath.Join(dir, "after.json")
		require.NoError(t, os.WriteFile(left, []byte(before), 0600))
		require.NoError(t, os.WriteFile(right, []byte(strings.ReplaceAll(before, "before", "after")), 0600))
		report, err := runLeftRightReport(left, right, summaryOpts{noColor: true}, nil)
		require.NoError(t, err)
		require.Equal(t, 2, report.Summary["paths"].Total)
		payload, err := json.Marshal(report.Changes)
		require.NoError(t, err)
		var edits []struct{ Path, RawPath, ImpactHash string }
		require.NoError(t, json.Unmarshal(payload, &edits))
		require.Len(t, edits, 2)
		ids := make(map[string]string)
		for _, edit := range edits {
			require.NotEmpty(t, edit.ImpactHash)
			ids[edit.Path] = edit.ImpactHash
		}
		const path = "$.paths['/ledger'].parameters"
		require.ElementsMatch(t, []string{path + "[0]", path + "[1]"}, []string{edits[0].RawPath, edits[1].RawPath})
		require.Contains(t, ids, path+"['header=amount']")
		require.Contains(t, ids, path+"['query=amount']")
		require.NotEqual(t, edits[0].ImpactHash, edits[1].ImpactHash)
		if first == nil {
			first = ids
		} else {
			require.Equal(t, first, ids)
		}
	}
}
