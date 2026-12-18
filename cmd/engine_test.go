// Copyright 2023-2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"errors"
	drModel "github.com/pb33f/doctor/model"
	high "github.com/pb33f/libopenapi/datamodel/high/v3"
	"os"
	"path/filepath"
	"strings"
	"testing"

	v3 "github.com/pb33f/doctor/model/high/v3"
	"github.com/pb33f/libopenapi"
	"github.com/pb33f/openapi-changes/model"
	"github.com/pb33f/testify/assert"
	"github.com/pb33f/testify/require"
)

func TestRunChangerator_RewritesChangedNodeOriginsToRepoRelativePaths(t *testing.T) {
	repoDir, fileName := createMovedRefGitSpecRepo(t)

	commits, err := loadGitHistoryCommits(repoDir, fileName, summaryOpts{base: repoDir, noColor: true, limitTime: -1}, nil)
	require.NoError(t, err)
	require.NotEmpty(t, commits)

	target := firstComparableCommit(commits)
	require.NotNil(t, target)

	result, err := runChangerator(target, nil)
	require.NoError(t, err)
	require.NotNil(t, result)
	defer result.Release()

	origins := collectChangedNodeOrigins(result.Changerator.ChangedNodes)
	require.NotEmpty(t, origins)

	hasRepoRelativeOrigin := false
	for _, origin := range origins {
		assert.NotContains(t, origin, repoDir)
		assert.False(t, filepath.IsAbs(filepath.FromSlash(origin)), "origin should be repo-relative: %s", origin)
		if origin == "spec.yaml" || strings.HasPrefix(origin, "common") {
			hasRepoRelativeOrigin = true
		}
	}
	assert.True(t, hasRepoRelativeOrigin, "expected at least one repo-relative origin, got %v", origins)
}

func firstComparableCommit(commits []*model.Commit) *model.Commit {
	for _, commit := range commits {
		if commit.Comparable() {
			return commit
		}
	}
	return nil
}

func collectChangedNodeOrigins(nodes []*v3.Node) []string {
	seen := make(map[*v3.Node]struct{}, len(nodes))
	var origins []string

	var walk func(*v3.Node)
	walk = func(node *v3.Node) {
		if node == nil {
			return
		}
		if _, ok := seen[node]; ok {
			return
		}
		seen[node] = struct{}{}

		if node.Origin != nil {
			if node.Origin.AbsoluteLocation != "" {
				origins = append(origins, node.Origin.AbsoluteLocation)
			}
			if node.Origin.AbsoluteLocationValue != "" {
				origins = append(origins, node.Origin.AbsoluteLocationValue)
			}
		}
		if node.OriginLocation != "" {
			origins = append(origins, node.OriginLocation)
		}
		for _, child := range node.Children {
			walk(child)
		}
	}

	for _, node := range nodes {
		walk(node)
	}
	return origins
}

func TestRunChangeratorUsesOriginalSourceAndModifiedGraph(t *testing.T) {
	spec := func(title string) libopenapi.Document {
		doc, err := libopenapi.NewDocument([]byte("openapi: 3.1.0\ninfo:\n  title: " + title + "\n  version: '1'\npaths: {}\n"))
		require.NoError(t, err)
		t.Cleanup(doc.Release)
		return doc
	}
	commit := &model.Commit{OldDocument: spec("Old"), Document: spec("New")}
	result, err := runChangerator(commit, nil)
	require.NoError(t, err)
	require.NotNil(t, result)
	defer result.Release()
	config := result.Changerator.Config
	require.NotNil(t, config.LeftDrDoc.Document)
	require.Nil(t, config.LeftDrDoc.Node)
	require.Same(t, result.root(), config.RightDrDoc.Node)
	require.NotNil(t, result.root())
	rows := result.DocChanges.GetAllChanges()
	require.Len(t, rows, 1)
	change := rows[0]
	require.Equal(t, "$.info", change.Path)
	require.Equal(t, "Old", change.Original)
	require.Equal(t, "New", change.New)
	require.Equal(t, 3, *change.Context.OriginalLine)
	require.Equal(t, 3, *change.Context.NewLine)
}

func TestRunChangeratorLargeOriginalBuildError(t *testing.T) {
	valid, broken := createBrokenReferenceSpecPair(t)
	data, err := os.ReadFile(valid)
	require.NoError(t, err)
	data = append(data, "# "+strings.Repeat("x", largeDirectInputBytes)+"\n"...)
	require.NoError(t, os.WriteFile(valid, data, 0600))

	report, err := runLeftRightReport(broken, valid, summaryOpts{}, nil)
	require.Nil(t, report)
	require.ErrorContains(t, err, "building original model")

	report, err = runLeftRightReport(valid, valid, summaryOpts{}, nil)
	require.NoError(t, err)
	require.Nil(t, report)
}

func TestComparisonModelFailuresWaitForGraph(t *testing.T) {
	type original = libopenapi.DocumentModel[high.Document]
	graphFailure := errors.New("graph failed")
	leftFailure := errors.New("invalid original")
	for _, parallel := range []bool{false, true} {
		_, right, err := buildComparisonModels(parallel, false, func() (*original, error) { return new(original), nil }, func() *drModel.DrDocument { panic(graphFailure) })
		require.Nil(t, right)
		require.ErrorIs(t, err, graphFailure)
		require.ErrorContains(t, err, "building modified graph")
	}
	started := make(chan struct{})
	proceed := make(chan struct{})
	built := &drModel.DrDocument{V3Document: &v3.Document{}}
	_, right, err := buildComparisonModels(true, false, func() (*original, error) {
		<-started
		close(proceed)
		return nil, leftFailure
	}, func() *drModel.DrDocument {
		close(started)
		<-proceed
		return built
	})
	require.ErrorIs(t, err, leftFailure)
	require.Nil(t, right)
	require.Nil(t, built.V3Document, "the graph was released after a failed original")
	_, _, err = buildComparisonModels(true, false, func() (*original, error) { panic(leftFailure) }, func() *drModel.DrDocument { panic("graph failure") })
	require.ErrorIs(t, err, leftFailure)
	require.ErrorContains(t, err, "graph failure")
}
