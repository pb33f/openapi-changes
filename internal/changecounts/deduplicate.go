// Copyright 2023-2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: Apache-2.0

package changecounts

import (
	"github.com/pb33f/doctor/changerator/renderer"
	"slices"
	"strings"

	wcModel "github.com/pb33f/libopenapi/what-changed/model"
)

// Deduplicate uses Doctor's edit identity after qualifying component paths.
// Only normalized rows need copies. The original report remains unchanged.
func Deduplicate(changes []*wcModel.Change) []*wcModel.Change {
	var normalized []*wcModel.Change
	for i, ch := range changes {
		if ch == nil {
			continue
		}
		if path := componentPath(ch); path != ch.Path {
			if normalized == nil {
				normalized = slices.Clone(changes)
			}
			row := *ch
			row.Path = path
			normalized[i] = &row
		}
	}
	if normalized != nil {
		changes = normalized
	}
	return renderer.DeduplicateChanges(changes)
}

func componentPath(change *wcModel.Change) string {
	if change.Path != "$.components" {
		return change.Path
	}
	switch change.Property {
	case "schemas", "responses", "parameters", "examples", "requestBodies",
		"headers", "securitySchemes", "links", "callbacks", "pathItems", "mediaTypes":
	default:
		return change.Path
	}
	var name string
	switch change.ChangeType {
	case wcModel.ObjectAdded, wcModel.PropertyAdded:
		name = change.New
	case wcModel.ObjectRemoved, wcModel.PropertyRemoved:
		name = change.Original
	}
	if name == "" {
		return change.Path
	}
	name = strings.ReplaceAll(name, "\\", "\\\\")
	name = strings.ReplaceAll(name, "'", "\\'")
	return change.Path + "." + change.Property + "['" + name + "']"
}
