// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/preview"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rules"
)

// Before the script runs, incentru works out what the task would do and keeps, for each value that
// it would set, the one there and the one the task wants. After the script ran it makes the same
// reads again and sees which of the two each value has.

// besideChangeHead is what is kept of the plan as a whole.
type besideChangeHead struct {
	// Entries is how many things are kept.
	Entries int `json:"entries"`
	// Lists are the lists the task goes through that a system gave.
	Lists []besideListed `json:"lists,omitempty"`
	// Conns are the names of the connections that the task reads or changes something in.
	Conns []string `json:"conns,omitempty"`
}

// besideListed is a list as it was before the script ran.
type besideListed struct {
	Stage string `json:"stage"`
	Title string `json:"title"`
	// ID is the field that names a row in it, or "" when none does.
	ID string `json:"id,omitempty"`
	// Compared is the step that compared two lists to make this one, if one did.
	Compared string `json:"compared,omitempty"`
}

// besideEntry is one thing the task goes through, as it was before the script ran.
type besideEntry struct {
	Name string `json:"name"`
	// Stage and Mark find the row of the list it came from.
	Stage string `json:"stage,omitempty"`
	Mark  string `json:"mark,omitempty"`
	Row   any    `json:"row,omitempty"`
	// Why says why the task could not work it out.
	Why *i18n.Msg `json:"why,omitempty"`
	// Skipped says the conditions leave it out and it wasn't looked at.
	Skipped bool            `json:"skipped,omitempty"`
	Changes []*besideChange `json:"changes,omitempty"`
	Reads   []besideReading `json:"reads,omitempty"`
}

// besideChange is one change the task would make.
type besideChange struct {
	Conn   string            `json:"conn"`
	On     string            `json:"on"`
	Action string            `json:"action"`
	Title  string            `json:"title"`
	Input  map[string]any    `json:"input,omitempty"`
	Names  map[string]string `json:"names,omitempty"`
	Who    string            `json:"who,omitempty"`
	Kind   string            `json:"kind,omitempty"`
	Sure   bool              `json:"sure,omitempty"`
	// Aside says the task's conditions leave the change out.
	Aside bool `json:"aside,omitempty"`
	// Unseen says no read tells whether the change was made.
	Unseen    bool            `json:"unseen,omitempty"`
	Read      string          `json:"read,omitempty"`
	ReadInput map[string]any  `json:"read_input,omitempty"`
	Gone      bool            `json:"gone,omitempty"`
	Rows      []besideValueAt `json:"rows,omitempty"`
	// Found is what the read gave, when it says more than Rows do.
	Found any `json:"found,omitempty"`
}

// besideValueAt is one value of a change: what was there, and what the task would make of it.
type besideValueAt struct {
	Field   string      `json:"field"`
	Start   besideValue `json:"start"`
	Want    besideValue `json:"want"`
	Unseen  bool        `json:"unseen,omitempty"`
	Planned bool        `json:"planned,omitempty"`
}

// besideReading is one of the reads of the task's own steps.
type besideReading struct {
	Conn   string         `json:"conn"`
	On     string         `json:"on"`
	Title  string         `json:"title"`
	Action string         `json:"action"`
	Input  map[string]any `json:"input,omitempty"`
	Out    any            `json:"out,omitempty"`
	Gone   bool           `json:"gone,omitempty"`
}

const (
	besideEntries = "entry"

	// besideKeep is how much of what a read gave is kept to see what else changed in it.
	besideKeep = 64 << 10
	// besideExtras is how many values a script changed besides the task's are shown for one thing.
	besideExtras = 20
	// besideAtOnce is how many things are worked out before they are put in order.
	besideAtOnce = 200
)

// StartBefore works out what the task would do now, before the script runs, and gives the
// comparison's id. It changes nothing.
func (e *Engine) StartBefore(ctx context.Context, task string, given BesideGiven) (string, error) {
	return e.startBefore(ctx, task, given, time.Time{})
}

// NightProblem says why Before cannot run without somebody there to supply the inputs.
func (d Def) NightProblem() *i18n.Msg {
	if d.Own == nil || !strings.HasPrefix(d.ID, PrefixOwn) || !d.Changes() {
		return note(i18n.F("Only a task of your own that changes something can be compared at night."))
	}
	if len(d.Problems) > 0 {
		return &d.Problems[0]
	}
	if d.Problem != nil {
		return d.Problem
	}
	if len(d.GivenTables()) > 0 {
		return note(i18n.F("This task needs rows from you each time, so it can't be compared at night."))
	}
	for _, in := range d.Inputs {
		if in.Required && in.Type != "password" && in.Type != contract.NewPassword && empty(in.Default) {
			return note(i18n.F("This task needs you to give it %s, so it can't be compared at night.", i18n.V(in.Label)))
		}
	}
	return nil
}

// NightBefore starts a separate comparison for the scheduled start of the script.
func (e *Engine) NightBefore(ctx context.Context, task string, at time.Time) (string, error) {
	return e.startBefore(ctx, task, BesideGiven{}, at)
}

func (e *Engine) startBefore(ctx context.Context, task string, given BesideGiven, at time.Time) (string, error) {
	d, err := e.besideDef(ctx, task)
	if err != nil {
		return "", err
	}
	if !at.IsZero() {
		if why := d.NightProblem(); why != nil {
			return "", &InputError{Msg: *why}
		}
	}
	if !d.Changes() {
		return "", &InputError{Msg: i18n.F("This task changes nothing. Compare the file the script writes with the table the task gives.")}
	}
	id, err := newBesideID()
	if err != nil {
		return "", err
	}
	h := &besideHead{Sum: fileSum(d.Own), Who: rules.From(ctx), Change: &besideChangeHead{},
		Beside: Beside{ID: id, Task: d.ID, Kind: BesideChange, ScriptAt: at, Started: e.cfg.Now()}}
	if err := e.keepGiven(id, d, BesideGiven{Inputs: given.Inputs, Tables: given.Tables}); err != nil {
		besideFiles{e.cfg.Store}.drop(id)
		return "", err
	}
	if err := e.startBeside(ctx, h, BesideReading, func(ctx context.Context) error { return e.readBefore(ctx, d, h, given) }); err != nil {
		besideFiles{e.cfg.Store}.drop(id)
		return "", err
	}
	if at.IsZero() {
		e.dropWaiting(ctx, h)
	}
	return id, nil
}

// StartAfter reads everything again after the script ran, and compares.
func (e *Engine) StartAfter(ctx context.Context, id string) error {
	return e.startAfter(ctx, id, time.Time{})
}

// NightAfter pairs After only with the Before taken for this occurrence.
func (e *Engine) NightAfter(ctx context.Context, id string, at time.Time) error {
	return e.startAfter(ctx, id, at)
}

func (e *Engine) startAfter(ctx context.Context, id string, at time.Time) error {
	h, d, err := e.besideHead(ctx, id)
	if err != nil {
		return err
	}
	if !h.ScriptAt.Equal(at) || h.Kind != BesideChange || h.State != BesideWaiting || h.Change == nil {
		return &InputError{Msg: i18n.F("Press Before first, then run the script.")}
	}
	return e.startBeside(ctx, h, BesideChecking, func(ctx context.Context) error { return e.compareAfter(ctx, d, h) })
}

// readBefore keeps what the task would do.
func (e *Engine) readBefore(ctx context.Context, d Def, h *besideHead, g BesideGiven) error {
	if !h.ScriptAt.IsZero() && !e.cfg.Now().Before(h.ScriptAt) {
		return &InputError{Msg: i18n.F("Before started too late. The script may already have started.")}
	}
	conns, err := e.besideConns(ctx)
	if err != nil {
		return err
	}
	k := &besideKeeper{e: e, h: h, conns: conns, on: map[string]bool{},
		out: besideList[besideEntry]{files: besideFiles{e.cfg.Store}, id: h.ID, kind: besideEntries}}
	k.ctx = withPace(ctx, &pace{clock: &clock{stop: ctx.Done()}})
	g.Inputs = besidePasswords(d, g.Inputs)
	if len(g.Columns) > 0 {
		err = k.rows(ctx, d, g)
	} else {
		var p *Plan
		ask := &besideAsk{all: true, lists: func(st Stage, id string, rows rowSet) (bool, error) {
			name, err := besideIDIn(rows, id)
			if err == nil && !e.besideGiven(p, st) {
				l := besideListed{Stage: st.Key, Title: st.Def.Title, ID: name}
				from := madeFromStages(d.AllStages()).comparisons(st.Each.Step, st.Each.List)
				if i := slices.IndexFunc(from, func(c compared) bool { return c.near }); i >= 0 {
					l.Compared = from[i].step
				}
				h.Change.Lists = append(h.Change.Lists, l)
			}
			return false, err
		}}
		if p, err = e.plan(ctx, d, Request{Inputs: g.Inputs, Tables: g.Tables, beside: ask}, nil, planFrom{searcher: e.searcher(ctx), conns: e.conns}); err == nil {
			err = k.plan(p, "", nil)
			e.cfg.Store.dropBlocks(p)
			p.dropTables()
		}
	}
	if err != nil {
		return err
	}
	if err := k.out.flush(); err != nil {
		return err
	}
	if k.wrong > 0 {
		h.Why = append(h.Why, i18n.P(k.wrong, "The task could not work out %d row.", "The task could not work out %d rows."))
	}
	if k.skipped > 0 {
		h.Notes = append(h.Notes, i18n.P(k.skipped, "%d thing that the task's conditions leave out wasn't looked at.", "%d things that the task's conditions leave out weren't looked at."))
	}
	h.Change.Entries, h.Change.Conns = k.out.n, slices.Sorted(maps.Keys(k.on))
	h.BeforeDone = e.cfg.Now()
	if !h.ScriptAt.IsZero() && !h.BeforeDone.Before(h.ScriptAt) {
		return &InputError{Msg: i18n.F("Before finished too late. The script may already have started.")}
	}
	h.State = BesideWaiting
	return nil
}

// besidePasswords fills in the passwords that nobody gave: a password is never compared, so the
// person doesn't have to type one.
func besidePasswords(d Def, inputs map[string]any) map[string]any {
	out := maps.Clone(inputs)
	for _, in := range d.Inputs {
		if v, ok := out[in.Key]; in.Type == "password" && (!ok || v == nil || v == "") {
			if out == nil {
				out = map[string]any{}
			}
			out[in.Key] = Redacted
		}
	}
	return out
}

func (e *Engine) besideConns(ctx context.Context) (map[string]Conn, error) {
	all, err := e.conns(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]Conn{}
	for _, c := range all {
		out[c.ID] = c
	}
	return out, nil
}

// besideGiven says the list of the block is a table that a person gave, which no script changes.
func (e *Engine) besideGiven(p *Plan, st Stage) bool {
	if p == nil || st.Each.Table == "" {
		return false
	}
	_, t, err := p.tableOf(st.Each.Table)
	return err == nil && t.Conn == ""
}

// besideNames are the fields that name a row where the task doesn't say which one does.
var besideNames = []string{"id", "dn", "email", "mail", "login", "username", "user_name", "name"}

// besideIDIn is the field that is filled in and different in every row.
func besideIDIn(rows rowSet, id string) (string, error) {
	names := besideNames
	if id != "" {
		names = append([]string{id}, names...)
	}
	seen := make([]map[string]bool, len(names))
	for i := range seen {
		seen[i] = map[string]bool{}
	}
	err := eachRow(rows, func(_ int, x rowOf) error {
		for i, name := range names {
			if seen[i] == nil {
				continue
			}
			v := foldKey(firstAt(x.real, name))
			if v == "" || seen[i][v] {
				seen[i] = nil
				continue
			}
			seen[i][v] = true
		}
		return nil
	})
	for i := range names {
		if seen[i] != nil {
			return names[i], err
		}
	}
	return "", err
}

// besideKeeper turns plans into entries.
type besideKeeper struct {
	e              *Engine
	ctx            context.Context
	h              *besideHead
	conns          map[string]Conn
	on             map[string]bool
	out            besideList[besideEntry]
	wrong, skipped int
}

// rows plans the task once for each row of inputs.
func (k *besideKeeper) rows(ctx context.Context, d Def, g BesideGiven) error {
	inputs, why, _ := k.e.InputsOf(ctx, d, g.Columns, g.Rows)
	from := planFrom{searcher: k.e.searcher(ctx), conns: k.e.conns}
	clk := &clock{stop: ctx.Done()}
	progressOf(ctx).add(len(inputs))
	type planned struct {
		p   *Plan
		err error
	}
	for at := 0; at < len(inputs); at += besideAtOnce {
		part := make([]planned, min(besideAtOnce, len(inputs)-at))
		besideEach(ctx, len(part), func(i int) {
			if why[at+i] != nil {
				part[i].err = &InputError{Msg: *why[at+i]}
			} else {
				in := maps.Clone(g.Inputs)
				if in == nil {
					in = map[string]any{}
				}
				maps.Copy(in, inputs[at+i])
				part[i].p, part[i].err = k.e.planRow(ctx, clk, d, Request{Inputs: in, beside: &besideAsk{all: true}}, from)
			}
			progressOf(ctx).checked(1)
		})
		if ctx.Err() != nil {
			return ctx.Err()
		}
		for i, x := range part {
			name := besideRowName(g.Rows[at+i])
			var err error
			if x.err != nil {
				err = k.add(besideEntry{Name: name, Why: besideWhy(x.err)})
			} else {
				err = k.plan(x.p, name, inputs[at+i])
				k.e.cfg.Store.dropBlocks(x.p)
				x.p.dropTables()
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// besideRowName is what a row of inputs is called: by its first value.
func besideRowName(cells []string) string {
	for _, c := range cells {
		if c = strings.TrimSpace(c); c != "" {
			return cutText(c, 80)
		}
	}
	return ""
}

// besideEach does the work for each of n things, a few at a time.
func besideEach(ctx context.Context, n int, work func(i int)) {
	sem := make(chan struct{}, checkParallel)
	var wg sync.WaitGroup
	for i := range n {
		sem <- struct{}{}
		if ctx.Err() != nil {
			<-sem
			break
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			work(i)
		}()
	}
	wg.Wait()
}

func (k *besideKeeper) add(x besideEntry) error {
	if x.Why != nil {
		k.wrong++
	}
	return k.out.add(x)
}

func (k *besideKeeper) why(msgs ...i18n.Msg) {
	for _, m := range msgs {
		if !slices.ContainsFunc(k.h.Why, func(o i18n.Msg) bool { return o.English() == m.English() }) {
			k.h.Why = append(k.h.Why, m)
		}
	}
}

// plan keeps what a plan says of the things in it. name and row are of the thing the plan is for,
// if any.
func (k *besideKeeper) plan(p *Plan, name string, row any) error {
	if p.in == nil {
		if stop := p.Stopped(); len(stop) > 0 {
			if name == "" {
				return &InputError{Msg: stop[0]}
			}
			return k.add(besideEntry{Name: name, Why: &stop[0]})
		}
		k.why(besideGaps(p)...)
	}
	return k.systems(p, besideEntry{Name: name, Row: row})
}

// systems keeps the thing x, that the plan is for, and the things of the blocks in it.
func (k *besideKeeper) systems(p *Plan, x besideEntry) error {
	var items []besideEntry
	blocks := len(p.Blocks()) > 0
	for _, s := range p.Systems {
		if s.Off || s.Things != nil {
			continue
		}
		on, aside := s, false
		if s.LeftOut != nil {
			if on, aside = s.Aside, true; on == nil {
				continue
			}
		}
		conn, ok := k.conns[on.ConnID]
		if !ok {
			continue // a step that works on what others gave
		}
		on.conn = conn
		for _, st := range on.Steps {
			if st.Skipped || !st.On {
				continue
			}
			cs, _ := specOf(on.Spec.Steps, st.Key)
			switch {
			case !st.Changes:
				if x.Name != "" || !blocks {
					x.Reads = append(x.Reads, k.readings(p, on, st)...)
				}
			case on.Blocked != nil || st.Blocked != nil || st.Later || len(st.Items) == 0:
				k.on[on.Conn] = true
				x.Changes = append(x.Changes, &besideChange{Conn: on.ConnID, On: on.Conn, Action: st.Action, Title: cmpTitle(st, on), Aside: aside, Unseen: true})
			default:
				k.on[on.Conn] = true
				for _, it := range st.Items {
					c, err := k.change(p, on, st, cs, it, aside)
					if err != nil {
						return err
					}
					if x.Name == "" && len(st.Items) > 1 {
						// A step that goes through a list by itself: each item is a thing.
						items = append(items, besideEntry{Name: besideItemName(it), Row: besideJSON(it.Item), Changes: []*besideChange{c}})
						continue
					}
					x.Changes = append(x.Changes, c)
				}
			}
		}
	}
	if x.Name != "" || len(x.Changes)+len(x.Reads) > 0 {
		if x.Name == "" {
			x.Name = p.Title
		}
		if err := k.add(x); err != nil {
			return err
		}
	}
	for _, y := range items {
		if err := k.add(y); err != nil {
			return err
		}
	}
	return k.blocks(p, x)
}

func cmpTitle(st *Step, s *System) string {
	if st.Title != "" {
		return st.Title
	}
	return s.StageTitle
}

func besideItemName(it *Item) string {
	if name := thingName(it.Item); name != "" {
		return name
	}
	return it.ID
}

// blocks keeps the things of the plan's blocks.
func (k *besideKeeper) blocks(p *Plan, of besideEntry) error {
	store := k.e.cfg.Store
	q := *p
	q.store = store
	if q.open == nil {
		q.open = newOpenTables(store)
	}
	sc := (&Run{Plan: &q}).scope()
	for _, s := range p.Systems {
		if s.Things == nil || s.Off {
			continue
		}
		list := ""
		if p.in == nil {
			if i := slices.IndexFunc(k.h.Change.Lists, func(l besideListed) bool { return l.Stage == s.Stage }); i >= 0 {
				list = k.h.Change.Lists[i].ID
			}
		}
		all, err := store.loadIndex(s.Things.ID)
		if err != nil {
			return err
		}
		for _, line := range all {
			if err := k.ctx.Err(); err != nil {
				return err
			}
			t, err := store.loadThing(s.Things.ID, line.N)
			if err != nil {
				return err
			}
			item := t.Thing.both()
			t.Plan.adopt(&q, sc, s, item)
			x := besideEntry{Name: line.Name, Stage: s.Stage}
			if x.Name == "" {
				x.Name = strconv.Itoa(line.N)
			}
			if of.Name != "" && p.in != nil {
				x.Name, x.Stage = of.Name+" · "+x.Name, ""
			}
			if list != "" {
				x.Row, x.Mark = besideJSON(item.real), markOf(item.real, list)
			}
			left := line.State == ThingLeftOut
			if left && s.asideAt(line.N-1) == besideTooMany {
				k.skipped++
				x.Skipped = true
				if err := k.add(x); err != nil {
					return err
				}
				continue
			}
			if !left {
				k.why(besideGaps(t.Plan)...)
			}
			if line.State == ThingWrong {
				if x.Why = line.Why; x.Why == nil {
					x.Why = note(i18n.V(line.Text))
				}
			}
			if left {
				t.Plan.asideAll()
			}
			if err := k.systems(t.Plan, x); err != nil {
				return err
			}
		}
	}
	return nil
}

// asideAll takes everything in the plan of a thing that the conditions leave out as left out.
func (p *Plan) asideAll() {
	for _, s := range p.Systems {
		if s.LeftOut == nil && s.Things == nil {
			s.LeftOut, s.Aside = note(besideLeftOut()), &System{Conn: s.Conn, ConnID: s.ConnID, StageTitle: s.StageTitle, Spec: s.Spec, Steps: s.Steps, Blocked: s.Blocked}
		}
	}
}

// readings are the reads of a step, with what they gave.
func (k *besideKeeper) readings(p *Plan, s *System, st *Step) []besideReading {
	if !s.readOnly(st.Action) {
		return nil
	}
	k.on[s.Conn] = true
	var out []besideReading
	for _, it := range st.Items {
		if it.State == StateFailed || it.Out == nil {
			continue
		}
		v := besideJSON(it.Out)
		if besideSize(v) > besideKeep {
			continue
		}
		in, _ := redact(it.Input, p.passwordValues()).(map[string]any)
		out = append(out, besideReading{Conn: s.ConnID, On: s.Conn, Title: cmpTitle(st, s), Action: st.Action, Input: in, Out: v})
	}
	return out
}

// change keeps one change with the values there now.
func (k *besideKeeper) change(p *Plan, s *System, st *Step, cs contract.Step, it *Item, aside bool) (*besideChange, error) {
	in, _ := redact(it.Input, p.passwordValues()).(map[string]any)
	c := &besideChange{Conn: s.ConnID, On: s.Conn, Action: st.Action, Title: cmpTitle(st, s), Input: in, Names: it.Names, Who: p.madeWho(cs), Aside: aside}
	c.Kind, c.Sure = contract.KindChanged, false
	if a := s.action(st.Action); a != nil {
		c.Kind, c.Sure = a.Kind(st.Action, it.Input)
	}
	plan := c.plan(s.conn)
	c.Read, c.ReadInput = plan.Read, plan.ReadInput
	if plan.Back != nil {
		c.Read, c.ReadInput = plan.Back.Read, plan.Back.ReadInput
	}
	if c.Read == "" {
		c.Unseen = true
		return c, nil
	}
	found := it.Before
	if plan.Back != nil || it.Preview == nil || it.Preview.ReadFailed {
		var failed bool
		if found, c.Gone, failed = k.e.besideRead(k.ctx, s.conn, c.Read, c.ReadInput); failed {
			if err := k.ctx.Err(); err != nil {
				return nil, err
			}
			k.why(i18n.F("%s could not be read.", i18n.V(s.Conn)))
			c.Unseen = true
			return c, nil
		}
	}
	rows, ok := c.values(plan, found, c.Gone)
	if !ok {
		c.Unseen = true
		return c, nil
	}
	c.Rows = rows
	for i := range c.Rows {
		r := &c.Rows[i]
		if c.Kind == contract.KindRemoved && r.Start.Text == "" {
			r.Want = r.Start
		}
		r.Planned = !aside && !r.Unseen && !r.Want.sameAs(r.Start)
	}
	if plan.Back == nil && !c.Gone && s.conn.C.Manifest().Key != "ldap" {
		if v := besideJSON(found); besideSize(v) <= besideKeep {
			c.Found = v
		}
	}
	return c, nil
}

func (c *besideChange) plan(conn Conn) *preview.Plan {
	return preview.For(preview.Change{Connector: conn.C, Connection: conn.Name, Action: c.Action, Title: c.Title, Input: c.Input, Names: c.Names, Who: c.Who})
}

// besideRead runs a read of a comparison. Gone says the system has no such thing.
func (e *Engine) besideRead(ctx context.Context, conn Conn, action string, input map[string]any) (out map[string]any, gone, failed bool) {
	if conn.C == nil {
		return nil, false, true
	}
	out, code, failed := preview.ReadCode(rules.PreviewOf(ctx, action), preview.RunFunc(e.read), conn.C, &conn.Connection, action, input, "task-preview-"+newID())
	gone = failed && code == agentv2.ErrorCode_ERROR_CODE_NOT_FOUND
	e.record(callInfo{}, &System{Conn: conn.Name}, action, false, !failed || gone, true)
	return out, gone, failed && !gone
}

// values are the change's values as the read found them, and as the task wants them.
func (c *besideChange) values(plan *preview.Plan, found map[string]any, gone bool) ([]besideValueAt, bool) {
	var rows []connector.PreviewRow
	switch {
	case plan.Back != nil:
		if plan.Back.Rows == nil {
			return nil, false
		}
		rows = plan.Back.Rows(found, !gone)
	case plan.Build == nil:
		return nil, false
	default:
		if gone {
			found = nil
		}
		var err error
		if _, rows, err = plan.Build(found); err != nil {
			return nil, false
		}
	}
	// A thing that isn't there has no values, so what the rows of an empty one say tells which of
	// the fields a read gives at all.
	blind := map[string]bool{}
	if gone && plan.Back == nil {
		if _, empty, err := plan.Build(map[string]any{}); err == nil {
			for _, r := range empty {
				blind[r.Field] = !r.HasBefore
			}
		}
	}
	out := make([]besideValueAt, 0, len(rows))
	for _, r := range rows {
		v := besideValueAt{Field: strings.TrimSpace(r.Field), Start: besideValue{Text: besideText(r.Before, r.BeforeMsg)}, Want: besideValue{Text: besideText(r.After, r.AfterMsg)}}
		if r.Reads != "" {
			v.Want.Text = r.Reads
		}
		if gone && plan.Back == nil {
			v.Start.Text, v.Unseen = "", blind[r.Field]
		} else if !r.HasBefore {
			v.Unseen = true
		}
		if v.Start.Text == Redacted || strings.Contains(v.Want.Text, Redacted) {
			v.Unseen = true
		}
		v.Start.List = besideListOf(found, v.Start.Text)
		v.Want.List = v.Start.List || besideListOf(c.Input, v.Want.Text)
		out = append(out, v)
	}
	return out, len(out) > 0
}

// besideText is the value of a row, "" for one that says there is none.
func besideText(s string, m *i18n.Msg) string {
	if m != nil && !m.Module && m.Key == "nothing" {
		return ""
	}
	return strings.TrimSpace(s)
}

// besideListOf says text is a list somewhere in what was read, written with commas.
func besideListOf(v any, text string) bool {
	if !strings.Contains(text, besideSeparator) {
		return false
	}
	switch x := v.(type) {
	case map[string]any:
		for _, y := range x {
			if besideListOf(y, text) {
				return true
			}
		}
	case []any:
		if plain(x) {
			return len(x) > 1 && besideValue{Text: cellWords(x), List: true}.sameAs(besideValue{Text: text})
		}
		return slices.ContainsFunc(x, func(y any) bool { return besideListOf(y, text) })
	case []string:
		return len(x) > 1 && besideValue{Text: strings.Join(x, besideSeparator), List: true}.sameAs(besideValue{Text: text})
	}
	return false
}

// compareAfter reads everything again and compares.
func (e *Engine) compareAfter(ctx context.Context, d Def, h *besideHead) error {
	h.AfterStart = e.cfg.Now()
	conns, err := e.besideConns(ctx)
	if err != nil {
		return err
	}
	a := &besideAfter{e: e, h: h, conns: conns, from: h.Started, shared: map[string]*besideShared{}, clk: &clock{stop: ctx.Done()}, along: map[string]map[string]bool{}}
	// What was found before the script ran stays as it was, for another try.
	why, notes := slices.Clone(h.Why), slices.Clone(h.Notes)
	h.ByTask, h.ByScript = Kinds{}, Kinds{}
	err = a.compare(ctx, d)
	if err != nil {
		h.Why, h.Notes = why, notes
	}
	return err
}

type besideAfter struct {
	e      *Engine
	h      *besideHead
	conns  map[string]Conn
	from   time.Time
	clk    *clock
	shared map[string]*besideShared
	lists  besideListsNow

	mu     sync.Mutex
	moving bool
	failed map[string]bool
	along  map[string]map[string]bool // fields that changed along with the task's, by connection
}

// besideShared is a value that several things change, such as the members of one group.
type besideShared struct {
	things         int
	planned        bool            // the task changes it for at least one of them
	gets, loses    map[string]bool // what the task adds and removes, those it leaves out apart
	last           besideValue
	added, removed map[string]bool
	list           bool
	start, now     besideValue
	seen           bool
	cell           besideCell
}

// besideListsNow is what changed in the lists themselves.
type besideListsNow struct {
	rows  map[int][]besideExtra
	gone  map[int]string
	fresh []besideFresh
	// dealt are the rows that left a list of a comparison because of a change to them. The next
	// comparison can find them in another of its lists.
	dealt map[string]bool
}

// besideFresh is a thing that wasn't in the list before.
type besideFresh struct {
	thing besideThing
	in    string // the row, by besideListed.row
}

// row is a row in any of the lists of the same comparison, or "" when nothing says so.
func (l besideListed) row(mark string) string {
	if l.Compared == "" || !strings.HasPrefix(mark, "id:") {
		return ""
	}
	return l.Compared + "\x1f" + mark
}

// besideKeyOf is an input as text, the same for equal inputs.
func besideKeyOf(in map[string]any) string {
	raw, _ := json.Marshal(in)
	return string(raw)
}

func (c *besideChange) target(r besideValueAt, nth int) string {
	return strings.Join([]string{c.Conn, c.Read, besideKeyOf(c.ReadInput), r.Field, strconv.Itoa(nth)}, "\x1f")
}

// eachField goes through a change's values with the number each has among those of its name.
func (c *besideChange) eachField(rows []besideValueAt, visit func(r besideValueAt, key string)) {
	nth := map[string]int{}
	for _, r := range rows {
		visit(r, c.target(r, nth[r.Field]))
		nth[r.Field]++
	}
}

func (a *besideAfter) entries(visit func(i int, x besideEntry) error) error {
	return eachKept(besideFiles{a.e.cfg.Store}, a.h.ID, besideEntries, 0, a.h.Change.Entries, func(i int, x besideEntry) (bool, error) {
		return true, visit(i, x)
	})
}

func (a *besideAfter) compare(ctx context.Context, d Def) error {
	h := a.h
	a.failed = map[string]bool{}
	if fileSum(d.Own) != h.Sum {
		h.Why = append(h.Why, i18n.F("The task was changed after you pressed Before."))
	}
	if h.AfterStart.Sub(h.BeforeDone) > besideOld {
		h.Notes = append(h.Notes, i18n.F("Before was pressed more than a day ago, so others may have changed something since."))
	}
	a.findShared()
	if err := a.relist(ctx, d); err != nil {
		return err
	}
	progressOf(ctx).add(h.Change.Entries)
	rows := besideList[BesideRow]{files: besideFiles{a.e.cfg.Store}, id: h.ID, kind: besideRows}
	t := newBesideTally(rows.add)
	n := 0
	add := func(x besideThing) error {
		n++
		x.N = n
		return t.add(x)
	}
	paced := withPace(ctx, &pace{clock: a.clk})
	var part []besideEntry
	flush := func() error {
		out := make([]besideThing, len(part))
		first := n
		besideEach(ctx, len(part), func(i int) {
			out[i] = a.thing(paced, first+i, part[i])
			progressOf(ctx).checked(1)
		})
		if ctx.Err() != nil {
			return ctx.Err()
		}
		for _, x := range out {
			if err := add(x); err != nil {
				return err
			}
		}
		part = part[:0]
		return nil
	}
	if err := a.entries(func(_ int, x besideEntry) error {
		if part = append(part, x); len(part) == besideAtOnce {
			return flush()
		}
		return nil
	}); err != nil {
		return err
	}
	if err := flush(); err != nil {
		return err
	}
	var rest []besideThing
	for _, f := range a.lists.fresh {
		if !a.lists.dealt[f.in] {
			rest = append(rest, f.thing)
		}
	}
	for _, x := range append(rest, a.leftOver()...) {
		if err := add(x); err != nil {
			return err
		}
	}
	if err := rows.flush(); err != nil {
		return err
	}
	for _, c := range slices.Sorted(maps.Keys(a.failed)) {
		h.Why = append(h.Why, i18n.F("%s could not be read.", i18n.V(c)))
	}
	// Even one pending field of a partly changed row may be the script's next step.
	if !h.ScriptAt.IsZero() && (a.moving || slices.ContainsFunc(t.groups, func(g *besideGroup) bool { return g.State == BesideOnlyTask })) {
		h.Why = append(h.Why, i18n.F("The script may still be running. Allow more time before After."))
	} else if a.moving {
		h.Why = append(h.Why, i18n.F("Some values were still changing: read again right after, they were different."))
	}
	for _, c := range slices.Sorted(maps.Keys(a.along)) {
		h.Notes = append(h.Notes, i18n.F("Also changed in %s with the rest: %s.", i18n.V(c), i18n.V(strings.Join(slices.Sorted(maps.Keys(a.along[c])), ", "))))
	}
	if why := a.ownChanges(); why != nil {
		h.Why = append(h.Why, *why)
	}
	return a.e.finishBeside(h, t, rows.n)
}

// ownChanges says that incentru changed something itself where the script did.
func (a *besideAfter) ownChanges() *i18n.Msg {
	on := map[string]bool{}
	for _, c := range a.h.Change.Conns {
		on[c] = true
	}
	hit, all := map[string]bool{}, true
	if a.e.cfg.Changes != nil {
		made, known := a.e.cfg.Changes(a.from)
		all = known
		for _, x := range made {
			if x.Change && x.OK && !x.DryRun && on[x.Connection] {
				hit[x.Connection] = true
			}
		}
	}
	runs, err := a.e.Runs()
	if err != nil {
		all = false
	}
	for _, r := range runs {
		if r.Plan == nil || r.Started.IsZero() || r.State == RunPlanned || r.State != RunRunning && r.State != RunUndoing && !r.Beat.IsZero() && r.Beat.Before(a.from) {
			continue
		}
		if r.State != RunRunning && r.State != RunUndoing && r.Started.Before(a.from) && r.Beat.IsZero() {
			continue
		}
		in := map[string]bool{}
		changesIn(r.Plan, in)
		for c := range in {
			if on[c] {
				hit[c] = true
			}
		}
	}
	switch {
	case len(hit) > 0:
		return note(i18n.F("incentru itself changed something in %s in between.", i18n.V(strings.Join(slices.Sorted(maps.Keys(hit)), ", "))))
	case !all:
		return note(i18n.F("incentru no longer knows whether it changed something itself in between."))
	}
	return nil
}

// findShared finds the values that several things change.
func (a *besideAfter) findShared() {
	_ = a.entries(func(_ int, x besideEntry) error {
		if x.Why != nil {
			return nil
		}
		mine := map[string]bool{}
		for _, c := range x.Changes {
			c.eachField(c.Rows, func(r besideValueAt, key string) {
				if r.Unseen {
					return
				}
				s := a.shared[key]
				if s == nil {
					s = &besideShared{start: r.Start, cell: besideCell{Conn: c.On, Field: r.Field, What: c.Title}}
					a.shared[key] = s
				}
				if !mine[key] {
					s.things++
					mine[key] = true
				}
				s.list = s.list || r.Start.List || r.Want.List
				add, gone := besideDelta(r.Start, r.Want)
				if r.Planned {
					s.last, s.planned = r.Want, true
					s.gets, s.loses = besideJoin(s.gets, add), besideJoin(s.loses, gone)
				}
				s.added, s.removed = besideJoin(s.added, add), besideJoin(s.removed, gone)
			})
		}
		return nil
	})
	maps.DeleteFunc(a.shared, func(_ string, s *besideShared) bool { return s.things < 2 || !s.planned })
}

func besideJoin(into map[string]bool, more []string) map[string]bool {
	if into == nil && len(more) > 0 {
		into = map[string]bool{}
	}
	for _, x := range more {
		into[x] = true
	}
	return into
}

func besideParts(v besideValue) []string {
	var out []string
	for _, x := range strings.Split(v.Text, besideSeparator) {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

// besideDelta is what a list gets and loses to become another.
func besideDelta(from, to besideValue) (added, removed []string) {
	a, b := besideParts(from), besideParts(to)
	has := map[string]bool{}
	for _, x := range a {
		has[x] = true
	}
	will := map[string]bool{}
	for _, x := range b {
		if will[x] = true; !has[x] {
			added = append(added, x)
		}
	}
	for _, x := range a {
		if !will[x] {
			removed = append(removed, x)
		}
	}
	return added, removed
}

// thing reads differences twice. At night even values that agree are checked again,
// since nobody saw the script finish.
func (a *besideAfter) thing(ctx context.Context, at int, x besideEntry) besideThing {
	out := besideThing{Key: x.Name, Look: besideLooks(x.Row)}
	if x.Skipped {
		out.Cells = []besideCell{{State: BesideUnseen}}
		return out
	}
	s := a.see(ctx, x)
	if !a.h.ScriptAt.IsZero() || slices.ContainsFunc(s.cells, func(c besideCell) bool { return c.State != BesideSame && c.State != BesideUnseen }) {
		again := a.see(ctx, x)
		if !besideAlike(s.cells, again.cells) {
			a.mu.Lock()
			a.moving = true
			a.mu.Unlock()
			s = again
		}
	}
	out.Cells = append(s.cells, a.rowCells(at, x, s)...)
	if len(out.Cells) == 0 && !s.looked && a.lists.rows == nil {
		out.Cells = []besideCell{{State: BesideUnseen}}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for c := range s.failed {
		a.failed[c] = true
	}
	for c, fields := range s.along {
		if a.along[c] == nil {
			a.along[c] = map[string]bool{}
		}
		maps.Copy(a.along[c], fields)
	}
	for key, v := range s.shared {
		if y := a.shared[key]; y != nil {
			y.now, y.seen = v, true
		}
	}
	for _, m := range s.mine {
		if m.task {
			a.h.ByTask.count(m.kind, m.sure, 1)
		}
		if m.script {
			a.h.ByScript.count(m.kind, m.sure, 1)
		}
	}
	return out
}

func besideAlike(a, b []besideCell) bool {
	return slices.EqualFunc(a, b, func(x, y besideCell) bool {
		return x.Conn == y.Conn && x.Field == y.Field && x.What == y.What && x.State == y.State && x.Script.sameAs(y.Script)
	})
}

// besideLooks are the values of a row, to say what those that differ have in common.
func besideLooks(row any) []besideLook {
	m, _ := row.(map[string]any)
	flat := flatten(m)
	var out []besideLook
	for _, k := range arranged(flat, "", nil) {
		out = append(out, besideLook{preview.Humanize(k), cellWords(flat[k])})
	}
	return out
}

// besideSeen is what was read of one thing after the script ran.
type besideSeen struct {
	cells  []besideCell
	looked bool
	failed map[string]bool
	shared map[string]besideValue
	along  map[string]map[string]bool
	mine   []besideMade
	// covered are the values of the changes the task would make, and moved the connections where
	// the script made one of them.
	covered map[string][]besideCell
	moved   map[string]bool
	// unseen says the task would make a change that can't be read back, so the script may have made it.
	unseen bool
}

type besideMade struct {
	kind         string
	sure         bool
	task, script bool
}

// see reads one thing again and compares its values.
func (a *besideAfter) see(ctx context.Context, x besideEntry) *besideSeen {
	s := &besideSeen{failed: map[string]bool{}, shared: map[string]besideValue{}, along: map[string]map[string]bool{}, covered: map[string][]besideCell{}, moved: map[string]bool{}}
	type merged struct {
		cell    besideCell
		conn    string
		planned bool
		unseen  bool
		list    bool
		removes bool
		shared  *besideShared
		aside   besideValue // what the task would make of it, when it leaves it alone
	}
	var order []string
	all := map[string]*merged{}
	type looked struct {
		c   *besideChange
		now any
	}
	var founds []looked
	places := map[string]string{} // where the script moved what the task moves too
	missing := map[string]bool{}
	for _, was := range x.Changes {
		c := was.at(places)
		cell := besideCell{Conn: c.On, What: c.Title}
		made := besideMade{kind: c.Kind, sure: c.Sure, task: !c.Aside && x.Why == nil}
		if c.Unseen {
			cell.State = BesideUnseen
			s.cells = append(s.cells, cell)
			if made.task {
				s.mine = append(s.mine, made)
				s.unseen = s.unseen || c.Kind != ""
			}
			continue
		}
		conn, ok := a.conns[c.Conn]
		var found map[string]any
		var gone bool
		failed := !ok
		if ok {
			found, gone, failed = a.e.besideRead(ctx, conn, c.Read, c.ReadInput)
		}
		if failed {
			s.failed[c.On] = true
			cell.State = BesideUnseen
			s.cells = append(s.cells, cell)
			continue
		}
		s.looked = true
		plan := c.plan(conn)
		if gone && !c.Gone && plan.Back == nil && c.Kind != contract.KindRemoved {
			// It isn't there any more, so none of its values say anything.
			if key := c.Conn + "\x1f" + besideKeyOf(c.ReadInput); !missing[key] {
				missing[key] = true
				s.cells = append(s.cells, besideCell{Conn: c.On, Field: i18n.F("Entry").English(), What: c.Title,
					Start: besideValue{Text: i18n.F("exists").English()}, State: BesideOnlyScript})
			}
			continue
		}
		rows, _ := c.values(plan, found, gone)
		now := map[string]besideValueAt{}
		c.eachField(rows, func(r besideValueAt, key string) { now[key] = r })
		script, task := false, false
		c.eachField(c.Rows, func(r besideValueAt, key string) {
			v, there := now[key]
			m := all[key]
			if m == nil {
				m = &merged{cell: besideCell{Conn: c.On, Field: r.Field, What: c.Title, Start: r.Start, Task: r.Start}, conn: c.Conn}
				all[key] = m
				order = append(order, key)
			}
			if r.Unseen || !there || v.Unseen {
				m.unseen = true
				return
			}
			m.cell.Script = v.Start
			m.list = m.list || r.Start.List || r.Want.List || v.Start.List
			m.removes = m.removes || c.Kind == contract.KindRemoved
			script = script || !v.Start.sameAs(r.Start)
			if sh := a.shared[key]; sh != nil {
				m.shared = sh
				s.shared[key] = v.Start
			}
			if !r.Planned || x.Why != nil {
				m.aside = r.Want
				return
			}
			task = true
			if m.list && m.planned {
				add, gone := besideDelta(r.Start, r.Want)
				m.cell.Task = besideChanged(m.cell.Task, add, gone)
			} else {
				m.cell.Task = r.Want
			}
			m.planned = true
		})
		if was.Action == "move" && conn.C.Manifest().Key == "ldap" && script {
			if from, to := besideMove(was.Input); from != "" {
				places[from] = to
			}
		}
		made.task, made.script = made.task && task, script
		if made.task || made.script {
			s.mine = append(s.mine, made)
		}
		if script {
			s.moved[c.Conn] = true
		}
		if c.Found != nil && !gone {
			founds = append(founds, looked{was, besideJSON(found)})
		}
	}
	for _, key := range order {
		m := all[key]
		c := m.cell
		c.Script.List, c.Task.List, c.Start.List = m.list, m.list, m.list
		if m.unseen {
			c.State = BesideUnseen
			c.Script, c.Task, c.Start = besideValue{}, besideValue{}, besideValue{}
			s.cells = append(s.cells, c)
			continue
		}
		if m.removes && c.Script.Text == "" && m.planned {
			c.Task = c.Script
		}
		if m.shared != nil {
			switch {
			case m.list || m.shared.list:
				own := c
				if !m.planned {
					own.Task = m.aside
				}
				own = besideOwnPart(own)
				if !m.planned {
					own.Start.Text = besideWithout(own.Start, m.shared.loses)
					own.Script.Text = besideWithout(own.Script, m.shared.gets)
					own.Task = own.Start // the task leaves it as it was
				}
				c = own
			case m.planned:
				c.Task = m.shared.last
			default:
				continue // it shows with the things that the task changes it for
			}
		}
		s.covered[m.conn] = append(s.covered[m.conn], c)
		if !m.planned && besideJustNow(c.Script.Text, a.from, a.e.cfg.Now()) {
			continue
		}
		if !c.judge(m.planned) {
			if !m.planned {
				c.Task = besideValue{}
			}
			s.cells = append(s.cells, c)
		}
	}
	for _, f := range founds {
		a.extras(s, x, f.c.Conn, f.c.On, f.c.Title, f.c.Found, f.now)
	}
	for _, r := range x.Reads {
		conn, ok := a.conns[r.Conn]
		if !ok {
			s.failed[r.On] = true
			continue
		}
		out, gone, failed := a.e.besideRead(ctx, conn, r.Action, r.Input)
		if failed {
			s.failed[r.On] = true
			continue
		}
		s.looked = true
		var now any
		if !gone {
			now = besideJSON(out)
		}
		a.extras(s, x, r.Conn, r.On, r.Title, r.Out, now)
	}
	return s
}

// besideOwnPart is a list that others change too, with only what the task gives it or takes from it
// for this thing.
func besideOwnPart(c besideCell) besideCell {
	add, gone := besideDelta(c.Start, c.Task)
	has := map[string]bool{}
	for _, x := range besideParts(c.Script) {
		has[x] = true
	}
	var start, script []string
	for _, x := range gone {
		start = append(start, x)
		if has[x] {
			script = append(script, x)
		}
	}
	for _, x := range add {
		if has[x] {
			script = append(script, x)
		}
	}
	c.Start.Text, c.Task.Text, c.Script.Text = strings.Join(start, besideSeparator), strings.Join(add, besideSeparator), strings.Join(script, besideSeparator)
	return c
}

// besideWithout is a list without the parts that another thing's change deals with.
func besideWithout(v besideValue, others map[string]bool) string {
	return strings.Join(slices.DeleteFunc(besideParts(v), func(x string) bool { return others[x] }), besideSeparator)
}

func besideChanged(v besideValue, add, gone []string) besideValue {
	out := slices.DeleteFunc(besideParts(v), func(x string) bool { return slices.Contains(gone, x) })
	for _, x := range add {
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return besideValue{Text: strings.Join(out, besideSeparator), List: true}
}

// leftOver are the members that a list several things share got or lost besides the task's.
func (a *besideAfter) leftOver() []besideThing {
	var out []besideThing
	for _, key := range slices.Sorted(maps.Keys(a.shared)) {
		s := a.shared[key]
		if !s.list && !s.now.List || !s.seen {
			continue
		}
		add, gone := besideDelta(s.start, s.now)
		add = slices.DeleteFunc(add, func(x string) bool { return s.added[x] })
		gone = slices.DeleteFunc(gone, func(x string) bool { return s.removed[x] })
		if len(add)+len(gone) == 0 {
			continue
		}
		c := s.cell
		c.Start, c.Script = besideValue{strings.Join(gone, besideSeparator), true}, besideValue{strings.Join(add, besideSeparator), true}
		c.State = BesideOnlyScript
		out = append(out, besideThing{Key: c.Field, Cells: []besideCell{c}})
	}
	return out
}

// at is the change with the places that a move before it gave.
func (c *besideChange) at(places map[string]string) *besideChange {
	if len(places) == 0 {
		return c
	}
	moved := *c
	var swap func(v any) any
	swap = func(v any) any {
		switch x := v.(type) {
		case string:
			if to, ok := places[strings.ToLower(x)]; ok {
				return to
			}
		case map[string]any:
			out := make(map[string]any, len(x))
			for k, y := range x {
				out[k] = swap(y)
			}
			return out
		}
		return v
	}
	moved.Input, _ = swap(c.Input).(map[string]any)
	moved.ReadInput, _ = swap(c.ReadInput).(map[string]any)
	return &moved
}

// besideMove is where a directory's entry was and where the change puts it, by its input.
func besideMove(in map[string]any) (from, to string) {
	dn, parent := plainText(in["dn"]), plainText(in["new_parent_dn"])
	first, _, ok := strings.Cut(dn, ",")
	if !ok || parent == "" || strings.HasSuffix(first, `\`) {
		return "", ""
	}
	return strings.ToLower(dn), first + "," + parent
}

// besideJustNow says the value is a time between Before and After: the system wrote it when the
// script changed something else.
func besideJustNow(text string, from, to time.Time) bool {
	t, _, ok := momentOf(text, true)
	return ok && !t.Before(from.Add(-time.Minute)) && !t.After(to.Add(time.Minute))
}

// besideExtra is a value that changed in what was read.
type besideExtra struct {
	Name       string
	Start, Now besideValue
	// Whole says the thing itself came or went.
	Whole bool
}

// extras adds what else changed in what was read, apart from what the task's own changes show.
func (a *besideAfter) extras(s *besideSeen, x besideEntry, conn, on, title string, start, now any) {
	var found []besideExtra
	besideDiff("", start, now, &found)
	a.takeExtras(s, x, conn, on, title, found)
}

func (a *besideAfter) takeExtras(s *besideSeen, x besideEntry, conn, on, title string, found []besideExtra) {
	till := a.e.cfg.Now()
	n := 0
	for _, f := range found {
		if besideJustNow(f.Now.Text, a.from, till) || s.covers(x, conn, f) {
			continue
		}
		if s.moved[conn] && !f.Whole && besideAlong(f) {
			if s.along[on] == nil {
				s.along[on] = map[string]bool{}
			}
			s.along[on][preview.Humanize(f.Name)] = true
			continue
		}
		c := besideCell{Conn: on, Field: preview.Humanize(f.Name), What: title, Start: f.Start, Script: f.Now, State: BesideOnlyScript}
		if slices.ContainsFunc(s.cells, func(o besideCell) bool {
			return o.Conn == c.Conn && FoldColumn(o.Field) == FoldColumn(c.Field) && o.Script.sameAs(c.Script)
		}) {
			continue
		}
		if n++; n > besideExtras {
			return
		}
		s.cells = append(s.cells, c)
	}
}

// besideCounters are the words in the names of fields that count: systems change these by themselves
// when something else changes.
var besideCounters = map[string]bool{"count": true, "counter": true, "version": true, "revision": true, "rev": true, "total": true, "sequence": true, "generation": true}

// besideAlong says the change is of a kind that systems make by themselves when something else
// changes: a number in a field whose name says that it counts.
func besideAlong(f besideExtra) bool {
	words := strings.Fields(strings.ToLower(preview.Humanize(f.Name)))
	if len(words) == 0 || !besideCounters[words[len(words)-1]] {
		return false
	}
	for _, v := range []besideValue{f.Start, f.Now} {
		if text := strings.TrimSpace(v.Text); text != "" {
			if _, err := strconv.ParseFloat(text, 64); err != nil {
				return false
			}
		}
	}
	return true
}

// covers says the task's own changes to the thing already tell about the value.
func (s *besideSeen) covers(x besideEntry, conn string, f besideExtra) bool {
	last := f.Name
	if i := strings.LastIndexAny(last, " ."); i >= 0 {
		last = last[i+1:]
	}
	if f.Whole {
		want := contract.KindMade
		if f.Now.Text == "" {
			want = contract.KindRemoved
		}
		return slices.ContainsFunc(x.Changes, func(c *besideChange) bool { return c.Conn == conn && !c.Aside && c.Kind == want })
	}
	for _, c := range s.covered[conn] {
		if FoldColumn(f.Name) == FoldColumn(c.Field) {
			return true
		}
		now := strings.TrimSpace(f.Now.Text)
		if c.Script.sameAs(c.Start) {
			continue
		}
		// Another field may end in the same word, such as the name of somebody's manager.
		if FoldColumn(last) == FoldColumn(c.Field) && (c.Start.sameAs(f.Start) || c.Script.sameAs(f.Now) || besideCoded(f)) {
			return true
		}
		if now == "" {
			continue
		}
		if c.Script.sameAs(f.Now) || !f.Now.List && len(now) > 2 && slices.Contains(besideParts(c.Script), now) {
			return true
		}
	}
	return false
}

// besideCoded says the value is one that a change may show in other words: a yes or no, a number or
// a date.
func besideCoded(f besideExtra) bool {
	for _, v := range []besideValue{f.Start, f.Now} {
		text := strings.TrimSpace(v.Text)
		if text == "" || text == "true" || text == "false" {
			continue
		}
		if _, err := strconv.ParseFloat(text, 64); err == nil {
			continue
		}
		if _, _, ok := momentOf(text, true); !ok {
			return false
		}
	}
	return true
}

// besideNoise are fields that count the changes to a thing.
var besideNoise = map[string]bool{"usnchanged": true, "etag": true, "resourceversion": true, "whenchanged": true, "modifytimestamp": true, "entrycsn": true}

// besideDiff finds the values that differ between two readings.
func besideDiff(name string, a, b any, out *[]besideExtra) {
	join := func(k string) string {
		if name == "" {
			return k
		}
		return name + " " + k
	}
	if x, ok := a.(map[string]any); ok {
		if y, ok := b.(map[string]any); ok {
			keys := map[string]bool{}
			for k := range x {
				keys[k] = true
			}
			for k := range y {
				keys[k] = true
			}
			for _, k := range slices.Sorted(maps.Keys(keys)) {
				if !besideNoise[FoldColumn(k)] {
					besideDiff(join(k), x[k], y[k], out)
				}
			}
			return
		}
	}
	if x, ok := a.([]any); ok || a == nil {
		if y, ok2 := b.([]any); (ok2 || b == nil) && (ok || ok2) && !(plain(x) && plain(y)) {
			besideDiffList(name, x, y, out)
			return
		}
	}
	if plain(a) && plain(b) {
		_, la := a.([]any)
		_, lb := b.([]any)
		x, y := besideValue{cellWords(a), la || lb}, besideValue{cellWords(b), la || lb}
		if !x.sameAs(y) {
			*out = append(*out, besideExtra{Name: name, Start: x, Now: y})
		}
		return
	}
	*out = append(*out, besideExtra{Name: name, Start: besideValue{Text: thingWord(a)}, Now: besideValue{Text: thingWord(b)}, Whole: true})
}

func thingWord(v any) string {
	if empty(v) {
		return ""
	}
	if s := thingName(v); s != "" {
		return s
	}
	return i18n.F("exists").English()
}

// besideDiffList compares two lists of things, whose order means nothing.
func besideDiffList(name string, a, b []any, out *[]besideExtra) {
	id, _ := besideIDIn(besideRowsOf(a), "")
	if other, _ := besideIDIn(besideRowsOf(b), ""); id == "" || other != id && len(b) > 0 {
		id = ""
	}
	now := map[string][]any{}
	for _, x := range b {
		m := markOf(x, id)
		now[m] = append(now[m], x)
	}
	for _, x := range a {
		m := markOf(x, id)
		if same := now[m]; len(same) > 0 {
			now[m] = same[1:]
			if id != "" {
				besideDiff(strings.TrimSpace(name+" "+thingName(x)), x, same[0], out)
			}
			continue
		}
		*out = append(*out, besideExtra{Name: name, Start: besideValue{Text: thingWord(x)}, Whole: true})
	}
	for _, x := range b {
		if m := markOf(x, id); len(now[m]) > 0 {
			now[m] = now[m][1:]
			*out = append(*out, besideExtra{Name: name, Now: besideValue{Text: thingWord(x)}, Whole: true})
		}
	}
}

type besideRowsOf []any

func (r besideRowsOf) Len() int                { return len(r) }
func (r besideRowsOf) At(i int) (rowOf, error) { return rowOf{both: both{real: r[i]}}, nil }

// besideJSON is v as it is once it was kept.
func besideJSON(v any) any {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out any
	if json.Unmarshal(raw, &out) != nil {
		return nil
	}
	return out
}

// relist reads again the lists that a system gave, and finds what changed in them.
func (a *besideAfter) relist(ctx context.Context, d Def) error {
	h := a.h
	want := map[string]besideListed{}
	for _, l := range h.Change.Lists {
		if l.ID == "" {
			h.Notes = append(h.Notes, i18n.F("Nothing names the rows of the list for %s, so what changed in the list itself isn't compared.", i18n.M(l.Title)))
			continue
		}
		want[l.Stage] = l
	}
	if len(want) == 0 {
		return nil
	}
	g, err := a.e.keptGiven(h.ID)
	if err != nil {
		return err
	}
	a.lists.rows, a.lists.gone, a.lists.dealt = map[int][]besideExtra{}, map[int]string{}, map[string]bool{}
	ask := &besideAsk{lists: func(st Stage, _ string, rows rowSet) (bool, error) {
		l, ok := want[st.Key]
		if !ok {
			return true, nil
		}
		delete(want, st.Key)
		return true, a.relisted(ctx, l, rows)
	}}
	p, err := a.e.plan(ctx, d, Request{Inputs: besidePasswords(d, g.Inputs), Tables: g.Tables, beside: ask}, nil, planFrom{searcher: a.e.searcher(ctx), conns: a.e.conns})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err == nil {
		defer p.dropTables()
		h.Why = append(h.Why, besideGaps(p)...)
		if stop := p.Stopped(); len(stop) > 0 {
			err = &InputError{Msg: stop[0]}
		}
	}
	if err != nil {
		h.Why = append(h.Why, i18n.F("The task's lists could not be read again: %s", besideReason(err)))
	} else if len(want) > 0 {
		h.Why = append(h.Why, i18n.F("The task's lists could not all be read again."))
	}
	return nil
}

func besideReason(err error) i18n.Msg {
	if m := besideWhy(err); m != nil {
		return *m
	}
	return i18n.V(errText(err))
}

// relisted compares a list with the things that were kept of it.
func (a *besideAfter) relisted(ctx context.Context, l besideListed, rows rowSet) error {
	at := make(map[string]int, rows.Len())
	if err := eachRow(rows, func(i int, x rowOf) error {
		m := markOf(x.real, l.ID)
		if _, twice := at[m]; twice {
			i = -1
		}
		at[m] = i
		return ctx.Err()
	}); err != nil {
		return err
	}
	if err := a.entries(func(n int, x besideEntry) error {
		if x.Stage != l.Stage || x.Mark == "" {
			return ctx.Err()
		}
		i, ok := at[x.Mark]
		delete(at, x.Mark)
		if !ok {
			a.lists.gone[n] = l.Title
			return ctx.Err()
		}
		if i < 0 {
			return ctx.Err()
		}
		now, err := rows.At(i)
		if err != nil {
			return err
		}
		var found []besideExtra
		besideDiff("", x.Row, besideJSON(now.real), &found)
		if len(found) > 0 {
			a.lists.rows[n] = found
		}
		return ctx.Err()
	}); err != nil {
		return err
	}
	var fresh []int
	for _, i := range at {
		if i >= 0 {
			fresh = append(fresh, i)
		}
	}
	slices.Sort(fresh)
	for _, i := range fresh {
		x, err := rows.At(i)
		if err != nil {
			return err
		}
		a.lists.fresh = append(a.lists.fresh, besideFresh{in: l.row(markOf(x.real, l.ID)), thing: besideThing{Key: thingName(x.real), Look: besideLooks(x.real),
			Cells: []besideCell{{Field: i18n.F("In the list").English(), What: l.Title, Script: besideValue{Text: i18n.F("yes").English()}, State: BesideOnlyScript}}}})
	}
	return nil
}

// rowCells is what changed in the thing's row of the list.
func (a *besideAfter) rowCells(at int, x besideEntry, s *besideSeen) []besideCell {
	if x.Mark == "" || a.lists.rows == nil {
		return nil
	}
	if title, gone := a.lists.gone[at]; gone {
		if len(s.moved) > 0 || s.unseen {
			if i := slices.IndexFunc(a.h.Change.Lists, func(l besideListed) bool { return l.Stage == x.Stage }); i >= 0 {
				if in := a.h.Change.Lists[i].row(x.Mark); in != "" {
					a.mu.Lock()
					a.lists.dealt[in] = true
					a.mu.Unlock()
				}
			}
			return nil // the change that both made, or may have made, took it out of the list
		}
		return []besideCell{{Field: i18n.F("In the list").English(), What: title, Start: besideValue{Text: i18n.F("yes").English()}, State: BesideOnlyScript}}
	}
	var out []besideCell
	for _, c := range a.connsOf(x) {
		before := len(s.cells)
		a.takeExtras(s, x, c.Conn, c.On, c.Title, a.lists.rows[at])
		out = append(out, s.cells[before:]...)
		s.cells = s.cells[:before]
		break
	}
	return out
}

// connsOf is where the thing's changes are made, or nowhere for one that has none.
func (a *besideAfter) connsOf(x besideEntry) []*besideChange {
	if len(x.Changes) > 0 {
		return x.Changes[:1]
	}
	return []*besideChange{{}}
}

func besideSize(v any) int { return len(fmt.Sprint(v)) }
