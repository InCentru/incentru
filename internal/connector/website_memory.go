// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/statedir"
)

// siteMemory is what the website checks remember of one site or page between runs. It is kept in
// website/<16 hex digits>.json in the state directory, readable by its owner only.
type siteMemory struct {
	// DNSSeen is true once the DNS watch has run; DNS holds the records it saw.
	DNSSeen bool        `json:"dns_seen,omitempty"`
	DNS     []dnsRecord `json:"dns,omitempty"`
	// BrokenSeen is true once the broken-link watch has run; Broken holds the links it found.
	BrokenSeen bool     `json:"broken_seen,omitempty"`
	Broken     []string `json:"broken,omitempty"`
	// Page is the fingerprint of a watched page's visible text and when it was first seen.
	Page *pageMark `json:"page,omitempty"`
}

type pageMark struct {
	Hash  string    `json:"hash"`
	Since time.Time `json:"since"`
}

func (w Website) memoryDir() string {
	dir := w.Dir
	if dir == "" {
		dir = statedir.Find("", os.Getenv)
	}
	return filepath.Join(dir, "website")
}

func memoryName(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])[:16] + ".json"
}

// recall reads what is remembered under key; nothing remembered is an empty memory.
func (w Website) recall(key string) siteMemory {
	var m siteMemory
	b, err := os.ReadFile(filepath.Join(w.memoryDir(), memoryName(key)))
	if err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

// remember writes m under key.
func (w Website) remember(key string, m siteMemory) error {
	dir := w.memoryDir()
	if err := os.MkdirAll(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(dir, memoryName(key), b, 0o600)
}
