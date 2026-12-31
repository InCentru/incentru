// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/doing"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/preview"
	"github.com/InCentru/incentru/internal/rules"
)

// check works out the rows' plans, a few at a time.
func (e *Engine) check(ctx context.Context, j *listJob, rr *rowReader, s *index.Searcher) {
	defer e.drop(j)
	ctx, job := e.showRows(ctx, doing.Plan, j)
	defer job.End()
	conns, connsErr := e.conns(ctx)
	from := planFrom{searcher: s, conns: func(context.Context) ([]Conn, error) { return conns, connsErr }}
	rows := make([]rowInputs, len(j.plans))
	for i := range rows {
		rows[i] = rr.row(i)
	}
	people := make([]*NewPerson, len(rows))
	if j.d.joining() {
		e.nameAll(j, rr, rows, people, s, conns)
	}
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		sem   = make(chan struct{}, checkParallel)
		clk   = &clock{stop: j.stop}
		early = map[int]string{} // what could not be read, for the first rows that were planned
		asked = 0
		down  *i18n.Msg
	)
	for i, row := range rows {
		if row.why != nil {
			j.change(func(l *RowList) {
				r := &l.Rows[i]
				r.Name, r.State, r.Why = row.name, RowWrong, row.why
			})
			continue
		}
		sem <- struct{}{}
		mu.Lock()
		stop := down != nil
		mu.Unlock()
		if stop || j.stopping() {
			<-sem
			break
		}
		order := asked
		asked++
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			req := Request{Inputs: row.inputs, Steps: rr.req.Steps, Systems: rr.req.Systems, By: rr.req.By}
			f := from
			f.person = people[i]
			p, err := e.planRow(ctx, clk, j.d, req, f)
			res := judge(p, err, row)
			res.N = j.table.Numbers[i]
			if res.State == RowReady {
				j.plans[i] = p
			}
			j.change(func(l *RowList) {
				l.Rows[i] = res
				job.Progress(len(l.Rows)-l.Count(RowWaiting), len(l.Rows))
			})
			if order < listGivesUp {
				mu.Lock()
				defer mu.Unlock()
				early[order] = unread(p, err)
				if early[0] != "" && len(early) == listGivesUp {
					for _, x := range early {
						if x != early[0] {
							return
						}
					}
					down = bad("%s could not be read, so the rows cannot be checked. Try again when it works.", i18n.V(early[0]))
				}
			}
		}()
	}
	wg.Wait()
	now := e.cfg.Now()
	j.change(func(l *RowList) {
		l.State, l.Expires = ListChecked, now.Add(PlanTTL)
		switch {
		case down != nil:
			l.Problem = down
		case l.Count(RowWaiting) > 0:
			l.Problem = bad("The check was stopped.")
		default:
			return
		}
		// Part of a list never runs because the check ended early.
		for i := range l.Rows {
			if r := &l.Rows[i]; r.State == RowReady {
				r.State = RowWaiting
			}
		}
	})
}

// nameAll works out who each row's accounts are for, in the order of the rows, so that no two get
// the same login or address.
func (e *Engine) nameAll(j *listJob, rr *rowReader, rows []rowInputs, people []*NewPerson, s *index.Searcher, conns []Conn) {
	n := newNamer(s, conns)
	checked := make([]map[string]any, len(rows))
	// first says the row is the first one to use the login, or the address, written in it.
	type first struct{ login, email bool }
	own := make([]first, len(rows))
	now := e.cfg.Now()
	for i := range rows {
		if rows[i].why != nil {
			continue
		}
		in, _, err := check(j.d.Needed(rr.req.Steps), rows[i].inputs, now)
		if err != nil {
			rows[i].why = why(err)
			continue
		}
		// What is written in the spreadsheet is not suggested to anyone else.
		checked[i] = in
		login, email := inputText(in, "login"), inputText(in, "email")
		usedLogin, usedEmail := n.used(login, email)
		own[i] = first{!usedLogin, !usedEmail}
		n.use(login, email)
	}
	logins, emails := map[string]int{}, map[string]int{}
	for i := range rows {
		if checked[i] == nil {
			continue
		}
		// What is written in the row itself is not in the way of what is suggested for it.
		login, email := inputText(checked[i], "login"), inputText(checked[i], "email")
		n.give(login, email, own[i].login, own[i].email)
		p, err := namedPerson(j.d.Inputs, s, func() *namer { return n }, checked[i])
		n.use(login, email)
		if err != nil {
			rows[i].why = why(err)
			continue
		}
		login, email = strings.ToLower(p.Login), strings.ToLower(p.Email)
		if at, ok := logins[login]; ok {
			rows[i].why = bad("The login %s is also in row %s.", i18n.V(p.Login), i18n.V(fmt.Sprint(at)))
			continue
		}
		if at, ok := emails[email]; ok {
			rows[i].why = bad("The address %s is also in row %s.", i18n.V(p.Email), i18n.V(fmt.Sprint(at)))
			continue
		}
		n.use(p.Login, p.Email)
		logins[login], emails[email] = rr.table.Numbers[i], rr.table.Numbers[i]
		people[i] = p
	}
}

// why is an error of planning as a person reads it.
func why(err error) *i18n.Msg {
	var in *InputError
	var problem *ProblemError
	switch {
	case errors.As(err, &in):
		return &in.Msg
	case errors.As(err, &problem):
		return &problem.Msg
	}
	return note(i18n.V(err.Error()))
}

// planRow plans one row. When a system says there were too many requests, it waits and plans the
// row again: a plan only reads.
func (e *Engine) planRow(ctx context.Context, c *clock, d Def, req Request, from planFrom) (*Plan, error) {
	for try := 1; ; try++ {
		if !c.wait(ctx) {
			return nil, errStopped
		}
		pc := &pace{clock: c, plans: true, before: try - 1}
		p, err := e.plan(withPace(ctx, pc), d, req, nil, from)
		if !pc.limited.Load() {
			return p, err
		}
		if try == paceTries {
			return nil, &InputError{Msg: i18n.F("The system had too many requests to check this row. Try again later.")}
		}
	}
}

var errStopped = errors.New("stopped")

// unread names the systems whose values now a plan could not read, or is "".
func unread(p *Plan, err error) string {
	if err != nil || p == nil {
		return ""
	}
	return p.unread(func(*Step) bool { return true })
}

// unread names the systems that the steps asked for could not read, or is "".
func (p *Plan) unread(asked func(st *Step) bool) string {
	var out []string
	for _, s := range p.Systems {
		for _, st := range s.Steps {
			if !asked(st) {
				continue
			}
			for _, it := range st.Items {
				failed := it.Preview != nil && it.Preview.ReadFailed || !st.Changes && it.State == StateFailed && it.Message != ""
				if failed && !slices.Contains(out, s.Conn) {
					out = append(out, s.Conn)
				}
			}
		}
	}
	return strings.Join(out, ", ")
}

// firstCut is what a row says when one of its steps leaves out a part of its list, or nil.
func firstCut(p *Plan) *i18n.Msg {
	if cuts := p.Cuts(); len(cuts) > 0 {
		return &cuts[0]
	}
	return nil
}

// judge says what a row's plan comes to: ready, wrong and why, or nothing to change.
func judge(p *Plan, err error, in rowInputs) ListRow {
	r := ListRow{Name: in.name, State: RowWrong}
	switch {
	case errors.Is(err, errStopped):
		r.State = RowWaiting
		return r
	case err != nil:
		r.Why = why(err)
		return r
	}
	values := p.passwordValues()
	r.Name = redactString(r.Name, values)
	r.Changes = rowChanges(p)
	if !p.At.IsZero() {
		r.Why = bad("This day is still to come. Leave the row out, or do it by itself.")
		return r
	}
	if b := p.Stopped(); len(b) > 0 {
		r.Why = &b[0]
		return r
	}
	if p.Brake != nil {
		r.Why = &p.Brake.Msg
		return r
	}
	on := 0
	var leftOut *i18n.Msg
	for _, s := range p.Systems {
		switch {
		case s.Off:
		case s.LeftOut != nil:
			if leftOut == nil {
				leftOut = s.LeftOut
			}
		default:
			on++
		}
	}
	if on == 0 {
		r.State, r.Why = RowNothing, bad("Every system is left out.")
		if leftOut != nil {
			r.State, r.Why = RowWrong, leftOut
		}
		return r
	}
	readFailure := ""
	changed := false
	var undone *System // a block that changes nothing, and not because all is already so
	for _, s := range p.Systems {
		if s.Off || s.LeftOut != nil {
			continue
		}
		if b := s.Things; b != nil {
			changed = changed || b.Changes > 0
			if b.Changes == 0 && (b.Counts[ThingWrong] > 0 || b.Counts[ThingLeftOut] > 0) && (undone == nil || undone.Things.Counts[ThingWrong] == 0) {
				undone = s
			}
		}
		for _, st := range s.Steps {
			if st.On && st.Changes && st.Later && !st.Skipped {
				changed = true
			}
			for _, it := range st.Items {
				if !st.Changes {
					if it.State == StateFailed && readFailure == "" {
						readFailure = it.Message
					}
					continue
				}
				if !st.On || st.Skipped {
					continue
				}
				if len(it.Problems) > 0 {
					r.Text = redactString(strings.Join(it.Problems, " "), values)
					return r
				}
				if len(in.typed) > 1 || len(in.typed) == 1 && it.Before["found"] != true {
					// Only the system could have said that there is such a thing, and what it said is
					// about one thing only.
					r.Why = bad("%s is not in %s.", i18n.V(strings.Join(in.typed, ", ")), i18n.V(s.Conn))
					return r
				}
				changed = changed || !it.Same
			}
		}
	}
	switch {
	case changed:
		r.State = RowReady
		r.Why = firstCut(p)
	case readFailure != "":
		r.Text = redactString(readFailure, values)
	case p.noneFound() != nil:
		r.State, r.Why = RowWrong, p.noneFound()
	case undone != nil:
		if undone.Things.Counts[ThingWrong] == 0 {
			r.State = RowNothing
		}
		r.Why = note(ThingsMsg(undone))
	case leftOut != nil:
		r.State, r.Why = RowNothing, leftOut
	default:
		r.State, r.Why = RowNothing, note(NothingMsg())
	}
	return r
}

// shownBy are the changes of the LDAP connector whose previews show everything they set.
var shownBy = []string{"unlock", "enable", "disable", "modify", "group_add_member", "group_remove_member",
	"set_group_members", "change_group_members", "update_group", "rename_folder"}

// namesPerson matches preview rows that show the name of the person an input gives by an id. Two
// people can have the same name, so equal rows don't say that it is the same person.
var namesPerson = regexp.MustCompile(`\bget\(before, *['"]person['"]|\bbefore\.person\b`)

// showsAll says the preview of a change shows every value the input sets, so when none of those
// differs the change changes nothing.
func showsAll(c connector.Connector, action string, in map[string]any) bool {
	m := connector.ModuleOf(c)
	if m == nil {
		return false
	}
	if m.Key == "ldap" {
		return slices.Contains(shownBy, action)
	}
	a := m.Actions[action]
	if _, ok := c.(connector.Previewer); ok && !connector.Extendable(c) {
		return true // a connector written in Go shows all it sets
	}
	if a == nil || a.Preview == nil || a.Preview.Read == "" {
		return false
	}
	if namesPerson.MatchString(a.Preview.Rows) {
		return false
	}
	for k, v := range in {
		// A row for a value left empty may be left out, and one for a value with parts of its own
		// may only say that there are several.
		if empty(v) || !flat(v, 2) {
			return false
		}
		shown := a.Preview.Rows
		if _, many := v.([]any); !many {
			// What the read looks up is what the change is about. A read of a list may not find
			// all of it.
			shown += " " + a.Preview.Input
		}
		if !regexp.MustCompile(`\binput\.` + regexp.QuoteMeta(k) + `\b`).MatchString(shown) {
			return false
		}
	}
	return true
}

// flat says v is one value, a list of them, or an object of those at most depth objects deep.
func flat(v any, depth int) bool {
	switch x := v.(type) {
	case []any:
		return !slices.ContainsFunc(x, func(v any) bool { return !flat(v, 0) })
	case map[string]any:
		for _, v := range x {
			if depth == 0 || !flat(v, depth-1) {
				return false
			}
		}
		return depth > 0
	}
	return true
}

// sends says the input holds one of the passwords.
func sends(in map[string]any, passwords []string) bool {
	return slices.ContainsFunc(passwords, func(pw string) bool { return holds(in, pw) })
}

// already says the item's preview read the values now and each of them is what the change sets.
func already(it *Item) bool {
	if it.Preview == nil || len(it.Preview.Rows) == 0 || it.Preview.ReadFailed || it.Preview.ReadAt.IsZero() || len(it.Preview.Rows) >= preview.MaxRows {
		return false
	}
	for _, row := range it.Preview.Rows {
		// A value that was cut short can differ further on, and one that hides a password does not
		// say whether it is the same.
		if !row.HasBefore || row.Before != row.After || row.After == "" || strings.HasSuffix(row.After, "…") || strings.Contains(row.After, Redacted) {
			return false
		}
	}
	return true
}

func rowChanges(p *Plan) []RowChange {
	var out []RowChange
	for _, s := range p.Systems {
		if s.Off || s.LeftOut != nil {
			continue
		}
		if s.Things != nil {
			if s.Things.Changes > 0 {
				out = append(out, RowChange{Conn: strings.Join(s.Things.Conns, ", "), Title: s.StageTitle, Undo: s.Things.Undo})
			}
			continue
		}
		for _, st := range s.Steps {
			if !st.Changes || !st.On || st.Skipped {
				continue
			}
			c := RowChange{Conn: s.Conn, Connector: s.Connector, Title: st.Title, Undo: st.Undo}
			if st.Later {
				c.Names = st.Names
				out = append(out, c)
				continue
			}
			for _, it := range st.Items {
				if it.Same {
					continue
				}
				c.Preview = it.Preview
				out = append(out, c)
			}
		}
	}
	return out
}

// StartList runs the rows that are ready, in the background, one after the other, exactly as they
// were checked. without are the numbers of rows the person leaves out. A row that fails does not
// stop the others, unless the first few all do.
func (e *Engine) StartList(ctx context.Context, id string, without []int, by By) (*RowList, error) {
	j, err := e.job(id)
	if err != nil {
		return nil, err
	}
	now := e.cfg.Now()
	ready := func() error {
		j.mu.Lock()
		defer j.mu.Unlock()
		switch {
		case j.list.State != ListChecked:
			return ErrListState
		case now.After(j.list.Expires):
			return fmt.Errorf("list %q: %w", id, ErrNotFound)
		case !slices.ContainsFunc(j.list.Rows, func(r ListRow) bool { return r.State == RowReady && !slices.Contains(without, r.N) }):
			return ErrNoRows
		case e.cfg.Made == nil && slices.ContainsFunc(j.plans, func(p *Plan) bool { return p != nil && p.MakesPasswords() }):
			return ErrPassword
		}
		return nil
	}
	if err := ready(); err != nil {
		return nil, err
	}
	by.Who = rules.From(ctx)
	by.OK = slices.Concat(by.OK, rules.OKs(ctx))
	for i, p := range j.plans {
		if p != nil && !slices.Contains(without, j.list.Rows[i].N) {
			if err := e.mayStart(ctx, p, by.OK, by); err != nil {
				return nil, err
			}
			break // the rows are plans of one task
		}
	}
	if err := e.take(j); err != nil {
		return nil, err
	}
	unhold := func() {}
	// Another call may have started it in the meantime.
	if err = ready(); err == nil && e.cfg.Store != nil {
		unhold, err = e.cfg.Store.holdList(id)
	}
	if err != nil {
		e.drop(j)
		return nil, err
	}
	j.change(func(l *RowList) {
		l.State, l.Started, l.By = ListRunning, now, by
		for i := range l.Rows {
			if r := &l.Rows[i]; r.State == RowReady && slices.Contains(without, r.N) {
				r.State = RowOut
				j.plans[i] = nil
			}
		}
	})
	if err := e.saveList(j, true); err != nil {
		j.change(func(l *RowList) { l.State, l.Started = ListChecked, time.Time{} })
		unhold()
		e.drop(j)
		return nil, err
	}
	go e.runList(context.WithoutCancel(ctx), j, unhold)
	return e.listNow(j), nil
}

// saveList keeps the list, at most once a second unless now is set.
func (e *Engine) saveList(j *listJob, now bool) error {
	if e.cfg.Store == nil || !now && time.Since(j.saved) < time.Second {
		return nil
	}
	j.saved = time.Now()
	err := e.cfg.Store.saveList(e.listNow(j))
	if err != nil {
		e.cfg.Log.Warn("a list could not be saved", "list", j.id(), "err", err)
	}
	return err
}

func (e *Engine) runList(ctx context.Context, j *listJob, unhold func()) {
	defer e.drop(j)
	defer unhold()
	ctx, job := e.showRows(ctx, doing.Task, j)
	defer job.End()
	c := &clock{stop: j.stop}
	ctx = withPace(ctx, &pace{clock: c})
	ran, failed, all := 0, 0, 0
	for _, p := range j.plans {
		if p != nil {
			all++
		}
	}
	var problem *i18n.Msg
	for i, p := range j.plans {
		if p == nil {
			continue
		}
		if j.stopping() || !c.wait(ctx) {
			break
		}
		if problem = e.ruledOut(ctx, p); problem != nil {
			break
		}
		job.Progress(ran+1, all)
		if e.runRow(ctx, j, i, p) {
			failed++
		}
		j.plans[i] = nil
		ran++
		if ran == listGivesUp && failed == ran {
			problem = bad("The first %s rows did not work, so incentru did not go on.", i18n.V(fmt.Sprint(listGivesUp)))
			break
		}
	}
	now := e.cfg.Now()
	j.change(func(l *RowList) {
		l.State, l.Finished, l.Problem = ListDone, now, problem
		for i := range l.Rows {
			if r := &l.Rows[i]; r.State == RowReady {
				r.State = RowNotRun
				l.State = ListStopped
			}
		}
	})
	clear(j.plans)
	_ = e.saveList(j, true)
}

// runRow runs one row and reports whether it failed.
func (e *Engine) runRow(ctx context.Context, j *listJob, i int, p *Plan) bool {
	// What the list keeps of the row must not hold the password it was given.
	values := p.passwordValues()
	run := &Run{ID: newID(), Plan: p, State: RunRunning}
	j.change(func(l *RowList) {
		run.By, run.List, run.Row = l.By, l.ID, l.Rows[i].N
		l.Rows[i].State, l.Rows[i].Run = StateRunning, run.ID
	})
	// A change is never made before the disk says that its row started.
	if err := e.saveList(j, true); err != nil {
		j.change(func(l *RowList) {
			r := &l.Rows[i]
			r.State, r.Run, r.Text = StateFailed, "", err.Error()
		})
		return true
	}
	for _, s := range p.Systems {
		for _, st := range s.Steps {
			for _, it := range st.Items {
				if it.State == "" {
					it.State = StatePending
				}
			}
		}
	}
	e.execute(ctx, run, false, func() {})
	why, text := failure(run)
	j.change(func(l *RowList) {
		r := &l.Rows[i]
		r.State, r.Undo = StateDone, undoOf(run)
		if run.Failed() {
			r.State = StateFailed
		}
		r.Text = redactString(text, values)
		if why != nil {
			m := why.Map(func(s string) string { return redactString(s, values) })
			r.Why = &m
		} else if text == "" {
			r.Why = firstCut(p)
		}
		l.Made = l.Made || len(run.Made) > 0
	})
	_ = e.saveList(j, false)
	return run.Failed()
}

// failure is why the run failed: the first step that did, with its system when there are several.
func failure(r *Run) (*i18n.Msg, string) {
	for _, s := range r.Plan.Systems {
		for _, st := range s.Steps {
			for _, it := range st.Items {
				if it.State != StateFailed && it.State != StateCancelled {
					continue
				}
				if it.Note != nil {
					return it.Note, ""
				}
				if it.Message != "" && len(r.Plan.Systems) > 1 {
					return nil, s.Conn + ": " + it.Message
				}
				return nil, it.Message
			}
		}
	}
	return nil, ""
}

// undoOf says whether what the run changed can be undone; see ListRow.Undo.
func undoOf(r *Run) string {
	can, not := 0, 0
	for _, s := range r.Plan.Systems {
		if b := s.Things; b != nil {
			if b.Undo == "yes" || b.Undo == "part" {
				can++
			}
			if b.Undo == "no" || b.Undo == "part" {
				not++
			}
		}
		for _, st := range s.Steps {
			for _, it := range st.Items {
				switch {
				case !st.Changes || it.State != StateDone || it.Unchanged:
				case it.CanUndo():
					can++
				default:
					not++
				}
			}
		}
	}
	switch {
	case can > 0 && not > 0:
		return "part"
	case can > 0:
		return "yes"
	case not > 0:
		return "no"
	}
	return ""
}

// UndoList takes back, in the background, what the rows changed that can be undone, the last row
// first: the rows with the numbers in only, or all of them.
func (e *Engine) UndoList(ctx context.Context, id string, only []int) (*RowList, error) {
	j, err := e.job(id)
	if err != nil {
		return nil, err
	}
	var todo []int
	ready := func() error {
		j.mu.Lock()
		defer j.mu.Unlock()
		if !j.list.Over() {
			return ErrListState
		}
		if e.cfg.Now().Sub(j.list.Finished) > UndoFor {
			return ErrTooLate
		}
		todo = nil
		for i, r := range j.list.Rows {
			if (r.Undo == "yes" || r.Undo == "part") && (len(only) == 0 || slices.Contains(only, r.N)) {
				todo = append(todo, i)
			}
		}
		if len(todo) == 0 {
			return ErrNoRows
		}
		return nil
	}
	if err := ready(); err != nil {
		return nil, err
	}
	if err := e.take(j); err != nil {
		return nil, err
	}
	unhold := func() {}
	if err = ready(); err == nil && e.cfg.Store != nil {
		unhold, err = e.cfg.Store.holdList(id)
	}
	if err != nil {
		e.drop(j)
		return nil, err
	}
	e.lists.mu.Lock()
	e.lists.jobs[id] = j
	e.lists.mu.Unlock()
	before := ""
	j.change(func(l *RowList) { before, l.State = l.State, ListUndoing })
	if err := e.saveList(j, true); err != nil {
		j.change(func(l *RowList) { l.State = before })
		unhold()
		e.drop(j)
		return nil, err
	}
	go func() {
		defer e.drop(j)
		defer unhold()
		c := &clock{stop: j.stop}
		ctx, job := e.showRows(withPace(context.WithoutCancel(ctx), &pace{clock: c}), doing.Undo, j)
		defer job.End()
		undone := 0
		for _, i := range slices.Backward(todo) {
			if j.stopping() || !c.wait(ctx) {
				break
			}
			undone++
			job.Progress(undone, len(todo))
			e.undoRow(ctx, j, i)
		}
		j.change(func(l *RowList) {
			l.State = before
			if can, _ := l.CanUndo(); can == 0 && l.Count(StateUndone) > 0 {
				l.State = ListUndone
			}
		})
		_ = e.saveList(j, true)
	}()
	return e.listNow(j), nil
}

func (e *Engine) undoRow(ctx context.Context, j *listJob, i int) {
	row := ListRow{}
	list := ""
	j.change(func(l *RowList) { list, row = l.ID, l.Rows[i] })
	run, err := e.rowRun(list, row.Run)
	var steps []UndoStep
	if err == nil {
		steps, run, err = e.undoRun(ctx, run, nil, false)
	}
	j.change(func(l *RowList) {
		r := &l.Rows[i]
		r.Why, r.Text = nil, ""
		if run != nil {
			r.Undo = undoOf(run)
		}
		ok := err == nil
		for _, u := range steps {
			if u.OK {
				continue
			}
			if ok {
				r.Why, r.Text = u.Note, u.Message
			}
			ok = false
		}
		switch {
		case err != nil:
			r.Text = err.Error()
		case ok:
			r.State = StateUndone
			if r.Undo != "" {
				r.Why = bad("A part of what it changed can't be undone from here.")
			}
		}
	})
	_ = e.saveList(j, false)
}

// ListResult is the spreadsheet the list came from, in format "csv" or "xlsx", with a column that
// says what happened to each row, and the logins and passwords incentru made. Those are in the
// first result only: after it they are gone from memory. When the spreadsheet is no longer in
// memory, the rows are given by their number and name. say writes a message in the person's
// language.
func (e *Engine) ListResult(id, format string, say func(i18n.Msg) string) ([]byte, error) {
	if format != "csv" {
		format = "xlsx"
	}
	j, err := e.job(id)
	if err != nil {
		return nil, err
	}
	l := e.listNow(j)
	if !l.Over() && l.State != ListChecked {
		return nil, ErrListState
	}
	j.mu.Lock()
	src := j.table
	j.mu.Unlock()
	word := func(s string) string { return say(i18n.F(s)) }
	out := connector.Table{Name: word("Rows")}
	if src != nil {
		out.Name, out.Columns = src.Name, slices.Clone(src.Columns)
	} else {
		out.Columns = []string{word("Row"), word("Name")}
	}
	add := func(name string) int {
		base := name
		for n := 2; slices.Contains(out.Columns, name); n++ {
			name = fmt.Sprintf("%s (%d)", base, n)
		}
		out.Columns = append(out.Columns, name)
		return len(out.Columns) - 1
	}
	happened := add(word("What happened"))
	made := make([][]MadePassword, len(l.Rows))
	var systems []string
	if l.Made && l.Over() {
		now := e.cfg.Now()
		for i, r := range l.Rows {
			if r.Run == "" {
				continue
			}
			made[i] = e.cfg.Made.take(r.Run, now)
			for _, p := range made[i] {
				if !slices.Contains(systems, p.Conn) {
					systems = append(systems, p.Conn)
				}
			}
		}
	}
	at := map[string]int{}
	for _, s := range systems {
		if len(systems) == 1 {
			at[s] = add(word("Login"))
			add(word("Password"))
		} else {
			at[s] = add(say(i18n.F("Login in %s", i18n.V(s))))
			add(say(i18n.F("Password in %s", i18n.V(s))))
		}
	}
	own := func(s string) string { return CellText(format, s) }
	for i, r := range l.Rows {
		row := make([]string, len(out.Columns))
		if src != nil {
			copy(row[:happened], src.Rows[i])
			for c := range src.Rows[i] {
				row[c] = listCellOf(src, i, c).full()
			}
		} else {
			row[0], row[1] = fmt.Sprint(r.N), own(r.Name)
		}
		row[happened] = own(happenedTo(r, say))
		for _, p := range made[i] {
			row[at[p.Conn]], row[at[p.Conn]+1] = own(p.Login), own(p.Password)
		}
		out.Rows = append(out.Rows, row)
	}
	return connector.WriteTable(format, []connector.Table{out})
}

// CellText is a text for a cell. A spreadsheet program would run some texts from a CSV file as a
// formula.
func CellText(format, s string) string {
	if format == "csv" && s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// happenedTo says in one text what happened to a row.
func happenedTo(r ListRow, say func(i18n.Msg) string) string {
	why := r.Text
	if r.Why != nil {
		why = say(*r.Why)
	}
	text := ""
	switch r.State {
	case StateDone:
		text = say(i18n.F("Done"))
	case StateFailed:
		text = say(i18n.F("Failed"))
	case StateStopped:
		text = say(i18n.F("Stopped"))
	case StateUndone:
		text = say(i18n.F("Undone"))
	case RowNotRun:
		text = say(i18n.F("Not run"))
	case RowWrong, RowOut:
		text = say(i18n.F("Left out"))
	case RowNothing, RowReady, RowWaiting:
		text = say(i18n.F("Not run"))
	}
	if why == "" {
		return text
	}
	return text + ": " + why
}

// noneFound says what the person asked for is not in the system, when a step was left out because
// the search for it gave an empty list, or nil.
func (p *Plan) noneFound() *i18n.Msg {
	for _, s := range p.Systems {
		if s.Off || s.LeftOut == nil {
			continue
		}
		if s.Each != nil {
			if m := p.askedFor(s.Each.Step, splitPath(s.Each.List), s.Each.People); m != nil {
				return m
			}
		}
		for _, g := range s.Given {
			if g.From != nil {
				path := splitPath(g.From.Value)
				if m := p.askedFor(g.From.Step, path[:max(0, len(path)-1)], g.Person); m != nil {
					return m
				}
			}
		}
	}
	return nil
}

// askedFor says that what the person gave for the step's search is not in its system, when the list
// at path in what the step gave is empty and one answer alone was searched for.
func (p *Plan) askedFor(step string, path []string, person bool) *i18n.Msg {
	i := slices.IndexFunc(p.Systems, func(x *System) bool { return step != "" && x.Stage == step })
	if i < 0 || len(p.Systems[i].Steps) == 0 {
		return nil
	}
	src := p.Systems[i]
	out, state := src.output()
	if n, ok := sizeAt(out, path); state != StateDone || !ok || n > 0 {
		return nil
	}
	asked := ""
	for _, g := range src.Given {
		if g.Ask == "" {
			continue
		}
		v, ok := p.Inputs[g.Ask].(string)
		if !ok || asked != "" || slices.Contains(p.Passwords, g.Ask) {
			return nil
		}
		asked = v
	}
	switch {
	case asked == "":
		return nil
	case person && strings.Index(asked, "@") > 0:
		return bad("%s has no account in %s.", i18n.V(asked), i18n.V(src.Conn))
	}
	// The search can be for something else than a name, such as a department or a status.
	return bad("Nothing was found for %s in %s.", i18n.V(asked), i18n.V(src.Conn))
}
