// Copyright 2023-2026 Princess Beef Heavy Industries, LLC / Dave Shanley
// SPDX-License-Identifier: Apache-2.0

package model

import (
	"bytes"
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
	// Occurrences records repeated observations of an identical located edit.
	// A missing count means the edit was observed once.
	Occurrences int `json:"occurrences,omitempty"`
}

// MarshalJSON adds a position-independent impactHash for edits with a semantic path.
func (hc *HashedChange) MarshalJSON() ([]byte, error) {
	changeJson, err := hc.Change.MarshalJSON()

	if err != nil {
		return nil, err
	}

	var data map[string]interface{}

	decoder := json.NewDecoder(bytes.NewReader(changeJson))
	decoder.UseNumber()
	err = decoder.Decode(&data)
	if err != nil {
		return nil, err
	}

	data["changeHash"] = hc.ChangeHash
	if hc.Occurrences > 1 {
		data["occurrences"] = hc.Occurrences
	}
	if hc.Path != "" {
		hash, err := hc.impactHash(data["uses"])
		if err != nil {
			return nil, err
		}
		data["impactHash"] = hash
	}
	if hc.RawPath != "" {
		data["rawPath"] = hc.RawPath
	}

	return json.Marshal(data)
}

// The comparator orders uses by identity. Include the effective outcomes in
// that order and omit line numbers, columns and positional parameter indexes.
// Read the wire fields so reports from older comparators remain valid too.
func (hc *HashedChange) impactHash(uses any) (string, error) {
	list, _ := uses.([]any)
	sites := make([][5]any, 0, len(list))
	for _, entry := range list {
		use, ok := entry.(map[string]any)
		if !ok {
			return "", fmt.Errorf("invalid change use at %s", hc.Path)
		}
		at := use["identity"]
		if at == nil {
			at = use["at"]
		}
		sites = append(sites, [5]any{at, use["flow"], use["effect"], use["breaking"], use["references"]})
	}
	payload, err := json.Marshal([]any{"v1", hc.SchemaResource, hc.Path, hc.Reference, hc.Property, hc.ChangeType,
		hc.Original, hc.New, hc.OriginalEncoded, hc.NewEncoded, sites})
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
