// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
)

const (
	// MaxRows is the most rows one list runs.
	MaxRows = 1000
	// MaxListFile is the largest spreadsheet a list is read from, in bytes.
	MaxListFile = 10 << 20
	// tableFor is how long the spreadsheet of a list that ran stays in memory for its result.
	tableFor = 24 * time.Hour
	// checkParallel is how many rows are checked at the same time.
	checkParallel = 4
	// listGivesUp is how many rows fail one after the other, from the first on, before a list
	// stops by itself.
	listGivesUp = 5
)

// RowList is a task run once for each row of a spreadsheet, as it stands. The spreadsheet itself is
// never kept: a list on disk has, for each row, its number, what it is called and what happened.
type RowList struct {
	ID    string `json:"id"`
	Task  string `json:"task"`
	Title string `json:"title"`
	// Connector is the connector of the task's first system, whose words the title is in.
	Connector string    `json:"connector,omitempty"`
	By        By        `json:"by"`
	State     string    `json:"state"`
	Created   time.Time `json:"created"`
	// Expires is until when a checked list can start.
	Expires  time.Time `json:"expires,omitzero"`
	Started  time.Time `json:"started,omitzero"`
	Finished time.Time `json:"finished,omitzero"`
	// Problem says why the list stopped by itself, when it did.
	Problem *i18n.Msg `json:"problem,omitempty"`
	Rows    []ListRow `json:"rows"`
	// Made says rows set passwords that incentru made.
	Made bool `json:"made,omitempty"`
	// Format is the format of the spreadsheet the list came from, "csv" or "xlsx", and "" once it
	// is no longer in memory.
	Format string `json:"-"`
	// Passwords says made passwords wait in memory for the result.
	Passwords bool `json:"-"`
}

// ListRow is one row of a list.
type ListRow struct {
	// N is the row's number in the spreadsheet, and Name what it is about.
	N     int    `json:"n"`
	Name  string `json:"name,omitempty"`
	State string `json:"state"`
	// Why says, in incentru's words, what is wrong with the row, what happened to it or what it
	// leaves out; Text is the system's own words.
	Why  *i18n.Msg `json:"why,omitempty"`
	Text string    `json:"text,omitempty"`
	// Run is the id of the row's run, once it started.
	Run string `json:"run,omitempty"`
	// Undo is "yes" when all the row changed can be undone from here, "part" when some of it can,
	// "no" when none can, and "" when it changed nothing or nobody knows.
	Undo string `json:"undo,omitempty"`
	// Changes are what the row changes, while the list is in memory.
	Changes []RowChange `json:"-"`
}

// RowChange is one change a row makes.
type RowChange struct {
	Conn      string
	Connector string
	Title     string
	// Preview shows the values now and after. It is nil for a change worked out when it runs,
	// which Names says what it goes through.
	Preview *approval.Preview
	Names   []string
	Undo    string
}

// The states of a list.
const (
	ListChecking = "checking"
	ListChecked  = "checked"
	ListRunning  = "running"
	ListDone     = "done"
	ListStopped  = "stopped"
	ListUndoing  = "undoing"
	ListUndone   = "undone"
)

// The states of a row. A row that runs is also StateRunning, StateDone, StateFailed, StateStopped
// or StateUndone.
const (
	RowWaiting = "waiting" // not checked yet
	RowReady   = "ready"
	RowWrong   = "wrong"
	RowNothing = "nothing" // nothing to change
	RowOut     = "out"     // the person left it out
	RowNotRun  = "not_run"
)

// Count is how many rows are in one of the states.
func (l *RowList) Count(states ...string) int {
	n := 0
	for _, r := range l.Rows {
		if slices.Contains(states, r.State) {
			n++
		}
	}
	return n
}

// Total is how many rows the list runs, or ran.
func (l *RowList) Total() int { return len(l.Rows) - l.Count(RowWrong, RowNothing, RowOut) }

// Over says the list ran and nothing works on it.
func (l *RowList) Over() bool {
	return slices.Contains([]string{ListDone, ListStopped, ListUndone}, l.State)
}

// CanUndo counts the rows whose changes can be taken back, and those that changed something that
// cannot.
func (l *RowList) CanUndo() (can, not int) {
	for _, r := range l.Rows {
		switch r.Undo {
		case "yes", "part":
			can++
		case "no":
			not++
		}
	}
	return can, not
}

// ListDraft is a spreadsheet read for a task, before its rows are checked.
type ListDraft struct {
	ID string
	// Sheets are the names of the spreadsheet's sheets that have rows, and Sheet the one read.
	Sheets  []string
	Sheet   string
	Columns []string
	// First are the first rows.
	First [][]string
	Count int
	// Match is, for each column, the key of the input it fills in, FullName or FullNameTurns, or
	// "" when it is not used.
	Match map[string]string

	task    string
	table   connector.Table
	format  string
	expires time.Time
}

// ListRequest is what a person chose for a list: what each column fills in, the inputs that are
// the same for every row, and the steps and systems.
type ListRequest struct {
	Draft   string
	Match   map[string]string
	Inputs  map[string]any
	Steps   map[string]bool
	Systems map[string]bool
	By      By
}

// lists are the drafts and the lists in this process's memory.
type lists struct {
	mu     sync.Mutex
	drafts map[string]*ListDraft
	jobs   map[string]*listJob
	// busy is the list being checked, run or undone.
	busy *listJob
}

// listJob is a list in hand in this process.
type listJob struct {
	mu   sync.Mutex
	list RowList
	d    Def
	// plans are the rows' plans, by place in the list, from the check until each runs.
	plans  []*Plan
	table  *connector.Table
	format string
	stop   chan struct{}
	halted *sync.Once
	done   chan struct{}
	saved  time.Time
}

func (j *listJob) halt() { j.halted.Do(func() { close(j.stop) }) }

// catchUp takes over what another incentru process undid of a list that ran here: stored is the
// list as it is on disk.
func (j *listJob) catchUp(stored *RowList) {
	j.mu.Lock()
	defer j.mu.Unlock()
	l := &j.list
	if !l.Over() || !stored.Over() || len(stored.Rows) != len(l.Rows) || stored.Count(StateUndone) <= l.Count(StateUndone) {
		return
	}
	rows := slices.Clone(stored.Rows)
	for i := range rows {
		rows[i].Changes = l.Rows[i].Changes // only in memory
	}
	*l = *stored
	l.Rows = rows
}

func (j *listJob) stopping() bool {
	select {
	case <-j.stop:
		return true
	default:
		return false
	}
}

// change changes the list under its lock.
func (j *listJob) change(f func(l *RowList)) {
	j.mu.Lock()
	defer j.mu.Unlock()
	f(&j.list)
}

// ListOffered says the task can run for a list: it changes something, asks for something, asks no
// model, and does not wait days between its steps. A job runs for a list in one of its systems, as that
// system's own task.
func (d Def) ListOffered() bool {
	if d.Job != nil || strings.HasPrefix(d.ID, prefixWord) || d.Problem != nil || !d.Changes() || len(d.Fillable()) == 0 || d.AsksModel() {
		return false
	}
	return !slices.ContainsFunc(d.Parts, func(p Part) bool {
		return slices.ContainsFunc(p.Task.Steps, func(st contract.Step) bool { return st.WaitDays > 0 && !st.Optional && !st.Off })
	})
}

// listDef is the task, when it can run for a list, as one: the steps that wait are left out.
func (e *Engine) listDef(ctx context.Context, id string) (Def, error) {
	d, err := e.Def(ctx, id)
	if err != nil {
		return d, err
	}
	if d.Problem != nil {
		return d, &ProblemError{*d.Problem}
	}
	if d.AsksModel() {
		return d, &ProblemError{i18n.F("A task that asks a model cannot be done for a list from here. Let the task go through a table instead.")}
	}
	if !d.ListOffered() {
		return d, ErrNoList
	}
	return d, nil
}

// ReadList reads a spreadsheet for task id and guesses what its columns fill in. name gives the
// format by its extension, and has none for pasted rows, whose result is an Excel file; sheet names the sheet, or is "" for the first with rows.
func (e *Engine) ReadList(ctx context.Context, id, name string, b []byte, sheet string) (*ListDraft, error) {
	d, err := e.listDef(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(b) > MaxListFile {
		return nil, &ListError{i18n.F("The file is larger than %s MB, the most a list can have.", i18n.V(fmt.Sprint(MaxListFile>>20)))}
	}
	format := "xlsx"
	switch strings.ToLower(filepath.Ext(name)) {
	case "":
		name += ".csv"
	case ".csv", ".tsv":
		format = "csv"
	}
	tables, err := connector.ReadTables(name, b)
	if err != nil {
		return nil, &ListError{i18n.V(errText(err))}
	}
	tables = slices.DeleteFunc(tables, func(t connector.Table) bool { return len(t.Rows) == 0 })
	if len(tables) == 0 {
		return nil, &ListError{i18n.F("There are no rows in it. The first row names the columns, and each row after it is one thing to do.")}
	}
	now := e.cfg.Now()
	dr := &ListDraft{ID: newID(), task: d.ID, table: tables[0], format: format, expires: now.Add(PlanTTL)}
	for _, t := range tables {
		dr.Sheets = append(dr.Sheets, t.Name)
		if t.Name == sheet {
			dr.table = t
		}
	}
	t := dr.table
	dr.Sheet, dr.Columns, dr.Count = t.Name, t.Columns, len(t.Rows)
	if dr.Count > MaxRows || t.Cut {
		return nil, &ListError{i18n.F("There are %s rows in it. A list can have at most %s: split it into several files.",
			i18n.V(fmt.Sprint(dr.Count)), i18n.V(fmt.Sprint(MaxRows)))}
	}
	dr.First = t.Rows[:min(len(t.Rows), 5)]
	var remembered map[string]string
	if e.cfg.Store != nil {
		remembered = e.cfg.Store.columns()[d.ID]
	}
	dr.Match = guess(d, e.searcher(ctx), t.Columns, remembered, sayer(ctx, d))
	e.lists.mu.Lock()
	defer e.lists.mu.Unlock()
	e.pruneLists(now)
	e.lists.drafts[dr.ID] = dr
	return dr, nil
}

// sayer translates the words of the task to the language of ctx.
func sayer(ctx context.Context, d Def) func(string) string {
	lang, m := i18n.From(ctx), d.Module()
	return func(s string) string {
		if m != nil {
			if t := m.T(lang, s); t != s {
				return t
			}
		}
		if d.Own != nil {
			return s
		}
		return i18n.T(lang, s)
	}
}

func errText(err error) string {
	if ce, ok := err.(*connector.Error); ok {
		return ce.Message
	}
	return err.Error()
}

// pruneLists forgets what is too old to be used. The caller holds e.lists.mu.
func (e *Engine) pruneLists(now time.Time) {
	maps.DeleteFunc(e.lists.drafts, func(_ string, d *ListDraft) bool { return now.After(d.expires) })
	for id, j := range e.lists.jobs {
		if j == e.lists.busy {
			continue
		}
		j.mu.Lock()
		switch {
		case j.list.State == ListChecking || j.list.State == ListChecked:
			if now.After(j.list.Expires) {
				delete(e.lists.jobs, id)
			}
		case now.Sub(j.list.Finished) > tableFor:
			j.table, j.format = nil, ""
			if e.cfg.Store != nil {
				delete(e.lists.jobs, id)
			}
		}
		j.mu.Unlock()
	}
}

// take makes j the list that is worked on. A list that is only being checked makes way for it.
func (e *Engine) take(j *listJob) error {
	for {
		e.lists.mu.Lock()
		b := e.lists.busy
		if b == nil {
			e.lists.busy = j
			j.mu.Lock()
			j.stop, j.done, j.halted = make(chan struct{}), make(chan struct{}), new(sync.Once)
			j.mu.Unlock()
			e.lists.mu.Unlock()
			return nil
		}
		e.lists.mu.Unlock()
		b.mu.Lock()
		checking := b.list.State == ListChecking
		done := b.done
		b.mu.Unlock()
		if !checking {
			return ErrListBusy
		}
		b.halt()
		<-done
	}
}

func (e *Engine) drop(j *listJob) {
	e.lists.mu.Lock()
	if e.lists.busy == j {
		e.lists.busy = nil
	}
	e.lists.mu.Unlock()
	close(j.done)
}

// CheckList works out every row of a list, in the background: what it changes, or what is wrong
// with it. Nothing changes. ctx gives the language, and the check goes on in it without its end.
func (e *Engine) CheckList(ctx context.Context, req ListRequest) (*RowList, error) {
	now := e.cfg.Now()
	e.lists.mu.Lock()
	dr := e.lists.drafts[req.Draft]
	e.lists.mu.Unlock()
	if dr == nil || now.After(dr.expires) {
		return nil, fmt.Errorf("spreadsheet %q: %w", req.Draft, ErrNotFound)
	}
	d, err := e.listDef(ctx, dr.task)
	if err != nil {
		return nil, err
	}
	if e.cfg.ReadOnly != nil && e.cfg.ReadOnly() {
		return nil, &ListError{i18n.F("incentru may only look at your systems on this computer.")}
	}
	req.Steps = maps.Clone(req.Steps)
	if req.Steps == nil {
		req.Steps = map[string]bool{}
	}
	for _, p := range d.Parts {
		for _, st := range p.Task.Steps {
			if st.WaitDays > 0 {
				req.Steps[p.Conn.Name+"/"+st.Key] = false
			}
		}
	}
	for _, st := range d.Stages {
		for _, p := range st.Def.Parts {
			for _, s := range p.Task.Steps {
				if s.WaitDays > 0 {
					req.Steps[p.Conn.Name+"@"+st.Key+"/"+s.Key] = false
				}
			}
		}
	}
	searcher := e.searcher(ctx)
	rr, err := newRowReader(ctx, d, dr, req, searcher)
	if err != nil {
		return nil, err
	}
	if e.cfg.Store != nil {
		if err := e.cfg.Store.rememberColumns(d.ID, worthKeeping(d, searcher, dr.Columns, req.Match, sayer(ctx, d))); err != nil {
			e.cfg.Log.Warn("the columns of a list could not be remembered", "err", err)
		}
	}
	// As for a run, the name an AI tool gave its job is not what the list is called.
	title := d.Title
	if d.Written != nil {
		title = WrittenTitle
	}
	j := &listJob{d: d, table: &dr.table, format: dr.format, plans: make([]*Plan, len(dr.table.Rows)),
		list: RowList{ID: newID(), Task: d.ID, Title: title, By: req.By, State: ListChecking, Created: now, Expires: now.Add(PlanTTL)}}
	if len(d.Parts) > 0 {
		j.list.Connector = d.Parts[0].Conn.Connector
	}
	for i := range dr.table.Rows {
		j.list.Rows = append(j.list.Rows, ListRow{N: dr.table.Numbers[i], State: RowWaiting})
	}
	if err := e.take(j); err != nil {
		return nil, err
	}
	e.lists.mu.Lock()
	e.pruneLists(now)
	e.lists.jobs[j.list.ID] = j
	e.lists.mu.Unlock()
	go e.check(context.WithoutCancel(ctx), j, rr, searcher)
	return e.GetList(j.list.ID)
}

// worthKeeping is the part of the match to remember. The first row of a spreadsheet without
// column names is a row like any other: a column that is not used is kept only when its name is
// one incentru knows, and one with passwords never.
func worthKeeping(d Def, s *index.Searcher, columns []string, match map[string]string, say func(string) string) map[string]string {
	known := guess(d, s, columns, nil, say)
	out := map[string]string{}
	for _, c := range columns {
		to := match[c]
		secret := slices.ContainsFunc(d.Inputs, func(in contract.TaskInput) bool { return in.Key == to && in.Type == "password" })
		if !secret && (to != "" || known[c] != "") {
			out[c] = to
		}
	}
	return out
}

// job is the list as this process has it, read from disk when it is not in memory.
func (e *Engine) job(id string) (*listJob, error) {
	e.lists.mu.Lock()
	defer e.lists.mu.Unlock()
	if j := e.lists.jobs[id]; j != nil {
		if e.cfg.Store != nil {
			if l, err := e.cfg.Store.loadList(id); err == nil {
				j.catchUp(l)
			}
		}
		return j, nil
	}
	if e.cfg.Store == nil {
		return nil, fmt.Errorf("list %q: %w", id, ErrNotFound)
	}
	l, err := e.cfg.Store.loadList(id)
	if err != nil {
		return nil, err
	}
	return &listJob{list: *l}, nil
}

// GetList is a list as it stands.
func (e *Engine) GetList(id string) (*RowList, error) {
	j, err := e.job(id)
	if err != nil {
		return nil, err
	}
	return e.listNow(j), nil
}

func (e *Engine) listNow(j *listJob) *RowList {
	j.mu.Lock()
	l := j.list
	l.Rows = slices.Clone(l.Rows)
	l.Format = j.format
	j.mu.Unlock()
	if l.Made {
		now := e.cfg.Now()
		l.Passwords = slices.ContainsFunc(l.Rows, func(r ListRow) bool { return r.Run != "" && e.cfg.Made.has(r.Run, now) })
	}
	return &l
}

// Lists are the lists that ran or are running, newest first.
func (e *Engine) Lists() ([]*RowList, error) {
	byID := map[string]*RowList{}
	if e.cfg.Store != nil {
		stored, err := e.cfg.Store.lists()
		if err != nil {
			return nil, err
		}
		for _, l := range stored {
			byID[l.ID] = l
		}
	}
	e.lists.mu.Lock()
	jobs := slices.Collect(maps.Values(e.lists.jobs))
	e.lists.mu.Unlock()
	for _, j := range jobs {
		j.mu.Lock()
		id := j.list.ID
		j.mu.Unlock()
		if l := byID[id]; l != nil {
			j.catchUp(l)
		}
		if l := e.listNow(j); !l.Started.IsZero() {
			byID[l.ID] = l
		}
	}
	out := slices.Collect(maps.Values(byID))
	slices.SortFunc(out, func(a, b *RowList) int { return b.Started.Compare(a.Started) })
	return out, nil
}

// WaitList returns the list once nothing works on it any more, or when ctx ends.
func (e *Engine) WaitList(ctx context.Context, id string) (*RowList, error) {
	j, err := e.job(id)
	if err != nil {
		return nil, err
	}
	j.mu.Lock()
	done := j.done
	j.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-ctx.Done():
		}
	}
	return e.listNow(j), nil
}

// StopList stops the list: the rows being worked on are finished, and no other starts.
func (e *Engine) StopList(id string) (*RowList, error) {
	e.lists.mu.Lock()
	b := e.lists.busy
	e.lists.mu.Unlock()
	if b == nil || b.id() != id {
		return nil, ErrListState
	}
	b.halt()
	return e.listNow(b), nil
}

func (j *listJob) id() string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.list.ID
}

// rowReader turns the rows of a spreadsheet into the inputs of the task.
type rowReader struct {
	d     Def
	req   ListRequest
	table *connector.Table
	s     *index.Searcher
	// columns are the readers, by input key, with the column each reads; full is the column with
	// the whole name, or -1.
	columns map[string]*rowColumn
	full    int
	turns   bool
	seen    map[string]int
}

type rowColumn struct {
	*colReader
	at int
}

func newRowReader(ctx context.Context, d Def, dr *ListDraft, req ListRequest, s *index.Searcher) (*rowReader, error) {
	r := &rowReader{d: d, req: req, table: &dr.table, s: s, columns: map[string]*rowColumn{}, full: -1, seen: map[string]int{}}
	inputs := map[string]contract.TaskInput{}
	for _, in := range d.Fillable() {
		inputs[in.Key] = in
	}
	twice := &ListError{i18n.F("Two columns fill in the same detail. Choose one of them.")}
	for i, c := range dr.Columns {
		to := req.Match[c]
		if to == "" {
			continue
		}
		if (to == FullName || to == FullNameTurns) && d.HasNames() {
			if r.full >= 0 {
				return nil, twice
			}
			r.full, r.turns = i, to == FullNameTurns
			continue
		}
		in, ok := inputs[to]
		if !ok {
			return nil, &ListError{i18n.F("The column %s fills in something the task does not ask for. Choose again.", i18n.V(c))}
		}
		if r.columns[to] != nil {
			return nil, twice
		}
		cr := &colReader{in: in, lang: i18n.From(ctx), words: sayer(ctx, d), whole: takesWhole(d, in), date1904: dr.table.Date1904}
		cells := make([]listCell, 0, len(dr.table.Rows))
		for row := range dr.table.Rows {
			if x := listCellOf(&dr.table, row, i); x.text != "" {
				cells = append(cells, x)
			}
		}
		cr.learn(cells)
		if contract.IsIndexKind(in.Type) && len(cells) > 0 {
			var why *i18n.Msg
			if cr.find, why = newFinder(d, in, s, c, cells); why != nil {
				return nil, &ListError{*why}
			}
		}
		r.columns[to] = &rowColumn{cr, i}
	}
	if len(r.columns) == 0 && r.full < 0 {
		return nil, &ListError{i18n.F("Choose at least one column for the task to use.")}
	}
	if r.full >= 0 && (r.columns["first_name"] != nil || r.columns["last_name"] != nil) {
		return nil, twice
	}
	return r, nil
}

// takesWhole says every action that input in is passed on to takes a whole number.
func takesWhole(d Def, in contract.TaskInput) bool {
	found := false
	whole := func(a *contract.Action, key string) bool {
		p := a.InputProperty(key)
		found = true
		return hasType(p, "integer") && !hasType(p, "number")
	}
	var defOK func(d Def, key string) bool
	defOK = func(d Def, key string) bool {
		for _, st := range d.AllStages() {
			for k, v := range st.Input {
				if v.Ask == key && !defOK(st.Def, k) {
					return false
				}
			}
		}
		if d.Own != nil {
			return true
		}
		for _, p := range d.Parts {
			if d.Action {
				if !whole(actionOf(p), key) {
					return false
				}
				continue
			}
			m := p.Conn.Module()
			for _, st := range p.Task.Steps {
				for k, expr := range st.Input {
					if passedOn(expr) == key && m != nil && m.Actions[st.Action] != nil && !whole(m.Actions[st.Action], k) {
						return false
					}
				}
			}
		}
		return true
	}
	return defOK(d, in.Key) && found
}

// rowInputs are a row's inputs, or why it cannot run.
type rowInputs struct {
	inputs map[string]any
	name   string
	// typed are the things the index does not have: the check must find them.
	typed []string
	why   *i18n.Msg
}

// row reads row i.
func (r *rowReader) row(i int) rowInputs {
	out := rowInputs{inputs: maps.Clone(r.req.Inputs)}
	if out.inputs == nil {
		out.inputs = map[string]any{}
	}
	if r.full >= 0 {
		first, last := splitFull(listCellOf(r.table, i, r.full).text, r.turns)
		out.inputs["first_name"], out.inputs["last_name"] = first, last
	}
	shown := map[string]string{}
	for _, in := range placesFirst(r.d.Inputs) {
		c := r.columns[in.Key]
		if c == nil {
			continue
		}
		delete(out.inputs, in.Key)
		if c.find != nil && out.why == nil {
			c.find.place, out.why = sentPlace(r.d, in, out.inputs, r.s)
			c.find.placeName = titleOf(out.inputs[in.Within])
		}
		x := listCellOf(r.table, i, c.at)
		if x.text == "" {
			continue
		}
		if in.Type != "password" {
			shown[in.Key] = x.text
		}
		v, typed, why := c.read(x)
		if why != nil {
			if out.why == nil {
				out.why = why
			}
			continue
		}
		out.inputs[in.Key] = v
		if typed != "" {
			out.typed = append(out.typed, typed)
		}
	}
	out.name = r.name(out.inputs, shown)
	if out.why != nil {
		return out
	}
	// The same thing twice is most likely a mistake. Two people can have the same name, so their
	// rows must be the same in every column.
	key, _ := json.Marshal(out.inputs)
	same := string(key)
	if r.d.joining() {
		same = strings.Join(r.table.Rows[i], "\x00")
	}
	if n, ok := r.seen[same]; ok {
		out.why = bad("This is the same as row %s.", i18n.V(fmt.Sprint(n)))
		return out
	}
	r.seen[same] = r.table.Numbers[i]
	return out
}

// name is what a row is about: the thing it picks, else the person it is for, else the first
// thing written in it. It is never a password.
func (r *rowReader) name(in map[string]any, shown map[string]string) string {
	if r.d.HasNames() {
		if n := strings.TrimSpace(inputText(in, "first_name") + " " + inputText(in, "last_name")); n != "" {
			return n
		}
	}
	first := ""
	for _, x := range r.d.Inputs {
		if r.columns[x.Key] == nil {
			continue
		}
		if contract.IsIndexKind(x.Type) {
			if t := titleOf(in[x.Key]); t != "" {
				return cutName(t)
			}
			return cutName(shown[x.Key])
		}
		if first == "" {
			first = shown[x.Key]
		}
	}
	return cutName(first)
}

func cutName(s string) string {
	if r := []rune(s); len(r) > 80 {
		return string(r[:79]) + "…"
	}
	return s
}

// ListGiven are the rows of a spreadsheet that ReadList read, with each column named by the input it fills
// in. match is as in a ListRequest. The columns that fill in nothing are left out.
func (e *Engine) ListGiven(ctx context.Context, id, draft string, match map[string]string) (columns []string, rows [][]string, err error) {
	d, err := e.listDef(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	e.lists.mu.Lock()
	dr := e.lists.drafts[draft]
	e.lists.mu.Unlock()
	if dr == nil || dr.task != d.ID || e.cfg.Now().After(dr.expires) {
		return nil, nil, fmt.Errorf("spreadsheet %q: %w", draft, ErrNotFound)
	}
	if match == nil {
		match = dr.Match
	}
	var at []int
	for i, c := range dr.table.Columns {
		to := match[c]
		if to == "" {
			continue
		}
		if slices.Contains(columns, to) {
			return nil, nil, &ListError{i18n.F("Two columns fill in the same detail. Choose one of them.")}
		}
		at, columns = append(at, i), append(columns, to)
	}
	if len(columns) == 0 {
		return nil, nil, &ListError{i18n.F("No column of the file fills in a detail of the task.")}
	}
	for _, r := range dr.table.Rows {
		row := make([]string, len(at))
		for i, c := range at {
			if c < len(r) {
				row[i] = r[c]
			}
		}
		rows = append(rows, row)
	}
	return columns, rows, nil
}

// InputsOf are the task's inputs for each row, for an AI tool that tries some rows. The columns go to the
// inputs by their names, and unused are those that go to none. Nobody is looked up: a person or a thing
// stays as it is written. A row that cannot be read has why in place of its inputs.
func (e *Engine) InputsOf(ctx context.Context, d Def, columns []string, rows [][]string) (inputs []map[string]any, why []*i18n.Msg, unused []string) {
	t := &connector.Table{Columns: columns, Rows: rows}
	named := map[string]string{}
	for _, c := range columns {
		if c == FullName || c == FullNameTurns || slices.ContainsFunc(d.Inputs, func(in contract.TaskInput) bool { return in.Key == c }) {
			named[FoldColumn(c)] = c
		}
	}
	match := guess(d, nil, columns, named, sayer(ctx, d))
	inputs, why = make([]map[string]any, len(rows)), make([]*i18n.Msg, len(rows))
	for i := range rows {
		inputs[i] = map[string]any{}
	}
	for at, c := range columns {
		to := match[c]
		if to == "" {
			unused = append(unused, c)
			continue
		}
		if to == FullName || to == FullNameTurns {
			for i := range rows {
				if x := listCellOf(t, i, at); x.text != "" {
					inputs[i]["first_name"], inputs[i]["last_name"] = splitFull(x.text, to == FullNameTurns)
				}
			}
			continue
		}
		in := d.Inputs[slices.IndexFunc(d.Inputs, func(in contract.TaskInput) bool { return in.Key == to })]
		r := &colReader{in: in, lang: i18n.From(ctx), words: sayer(ctx, d), whole: takesWhole(d, in)}
		var cells []listCell
		for i := range rows {
			if x := listCellOf(t, i, at); x.text != "" {
				cells = append(cells, x)
			}
		}
		r.learn(cells)
		for i := range rows {
			x := listCellOf(t, i, at)
			var v any
			var bad *i18n.Msg
			switch {
			case x.text == "":
				continue
			case contract.IsIndexKind(in.Type) && in.Many:
				v = parts(x.full())
			case contract.IsIndexKind(in.Type):
				v = x.full()
			default:
				v, _, bad = r.read(x)
			}
			if bad != nil && why[i] == nil {
				why[i] = note(i18n.F("%s: %s", i18n.V(c), *bad))
			}
			if bad == nil {
				inputs[i][to] = v
			}
		}
	}
	return inputs, why, unused
}
