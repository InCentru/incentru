// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package local

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/InCentru/incentru/internal/fileutil"
)

// ImportsFile holds the control plane's answers to imports. Only `up` writes it; the owner's
// choices stay in DataFile, so each file has a single writer.
const ImportsFile = "imports.json"

// The states ImportStatus reports.
const (
	ImportImported  = "imported"
	ImportUndecided = "undecided"
	ImportDeclined  = "declined"
	ImportRefused   = "refused"
	ImportPending   = "pending"
)

// ImportChoice is the owner's choice about bringing a connection into the organisation OrgID.
type ImportChoice struct {
	OrgID  string `json:"org_id"`
	Import bool   `json:"import"`
	// Personal marks a connection that uses its owner's own credentials, so administrators can
	// replace them with a service account.
	Personal bool      `json:"personal"`
	At       time.Time `json:"at"`
}

// Imports is what the control plane answered, by local connection id, for the organisation
// OrgID.
type Imports struct {
	Version int                      `json:"version"`
	OrgID   string                   `json:"org_id"`
	Done    map[string]ImportOutcome `json:"done"`
}

// ImportOutcome is one answer: a ConnectionID when imported, a Problem when refused.
type ImportOutcome struct {
	ConnectionID string    `json:"connection_id,omitempty"`
	Name         string    `json:"name,omitempty"`
	Problem      string    `json:"problem,omitempty"`
	At           time.Time `json:"at"`
}

// LoadImports reads the answers in dir. Nothing saved yet is empty, not an error.
func LoadImports(dir string) (Imports, error) {
	path := filepath.Join(dir, ImportsFile)
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Imports{Version: fileVersion}, nil
	}
	if err != nil {
		return Imports{}, err
	}
	var im Imports
	if err := json.Unmarshal(raw, &im); err != nil {
		return Imports{}, fmt.Errorf("%s cannot be read: %w", path, err)
	}
	if im.Version != fileVersion {
		return Imports{}, fmt.Errorf("%s was written by another incentru version (format %d, this "+
			"version reads format %d)", path, im.Version, fileVersion)
	}
	return im, nil
}

// SaveImports replaces the answers in dir in one step.
func SaveImports(dir string, im Imports) error {
	im.Version = fileVersion
	raw, err := json.MarshalIndent(im, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(dir, ImportsFile, append(raw, '\n'), 0o600)
}

// ImportStatus tells where c stands with the organisation orgID: "" when orgID is empty (not
// enrolled), otherwise one of the Import* states. Answers and choices for another organisation
// do not count. out is the answer that decided it, if any.
func ImportStatus(c Connection, im Imports, orgID string) (status string, out ImportOutcome) {
	if orgID == "" {
		return "", ImportOutcome{}
	}
	if im.OrgID == orgID {
		out = im.Done[c.ID]
	}
	switch ch := c.Import; {
	case out.ConnectionID != "":
		return ImportImported, out
	case ch == nil || ch.OrgID != orgID:
		return ImportUndecided, ImportOutcome{}
	case !ch.Import:
		return ImportDeclined, ImportOutcome{}
	case out.Problem != "" && !ch.At.After(out.At):
		return ImportRefused, out
	}
	return ImportPending, ImportOutcome{}
}
