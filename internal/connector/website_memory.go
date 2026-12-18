// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import "time"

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

// recall reads what is remembered under key; nothing remembered is an empty memory.
func (w Website) recall(key string) siteMemory {
	var m siteMemory
	recallJSON(w.Dir, "website", key, &m)
	return m
}

// remember writes m under key.
func (w Website) remember(key string, m siteMemory) error {
	return rememberJSON(w.Dir, "website", key, m)
}
