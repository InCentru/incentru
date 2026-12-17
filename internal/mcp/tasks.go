// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/tasks"
)

// The tools for tasks: ready-made tasks and a system's own tasks of several steps, which run the
// same way as from the incentru Client.
const (
	toolTasks      = "tasks"
	toolRunTask    = "run_task"
	toolTaskResult = "task_result"
)

// taskWait is how long run_task waits for a run to finish; task_result reads it later.
const taskWait = 120 * time.Second

func (s *server) taskTools() []tool {
	if s.cfg.Tasks == nil {
		return nil
	}
	tools := []tool{{name: toolTasks, title: "List tasks", readOnly: true,
		description: "Lists the tasks incentru can run on this machine, such as \"Someone is leaving\": each " +
			"with its inputs (as JSON Schema) and its steps on each system.",
		schema: map[string]any{"type": "object", "properties": map[string]any{}}}}
	if !s.cfg.Locks.ReadOnly {
		tools = append(tools, tool{name: toolRunTask, title: "Run a task",
			description: "Runs a task from `tasks`: its steps run one by one on this machine, under the same " +
				"locks and approvals as the other tools. A task that changes something: " + askFirst(s.holds(), false) + " " +
				"dry_run true shows the changes without making them. A person or a record is given as a " +
				"placeholder, an email, a login or an id.",
			schema: map[string]any{"type": "object", "properties": map[string]any{
				"task":    map[string]any{"type": "string", "description": "the task's id, from `tasks`"},
				"inputs":  map[string]any{"type": "object", "description": "the task's inputs, by key"},
				"steps":   map[string]any{"type": "object", "description": "optional steps to turn on (true) or off (false), by step id", "additionalProperties": map[string]any{"type": "boolean"}},
				"dry_run": map[string]any{"type": "boolean", "description": "show the changes without making them"},
				"at":      map[string]any{"type": "string", "format": "date-time", "description": "run at this time instead of now"},
			}, "required": []string{"task"}}})
	}
	tools = append(tools, tool{name: toolTaskResult, title: "Read a task run", readOnly: true,
		description: "Shows a run of a task: the state of each step and what it returned.",
		schema: map[string]any{"type": "object", "properties": map[string]any{
			"run": map[string]any{"type": "string", "description": "the run's id, from `run_task`"},
		}, "required": []string{"run"}}})
	return tools
}

func (s *server) callTask(ctx context.Context, name string, args map[string]any) (any, error) {
	switch name {
	case toolTasks:
		return s.listTasks(ctx)
	case toolRunTask:
		return s.runTask(ctx, args)
	}
	id, _ := args["run"].(string)
	r, err := s.cfg.Tasks.Get(id)
	if errors.Is(err, tasks.ErrNotFound) {
		return nil, invalid("there is no run %q on this machine", id)
	}
	if err != nil {
		return nil, err
	}
	return s.runResult(r), nil
}

func (s *server) listTasks(ctx context.Context) (any, error) {
	defs, err := s.cfg.Tasks.List(ctx)
	if err != nil {
		return nil, err
	}
	var out []map[string]any
	for _, d := range defs {
		props := map[string]any{}
		var required []string
		for _, in := range d.Inputs {
			props[in.Key] = inputSchema(in)
			if in.Required {
				required = append(required, in.Key)
			}
		}
		var steps []map[string]any
		for _, p := range d.Parts {
			m := p.Conn.Module()
			for _, st := range p.Task.Steps {
				a := m.Actions[st.Action]
				steps = append(steps, map[string]any{"id": p.Conn.Name + "/" + st.Key, "title": st.Title,
					"connection": p.Conn.Name, "changes": a == nil || !a.ReadOnly, "optional": st.Optional || st.Off, "on": !st.Off})
			}
		}
		t := map[string]any{"id": d.ID, "title": d.Title, "systems": d.Systems(), "changes": d.Changes(),
			"inputs": map[string]any{"type": "object", "properties": props, "required": required}, "steps": steps}
		if d.Description != "" {
			t["description"] = d.Description
		}
		out = append(out, t)
	}
	return textResult(compactJSON(map[string]any{"tasks": out}), false), nil
}

// inputSchema is a task input as JSON Schema for an AI tool.
func inputSchema(in contract.TaskInput) map[string]any {
	p := map[string]any{"title": in.Label}
	if in.Help != "" {
		p["description"] = in.Help
	}
	switch {
	case in.Type == "person":
		p["type"], p["description"] = "string", "a person: a placeholder, an email or a login"
	case contract.IsIndexKind(in.Type):
		p["type"], p["description"] = "string", "the "+in.Type+"'s id in its system"
	case in.Type == "number":
		p["type"] = "number"
	case in.Type == "yes_no":
		p["type"] = "boolean"
	case in.Type == "list":
		p["type"], p["items"] = "array", map[string]any{"type": "string"}
	case in.Type == "choice":
		var values []string
		for _, o := range in.Options {
			values = append(values, o.Value)
		}
		p["type"], p["enum"] = "string", values
	case in.Type == "period":
		p["description"] = "one of " + fmt.Sprint(contract.PeriodOptions) + ", or {from, to} as dates"
	default:
		p["type"] = "string"
	}
	if in.Default != nil {
		p["default"] = in.Default
	}
	return p
}

func (s *server) runTask(ctx context.Context, args map[string]any) (any, error) {
	id, _ := args["task"].(string)
	d, err := s.cfg.Tasks.Def(ctx, id)
	if errors.Is(err, tasks.ErrNotFound) {
		return nil, invalid("there is no task %q: call `tasks` for the ids", id)
	}
	if err != nil {
		return nil, err
	}
	conns, err := s.usable()
	if err != nil {
		return nil, err
	}
	byName := map[string]*local.Connection{}
	for i := range conns {
		byName[conns[i].Name] = &conns[i]
	}
	gate := s.orgGate()
	alwaysApprove := false
	for _, p := range d.Parts {
		conn := byName[p.Conn.Name]
		if conn == nil {
			continue
		}
		m := p.Conn.Module()
		if !p.Task.Changes(m) {
			continue
		}
		held, blocked := gate(conn)
		switch {
		case blocked != "":
			return refuse(blocked), nil
		case held:
			return refuse("Not run: in this organisation an approver in InCentru Cloud approves each change " +
				"made by an AI tool on " + conn.Name + ", one change at a time, so a task cannot run as a whole. " +
				"Call the tools of its actions one by one instead. Nothing was changed."), nil
		}
		for _, st := range p.Task.Steps {
			if a := m.Actions[st.Action]; a != nil && a.AlwaysApprove {
				alwaysApprove = true
			}
		}
	}
	req := tasks.Request{}
	if in, ok := args["inputs"].(map[string]any); ok {
		req.Inputs = numbers(in).(map[string]any)
	}
	if st, ok := args["steps"].(map[string]any); ok {
		req.Steps = map[string]bool{}
		for k, v := range st {
			if b, ok := v.(bool); ok {
				req.Steps[k] = b
			}
		}
	}
	var at time.Time
	if v, _ := args["at"].(string); v != "" {
		if at, err = time.Parse(time.RFC3339, v); err != nil {
			return nil, invalid("at is a time such as 2026-01-31T09:00:00Z")
		}
	}
	prepare := func(conn string, inputs map[string]any) (map[string]any, error) {
		c := byName[conn]
		if c == nil {
			return nil, fmt.Errorf("%s is not set up on this machine", conn)
		}
		filled, refusal, _, err := s.reveal(c, inputs)
		if err != nil {
			return nil, err
		}
		if refusal != nil {
			return nil, fmt.Errorf("a value given for this task may not be used on %s", conn)
		}
		m, _ := filled.(map[string]any)
		return m, nil
	}
	plan, err := s.cfg.Tasks.Plan(ctx, id, req, prepare)
	var inErr *tasks.InputError
	if errors.As(err, &inErr) {
		return nil, invalid("%s", inErr.Error())
	}
	if err != nil {
		return nil, err
	}
	if blocked := plan.Blocked(); len(blocked) > 0 {
		return refuse("Not run: " + blocked[0].English() + " Nothing was changed."), nil
	}
	dryRun, _ := args["dry_run"].(bool)
	changes, _ := plan.Changes()
	if dryRun || plan.Report {
		return s.planResult(plan), nil
	}
	approvalID := ""
	// The approval is bound to the call and to the changes its plan makes, so a plan that came out
	// different when the call is made again (a list a step goes through grew, say) asks anew.
	raw := []byte(compactJSON(map[string]any{"call": args, "changes": planChanges(plan)}))
	if changes > 0 && (s.mustHold() || alwaysApprove) {
		fill := func(c *approval.Change) {
			c.Task = d.Title
			c.Preview = &approval.Preview{Summary: s.table.HideKnown(d.Title + ": " + plan.Summary())}
			for _, sys := range plan.Systems {
				for _, st := range sys.Steps {
					if !st.Changes || !st.On || st.Skipped {
						continue
					}
					if len(st.Items) == 0 {
						c.Steps = append(c.Steps, approval.Preview{Summary: s.table.HideKnown(st.Title + ": worked out when it runs")})
					}
					for _, it := range st.Items {
						if it.Preview != nil {
							c.Steps = append(c.Steps, s.hidden(*it.Preview))
						} else {
							c.Steps = append(c.Steps, approval.Preview{Summary: s.table.HideKnown(st.Title)})
						}
					}
				}
			}
		}
		var answer map[string]any
		if answer, approvalID = s.hold(toolRunTask, "", id, args, raw, fill); answer != nil {
			return answer, nil
		}
		if !s.useApproval(s.callHash(toolRunTask, "", id, raw), approvalID) {
			return refuse("Not run: the user's approval in the incentru Client was already used or expired; " +
				"call again to ask anew. Nothing was changed."), nil
		}
	}
	by := tasks.By{Tool: s.client, AITool: aiTool(s.client), Session: s.session}
	r, err := s.cfg.Tasks.Start(ctx, plan.ID, by, at)
	if err != nil {
		return refuse("Not run: " + err.Error() + ". Nothing was changed."), nil
	}
	if r.State == tasks.RunRunning {
		wctx, cancel := context.WithTimeout(ctx, taskWait)
		defer cancel()
		if r, err = s.cfg.Tasks.Wait(wctx, r.ID); err != nil {
			return nil, err
		}
	}
	res := s.runResult(r)
	res["isError"] = r.State == tasks.RunFailed
	return approved(res, approvalID), nil
}

// planChanges is what a plan changes, for binding an approval to it: each change step that is on,
// with the input of each of its items, and whether it is worked out when it runs.
func planChanges(p *tasks.Plan) []any {
	var out []any
	for _, sys := range p.Systems {
		for _, st := range sys.Steps {
			if !st.Changes || !st.On || st.Skipped {
				continue
			}
			var items []any
			for _, it := range st.Items {
				items = append(items, map[string]any{"id": it.ID, "input": it.Input})
			}
			out = append(out, map[string]any{"id": st.ID, "later": st.Later, "items": items})
		}
	}
	return out
}

// hidden is a step's preview as the approval keeps it: values the AI tool knows by a placeholder
// become that placeholder, and the forms for other languages, which hold values, are left out.
func (s *server) hidden(p approval.Preview) approval.Preview {
	h := s.table.HideKnown
	out := approval.Preview{Summary: h(p.Summary), Target: h(p.Target), ReadAt: p.ReadAt, ReadFailed: p.ReadFailed,
		Undo: p.Undo, UndoHow: h(p.UndoHow)}
	for _, r := range p.Rows {
		out.Rows = append(out.Rows, approval.PreviewRow{Field: r.Field, Before: h(r.Before), After: h(r.After), HasBefore: r.HasBefore})
	}
	return out
}

// planResult is a plan as a tool result for the AI tool: each step's state and the input it sends, with
// placeholders, never what the system holds.
func (s *server) planResult(p *tasks.Plan) map[string]any {
	conns, _ := s.usable()
	var taint *readInfo
	var systems []map[string]any
	for _, sys := range p.Systems {
		ci := slices.IndexFunc(conns, func(c local.Connection) bool { return c.Name == sys.Conn })
		m := map[string]any{"connection": sys.Conn}
		if sys.LeftOut != nil {
			// The reason names the person or record: the AI tool gets it without the name.
			m["left_out"] = "not run here: a person or record the task needs is not in this system"
		}
		var steps []map[string]any
		for _, st := range sys.Steps {
			step := map[string]any{"id": st.ID, "title": st.Title, "action": st.Action, "changes": st.Changes, "on": st.On}
			switch {
			case st.Skipped:
				step["skipped"] = true
			case st.Later:
				step["worked_out_when_it_runs"] = true
			}
			var items []map[string]any
			for _, it := range st.Items {
				item := map[string]any{"id": it.ID}
				// A change step's input and problems can carry values read from the system or the
				// index, so they are masked like any output of the connection.
				if st.Changes && ci >= 0 {
					raw, _ := json.Marshal(it.Input)
					text, rep := s.maskOutput(&conns[ci], raw, false)
					s.taintedBy(&conns[ci], rep, &taint)
					item["input"] = text
				}
				if len(it.Problems) > 0 && ci >= 0 {
					var ps []string
					for _, p := range it.Problems {
						shown, _, _ := s.maskDetail(&conns[ci], p)
						ps = append(ps, shown)
					}
					item["problems"] = ps
				}
				if !st.Changes && it.Out != nil && ci >= 0 {
					raw, _ := json.Marshal(it.Out)
					text, rep := s.maskOutput(&conns[ci], raw, false)
					s.taintedBy(&conns[ci], rep, &taint)
					item["output"] = text
				}
				items = append(items, item)
			}
			if items != nil {
				step["items"] = items
			}
			steps = append(steps, step)
		}
		m["steps"] = steps
		systems = append(systems, m)
	}
	return withTaint(map[string]any{"task": p.Task, "summary": p.Summary(), "report": p.Report, "systems": systems}, taint)
}

// runResult is a run as a tool result for the AI tool, each step's output masked for its connection.
func (s *server) runResult(r *tasks.Run) map[string]any {
	conns, _ := s.usable()
	var taint *readInfo
	var steps []map[string]any
	for _, sys := range r.Plan.Systems {
		i := slices.IndexFunc(conns, func(c local.Connection) bool { return c.Name == sys.Conn })
		for _, st := range sys.Steps {
			for _, it := range st.Items {
				item := map[string]any{"id": it.ID, "title": st.Title, "state": it.State}
				if i >= 0 {
					if it.Note != nil {
						shown, _, _ := s.maskDetail(&conns[i], it.Note.English())
						item["message"] = shown
					}
					if it.Message != "" {
						shown, _, _ := s.maskDetail(&conns[i], it.Message)
						item["message"] = shown
					}
					if it.Out != nil {
						raw, _ := json.Marshal(it.Out)
						text, rep := s.maskOutput(&conns[i], raw, false)
						s.taintedBy(&conns[i], rep, &taint)
						item["output"] = text
					}
				}
				steps = append(steps, item)
			}
			if len(st.Items) == 0 && st.State != "" {
				steps = append(steps, map[string]any{"id": st.ID, "title": st.Title, "state": st.State})
			}
		}
	}
	out := map[string]any{"run": r.ID, "task": r.Plan.Task, "state": r.State, "steps": steps}
	if r.State == tasks.RunRunning {
		out["note"] = "still running: read it later with task_result"
	}
	return withTaint(out, taint)
}

// taintedBy sets *taint to the first output, read from a connection holding outside content,
// that carried its free text, so the session's later changes wait for approval as after any
// other read of it.
func (s *server) taintedBy(conn *local.Connection, rep masking.Report, taint **readInfo) {
	if *taint != nil {
		return
	}
	c, _ := s.cfg.Registry.Get(conn.Connector)
	if info := (readInfo{conn: conn.Name, outside: c != nil && outsideContent(conn, c), rep: rep}); info.taints() {
		*taint = &info
	}
}

// withTaint moves m to a tool result, carrying taint for call to note.
func withTaint(m map[string]any, taint *readInfo) map[string]any {
	out := textResult(compactJSON(m), false)
	if taint != nil {
		out[readKey] = *taint
	}
	return out
}

// numbers turns the json.Number values of decoded arguments into float64.
func numbers(v any) any {
	switch x := v.(type) {
	case json.Number:
		f, _ := x.Float64()
		return f
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, y := range x {
			out[k] = numbers(y)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, y := range x {
			out[i] = numbers(y)
		}
		return out
	}
	return v
}
