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
	Idle time.Duration

	// making is held while a searcher is built, which takes seconds with many thousands of people,
	// and mu only while kept or ahead is looked at.
	making sync.Mutex
	mu     sync.Mutex
	// kept are the latest searchers, the last used one last: people who may see different things
	// get different ones.
	kept []keptSearcher
	// ahead is set while Recent has a searcher built.
	ahead bool
	// expiry waits to release the searchers, when Idle is set.
	expiry *time.Timer
}

type keptSearcher struct {
	wanted
	s *Searcher
}

// wanted is what a searcher is made of.
type wanted struct {
	key   string           // names all of it
	links string           // names the decisions about who is one person
	kinds map[string]Kinds // the connections, and what may be seen of each
	found map[string]int64 // when something was last found by asking, by connection
}

// serves reports whether a searcher made of w may still answer for next: it shows nothing that
// next does not allow and lacks no decision and nothing found by asking since. Only its lists may
// be older.
func (w wanted) serves(next wanted) bool {
	if w.links != next.links {
		return false
	}
	for id, k := range w.kinds {
		now, ok := next.kinds[id]
		if !ok || (k == nil) != (now == nil) || !maps.Equal(k, now) {
			return false
		}
	}
	for id, at := range next.found {
		if w.found[id] != at {
			return false
		}
	}
	return true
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
	return c.make(c.want(sees))
}

// Recent is SearcherOf without a wait: when only a list changed, it returns the searcher from
// before that change and true, and builds the new one meanwhile.
func (c *Cache) Recent(sees func(conn string) (Kinds, bool)) (s *Searcher, behind bool, err error) {
	w := c.want(sees)
	if s := c.has(w.key); s != nil {
		return s, false, nil
	}
	c.mu.Lock()
	for i := len(c.kept) - 1; i >= 0 && s == nil; i-- {
		if c.kept[i].serves(w) {
			s = c.kept[i].s
		}
	}
	if s != nil && !c.ahead {
		c.ahead = true
		go func() {
			_, _ = c.make(w)
			c.mu.Lock()
			c.ahead = false
			c.mu.Unlock()
		}()
	}
	c.mu.Unlock()
	if s != nil {
		return s, true, nil
	}
	s, err = c.make(w)
	return s, false, err
}

// want is what the searcher over what sees allows is made of now.
func (c *Cache) want(sees func(conn string) (Kinds, bool)) wanted {
	stamps := c.Store.Known()
	w := wanted{kinds: map[string]Kinds{}, found: map[string]int64{}}
	var b strings.Builder
	for _, id := range slices.Sorted(maps.Keys(stamps)) {
		if k, ok := sees(id); ok {
			w.kinds[id] = k
			fmt.Fprintf(&b, "%s@%d", id, stamps[id].UnixNano())
			if k != nil {
				fmt.Fprintf(&b, "%q", slices.Sorted(maps.Keys(k)))
			}
			b.WriteByte(';')
		}
	}
	for id, at := range c.Store.stamps(foundExt) {
		if _, ok := w.kinds[id]; ok {
			w.found[id] = at.UnixNano()
		}
	}
	if info, err := os.Stat(filepath.Join(c.Store.dir(), linksFile)); err == nil {
		w.links = fmt.Sprintf("links@%d", info.ModTime().UnixNano())
	}
	w.key = b.String() + w.links
	return w
}

// has is the kept searcher with the key key, or nil.
func (c *Cache) has(key string) *Searcher {
	c.mu.Lock()
	defer c.mu.Unlock()
	i := slices.IndexFunc(c.kept, func(k keptSearcher) bool { return k.key == key })
	if i < 0 {
		return nil
	}
	k := c.kept[i]
	c.kept = append(slices.Delete(c.kept, i, i+1), k)
	c.expireAfterIdle()
	return k.s
}

// make returns the searcher made of w, and builds it when it is not kept.
func (c *Cache) make(w wanted) (*Searcher, error) {
	if s := c.has(w.key); s != nil {
		return s, nil
	}
	c.making.Lock()
	defer c.making.Unlock()
	if s := c.has(w.key); s != nil {
		return s, nil
	}
	var snaps []*Snapshot
	for _, id := range slices.Sorted(maps.Keys(w.kinds)) {
		s, err := c.Store.Current(id)
		if err != nil || s == nil {
			continue // sealed under another key, or gone since: left out
		}
		snaps = append(snaps, s.Only(w.kinds[id]))
	}
	decisions, err := c.Store.Decisions()
	if err != nil {
		decisions = nil
	}
	s := NewSearcher(snaps, decisions)
	c.mu.Lock()
	defer c.mu.Unlock()
	// The one it takes the place of would only take up memory.
	c.kept = slices.DeleteFunc(c.kept, func(k keptSearcher) bool {
		return len(k.kinds) == len(w.kinds) && maps.EqualFunc(k.kinds, w.kinds, func(a, b Kinds) bool { return (a == nil) == (b == nil) && maps.Equal(a, b) })
	})
	c.kept = append(c.kept, keptSearcher{wanted: w, s: s})
	if len(c.kept) > maxKept {
		c.kept = slices.Delete(c.kept, 0, 1)
	}
	c.expireAfterIdle()
	return s, nil
}

// expireAfterIdle runs with mu held. A timer already waiting for mu must
// leave a more recent lookup's searchers alone.
func (c *Cache) expireAfterIdle() {
	if c.Idle <= 0 {
		return
	}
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
