// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/tasks"
)

func undoValue(word string) string {
	switch word {
	case "yes":
		return word
	case "part":
		return "partly"
	}
	return "no"
}

func strongest(k tasks.Kinds) string {
	switch {
	case k.Removed > 0:
		return contract.KindRemoved
	case k.TurnedOff > 0:
		return contract.KindTurnedOff
	case k.Made > 0:
		return contract.KindMade
	}
	return contract.KindChanged
}

type fileRow struct {
	N       int    `json:"n"`
	Step    string `json:"step"`
	System  string `json:"system,omitempty"`
	Name    string `json:"name"`
	State   string `json:"state"`
	Why     string `json:"why"`
	Changes int    `json:"changes"`
	block   string
	number  int
	item    *tasks.Item
	kinds   tasks.Kinds
}

func (r fileRow) problem() bool {
	return r.State == "failed" || r.State == "check" || r.State == "wrong"
}

func (r fileRow) matches(pick *agentv2.TaskUndo) bool {
	return (pick.GetBlock() == "" || pick.Block == r.Step) && (pick.GetState() == "" || pick.State == r.State) && (len(pick.GetNumbers()) == 0 || slices.Contains(pick.Numbers, uint32(r.N)))
}

// Only an every step needs a system on each row to distinguish its targets.
func (in *fileInput) rowSystem(s *tasks.System) string {
	if in.every[s.Stage] {
		return s.Conn
	}
	return ""
}

func (in *fileInput) plain(s *tasks.System, st *tasks.Step, it *tasks.Item, check bool) fileRow {
	row := fileRow{Step: s.Stage, System: in.rowSystem(s), item: it, Name: st.Title, State: "changed", Changes: 1}
	if it.Preview != nil {
		row.Name = cmp.Or(it.Preview.Target, it.Preview.Does, row.Name)
	}
	if it.Item != nil && it.Preview == nil {
		row.Name = fmt.Sprint(it.Item)
	}
	row.Why = it.Message
	if it.Note != nil {
		row.Why = it.Note.English()
	}
	for _, c := range in.conns {
		if c.Name != s.Conn || c.Module() == nil {
			continue
		}
		if a := c.Module().Actions[st.Action]; a != nil {
			row.State, _ = a.Kind(st.Action, it.Input)
		}
	}
	switch {
	case it.State == tasks.StateStopped:
		row.State = "check"
	case it.State == tasks.StateFailed:
		row.State = "failed"
	case it.State == tasks.StateUndone:
		row.State = "undone"
	case st.Skipped || !st.On || s.LeftOut != nil || s.Off || it.State == tasks.StateSkipped:
		row.State = "left_out"
	case it.Unchanged || check && it.Idle():
		row.State = "already"
	case !check && it.State != tasks.StateDone:
		row.State = "not_run"
	default:
		return row
	}
	row.Changes = 0
	return row
}

// Number before sorting or truncating. A filter refers to these same numbers
// across CHECK, START and UNDO, even when two blocks both start at one.
func (in *fileInput) walk(e *tasks.Engine, p *tasks.Plan, check bool, visit func(fileRow)) error {
	n := 0
	for _, s := range p.Systems {
		if b := s.Things; b != nil {
			err := e.VisitThings(b, func(t tasks.Thing) {
				state, changes := t.State, t.Changes
				switch state {
				case tasks.ThingWillMake, tasks.ThingWillChange, tasks.ThingRunning:
					if state == tasks.ThingRunning && changes > 0 {
						state = strongest(t.Kinds)
					} else if !check {
						state, changes = "not_run", 0
					} else {
						state = strongest(t.Kinds)
					}
				case tasks.ThingMade, tasks.ThingChanged:
					state = strongest(t.Kinds)
				case tasks.ThingUndone:
					changes = 0
				}
				n++
				visit(fileRow{N: n, Step: s.Stage, Name: t.Name, Why: t.WhyText(i18n.Msg.English), State: state, Changes: changes, block: b.ID, number: t.N, kinds: t.Kinds})
			})
			if err != nil {
				return err
			}
			continue
		}
		for _, st := range s.Steps {
			if !st.Changes {
				continue
			}
			for _, it := range st.Items {
				row := in.plain(s, st, it, check)
				n++
				row.N = n
				visit(row)
			}
		}
	}
	return nil
}

type fileCounts map[string]int

func (c fileCounts) add(r fileRow) {
	c["things"]++
	switch r.State {
	case "already", "left_out", "wrong", "failed", "check", "not_run", "undone":
		c[r.State]++
	}
	if r.Changes == 0 {
		return
	}
	if r.kinds.Any > 0 {
		c.kinds(r.kinds)
	} else {
		c[r.State]++
	}
}
func (c fileCounts) kinds(k tasks.Kinds) {
	c["made"] += k.Made
	c["changed"] += k.Changed
	c["turned_off"] += k.TurnedOff
	c["removed"] += k.Removed
}

func (in *fileInput) progress(t *task, r *tasks.Run) {
	counts := fileCounts{}
	for _, s := range r.Plan.Systems {
		if b := s.Things; b != nil {
			for state, n := range b.Counts {
				switch state {
				case tasks.ThingWillMake, tasks.ThingWillChange, tasks.ThingRunning:
					counts["not_run"] += n
				case "already", "left_out", "wrong", "failed", "check", "not_run", "undone", "made", "changed":
					counts[state] += n
				}
				counts["things"] += n
			}
			continue
		}
		for _, st := range s.Steps {
			if st.Changes {
				for _, it := range st.Items {
					counts.add(in.plain(s, st, it, false))
				}
			}
		}
	}
	raw, _ := json.Marshal(counts)
	t.progress.Store(&raw)
}

// Grow only the part that can leave the node. Two lists let problems
// displace ordinary rows even when the last thing in a long list fails.
type rowList struct {
	ends []int
	raw  []byte
	cut  bool
}

func (l *rowList) add(v any, limit int) bool {
	if l.cut {
		return false
	}
	b, err := json.Marshal(v)
	if err != nil || len(l.raw)+len(b)+3 > limit {
		l.cut = true
		return false
	}
	if len(l.raw) > 0 {
		l.raw = append(l.raw, ',')
	}
	l.raw = append(l.raw, b...)
	l.ends = append(l.ends, len(l.raw))
	return true
}
func (l *rowList) list() json.RawMessage { return append(append([]byte{'['}, l.raw...), ']') }

func sampleFields(it *tasks.Item) []fileObject {
	fields := []fileObject{}
	if it != nil && it.Preview != nil {
		for _, r := range it.Preview.Rows {
			fields = append(fields, fileObject{"field": cutText(r.Field, 128), "before": cutText(r.Before, 512), "after": cutText(r.After, 512)})
			if len(fields) == 16 {
				break
			}
		}
	}
	return fields
}

func (in *fileInput) output(e *tasks.Engine, p *tasks.Plan, check bool) (fileObject, error) {
	counts := fileCounts{}
	var ordinary, problems rowList
	var good, bad []fileRow
	type group struct{ step, system string }
	groups := map[group]fileObject{}
	preview := []fileObject{}
	lists := []fileObject{}
	listed := map[string]bool{}
	addList := func(key string, n int) {
		if key != "" && !listed[key] {
			lists = append(lists, fileObject{"step": key, "read": n})
			listed[key] = true
		}
	}
	for _, s := range p.Systems {
		if s.Things != nil {
			addList(s.Things.Source, s.Things.Read)
		} else if s.Each != nil {
			addList(s.Each.Step, s.Each.Read)
		}
		key := group{s.Stage, in.rowSystem(s)}
		if check && groups[key] == nil {
			g := fileObject{"key": s.Stage, "system": s.Conn, "title": cutText(s.StageTitle, 200), "counts": fileCounts{}, "samples": []fileObject{}}
			groups[key] = g
			preview = append(preview, g)
		}
	}
	const limit = 3<<20 - 32
	err := in.walk(e, p, check, func(r fileRow) {
		counts.add(r)
		if check {
			groups[group{r.Step, r.System}]["counts"].(fileCounts).add(r)
		}
		r.Name = cutText(r.Name, 256)
		r.Why = cutText(r.Why, 512)
		if r.problem() {
			problems.add(r, limit)
			if len(bad) < 200 {
				bad = append(bad, r)
			}
		} else {
			ordinary.add(r, limit)
			if len(good) < 200 {
				good = append(good, r)
			}
		}
	})
	if err != nil {
		return nil, err
	}
	if len(problems.raw) > 0 && len(ordinary.raw) > 0 {
		if len(problems.raw)+len(ordinary.raw)+1 > limit {
			// Keep only complete objects when problems displace the last rows.
			end := 0
			for _, n := range ordinary.ends {
				if len(problems.raw)+n+1 > limit {
					break
				}
				end = n
			}
			ordinary.raw = ordinary.raw[:end]
			ordinary.cut = true
		}
		if len(ordinary.raw) > 0 {
			problems.raw = append(problems.raw, ',')
		}
	}
	problems.raw = append(problems.raw, ordinary.raw...)
	out := fileObject{"counts": counts, "things": fileObject{"rows": problems.list()}, "truncated": problems.cut || ordinary.cut}
	if !check {
		return out, nil
	}
	k := p.AllKinds()
	for _, key := range contract.ChangeKinds {
		delete(counts, key)
	}
	if k.Unsure == 0 || k.TurnedOff+k.Removed > 0 {
		counts.kinds(k)
	}
	changes, _ := p.Changes()
	out["report"], out["changes"], out["lists"], out["undo"] = p.Report, max(changes, k.Any), lists, undoValue(p.UndoWord())
	out["brake"] = nil
	if b := p.Brake; b != nil {
		rule, n := "more_than", b.Rule.MoreThan
		if b.Rule.MoreThanPercent != nil {
			rule, n = "more_than_percent", b.Rule.MoreThanPercent
		}
		brake := fileObject{"rule": rule, "step": nil, "of": nil, "n": b.N, "read": nil, "allowed": *n}
		// A rule over every kind of change, or over things of several lists, has none of these.
		if b.Step != "" {
			brake["step"] = b.Step
		}
		if b.Rule.Of != "" {
			brake["of"] = b.Rule.Of
		}
		if b.Read > 0 {
			brake["read"] = b.Read
		}
		out["brake"] = brake
	}
	size := 0
	for i, r := range append(bad, good...) {
		if i == 200 {
			break
		}
		fields := sampleFields(r.item)
		if r.block != "" {
			if one, err := e.Thing(r.block, r.number); err == nil {
				for _, s := range one.Plan.Systems {
					for _, st := range s.Steps {
						for _, it := range st.Items {
							if len(fields) < 16 {
								fields = append(fields, sampleFields(it)...)
							}
						}
					}
				}
			}
		}
		sample := fileObject{"n": r.N, "state": r.State, "why": r.Why, "name": r.Name, "fields": fields}
		raw, _ := json.Marshal(sample)
		size += len(raw)
		if size > 700<<10 {
			out["truncated"] = true
			break
		}
		g := groups[group{r.Step, r.System}]
		g["samples"] = append(g["samples"].([]fileObject), sample)
	}
	out["preview"] = fileObject{"steps": preview}
	return out, nil
}

func (in *fileInput) started(ctx context.Context, e *tasks.Engine, r *tasks.Run) (fileObject, error) {
	out, err := in.output(e, r.Plan, false)
	if err != nil {
		return nil, err
	}
	state := "done"
	if r.State == tasks.RunPaused || r.State == tasks.RunStopped {
		state = "stopped"
	} else if r.Failed() {
		state = "failed"
	}
	undo := undoValue(r.UndoWord())
	left := int64(0)
	if undo != "no" {
		left = tasks.UndoFor.Milliseconds()
		if !r.Finished.IsZero() {
			left = max(0, time.Until(r.Finished.Add(tasks.UndoFor)).Milliseconds())
		}
	}
	out["state"], out["undo"], out["undo_for_ms"] = state, undo, left
	raw, _ := json.Marshal(out)
	var rows rowList
	err = e.VisitResult(context.WithoutCancel(ctx), r, i18n.Msg.English, func(cols []string, row tasks.ResultRow) bool {
		m := fileObject{}
		for i, v := range append(row.Cells, row.What, row.Why) {
			m[cols[i]] = v
		}
		return rows.add(m, maxSealedResult-len(raw)-(64<<10))
	})
	out["rows"] = rows.list()
	if rows.cut || err != nil {
		out["truncated"] = true
	}
	return out, nil
}

// Seal only the run data, including the fresh check returned by START.
func sealFile(k *orgKey, raw []byte) ([]byte, map[string]*agentv2.SealedData, error) {
	blobs := map[string]*agentv2.SealedData{}
	var seal func([]byte) ([]byte, error)
	seal = func(b []byte) ([]byte, error) {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(b, &obj); err != nil {
			return nil, err
		}
		for _, name := range []string{"preview", "things", "rows", "check"} {
			v := obj[name]
			if len(v) == 0 || string(v) == "null" {
				continue
			}
			if name == "check" {
				sub, err := seal(v)
				if err != nil {
					return nil, err
				}
				obj[name] = sub
				continue
			}
			marker, one, err := sealWhole(k.run, v)
			if err != nil {
				return nil, err
			}
			for id, d := range one {
				blobs[id] = d
			}
			obj[name] = marker
		}
		return json.Marshal(obj)
	}
	out, err := seal(raw)
	return out, blobs, err
}
