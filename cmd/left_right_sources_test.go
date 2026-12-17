// Copyright 2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"os"
	"strings"
	"testing"

	"github.com/pb33f/openapi-changes/model"
	"github.com/pb33f/testify/require"
)

func TestParallelRootParse(t *testing.T) {
	api, err := os.ReadFile("../sample-specs/petstorev3.json")
	require.NoError(t, err)
	left := comparisonSource{Display: "original", RootBytes: api, DocConfig: newComparisonDocConfig(summaryOpts{})}
	right := comparisonSource{Display: "modified", RootBytes: api, DocConfig: newComparisonDocConfig(summaryOpts{})}
	var opts model.SchemaInputOptions
	require.False(t, parallelRootParse(left, right, opts))
	left.RootBytes = append(append([]byte(nil), api...), strings.Repeat(" ", largeDirectInputBytes-len(api)*2)...)
	require.True(t, parallelRootParse(left, right, opts))
	require.False(t, parallelRootParse(left, right, model.SchemaInputOptions{Explicit: true}))
	require.False(t, parallelRootParse(left, left, opts))

	dir := right
	dir.Directory = t.TempDir()
	require.False(t, parallelRootParse(left, dir, opts))
	left.RootBytes = append(left.RootBytes, strings.Repeat(" ", len(api))...)
	for _, data := range []string{"", "openapi: 3.0.2", `{"type":"object"}`, `{"asyncapi":"3.0.0"}`,
		`{"$schema":"https://json-schema.org/draft/2020-12/schema","openapi":"3.0.2"}`} {
		other := right
		other.RootBytes = []byte(data)
		require.False(t, parallelRootParse(left, other, opts), data)
	}

	// The version hint alone cannot identify a valid document.
	broken := right
	broken.RootBytes = []byte(`{"openapi":"3.0.2","paths":`)
	require.True(t, parallelRootParse(left, broken, opts))
	commit, err := buildLeftRightCommit(left, broken, opts)
	require.Nil(t, commit)
	require.ErrorContains(t, err, "unable to parse modified document 'modified'")

	left.RootBytes = append([]byte("!"), left.RootBytes...)
	for _, other := range []comparisonSource{right, broken} {
		commit, err = buildLeftRightCommit(left, other, opts)
		require.Nil(t, commit)
		require.ErrorContains(t, err, "unable to parse original document 'original'")
	}
}
