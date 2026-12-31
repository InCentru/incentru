// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/values"
)

// Result is the table of what a run did: a row for each thing its blocks went through.
type Result struct {
	Columns []string
	Rows    []ResultRow
}

// ResultRow is what the result says of one thing.
type ResultRow struct {
	// Cells are the values of the columns before What and Why, and Hidden says which of them may hold
	// something AI tools do not get.
	Cells  []string
	Hidden []bool
	// What happened, and why.
	What, Why string
	// WhyHidden says the same of Why.
	WhyHidden bool
	Problem   bool
	// State is what became of the thing: ThingDone and the others.
	State string
}

// Clear says AI tools get every value of the shape as it is. visible says that of the values at a path
// in what an action of a connection gives, by the connection's id.
func (s *Shape) Clear(visible func(conn, path string, number bool) bool) bool {
	return !slices.ContainsFunc(s.Leaves(), func(x *Shape) bool { return !x.LeafClear(visible) })
}

// own says incentru or whoever asks made the value, or all that it adds up.
func (s *Shape) own() bool { return s.Mine || s.SumOf != nil && s.SumOf.own() }

// LeafClear is Clear for one of its Leaves.
func (s *Shape) LeafClear(visible func(conn, path string, number bool) bool) bool {
	switch {
	case s.own():
		return true
	case s.Conn.ID == "" || s.Path == "":
		return false
	case s.Open && s.Fields != nil:
		return false // an object that can have more than what is described
	}
	return visible(s.Conn.ID, s.Path, s.Number)
}

// fileSum stands for all that a task's file says.
func fileSum(t *contract.OwnTask) string {
	raw, _ := json.Marshal(t)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// resultColumn is a column of a result. A row number and a thing's name have no value of their own.
type resultColumn struct {
	name      string
	value     contract.OwnValue
	row, call bool
}

// resultColumns are the columns of the result of the blocks: those the task names, those of the table
// the things come from, or what a person calls each thing.
func resultColumns(d Def, p *Plan, blocks []*System, say func(i18n.Msg) string) []resultColumn {
	if d.Own != nil && d.Own.Result != nil {
		of := d.Own.ResultBlocks()
		if !slices.ContainsFunc(blocks, func(b *System) bool {
			return !slices.ContainsFunc(of, func(s contract.OwnStep) bool { return s.Key == b.Stage })
		}) {
			var out []resultColumn
			for _, c := range d.Own.Result.Columns {
				out = append(out, resultColumn{name: c.Name, value: c.Value})
			}
			return out
		}
	}
	if len(blocks) > 0 && !slices.ContainsFunc(blocks, func(s *System) bool { return !s.Watch }) {
		return []resultColumn{
			{name: say(i18n.F("System")), value: contract.OwnValue{Item: "system"}},
			{name: say(i18n.F("Topic")), value: contract.OwnValue{Item: "topic"}},
			{name: say(i18n.F("Finding")), value: contract.OwnValue{Item: "says"}},
		}
	}
	out := []resultColumn{{name: say(i18n.F("Row")), row: true}}
	table := ""
	for i, b := range blocks {
		key := p.tableBehind(b)
		if i > 0 && key != table {
			key = ""
		}
		if table = key; key == "" {
			break
		}
	}
	if d.Own != nil && table != "" {
		if t, ok := d.Own.Table(table); ok {
			for _, c := range t.Columns {
				out = append(out, resultColumn{name: c.Label, value: contract.OwnValue{Item: c.Key}})
			}
			return out
		}
	}
	return append(out, resultColumn{name: say(i18n.F("Name")), call: true})
}

// tableBehind is the key of the table the things of a block at the top come from, or "".
func (p *Plan) tableBehind(b *System) string {
	if b.Each == nil {
		return ""
	}
	key, step, path := b.Each.Table, b.Each.Step, b.Each.List
	for key == "" {
		s := p.source(step)
		if s == nil || s.List == nil {
			return ""
		}
		from, ok := s.List.From(path)
		if !ok || path == contract.ListDifferent || path == contract.ListSame {
			return "" // their things hold the rows, and are not rows themselves
		}
		key, step, path = from.Table, from.Step, from.List
	}
	return key
}

// clearColumns says for each column whether AI tools get its values as they are, for a block of the task
// as it is now. Nothing is clear when that is not known.
func clearColumns(d Def, p *Plan, b *System, cols []resultColumn, visible func(conn, path string, number bool) bool) []bool {
	out := make([]bool, len(cols))
	i := slices.IndexFunc(d.Stages, func(st Stage) bool { return st.Key == b.Stage && st.Block != nil })
	given := slices.ContainsFunc(d.Tables, func(t TableDef) bool {
		return !slices.ContainsFunc(p.Tables, func(x *PlanTable) bool { return x.Key == t.Key && (x.Conn != "" || t.Source == nil) })
	})
	if visible == nil || i < 0 || given || p.File == "" || d.Own == nil || p.File != fileSum(d.Own) {
		return out
	}
	st := d.Stages[i]
	item, steps := st.ListThing(st.Each.Step, st.Each.Table, st.Each.List), map[string]*Shape{}
	for _, x := range st.Block {
		steps[x.Key] = x.Gives
	}
	for i, c := range cols {
		if c.row {
			out[i] = true
			continue
		}
		reads := c.value.Reads()
		out[i] = !c.call && (len(reads) > 0 || c.value.Always != nil || c.value.DaysAgo != nil || c.value.Text != "" || c.value.Formula != "")
		for _, r := range reads {
			var x *Shape
			switch r.Path[0] {
			case values.NameToday:
				continue
			case values.NameItem:
				x = item.at(r.Path[1:])
			case values.NameSteps:
				x = steps[r.Path[1]].at(r.Path[2:])
			}
			out[i] = out[i] && x != nil && x.Clear(visible)
		}
	}
	return out
}

// HasResult says the task went through a list or checked watches.
func (p *Plan) HasResult() bool {
	return slices.ContainsFunc(p.Systems, func(s *System) bool {
		return s.Things != nil || s.Watch && !s.Off && s.LeftOut == nil && s.Blocked == nil
	})
}

// Result gives the run's rows and findings, or the rows of one block. say writes a
// message in the person's language. visible says what AI tools get as it is, as Shape.Clear takes it;
// without it every value counts as hidden.
func (e *Engine) Result(ctx context.Context, r *Run, block string, say func(i18n.Msg) string, visible func(conn, path string, number bool) bool) (*Result, error) {
	return e.visitResult(ctx, r, block, say, visible, nil)
}

// VisitResult streams result rows until visit returns false.
func (e *Engine) VisitResult(ctx context.Context, r *Run, say func(i18n.Msg) string, visit func([]string, ResultRow) bool) error {
	_, err := e.visitResult(ctx, r, "", say, nil, visit)
	return err
}

func (e *Engine) visitResult(ctx context.Context, r *Run, block string, say func(i18n.Msg) string, visible func(string, string, bool) bool, visit func([]string, ResultRow) bool) (*Result, error) {
	if e.cfg.Store == nil && (!r.Plan.HasResult() || r.Plan.HasBlock()) {
		return nil, ErrNotFound
	}
	d, _ := e.def(ctx, r.Plan.Task) // the task can be gone: its things are not
	var blocks []*System
	var sources []contract.OwnStep
	if d.Own != nil {
		sources = d.Own.ResultBlocks()
	}
	for _, s := range r.Plan.Systems {
		if s.Things == nil && !s.Watch {
			continue
		}
		in := d.Own == nil || slices.ContainsFunc(sources, func(x contract.OwnStep) bool { return x.Key == s.Stage })
		if block == "" && in || block != "" && s.Things != nil && block == s.Things.ID {
			blocks = append(blocks, s)
		}
	}
	// The result is for the person: it holds every value as it is, whoever asked for the run.
	p := *r.Plan
	p.store, p.form, p.BySeen, p.ByCarry = e.cfg.Store, d.Inputs, false, false
	if p.open == nil {
		p.open = newOpenTables(e.cfg.Store)
	}
	cols := resultColumns(d, &p, blocks, say)
	out := &Result{}
	for _, c := range cols {
		out.Columns = append(out.Columns, c.name)
	}
	out.Columns = append(out.Columns, say(i18n.F("What happened")), say(i18n.F("Why")))
	sc := (&Run{Plan: &p}).scope()
	for _, b := range blocks {
		if b.Watch {
			x, _ := b.output()
			for i, f := range listAt(x, nil, []string{contract.ListItems}) {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				inner := sc
				inner.item = &f
				row := ResultRow{State: ThingRead, What: say(ThingStateMsg(ThingRead))}
				for _, c := range cols {
					cell := inner.cell(ctx, e, c)
					if c.row {
						cell = strconv.Itoa(i + 1)
					} else if c.call {
						cell = cellWords(fieldOf(f.real, "says"))
					}
					row.Cells = append(row.Cells, cell)
					row.Hidden = append(row.Hidden, !c.row && cell != "")
				}
				if visit == nil {
					out.Rows = append(out.Rows, row)
				} else if !visit(out.Columns, row) {
					return out, nil
				}
			}
			continue
		}
		all, err := e.cfg.Store.loadIndex(b.Things.ID)
		if err != nil {
			return nil, err
		}
		clear := clearColumns(d, &p, b, cols, visible)
		for _, line := range all {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			t, err := e.cfg.Store.loadThing(b.Things.ID, line.N)
			if err != nil {
				return nil, err
			}
			t.Plan.adopt(&p, sc, b, t.Thing.both())
			row := ResultRow{State: line.State, What: say(ThingStateMsg(line.State)), Why: line.WhyText(say), Problem: problemRank(line.State) < problemRank(ThingRunning)}
			row.WhyHidden = line.Text != "" || line.Why != nil && !PlainWhy(*line.Why)
			inner := t.scope()
			for i, c := range cols {
				cell := ""
				switch {
				case c.row:
					cell = strconv.Itoa(cmp.Or(line.Row, line.N))
				case c.call:
					cell = line.Name
				default:
					cell = inner.cell(ctx, e, c)
				}
				row.Cells, row.Hidden = append(row.Cells, cell), append(row.Hidden, cell != "" && !clear[i])
			}
			if visit == nil {
				out.Rows = append(out.Rows, row)
			} else if !visit(out.Columns, row) {
				return out, nil
			}
		}
	}
	return out, nil
}

// cell is the value of the column for the thing in hand, as text: empty when it is not there.
func (sc scope) cell(ctx context.Context, e *Engine, c resultColumn) string {
	v := c.value
	switch {
	case v.Always != nil:
		return cellWords(v.Always)
	case v.DaysAgo != nil:
		return sc.p.Created.AddDate(0, 0, -*v.DaysAgo).Format(time.DateOnly)
	case v.Text != "" || v.Formula != "":
		g := Given{Key: c.name, Label: c.name, OwnValue: v}
		x, err := both{}, error(nil)
		if v.Text != "" {
			x, err = sc.text(e, g, &System{})
		} else {
			x, err = sc.formula(ctx, e, g, &System{})
		}
		if err != nil {
			return ""
		}
		return cellWords(x.real)
	}
	x, rest, err := sc.root(e, sourcePath(v), nil)
	if err != nil {
		return ""
	}
	var all []any
	for _, y := range bothAt(x, rest) {
		if empty(y.real) || !scalar(y.real) || slices.ContainsFunc(all, func(z any) bool { return reflect.DeepEqual(z, y.real) }) {
			continue
		}
		all = append(all, y.real)
		if v.From != nil && v.From.Take == contract.TakeFirst {
			break
		}
	}
	return cellWords(all)
}

func cellWords(v any) string {
	list, ok := v.([]any)
	if !ok {
		return plainText(v)
	}
	var out []string
	for _, x := range list {
		out = append(out, plainText(x))
	}
	return strings.Join(out, ", ")
}

// File is the result as a spreadsheet, in format "csv" or "xlsx".
func (t *Result) File(format string, say func(i18n.Msg) string) ([]byte, error) {
	if format != "csv" {
		format = "xlsx"
	}
	out := connector.Table{Name: say(i18n.F("Rows")), Columns: t.Columns}
	for _, r := range t.Rows {
		var cells []string
		for _, c := range r.Cells {
			cells = append(cells, CellText(format, c))
		}
		out.Rows = append(out.Rows, append(cells, r.What, CellText(format, r.Why)))
	}
	return connector.WriteTable(format, []connector.Table{out})
}

// RunResult is the result of the run as a spreadsheet, in format "csv" or "xlsx".
func (e *Engine) RunResult(ctx context.Context, r *Run, format string, say func(i18n.Msg) string) ([]byte, error) {
	t, err := e.Result(ctx, r, "", say, nil)
	if err != nil {
		return nil, err
	}
	return t.File(format, say)
}

// ThingsResult is a spreadsheet, in format "csv" or "xlsx", with what happened to each thing of a
// block of a plan or a run.
func (e *Engine) ThingsResult(ctx context.Context, block, format string, say func(i18n.Msg) string) ([]byte, error) {
	if r := e.runWith(block); r != nil {
		t, err := e.Result(ctx, r, block, say, nil)
		if err != nil {
			return nil, err
		}
		return t.File(format, say)
	}
	// A block in a block: its things have no table of their own.
	all, _, err := e.Things(block, ThingQuery{})
	if err != nil {
		return nil, err
	}
	t := &Result{Columns: []string{say(i18n.F("Row")), say(i18n.F("Name")), say(i18n.F("What happened")), say(i18n.F("Why"))}}
	for _, x := range all {
		t.Rows = append(t.Rows, ResultRow{Cells: []string{strconv.Itoa(cmp.Or(x.Row, x.N)), x.Name}, What: say(ThingStateMsg(x.State)), Why: x.WhyText(say)})
	}
	return t.File(format, say)
}

// runWith is the run, or the plan as one, with the block among its steps, or nil.
func (e *Engine) runWith(block string) *Run {
	has := func(p *Plan) bool {
		return slices.ContainsFunc(p.Blocks(), func(s *System) bool { return s.Things.ID == block })
	}
	e.mu.Lock()
	for _, p := range e.plans {
		if has(p) {
			e.mu.Unlock()
			return &Run{Plan: p}
		}
	}
	e.mu.Unlock()
	runs, _ := e.Runs()
	if i := slices.IndexFunc(runs, func(r *Run) bool { return has(r.Plan) }); i >= 0 {
		return runs[i]
	}
	return nil
}
