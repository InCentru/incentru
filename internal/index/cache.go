// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// Cache keeps a Searcher for the snapshots as they are on disk, and builds it again only when
// a snapshot or a decision changed.
type Cache struct {
	Store *Store

	mu  sync.Mutex
	key string
	s   *Searcher
}

// Searcher returns the searcher over the snapshots of the connections only allows; nil only
// allows every one.
func (c *Cache) Searcher(only func(conn string) bool) (*Searcher, error) {
	stamps := c.Store.Stamps()
	ids := slices.Sorted(maps.Keys(stamps))
	var b strings.Builder
	var use []string
	for _, id := range ids {
		if only == nil || only(id) {
			use = append(use, id)
			fmt.Fprintf(&b, "%s@%d;", id, stamps[id].UnixNano())
		}
	}
	if info, err := os.Stat(filepath.Join(c.Store.dir(), linksFile)); err == nil {
		fmt.Fprintf(&b, "links@%d", info.ModTime().UnixNano())
	}
	key := b.String()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.s != nil && c.key == key {
		return c.s, nil
	}
	var snaps []*Snapshot
	for _, id := range use {
		s, err := c.Store.Load(id)
		if err != nil || s == nil {
			continue // sealed under another key, or gone since: left out
		}
		snaps = append(snaps, s)
	}
	decisions, err := c.Store.Decisions()
	if err != nil {
		decisions = nil
	}
	c.key, c.s = key, NewSearcher(snaps, decisions)
	return c.s, nil
}
