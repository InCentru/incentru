// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"
)

// Cache keeps the Searchers for the snapshots as they are on disk, and builds one again only when
// a snapshot or a decision changed.
type Cache struct {
	Store *Store
	// Idle, when positive, releases searchers after this long without a lookup.
	Idle   time.Duration
	expiry *time.Timer

	mu sync.Mutex
	// kept are the latest searchers, the last used one last: people who may see different things
	// get different ones.
	kept []keptSearcher
}

type keptSearcher struct {
	key string
	s   *Searcher
}

// maxKept is how many searchers a Cache keeps.
const maxKept = 4

// Kinds are the lists of a connection's index entries somebody may see, by KindKey; nil is all.
type Kinds map[string]bool

// Has reports whether any list of things of kind is among k.
func (k Kinds) Has(kind string) bool {
	if k == nil {
		return true
	}
	for key := range k {
		if strings.HasPrefix(key, kind+"\x00") {
			return true
		}
	}
	return false
}

// KindKey names an index entry in Kinds, and MembersKey the list of a group's members.
func KindKey(kind, label string) string { return kind + "\x00" + label }

// MembersKey is the key in Kinds of the members of the groups of a connection.
const MembersKey = "members"

// Searcher returns the searcher over the snapshots of the connections only allows; nil only
// allows every one.
func (c *Cache) Searcher(only func(conn string) bool) (*Searcher, error) {
	return c.SearcherOf(func(conn string) (Kinds, bool) { return nil, only == nil || only(conn) })
}

// SearcherOf returns the searcher over what sees allows: for a connection, whether it is there at
// all and which kinds of its things.
func (c *Cache) SearcherOf(sees func(conn string) (Kinds, bool)) (*Searcher, error) {
	stamps := c.Store.Stamps()
	ids := slices.Sorted(maps.Keys(stamps))
	var b strings.Builder
	var use []string
	kinds := map[string]Kinds{}
	for _, id := range ids {
		if k, ok := sees(id); ok {
			use = append(use, id)
			kinds[id] = k
			fmt.Fprintf(&b, "%s@%d", id, stamps[id].UnixNano())
			if k != nil {
				fmt.Fprintf(&b, "%q", slices.Sorted(maps.Keys(k)))
			}
			b.WriteByte(';')
		}
	}
	if info, err := os.Stat(filepath.Join(c.Store.dir(), linksFile)); err == nil {
		fmt.Fprintf(&b, "links@%d", info.ModTime().UnixNano())
	}
	key := b.String()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Idle > 0 {
		defer c.expireAfterIdle()
	}
	if i := slices.IndexFunc(c.kept, func(k keptSearcher) bool { return k.key == key }); i >= 0 {
		k := c.kept[i]
		c.kept = append(slices.Delete(c.kept, i, i+1), k)
		return k.s, nil
	}
	var snaps []*Snapshot
	for _, id := range use {
		s, err := c.Store.Load(id)
		if err != nil || s == nil {
			continue // sealed under another key, or gone since: left out
		}
		snaps = append(snaps, s.Only(kinds[id]))
	}
	decisions, err := c.Store.Decisions()
	if err != nil {
		decisions = nil
	}
	s := NewSearcher(snaps, decisions)
	c.kept = append(c.kept, keptSearcher{key: key, s: s})
	if len(c.kept) > maxKept {
		c.kept = slices.Delete(c.kept, 0, 1)
	}
	return s, nil
}

// expireAfterIdle runs with mu held. A timer already waiting for mu must
// leave a more recent lookup's searchers alone.
func (c *Cache) expireAfterIdle() {
	if c.expiry != nil {
		c.expiry.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(c.Idle, func() {
		c.mu.Lock()
		if c.expiry != timer {
			c.mu.Unlock()
			return
		}
		c.expiry = nil
		large := slices.ContainsFunc(c.kept, func(k keptSearcher) bool { return len(k.s.entries) >= 10000 })
		c.kept = nil
		c.mu.Unlock()
		if large {
			// A process waiting for its next call may make no allocations
			// to trigger collection of a large directory.
			debug.FreeOSMemory()
		}
	})
	c.expiry = timer
}

// Shows reports whether the snapshot holds the things of kind that entry of its integration lists;
// members asks about the members of its groups too.
func (s *Snapshot) Shows(kind, entry string, members bool) bool {
	return s.shows == nil || s.shows(kind, entry, members)
}

// Only is the snapshot with the kinds of things somebody may see; it changes s, which nobody else
// has yet.
func (s *Snapshot) Only(kinds Kinds) *Snapshot {
	if kinds == nil {
		return s
	}
	labels := *s // with every entry, for their labels
	labels.Entries = slices.Clone(s.Entries)
	sees := func(kind, entry string) bool { return kinds[KindKey(kind, labels.EntryLabel(kind, entry))] }
	s.shows = func(kind, entry string, members bool) bool {
		return sees(kind, entry) && (!members || kinds[MembersKey])
	}
	people, groups := sees("person", ""), sees("group", "")
	if !people {
		s.Accounts = nil
	}
	if !groups {
		s.Groups = nil
		for i := range s.Accounts {
			s.Accounts[i].Groups = nil
		}
	}
	if !kinds[MembersKey] {
		for i := range s.Groups {
			s.Groups[i].Members = nil
		}
	}
	s.Records = slices.DeleteFunc(s.Records, func(r Record) bool { return !sees(r.Kind, r.Entry) })
	s.Entries = slices.DeleteFunc(s.Entries, func(e SnapshotEntry) bool { return !kinds[KindKey(e.Kind, e.Label)] })
	return s
}
