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

func TestReportFormats_EffectiveRequestConstraints(t *testing.T) {
	const before = `openapi: 3.1.0
info: {title: Ledger, version: '1'}
paths:
  /ledger:
    parameters:
      - {name: amount, in: query, schema: {type: integer, maximum: 10}}
    post:
      parameters:
        - {name: amount, in: query, schema: {type: integer}}
      requestBody:
        content:
          application/json:
            schema:
              type: object
              properties:
                status: {oneOf: [{enum: [A]}, {enum: [B, C]}]}
                code: {anyOf: [{enum: [X, Y]}, {enum: [Y, Z]}]}
                amount: {$ref: amount.yaml, maximum: 8}
                sample: {examples: [1, {$ref: 'old.json'}]}
      responses: {'200': {description: OK}}
`
	write := func(spec, limit string) string {
		dir := t.TempDir()
		path := filepath.Join(dir, "api.yaml")
		require.NoError(t, os.WriteFile(path, []byte(spec), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "amount.yaml"), []byte("type: integer\nmaximum: "+limit+"\n"), 0600))
		return path
	}
	after := strings.NewReplacer("maximum: 10", "maximum: 9", "maximum: 8", "maximum: 9", "[A]", "[A, B]", "[X, Y]", "[X]", "old.json", "new.json").Replace(before)
	left, right := write(before, "10"), write(after, "9")
	opts := summaryOpts{noColor: true}
	report, err := runLeftRightReport(left, right, opts, nil)
	require.NoError(t, err)
	payload, err := json.Marshal(report.Changes)
	require.NoError(t, err)
	var edits []struct {
		Path, SchemaResource, Property, ImpactHash, OriginalEncoded, NewEncoded string
		Breaking                                                                bool
		Uses                                                                    []wcModel.ChangeUse
	}
	require.NoError(t, json.Unmarshal(payload, &edits))
	require.Len(t, edits, 6)
	seen := make(map[string]bool)
	for _, e := range edits {
		require.NotEmpty(t, e.Path, e.Property)
		require.NotEmpty(t, e.ImpactHash)
		require.False(t, seen[e.ImpactHash])
		seen[e.ImpactHash] = true
		if e.Property == "examples" {
			require.Contains(t, e.OriginalEncoded, "old.json")
			require.Contains(t, e.NewEncoded, "new.json")
			require.Empty(t, e.Uses)
			require.False(t, e.Breaking)
			continue
		}
		require.Len(t, e.Uses, 1)
		use := e.Uses[0]
		require.Equal(t, "input", use.Flow)
		require.NotNil(t, use.Context.NewLine)
		want := "unchanged"
		switch {
		case strings.HasSuffix(use.At, "/status/oneOf/0"):
			want = "narrowed"
		case e.SchemaResource == "amount.yaml":
			require.Equal(t, "$", e.Path)
		case strings.HasSuffix(use.At, "/amount"):
			want = "widened"
			require.NotContains(t, e.Path, "allOf")
		case strings.Contains(use.At, "/parameters/"):
			require.Contains(t, use.Identity, "query=amount")
		default:
			require.True(t, strings.HasSuffix(use.At, "/code/anyOf/0"), use.At)
		}
		require.Equal(t, want, use.Effect, use.At)
		require.Equal(t, want == "narrowed", e.Breaking)
		require.Equal(t, e.Breaking, use.Breaking)
	}
	commits, err := loadLeftRightCommits(left, right, opts)
	require.NoError(t, err)
	summary, _, _, err := renderSummary(commits, nil, false, true, false, summaryStyles{})
	require.NoError(t, err)
	require.Contains(t, summary, "1 Breaking change")
	require.Contains(t, summary, "out of 6")
}
