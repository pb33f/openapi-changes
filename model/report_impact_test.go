// Copyright 2026 Princess B33f Heavy Industries / Dave Shanley
// SPDX-License-Identifier: Apache-2.0

package model

import (
	"encoding/json"
	"testing"

	changes "github.com/pb33f/libopenapi/what-changed/model"
	"github.com/pb33f/testify/require"
)

func TestImpactHash(t *testing.T) {
	change := &HashedChange{Change: &changes.Change{Path: "$.paths['/pets'].get", Property: "enum", ChangeType: changes.PropertyAdded, New: "true", NewEncoded: "true", Context: &changes.ChangeContext{NewLine: new(1)}}}
	report := func() map[string]any {
		change.HashChange()
		row, err := json.Marshal(change)
		require.NoError(t, err)
		var fields map[string]any
		require.NoError(t, json.Unmarshal(row, &fields))
		return fields
	}
	original := report()
	require.NotEmpty(t, original["impactHash"])
	change.Context.NewLine = new(20)
	shifted := report()
	require.NotEqual(t, original["changeHash"], shifted["changeHash"])
	require.Equal(t, original["impactHash"], shifted["impactHash"])
	change.Path = "$.paths['/orders'].get"
	moved := report()
	require.NotEqual(t, shifted["impactHash"], moved["impactHash"])
	require.Equal(t, shifted["changeHash"], moved["changeHash"])
	change.NewEncoded = `"true"`
	require.NotEqual(t, moved["impactHash"], report()["impactHash"])
	change.Path = ""
	require.NotContains(t, report(), "impactHash")
}

func TestImpactHashUses(t *testing.T) {
	c := &HashedChange{Change: &changes.Change{Path: "$.components.schemas['State']"}}
	hash := func(at, effect string) string {
		h, err := c.impactHash([]any{map[string]any{"at": at, "identity": "/parameters/query=state", "flow": "output", "effect": effect}})
		require.NoError(t, err)
		return h
	}
	require.Equal(t, hash("/parameters/0", "widened"), hash("/parameters/1", "widened"))
	require.NotEqual(t, hash("/parameters/0", "widened"), hash("/parameters/0", "unchanged"))
}
