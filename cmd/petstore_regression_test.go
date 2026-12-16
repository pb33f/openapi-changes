// Copyright 2023-2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/pb33f/libopenapi"
	changes "github.com/pb33f/libopenapi/what-changed/model"
	"github.com/pb33f/openapi-changes/internal/changecounts"
	"github.com/pb33f/openapi-changes/model"
	"github.com/pb33f/testify/assert"
	"github.com/pb33f/testify/require"
)

// The released comparator predates per-use classification. Keep the pinned
// contract and check the exact additional output enum breaks in the workspace.
func petstoreResponseEnumBreaks() int {
	if _, ok := reflect.TypeFor[changes.Change]().FieldByName("Uses"); ok {
		return 2
	}
	return 0
}

func petstoreBreakingCount() int { return 19 + petstoreResponseEnumBreaks() }

// TestPetstoreRegressionCounts verifies the exact deduplicated change counts
// for the canonical petstore fixture pair. These numbers are the contract
// between doctor/libopenapi and this tool's output. If they drift after a
// dependency bump, the bump changed comparison semantics.
//
// Expected counts are documented in AGENTS.md § "Expected Petstore Fixture Counts".
func TestPetstoreRegressionCounts(t *testing.T) {
	leftBytes, err := os.ReadFile("../sample-specs/petstorev3-original.json")
	require.NoError(t, err)
	rightBytes, err := os.ReadFile("../sample-specs/petstorev3.json")
	require.NoError(t, err)

	leftDoc, err := libopenapi.NewDocument(leftBytes)
	require.NoError(t, err)
	rightDoc, err := libopenapi.NewDocument(rightBytes)
	require.NoError(t, err)

	commit := &model.Commit{
		Hash:        "petstore-regression",
		Message:     "regression fixture",
		Author:      "test",
		CommitDate:  time.Now(),
		Data:        rightBytes,
		OldData:     leftBytes,
		Document:    rightDoc,
		OldDocument: leftDoc,
	}

	result, err := runChangerator(commit, nil)
	require.NoError(t, err)
	require.NotNil(t, result, "changerator must produce a result for the petstore fixtures")
	defer result.Release()

	deduped := changecounts.Deduplicate(result.DocChanges.GetAllChanges())
	require.NotEmpty(t, deduped, "deduplicated changes must not be empty")

	counts := changecounts.FromChanges(deduped)

	assert.Equal(t, 45, counts.Total, "total deduplicated changes")
	assert.Equal(t, petstoreBreakingCount(), counts.Breaking, "breaking changes")
	var added []string
	for _, edit := range deduped {
		if edit.Breaking && edit.ChangeType == changes.PropertyAdded && edit.Property == "enum" {
			added = append(added, edit.New)
		}
	}
	if petstoreResponseEnumBreaks() > 0 {
		assert.ElementsMatch(t, []string{"burgers", "jazzedOut"}, added)
	} else {
		assert.Empty(t, added)
	}
	assert.Equal(t, 14, counts.Additions, "additions")
	assert.Equal(t, 20, counts.Modifications, "modifications")
	assert.Equal(t, 11, counts.Removals, "removals")
	assert.Equal(t, 8, counts.BreakingModifications, "breaking modifications")
	assert.Equal(t, 11, counts.BreakingRemovals, "breaking removals")
}
