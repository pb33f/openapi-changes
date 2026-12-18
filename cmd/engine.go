// Copyright 2023-2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"runtime"
	"runtime/metrics"
	"strings"
	"sync"

	"github.com/pb33f/doctor/changerator"
	drModel "github.com/pb33f/doctor/model"
	v3 "github.com/pb33f/doctor/model/high/v3"
	"github.com/pb33f/go-yaml"
	asyncRules "github.com/pb33f/libasyncapi/what-changed/model"
	"github.com/pb33f/libopenapi"
	high "github.com/pb33f/libopenapi/datamodel/high/v3"
	"github.com/pb33f/libopenapi/jsonschema"
	whatChanged "github.com/pb33f/libopenapi/what-changed"
	whatChangedModel "github.com/pb33f/libopenapi/what-changed/model"
	"github.com/pb33f/openapi-changes/internal/breakingrules"
	"github.com/pb33f/openapi-changes/model"
)

// changeratorResult owns the doctor-side resources created for a single comparison.
//
// Callers must call Release() exactly once when they are done reading Changerator,
// DocChanges, and the doctor document tree.
type changeratorResult struct {
	originalSchema, modifiedSchema *jsonschema.Document
	releaseSources                 func()
	Changerator                    *changerator.Changerator
	DocChanges                     whatChanged.Changed
	SchemaResult                   *changerator.SchemaResult
	AsyncResult                    *changerator.AsyncAPIResult
	RightDrDoc                     *drModel.DrDocument
}

// sourceViews shares bytes only with renderers that navigate to source files.
func (r *changeratorResult) sourceViews() (*model.SchemaSources, *model.SchemaSources) {
	return model.NewSchemaSources(r.originalSchema), model.NewSchemaSources(r.modifiedSchema)
}

func (r *changeratorResult) root() *v3.Node {
	if r.SchemaResult != nil {
		return r.SchemaResult.Right.Root
	}
	if r.AsyncResult != nil {
		return r.AsyncResult.Right.Root
	}
	return r.RightDrDoc.V3Document.Node
}

func (r *changeratorResult) Release() {
	r.originalSchema, r.modifiedSchema = nil, nil
	if r.releaseSources != nil {
		defer r.releaseSources()
		r.releaseSources = nil
	}
	if r.SchemaResult != nil {
		r.SchemaResult.Release()
	}
	if r.AsyncResult != nil {
		r.AsyncResult.Release()
	}
	if r.RightDrDoc != nil {
		r.RightDrDoc.Release()
	}
}

const largeDirectInputBytes = 2 << 20

// runChangerator builds doctor models, runs the changerator, and returns the
// resulting comparison bundle. It returns nil, nil when the commit has no
// comparable documents or the comparison produces no changes.
func runChangerator(commit *model.Commit, breakingConfig *whatChangedModel.BreakingRulesConfig) (*changeratorResult, error) {
	if commit.Source != nil {
		prepared, release, err := commit.PrepareHistory()
		if err != nil {
			return nil, err
		}
		commit.OldData = prepared.OldData
		commit.OriginalRevision = prepared.OriginalRevision
		prepared.SetSpecification()
		commit.Specification = prepared.Specification
		result, err := runChangerator(prepared, breakingConfig)
		if result == nil {
			release()
		} else {
			result.releaseSources = release
		}
		return result, err
	}
	if commit.SchemaDocument != nil && commit.OldSchemaDocument != nil {
		var rules *whatChangedModel.BreakingRulesConfig
		if commit.Rules != nil {
			if commit.Rules.Legacy {
				return nil, fmt.Errorf("use schemaRules to configure standalone JSON Schema")
			}
			rules = commit.Rules.Schema
		}
		release := breakingrules.Acquire(rules)
		defer release()
		result, err := changerator.CompareJSONSchema(commit.OldSchemaDocument, commit.SchemaDocument, rules)
		if err != nil || result == nil {
			return nil, err
		}
		return &changeratorResult{
			Changerator: result.Changerator, DocChanges: result.Changes, SchemaResult: result,
			originalSchema: commit.OldSchemaDocument, modifiedSchema: commit.SchemaDocument,
		}, nil
	}
	if commit.AsyncDocument != nil && commit.OldAsyncDocument != nil {
		if commit.Rules != nil && commit.Rules.Legacy {
			return nil, fmt.Errorf("legacy OpenAPI rules cannot configure AsyncAPI; use asyncapiRules and schemaRules sections")
		}
		var schema *whatChangedModel.BreakingRulesConfig
		var config *asyncRules.BreakingRulesConfig
		if commit.Rules != nil {
			schema = commit.Rules.Schema
			config = commit.Rules.AsyncAPI
		}
		if config != nil {
			defaults := asyncRules.NewDefaultBreakingRulesConfig()
			defaults.Merge(config)
			config = defaults
		}
		release := breakingrules.Acquire(schema)
		defer release()
		result, err := changerator.CompareAsyncAPI(commit.OldAsyncDocument, commit.AsyncDocument, config)
		if err != nil || result == nil {
			return nil, err
		}
		rewriteOutputLocations(result.Changerator, result.Changes, commit.DocumentRewriters)
		return &changeratorResult{Changerator: result.Changerator, DocChanges: result.Changes, AsyncResult: result}, nil
	}
	if commit.Document == nil || commit.OldDocument == nil {
		return nil, nil
	}

	rightModel, err := guardBuild(commit.Document.BuildV3Model)
	if err != nil {
		return nil, modelBuildError("modified", commitSourceLabel(commit, true), err)
	}
	if rightModel == nil {
		return nil, fmt.Errorf("failed to create DrDocument models")
	}
	parallel := commit.Synthetic && len(commit.OldData)+len(commit.Data) >= largeDirectInputBytes && !bytes.Equal(commit.Data, commit.OldData)
	skip := !parallel && isSelfContainedIdenticalComparison(commit)
	leftModel, rightDrDoc, err := buildComparisonModels(parallel, skip, func() (*libopenapi.DocumentModel[high.Document], error) {
		model, buildErr := commit.OldDocument.BuildV3Model()
		if buildErr != nil {
			return nil, modelBuildError("original", commitSourceLabel(commit, false), buildErr)
		}
		return model, nil
	}, func() *drModel.DrDocument { return drModel.NewDrDocumentAndGraph(rightModel) })
	if err != nil || skip {
		return nil, err
	}

	if parallel {
		reclaimLargeBuildScratch()
	}

	releaseRules := breakingrules.Acquire(breakingConfig)
	defer releaseRules()

	ctr := changerator.NewChangerator(&changerator.ChangeratorConfig{
		LeftDrDoc:       &v3.Document{Document: &leftModel.Model},
		RightDrDoc:      rightDrDoc.V3Document,
		Doctor:          rightDrDoc,
		RightDocContent: commit.Data,
	})
	docChanges := ctr.Changerate()

	if docChanges == nil {
		rightDrDoc.Release()
		return nil, nil
	}
	rewriteOutputLocations(ctr, docChanges, commit.DocumentRewriters)

	return &changeratorResult{
		Changerator: ctr,
		DocChanges:  docChanges,
		RightDrDoc:  rightDrDoc,
	}, nil
}

// Recover in the worker itself. The caller cannot recover a panic that
// crosses a goroutine boundary.
func guardBuild[T any](build func() (T, error)) (result T, err error) {
	defer func() {
		if value := recover(); value != nil {
			if cause, ok := value.(error); ok {
				err = fmt.Errorf("build panic: %w", cause)
			} else {
				err = fmt.Errorf("build panic: %v", value)
			}
		}
	}()
	return build()
}

func buildComparisonModels(parallel, skip bool, original func() (*libopenapi.DocumentModel[high.Document], error), graph func() *drModel.DrDocument) (*libopenapi.DocumentModel[high.Document], *drModel.DrDocument, error) {
	var right *drModel.DrDocument
	var graphErr error
	buildGraph := func() {
		right, graphErr = guardBuild(func() (*drModel.DrDocument, error) { return graph(), nil })
		if graphErr != nil {
			graphErr = fmt.Errorf("building modified graph: %w", graphErr)
		}
	}
	var workers sync.WaitGroup
	if parallel && !skip {
		workers.Go(buildGraph)
	}
	left, leftErr := guardBuild(original)
	workers.Wait()
	if !parallel && !skip && leftErr == nil && left != nil {
		buildGraph()
	}
	if leftErr != nil || graphErr != nil || left == nil || !skip && right == nil {
		right.Release()
		if leftErr != nil || graphErr != nil {
			return nil, nil, errors.Join(leftErr, graphErr)
		}
		return nil, nil, fmt.Errorf("failed to create DrDocument models")
	}
	return left, right, nil
}

// Both builders leave temporary indexes behind. Only a large heap justifies
// a collection while both models are still live. Do this before the rule lock
// so other comparisons do not wait for us to reclaim space for the diff.
func reclaimLargeBuildScratch() {
	const threshold = 1 << 30
	samples := [...]metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(samples[:])
	if objects := samples[0].Value; objects.Kind() == metrics.KindUint64 && objects.Uint64() >= threshold {
		runtime.GC()
	}
}

func isSelfContainedIdenticalComparison(commit *model.Commit) bool {
	if commit == nil || !commit.Synthetic || len(commit.Data) == 0 || len(commit.OldData) == 0 {
		return false
	}
	if !bytes.Equal(commit.Data, commit.OldData) {
		return false
	}
	return !rootBytesContainExternalRefs(commit.OldData) && !rootBytesContainExternalRefs(commit.Data)
}

func rootBytesContainExternalRefs(spec []byte) bool {
	if len(spec) == 0 {
		return false
	}
	var root yaml.Node
	if err := yaml.Unmarshal(spec, &root); err != nil {
		return true
	}
	return nodeContainsExternalRef(&root)
}

func nodeContainsExternalRef(node *yaml.Node) bool {
	if node == nil {
		return false
	}
	if node.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(node.Content); i += 2 {
			key := node.Content[i]
			value := node.Content[i+1]
			if key != nil && key.Value == "$ref" && value != nil && value.Kind == yaml.ScalarNode {
				if value.Value != "" && !strings.HasPrefix(value.Value, "#") {
					return true
				}
			}
			if nodeContainsExternalRef(value) {
				return true
			}
		}
		return false
	}
	for _, child := range node.Content {
		if nodeContainsExternalRef(child) {
			return true
		}
	}
	return false
}

func rewriteOutputLocations(ctr *changerator.Changerator, docChanges whatChanged.Changed, rewriters []model.DocumentPathRewriter) {
	if len(rewriters) == 0 {
		return
	}
	rewriteDocumentChangeLocations(docChanges, rewriters)
	if ctr != nil {
		rewriteChangedNodeLocations(ctr.ChangedNodes, rewriters)
	}
}

func rewriteDocumentChangeLocations(docChanges whatChanged.Changed, rewriters []model.DocumentPathRewriter) {
	if docChanges == nil {
		return
	}
	for _, change := range docChanges.GetAllChanges() {
		if change == nil || change.Context == nil || change.Context.DocumentLocation == "" {
			continue
		}
		change.Context.DocumentLocation = rewriteDocumentLocation(change.Context.DocumentLocation, rewriters)
	}
}

func rewriteChangedNodeLocations(nodes []*v3.Node, rewriters []model.DocumentPathRewriter) {
	if len(nodes) == 0 {
		return
	}
	seen := make(map[*v3.Node]struct{}, len(nodes))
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
			node.Origin.AbsoluteLocation = rewriteDocumentLocation(node.Origin.AbsoluteLocation, rewriters)
			node.Origin.AbsoluteLocationValue = rewriteDocumentLocation(node.Origin.AbsoluteLocationValue, rewriters)
		}
		node.OriginLocation = rewriteDocumentLocation(node.OriginLocation, rewriters)
		for _, changed := range node.GetChanges() {
			for _, change := range changed.GetAllChanges() {
				if change == nil || change.Context == nil {
					continue
				}
				change.Context.DocumentLocation = rewriteDocumentLocation(change.Context.DocumentLocation, rewriters)
			}
		}
		for _, change := range node.RenderedChanges {
			if change == nil || change.Context == nil {
				continue
			}
			change.Context.DocumentLocation = rewriteDocumentLocation(change.Context.DocumentLocation, rewriters)
		}
		for _, change := range node.CleanedChanged {
			if change == nil || change.Context == nil {
				continue
			}
			change.Context.DocumentLocation = rewriteDocumentLocation(change.Context.DocumentLocation, rewriters)
		}

		for _, child := range node.Children {
			walk(child)
		}
	}
	for _, node := range nodes {
		walk(node)
	}
}

func rewriteDocumentLocation(raw string, rewriters []model.DocumentPathRewriter) string {
	if raw == "" {
		return raw
	}
	for _, rewrite := range rewriters {
		if rewrite == nil {
			continue
		}
		rewritten := rewrite(raw)
		if rewritten != raw {
			return rewritten
		}
	}
	return raw
}

func modelBuildError(side, label string, err error) error {
	if label == "" {
		return fmt.Errorf("building %s model: %w", side, err)
	}
	return fmt.Errorf("building %s model '%s': %w", side, label, err)
}

func commitSourceLabel(commit *model.Commit, modified bool) string {
	if commit == nil {
		return ""
	}
	if modified {
		if commit.ModifiedSource != "" {
			return commit.ModifiedSource
		}
		if commit.FilePath != "" {
			return commit.FilePath
		}
		return ""
	}
	if commit.OriginalSource != "" {
		return commit.OriginalSource
	}
	if commit.FilePath != "" {
		return commit.FilePath
	}
	return ""
}

func commitContextLabel(commit *model.Commit) string {
	if commit == nil {
		return ""
	}
	if commit.Synthetic {
		switch {
		case commit.OriginalSource != "" && commit.ModifiedSource != "":
			return fmt.Sprintf("comparison '%s' -> '%s'", commit.OriginalSource, commit.ModifiedSource)
		case commit.ModifiedSource != "":
			return fmt.Sprintf("comparison '%s'", commit.ModifiedSource)
		case commit.OriginalSource != "":
			return fmt.Sprintf("comparison '%s'", commit.OriginalSource)
		}
	}
	if commit.Hash != "" && commit.FilePath != "" {
		return fmt.Sprintf("commit %s (%s)", commit.Hash, commit.FilePath)
	}
	if commit.Hash != "" {
		return fmt.Sprintf("commit %s", commit.Hash)
	}
	if commit.FilePath != "" {
		return fmt.Sprintf("file '%s'", commit.FilePath)
	}
	return ""
}

func wrapCommitError(commit *model.Commit, err error) error {
	if err == nil {
		return nil
	}
	if label := commitContextLabel(commit); label != "" {
		return fmt.Errorf("%s: %w", label, err)
	}
	return err
}

func emitCommitWarning(commit *model.Commit, err error) {
	if wrapped := wrapCommitError(commit, err); wrapped != nil {
		fmt.Fprintf(os.Stderr, "warning: %s\n", wrapped)
	}
}
