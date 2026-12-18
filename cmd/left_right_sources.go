// Copyright 2023-2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/buger/jsonparser"
	"github.com/google/uuid"
	"github.com/pb33f/doctor/terminal"
	"github.com/pb33f/libopenapi/datamodel"
	"github.com/pb33f/libopenapi/index"
	"github.com/pb33f/libopenapi/jsonschema"
	"github.com/pb33f/openapi-changes/git"
	"github.com/pb33f/openapi-changes/model"
)

type comparisonSource struct {
	Display             string
	RootBytes           []byte
	Directory           string
	DocConfig           *datamodel.DocumentConfiguration
	RewriteDocumentPath model.DocumentPathRewriter
	Cleanup             func()
}

func newComparisonDocConfig(opts summaryOpts) *datamodel.DocumentConfiguration {
	docConfig := datamodel.NewDocumentConfiguration()
	docConfig.IgnoreArrayCircularReferences = true
	docConfig.IgnorePolymorphicCircularReferences = true
	docConfig.ExcludeExtensionRefs = !opts.extRefs
	docConfig.Logger = terminal.NewPrettyLogger(&terminal.PrettyHandlerOptions{
		Level:      slog.LevelError,
		TimeFormat: terminal.TimeFormatDateTime,
	})
	if opts.remote {
		docConfig.AllowRemoteReferences = true
	}
	return docConfig
}

func resolveBaseOverride(base string) (string, *url.URL, error) {
	return git.ResolveBaseOverride(base)
}

func resolveComparisonSource(raw string, opts summaryOpts) (comparisonSource, error) {
	if revision, filePath, ok := parseGitRef(raw); ok {
		return resolveGitRefSource(raw, revision, filePath, opts)
	}
	if isHTTPURL(raw) {
		return resolveURLSource(raw, opts)
	}
	return resolveLocalFileSource(raw, opts)
}

func resolveLocalFileSource(raw string, opts summaryOpts) (comparisonSource, error) {
	absPath, err := filepath.Abs(raw)
	if err != nil {
		return comparisonSource{}, fmt.Errorf("cannot resolve file '%s': %w", raw, err)
	}
	bits, err := os.ReadFile(absPath)
	if errors.Is(err, os.ErrNotExist) {
		return comparisonSource{}, fmt.Errorf("cannot open file/repository: '%s': %w", raw, err)
	}
	if err != nil {
		return comparisonSource{}, fmt.Errorf("cannot read file '%s': %w", raw, err)
	}
	if len(bits) == 0 {
		return comparisonSource{}, fmt.Errorf("file '%s' is empty", raw)
	}

	docConfig := newComparisonDocConfig(opts)
	docConfig.AllowFileReferences = true
	docConfig.BasePath = filepath.Dir(absPath)
	docConfig.SpecFilePath = absPath

	if basePathOverride, baseURLOverride, err := resolveBaseOverride(opts.base); err != nil {
		return comparisonSource{}, err
	} else {
		if basePathOverride != "" {
			docConfig.AllowFileReferences = true
			docConfig.BasePath = basePathOverride
		}
		if baseURLOverride != nil {
			docConfig.BaseURL = baseURLOverride
			docConfig.AllowRemoteReferences = true
		}
	}
	if err := attachLazyLocalFS(docConfig); err != nil {
		return comparisonSource{}, err
	}

	return comparisonSource{
		Display:             raw,
		RootBytes:           bits,
		DocConfig:           docConfig,
		RewriteDocumentPath: nil,
		Cleanup:             func() {},
	}, nil
}

func resolveGitRefSource(raw, revision, filePath string, opts summaryOpts) (comparisonSource, error) {
	wd, err := os.Getwd()
	if err != nil {
		return comparisonSource{}, fmt.Errorf("cannot determine working directory: %w", err)
	}

	repoRoot, err := git.GetTopLevel(wd)
	if err != nil {
		return comparisonSource{}, fmt.Errorf(
			"git revision input '%s' requires the current working directory to be inside a git repository: %w",
			raw, err,
		)
	}

	normalizedPath, err := normalizeGitRefPath(repoRoot, filePath)
	if err != nil {
		return comparisonSource{}, err
	}
	rootBytes, err := git.ReadFileAtRevision(repoRoot, revision, normalizedPath)
	if err != nil {
		return comparisonSource{}, err
	}
	if len(rootBytes) == 0 {
		return comparisonSource{}, fmt.Errorf("file '%s' at revision '%s' is empty", normalizedPath, revision)
	}

	basePathOverride, baseURLOverride, err := resolveBaseOverride(opts.base)
	if err != nil {
		return comparisonSource{}, err
	}
	revisionContext, err := git.BuildRevisionDocumentContext(repoRoot, normalizedPath, basePathOverride, baseURLOverride)
	if err != nil {
		return comparisonSource{}, err
	}
	docConfig := newComparisonDocConfig(opts)
	docConfig, err = git.BuildRevisionDocumentConfiguration(revisionContext, revision, docConfig)
	if err != nil {
		return comparisonSource{}, err
	}

	return comparisonSource{
		Display:             raw,
		RootBytes:           rootBytes,
		DocConfig:           docConfig,
		RewriteDocumentPath: revisionContext.DocumentRewriter,
		Cleanup:             func() {},
	}, nil
}

func resolveURLSource(raw string, opts summaryOpts) (comparisonSource, error) {
	display := sanitizeURLLabel(raw)

	resp, err := httpGet(raw)
	if err != nil {
		return comparisonSource{}, fmt.Errorf("error downloading file '%s': %w", display, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return comparisonSource{}, fmt.Errorf("error downloading file '%s': unexpected status %s", display, resp.Status)
	}

	const maxDownloadSize = 100 << 20 // 100 MB
	bits, err := io.ReadAll(io.LimitReader(resp.Body, maxDownloadSize))
	if err != nil {
		return comparisonSource{}, fmt.Errorf("error reading downloaded file '%s': %w", display, err)
	}
	if len(bits) == 0 {
		return comparisonSource{}, fmt.Errorf("downloaded file '%s' is empty", display)
	}

	baseURL, err := url.Parse(raw)
	if err != nil {
		return comparisonSource{}, fmt.Errorf("invalid URL '%s': %w", display, err)
	}
	baseURL.Path = path.Dir(baseURL.Path)
	baseURL.RawQuery = ""
	baseURL.Fragment = ""

	docConfig := newComparisonDocConfig(opts)
	docConfig.BaseURL = baseURL
	docConfig.AllowRemoteReferences = true
	docConfig.UseSchemaQuickHash = true

	if basePathOverride, baseURLOverride, err := resolveBaseOverride(opts.base); err != nil {
		return comparisonSource{}, err
	} else {
		if basePathOverride != "" {
			docConfig.AllowFileReferences = true
			docConfig.BasePath = basePathOverride
		}
		if baseURLOverride != nil {
			docConfig.BaseURL = baseURLOverride
		}
	}
	if err := attachLazyLocalFS(docConfig); err != nil {
		return comparisonSource{}, err
	}

	return comparisonSource{
		Display:             display,
		RootBytes:           bits,
		DocConfig:           docConfig,
		RewriteDocumentPath: nil,
		Cleanup:             func() {},
	}, nil
}

func sanitizeURLLabel(raw string) string {
	if !isHTTPURL(raw) {
		return raw
	}

	parsed, err := url.Parse(raw)
	if err != nil || parsed == nil {
		return raw
	}
	parsed.User = nil
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String()
}

func attachLazyLocalFS(docConfig *datamodel.DocumentConfiguration) error {
	if docConfig == nil || docConfig.BasePath == "" || !docConfig.AllowFileReferences || docConfig.LocalFS != nil {
		return nil
	}

	localFS, err := index.NewLocalFSWithConfig(&index.LocalFSConfig{
		BaseDirectory: docConfig.BasePath,
		IndexConfig: &index.SpecIndexConfig{
			BaseURL:                             docConfig.BaseURL,
			BasePath:                            docConfig.BasePath,
			SpecFilePath:                        docConfig.SpecFilePath,
			AllowRemoteLookup:                   docConfig.AllowRemoteReferences,
			AllowFileLookup:                     true,
			IgnorePolymorphicCircularReferences: docConfig.IgnorePolymorphicCircularReferences,
			IgnoreArrayCircularReferences:       docConfig.IgnoreArrayCircularReferences,
			AvoidCircularReferenceCheck:         docConfig.SkipCircularReferenceCheck,
			UseSchemaQuickHash:                  true,
			Logger:                              docConfig.Logger,
		},
	})
	if err != nil {
		return fmt.Errorf("cannot create local filesystem for base path '%s': %w", docConfig.BasePath, err)
	}
	docConfig.LocalFS = localFS
	return nil
}

func resolveSchemaDirectory(raw string, opts summaryOpts) (comparisonSource, error) {
	directory, err := filepath.Abs(raw)
	if err != nil {
		return comparisonSource{}, err
	}
	base, baseURL, err := resolveBaseOverride(opts.base)
	if err != nil {
		return comparisonSource{}, err
	}
	config := newComparisonDocConfig(opts)
	config.BasePath = directory
	if base != "" {
		config.BasePath = base
	}
	config.BaseURL = baseURL
	config.AllowFileReferences = true
	config.AllowRemoteReferences = opts.remote || baseURL != nil
	return comparisonSource{Display: raw, Directory: directory, DocConfig: config, Cleanup: func() {}}, nil
}

func (s comparisonSource) parse(schema model.SchemaInputOptions) (model.ParsedSpecification, error) {
	if s.Directory == "" {
		return model.ParseInput(s.RootBytes, s.Display, s.DocConfig, schema)
	}
	files := os.DirFS(s.Directory)
	members := make(map[string][]byte)
	err := fs.WalkDir(files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// Tooling and dependency directories hold JSON and YAML that are not schemas.
		if entry.IsDir() && name != "." && (entry.Name() == "node_modules" || strings.HasPrefix(entry.Name(), ".")) {
			return fs.SkipDir
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		switch strings.ToLower(path.Ext(name)) {
		case ".json", ".yaml", ".yml":
			data, err := fs.ReadFile(files, name)
			if err != nil {
				return err
			}
			members[name] = data
		}
		return nil
	})
	if err != nil {
		return model.ParsedSpecification{}, err
	}
	doc, err := jsonschema.LoadCollection(members, s.Directory, s.DocConfig)
	if err != nil {
		return model.ParsedSpecification{}, explainCollectionMember(err, members)
	}
	return model.ParsedSpecification{Schema: doc}, nil
}

// explainCollectionMember adds guidance when the rejected member carries no dialect
// declaration. A schema directory is read whole, so a stray tooling file ends up here.
func explainCollectionMember(err error, members map[string][]byte) error {
	var member *jsonschema.MemberError
	if errors.As(err, &member) && !model.DeclaresSchema(members[member.Name]) {
		return fmt.Errorf("%s does not look like a JSON Schema (it has no Draft 2020-12 $schema declaration); move it out of the directory if it is not one: %w", member.Name, err)
	}
	return err
}

// The version field is a scheduling hint. The native parser still validates
// the document. Keep schema selection and directory reads in source order.
func parallelRootParse(left, right comparisonSource, schema model.SchemaInputOptions) bool {
	if schema.Explicit || left.Directory != "" || right.Directory != "" ||
		len(left.RootBytes)+len(right.RootBytes) < largeDirectInputBytes ||
		left.DocConfig == right.DocConfig || model.DeclaresSchema(right.RootBytes) {
		return false
	}
	data := bytes.TrimSpace(right.RootBytes)
	if len(data) == 0 || data[0] != '{' {
		return false
	}
	version, err := jsonparser.GetString(data, "openapi")
	return err == nil && version != ""
}

func buildLeftRightCommit(left, right comparisonSource, schema model.SchemaInputOptions) (*model.Commit, error) {
	var modified model.ParsedSpecification
	var revisedErr error
	parallel := parallelRootParse(left, right, schema)
	var parsed sync.WaitGroup
	if parallel {
		// Parse only the in-memory API root here. In particular, do not
		// start schema resolution if the original might fail to parse.
		parsed.Go(func() {
			modified, revisedErr = guardBuild(func() (model.ParsedSpecification, error) {
				var revised model.ParsedSpecification
				var err error
				revised.OpenAPI, revised.AsyncAPI, err = model.ParseSpecification(right.RootBytes, right.DocConfig)
				return revised, err
			})
		})
	}
	original, err := guardBuild(func() (model.ParsedSpecification, error) { return left.parse(schema) })
	parsed.Wait()
	if err != nil {
		if parallel {
			modified.Release()
		}
		return nil, fmt.Errorf("unable to parse original document '%s': %w", left.Display, err)
	}
	if !parallel || errors.Is(revisedErr, datamodel.ErrUnsupportedSpecType) {
		modified, revisedErr = guardBuild(func() (model.ParsedSpecification, error) { return right.parse(schema) })
	}
	if revisedErr != nil {
		modified.Release()
		original.Release()
		return nil, fmt.Errorf("unable to parse modified document '%s': %w", right.Display, revisedErr)
	}

	var rewriters []model.DocumentPathRewriter
	if original.Kind() != modified.Kind() {
		original.Release()
		modified.Release()
		return nil, fmt.Errorf("cannot compare %s and %s documents", original.Kind(), modified.Kind())
	}
	if left.RewriteDocumentPath != nil {
		rewriters = append(rewriters, left.RewriteDocumentPath)
	}
	if right.RewriteDocumentPath != nil {
		rewriters = append(rewriters, right.RewriteDocumentPath)
	}

	return &model.Commit{
		Hash:              uuid.New().String()[:6],
		Message:           fmt.Sprintf("Original: %s, Modified: %s", left.Display, right.Display),
		CommitDate:        time.Now(),
		OldData:           left.RootBytes,
		Data:              right.RootBytes,
		OldSchemaDocument: original.Schema,
		SchemaDocument:    modified.Schema,
		OldDocument:       original.OpenAPI,
		Document:          modified.OpenAPI,
		OldAsyncDocument:  original.AsyncAPI,
		AsyncDocument:     modified.AsyncAPI,
		OriginalSource:    left.Display,
		ModifiedSource:    right.Display,
		Synthetic:         true,
		DocumentRewriters: rewriters,
	}, nil
}

func buildLeftRightCommitAndSources(left, right string, opts summaryOpts) (*model.Commit, error) {
	resolve := resolveComparisonSource
	if opts.schema && comparisonMode([]string{left, right}, true) == schemaDirectories {
		resolve = resolveSchemaDirectory
	}
	leftSource, err := resolve(left, opts)
	if err != nil {
		return nil, err
	}
	defer leftSource.Cleanup()

	rightSource, err := resolve(right, opts)
	if err != nil {
		return nil, err
	}
	defer rightSource.Cleanup()

	schema := model.SchemaInputOptions{Explicit: opts.schema}
	if opts.base != "" && !isHTTPURL(opts.base) {
		schema.BasePath = leftSource.DocConfig.BasePath
	}
	commit, err := buildLeftRightCommit(leftSource, rightSource, schema)
	if err != nil {
		return nil, err
	}
	commit.Rules = opts.rules
	commit.SetSpecification()
	return commit, nil
}
