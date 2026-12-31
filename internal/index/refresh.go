// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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
	"github.com/InCentru/incentru/internal/doing"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

const (
	// DefaultEvery is how often the index refreshes when the settings do not say.
	DefaultEvery = 15 * time.Minute
	// DefaultLimit is the most things kept per connection when its settings do not say.
	DefaultLimit = 50_000
	// fullEvery is how old the last whole read of a list may be before reading only what changed is
	// not enough, for a list that does not say how often it is worth reading.
	fullEvery = 2 * time.Hour
	// retryAfter is how long after a failure a list that says how often it is worth reading is
	// tried again, unless that is sooner.
	retryAfter = time.Hour
	// maxGroupsWithMembers is how many groups' members one refresh lists with a members action.
	maxGroupsWithMembers = 500
	// lookEvery is how often Wait looks whether the connections changed.
	lookEvery = 2 * time.Second
	// overlap is how far back an incremental read and the activity check reach before the
	// previous read, so nothing falls between two.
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
	// Changed is when the connections last changed, so that one just added is read within
	// seconds. Without it, that is seen at the next minute.
	Changed func() time.Time
	// KeepValues says the most frequent values of fields may be kept, sealed, to show them to the
	// person. Without it only how many there are is kept.
	KeepValues func() bool
	Log        *slog.Logger
	Now        func() time.Time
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

// Run refreshes every connection that is due, now, every minute and when the connections change,
// until ctx ends. A refresh another process is running is left to it.
func (r *Refresher) Run(ctx context.Context) {
	changed := r.Changed
	if changed == nil {
		changed = func() time.Time { return time.Time{} }
	}
	for {
		seen := changed()
		if err := r.refresh(ctx, "", true); err != nil && !errors.Is(err, ErrBusy) && ctx.Err() == nil {
			r.log().Warn("the index could not refresh", "error", err)
		}
		if !Wait(ctx, changed, seen) {
			return
		}
	}
}

// Wait returns true once changed no longer answers seen, or after a minute, and false when ctx
// ends before that.
func Wait(ctx context.Context, changed func() time.Time, seen time.Time) bool {
	look := time.NewTicker(lookEvery)
	defer look.Stop()
	minute := time.After(time.Minute)
	for {
		select {
		case <-ctx.Done():
			return false
		case <-minute:
			return true
		case <-look.C:
			if !changed().Equal(seen) {
				return true
			}
		}
	}
}

// Refresh reads every list of the connection called name now, or every connection when name is "". It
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
		// A limit changed since the system was last looked through counts at once.
		wait := dueOnly && st.Limit == c.Limit
		switch {
		case c.Off:
			r.setStatus(c, st, StateOff, "")
			continue
		case c.Spec == nil || len(c.Spec.Kinds) == 0:
			r.setStatus(c, st, StateUnsupported, "")
			continue
		case wait && st.State != StateFailed && !st.Last.IsZero() && r.now().Sub(st.Last) < r.every():
			continue
		case wait && st.State == StateFailed && r.now().Sub(st.Tried) < r.every():
			continue
		case dueOnly && !r.due(c, st, r.now()):
			r.settle(c, st)
			continue
		}
		if err := r.refreshOne(ctx, c, dueOnly); err != nil {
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
	for id := range r.Store.Known() {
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

// raised is the connection's limit as it is set now when that is higher than c's, and c's own
// otherwise: a lower one waits for the next refresh, which cuts every list by it.
func (r *Refresher) raised(c Conn) int {
	conns, err := r.Conns()
	if err != nil {
		return c.Limit
	}
	for _, x := range conns {
		if x.ID == c.ID && cmp.Or(x.Limit, DefaultLimit) > cmp.Or(c.Limit, DefaultLimit) {
			return x.Limit
		}
	}
	return c.Limit
}

// refreshOne reads the connection's lists, or with dueOnly those that are due, and keeps what the
// previous snapshot had of the others.
func (r *Refresher) refreshOne(ctx context.Context, c Conn, dueOnly bool) error {
	ctx, job := doing.Start(ctx, r.Store.State, doing.Work{Kind: doing.List, System: c.Name, Automatic: dueOnly})
	defer job.End()

	start := r.now()
	prev, err := r.Store.Load(c.ID)
	if err != nil {
		prev = nil // a snapshot sealed under another key, or damaged: start again
	}
	st := r.Store.Statuses()[c.ID]
	st.Fetched, st.Tried = 0, start
	r.setStatus(c, st, StateRefreshing, "")

	limit := cmp.Or(c.Limit, DefaultLimit)
	var looked time.Time // when the connections had last changed as the limit was looked at
	next := &Snapshot{Format: snapFormat, Conn: c.ID, ConnName: c.Name, Connector: c.Connector, At: start, Labels: map[string]string{}}
	read := func(ctx context.Context, action string, input map[string]any) (map[string]any, error) {
		return r.Read(ctx, c, action, input)
	}
	type listed struct{ kind, entry string }
	var (
		// fetched counts the things in next, asked the lists the system was asked for and gave or
		// refused, readable the lists whose things are known.
		fetched, asked, readable int
		whole                    = map[listed]bool{} // the entries whose list was read whole, not only what changed
		before                   = map[listed]*ListStatus{}
		changesOnly              bool
		refused, failed          error
		unread                   []UnreadKind
		lists                    []ListStatus
		values                   = valuesFile{} // of the lists read whole now
	)
	keepValues := r.KeepValues != nil && r.KeepValues()
	// keep puts what the previous snapshot had of the i-th entry into next.
	keep := func(i int, l ListStatus) {
		k, entry := &c.Spec.Kinds[i], entryOf(c.Spec.Kinds, i)
		e := SnapshotEntry{Kind: k.Kind, Label: k.Label, Unread: notRead}
		if prev != nil && prev.lists(k.Kind, entry) {
			e.Unread = ""
			if pe := prev.entry(k.Kind, entry); pe != nil {
				e.Unread, e.Short = pe.Unread, pe.Short
			}
		}
		next.Entries = append(next.Entries, e)
		if e.Unread == notRead {
			// Without a status the list is due at the next refresh; a failure says when to try again.
			if l.Error != "" {
				lists = append(lists, l)
			}
			return
		}
		if e.Unread != "" {
			carry(next, prev, k.Kind, entry)
		} else {
			// Its things count towards the limit as if they were read now, so the lists after it
			// are cut at the same place in every refresh.
			n, cut := trim(next, k.Kind, carry(next, prev, k.Kind, entry), limit-fetched)
			fetched += n
			l.Cut = l.Cut || cut
			next.Partial = l.Cut
			if l.Error == "" {
				readable++
			}
		}
		if k.Kind == KindGroup && k.Members != nil {
			next.MembersUnread = prev.MembersUnread
		}
		for _, u := range st.Unread {
			if u.Kind == k.Kind && u.Label == k.Label {
				unread = append(unread, u)
			}
		}
		lists = append(lists, l)
	}
	for i := range c.Spec.Kinds {
		if next.Partial {
			break
		}
		k, entry := &c.Spec.Kinds[i], entryOf(c.Spec.Kinds, i)
		if _, ok := next.Labels[k.Kind]; !ok {
			next.Labels[k.Kind] = k.Label
		}
		old := st.List(k)
		before[listed{k.Kind, entry}] = old
		l := ListStatus{Kind: k.Kind, Label: k.Label}
		if old != nil {
			l = *old
		}
		of := listOf(c, k)
		if failed != nil || dueOnly && !r.listDue(old, k, of, prev != nil, start) {
			keep(i, l)
			continue
		}
		// Only what changed is enough when the list was read whole not long ago. An entry the
		// previous refresh did not read is listed whole, so nothing that changed meanwhile is missed.
		incremental := k.Since != nil && prev != nil && entryRead(prev, k.Kind, entry) &&
			l.Of == of && !l.Cut && start.Sub(l.Whole) < wholeEvery(k)
		var since time.Time
		if incremental {
			since = l.Read.Add(-overlap)
		}
		var rows []connector.IndexRow
		counted := newValueCounter()
		room, cut, n, membersRefused := limit-fetched, false, 0, ""
		job.Step(c.Name, k.Kind, 0, 0)
		got, err := connector.ListIndex(ctx, k, c.Config, since, read, func(page []connector.IndexRow) bool {
			if r.Changed != nil {
				if at := r.Changed(); !at.Equal(looked) {
					looked = at
					c.Limit = r.raised(c)
					limit = cmp.Or(c.Limit, DefaultLimit)
					room = limit - fetched
				}
			}
			if left := room - len(rows); len(page) > left {
				page, cut = page[:max(left, 0)], true
			}
			for i := range page {
				if !incremental {
					counted.record(page[i].Raw)
				}
				page[i].Raw = nil
			}
			rows = append(rows, page...)
			st.Fetched = fetched + len(rows)
			job.Progress(len(rows), 0)
			r.setStatus(c, st, StateRefreshing, "")
			return !cut
		})
		if err == nil {
			var over bool
			n, over = trim(next, k.Kind, add(next, k, entry, rows, incremental, prev), room)
			cut = cut || over
			if k.Kind == KindGroup && k.Members != nil {
				if membersRefused, err = listMembers(ctx, c, k.Members, prev, next, read); err != nil {
					next.Groups, next.MembersUnread = nil, false
				}
			}
		}
		if err != nil && doing.Stopped(ctx) {
			err = doing.ErrStopped // the lists read before it are kept
		} else if err != nil && ctx.Err() != nil {
			r.setStatus(c, st, StateFailed, err.Error())
			return err
		}
		l.Tried, l.Error = start, ""
		if of = listOf(c, k); l.Of != of {
			l.Of, l.Whole = of, time.Time{}
		}
		if code := refusal(err); code != "" {
			// The connection may not read this entry, or the system does not have it: keep what
			// the previous snapshot had of it and go on with the others.
			asked++
			refused = cmp.Or(refused, err)
			next.Entries = append(next.Entries, SnapshotEntry{Kind: k.Kind, Label: k.Label, Unread: code})
			unread = append(unread, UnreadKind{Kind: k.Kind, Label: k.Label, Code: code})
			carry(next, prev, k.Kind, entry)
			// Once it can be read again, it is read whole.
			l.Cut, l.Whole, l.Short, l.Given = false, time.Time{}, false, 0
			lists = append(lists, l)
			continue
		}
		if err != nil {
			// The system may be down or out of calls, so nothing more is asked of it now.
			failed, l.Error = err, err.Error()
			keep(i, l)
			continue
		}
		asked++
		readable++
		fetched += n
		// Reading only what changed does not tell that the list is whole now.
		l.Short, l.Given = got.Short || incremental && l.Short, n
		next.Entries = append(next.Entries, SnapshotEntry{Kind: k.Kind, Label: k.Label, Short: l.Short})
		if membersRefused != "" {
			unread = append(unread, UnreadKind{Kind: KindGroup, Label: k.Label, Code: membersRefused})
		}
		l.Read, l.Cut = start, cut
		if incremental {
			changesOnly = true
		} else {
			l.Whole = start
			values[KindKey(k.Kind, entry)] = counted.done(keepValues)
		}
		whole[listed{k.Kind, entry}] = got.Whole && !incremental
		next.Partial = cut
		lists = append(lists, l)
	}
	if readable == 0 && (refused != nil || failed != nil) || asked == 0 && failed != nil {
		// Nothing was read. When every list was refused, the connection's credentials are wrong
		// rather than one permission missing, so that is a failure of each list too.
		err := cmp.Or(failed, refused)
		for i := range lists {
			if l := &lists[i]; l.Tried.Equal(start) && l.Error == "" {
				l.Error = err.Error()
			}
		}
		st.Lists = lists
		r.setStatus(c, st, StateFailed, err.Error())
		return err
	}
	// failing is why a list could not be read when it was last tried, now or in an earlier refresh.
	failing := ""
	for _, l := range lists {
		failing = cmp.Or(failing, l.Error)
	}
	if !changesOnly && !next.Partial && failing == "" {
		next.LastFull = start
	} else if prev != nil {
		next.LastFull = prev.LastFull
	}
	events := Diff(prev, next, func(kind, entry string) bool { return whole[listed{kind, entry}] }, start)
	if err := r.Store.keepGone(c, prev, next, whole[listed{KindPerson, ""}], start); err != nil {
		r.log().Warn("the people no longer in a system could not be saved", "connection", c.Name, "error", err)
	}
	if len(events) > 0 && prev != nil {
		lastRead := func(kind, entry string, removed bool) time.Time {
			l := before[listed{kind, entry}]
			switch {
			case l != nil && removed && !l.Whole.IsZero():
				return l.Whole
			case l != nil && !l.Read.IsZero():
				return l.Read
			}
			return prev.At
		}
		// A change can only have been made since the list that shows it was read before: whole,
		// for a removal.
		events = r.Store.Keep(events, c.Name, func(from time.Time) []activity.Entry {
			entries, _ := activity.Read(r.Activity, from)
			return entries
		}, func(e Event) time.Time {
			at := lastRead(e.Item.Kind, e.Item.Entry, e.Kind == Removed)
			if e.Kind == GroupsChanged {
				if g := lastRead(KindGroup, "", false); g.Before(at) {
					at = g
				}
			}
			return at.Add(-overlap)
		})
		if err := r.Store.Record(events); err != nil {
			r.log().Warn("noticed changes could not be saved", "error", err)
		}
	}
	if err := r.Store.Save(next); err != nil {
		r.setStatus(c, st, StateFailed, err.Error())
		return err
	}
	if err := r.Store.settleFound(next, func(kind, entry string) (bool, bool) {
		all, ok := whole[listed{kind, entry}]
		return ok, all
	}, start); err != nil {
		r.log().Warn("what was found by asking a system could not be settled", "connection", c.Name, "error", err)
	}
	if err := r.Store.saveValues(c, values, keepValues); err != nil {
		r.log().Warn("the counts of field values could not be saved", "connection", c.Name, "error", err)
	}
	st.People, st.Groups, st.Records = len(next.Accounts), len(next.Groups), len(next.Records)
	st.LastFull, st.Partial = next.LastFull, next.Partial
	st.TookMS = r.now().Sub(start).Milliseconds()
	st.Unread, st.Lists = unread, lists
	if failed != nil {
		r.setStatus(c, st, StateFailed, failed.Error())
		return failed
	}
	st.Last = start
	if failing != "" {
		r.setStatus(c, st, StateFailed, failing)
		return nil
	}
	r.setStatus(c, st, StateIdle, "")
	return nil
}

// due says whether any list of the connection is due. Nothing after a list that was cut at the
// limit is ever read, so nothing after it is due.
func (r *Refresher) due(c Conn, st Status, now time.Time) bool {
	_, have := r.Store.Stamps()[c.ID]
	for i := range c.Spec.Kinds {
		k := &c.Spec.Kinds[i]
		l := st.List(k)
		if r.listDue(l, k, listOf(c, k), have, now) {
			return true
		}
		if l.Cut {
			return false
		}
	}
	return false
}

// settle gives a connection with no list due the state its lists are in. A refresh that was
// interrupted leaves it refreshing or failed, and no other may run for days.
func (r *Refresher) settle(c Conn, st Status) {
	state, failing := StateIdle, ""
	for _, l := range st.Lists {
		if failing = cmp.Or(failing, l.Error); failing != "" {
			state = StateFailed
		}
	}
	if st.State != state || st.Limit != c.Limit {
		r.setStatus(c, st, state, failing)
	}
}

// listDue says whether the entry k is worth reading again: always when it does not say how
// often, and otherwise once that time has passed since the system was last asked, when what it
// lists changed (of, see listOf), or when there is no snapshot. l is the list's status, or nil.
func (r *Refresher) listDue(l *ListStatus, k *contract.IndexKind, of string, have bool, now time.Time) bool {
	return !now.Before(listTime(l, k, of, have, r.every()))
}

// listTime is zero when there is no reason to wait for this list.
func listTime(l *ListStatus, k *contract.IndexKind, of string, have bool, every time.Duration) time.Time {
	if k.Interval() == 0 || l == nil || l.Of != of {
		return time.Time{}
	}
	if l.Error != "" {
		return l.Tried.Add(min(k.Interval(), retryAfter))
	}
	if !have {
		return time.Time{}
	}
	return l.Tried.Add(ListEvery(k, every))
}

// NextRead gives the earliest time a scheduled refresh may read a list of c.
// Zero means the next pass can read it now.
func NextRead(c Conn, st Status, every time.Duration, have bool) time.Time {
	if st.Limit != c.Limit {
		return time.Time{}
	}
	earliest := st.Last
	if st.State == StateFailed {
		earliest = st.Tried
	}
	if !earliest.IsZero() {
		earliest = earliest.Add(every)
	}
	var next time.Time
	for i := range c.Spec.Kinds {
		k := &c.Spec.Kinds[i]
		l := st.List(k)
		at := listTime(l, k, listOf(c, k), have, every)
		if at.IsZero() {
			return earliest
		}
		if next.IsZero() || at.Before(next) {
			next = at
		}
		if l.Cut {
			break
		}
	}
	if next.Before(earliest) {
		return earliest
	}
	return next
}

// ListEvery is how often the entry's list is read: as often as it says, but never more often than
// all, the setting for all systems.
func ListEvery(k *contract.IndexKind, all time.Duration) time.Duration { return max(k.Interval(), all) }

// wholeEvery is how old the last whole read of the entry may be before reading only what changed
// is not enough: seven reads of a list that says how often it is worth reading, or as many as fit
// in a week.
func wholeEvery(k *contract.IndexKind) time.Duration {
	every := k.Interval()
	if every <= 0 {
		return fullEvery
	}
	return max(fullEvery, min(7, contract.MaxIndexEvery/every)*every)
}

// listOf is a hash of all that decides what the entry's list holds: when it changes, what was
// read before no longer counts.
func listOf(c Conn, k *contract.IndexKind) string {
	raw, _ := json.Marshal([]any{snapFormat, cmp.Or(c.Limit, DefaultLimit), k, c.Config})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

// listMembers reads the members of next's groups. When the system refuses one, that group and the
// rest keep the members they had in prev, and code is the refusal's.
func listMembers(ctx context.Context, c Conn, m *contract.IndexMembers, prev, next *Snapshot, read connector.IndexRead) (code string, err error) {
	next.MembersUnread = len(next.Groups) > maxGroupsWithMembers
	var had map[string][]string
	for i := range next.Groups[:min(len(next.Groups), maxGroupsWithMembers)] {
		g := &next.Groups[i]
		if had != nil {
			g.Members = had[g.ID]
			continue
		}
		members, err := connector.ListMembers(ctx, m, c.Config,
			map[string]any{"id": g.ID, "title": g.Name, "email": g.Email}, read)
		if code = refusal(err); code != "" {
			had, next.MembersUnread = map[string][]string{}, true
			if prev != nil {
				for _, pg := range prev.Groups {
					had[pg.ID] = pg.Members
				}
			}
			g.Members = had[g.ID]
			continue
		}
		if err != nil {
			return "", err
		}
		g.Members = members
	}
	return code, nil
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

// carry copies what prev had of the entry (kind, entry) into s, for an entry this refresh did
// not read, and returns how many things that is.
func carry(s, prev *Snapshot, kind, entry string) int {
	if prev == nil {
		return 0
	}
	size := s.Size()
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
	return s.Size() - size
}

// trim cuts the n things of kind added to s last down to room. It returns how many are left, and
// whether it cut any.
func trim(s *Snapshot, kind string, n, room int) (int, bool) {
	over := n - max(room, 0)
	if over <= 0 {
		return n, false
	}
	switch kind {
	case KindPerson:
		s.Accounts = s.Accounts[:len(s.Accounts)-over]
	case KindGroup:
		s.Groups = s.Groups[:len(s.Groups)-over]
	default:
		s.Records = s.Records[:len(s.Records)-over]
	}
	return n - over, true
}

// add puts an entry's rows into the snapshot. An incremental list holds only what changed, so it
// is laid over what the previous snapshot had of that entry. It returns how many things the entry
// has.
func add(s *Snapshot, k *contract.IndexKind, entry string, rows []connector.IndexRow, incremental bool, prev *Snapshot) int {
	size := s.Size()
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
		same := shared{}
		for i := range s.Accounts {
			same.of(&s.Accounts[i].ID)
		}
		for _, r := range rows {
			f := r.Fields
			g := Group{ID: text(f["id"]), Name: text(f["title"]), Ref: text(f["ref"]), Within: text(f["within"]), Email: text(f["email"]), Members: texts(f["members"]), Admin: truth(f["admin"]),
				Updated: when(f["updated"]), URL: text(f["url"]), Facts: facts(r), Kept: kept(r)}
			if g.ID != "" {
				same.group(&g)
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
	return s.Size() - size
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
		Roles: texts(f["roles"]), LastSignIn: when(f["last_sign_in"]), Updated: when(f["updated"]), URL: text(f["url"]), Facts: facts(r), Kept: kept(r)}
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
	rec := Record{Kind: kind, ID: text(f["id"]), Title: text(f["title"]), Ref: text(f["ref"]), Within: text(f["within"]), State: text(f["state"]),
		Created: when(f["created"]), Updated: when(f["updated"]), URL: text(f["url"]), Facts: facts(r), Key: text(f["key"]), Kept: kept(r)}
	if v, ok := f["open"]; ok {
		b := truth(v)
		rec.Open = &b
	}
	for _, l := range r.Links {
		rec.Links = append(rec.Links, Link{Label: l.Label, Kind: l.Kind, Values: l.Values})
	}
	return rec
}

func kept(r connector.IndexRow) Kept {
	k := Kept{Empty: r.Empty}
	if v, ok := r.Fields["synced_from"]; ok {
		from := text(v)
		k.SyncedFrom = &from
	}
	return k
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
		seen := make(map[string]bool, len(x))
		for _, y := range x {
			if t := text(y); t != "" && !seen[t] {
				seen[t] = true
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

// when reads a time written as RFC 3339 (with or without a colon in the offset), a date, a directory's time
// (20260105090000Z, RFC 4517 §3.3.13), seconds or milliseconds since 1970, or steps of 100 ns since
// 1601, as Active Directory writes them, where the largest number stands for no time.
func when(v any) time.Time {
	switch x := v.(type) {
	case string:
		x = strings.TrimSpace(x)
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999-0700",
			"2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02", "20060102150405Z0700"} {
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
		if x >= 1e16 {
			if x > 2.65e18 { // the year 9999
				return time.Time{}
			}
			return time.Unix(int64(x)/1e7-11644473600, 0).UTC()
		}
		if x > 1e12 {
			return time.UnixMilli(int64(x)).UTC()
		}
		return time.Unix(int64(x), 0).UTC()
	}
	return time.Time{}
}
