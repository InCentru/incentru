// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/connector"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

const (
	// DefaultEvery is how often the index refreshes when the settings do not say.
	DefaultEvery = 15 * time.Minute
	// DefaultLimit is the most things kept per connection when its settings do not say.
	DefaultLimit = 50_000
	// fullEvery is how old the last full refresh may be before an incremental one is not enough.
	fullEvery = 2 * time.Hour
	// maxGroupsWithMembers is how many groups' members one refresh lists with a members action.
	maxGroupsWithMembers = 500
	// overlap is how far back an incremental refresh and the activity check reach before the
	// previous refresh, so nothing falls between two.
	overlap = 5 * time.Minute
)

// Conn is a connection as the refresher sees it.
type Conn struct {
	ID        string
	Name      string
	Connector string
	// Config is the connection's settings without its secrets.
	Config map[string]any
	// Spec is what to list: the connector's index section, or the connection's own.
	Spec  *contract.Index
	Off   bool
	Limit int
	// Category is the connector's, such as directory or shop.
	Category string
	// Directory says the system may be the main list of people, so the people who go missing
	// from it are remembered.
	Directory bool
}

// Refresher keeps the index current: every Every, and when asked.
type Refresher struct {
	Store *Store
	// Activity is the directory of the activity record, which tells changes made through
	// incentru apart.
	Activity string
	// Conns lists the connections as they are now.
	Conns func() ([]Conn, error)
	// Read runs a read action on a connection.
	Read func(ctx context.Context, c Conn, action string, input map[string]any) (map[string]any, error)
	// Every is how often to refresh; 0 means DefaultEvery. It is read at each tick.
	Every func() time.Duration
	Log   *slog.Logger
	Now   func() time.Time
}

func (r *Refresher) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now().UTC()
}

func (r *Refresher) every() time.Duration {
	if r.Every != nil {
		if d := r.Every(); d > 0 {
			return d
		}
	}
	return DefaultEvery
}

func (r *Refresher) log() *slog.Logger {
	if r.Log != nil {
		return r.Log
	}
	return slog.New(slog.DiscardHandler)
}

// Run refreshes every connection that is due, now and then every minute, until ctx ends. A
// refresh another process is running is left to it.
func (r *Refresher) Run(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		if err := r.refresh(ctx, "", true); err != nil && !errors.Is(err, ErrBusy) && ctx.Err() == nil {
			r.log().Warn("the index could not refresh", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Refresh refreshes the connection called name now, or every connection when name is "". It
// returns ErrBusy when a refresh is running already.
func (r *Refresher) Refresh(ctx context.Context, name string) error {
	return r.refresh(ctx, name, false)
}

func (r *Refresher) refresh(ctx context.Context, name string, dueOnly bool) error {
	unlock, err := r.Store.TryLock()
	if err != nil {
		return err
	}
	defer unlock()
	conns, err := r.Conns()
	if err != nil {
		return err
	}
	ids := map[string]bool{}
	found := name == ""
	for _, c := range conns {
		ids[c.ID] = true
		if name != "" && c.Name != name {
			continue
		}
		found = true
		st := r.Store.Statuses()[c.ID]
		switch {
		case c.Off:
			r.setStatus(c, st, StateOff, "")
			continue
		case c.Spec == nil || len(c.Spec.Kinds) == 0:
			r.setStatus(c, st, StateUnsupported, "")
			continue
		case dueOnly && st.State != StateFailed && !st.Last.IsZero() && r.now().Sub(st.Last) < r.every():
			continue
		case dueOnly && st.State == StateFailed && r.now().Sub(st.Tried) < r.every():
			continue
		}
		if err := r.refreshOne(ctx, c); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			r.log().Warn("a system could not be indexed", "connection", c.Name, "error", err)
		}
	}
	if !found {
		return fmt.Errorf("there is no system called %q", name)
	}
	if name == "" {
		for _, id := range r.staleSnapshots(ids) {
			_ = r.Store.Remove(id)
		}
		_ = r.Store.KeepStatuses(ids)
		_ = r.Store.keepAccess(ids)
	}
	return nil
}

func (r *Refresher) staleSnapshots(ids map[string]bool) []string {
	var out []string
	for id := range r.Store.Stamps() {
		if !ids[id] {
			out = append(out, id)
		}
	}
	return out
}

func (r *Refresher) setStatus(c Conn, st Status, state, errText string) {
	st.Conn, st.Name, st.State, st.Error, st.Limit = c.ID, c.Name, state, errText, c.Limit
	if state != StateRefreshing {
		st.Fetched = 0
	}
	_ = r.Store.SetStatus(st)
}

func (r *Refresher) refreshOne(ctx context.Context, c Conn) error {
	start := r.now()
	prev, err := r.Store.Load(c.ID)
	if err != nil {
		prev = nil // a snapshot sealed under another key, or damaged: start again
	}
	st := r.Store.Statuses()[c.ID]
	st.Fetched, st.Tried = 0, start
	r.setStatus(c, st, StateRefreshing, "")

	full := prev == nil || prev.Format < snapFormat || start.Sub(prev.LastFull) > fullEvery
	limit := cmp.Or(c.Limit, DefaultLimit)
	next := &Snapshot{Format: snapFormat, Conn: c.ID, ConnName: c.Name, Connector: c.Connector, At: start, Labels: map[string]string{}}
	if !full {
		next.LastFull = prev.LastFull
	}
	read := func(ctx context.Context, action string, input map[string]any) (map[string]any, error) {
		return r.Read(ctx, c, action, input)
	}
	fetched, readable := 0, 0
	type listed struct{ kind, entry string }
	whole := map[listed]bool{} // the entries whose list was read whole, not only what changed
	var refused error
	var unread []UnreadKind
	for i := range c.Spec.Kinds {
		k := &c.Spec.Kinds[i]
		entry := entryOf(c.Spec.Kinds, i)
		if _, ok := next.Labels[k.Kind]; !ok {
			next.Labels[k.Kind] = k.Label
		}
		next.Entries = append(next.Entries, SnapshotEntry{Kind: k.Kind, Label: k.Label})
		var since time.Time
		// An entry the previous refresh did not read is listed whole, so nothing that changed
		// meanwhile is missed.
		incremental := !full && k.Since != nil && entryRead(prev, k.Kind, entry)
		if incremental {
			since = prev.At.Add(-overlap)
		}
		var rows []connector.IndexRow
		before := fetched
		all, err := connector.ListIndex(ctx, k, c.Config, since, read, func(page []connector.IndexRow) bool {
			room := limit - fetched
			if len(page) > room {
				page, next.Partial = page[:max(room, 0)], true
			}
			rows = append(rows, page...)
			fetched += len(page)
			st.Fetched = fetched
			r.setStatus(c, st, StateRefreshing, "")
			return !next.Partial
		})
		if code := refusal(err); code != "" {
			// The connection may not read this entry, or the system does not have it: keep what
			// the previous snapshot had of it and go on with the others.
			fetched = before
			refused = cmp.Or(refused, err)
			next.Entries[len(next.Entries)-1].Unread = code
			unread = append(unread, UnreadKind{Kind: k.Kind, Label: k.Label, Code: code})
			carry(next, prev, k.Kind, entry)
			continue
		}
		if err != nil {
			r.setStatus(c, st, StateFailed, err.Error())
			return err
		}
		readable++
		add(next, k, entry, rows, incremental, prev)
		whole[listed{k.Kind, entry}] = all && !incremental
		if next.Partial {
			break
		}
	}
	if readable == 0 && refused != nil {
		// Every list was refused: the connection's credentials are wrong rather than one
		// permission missing.
		r.setStatus(c, st, StateFailed, refused.Error())
		return refused
	}
	for i := range c.Spec.Kinds {
		k := &c.Spec.Kinds[i]
		if k.Kind != KindGroup || k.Members == nil || unreadEntry(next, KindGroup) {
			continue
		}
		next.MembersUnread = next.MembersUnread || len(next.Groups) > maxGroupsWithMembers
		var had map[string][]string
		for gi := range next.Groups[:min(len(next.Groups), maxGroupsWithMembers)] {
			g := &next.Groups[gi]
			if had != nil {
				g.Members = had[g.ID]
				continue
			}
			members, err := connector.ListMembers(ctx, k.Members, c.Config,
				map[string]any{"id": g.ID, "title": g.Name, "email": g.Email}, read)
			if code := refusal(err); code != "" {
				// Keep the members the previous snapshot had, for this group and the rest.
				had, next.MembersUnread = map[string][]string{}, true
				if prev != nil {
					for _, pg := range prev.Groups {
						had[pg.ID] = pg.Members
					}
				}
				g.Members = had[g.ID]
				unread = append(unread, UnreadKind{Kind: KindGroup, Label: k.Label, Code: code})
				continue
			}
			if err != nil {
				r.setStatus(c, st, StateFailed, err.Error())
				return err
			}
			g.Members = members
		}
	}
	if full && !next.Partial {
		next.LastFull = start
	}
	events := Diff(prev, next, func(kind, entry string) bool { return whole[listed{kind, entry}] }, start)
	if err := r.Store.keepGone(c, prev, next, whole[listed{KindPerson, ""}], start); err != nil {
		r.log().Warn("the people no longer in a system could not be saved", "connection", c.Name, "error", err)
	}
	if len(events) > 0 && prev != nil {
		since := prev.At.Add(-overlap)
		entries, _ := activity.Read(r.Activity, since)
		events = r.Store.Keep(events, c.Name, entries, since)
		if err := r.Store.Record(events); err != nil {
			r.log().Warn("noticed changes could not be saved", "error", err)
		}
	}
	if err := r.Store.Save(next); err != nil {
		r.setStatus(c, st, StateFailed, err.Error())
		return err
	}
	st.People, st.Groups, st.Records = len(next.Accounts), len(next.Groups), len(next.Records)
	st.Last, st.LastFull, st.Partial = start, next.LastFull, next.Partial
	st.TookMS = r.now().Sub(start).Milliseconds()
	st.Unread = unread
	r.setStatus(c, st, StateIdle, "")
	return nil
}

// unreadEntry says whether the snapshot did not read the first entry of kind.
func unreadEntry(s *Snapshot, kind string) bool {
	e := s.entry(kind, "")
	return e == nil || e.Unread != ""
}

// entryOf is the Entry of the records the i-th index entry lists: "" for the first entry of its
// kind, its label for a later one.
func entryOf(kinds []contract.IndexKind, i int) string {
	for j := range i {
		if kinds[j].Kind == kinds[i].Kind {
			return kinds[i].Label
		}
	}
	return ""
}

// refusal is the code of an error with which the system refused a list, permission_denied or
// not_found, or "" for any other error.
func refusal(err error) string {
	var e *connector.Error
	if !errors.As(err, &e) {
		return ""
	}
	switch e.Code {
	case agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED:
		return "permission_denied"
	case agentv2.ErrorCode_ERROR_CODE_NOT_FOUND:
		return "not_found"
	}
	return ""
}

// carry copies what prev had of the entry (kind, entry) into s, for an entry this refresh could
// not read.
func carry(s, prev *Snapshot, kind, entry string) {
	if prev == nil {
		return
	}
	switch kind {
	case KindPerson:
		s.Accounts = append(s.Accounts, prev.Accounts...)
	case KindGroup:
		s.Groups = append(s.Groups, prev.Groups...)
	default:
		for _, r := range prev.Records {
			if r.Kind == kind && r.Entry == entry {
				s.Records = append(s.Records, r)
			}
		}
	}
}

// add puts an entry's rows into the snapshot. An incremental list holds only what changed, so it
// is laid over what the previous snapshot had of that entry.
func add(s *Snapshot, k *contract.IndexKind, entry string, rows []connector.IndexRow, incremental bool, prev *Snapshot) {
	switch k.Kind {
	case KindPerson:
		var got []Account
		for _, r := range rows {
			if a := toAccount(r); a.ID != "" {
				got = append(got, a)
			}
		}
		if incremental {
			got = overlay(prev.Accounts, got, func(a Account) string { return a.ID })
		}
		s.Accounts = append(s.Accounts, got...)
	case KindGroup:
		var got []Group
		for _, r := range rows {
			f := r.Fields
			g := Group{ID: text(f["id"]), Name: text(f["title"]), Email: text(f["email"]), Members: texts(f["members"]), Admin: truth(f["admin"]),
				URL: text(f["url"]), Facts: facts(r)}
			if g.ID != "" {
				got = append(got, g)
			}
		}
		if incremental {
			got = overlay(prev.Groups, got, func(g Group) string { return g.ID })
		}
		s.Groups = append(s.Groups, got...)
	default:
		var got []Record
		for _, r := range rows {
			if rec := toRecord(k.Kind, r); rec.ID != "" {
				rec.Entry = entry
				got = append(got, rec)
			}
		}
		if incremental {
			var same []Record
			for _, x := range prev.Records {
				if x.Kind == k.Kind && x.Entry == entry {
					same = append(same, x)
				}
			}
			got = overlay(same, got, func(r Record) string { return r.ID })
		}
		s.Records = append(s.Records, got...)
	}
}

func overlay[T any](old, changed []T, id func(T) string) []T {
	byID := map[string]int{}
	out := append([]T(nil), old...)
	for i, x := range out {
		byID[id(x)] = i
	}
	for _, x := range changed {
		if i, ok := byID[id(x)]; ok {
			out[i] = x
		} else {
			out = append(out, x)
		}
	}
	return out
}

func toAccount(r connector.IndexRow) Account {
	f := r.Fields
	a := Account{ID: text(f["id"]), Name: text(f["title"]), Email: text(f["email"]), Emails: texts(f["emails"]),
		Login: text(f["login"]), Off: truth(f["off"]), Admin: truth(f["admin"]), Groups: texts(f["groups"]),
		Roles: texts(f["roles"]), LastSignIn: when(f["last_sign_in"]), URL: text(f["url"]), Facts: facts(r)}
	for _, k := range []string{"off", "admin"} {
		if _, ok := f[k]; !ok {
			a.NotKnown = append(a.NotKnown, k)
		}
	}
	if v, ok := f["two_step"]; ok {
		b := truth(v)
		a.TwoStep = &b
	}
	if v, ok := f["outside"]; ok {
		b := truth(v)
		a.Outside = &b
	}
	return a
}

func toRecord(kind string, r connector.IndexRow) Record {
	f := r.Fields
	rec := Record{Kind: kind, ID: text(f["id"]), Title: text(f["title"]), State: text(f["state"]),
		Created: when(f["created"]), Updated: when(f["updated"]), URL: text(f["url"]), Facts: facts(r)}
	if v, ok := f["open"]; ok {
		b := truth(v)
		rec.Open = &b
	}
	for _, l := range r.Links {
		rec.Links = append(rec.Links, Link{Label: l.Label, Kind: l.Kind, Values: l.Values})
	}
	return rec
}

func facts(r connector.IndexRow) []Fact {
	var out []Fact
	for _, f := range r.Facts {
		out = append(out, Fact{Label: f.Label, Value: f.Text})
	}
	return out
}

func text(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	case []any:
		if len(x) > 0 {
			return text(x[0])
		}
		return ""
	}
	return fmt.Sprint(v)
}

func texts(v any) []string {
	var out []string
	switch x := v.(type) {
	case []any:
		for _, y := range x {
			if t := text(y); t != "" && !contains(out, t) {
				out = append(out, t)
			}
		}
	default:
		if t := text(v); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func truth(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		b, _ := strconv.ParseBool(strings.TrimSpace(x))
		return b
	case float64:
		return x != 0
	}
	return false
}

// Time reads a time as systems write it: see when. It is zero when v is not one.
func Time(v any) time.Time { return when(v) }

// when reads a time written as RFC 3339 (with or without a colon in the offset), a date, or seconds or milliseconds since 1970.
func when(v any) time.Time {
	switch x := v.(type) {
	case string:
		x = strings.TrimSpace(x)
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999-0700",
			"2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02"} {
			if t, err := time.Parse(layout, x); err == nil {
				return t.UTC()
			}
		}
		if n, err := strconv.ParseFloat(x, 64); err == nil {
			return when(n)
		}
	case float64:
		if x <= 0 || math.IsInf(x, 0) || math.IsNaN(x) {
			return time.Time{}
		}
		if x > 1e12 {
			return time.UnixMilli(int64(x)).UTC()
		}
		return time.Unix(int64(x), 0).UTC()
	}
	return time.Time{}
}
