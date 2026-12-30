// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/copies"
	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/tasks"
)

// after is what a run does once the task it started is done.
type after struct {
	Next  int            `json:"next"`
	Vars  map[string]any `json:"vars,omitempty"`
	Keys  [][]string     `json:"keys,omitempty"`
	Lasts []bool         `json:"lasts,omitempty"`
}

// maxProblems is how many things that did not work an email names.
const maxProblems = 10

// result saves or emails the table of what the run's task did. It says false when the task still goes
// on: the run then goes on from the step at once it is over.
func (e *Engine) result(ctx context.Context, r contract.Routine, run *Run, d contract.DoResult, vars map[string]any, at int, fs []found) bool {
	tr := run.checked
	if tr == nil && run.ResultOf != "" {
		var err error
		if tr, err = e.cfg.Tasks.Get(run.ResultOf); err != nil {
			run.Did = append(run.Did, i18n.F("Could not make the result: %s", i18n.V(err.Error())))
			return true
		}
		if tr.State == tasks.RunRunning {
			e.park(run, vars, at, fs)
			return false
		}
	}
	if tr == nil || len(tr.Plan.Blocks()) == 0 {
		run.Did = append(run.Did, i18n.F("There is no result: nothing had to change."))
		return true
	}
	lang := e.cfg.Lang()
	say := func(m i18n.Msg) string { return m.In(lang, nil) }
	t, err := e.cfg.Tasks.Result(ctx, tr, "", say, e.cfg.Visible)
	if err != nil {
		run.Did = append(run.Did, i18n.F("Could not make the result: %s", i18n.V(err.Error())))
		return true
	}
	out, err := e.resultFile(run, cmp.Or(d.Save, r.ID), cmp.Or(d.Format, copies.CSV), t, d.AsTheyAre, say)
	if err != nil {
		run.Did = append(run.Did, i18n.F("Could not make the result: %s", i18n.V(err.Error())))
		return true
	}
	if d.Save != "" {
		dir := filepath.Join(e.cfg.State, ListsDir)
		if err = os.MkdirAll(dir, 0o700); err == nil {
			err = fileutil.WriteAtomic(dir, out.name, out.data, 0o600)
		}
		if err != nil {
			run.Did = append(run.Did, i18n.F("Could not save the result."))
		} else {
			run.List, run.ListCopy = out.name, out.copyID
			run.Did = append(run.Did, i18n.P(len(t.Rows), "Saved the result: %d row.", "Saved the result: %d rows."))
		}
	}
	if d.Email {
		e.mailResult(ctx, r, run, d, tr, out)
	}
	return true
}

// resultOut is a result as it leaves: its file, and the rows in it. copyID is the copy that can put the
// values in it back, when some are replaced.
type resultOut struct {
	name, copyID string
	data         []byte
	problems     []string
	// hide replaces people's details in a text, or is nil when the values are as they are.
	hide func(string) string
}

var anAddress = regexp.MustCompile(`^[^\s@]+@[^\s@]+$`)

// resultFile makes the file of a result. Without real, everything AI tools do not get is a stand-in: a
// cell that may hold such a value as a whole, and in the others what the scanner of copies finds. When it
// is not known where a value comes from, it counts as one they do not get.
func (e *Engine) resultFile(run *Run, name, format string, t *tasks.Result, real bool, say func(i18n.Msg) string) (resultOut, error) {
	out := resultOut{name: name + "." + format}
	columns, rows := t.Columns, make([][]string, len(t.Rows))
	if real {
		for i, row := range t.Rows {
			rows[i] = append(slices.Clone(row.Cells), row.What, row.Why)
		}
		b, err := t.File(format, say)
		if err != nil {
			return out, err
		}
		out.data = b
	} else {
		if e.cfg.Env == nil {
			return out, errors.New("there is no local key")
		}
		var st *index.Store
		if e.cfg.Index != nil {
			st = e.cfg.Index()
		}
		sc, tab := copies.NewScanner(e.words(st)), masking.NewTable()
		out.hide = func(s string) string { return sc.Scan(s, tab) }
		columns = make([]string, len(t.Columns))
		for i, c := range t.Columns {
			columns[i] = out.hide(c)
		}
		for i, row := range t.Rows {
			for j, cell := range row.Cells {
				if row.Hidden[j] {
					cell = standIn(tab, t.Columns[j], cell)
				} else {
					cell = out.hide(cell)
				}
				rows[i] = append(rows[i], tasks.CellText(format, cell))
			}
			why := row.Why
			if row.WhyHidden && why != "" {
				why = tab.Token(why, "text")
			} else {
				why = out.hide(why)
			}
			rows[i] = append(rows[i], row.What, tasks.CellText(format, why))
		}
		sheet := &copies.Sheet{Title: say(i18n.F("Result")), Sections: []copies.Section{{Columns: columns, Rows: rows}}}
		c := &copies.Copy{ID: copies.NewID(), Made: e.cfg.Now(), Title: name + ", " + run.Started.Format("2006-01-02"), Kind: copies.KindList, Format: format,
			Table: tab.Map(), Sheet: sheet, Replaced: sheet.Replaced()}
		b, err := copies.File(format, sheet, c.ID, copies.Labels{})
		if err != nil {
			return out, err
		}
		c.Hashes = []string{copies.Hash(b)}
		if err := copies.NewStore(e.cfg.State, e.cfg.Env).Save(c); err != nil {
			return out, err
		}
		out.data, out.copyID = b, c.ID
	}
	for i, row := range t.Rows {
		if row.Problem && len(out.problems) < maxProblems {
			var line []string
			for _, cell := range rows[i] {
				if cell != "" {
					line = append(line, cell)
				}
			}
			out.problems = append(out.problems, strings.Join(line, ", "))
		}
	}
	return out, nil
}

// standIn stands for a whole cell of the column. A password has none, so nothing brings it back.
func standIn(tab *masking.Table, column, cell string) string {
	switch kind := masking.FieldKind(column); {
	case kind == "password" || kind == "key":
		return copies.LeftOut
	case cell == "true" || cell == "false":
		return cell
	case anAddress.MatchString(cell):
		return tab.Token(cell, "email")
	}
	return tab.Token(cell, column)
}

// mailResult emails a result: how many things ended in which way, the first that did not work, and the
// file, or a link to the app when the email connection takes no files.
func (e *Engine) mailResult(ctx context.Context, r contract.Routine, run *Run, d contract.DoResult, tr *tasks.Run, out resultOut) {
	lang := e.cfg.Lang()
	way, _ := e.emailWay()
	var b strings.Builder
	for _, s := range tr.Plan.Blocks() {
		line := tasks.ThingsMsg(s).In(lang, nil)
		if out.hide != nil {
			line = out.hide(line)
		}
		b.WriteString(line + "\n")
	}
	if len(out.problems) > 0 {
		b.WriteString("\n" + i18n.T(lang, "The first that did not work:") + "\n")
		for _, line := range out.problems {
			b.WriteString("- " + line + "\n")
		}
	}
	var files []any
	if e.canAttach(ctx, way) {
		kind := "text/csv"
		if strings.HasSuffix(out.name, "."+copies.XLSX) {
			kind = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
		}
		files = append(files, map[string]any{"name": out.name, "content_type": kind, "data": base64.StdEncoding.EncodeToString(out.data)})
		b.WriteString("\n" + i18n.T(lang, "The whole result is attached.") + "\n")
		if out.hide != nil {
			b.WriteString(i18n.T(lang, "What AI tools do not get is replaced in it. Only the computer that made it can put it back, from Copy safely.") + "\n")
		}
	} else if e.cfg.Link != nil {
		b.WriteString("\n" + i18n.T(lang, "The whole result is in the app:") + " " + e.cfg.Link("routine/"+run.Routine) + "\n")
	}
	if err := e.email(ctx, run, way, e.recipients(r, d.To, way.To), r.Name, b.String(), files); err != nil {
		run.Did = append(run.Did, i18n.F("Could not send the email: %s", i18n.V(err.Error())))
		return
	}
	run.Did = append(run.Did, i18n.F("Sent the result by email."))
}

// park keeps the run until its task is over.
func (e *Engine) park(run *Run, vars map[string]any, at int, fs []found) {
	run.State, run.After = StateRunning, &after{Next: at, Vars: vars}
	run.Found = nil
	for _, f := range fs {
		run.Found = append(run.Found, f.Finding)
		run.After.Keys, run.After.Lasts = append(run.After.Keys, f.keys), append(run.After.Lasts, f.lasts)
	}
	if err := e.st.saveRun(run); err != nil {
		e.cfg.Log.Warn("the routine run cannot be kept", "error", err)
		return
	}
	if err := e.st.update(func(f *stateFile) error {
		f.of(run.Routine).Last = run.ID
		if !slices.Contains(f.Parked, run.ID) {
			f.Parked = append(f.Parked, run.ID)
		}
		return nil
	}); err != nil {
		e.cfg.Log.Warn("the routine's state cannot be written", "routine", run.Routine, "error", err)
	}
	// The task can have ended in between, before anybody knew that a run waits for it.
	if tr, err := e.cfg.Tasks.Get(run.ResultOf); err != nil || tr.State != tasks.RunRunning {
		e.Kick()
	}
}

// goOnParked goes on with the runs whose task is over or paused.
func (e *Engine) goOnParked(ctx context.Context) {
	st, err := e.st.state()
	if err != nil {
		return
	}
	drop := func(id string) {
		_ = e.st.update(func(f *stateFile) error {
			f.Parked = slices.DeleteFunc(f.Parked, func(x string) bool { return x == id })
			return nil
		})
	}
	for _, id := range st.Parked {
		run, err := e.st.run(id)
		if err != nil || run.State != StateRunning || run.After == nil {
			drop(id)
			continue
		}
		if tr, err := e.cfg.Tasks.Get(run.ResultOf); err == nil && tr.State == tasks.RunRunning {
			continue
		}
		item, err := e.Get(run.Routine)
		a := run.After
		if err != nil || a.Next >= len(item.Do) || item.Do[a.Next].Result == nil {
			run.State, run.After = StateFailed, nil
			run.Did = append(run.Did, i18n.F("The routine changed in between, so there is no result."))
			e.finishRun(run, foundOf(run))
			drop(id)
			continue
		}
		r := item.Routine
		ctx := e.asOwner(ctx, r.ID)
		e.aside(r, func() bool {
			// Another incentru can have gone on with it since.
			now, err := e.st.run(id)
			return err == nil && now.State == StateRunning && now.After != nil && now.After.Next == a.Next
		}, func() {
			fs := foundOf(run)
			run.State, run.After = "", nil
			vars := a.Vars
			if vars == nil {
				vars = e.vars(r, nil, e.cfg.Now())
			}
			e.continueRun(ctx, r, run, vars, fs, a.Next)
			if run.After == nil {
				drop(id)
			}
			e.sendSoon(func() { e.flush(ctx) })
		})
	}
}

// Finish goes on with the run until nothing of it is left to do in this process: with what runs apart, the
// task it started and what comes after that.
func (e *Engine) Finish(ctx context.Context, run *Run) (*Run, error) {
	for {
		e.WaitApart()
		now, err := e.Run(run.ID)
		if err != nil || now.State != StateRunning {
			return now, err
		}
		if now.ResultOf != "" {
			if _, err := e.cfg.Tasks.Wait(ctx, now.ResultOf); err != nil {
				return now, err
			}
		}
		if err := e.Tick(ctx); err != nil && !errors.Is(err, ErrBusy) {
			return now, err
		}
		select {
		case <-ctx.Done():
			return now, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}
