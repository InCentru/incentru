// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"bufio"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/fileutil"
)

// Kinds of noticed change. Every kind of thing can be added, removed, change state or have a
// key fact change; people can also be turned off or on, be given or lose admin rights, and
// change groups or roles.
const (
	Added         = "added"
	Removed       = "removed"
	StateChanged  = "state_changed"
	FactChanged   = "fact_changed"
	TurnedOff     = "turned_off"
	TurnedOn      = "turned_on"
	AdminGiven    = "admin_given"
	AdminTaken    = "admin_taken"
	GroupsChanged = "groups_changed"
	RolesChanged  = "roles_changed"
)

const (
	changesFile = "changes"
	ownFile     = "own"
	// changesMax is the size at which the changes file moves to changes.1 and starts afresh.
	changesMax = 4 << 20
	// KeepChanges is how long noticed changes are kept; KeepOwn how long incentru remembers the
	// changes it made itself, longer than the longest time between two reads of a list.
	KeepChanges = 180 * 24 * time.Hour
	KeepOwn     = contract.MaxIndexEvery + 24*time.Hour
)

// Event is a change noticed in a system between two refreshes.
type Event struct {
	ID       string    `json:"id"`
	Time     time.Time `json:"time"`
	Conn     string    `json:"conn"`
	ConnName string    `json:"conn_name"`
	Kind     string    `json:"kind"`
	Item     EventItem `json:"item"`
	// Fact is the label of the fact that changed; Before and After its values, or the state's.
	Fact    string   `json:"fact,omitempty"`
	Before  string   `json:"before,omitempty"`
	After   string   `json:"after,omitempty"`
	Added   []string `json:"added,omitempty"`
	Removed []string `json:"removed,omitempty"`
	// Own says incentru made the change itself.
	Own bool `json:"own,omitempty"`
}

// EventItem is the thing an event is about.
type EventItem struct {
	// Kind is the thing's kind: person, group, order and so on.
	Kind string `json:"kind"`
	// Entry is the record's Entry: the label of the index entry it came from, when that is not
	// the first entry of its kind.
	Entry string `json:"entry,omitempty"`
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
	Email string `json:"email,omitempty"`
	Login string `json:"login,omitempty"`
}

// Diff lists what changed from prev to next, one connection's snapshots. A thing is seen as
// removed only when next read the whole list of its entry, which whole says of a kind and an
// entry. There is nothing to compare on the first snapshot, nor for a kind the previous
// snapshot did not list.
func Diff(prev, next *Snapshot, whole func(kind, entry string) bool, now time.Time) []Event {
	if prev == nil || next == nil {
		return nil
	}
	var out []Event
	ev := func(kind string, item EventItem, e Event) {
		e.ID, e.Time, e.Conn, e.ConnName, e.Kind, e.Item = newID(), now, next.Conn, next.ConnName, kind, item
		out = append(out, e)
	}
	facts := func(item EventItem, before, after []Fact) {
		for _, f := range after {
			if b := FactValue(before, f.Label); b != f.Value {
				ev(FactChanged, item, Event{Fact: f.Label, Before: b, After: f.Value})
			}
		}
		for _, f := range before {
			if FactValue(after, f.Label) == "" && f.Value != "" {
				ev(FactChanged, item, Event{Fact: f.Label, Before: f.Value})
			}
		}
	}
	hadGroups := prev.lists(KindGroup, "") || len(prev.Groups) > 0
	if prev.lists(KindPerson, "") || len(prev.Accounts) > 0 {
		pg, ng := map[string][]string{}, map[string][]string{}
		if hadGroups {
			pg, ng = membership(prev), membership(next)
		}
		old := map[string]*Account{}
		for i := range prev.Accounts {
			old[prev.Accounts[i].ID] = &prev.Accounts[i]
		}
		seen := map[string]bool{}
		for i := range next.Accounts {
			a := &next.Accounts[i]
			seen[a.ID] = true
			item := accountItem(a)
			b := old[a.ID]
			if b == nil {
				ev(Added, item, Event{})
				continue
			}
			switch {
			case a.Off && !b.Off:
				ev(TurnedOff, item, Event{})
			case !a.Off && b.Off && a.On() != nil:
				ev(TurnedOn, item, Event{})
			}
			switch {
			case a.Admin && !b.Admin:
				ev(AdminGiven, item, Event{})
			case !a.Admin && b.Admin && a.AdminFlag() != nil:
				ev(AdminTaken, item, Event{})
			}
			if add, rem := setDiff(union2(b.Groups, pg[b.ID]), union2(a.Groups, ng[a.ID])); len(add)+len(rem) > 0 {
				ev(GroupsChanged, item, Event{Added: add, Removed: rem})
			}
			if add, rem := setDiff(b.Roles, a.Roles); len(add)+len(rem) > 0 {
				ev(RolesChanged, item, Event{Added: add, Removed: rem})
			}
			facts(item, b.Facts, a.Facts)
		}
		if whole(KindPerson, "") {
			for i := range prev.Accounts {
				if a := &prev.Accounts[i]; !seen[a.ID] {
					ev(Removed, accountItem(a), Event{})
				}
			}
		}
	}
	if hadGroups {
		old := map[string]*Group{}
		for i := range prev.Groups {
			old[prev.Groups[i].ID] = &prev.Groups[i]
		}
		seen := map[string]bool{}
		for i := range next.Groups {
			g := &next.Groups[i]
			seen[g.ID] = true
			item := EventItem{Kind: KindGroup, ID: g.ID, Title: g.Name, Email: g.Email}
			if b := old[g.ID]; b == nil {
				ev(Added, item, Event{})
			} else {
				facts(item, b.Facts, g.Facts)
			}
		}
		if whole(KindGroup, "") {
			for i := range prev.Groups {
				if g := &prev.Groups[i]; !seen[g.ID] {
					ev(Removed, EventItem{Kind: KindGroup, ID: g.ID, Title: g.Name, Email: g.Email}, Event{})
				}
			}
		}
	}
	type key struct{ kind, entry, id string }
	old := map[key]*Record{}
	for i := range prev.Records {
		r := &prev.Records[i]
		old[key{r.Kind, r.Entry, r.ID}] = r
	}
	seen := map[key]bool{}
	for i := range next.Records {
		r := &next.Records[i]
		if !prev.lists(r.Kind, r.Entry) {
			continue
		}
		k := key{r.Kind, r.Entry, r.ID}
		seen[k] = true
		item := EventItem{Kind: r.Kind, Entry: r.Entry, ID: r.ID, Title: r.Title}
		b := old[k]
		if b == nil {
			ev(Added, item, Event{})
			continue
		}
		if b.State != r.State {
			ev(StateChanged, item, Event{Before: b.State, After: r.State})
		}
		facts(item, b.Facts, r.Facts)
	}
	for i := range prev.Records {
		r := &prev.Records[i]
		if !seen[key{r.Kind, r.Entry, r.ID}] && whole(r.Kind, r.Entry) {
			ev(Removed, EventItem{Kind: r.Kind, Entry: r.Entry, ID: r.ID, Title: r.Title}, Event{})
		}
	}
	return out
}

// entryRead says whether s listed the entry (kind, entry) and could read it.
func entryRead(s *Snapshot, kind, entry string) bool {
	if !s.lists(kind, entry) {
		return false
	}
	e := s.entry(kind, entry)
	return e == nil || e.Unread == ""
}

func accountItem(a *Account) EventItem {
	return EventItem{Kind: KindPerson, ID: a.ID, Title: a.Name, Email: cmpOr(a.Email, first(a.AllEmails())), Login: a.Login}
}

// membership is each account's groups by account id, from the groups' member lists.
func membership(s *Snapshot) map[string][]string {
	out := map[string][]string{}
	if len(s.Groups) == 0 {
		return out
	}
	who := map[string]string{}
	for i := range s.Accounts {
		a := &s.Accounts[i]
		for _, k := range append(a.AllEmails(), strings.ToLower(a.ID), strings.ToLower(a.Login)) {
			if k != "" {
				who[k] = a.ID
			}
		}
	}
	for _, g := range s.Groups {
		for _, m := range g.Members {
			if id, ok := who[strings.ToLower(strings.TrimSpace(m))]; ok {
				name := cmpOr(g.Name, g.Email, g.ID)
				if !slices.Contains(out[id], name) {
					out[id] = append(out[id], name)
				}
			}
		}
	}
	return out
}

func union2(a, b []string) []string {
	out := slices.Clone(a)
	for _, x := range b {
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

func setDiff(before, after []string) (added, removed []string) {
	for _, x := range after {
		if !slices.Contains(before, x) {
			added = append(added, x)
		}
	}
	for _, x := range before {
		if !slices.Contains(after, x) {
			removed = append(removed, x)
		}
	}
	return
}

func first(xs []string) string {
	if len(xs) == 0 {
		return ""
	}
	return xs[0]
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// own is a note of a change incentru made: the hashes of the values in its input.
type own struct {
	Time   time.Time `json:"t"`
	Conn   string    `json:"c"`
	Hashes []string  `json:"h"`
}

func hashValue(s string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(s))))
	return hex.EncodeToString(sum[:8])
}

// NoteChange remembers that incentru made a change on the connection, so the next refresh does
// not report it as noticed. It keeps hashes of the input's values, never the values.
func (s *Store) NoteChange(conn string, input []byte) error {
	var v any
	if json.Unmarshal(input, &v) != nil {
		return nil
	}
	var hashes []string
	var walk func(any)
	walk = func(x any) {
		switch t := x.(type) {
		case string:
			if t = strings.TrimSpace(t); t != "" && len(t) <= 256 {
				if h := hashValue(t); !slices.Contains(hashes, h) {
					hashes = append(hashes, h)
				}
			}
		case float64:
			// A whole number, such as an order's or a user's id, as the index writes it.
			if t == math.Trunc(t) && math.Abs(t) < 1<<53 {
				if h := hashValue(strconv.FormatInt(int64(t), 10)); !slices.Contains(hashes, h) {
					hashes = append(hashes, h)
				}
			}
		case []any:
			for _, y := range t {
				walk(y)
			}
		case map[string]any:
			for k, y := range t {
				// The index holds no passwords, so not even a hash of one is kept.
				if !strings.Contains(strings.ToLower(k), "password") {
					walk(y)
				}
			}
		}
	}
	walk(v)
	if len(hashes) == 0 {
		return nil
	}
	return s.appendSealed(ownFile, "incentru-index-own", own{time.Now().UTC(), conn, hashes}, 1<<20, KeepOwn)
}

func (s *Store) owns(since time.Time) []own {
	var out []own
	s.readSealed(ownFile, "incentru-index-own", func(raw []byte) {
		var o own
		if json.Unmarshal(raw, &o) == nil && !o.Time.Before(since) {
			out = append(out, o)
		}
	})
	return out
}

// Keep marks Own the events incentru made itself: those whose connection had a successful change
// in the activity record from since on, and whose thing (its id, address, login or title) is
// among the values of a change incentru noted then. since says of each event from when on the
// change can have been made, and record reads the activity record from a time on. A value the
// thing gained, lost or took on, such as a status or a role, does not count: another thing may
// take on the same value from outside incentru meanwhile, and that change is noticed.
func (s *Store) Keep(events []Event, connName string, record func(from time.Time) []activity.Entry, since func(Event) time.Time) []Event {
	if len(events) == 0 {
		return events
	}
	from := since(events[0])
	for _, e := range events[1:] {
		if t := since(e); t.Before(from) {
			from = t
		}
	}
	var changed time.Time // the last change through incentru
	for _, e := range record(from) {
		if e.Connection == connName && e.Change && e.OK && !e.DryRun {
			changed = later(changed, e.Time)
		}
	}
	if changed.Before(from) {
		return events
	}
	noted := map[string]time.Time{} // when each value was last in a change
	for _, o := range s.owns(from) {
		if o.Conn != events[0].Conn {
			continue
		}
		for _, h := range o.Hashes {
			noted[h] = later(noted[h], o.Time)
		}
	}
	out := make([]Event, 0, len(events))
	for _, e := range events {
		at := since(e)
		for _, v := range []string{e.Item.ID, e.Item.Email, e.Item.Login, e.Item.Title} {
			if v == "" || changed.Before(at) {
				continue
			}
			if t, ok := noted[hashValue(v)]; ok && !t.Before(at) {
				e.Own = true
				break
			}
		}
		out = append(out, e)
	}
	return out
}

// Record appends events to the changes file.
func (s *Store) Record(events []Event) error {
	for _, e := range events {
		if err := s.appendSealed(changesFile, "incentru-index-change", e, changesMax, 0); err != nil {
			return err
		}
	}
	return nil
}

// Events are the noticed changes incentru did not make, from since on, oldest first.
func (s *Store) Events(since time.Time) []Event {
	var out []Event
	for _, e := range s.AllEvents(since, time.Time{}) {
		if !e.Own {
			out = append(out, e)
		}
	}
	return out
}

// AllEvents are the noticed changes from from on and before to (zero: no end), incentru's own
// included, oldest first.
func (s *Store) AllEvents(from, to time.Time) []Event {
	from = later(from, time.Now().Add(-KeepChanges))
	var out []Event
	for _, name := range []string{changesFile + ".1", changesFile} {
		s.readSealed(name, "incentru-index-change", func(raw []byte) {
			var e Event
			if json.Unmarshal(raw, &e) == nil && !e.Time.Before(from) && (to.IsZero() || e.Time.Before(to)) {
				out = append(out, e)
			}
		})
	}
	return out
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// appendSealed adds v to the file as one sealed line. When the file passes max, it moves to
// name.1 (keep is 0), or is rewritten with the lines younger than keep.
func (s *Store) appendSealed(name, secret string, v any, max int64, keep time.Duration) error {
	if err := s.ensure(); err != nil {
		return err
	}
	unlock, err := fileutil.Lock(filepath.Join(s.dir(), name+".lock"))
	if err != nil {
		return err
	}
	defer unlock()
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	ref, err := s.Env.Put(secret, string(raw))
	if err != nil {
		return err
	}
	path := filepath.Join(s.dir(), name)
	if info, err := os.Stat(path); err == nil && info.Size() > max {
		if keep == 0 {
			if err := os.Rename(path, path+".1"); err != nil {
				return err
			}
		} else {
			var lines []string
			cut := time.Now().Add(-keep)
			s.readSealedLines(name, secret, func(line string, plain []byte) {
				var t struct {
					Time time.Time `json:"t"`
				}
				if json.Unmarshal(plain, &t) == nil && t.Time.After(cut) {
					lines = append(lines, line)
				}
			})
			if err := fileutil.WriteAtomic(s.dir(), name, []byte(strings.Join(append(lines, ""), "\n")), 0o600); err != nil {
				return err
			}
		}
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(ref + "\n")
	return errors.Join(err, f.Close())
}

func (s *Store) readSealed(name, secret string, f func([]byte)) {
	s.readSealedLines(name, secret, func(_ string, plain []byte) { f(plain) })
}

func (s *Store) readSealedLines(name, secret string, f func(line string, plain []byte)) {
	file, err := os.Open(filepath.Join(s.dir(), name))
	if errors.Is(err, fs.ErrNotExist) || err != nil {
		return
	}
	defer file.Close()
	sc := bufio.NewScanner(file)
	sc.Buffer(make([]byte, 0, 4096), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		got, plain, err := s.Env.Get(line)
		if err != nil || got != secret {
			continue
		}
		f(line, []byte(plain))
	}
}
