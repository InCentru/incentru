// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/rules"
)

// A comparison reads and never changes anything. The work goes on in the background: Start gives
// the comparison's id, and WaitBeside waits for it.

// besideStart is how long a comparison waits for another one of the same task.
const besideStart = time.Second

// BesideGiven is what a person gives for a comparison: what they would give to run the task.
type BesideGiven struct {
	Inputs map[string]any
	Tables map[string]TableGiven
	// Columns and Rows have the task's inputs for several runs of it, a row for each.
	Columns []string
	Rows    [][]string
}

// BesideList is what there is about a task and the script it replaces.
type BesideList struct {
	Task  string `json:"task"`
	Title string `json:"title"`
	// Script is the name of the script, when the task says which one it replaces.
	Script string `json:"script,omitempty"`
	// Changes says the task changes something, so that BesideChange can be used too.
	Changes bool `json:"changes,omitempty"`
	// Kept are the comparisons whose values are still kept, and Past all that are remembered, the
	// newest first.
	Kept []*Beside    `json:"kept,omitempty"`
	Past []BesidePast `json:"past,omitempty"`
	// InARow is how many of the latest agreed with the task as it is now.
	InARow int `json:"in_a_row"`
	// By and Columns are what the person chose last for a file.
	By      string            `json:"by,omitempty"`
	Columns map[string]string `json:"columns,omitempty"`
}

// besideDef is the task to compare.
func (e *Engine) besideDef(ctx context.Context, task string) (Def, error) {
	if e.cfg.Store == nil {
		return Def{}, fmt.Errorf("task %q: %w", task, ErrNotFound)
	}
	d, err := e.Def(ctx, task)
	if err != nil {
		return d, err
	}
	if d.Own == nil || !strings.HasPrefix(d.ID, PrefixOwn) {
		return d, &InputError{Msg: i18n.F("Only a task of your own can be compared with a script.")}
	}
	if len(d.Problems) > 0 {
		return d, &InputError{Msg: d.Problems[0]}
	}
	if d.Problem != nil {
		return d, &InputError{Msg: *d.Problem}
	}
	return d, nil
}

// Besides gives the comparisons of a task.
func (e *Engine) Besides(ctx context.Context, task string) (*BesideList, error) {
	if e.cfg.Store == nil {
		return nil, fmt.Errorf("task %q: %w", task, ErrNotFound)
	}
	d, err := e.Def(ctx, task)
	if err != nil {
		return nil, err
	}
	if d.Own == nil || !strings.HasPrefix(d.ID, PrefixOwn) {
		return nil, &InputError{Msg: i18n.F("Only a task of your own can be compared with a script.")}
	}
	e.cfg.Store.dropOldBeside(e.cfg.Now())
	out := &BesideList{Task: d.ID, Title: d.Title, Changes: d.Changes()}
	if d.Own.Script != nil {
		out.Script = d.Own.Script.Name
	}
	sum := besideSum(d.Own)
	// First, because one that turns out to have stopped is remembered.
	for _, h := range e.cfg.Store.besidesOf(d.ID) {
		if e.besideSees(ctx, h) {
			out.Kept = append(out.Kept, e.besideNow(h, sum))
		}
	}
	note, err := e.cfg.Store.besideNote(d.ID)
	if err != nil {
		return nil, err
	}
	out.InARow, out.By, out.Columns = note.inARow(sum), note.By, note.Columns
	out.Past = slices.Clone(note.Past)
	slices.Reverse(out.Past)
	return out, nil
}

func (e *Engine) besideSees(ctx context.Context, h *besideHead) bool {
	return e.cfg.Rules.Current() == nil || h.Who == rules.From(ctx)
}

// besideHead reads a comparison for whoever asks, with the task it is of.
func (e *Engine) besideHead(ctx context.Context, id string) (*besideHead, Def, error) {
	if e.cfg.Store == nil {
		return nil, Def{}, fmt.Errorf("comparison %q: %w", id, ErrNotFound)
	}
	h, err := e.cfg.Store.loadBeside(id)
	if err != nil {
		return nil, Def{}, err
	}
	d, err := e.Def(ctx, h.Task)
	if err != nil {
		return nil, Def{}, err
	}
	if !e.besideSees(ctx, h) || e.cfg.Now().Sub(h.Started) >= BesideKept {
		return nil, Def{}, fmt.Errorf("comparison %q: %w", id, ErrNotFound)
	}
	return h, d, nil
}

// besideNow is the comparison as it is now. One that says it is being worked out while no process
// has its lock was stopped.
func (e *Engine) besideNow(h *besideHead, sum string) *Beside {
	if h.State == BesideReading || h.State == BesideChecking {
		e.mu.Lock()
		job := e.besides[h.ID]
		e.mu.Unlock()
		if job == nil {
			if unhold, err := e.cfg.Store.holdBeside(h.Task, 0); err == nil {
				if now, err := e.cfg.Store.loadBeside(h.ID); err == nil {
					*h = *now
				}
				if h.State == BesideReading || h.State == BesideChecking {
					e.besideStopped(h, note(i18n.F("It stopped before it was done. Start it again.")))
					_ = e.cfg.Store.saveBeside(h)
				}
				unhold()
			}
		}
	}
	h.Current = h.Sum == sum
	return &h.Beside
}

// besideStopped puts a comparison back to where a person can go on with it: what was read before the
// script ran is still good when the work after it was stopped. A nightly one has missed its time,
// so it is over, and its night is remembered with the reason.
func (e *Engine) besideStopped(h *besideHead, why *i18n.Msg) {
	h.Error = why
	if !h.ScriptAt.IsZero() {
		h.State = BesideFailed
		missed := i18n.F("The comparison stopped")
		if why != nil {
			missed = *why
		}
		if err := e.rememberBeside(h.Task, missedBeside(h.ID, h.ScriptAt, missed)); err != nil {
			e.cfg.Log.Warn("a missed night could not be remembered", "err", err)
		}
		return
	}
	if h.State == BesideReading {
		h.State = BesideFailed
	} else {
		h.State = BesideWaiting
		// How it ended before says nothing of the comparison that stopped.
		h.Verdict, h.BesideCounts, h.Finished = "", BesideCounts{}, time.Time{}
		h.Groups, h.Into, h.Marks, h.Raw, h.Rows = nil, nil, "", "", 0
	}
}

// GetBeside gives a comparison.
func (e *Engine) GetBeside(ctx context.Context, id string) (*Beside, error) {
	h, d, err := e.besideHead(ctx, id)
	if err != nil {
		return nil, err
	}
	return e.besideNow(h, besideSum(d.Own)), nil
}

// startBeside does the work of a comparison in the background, with the lock of its task. The
// work goes on when ctx ends; StopBeside ends it.
func (e *Engine) startBeside(ctx context.Context, h *besideHead, state string, work func(ctx context.Context) error) error {
	unhold, err := e.cfg.Store.holdBeside(h.Task, besideStart)
	if errors.Is(err, ErrBusy) {
		return &InputError{Msg: i18n.F("This task is being compared already. Wait until that is done.")}
	}
	if err != nil {
		return err
	}
	h.State, h.Error = state, nil
	if err := e.cfg.Store.saveBeside(h); err != nil {
		unhold()
		return err
	}
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	job := &planCheck{cancel: cancel, over: make(chan struct{}), at: e.cfg.Now()}
	e.mu.Lock()
	e.besides[h.ID] = job
	e.mu.Unlock()
	go func() {
		err := work(context.WithValue(ctx, progressKey{}, &job.progress))
		switch {
		case ctx.Err() != nil && h.State == BesideReading:
			besideFiles{e.cfg.Store}.drop(h.ID)
		default:
			if ctx.Err() != nil {
				e.besideStopped(h, nil)
			} else if err != nil {
				e.besideStopped(h, note(BesideWhy(err, i18n.V(errText(err)))))
			}
			if err := e.cfg.Store.saveBeside(h); err != nil {
				e.cfg.Log.Warn("a comparison could not be kept", "err", err)
			}
		}
		cancel()
		unhold()
		e.mu.Lock()
		delete(e.besides, h.ID)
		e.mu.Unlock()
		close(job.over)
	}()
	return nil
}

// BesideWhy is what stopped a comparison, in words, or otherwise when err has none for a person.
func BesideWhy(err error, otherwise i18n.Msg) i18n.Msg {
	if m := besideWhy(err); m != nil {
		return *m
	}
	return otherwise
}

func besideWhy(err error) *i18n.Msg {
	var in *InputError
	var list *ListError
	switch {
	case errors.As(err, &in):
		return &in.Msg
	case errors.As(err, &list):
		return &list.Msg
	}
	if m := msgOf(err); m != nil {
		return m
	}
	return why(err)
}

// WaitBeside waits until the comparison is no longer being worked out, or ctx ends.
func (e *Engine) WaitBeside(ctx context.Context, id string) (*Beside, Checking, error) {
	if _, _, err := e.besideHead(ctx, id); err != nil {
		return nil, Checking{}, err
	}
	e.mu.Lock()
	job := e.besides[id]
	e.mu.Unlock()
	var at Checking
	if job != nil {
		select {
		case <-job.over:
		case <-ctx.Done():
		}
		at = job.reached()
	}
	b, err := e.GetBeside(context.WithoutCancel(ctx), id)
	return b, at, err
}

// StopBeside ends the work on a comparison, and waits until it has.
func (e *Engine) StopBeside(ctx context.Context, id string) error {
	if _, _, err := e.besideHead(ctx, id); err != nil {
		return err
	}
	e.mu.Lock()
	job := e.besides[id]
	e.mu.Unlock()
	if job != nil {
		job.cancel()
		select {
		case <-job.over:
		case <-ctx.Done():
		}
	}
	return nil
}

// DropBeside deletes what was read for a comparison. How it ended stays remembered.
func (e *Engine) DropBeside(ctx context.Context, id string) error {
	if err := e.StopBeside(ctx, id); err != nil {
		return err
	}
	besideFiles{e.cfg.Store}.drop(id)
	return nil
}

// DeleteOwn deletes one of the person's own tasks, by its id without the prefix, with what its
// comparisons read.
func (e *Engine) DeleteOwn(ctx context.Context, id string) error {
	if err := e.cfg.Own.Delete(id); err != nil || e.cfg.Store == nil {
		return err
	}
	_ = os.Remove(e.cfg.Store.notePath(versionsDir, noteName(id))) // the earlier versions of its messages
	for _, h := range e.cfg.Store.besidesOf(PrefixOwn + id) {
		e.mu.Lock()
		job := e.besides[h.ID]
		e.mu.Unlock()
		if job != nil {
			job.cancel()
			select {
			case <-job.over:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		besideFiles{e.cfg.Store}.drop(h.ID)
	}
	return nil
}

// dropWaiting removes the comparisons of the task that were started, never got to a result, and
// that the new one takes the place of.
func (e *Engine) dropWaiting(ctx context.Context, h *besideHead) {
	for _, old := range e.cfg.Store.besidesOf(h.Task) {
		if old.ID != h.ID && old.Kind == h.Kind && old.ScriptAt.IsZero() && old.Finished.IsZero() && old.Who == h.Who {
			_ = e.DropBeside(ctx, old.ID)
		}
	}
}

// finish works out what the comparison comes to, and remembers it.
func (e *Engine) finishBeside(h *besideHead, t *besideTally, rows int) error {
	groups, into := t.done()
	h.Groups, h.Into, h.Rows, h.Raw = groups, into, rows, t.marks.String()
	h.BesideCounts, h.State, h.Finished = t.counts, BesideDone, e.cfg.Now()
	return e.settleBeside(h)
}

// settleBeside goes by what the person said of the groups: a thing that differs only in ways that
// are fine counts as the same.
func (e *Engine) settleBeside(h *besideHead) error {
	n, err := e.cfg.Store.besideNote(h.Task)
	if err != nil {
		return err
	}
	fine := make([]bool, len(h.Groups))
	for i := range h.Groups {
		h.Groups[i].Choice = n.Choices[h.Groups[i].key()]
		fine[i] = h.Groups[i].Choice == BesideFine
	}
	var marks []byte
	eachMark(h.Raw, func(m byte, n int) { marks = append(marks, bytes.Repeat([]byte{m}, n)...) })
	if slices.Contains(fine, true) {
		differs := map[int]bool{}
		if err := h.eachRow(e.cfg.Store, 0, func(r BesideRow) bool {
			differs[r.N] = differs[r.N] || !fine[r.Group]
			return true
		}); err != nil {
			return err
		}
		for n, not := range differs {
			if !not && n >= 1 && n <= len(marks) {
				marks[n-1] = markFine
			}
		}
	}
	counts := BesideCounts{UnseenValues: h.UnseenValues}
	for _, m := range marks {
		counts.mark(m)
	}
	h.BesideCounts, h.Marks, h.Verdict = counts, runMarks(marks), counts.verdict()
	// Nobody saw the script end at night, so what only the task would change may be its next step,
	// unless the person said what to make of that difference.
	running := i18n.F("The script may still be running. Allow more time before After.")
	h.Why = slices.DeleteFunc(h.Why, func(m i18n.Msg) bool { return m.English() == running.English() })
	if !h.ScriptAt.IsZero() && slices.ContainsFunc(h.Groups, func(g BesideGroup) bool { return g.State == BesideOnlyTask && g.Choice == "" }) {
		h.Why = append(h.Why, running)
	}
	if len(h.Why) > 0 {
		h.Verdict = BesideUnsure
	}
	past := BesidePast{ID: h.ID, Kind: h.Kind, At: h.Finished, ScriptAt: h.ScriptAt, Verdict: h.Verdict, BesideCounts: h.BesideCounts, Sum: h.Sum}
	return e.rememberBeside(h.Task, past)
}

// MissBeside remembers a night without any of the values a comparison would keep.
func (e *Engine) MissBeside(task string, at time.Time, why i18n.Msg) error {
	if e.cfg.Store == nil {
		return ErrNotFound
	}
	id, err := newBesideID()
	if err != nil {
		return err
	}
	return e.rememberBeside(task, missedBeside(id, at, why))
}

func missedBeside(id string, at time.Time, why i18n.Msg) BesidePast {
	return BesidePast{ID: id, Kind: BesideChange, At: at, ScriptAt: at, Verdict: BesideUnsure, Missed: &why}
}

func (e *Engine) rememberBeside(task string, past BesidePast) error {
	return e.cfg.Store.editBesideNote(task, func(n *besideNote) {
		// Comparing the same values with the same task again says nothing new.
		if i := slices.IndexFunc(n.Past, func(p BesidePast) bool { return p.ID == past.ID && p.Sum == past.Sum }); i >= 0 {
			if n.Past[i].At.Equal(past.At) {
				n.Past[i] = past
				return
			}
			n.Past = slices.Delete(n.Past, i, i+1)
		}
		n.Past = append(n.Past, past)
		n.Past = slices.Delete(n.Past, 0, max(0, len(n.Past)-besidePast))
	})
}

// eachRow goes through the differences from the one at from on, with the groups they ended up in.
func (h *besideHead) eachRow(s *Store, from int, visit func(r BesideRow) bool) error {
	return eachKept(besideFiles{s}, h.ID, besideRows, from, h.Rows, func(_ int, r BesideRow) (bool, error) {
		if r.Group < 0 || r.Group >= len(h.Into) {
			return false, errors.New("a difference has no group")
		}
		r.Group = h.Into[r.Group]
		return visit(r), nil
	})
}

// besideRows is the name of the list of differences.
const besideRows = "rows"

// BesideRows gives the differences of a comparison from the one at from on, those of one group or,
// when group is below 0, of all, and how many there are.
func (e *Engine) BesideRows(ctx context.Context, id string, group, from, limit int) ([]BesideRow, int, error) {
	h, _, err := e.besideHead(ctx, id)
	if err != nil {
		return nil, 0, err
	}
	of, skip, start := h.Rows, 0, max(from, 0)
	if group >= 0 {
		if group >= len(h.Groups) {
			return nil, 0, fmt.Errorf("comparison %q: %w", id, ErrNotFound)
		}
		of, skip, start = h.Groups[group].Count, start, 0
	}
	var out []BesideRow
	if limit > 0 {
		err = h.eachRow(e.cfg.Store, start, func(r BesideRow) bool {
			if group >= 0 && r.Group != group {
				return true
			}
			if skip > 0 {
				skip--
				return true
			}
			out = append(out, r)
			return len(out) < limit
		})
	}
	return out, of, err
}

// VisitBeside goes through every difference of a comparison until visit says stop.
func (e *Engine) VisitBeside(ctx context.Context, id string, visit func(r BesideRow) bool) error {
	h, _, err := e.besideHead(ctx, id)
	if err != nil {
		return err
	}
	return h.eachRow(e.cfg.Store, 0, func(r BesideRow) bool { return ctx.Err() == nil && visit(r) })
}

// SaveBeside is a spreadsheet, in format "csv" or "xlsx", with every difference of a comparison.
func (e *Engine) SaveBeside(ctx context.Context, id, format string, say func(i18n.Msg) string) ([]byte, error) {
	b, err := e.GetBeside(ctx, id)
	if err != nil {
		return nil, err
	}
	out := connector.Table{Name: say(i18n.F("Differences")), Columns: []string{say(i18n.F("Row")), say(i18n.F("Name")), say(i18n.F("System")),
		say(i18n.F("What")), say(i18n.F("Field")), say(i18n.F("Before")), say(i18n.F("Script")), say(i18n.F("Task")), say(i18n.F("Result"))}}
	err = e.VisitBeside(ctx, id, func(r BesideRow) bool {
		cells := []string{strconv.Itoa(r.N)}
		for _, c := range []string{r.Key, r.Conn, r.What, r.Field, r.Start, r.Script, r.Task} {
			cells = append(cells, CellText(format, c))
		}
		what := BesideStateMsg(r.State)
		if r.Group >= 0 && r.Group < len(b.Groups) && b.Groups[r.Group].Choice == BesideFine {
			what = i18n.F("Different, and that's fine")
		}
		out.Rows = append(out.Rows, append(cells, say(what)))
		return true
	})
	if err != nil {
		return nil, err
	}
	return connector.WriteTable(format, []connector.Table{out})
}

// BesideStateMsg says what a State of a comparison means.
func BesideStateMsg(state string) i18n.Msg {
	switch state {
	case BesideSame:
		return i18n.F("The same")
	case BesideOnlyScript:
		return i18n.F("Only the script")
	case BesideOnlyTask:
		return i18n.F("Only the task")
	case BesideUnseen:
		return i18n.F("incentru can't see whether the script did this")
	}
	return i18n.F("Different")
}

// ChooseBeside says what the person makes of the differences of a group: BesideFine, BesideFix, or
// "" to take it back. It goes for later comparisons of the task too.
func (e *Engine) ChooseBeside(ctx context.Context, id string, group int, choice string) (*Beside, error) {
	if choice != "" && choice != BesideFine && choice != BesideFix {
		return nil, &InputError{Msg: i18n.F("There is no such choice.")}
	}
	e.besideMu.Lock()
	defer e.besideMu.Unlock()
	h, d, err := e.besideHead(ctx, id)
	if err != nil {
		return nil, err
	}
	if h.State != BesideDone || group < 0 || group >= len(h.Groups) {
		return nil, fmt.Errorf("comparison %q: %w", id, ErrNotFound)
	}
	key := h.Groups[group].key()
	if err := e.cfg.Store.editBesideNote(h.Task, func(n *besideNote) {
		if choice == "" {
			delete(n.Choices, key)
			return
		}
		if n.Choices == nil {
			n.Choices = map[string]string{}
		}
		n.Choices[key] = choice
	}); err != nil {
		return nil, err
	}
	if err := e.settleBeside(h); err != nil {
		return nil, err
	}
	if err := e.cfg.Store.saveBeside(h); err != nil {
		return nil, err
	}
	return e.besideNow(h, besideSum(d.Own)), nil
}

// besideInput is what a person gave, as it is kept with a comparison: again it is planned with the
// same.
type besideInput struct {
	Inputs  map[string]any             `json:"inputs,omitempty"`
	Tables  map[string]besideTableFile `json:"tables,omitempty"`
	Columns []string                   `json:"columns,omitempty"`
	Rows    [][]string                 `json:"rows,omitempty"`
}

type besideTableFile struct {
	TableGiven
	Bytes []byte          `json:"bytes,omitempty"`
	JSON  json.RawMessage `json:"json,omitempty"`
}

const besideInputs = "input"

// keepGiven keeps what the person gave, but for passwords.
func (e *Engine) keepGiven(id string, d Def, g BesideGiven) error {
	in := besideInput{Inputs: maps.Clone(g.Inputs), Columns: g.Columns, Rows: g.Rows}
	for _, x := range d.Inputs {
		if _, ok := in.Inputs[x.Key]; ok && x.Type == "password" {
			in.Inputs[x.Key] = Redacted
		}
	}
	for key, t := range g.Tables {
		f := besideTableFile{TableGiven: t, JSON: t.Rows}
		if t.Open != nil {
			r, err := t.Open()
			if err != nil {
				return err
			}
			f.Bytes, err = io.ReadAll(io.LimitReader(r, contract.MaxOwnTableBytes+1))
			_ = r.Close()
			if err != nil {
				return err
			}
			if len(f.Bytes) > contract.MaxOwnTableBytes {
				return &ListError{tooLarge(cmp.Or(t.Name, key))}
			}
		}
		if in.Tables == nil {
			in.Tables = map[string]besideTableFile{}
		}
		in.Tables[key] = f
	}
	return besideFiles{e.cfg.Store}.write(id, besideInputs, in)
}

// keptGiven is what keepGiven kept.
func (e *Engine) keptGiven(id string) (BesideGiven, error) {
	var in besideInput
	if err := (besideFiles{e.cfg.Store}).read(id, besideInputs, &in); err != nil {
		return BesideGiven{}, err
	}
	g := BesideGiven{Inputs: in.Inputs, Columns: in.Columns, Rows: in.Rows}
	for key, f := range in.Tables {
		t := f.TableGiven
		t.Rows = f.JSON
		if f.Bytes != nil {
			t.Open = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(f.Bytes)), nil }
		}
		if g.Tables == nil {
			g.Tables = map[string]TableGiven{}
		}
		g.Tables[key] = t
	}
	return g, nil
}

// besideSum stands for what the task does. The words of its messages are not part of that.
func besideSum(t *contract.OwnTask) string {
	x := *t
	x.Messages = nil
	return fileSum(&x)
}
