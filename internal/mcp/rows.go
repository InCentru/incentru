// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"bytes"
	"cmp"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/sessions"
	"github.com/InCentru/incentru/internal/tasks"
)

// An AI tool can try a task on some rows it writes itself, to see that the columns are read as they should
// be. That only ever checks: the user runs the task with the real file.

// maxTryRows is how many rows one call tries.
const maxTryRows = 20

// givenRows are rows an AI tool wrote, with their columns sorted by name.
func givenRows(v any) (columns []string, rows [][]string, err error) {
	list, ok := v.([]any)
	if !ok || len(list) == 0 {
		return nil, nil, invalid("rows is a list of objects, each a row by column")
	}
	if len(list) > maxTryRows {
		return nil, nil, invalid("give at most %d rows", maxTryRows)
	}
	for _, x := range list {
		m, ok := x.(map[string]any)
		if !ok {
			return nil, nil, invalid("each of the rows is an object by column")
		}
		for k := range m {
			if !slices.Contains(columns, k) {
				columns = append(columns, k)
			}
		}
	}
	if len(columns) == 0 {
		return nil, nil, invalid("the rows have no columns")
	}
	slices.Sort(columns)
	for _, x := range list {
		row := make([]string, len(columns))
		for i, c := range columns {
			var ok bool
			if row[i], ok = cellGiven(x.(map[string]any)[c]); !ok {
				return nil, nil, invalid("%s: a cell is a text, a number, true or false, or a list of them", c)
			}
		}
		rows = append(rows, row)
	}
	return columns, rows, nil
}

// cellGiven is a value as a spreadsheet would hold it: the values of a list each on a line.
func cellGiven(v any) (string, bool) {
	switch x := v.(type) {
	case nil:
		return "", true
	case string:
		return x, true
	case bool, float64, json.Number:
		return strings.Trim(compactJSON(x), `"`), true
	case []any:
		var out []string
		for _, y := range x {
			if _, list := y.([]any); list {
				return "", false
			}
			s, ok := cellGiven(y)
			if !ok {
				return "", false
			}
			out = append(out, s)
		}
		return strings.Join(out, "\n"), true
	}
	return "", false
}

// rowsOf are the rows for the tables of a task whose rows a person gives.
func (s *server) rowsOf(d tasks.Def, v any) (map[string]tasks.TableGiven, map[string]any, error) {
	if len(masking.Tokens(compactJSON(v))) > 0 {
		return nil, refuse(sessions.WhyPlaceholder, "Not run: a placeholder can't stand in rows, because it is another value for each system. "+
			"Write made-up values, or ask the user to run the task with their file. Nothing was read or changed."), nil
	}
	var open []tasks.TableDef
	for _, t := range d.Tables {
		if t.From == nil {
			open = append(open, t)
		}
	}
	if len(open) == 0 {
		return nil, nil, invalid("the task reads its rows itself: run it with dry_run and without rows")
	}
	by, _ := v.(map[string]any)
	if _, list := v.([]any); list && len(open) == 1 {
		by = map[string]any{open[0].Key: v}
	}
	out := map[string]tasks.TableGiven{}
	for _, t := range open {
		name := t.Key
		if by[name] == nil {
			name = t.Label
		}
		if by[name] == nil {
			return nil, nil, invalid("give rows for each table: {%q: [...]}", t.Key)
		}
		columns, rows, err := givenRows(by[name])
		if err != nil {
			return nil, nil, err
		}
		g := tasks.TableGiven{Text: asCSV(columns, rows), Columns: map[string]string{}}
		for _, c := range t.Columns {
			for _, want := range []string{c.Key, c.Label, c.Name} {
				i := slices.IndexFunc(columns, func(x string) bool { return want != "" && tasks.FoldColumn(x) == tasks.FoldColumn(want) })
				if i >= 0 {
					g.Columns[c.Key] = columns[i]
					break
				}
			}
		}
		out[t.Key] = g
	}
	return out, nil, nil
}

func asCSV(columns []string, rows [][]string) string {
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	_ = w.Write(columns)
	_ = w.WriteAll(rows)
	return b.String()
}

// addRows tells the AI tool what would happen to each of the rows it gave.
func (s *server) addRows(out map[string]any, p *tasks.Plan) {
	var lines []map[string]any
	for _, sys := range p.Blocks() {
		given, ok := p.GivenFor(sys)
		if !ok {
			continue
		}
		// A cell can take several lines.
		number, r := map[int]int{}, csv.NewReader(strings.NewReader(given.Text))
		for i := 0; ; i++ {
			if _, err := r.Read(); err != nil {
				break
			}
			line, _ := r.FieldPos(0)
			number[line] = i
		}
		all, _, err := s.cfg.Tasks.Things(sys.Things.ID, tasks.ThingQuery{Max: maxTryRows})
		if err != nil {
			continue
		}
		for _, t := range all {
			line := map[string]any{"step": sys.Stage, "row": cmp.Or(number[cmp.Or(t.Row, t.N)], t.N), "what": tasks.ThingStateMsg(t.State).English()}
			if t.Why != nil || t.Text != "" {
				line["why"] = thingWhy(t)
			}
			lines = append(lines, line)
		}
	}
	if lines != nil {
		out["rows"] = lines
	}
}

// tryRows checks a task without tables once for each row, as a call for that row alone would.
func (s *server) tryRows(ctx context.Context, d tasks.Def, args map[string]any) (any, error) {
	columns, cells, err := givenRows(args["rows"])
	if err != nil {
		return nil, err
	}
	inputs, why, unused := s.cfg.Tasks.InputsOf(ctx, d, columns, cells)
	if len(unused) == len(columns) {
		return nil, invalid("no column has the name of one of the task's inputs: `tasks` gives them")
	}
	same, _ := args["inputs"].(map[string]any)
	var taint *readInfo
	var parts []map[string]any
	rows := make([]map[string]any, len(inputs))
	for i, in := range inputs {
		row := map[string]any{"row": i + 1}
		rows[i] = row
		if why[i] != nil {
			row["not_run"] = why[i].In(i18n.English, nil)
			continue
		}
		for k, v := range same {
			if _, ok := in[k]; !ok {
				in[k] = v
			}
		}
		call := map[string]any{"task": d.ID, "dry_run": true, "inputs": in}
		for _, k := range []string{"steps", "systems"} {
			if args[k] != nil {
				call[k] = args[k]
			}
		}
		got, err := s.runTask(ctx, call)
		var bad *rpcError
		if errors.As(err, &bad) {
			row["not_run"] = bad.Message
			continue
		}
		if err != nil {
			return nil, err
		}
		res, _ := got.(map[string]any)
		texts, _ := res["content"].([]map[string]any)
		for j, x := range texts {
			text, _ := x["text"].(string)
			switch {
			case j > 0:
				if !slices.ContainsFunc(parts, func(y map[string]any) bool { return y["text"] == x["text"] }) {
					parts = append(parts, x)
				}
			case res["isError"] == true:
				row["not_run"] = text
			default:
				row["check"] = asJSON(text)
			}
		}
		if t, ok := res[readKey].(readInfo); ok && (taint == nil || t.taints() && !taint.taints()) {
			taint = &t
		}
	}
	answer := map[string]any{"task": d.ID, "rows": rows, "note": "Nothing was changed. Only the user can run the task for a whole file, in the incentru app."}
	if len(unused) > 0 {
		answer["columns_not_used"] = unused
	}
	out := textResult(compactJSON(answer), false)
	out["content"] = append(out["content"].([]map[string]any), parts...)
	if taint != nil {
		out[readKey] = *taint
	}
	return out, nil
}
