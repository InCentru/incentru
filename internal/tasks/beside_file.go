// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"bytes"
	"context"
	"errors"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/preview"
	"github.com/InCentru/incentru/internal/rules"
)

// besideScriptRow is a row of the script's file as it is kept. Stored has the number a workbook
// stores for a cell that shows it another way.
type besideScriptRow struct {
	Cells  []string       `json:"c"`
	Stored map[int]string `json:"s,omitempty"`
}

// besideTaskRow is a row of the table the task gives. Lists says which of the cells were lists.
type besideTaskRow struct {
	Cells []string `json:"c"`
	Lists []int    `json:"l,omitempty"`
	State string   `json:"t,omitempty"`
}

const (
	besideScriptRows = "given"
	besideTaskRows   = "task"
)

// ReadScriptFile reads the file the script wrote, for CompareFile. name gives the format by its
// extension, or is "" for pasted rows, and sheet is the sheet to read, or "" for the first one with
// rows.
func (e *Engine) ReadScriptFile(ctx context.Context, task, name string, b []byte, sheet string) (*Beside, error) {
	d, err := e.besideDef(ctx, task)
	if err != nil {
		return nil, err
	}
	if len(b) > contract.MaxOwnTableBytes {
		return nil, &ListError{tooLarge(fileLabel(name))}
	}
	id, err := newBesideID()
	if err != nil {
		return nil, err
	}
	h := &besideHead{Sum: besideSum(d.Own), Who: rules.From(ctx), Beside: Beside{ID: id, Task: d.ID, Kind: BesideFile, State: BesideWaiting, Started: e.cfg.Now()}}
	g, sheets := TableGiven{Text: string(b)}, []string{sheet}
	if name != "" {
		h.File = filepath.Base(name)
		g = TableGiven{Name: h.File, Open: func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(b)), nil }}
		if strings.EqualFold(filepath.Ext(name), ".txt") {
			g = TableGiven{Text: string(b)}
		} else if all, err := connector.SheetNames(name, bytes.NewReader(b)); err != nil {
			return nil, &ListError{i18n.V(errText(err))}
		} else if sheet == "" && len(all) > 0 {
			sheets = all
		}
	}
	files := besideFiles{e.cfg.Store}
	for _, sheet := range sheets {
		g.Sheet, h.Sheet, h.ScriptColumns = sheet, sheet, nil
		if h.Given, err = readScript(ctx, files, h, g); err != nil {
			files.drop(id)
			return nil, err
		}
		if h.Given > 0 {
			break
		}
	}
	if len(h.ScriptColumns) == 0 {
		files.drop(id)
		return nil, &ListError{i18n.F("There are no rows in it. The first row names the columns.")}
	}
	n, err := e.cfg.Store.besideNote(d.ID)
	if err != nil {
		files.drop(id)
		return nil, err
	}
	h.TaskColumns = besideColumnsOf(d)
	h.By, h.Columns = n.By, matchBeside(h.ScriptColumns, h.TaskColumns, n.Columns)
	for _, c := range h.ScriptColumns {
		if to, none := n.Columns[c]; none && to == "" {
			h.Columns[c] = "" // the person said it has none
		}
	}
	if h.By == "" {
		h.By = besideIDOf(d, h)
	}
	if err := e.cfg.Store.saveBeside(h); err != nil {
		files.drop(id)
		return nil, err
	}
	e.dropWaiting(ctx, h)
	h.Current = true
	return &h.Beside, nil
}

func fileLabel(name string) string {
	if name == "" {
		return i18n.F("Pasted rows").English()
	}
	return filepath.Base(name)
}

// readScript keeps the rows of one sheet, and gives how many they are.
func readScript(ctx context.Context, files besideFiles, h *besideHead, g TableGiven) (int, error) {
	rows := besideList[besideScriptRow]{files: files, id: h.ID, kind: besideScriptRows}
	take := func(part map[string]any) error {
		if h.ScriptColumns == nil {
			cols, _ := part["columns"].([]any)
			for _, c := range cols {
				h.ScriptColumns = append(h.ScriptColumns, plainText(c))
			}
		}
		list, _ := part["rows"].([]any)
		for _, r := range list {
			if rows.n >= contract.MaxOwnRows {
				return errTableLimit
			}
			x, _ := r.(map[string]any)
			values, _ := x["values"].(map[string]any)
			stored, _ := x[connector.StoredKey].(map[string]any)
			row := besideScriptRow{Cells: make([]string, len(h.ScriptColumns))}
			for i, c := range h.ScriptColumns {
				row.Cells[i] = cellText(values[c])
				if s := cellText(stored[c]); s != "" && s != row.Cells[i] {
					if row.Stored == nil {
						row.Stored = map[int]string{}
					}
					row.Stored[i] = s
				}
			}
			if err := rows.add(row); err != nil {
				return err
			}
		}
		return nil
	}
	in := map[string]any{"sheet": g.Sheet}
	var err error
	if g.Open == nil {
		err = connector.StreamTable(ctx, "rows.csv", strings.NewReader(g.Text), in, take)
	} else {
		var r io.ReadCloser
		if r, err = g.Open(); err == nil {
			err = connector.StreamTable(ctx, g.Name, r, in, take)
			_ = r.Close()
		}
	}
	switch {
	case errors.Is(err, errTableLimit):
		return 0, &ListError{tooLarge(fileLabel(g.Name))}
	case ctx.Err() != nil:
		return 0, ctx.Err()
	case err != nil:
		return 0, &ListError{i18n.V(errText(err))}
	}
	return rows.n, rows.flush()
}

// besideColumnsOf are the columns of the table the task gives, as far as they are known before the
// task is checked.
func besideColumnsOf(d Def) []string {
	if d.Own.Result == nil {
		return nil
	}
	var out []string
	for _, c := range d.Own.Result.Columns {
		out = append(out, c.Name)
	}
	return out
}

// besideIDOf is the column that names a row of the task's table, when the task has one that says so
// and the script has a column for it.
func besideIDOf(d Def, h *besideHead) string {
	taken := slices.Collect(maps.Values(h.Columns))
	for _, t := range d.Own.Tables {
		for _, c := range t.Columns {
			if c.Key != t.ID {
				continue
			}
			for _, name := range taken {
				if name != "" && (FoldColumn(name) == FoldColumn(c.Label) || FoldColumn(name) == FoldColumn(c.Key)) {
					return name
				}
			}
		}
	}
	return ""
}

// matchBeside gives each of the script's columns that has one its column of the task: the one the
// person chose, or the one with the same name.
func matchBeside(script, task []string, chosen map[string]string) map[string]string {
	out, taken := map[string]string{}, map[string]bool{}
	give := func(from, to string) {
		if to != "" && out[from] == "" && !taken[to] && slices.Contains(script, from) && (len(task) == 0 || slices.Contains(task, to)) {
			out[from], taken[to] = to, true
		}
	}
	for _, from := range script {
		give(from, chosen[from])
	}
	for _, same := range []func(a, b string) bool{
		func(a, b string) bool { return a == b },
		func(a, b string) bool { return FoldColumn(a) != "" && FoldColumn(a) == FoldColumn(b) },
	} {
		for _, from := range script {
			if to, ok := chosen[from]; ok && to == "" {
				continue // the person said it has none
			}
			for _, to := range task {
				if same(from, to) {
					give(from, to)
				}
			}
		}
	}
	return out
}

// CompareFile compares the script's file with the table the task gives now. by is the column that
// names a row, by its name in either of the two, and columns are the task's column for the script's
// where their names differ, "" for none; both are remembered. Without by, what was used before is.
func (e *Engine) CompareFile(ctx context.Context, id, by string, columns map[string]string, given BesideGiven) error {
	return e.compareFile(ctx, id, by, columns, &given)
}

// CompareAgain compares the same file with the table the task gives now, with what was given to the
// task the last time.
func (e *Engine) CompareAgain(ctx context.Context, id string) error {
	return e.compareFile(ctx, id, "", nil, nil)
}

func (e *Engine) compareFile(ctx context.Context, id, by string, columns map[string]string, given *BesideGiven) error {
	h, d, err := e.besideHead(ctx, id)
	if err != nil {
		return err
	}
	if d, err = e.besideDef(ctx, d.ID); err != nil {
		return err
	}
	if h.Kind != BesideFile {
		return &InputError{Msg: i18n.F("What the script changed can't be compared again: press Before, run the script, and press After.")}
	}
	for from := range columns {
		if !slices.Contains(h.ScriptColumns, from) {
			return &InputError{Msg: i18n.F("The script's file has no column %s. Its columns are: %s.", i18n.V(from), i18n.V(strings.Join(h.ScriptColumns, ", ")))}
		}
	}
	if given != nil {
		if err := e.keepGiven(id, d, *given); err != nil {
			return err
		}
	}
	g, err := e.keptGiven(id)
	if errors.Is(err, ErrNotFound) {
		g, err = BesideGiven{}, nil
	}
	if err != nil {
		return err
	}
	chosen := maps.Clone(h.Columns)
	if chosen == nil {
		chosen = map[string]string{}
	}
	for from, to := range columns {
		for other, was := range chosen {
			if was == to && to != "" {
				delete(chosen, other)
			}
		}
		chosen[from] = to
	}
	if by != "" {
		h.By = by
	}
	h.Sum = besideSum(d.Own)
	return e.startBeside(ctx, h, BesideChecking, func(ctx context.Context) error { return e.compareTable(ctx, d, h, g, chosen) })
}

// compareTable works out the task's table and compares the script's with it.
func (e *Engine) compareTable(ctx context.Context, d Def, h *besideHead, g BesideGiven, chosen map[string]string) error {
	h.Why, h.Notes, h.AfterStart = nil, nil, e.cfg.Now()
	n, err := e.besideTable(ctx, d, h, g)
	if err != nil {
		return err
	}
	match := matchBeside(h.ScriptColumns, h.TaskColumns, chosen)
	key, err := h.besideKey(match)
	if err != nil {
		return err
	}
	h.By, h.Columns, h.ScriptOnly, h.TaskOnly = h.TaskColumns[key[1]], maps.Clone(match), nil, nil
	unnamed := false
	for _, c := range h.ScriptColumns {
		if match[c] != "" {
			continue
		}
		h.ScriptOnly = append(h.ScriptOnly, c)
		if _, none := chosen[c]; none {
			h.Columns[c] = "" // the person said it has none
		} else {
			unnamed = true
		}
	}
	for _, c := range h.TaskColumns {
		if !slices.Contains(slices.Collect(maps.Values(match)), c) {
			h.TaskOnly = append(h.TaskOnly, c)
		}
	}
	if err := e.cfg.Store.editBesideNote(h.Task, func(note *besideNote) {
		note.By, note.Columns = h.By, maps.Clone(chosen)
		maps.Copy(note.Columns, match)
	}); err != nil {
		return err
	}
	return e.compareRows(ctx, h, key, n, len(match) == 1 && unnamed && len(h.TaskOnly) > 0)
}

// besideKey is where the column that names a row stands in the script's file and in the task's
// table.
func (h *besideHead) besideKey(match map[string]string) (at [2]int, err error) {
	find := func(list []string, name string) int {
		if i := slices.Index(list, name); i >= 0 {
			return i
		}
		return slices.IndexFunc(list, func(c string) bool { return FoldColumn(name) != "" && FoldColumn(c) == FoldColumn(name) })
	}
	both := i18n.V(strings.Join(h.TaskColumns, ", "))
	if h.By == "" {
		return at, &InputError{Msg: i18n.F("Name the column that says which row is which. The task's columns are: %s.", both)}
	}
	if at[1] = find(h.TaskColumns, h.By); at[1] >= 0 {
		for from, to := range match {
			if to == h.TaskColumns[at[1]] {
				at[0] = slices.Index(h.ScriptColumns, from)
				return at, nil
			}
		}
		return at, &InputError{Msg: i18n.F("Name the script's column for %s. The script's columns are: %s.", i18n.V(h.TaskColumns[at[1]]), i18n.V(strings.Join(h.ScriptColumns, ", ")))}
	}
	if at[0] = find(h.ScriptColumns, h.By); at[0] >= 0 {
		name := h.ScriptColumns[at[0]]
		if at[1] = slices.Index(h.TaskColumns, match[name]); at[1] >= 0 {
			return at, nil
		}
		return at, &InputError{Msg: i18n.F("Name the task's column for %s. The task's columns are: %s.", i18n.V(name), both)}
	}
	return at, &InputError{Msg: i18n.F("Neither the script's file nor the task's table has a column %s. The task's columns are: %s.", i18n.V(h.By), both)}
}

// besideTable checks the task and keeps the rows of the table it gives.
func (e *Engine) besideTable(ctx context.Context, d Def, h *besideHead, g BesideGiven) (int, error) {
	p, err := e.plan(ctx, d, Request{Inputs: besidePasswords(d, g.Inputs), Tables: g.Tables, beside: &besideAsk{}}, nil, planFrom{searcher: e.searcher(ctx), conns: e.conns})
	if err != nil {
		return 0, err
	}
	defer p.dropTables()
	defer e.cfg.Store.dropBlocks(p)
	if stop := p.Stopped(); len(stop) > 0 {
		return 0, &InputError{Msg: stop[0]}
	}
	h.Why = append(h.Why, besideGaps(p)...)
	rows := besideList[besideTaskRow]{files: besideFiles{e.cfg.Store}, id: h.ID, kind: besideTaskRows}
	h.TaskColumns = nil
	if len(p.Blocks()) == 0 {
		if err := h.listRows(p, rows.add); err != nil {
			return 0, err
		}
		return rows.n, rows.flush()
	}
	say := func(m i18n.Msg) string { return m.In(i18n.From(ctx), nil) }
	numbered := 0
	if d.Own.Result == nil {
		numbered = 1 // the first column is the number of the row, which no script writes
	}
	wrong := 0
	var failed error
	err = e.VisitResult(ctx, &Run{Plan: p}, say, func(columns []string, r ResultRow) bool {
		if h.TaskColumns == nil {
			h.TaskColumns = slices.Clone(columns[numbered : len(columns)-2])
		}
		if r.State == ThingWrong {
			wrong++
		}
		failed = rows.add(besideTaskRow{Cells: slices.Clone(r.Cells[numbered:]), State: r.State})
		return failed == nil
	})
	if err = errors.Join(err, failed); err != nil {
		return 0, err
	}
	if h.TaskColumns == nil {
		h.TaskColumns = besideColumnsOf(d)
	}
	if h.TaskColumns == nil {
		return 0, &InputError{Msg: i18n.F("The task's table has no rows, so there is nothing to compare.")}
	}
	if wrong > 0 {
		h.Why = append(h.Why, i18n.P(wrong, "The task could not work out %d row.", "The task could not work out %d rows."))
	}
	return rows.n, rows.flush()
}

// besideGaps says what the plan may have missed: a list that was cut, or a read or a check that
// failed. The values that a change replaces aren't among them: a comparison reads those itself.
func besideGaps(p *Plan) []i18n.Msg {
	out := p.Cuts()
	for _, s := range p.Systems {
		if s.Off || s.LeftOut != nil {
			continue
		}
		if s.CutAt > 0 {
			out = append(out, gaveOnly(s, s.CutAt))
		}
	}
	if in := p.unread(func(st *Step) bool { return !st.Changes }); in != "" {
		out = append(out, i18n.F("%s could not be read.", i18n.V(in)))
	}
	if p.Failing() != nil {
		out = append(out, i18n.F("The check of the task found a problem."))
	}
	return out
}

func gaveOnly(s *System, n int) i18n.Msg {
	return i18n.F("%s gave only the first %s of a longer list.", i18n.V(s.Conn), i18n.V(plainText(float64(n))))
}

// listRows are the rows of the last list the task gives, for a task that does nothing with each of
// them.
func (h *besideHead) listRows(p *Plan, add func(besideTaskRow) error) error {
	sc := (&Run{Plan: p}).scope()
	for _, s := range slices.Backward(p.Systems) {
		if s.Off || s.LeftOut != nil || s.Stage == "" {
			continue
		}
		if s.List != nil && s.List.Do == contract.ListCompare {
			return &InputError{Msg: i18n.F("This task ends by comparing two lists, which gives several tables. Add a step that keeps one of them, such as the rows only in the first list, and compare again.")}
		}
		path, ok := listItems, s.List != nil
		if !ok {
			path, ok = besideListIn(s)
		}
		if !ok {
			continue
		}
		rows, err := sc.things(s.Stage, "", path)
		if err != nil {
			return err
		}
		var keys []string
		seen := map[string]bool{}
		if err := eachRow(rows, func(_ int, x rowOf) error {
			m, _ := x.real.(map[string]any)
			for _, k := range arranged(flatten(m), "", nil) {
				if !seen[k] {
					keys, seen[k] = append(keys, k), true
				}
			}
			return nil
		}); err != nil {
			return err
		}
		if len(keys) == 0 {
			continue
		}
		if s.List == nil && s.Whole == "" {
			// No later step goes through this list, so only its first part was read.
			st := s.Steps[len(s.Steps)-1]
			out, _ := st.Items[0].Out.(map[string]any)
			if partsLeft(s.action(st.Action), st.Items[0].Input, out, rows.Len(), true) {
				h.Why = append(h.Why, gaveOnly(s, rows.Len()))
			}
		}
		for _, k := range keys {
			h.TaskColumns = append(h.TaskColumns, preview.Humanize(k))
		}
		return eachRow(rows, func(_ int, x rowOf) error {
			m, _ := x.real.(map[string]any)
			flat, row := flatten(m), besideTaskRow{Cells: make([]string, len(keys))}
			for i, k := range keys {
				row.Cells[i] = cellWords(flat[k])
				if list, ok := flat[k].([]any); ok && plain(list) {
					row.Lists = append(row.Lists, i)
				}
			}
			return add(row)
		})
	}
	return &InputError{Msg: i18n.F("This task gives no table to compare.")}
}

// besideListIn is where the one list in what the step gave stands.
func besideListIn(s *System) (string, bool) {
	if len(s.Steps) == 0 || len(s.Steps[len(s.Steps)-1].Items) != 1 {
		return "", false
	}
	m, _ := s.Steps[len(s.Steps)-1].Items[0].Out.(map[string]any)
	if _, parts := split(m, "", nil); len(parts) == 1 {
		return parts[0].path, true
	}
	return "", false
}

// besideKeyText is a key as it is matched: without regard to capitals and the spaces around it.
func besideKeyText(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// besideKeys says where each key stands, and -1 for one that more than one row has.
type besideKeys map[string]int

func (k besideKeys) add(key string, at int) {
	if key == "" {
		return
	}
	if _, twice := k[key]; twice {
		at = -1
	}
	k[key] = at
}

// compareRows pairs the rows of the two tables by their keys and compares them. The n rows of the
// task come first, then those that only the script has.
//
// bare says no column but the one that names a row is compared, though both have others: rows that are
// all there then say nothing about their values.
func (e *Engine) compareRows(ctx context.Context, h *besideHead, key [2]int, n int, bare bool) error {
	files := besideFiles{e.cfg.Store}
	var script []besideScriptRow
	theirs, ours := besideKeys{}, besideKeys{}
	if err := eachKept(files, h.ID, besideScriptRows, 0, h.Given, func(i int, r besideScriptRow) (bool, error) {
		script = append(script, r)
		theirs.add(besideKeyText(r.Cells[key[0]]), i)
		return ctx.Err() == nil, ctx.Err()
	}); err != nil {
		return err
	}
	if err := eachKept(files, h.ID, besideTaskRows, 0, n, func(i int, r besideTaskRow) (bool, error) {
		ours.add(besideKeyText(r.Cells[key[1]]), i)
		return ctx.Err() == nil, ctx.Err()
	}); err != nil {
		return err
	}
	progressOf(ctx).add(n)
	apart := func(k string) bool { return k == "" || theirs[k] < 0 || ours[k] < 0 }
	partner := make([]int, len(h.TaskColumns)) // the script's column for each of the task's
	for i, c := range h.TaskColumns {
		partner[i] = slices.IndexFunc(h.ScriptColumns, func(x string) bool { return h.Columns[x] == c })
	}
	// Every thing is known by the same names, whichever of the two has it.
	look := func(task *besideTaskRow, their *besideScriptRow) (out []besideLook) {
		for i, c := range h.TaskColumns {
			switch {
			case task != nil:
				out = append(out, besideLook{c, task.Cells[i]})
			case partner[i] >= 0:
				out = append(out, besideLook{c, their.Cells[partner[i]]})
			}
		}
		if their != nil {
			for i, c := range h.ScriptColumns {
				if h.Columns[c] == "" {
					out = append(out, besideLook{c, their.Cells[i]})
				}
			}
		}
		return out
	}
	rows := besideList[BesideRow]{files: files, id: h.ID, kind: besideRows}
	t, at := newBesideTally(rows.add), 0
	aside := map[string]bool{}
	add := func(x besideThing) error {
		at++
		x.N = at
		return t.add(x)
	}
	setAside := func(k, text string) error {
		if k != "" && aside[k] {
			return nil
		}
		aside[k] = true
		return add(besideThing{Key: text, Apart: true})
	}
	if err := eachKept(files, h.ID, besideTaskRows, 0, n, func(_ int, r besideTaskRow) (bool, error) {
		progressOf(ctx).checked(1)
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		text := strings.TrimSpace(r.Cells[key[1]])
		k := besideKeyText(text)
		if apart(k) {
			return true, setAside(k, text)
		}
		x := besideThing{Key: text}
		i, both := theirs[k]
		switch {
		case !both && r.State == ThingWrong:
			x.Cells = []besideCell{{State: BesideUnseen}}
		case !both:
			x.Look, x.Cells = look(&r, nil), []besideCell{{State: BesideOnlyTask}}
		default:
			their := script[i]
			x.Look = look(&r, &their)
			x.Cells = []besideCell{{Field: h.TaskColumns[key[1]], State: BesideSame}}
			for i, c := range h.TaskColumns {
				if i == key[1] || partner[i] < 0 {
					continue
				}
				x.Cells = append(x.Cells, compareCell(c, r, i, their, partner[i]))
			}
		}
		return true, add(x)
	}); err != nil {
		return err
	}
	for i := range script {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		text := strings.TrimSpace(script[i].Cells[key[0]])
		k := besideKeyText(text)
		var err error
		if apart(k) {
			err = setAside(k, text)
		} else if _, both := ours[k]; !both {
			err = add(besideThing{Key: text, Look: look(nil, &script[i]), Cells: []besideCell{{State: BesideOnlyScript}}})
		}
		if err != nil {
			return err
		}
	}
	if err := rows.flush(); err != nil {
		return err
	}
	if t.counts.Apart > 0 {
		h.Notes = append(h.Notes, i18n.P(t.counts.Apart, "%d row has nothing in the column that names a row, or the same as another row. It isn't compared.",
			"%d rows have nothing in the column that names a row, or the same as another row. They aren't compared."))
	}
	if bare && t.counts.verdict() == BesideSame {
		h.Why = append(h.Why, i18n.F("Only the column that names a row was compared. Say which of the script's columns goes with which of the task's."))
	}
	return e.finishBeside(h, t, rows.n)
}

// compareCell compares a value of the task's table, in column i, with the script's in column j.
func compareCell(field string, r besideTaskRow, i int, their besideScriptRow, j int) besideCell {
	c := besideCell{Field: field, State: BesideSame, Task: besideValue{r.Cells[i], slices.Contains(r.Lists, i)}, Script: besideValue{Text: their.Cells[j]}}
	if r.State == ThingWrong {
		c.State = BesideUnseen
		return c
	}
	if stored := their.Stored[j]; stored != "" && !c.Script.sameAs(c.Task) && (besideValue{Text: stored}).sameAs(c.Task) {
		c.Script.Text = stored
	}
	if !c.Script.sameAs(c.Task) {
		c.State = BesideDifferent
	}
	return c
}
