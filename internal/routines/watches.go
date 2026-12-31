// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/tasks"
)

// NewAdmins watches for people who became administrators on systems that list people.
const NewAdmins = "new_admins"

// WatchInfo is a watch a routine can use.
type WatchInfo struct {
	// Ref is how a routine names it: "<connection id>:<key>".
	Ref    string `json:"ref"`
	Conn   string `json:"conn,omitempty"`
	System string `json:"system,omitempty"`
	Key    string `json:"key"`
	Title  string `json:"title"`
	Topic  string `json:"topic,omitempty"`
	// Change says it finds changes the index notices, so it can start a routine at once.
	Change bool `json:"change,omitempty"`
	// Lasts says it finds what is so now, so a routine can also tell when that is over.
	Lasts bool   `json:"lasts,omitempty"`
	Fix   string `json:"fix,omitempty"`
}

// watch is a watch on one connection, or incentru's own.
type watch struct {
	conn Conn
	w    contract.Watch
	// except are the connections a watch of incentru's own leaves to their own watch on the
	// same topic, so a change is counted once.
	except []string
}

func (w watch) ref() string {
	if w.conn.ID == "" {
		return w.w.Key
	}
	return w.conn.ID + ":" + w.w.Key
}

var newAdmins = contract.Watch{Key: NewAdmins, Title: "New admins", Topic: "new_admin",
	Index: &contract.WatchIndex{Kind: index.KindPerson, Changes: []string{index.AdminGiven}},
	Says:  "People who became admins on {system}: {count}"}

// TopicSystems names the systems each ready-made routine can check, by what it needs.
func (e *Engine) TopicSystems(ctx context.Context) map[string][]string {
	out := map[string][]string{}
	cs := e.conns(ctx)
	for _, c := range cs {
		out["systems"] = append(out["systems"], c.Name)
	}
	if e.cfg.Index != nil && e.cfg.Index() != nil {
		for _, s := range e.peopleSystems(ctx, e.cfg.Index()) {
			out["accounts"] = append(out["accounts"], s.Name)
		}
	}
	for _, w := range e.allWatches(ctx) {
		topic := w.w.Topic
		switch {
		case w.conn.ID != "":
			out[topic] = append(out[topic], w.conn.Name)
		case w.w.Key == NewAdmins:
			for _, c := range cs {
				if ownNewAdmins(c) && !slices.Contains(w.except, c.ID) {
					out[topic] = append(out[topic], c.Name)
				}
			}
		case w.w.Key == leftAccess.Key:
			out[topic] = out["accounts"]
		}
	}
	return out
}

// Watches are the watches the person's connections offer, and incentru's own.
func (e *Engine) Watches(ctx context.Context) []WatchInfo {
	var out []WatchInfo
	for _, w := range e.allWatches(ctx) {
		out = append(out, w.info())
	}
	return out
}

func (w watch) info() WatchInfo {
	return WatchInfo{Ref: w.ref(), Conn: w.conn.ID, System: w.conn.Name, Key: w.w.Key, Title: w.w.Title,
		Topic: w.w.Topic, Change: w.w.Index != nil && len(w.w.Index.Changes) > 0,
		Lasts: w.lasts(), Fix: w.w.Fix}
}

func (e *Engine) conns(ctx context.Context) []Conn {
	if e.fixed != nil {
		return e.fixed
	}
	if e.cfg.Tasks == nil {
		return nil
	}
	cs, _ := e.cfg.Tasks.Conns(ctx)
	return cs
}

func (e *Engine) allWatches(ctx context.Context) []watch {
	var out []watch
	var own []string
	people := false
	for _, c := range e.conns(ctx) {
		m := c.Module()
		if m == nil {
			continue
		}
		people = people || ownNewAdmins(c)
		for _, w := range m.Watches {
			out = append(out, watch{conn: c, w: w})
			if w.Topic == newAdmins.Topic {
				own = append(own, c.ID)
			}
		}
	}
	if people {
		out = append(out, watch{w: newAdmins, except: own})
	}
	if e.knowsWhoLeft(ctx) {
		out = append(out, watch{w: leftAccess})
	}
	return out
}

// resolve finds the watches refs name: a topic names every watch about it, "<connection>:<key>"
// one watch (the connection by id or name), and new_admins and left_access incentru's own.
// "<connection>:new_admins" is incentru's own on that connection alone. A watch the person turned
// off for a system is left out, however it is named.
func (e *Engine) resolve(ctx context.Context, refs []string) []watch {
	var all []watch
	for _, w := range e.allWatches(ctx) {
		if w.conn.ID == "" && w.w.Key == NewAdmins {
			enabled := false
			w.except = slices.Clone(w.except)
			for _, c := range e.conns(ctx) {
				if slices.Contains(c.WatchOff, NewAdmins) {
					w.except = append(w.except, c.ID)
				} else if ownNewAdmins(c) {
					enabled = true
				}
			}
			if !enabled {
				continue
			}
		}
		if !slices.Contains(w.conn.WatchOff, w.w.Key) {
			all = append(all, w)
		}
	}
	var out []watch
	add := func(w watch) {
		if !slices.ContainsFunc(out, func(x watch) bool { return x.ref() == w.ref() }) {
			out = append(out, w)
		}
	}
	for _, ref := range refs {
		conn, key, scoped := strings.Cut(ref, ":")
		if scoped && key == NewAdmins {
			for _, c := range e.conns(ctx) {
				if (c.ID == conn || c.Name == conn) && ownNewAdmins(c) && !slices.Contains(c.WatchOff, NewAdmins) {
					add(watch{conn: c, w: newAdmins})
				}
			}
		}
		for _, w := range all {
			switch {
			case scoped && w.w.Key == key && (w.conn.ID == conn || w.conn.Name == conn):
				add(w)
			case !scoped && (w.w.Topic == ref || w.ref() == ref):
				add(w)
			}
		}
	}
	return out
}

// found is what one watch found: the finding, and the items for what comes after.
type found struct {
	Finding
	items []map[string]any
	keys  []string
	// lasts says the keys stay as long as what was found is so.
	lasts bool
}

// indexView reads the index once for one tick.
type indexView struct {
	st     *index.Store
	events []index.Event
	since  time.Time
	snaps  map[string]*index.Snapshot
	// latest is when the last event was, one the person may not see too.
	latest time.Time
	// sees says what the person may see of a connection; nil is everything.
	sees func(conn string) (index.Kinds, bool)
}

// view is the index as the person in ctx may see it, with the events since since.
func (e *Engine) view(ctx context.Context, since time.Time) *indexView {
	v := &indexView{snaps: map[string]*index.Snapshot{}, since: since}
	if e.cfg.Index != nil {
		v.st = e.cfg.Index()
	}
	if v.st != nil {
		v.events = v.st.Events(since)
	}
	for _, ev := range v.events {
		if ev.Time.After(v.latest) {
			v.latest = ev.Time
		}
	}
	return e.narrow(ctx, v)
}

// narrow is v as the person in ctx may see it, by the rules about who may do what.
func (e *Engine) narrow(ctx context.Context, v *indexView) *indexView {
	if who := rules.From(ctx); e.cfg.Rules.Current() == nil || e.cfg.Tasks == nil || who.Machine || who.Itself {
		return v
	}
	n := &indexView{st: v.st, since: v.since, latest: v.latest, snaps: map[string]*index.Snapshot{}, sees: e.cfg.Tasks.Kinds(ctx)}
	for _, ev := range v.events {
		if s := n.snap(ev.Conn); s != nil && s.Shows(ev.Item.Kind, ev.Item.Entry, len(ev.Added)+len(ev.Removed) > 0) {
			n.events = append(n.events, ev)
		}
	}
	return n
}

func (v *indexView) snap(conn string) *index.Snapshot {
	if v.st == nil {
		return nil
	}
	if s, ok := v.snaps[conn]; ok {
		return s
	}
	var s *index.Snapshot
	kinds, ok := index.Kinds(nil), true
	if v.sees != nil {
		kinds, ok = v.sees(conn)
	}
	if ok {
		if s, _ = v.st.Load(conn); s != nil {
			s = s.Only(kinds)
		}
	}
	v.snaps[conn] = s
	return s
}

// eventItem is the thing an event is about, as expressions see it, with its facts when the
// index has it.
func (v *indexView) eventItem(ev index.Event) map[string]any {
	item := map[string]any{"kind": ev.Item.Kind, "id": ev.Item.ID, "title": ev.Item.Title, "system": ev.ConnName,
		"facts": map[string]any{}}
	if ev.Item.Email != "" {
		item["email"] = ev.Item.Email
	}
	if ev.Item.Login != "" {
		item["login"] = ev.Item.Login
	}
	if s := v.snap(ev.Conn); s != nil {
		for _, r := range s.Records {
			if r.Kind == ev.Item.Kind && r.ID == ev.Item.ID {
				for k, x := range recordItem(r, ev.ConnName) {
					item[k] = x
				}
				break
			}
		}
	}
	return item
}

func recordItem(r index.Record, system string) map[string]any {
	facts := map[string]any{}
	for _, f := range r.Facts {
		facts[f.Label] = f.Value
	}
	return map[string]any{"kind": r.Kind, "id": r.ID, "title": r.Title, "state": r.State, "url": r.URL,
		"facts": facts, "system": system}
}

func eventMap(ev index.Event) map[string]any {
	return map[string]any{"id": ev.ID, "kind": ev.Kind, "system": ev.ConnName, "conn": ev.Conn, "fact": ev.Fact,
		"time": ev.Time.Format(time.RFC3339)}
}

// matches says the event is one the watch's index part finds.
func (w watch) matches(ev index.Event, item map[string]any, now string) bool {
	x := w.w.Index
	if x == nil || ev.Item.Kind != x.Kind || !slices.Contains(x.Changes, ev.Kind) {
		return false
	}
	if w.conn.ID != "" && ev.Conn != w.conn.ID || slices.Contains(w.except, ev.Conn) {
		return false
	}
	return holds(x.If, map[string]any{"item": item, "now": now})
}

// holds evaluates a CEL bool; an empty expression holds, and one that fails does not.
func holds(expr string, vars map[string]any) bool {
	if expr == "" {
		return true
	}
	v, err := connector.EvalTask(expr, withScope(vars))
	b, _ := v.(bool)
	return err == nil && b
}

// withScope binds every name a routine's expressions see, those not given to null.
func withScope(vars map[string]any) map[string]any {
	out := map[string]any{"conn": map[string]any{}, "steps": map[string]any{}, "out": nil, "before": nil}
	for _, k := range contract.RoutineScope {
		out[k] = nil
	}
	out["input"] = map[string]any{}
	for k, v := range vars {
		out[k] = v
	}
	return out
}

// runWatch runs a watch: with its read action, or in the index (changes since the view's start,
// or what is there now). It gives one finding per system. Its expressions see now, the time it
// runs as RFC 3339 text. It also says what the watch looked at.
func (e *Engine) runWatch(ctx context.Context, w watch, v *indexView, by tasks.By) ([]found, []looked, error) {
	now := e.cfg.Now().Format(time.RFC3339)
	switch {
	case w.ref() == LeftAccess:
		fs, err := e.whoLeft(ctx, w, v)
		var at []looked
		if v.st != nil {
			for _, s := range e.peopleSystems(ctx, v.st) {
				at = append(at, v.lookedAt(s.ID, s.Name, index.KindPerson)...)
			}
		}
		return fs, at, err
	case w.w.Read != nil:
		f, n, err := e.readWatch(ctx, w, now, by)
		at := []looked{{conn: w.conn.ID, system: w.conn.Name, count: n}}
		if err != nil || f == nil {
			return nil, at, err
		}
		return []found{*f}, at, nil
	case len(w.w.Index.Changes) > 0:
		per := map[string]*found{}
		var order []string
		for _, ev := range v.events {
			item := v.eventItem(ev)
			if !w.matches(ev, item, now) {
				continue
			}
			f := per[ev.Conn]
			if f == nil {
				f = &found{Finding: Finding{System: ev.ConnName, Conn: ev.Conn}}
				per[ev.Conn] = f
				order = append(order, ev.Conn)
			}
			f.items = append(f.items, item)
			f.keys = append(f.keys, ev.ID)
		}
		var out []found
		for _, c := range order {
			out = append(out, e.finish(w, *per[c]))
		}
		return out, e.changesLookedAt(ctx, w, v), nil
	default:
		at := v.lookedAt(w.conn.ID, w.conn.Name, w.w.Index.Kind)
		s := v.snap(w.conn.ID)
		if s == nil {
			return nil, at, nil
		}
		f := found{Finding: Finding{System: w.conn.Name, Conn: w.conn.ID}}
		for _, r := range s.Records {
			item := recordItem(r, w.conn.Name)
			if r.Kind == w.w.Index.Kind && holds(w.w.Index.If, map[string]any{"item": item, "now": now}) {
				f.items = append(f.items, item)
				f.keys = append(f.keys, r.Kind+"/"+r.ID+"/"+r.State)
			}
		}
		if len(f.items) == 0 {
			return nil, at, nil
		}
		return []found{e.finish(w, f)}, at, nil
	}
}

// readWatch runs a watch's read action. It also says how many things the watch looked at, or -1
// when the module doesn't say.
func (e *Engine) readWatch(ctx context.Context, w watch, now string, by tasks.By) (*found, int, error) {
	r := w.w.Read
	vars := withScope(map[string]any{"conn": tasks.Settings(w.conn), "now": now})
	input := map[string]any{}
	for _, k := range sortedKeys(r.Input) {
		x, err := connector.EvalTask(r.Input[k], vars)
		if err != nil {
			return nil, -1, fmt.Errorf("%s: input %s: %w", w.w.Key, k, err)
		}
		input[k] = x
	}
	out, err := e.cfg.Tasks.Read(ctx, w.conn.ID, r.Action, input, by)
	if err != nil {
		return nil, -1, err
	}
	vars["out"] = out
	n := -1
	if q := w.w.Quiet; q != nil {
		if x, err := connector.EvalTask(q.Count, vars); err == nil {
			n = wholeNumber(x)
		}
	}
	itemsExpr := r.Items
	if itemsExpr == "" {
		itemsExpr = "has(out.items) ? out.items : []"
	}
	raw, err := connector.EvalTask(itemsExpr, vars)
	if err != nil {
		return nil, -1, fmt.Errorf("%s: items: %w", w.w.Key, err)
	}
	list, _ := raw.([]any)
	vars["items"] = list
	when := r.When
	if when == "" {
		when = "size(items) > 0"
	}
	if !holds(when, vars) {
		return nil, n, nil
	}
	f := found{Finding: Finding{System: w.conn.Name, Conn: w.conn.ID}}
	for _, x := range list {
		item, ok := x.(map[string]any)
		if !ok {
			item = map[string]any{"title": fmt.Sprint(x)}
		}
		f.items = append(f.items, item)
		f.keys = append(f.keys, titleOf(item)+"/"+fmt.Sprint(item["id"]))
	}
	if len(list) == 0 {
		f.keys = append(f.keys, "found")
	}
	res := e.finish(w, f)
	return &res, n, nil
}

// wholeNumber is x as a count, or -1 when it is not one.
func wholeNumber(x any) int {
	switch n := x.(type) {
	case int64:
		return max(int(n), -1)
	case uint64:
		return int(min(n, math.MaxInt32))
	case float64:
		if n >= 0 && n <= math.MaxInt32 && n == math.Trunc(n) {
			return int(n)
		}
	}
	return -1
}

// looked is one system a watch looked at: how many things of what kind, -1 when that is unknown.
type looked struct {
	conn, system, label string
	count               int
	unread              bool
}

// lookedAt counts the things of the kind the index has of the connection. It is empty when the
// person may not see them.
func (v *indexView) lookedAt(conn, system, kind string) []looked {
	if v.sees != nil {
		if kinds, ok := v.sees(conn); !ok || !kinds.Has(kind) {
			return nil
		}
	}
	at := looked{conn: conn, system: system}
	s := v.snap(conn)
	if s == nil {
		at.unread, at.count = true, -1
		return []looked{at}
	}
	at.label = s.Labels[kind]
	switch kind {
	case index.KindPerson:
		at.count = len(s.Accounts)
	case index.KindGroup:
		at.count = len(s.Groups)
	default:
		for _, r := range s.Records {
			if r.Kind == kind {
				at.count++
			}
		}
	}
	return []looked{at}
}

// changesLookedAt are the systems whose changes the watch goes through.
func (e *Engine) changesLookedAt(ctx context.Context, w watch, v *indexView) []looked {
	if w.conn.ID != "" {
		return v.lookedAt(w.conn.ID, w.conn.Name, w.w.Index.Kind)
	}
	var out []looked
	for _, c := range e.conns(ctx) {
		if ownNewAdmins(c) && !slices.Contains(w.except, c.ID) {
			out = append(out, v.lookedAt(c.ID, c.Name, w.w.Index.Kind)...)
		}
	}
	return out
}

// quiet is what a run keeps of a watch that found nothing.
func (w watch) quiet(at []looked) []Quiet {
	var out []Quiet
	for _, l := range at {
		q := Quiet{Watch: w.ref(), Title: w.w.Title, Conn: l.conn, System: l.system, Label: l.label, Count: l.count, Unread: l.unread}
		if w.w.Quiet != nil && !l.unread {
			q.One, q.Many = w.w.Quiet.One, w.w.Quiet.Many
		}
		out = append(out, q)
	}
	return out
}

// finish fills in a finding's words and the stand-ins of a few of its items' titles.
func (e *Engine) finish(w watch, f found) found {
	f.lasts = w.lasts()
	f.Watch, f.Topic, f.Fix, f.Template = w.ref(), w.w.Topic, w.w.Fix, w.w.Says
	f.Count = max(len(f.items), 1)
	if len(f.items) > 0 {
		f.Count = len(f.items)
	}
	f.Says = Fill(w.w.Says, f.Count, f.System)
	var titles []any
	for _, it := range f.items {
		if t := titleOf(it); t != "" && len(titles) < 5 {
			titles = append(titles, t)
		}
	}
	if masked, ok := e.cfg.Mask(titles).([]any); ok {
		for _, t := range masked {
			f.Items = append(f.Items, fmt.Sprint(t))
		}
	}
	for i, k := range f.keys {
		f.keys[i] = fingerprint(f.Watch, f.Conn, k)
	}
	return f
}

// Fill puts the count and the system's name in a watch's sentence.
func Fill(says string, count int, system string) string {
	return strings.NewReplacer("{count}", strconv.Itoa(count), "{system}", system).Replace(says)
}

func titleOf(item map[string]any) string {
	for _, k := range []string{"title", "name", "site", "url", "host", "domain", "email", "login", "address", "id"} {
		if s, ok := item[k].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

func fingerprint(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(h[:12])
}
