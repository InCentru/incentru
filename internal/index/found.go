// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/fileutil"
)

// Asking a system for a name. What it has and its list does not is kept beside the snapshot and
// laid over it when it is read, until a later read of the list settles whether it is there. A
// refresh that is under way at the same time therefore neither waits nor loses it.

const (
	foundExt  = ".found"
	foundLock = "found.lock"
	// maxFound is how many things found by name are kept for a connection, and maxFoundAge how long
	// one is that no later read of its list settles, as when the list was cut before it.
	maxFound    = 1000
	maxFoundAge = 30 * 24 * time.Hour
)

// foundThings are the things of a connection found by asking its system.
type foundThings struct {
	// Things holds them, with the names of the connection, its kinds and its entries.
	Things Snapshot `json:"things"`
	// When says of each, by thingKey, when it was found and made.
	When map[string]foundWhen `json:"when"`
}

type foundWhen struct {
	Found time.Time `json:"found"`
	Made  time.Time `json:"made,omitzero"`
}

func thingKey(kind, entry, id string) string { return kind + "\x00" + entry + "\x00" + id }

func foundName(conn string) string { return "incentru-found:" + conn }

// Asked is what a system answered when it was asked for a name.
type Asked struct {
	// Found counts the things it named that a search for the same words finds, and New those of
	// them its list did not have.
	Found, New int
}

// Ask asks c's system for what q names, one question for each entry that says how, and puts what
// its list does not have yet into the list. sees leaves out the entries it says no to. The error is
// the first question's that failed; what the others gave counts all the same.
func (r *Refresher) Ask(ctx context.Context, c Conn, q string, sees func(k *contract.IndexKind) bool) (Asked, error) {
	q = strings.Join(strings.Fields(q), " ")
	got := foundThings{When: map[string]foundWhen{},
		Things: Snapshot{Format: snapFormat, Conn: c.ID, ConnName: c.Name, Connector: c.Connector, Labels: map[string]string{}}}
	words := tokens(q)
	read := func(ctx context.Context, action string, input map[string]any) (map[string]any, error) {
		return r.Read(ctx, c, action, input)
	}
	var failed error
	for i := range c.Spec.Kinds {
		k, entry := &c.Spec.Kinds[i], entryOf(c.Spec.Kinds, i)
		got.Things.Entries = append(got.Things.Entries, SnapshotEntry{Kind: k.Kind, Label: k.Label, Unread: notRead})
		if _, ok := got.Things.Labels[k.Kind]; !ok {
			got.Things.Labels[k.Kind] = k.Label
		}
		if k.Find == nil || !sees(k) {
			continue
		}
		rows, err := connector.FindIndex(ctx, k, c.Config, q, read)
		if ctx.Err() != nil {
			failed = cmp.Or(failed, context.Cause(ctx))
			break
		}
		if err != nil {
			failed = cmp.Or(failed, err)
			continue
		}
		add(&got.Things, k, entry, rows, false, nil)
		now := r.now()
		for _, row := range rows {
			got.When[thingKey(k.Kind, entry, text(row.Fields["id"]))] = foundWhen{Found: now, Made: when(row.Fields["created"])}
		}
	}
	// A system may understand a name more widely than a search of the lists does, or not at all.
	got.keep(func(_ string, texts []string) bool { return named(words, texts) })
	res := Asked{Found: got.Things.Size()}
	if res.Found == 0 {
		return res, failed
	}
	var err error
	if res.New, err = r.Store.keepFound(&got); err != nil {
		return res, err
	}
	return res, failed
}

// named reports whether each of words starts a word of texts, as a search of the lists asks.
func named(words, texts []string) bool {
	var has []string
	for _, t := range texts {
		has = append(has, tokens(t)...)
	}
	return len(words) > 0 && !slices.ContainsFunc(words, func(w string) bool {
		return !slices.ContainsFunc(has, func(h string) bool { return strings.HasPrefix(h, w) })
	})
}

func (a *Account) texts() []string { return append([]string{a.Name, a.Login, a.ID}, a.AllEmails()...) }

func (g *Group) texts() []string { return []string{g.Name, g.Email, g.ID} }

func (r *Record) texts() []string { return []string{r.Title, r.ID} }

// keep leaves only the things that wanted says yes to, by thingKey and the texts a search reads.
func (f *foundThings) keep(wanted func(key string, texts []string) bool) {
	s, left := &f.Things, map[string]foundWhen{}
	stays := func(key string, texts []string) bool {
		at, ok := f.When[key]
		if _, twice := left[key]; !ok || twice || !wanted(key, texts) {
			return false
		}
		left[key] = at
		return true
	}
	s.Accounts = slices.DeleteFunc(s.Accounts, func(a Account) bool { return !stays(thingKey(KindPerson, "", a.ID), a.texts()) })
	s.Groups = slices.DeleteFunc(s.Groups, func(g Group) bool { return !stays(thingKey(KindGroup, "", g.ID), g.texts()) })
	s.Records = slices.DeleteFunc(s.Records, func(r Record) bool { return !stays(thingKey(r.Kind, r.Entry, r.ID), r.texts()) })
	f.When = left
}

// names are the texts of the snapshot's things by thingKey.
func (s *Snapshot) names() map[string][]string {
	out := make(map[string][]string, s.Size())
	for i := range s.Accounts {
		out[thingKey(KindPerson, "", s.Accounts[i].ID)] = s.Accounts[i].texts()
	}
	for i := range s.Groups {
		out[thingKey(KindGroup, "", s.Groups[i].ID)] = s.Groups[i].texts()
	}
	for i := range s.Records {
		r := &s.Records[i]
		out[thingKey(r.Kind, r.Entry, r.ID)] = r.texts()
	}
	return out
}

func (s *Store) lockFound() (func(), error) {
	if err := s.ensure(); err != nil {
		return nil, err
	}
	return fileutil.Lock(filepath.Join(s.dir(), foundLock))
}

// loadFound reads what was found for the connection; nil when that is nothing.
func (s *Store) loadFound(conn string) (*foundThings, error) {
	b, err := os.ReadFile(filepath.Join(s.dir(), conn+foundExt))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f foundThings
	if err := s.open(foundName(conn), b, &f); err != nil {
		return nil, err
	}
	return &f, nil
}

func (s *Store) saveFound(f *foundThings) error {
	conn := f.Things.Conn
	if len(f.When) == 0 {
		if err := os.Remove(filepath.Join(s.dir(), conn+foundExt)); !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	b, err := s.seal(foundName(conn), f)
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(s.dir(), conn+foundExt, b, 0o600)
}

// keepFound adds what the connection's list does not have, or has under another name, to what was
// found before. It returns how many of the things are not in the list.
func (s *Store) keepFound(got *foundThings) (int, error) {
	unlock, err := s.lockFound()
	if err != nil {
		return 0, err
	}
	defer unlock()
	conn := got.Things.Conn
	listed := map[string][]string{}
	if snap, err := s.Load(conn); err == nil && snap != nil {
		listed = snap.names()
	}
	added := 0
	got.keep(func(key string, texts []string) bool {
		had, ok := listed[key]
		if !ok {
			added++
		}
		return !ok || !slices.Equal(had, texts)
	})
	if len(got.When) == 0 {
		return added, nil
	}
	// What was found before under another key, or is damaged, is found again when it is asked for.
	if old, err := s.loadFound(conn); err == nil && old != nil {
		old.keep(func(key string, _ []string) bool { _, again := got.When[key]; return !again })
		got.Things.Accounts = append(got.Things.Accounts, old.Things.Accounts...)
		got.Things.Groups = append(got.Things.Groups, old.Things.Groups...)
		got.Things.Records = append(got.Things.Records, old.Things.Records...)
		maps.Copy(got.When, old.When)
	}
	if len(got.When) > maxFound {
		last := slices.SortedFunc(maps.Keys(got.When), func(a, b string) int { return got.When[b].Found.Compare(got.When[a].Found) })
		stay := map[string]bool{}
		for _, key := range last[:maxFound] {
			stay[key] = true
		}
		got.keep(func(key string, _ []string) bool { return stay[key] })
	}
	return added, s.saveFound(got)
}

// settleFound drops what a read of the lists that began at start settled: read says of an entry
// whether it was read and whether that was the whole of it. Something in next is in the list now,
// and something a whole list does not have is gone.
func (s *Store) settleFound(next *Snapshot, read func(kind, entry string) (read, whole bool), start time.Time) error {
	if _, err := os.Stat(filepath.Join(s.dir(), next.Conn+foundExt)); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	unlock, err := s.lockFound()
	if err != nil {
		return err
	}
	defer unlock()
	f, err := s.loadFound(next.Conn)
	if f == nil {
		return err
	}
	listed, had := next.names(), len(f.When)
	f.keep(func(key string, _ []string) bool {
		at := f.When[key].Found
		if start.Sub(at) > maxFoundAge {
			return false
		}
		if !at.Before(start) {
			return true
		}
		part := strings.SplitN(key, "\x00", 3)
		was, whole := read(part[0], part[1])
		_, in := listed[key]
		return !was || !in && !whole
	})
	if len(f.When) == had {
		return nil
	}
	return s.saveFound(f)
}

// Known are the connections with a list or with things found by asking, and when either last
// changed.
func (s *Store) Known() map[string]time.Time { return s.stamps(snapExt, foundExt) }

// Current is the connection's snapshot with what was found by asking its system laid over it; nil
// when there is neither.
func (s *Store) Current(conn string) (*Snapshot, error) {
	// What was found is read first: a refresh takes something out of it only once the list has it.
	f, ferr := s.loadFound(conn)
	snap, err := s.Load(conn)
	if err != nil {
		return nil, err
	}
	if ferr != nil || f == nil {
		return snap, nil
	}
	if snap == nil {
		snap = &Snapshot{Format: snapFormat, Conn: conn, ConnName: f.Things.ConnName, Connector: f.Things.Connector,
			Labels: f.Things.Labels, Entries: f.Things.Entries}
	}
	snap.lay(f)
	return snap, nil
}

// lay puts what was found into s. Something the list has keeps what the list says of it, but for
// what it is called.
func (s *Snapshot) lay(f *foundThings) {
	s.found = map[string]time.Time{}
	at := map[string]int{}
	for i := range s.Accounts {
		at[thingKey(KindPerson, "", s.Accounts[i].ID)] = i
	}
	for i := range s.Groups {
		at[thingKey(KindGroup, "", s.Groups[i].ID)] = i
	}
	for i := range s.Records {
		at[thingKey(s.Records[i].Kind, s.Records[i].Entry, s.Records[i].ID)] = i
	}
	isNew := func(key string) (int, bool) {
		i, ok := at[key]
		if !ok {
			s.found[key] = f.When[key].Made
		}
		return i, !ok
	}
	for _, a := range f.Things.Accounts {
		if i, add := isNew(thingKey(KindPerson, "", a.ID)); add {
			s.Accounts = append(s.Accounts, a)
		} else {
			had := &s.Accounts[i]
			had.Name, had.Login, had.Email, had.Emails = a.Name, a.Login, a.Email, a.Emails
		}
	}
	for _, g := range f.Things.Groups {
		if i, add := isNew(thingKey(KindGroup, "", g.ID)); add {
			s.Groups = append(s.Groups, g)
		} else {
			s.Groups[i].Name, s.Groups[i].Email = g.Name, g.Email
		}
	}
	for _, r := range f.Things.Records {
		if i, add := isNew(thingKey(r.Kind, r.Entry, r.ID)); add {
			s.Records = append(s.Records, r)
		} else {
			s.Records[i].Title = r.Title
		}
	}
}

// New reports whether the thing was found by asking the system and is not in its list yet, and when
// it was made, zero when the system does not say.
func (s *Snapshot) New(kind, entry, id string) (made time.Time, ok bool) {
	made, ok = s.found[thingKey(kind, entry, id)]
	return made, ok
}
