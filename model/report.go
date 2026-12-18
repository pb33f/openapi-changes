// Copyright 2023-2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: Apache-2.0

package model

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/pb33f/libopenapi/what-changed/model"
	"github.com/pb33f/libopenapi/what-changed/reports"
)

// HashedChange keeps the original report hash and optional source path for a flat edit.
type HashedChange struct {
	*model.Change
	ChangeHash string `json:"changeHash,omitempty"`
	RawPath    string `json:"rawPath,omitempty"`
}

// MarshalJSON adds a position-independent impactHash for edits with a semantic path.
func (hc *HashedChange) MarshalJSON() ([]byte, error) {
	row, err := hc.Change.MarshalJSON()
	if err != nil {
		return nil, err
	}
	extra := struct {
		ChangeHash string `json:"changeHash"`
		ImpactHash string `json:"impactHash,omitempty"`
		RawPath    string `json:"rawPath,omitempty"`
	}{ChangeHash: hc.ChangeHash, RawPath: hc.RawPath}
	if hc.Path != "" {
		extra.ImpactHash, err = hc.impactHash()
		if err != nil {
			return nil, err
		}
	}
	fields, err := json.Marshal(extra)
	if err != nil {
		return nil, err
	}
	// Change.MarshalJSON always returns a nonempty object. Append only
	// the report fields so large use lists are encoded once.
	row[len(row)-1] = ','
	return append(row, fields[1:]...), nil
}

// The v1 payload uses stable identities and effective outcomes, independent
// of output detail, source positions, and positional parameter indexes.
func (hc *HashedChange) impactHash() (string, error) {
	uses := hc.GetUses()
	sites := make([][5]any, len(uses))
	for i := range uses {
		u := &uses[i]
		at := u.Identity
		if at == "" {
			at = u.At
		}
		var refs []string
		if len(u.References) > 0 {
			refs = u.References
		}
		sites[i] = [5]any{at, u.Flow, u.Effect, u.Breaking, refs}
	}
	resource := hc.SchemaResource
	if hc.ImplicitSchemaResource {
		resource = ""
	}
	identity := []any{"v1", resource, hc.Path, hc.Reference, hc.Property, hc.ChangeType,
		hc.Original, hc.New, hc.OriginalEncoded, hc.NewEncoded, sites}
	if hc.ParameterIn != "" || hc.TupleIndex != nil {
		identity = append(identity, hc.ParameterIn, hc.TupleIndex)
	}
	payload, err := json.Marshal(identity)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(payload)
	return base64.URLEncoding.EncodeToString(sum[:]), nil
}

func getIntValue(pointer *int) int {
	if pointer == nil {
		return -1
	}

	return *pointer
}

// HashChange sets the legacy source-based identifier used by existing clients.
func (hc *HashedChange) HashChange() {
	var data []byte
	if hc.SchemaResource != "" {
		data, _ = json.Marshal([]string{hc.SchemaResource, hc.Path, hc.Property, hc.Original, hc.New,
			hc.OriginalEncoded, hc.NewEncoded, strconv.Itoa(hc.ChangeType)})
	} else {
		context := hc.Context
		if context == nil {
			context = &model.ChangeContext{}
		}
		data = fmt.Appendf(nil, "%d-%s-%s-%s-%d-%d-%d-%d", hc.ChangeType, hc.Property, hc.Original, hc.New,
			getIntValue(context.OriginalLine), getIntValue(context.OriginalColumn),
			getIntValue(context.NewLine), getIntValue(context.NewColumn))
	}
	sum := sha256.Sum256(data)
	hc.ChangeHash = base64.URLEncoding.EncodeToString(sum[:])
}

type Report struct {
	ID        uint                        `gorm:"primaryKey" json:"-"`
	Summary   map[string]*reports.Changed `gorm:"-" json:"reportSummary"`
	CreatedAt time.Time                   `json:"-"`
	UpdatedAt time.Time                   `json:"-"`
	Commit    *Commit                     `gorm:"foreignKey:ID" json:"commitDetails,omitempty"`
}

type FlatReport struct {
	Specification *ComparisonSpecification    `json:"specification,omitempty"`
	Summary       map[string]*reports.Changed `json:"reportSummary"`
	Changes       []*HashedChange             `json:"changes"`
	OriginalPath  string                      `json:"originalPath,omitempty"`
	ModifiedPath  string                      `json:"modifiedPath,omitempty"`
	DateGenerated string                      `json:"dateGenerated,omitempty"`
	Commit        *Commit                     `gorm:"foreignKey:ID" json:"commitDetails,omitempty"`
}

type HistoricalReportMetaData struct {
	Partial        bool     `json:"partial,omitempty"`
	SkippedCommits []string `json:"skippedCommits,omitempty"`
}

type FlatHistoricalReport struct {
	GitRepoPath   string                    `json:"gitRepoPath"`
	GitFilePath   string                    `json:"gitFilePath"`
	Filename      string                    `json:"filename"`
	DateGenerated string                    `json:"dateGenerated,omitempty"`
	MetaData      *HistoricalReportMetaData `json:"metaData,omitempty"`
	Reports       []*FlatReport             `json:"reports" `
}
