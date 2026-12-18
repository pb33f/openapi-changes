// Copyright 2026 Princess Beef Heavy Industries, LLC / Dave Shanley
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
		c.Uses = &[]changes.ChangeUse{{At: at, Identity: "/parameters/query=state", Flow: "output", Effect: effect}}
		h, err := c.impactHash()
		require.NoError(t, err)
		return h
	}
	require.Equal(t, hash("/parameters/0", "widened"), hash("/parameters/1", "widened"))
	require.NotEqual(t, hash("/parameters/0", "widened"), hash("/parameters/0", "unchanged"))
}

func TestHashedChangeLegacyLiteralAndOccurrences(t *testing.T) {
	// Downstream callers also construct the original three-field literal.
	row := HashedChange{&changes.Change{Path: "$.paths", Occurrences: 3}, "legacy", "raw"}
	var fields map[string]any
	data, err := json.Marshal(&row)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(data, &fields))
	require.Equal(t, "legacy", fields["changeHash"])
	require.Equal(t, "raw", fields["rawPath"])
	require.Equal(t, float64(3), fields["occurrences"])
}

func TestImpactHashDistinguishesAlternativesAtOneLocation(t *testing.T) {
	hash := func(branch string, line int) string {
		row := HashedChange{Change: &changes.Change{
			Path: "$.components.schemas.Charge", Property: "anyOf", ChangeType: changes.ObjectAdded,
			NewEncoded: branch, Context: &changes.ChangeContext{NewLine: &line},
		}}
		row.HashChange()
		data, err := json.Marshal(&row)
		require.NoError(t, err)
		var fields map[string]any
		require.NoError(t, json.Unmarshal(data, &fields))
		return fields["impactHash"].(string)
	}
	const ref = `{"$ref":"#/components/schemas/mandate"}`
	require.Equal(t, hash(ref, 10), hash(ref, 100))
	require.NotEqual(t, hash(ref, 10), hash(`{"maxLength":5000,"type":"string"}`, 10))
}

func TestImpactHashPreservesMemberIdentity(t *testing.T) {
	hash := func(c changes.Change) string {
		row := HashedChange{Change: &c}
		h, err := row.impactHash()
		require.NoError(t, err)
		return h
	}
	a := changes.Change{Path: "$.parameters", ParameterIn: "query", New: "amount"}
	b := a
	b.ParameterIn = "header"
	require.NotEqual(t, hash(a), hash(b))
	a = changes.Change{Path: "$.items", Property: "prefixItems", TupleIndex: new(1)}
	b = a
	b.TupleIndex = new(2)
	require.NotEqual(t, hash(a), hash(b))
	a = changes.Change{Path: "$.required", SchemaResource: "tmp-a.json"}
	b = a
	b.SchemaResource = "tmp-b.json"
	require.NotEqual(t, hash(a), hash(b))
	a.ImplicitSchemaResource, b.ImplicitSchemaResource = true, true
	require.Equal(t, hash(a), hash(b))
}
