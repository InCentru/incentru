// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/copies"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/preview"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/sessions"
	"github.com/InCentru/incentru/internal/tasks"
)

// The tools for tasks: ready-made tasks and a system's own tasks of several steps, which run the
// same way as from the app.
const (
	toolTasks      = "tasks"
	toolRunTask    = "run_task"
	toolTaskResult = "task_result"
)

// What the tools say of jobs an AI tool writes. Every session reads it, so it only says where the
// rest is explained: writeFormat.
const aboutWriting = " `write`, a list of connection/action, explains how to write a job with them."

var (
	writeArg = map[string]any{"type": "array", "items": map[string]any{"type": "string"}}
	jobArg   = map[string]any{"type": "object", "description": "a job you write, in place of `task`"}
)

// taskWait is how long run_task waits for a run to finish; task_result reads it later.
const taskWait = 120 * time.Second

func (s *server) taskTools() []tool {
	if s.cfg.Tasks == nil {
		return nil
	}
	tools := []tool{{name: toolTasks, title: "List tasks", readOnly: true,
		description: "Lists the tasks incentru can run on this machine, such as \"Someone is leaving\". With " +
			"`search`, the tasks with those words come with what they do, their systems and their inputs " +
			"(as JSON Schema)." + aboutWriting,
		schema: map[string]any{"type": "object", "properties": map[string]any{
			"search": map[string]any{"type": "string"},
			"write":  writeArg}}}}
	if s.cfg.Locks.ReadOnly {
		delete(tools[0].schema["properties"].(map[string]any), "write")
		tools[0].description = strings.TrimSuffix(tools[0].description, aboutWriting)
	}
	if !s.cfg.Locks.ReadOnly {
		if s.cfg.Caller == nil {
			tools[0].schema["properties"].(map[string]any)["script"] = map[string]any{"type": "string", "description": "Replace a script. Give its id, name or an empty string."}
		}
		tools = append(tools, tool{name: toolRunTask, title: "Run a task",
			description: "Runs a task: search for it in `tasks` first, for its inputs. A task that changes " +
				"something: " + askFirst(s.holds(), false, "") + " A person or a record is given as a placeholder, an " +
				"email, a login or an id. A report task returns a page of figures.",
			schema: map[string]any{"type": "object", "properties": map[string]any{
				"task":    map[string]any{"type": "string", "description": "the task's id, from `tasks`"},
				"job":     jobArg,
				"inputs":  map[string]any{"type": "object", "description": "the task's inputs, by key"},
				"steps":   map[string]any{"type": "object", "description": "optional steps to turn on or off, by the id dry_run gives", "additionalProperties": map[string]any{"type": "boolean"}},
				"systems": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "run only on these of its systems"},
				"dry_run": map[string]any{"type": "boolean", "description": "show the changes without making them"},
				"rows":    map[string]any{"description": "{table: {file, where, columns: {table's column: file's}}} runs over a list from `files`. With dry_run: up to 20 made-up rows, as objects by column, or {table: rows}"},
				"at":      map[string]any{"type": "string", "format": "date-time", "description": "run at this time instead of now"},
			}}})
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
		if id, ok := args["script"].(string); ok && !s.cfg.Locks.ReadOnly && s.cfg.Caller == nil {
			return textResult(compactJSON(s.readScript(ctx, id)), false), nil
		}
		if list, ok := args["write"].([]any); ok && !s.cfg.Locks.ReadOnly {
			return s.describeWriting(ctx, list)
		}
		search, _ := args["search"].(string)
		return s.listTasks(ctx, search)
	case toolRunTask:
		return s.runTask(ctx, args)
	}
	id, _ := args["run"].(string)
	r, err := s.cfg.Tasks.Get(id)
	if set, who := s.rulesNow(); err == nil && set != nil && (who == (rules.Caller{}) || set.Asker(r.By.Who) != who) {
		err = tasks.ErrNotFound // another person's run
	}
	if errors.Is(err, tasks.ErrNotFound) {
		return nil, s.unknown("there is no run %q on this machine", id)
	}
	if err != nil {
		return nil, err
	}
	if w, ok := strings.CutPrefix(r.Plan.Task, tasks.PrefixWritten); ok {
		var results map[string][]string
		if x, err := s.cfg.Tasks.Written().Get(w); err == nil {
			results = x.Results
		}
		return s.jobResult(r.Plan, r, results), nil
	}
	return s.runResult(r), nil
}

// listTasks lists the tasks: every one by its title or, for the words in search, those that have
// all of them (any of them, when none has all), with what each needs to run. A task's steps come
// with a dry run of it.
func (s *server) listTasks(ctx context.Context, search string) (any, error) {
	defs, err := s.cfg.Tasks.List(ctx)
	if err != nil {
		return nil, err
	}
	// A task that cannot run here is for the person to mend, not for an AI tool to try.
	defs = slices.DeleteFunc(defs, func(d tasks.Def) bool { return d.Problem != nil })
	if slices.ContainsFunc(defs, func(d tasks.Def) bool { return d.Own != nil }) {
		hide := s.ownWords()
		for i, d := range defs {
			if d.Own != nil {
				defs[i] = hiddenDef(d, hide)
			}
		}
	}
	defs = shortList(defs)
	words := strings.Fields(strings.ToLower(search))
	var all, some []tasks.Def
	for _, d := range defs {
		text := strings.ToLower(d.ID + " " + d.Title + " " + d.Description)
		n := 0
		for _, w := range words {
			if strings.Contains(text, w) {
				n++
			}
		}
		if n > 0 {
			some = append(some, d)
			if n == len(words) {
				all = append(all, d)
			}
		}
	}
	found := all
	if len(found) == 0 {
		found = some
	}
	out := []map[string]any{}
	if len(found) == 0 {
		for _, d := range defs {
			out = append(out, map[string]any{"id": d.ID, "title": d.Title})
		}
		res := map[string]any{"tasks": out}
		if len(words) > 0 {
			res["note"] = "no task has these words, so these are all the tasks"
		}
		return textResult(compactJSON(res), false), nil
	}
	for _, d := range found {
		props := map[string]any{}
		var required, usersOwn []string
		runBy := ""
		held := s.hiddenFilters(d, nil, d.HasPage())
		for _, in := range d.Inputs {
			if in.Type == contract.NewPassword {
				continue // made here, and never given to an AI tool
			}
			h := held[in.Key]
			if h != nil && h.everywhere {
				usersOwn = append(usersOwn, in.Key)
				if in.Required && tasks.Empty(in.Default) {
					runBy = "the user only: it needs `" + in.Key + "`, which picks by a value hidden from you"
				}
				continue
			}
			if in.Field == "" && d.Own != nil {
				in.Field = "id" // the user's own task takes a typed thing by its id only
			}
			p := inputSchema(in)
			if h != nil {
				text, _ := p["description"].(string)
				p["description"] = strings.TrimSpace(text + " Only the user can give it on " + strings.Join(h.systems, ", ") +
					", where it picks by a value hidden from you: choose others with `systems`.")
			}
			props[in.Key] = p
			if in.Required {
				required = append(required, in.Key)
			}
		}
		inputs := map[string]any{"type": "object", "properties": props}
		if len(required) > 0 {
			inputs["required"] = required
		}
		t := map[string]any{"id": d.ID, "title": d.Title, "systems": d.Systems(), "changes": d.Changes(), "inputs": inputs}
		if d.Description != "" {
			t["description"] = d.Description
		}
		if d.Own != nil && s.picksHidden(d) {
			runBy = "the user only: it picks by a value hidden from you"
		}
		if len(d.Tables) > 0 {
			t["tables"] = tablesOf(d)
			if given := d.GivenTables(); len(given) > 0 && runBy == "" {
				runBy = "the user only: they give the rows of " + strings.Join(given, " and ")
			}
		}
		if runBy != "" {
			t["run_by"] = runBy
		}
		if len(usersOwn) > 0 {
			t["only_the_user_fills_in"] = usersOwn
		}
		out = append(out, t)
	}
	return textResult(compactJSON(map[string]any{"tasks": out}), false), nil
}

// tablesOf says which tables a task goes through, and where their rows come from.
func tablesOf(d tasks.Def) []map[string]any {
	var out []map[string]any
	for _, t := range d.Tables {
		columns := make([]string, len(t.Columns))
		for i, c := range t.Columns {
			columns[i] = c.Label
		}
		from := "the user gives the rows"
		switch {
		case t.Source != nil && len(t.Source.Def.Parts) > 0:
			from = t.Source.Def.Parts[0].Conn.Name + "/" + t.From.Action
		case t.From != nil && t.From.Result != nil:
			from = "the last run of the task " + t.From.Result.Task
		}
		out = append(out, map[string]any{"table": t.Label, "columns": columns, "from": from})
	}
	return out
}

// manySystems is how many systems have the same task when it is listed once for all of them.
const manySystems = 4

// shortList is defs with each job once: a task on several systems stands for the same task on
// each of them, a ready-made task for its parts, and one that runs on a single system at a time,
// which many have, is listed once, with the systems its id takes. The ids left out work all the
// same.
func shortList(defs []tasks.Def) []tasks.Def {
	defs = tasks.Once(defs)
	kind := func(d tasks.Def) string {
		if len(d.Parts) != 1 || !strings.HasPrefix(d.ID, tasks.PrefixTask) {
			return ""
		}
		return d.Parts[0].Conn.Connector + ":" + d.Parts[0].Task.Key
	}
	parts := map[string][]tasks.Part{}
	for _, d := range defs {
		if k := kind(d); k != "" {
			parts[k] = append(parts[k], d.Parts[0])
		}
	}
	var out []tasks.Def
	done := map[string]bool{}
	for _, d := range defs {
		k := kind(d)
		switch {
		case done[k]:
			continue
		case len(parts[k]) >= manySystems:
			done[k] = true
			d.ID, d.Parts = tasks.PrefixTask+"<system>:"+d.Parts[0].Task.Key, parts[k]
		}
		out = append(out, d)
	}
	return out
}

// ownWords returns what hides people's details in the words of tasks people made themselves:
// names, descriptions and questions, which may name anyone. What the chat knows by a placeholder
// becomes that placeholder; any other detail is only hidden.
func (s *server) ownWords() func(string) string {
	if s.cfg.Masking.Clear() {
		return func(text string) string {
			clean, _ := masking.CleanText(text)
			return masking.HideSecrets(s.table.HideKnown(clean))
		}
	}
	var words []copies.Word
	if data, err := s.cfg.Load(); err == nil {
		words = copies.OwnWords(data)
	}
	if s.cfg.Index != nil {
		words = append(words, copies.KnownPeople(s.cfg.Index.Store)...)
	}
	scanner := copies.NewScanner(words)
	return func(text string) string {
		clean, _ := masking.CleanText(text)
		clean = s.table.HideKnown(clean)
		found := masking.NewTable()
		out := scanner.Scan(clean, found)
		if out == clean {
			return masking.HideSecrets(out)
		}
		// The scanner's own stand-ins would read as the chat's placeholders for somebody else.
		return standIn.ReplaceAllString(out, "[hidden]")
	}
}

var standIn = regexp.MustCompile(`\[[a-z][a-z _]* \d+\]`)

// hiddenDef is a task a person made as an AI tool sees it.
func hiddenDef(d tasks.Def, hide func(string) string) tasks.Def {
	d.Title, d.Description = hide(d.Title), hide(d.Description)
	d.Inputs = slices.Clone(d.Inputs)
	for i, in := range d.Inputs {
		d.Inputs[i].Label = hide(in.Label)
		if in.Default != nil {
			// What the person filled in beforehand is used when the AI tool gives nothing.
			d.Inputs[i].Default, d.Inputs[i].Required = nil, false
		}
	}
	return d
}

// lacksInput says that something the task must have was not given.
func lacksInput(d tasks.Def, given map[string]any) bool {
	return slices.ContainsFunc(d.Inputs, func(in contract.TaskInput) bool {
		return in.Required && in.Default == nil && (given[in.Key] == nil || given[in.Key] == "")
	})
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
		what := "id"
		switch in.Field {
		case contract.FieldTitle:
			what = "name"
		case contract.FieldRef:
			what = "number or short name, not its id,"
		}
		if in.Field == "" {
			what = "id, name, tag or number"
		}
		text := "the " + in.Type + "'s " + what + " in its system"
		if in.Within != "" {
			text += "; `" + in.Within + "` says where it is"
		}
		p["type"], p["description"] = "string", text
	case in.Type == "number":
		p["type"] = "number"
	case in.Type == "yes_no":
		p["type"] = "boolean"
	case in.Type == "list":
		items := map[string]any{"type": "string"}
		if len(in.Options) > 0 {
			items["enum"] = optionValues(in)
		}
		p["type"], p["items"] = "array", items
	case in.Type == "choice":
		p["type"], p["enum"] = "string", optionValues(in)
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

func optionValues(in contract.TaskInput) []string {
	var out []string
	for _, o := range in.Options {
		out = append(out, o.Value)
	}
	return out
}

func (s *server) runTask(ctx context.Context, args map[string]any) (result any, err error) {
	writing := args["job"] != nil
	if writing {
		run, answer, err := s.writeJob(ctx, args)
		if err != nil {
			return nil, err
		}
		if answer != nil {
			return answer, nil
		}
		args = run
	}
	id, _ := args["task"].(string)
	by := tasks.By{Tool: s.client, AITool: aiTool(s.client), Session: s.session}
	d, err := s.cfg.Tasks.Def(ctx, id)
	if err == nil && d.Written != nil && d.Written.Session != s.session {
		err = tasks.ErrNotFound // a job is for the chat that wrote it
	}
	if errors.Is(err, tasks.ErrNotFound) {
		if s.cfg.Rules.Current() != nil {
			return nil, s.cfg.Tasks.Hidden(ctx, id, by)
		}
		return nil, invalid("there is no task %q: call `tasks` for the ids", id)
	}
	if err != nil {
		return nil, err
	}
	if d.Written != nil && d.Written.For != "" {
		return refuse(sessions.WhyInput, handedBack), nil
	}
	if writing {
		defer func() {
			if answer, ok := result.(map[string]any); ok {
				s.comparisonNotes(answer, d)
			}
		}()
	}
	if d.AsksModel() {
		answer := s.onlyUserModel(d)
		given, _ := args["inputs"].(map[string]any)
		s.taskNotes(answer, d, nil, given, "job")
		return answer, nil
	}
	var rowsFor map[string]tasks.TableGiven
	// running says the run may ask from outside a call what the AI tool may see.
	running := &atomic.Bool{}
	ofFile := args["rows"] != nil && s.cfg.Files != nil && fromFiles(d, args["rows"])
	if ofFile {
		given, ids, refusal, err := s.fileRowsFor(ctx, d, args["rows"], running)
		if refusal != nil || err != nil {
			return refusal, err
		}
		rowsFor = given
		args = maps.Clone(args)
		args["file_ids"] = ids
	} else if args["rows"] != nil {
		if dry, _ := args["dry_run"].(bool); !dry {
			return nil, invalid("rows only tries a task: give dry_run too. The user runs it for all rows, in the incentru app")
		}
		if len(d.Tables) == 0 {
			return s.tryRows(ctx, d, args)
		}
		given, refusal, err := s.rowsOf(d, args["rows"])
		if refusal != nil || err != nil {
			return refusal, err
		}
		rowsFor = given
		d.RowsFrom(rowsFor)
	}
	if d.Own != nil && (d.Written != nil && d.Written.OnlyUser || s.picksHidden(d)) {
		answer := s.onlyUser(d)
		given, _ := args["inputs"].(map[string]any)
		s.taskNotes(answer, d, nil, given, "job")
		return answer, nil
	}
	if given := d.GivenTables(); len(given) > 0 && rowsFor == nil {
		return refuse(sessions.WhyInput, "Not run: only the user can run this task, because they give the rows of "+strings.Join(given, " and ")+
			", in the incentru app or with `incentru tasks run`. Nothing was read or changed. To see what it would do, give some `rows` with dry_run."+
			map[bool]string{true: " If the user gave you their list (see `files`), name it: rows {table: {file: name}}."}[s.cfg.Files != nil]), nil
	}
	if d.Written != nil && args["at"] != nil {
		return nil, invalid("a job runs at once: the user can save it and have it run on a schedule")
	}
	if ofFile && args["at"] != nil {
		return nil, invalid("a run over a file starts now: incentru keeps the file for a short time only")
	}
	if ofFile {
		data, err := s.cfg.Load()
		if err != nil {
			return nil, err
		}
		if refusal := s.mayUse2(d, data, d.Written == nil); refusal != nil {
			return refusal, nil
		}
	}
	conns, err := s.usable()
	if err != nil {
		return nil, err
	}
	byName := map[string]*local.Connection{}
	for i := range conns {
		byName[conns[i].Name] = &conns[i]
	}
	var only []string
	if given, ok := args["systems"]; ok && given != nil {
		names, isList := given.([]any)
		if !isList {
			return nil, invalid("systems is a list of names")
		}
		only = []string{}
		for _, v := range names {
			name, _ := v.(string)
			if byName[name] == nil || !slices.Contains(d.Systems(), name) {
				return nil, invalid("the task does not run on a system called %q: `tasks` lists its systems", name)
			}
			only = append(only, byName[name].ID)
		}
	}
	given, _ := args["inputs"].(map[string]any)
	if !writing {
		if refusal := s.checkTaskIDs(d, only, args); refusal != nil {
			return refusal, nil
		}
	}
	if answer := s.filterRefused(d, only, given); answer != nil {
		s.taskNotes(answer, d, only, given, "pick")
		return answer, nil
	}
	if answer := s.checkPlaceholders(given); answer != nil {
		return answer, nil
	}
	if answer := s.worksWithHidden(d, given); answer != nil {
		s.taskNotes(answer, d, only, given, "job")
		return answer, nil
	}
	gate := s.orgGate()
	alwaysApprove := false
	for _, p := range d.Parts {
		conn := byName[p.Conn.Name]
		if conn == nil || only != nil && !slices.Contains(only, conn.ID) {
			continue
		}
		m := p.Conn.Module()
		if !p.Task.Changes(m) {
			continue
		}
		held, blocked := gate(conn)
		switch {
		case blocked != "":
			return refuse(sessions.WhyOrganisation, blocked), nil
		case held:
			return refuse(sessions.WhyOrganisation, "Not run: in this organisation an approver in InCentru Cloud approves each change "+
				"made by an AI tool on "+conn.Name+", one change at a time, so a task cannot run as a whole. "+
				"Call the tools of its actions one by one instead. Nothing was changed."), nil
		}
		for _, st := range p.Task.Steps {
			if a := m.Actions[st.Action]; a != nil && a.AlwaysApprove {
				alwaysApprove = true
			}
		}
	}
	req := tasks.Request{Only: only, Tables: rowsFor, May: s.mayMatch}
	if d.Own != nil || ofFile {
		req.Seen = func(conn string, out any) any {
			if running.Load() {
				s.mu.Lock()
				defer s.mu.Unlock()
			}
			return s.seen(conn, out)
		}
	}
	if d.Written != nil || ofFile {
		req.Carry = func(to string, real, seen any) bool {
			if running.Load() {
				s.mu.Lock()
				defer s.mu.Unlock()
			}
			if d.Written == nil {
				return s.carryOfFile(to, real, seen)
			}
			return s.carry(to, real, seen)
		}
	}
	if d.Version2() {
		req.Worked = func(seen []any, field string, real any) {
			if running.Load() {
				s.mu.Lock()
				defer s.mu.Unlock()
			}
			s.worked(seen, field, real)
		}
	}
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
		if running.Load() {
			s.mu.Lock()
			defer s.mu.Unlock()
		}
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
	var plan *tasks.Plan
	asks := running // the plan can be that of an earlier call
	if d.HasBlock() {
		var answer map[string]any
		if plan, asks, answer, err = s.planBlocks(ctx, d, args, req, prepare, running); answer != nil {
			return answer, nil
		}
	} else {
		plan, err = s.cfg.Tasks.Plan(ctx, id, req, prepare)
	}
	var inErr *tasks.InputError
	var problem *tasks.ProblemError
	switch {
	case d.Written != nil && errors.As(err, &inErr) && lacksInput(d, req.Inputs):
		return s.jobAsks(d), nil
	case d.Own != nil && errors.As(err, &inErr):
		return nil, invalid("%s", inErr.Msg.Map(s.ownWords()).English())
	case errors.As(err, &problem):
		return refuse(sessions.WhyInput, "Not run: this task cannot run on this machine as it is. The user can see why in the incentru app. "+
			"Nothing was changed."), nil
	}
	if errors.As(err, &inErr) {
		return nil, invalid("%s", inErr.Error())
	}
	if err != nil {
		return nil, err
	}
	for _, sys := range plan.Systems {
		if sys.Blocked != nil && !sys.Off && sys.LeftOut == nil {
			if tasks.IsUnread(*sys.Blocked) {
				return refuse(sessions.WhyInput, "Not run: "+sys.Blocked.English()+" Nothing was changed."), nil
			}
			if d.Written != nil {
				return jobBlocked(sys), nil
			}
			if d.Own != nil {
				return refuse(sessions.WhyInput, "Not run: the step on "+sys.Conn+" needs a value from an earlier step, which could not be "+
					"read or used. The user can see why in the incentru app. Nothing was changed."), nil
			}
			// The reason names the login or address, which the AI tool may know by a placeholder only.
			return refuse(sessions.WhyInput, "Not run: on "+sys.Conn+" the new person's login or email address is already taken, or "+
				"incentru could not check that it is free. Give another `login` or `email`. Nothing was changed."), nil
		}
	}
	if blocked := plan.Stopped(); len(blocked) > 0 {
		return refuse(sessions.WhyInput, "Not run: "+blocked[0].English()+" Nothing was changed."), nil
	}
	dryRun, _ := args["dry_run"].(bool)
	changes, _ := plan.Changes()
	if dryRun || plan.Report {
		if d.Written != nil {
			if !dryRun {
				s.noteRun(d)
			}
			return readTask(s.jobResult(plan, nil, d.Written.Results), dryRun), nil
		}
		return readTask(s.planResult(ctx, plan), dryRun), nil
	}
	if m := plan.Failing(); m != nil {
		var out map[string]any
		if d.Written != nil {
			out = s.jobResult(plan, nil, d.Written.Results)
		} else {
			out = s.planResult(ctx, plan)
		}
		return notRun(out, "Not run: "+m.English()+" Nothing was changed. This is what the check found:"), nil
	}
	if changes == 0 {
		s.cfg.Tasks.Settled(plan, by, "")
	}
	if d.Written == nil && plan.Nothing() {
		res := textResult("Not run: everything is already the way this task would leave it, so there is nothing to change.", false)
		res[stepKey] = sessions.Step{Found: new(int)}
		return res, nil
	}
	approvalID := ""
	// The approval is bound to the call and to the changes its plan makes, so a plan that came out
	// different when the call is made again (a list a step goes through grew, say) asks anew.
	raw := []byte(compactJSON(map[string]any{"call": args, "changes": plan.Binding()}))
	otherwise := alwaysWaits
	if d.Written != nil {
		otherwise = writtenWaits
	}
	otherwise = waitsWhy(len(plan.Needs) > 0, otherwise)
	if plan.Brake != nil {
		otherwise = "the task stopped before it changed anything, because it would change more than its rules allow, and only the user can let it go on"
	}
	if changes > 0 && (plan.Brake != nil || s.mustHold() || alwaysApprove || d.Written != nil || len(plan.Needs) > 0) {
		if d.Written != nil {
			d.Title = plan.Title
		} else if d.Own != nil {
			d = hiddenDef(d, s.ownWords())
		}
		fill := func(c *approval.Change) {
			c.Task, c.Own = d.Title, plan.Own()
			if d.Own == nil || d.Written != nil {
				c.Title = d.Title // the title of a person's own task can hold a name
			}
			own := d.Own != nil
			sum := s.step(i18n.F("%s: %s", i18n.M(d.Title), plan.SummaryMsg()), own)
			c.Preview = &sum
			if d.Written != nil {
				m := i18n.F("%s: %s", tasks.WrittenMsg(), plan.SummaryMsg())
				c.Preview.SummaryMsg = &m // it holds no values
			}
			if plan.Brake != nil {
				m := plan.Brake.Plain()
				c.Stopped = &m
				c.Steps = append(c.Steps, approval.Preview{Summary: m.English(), SummaryMsg: &m}) // it holds no values
			}
			if m := plan.AtMsg(); m != nil {
				c.Steps = append(c.Steps, s.step(*m, own))
			}
			for _, m := range slices.Concat(plan.Cuts(), plan.NotKnown(), plan.HiddenLast()) {
				c.Steps = append(c.Steps, s.step(m, own))
			}
			things, lines := blockThings(plan)
			c.Things = things
			c.Comparisons = plan.Comparisons(s.cfg.Locks.NoReveal)
			for _, m := range lines {
				c.Steps = append(c.Steps, approval.Preview{Summary: m.English()}) // it holds no values
			}
			for _, sys := range plan.Systems {
				if sys.Off || sys.LeftOut != nil || sys.Things != nil {
					continue
				}
				for _, st := range sys.Steps {
					if !st.Changes || !st.On || st.Skipped {
						continue
					}
					if len(st.Items) == 0 {
						for _, m := range tasks.LaterMsgs(sys, st) {
							step := s.step(m, own)
							step.System = sys.Conn
							c.Steps = append(c.Steps, step)
						}
						for _, m := range plan.Details(sys) {
							c.Steps = append(c.Steps, s.step(m, own))
						}
					}
					for _, it := range st.Items {
						if it.Idle() {
							continue
						}
						step := s.step(i18n.M(st.Title), own)
						if it.Preview != nil {
							step = preview.Hidden(*it.Preview, s.table.HideKnown)
						}
						step.System = sys.Conn
						c.Steps = append(c.Steps, step)
					}
				}
			}
		}
		var answer map[string]any
		if answer, approvalID = s.hold(toolRunTask, "", id, otherwise, plan.Needs, args, raw, fill); answer != nil {
			if plan.Brake != nil {
				addNote(answer, "The task stopped before it changed anything: "+plan.Brake.Plain().English())
			}
			if d.Written != nil && answer[approvalKey] == activity.ApprovalRequested {
				addNote(answer, fmt.Sprintf("The job is kept: once it is approved, call run_task with `task`: %q, and do not write it again.", id))
			}
			return answer, nil
		}
		var ok bool
		if ctx, ok = s.useApproval(ctx, s.callHash(toolRunTask, "", id, raw), approvalID); !ok {
			return refuse(sessions.WhyApproval, "Not run: the user's approval in the app was already used or expired; "+
				"call again to ask anew. Nothing was changed."), nil
		}
		by.Approval = approvalID
		by.Released = plan.Brake != nil // the approval is for this plan, which says it was stopped
	}
	s.dropCheck(plan)
	asks.Store(true)
	r, err := s.cfg.Tasks.Start(ctx, plan.ID, by, at)
	var no *tasks.RulesError
	if errors.As(err, &no) {
		return nil, err
	}
	if err != nil {
		return refuse(sessions.WhyInput, "Not run: "+err.Error()+". Nothing was changed."), nil
	}
	if r.State == tasks.RunRunning {
		wctx, cancel := context.WithTimeout(ctx, s.wait())
		defer cancel()
		s.mu.Unlock() // the run asks what the AI tool may see
		r, err = s.cfg.Tasks.Wait(wctx, r.ID)
		s.mu.Lock()
		if err != nil {
			return nil, err
		}
	}
	if d.Version2() && r.Over() {
		r.Plan.KeepSeen(plan)
	}
	if d.Written != nil {
		s.noteRun(d)
		if !r.Over() {
			s.going = append(s.going, r.ID)
		}
		res := s.jobResult(r.Plan, r, d.Written.Results)
		res["isError"], res[stepKey] = r.Failed(), sessions.Step{Run: r.ID}
		return approved(res, approvalID), nil
	}
	res := s.runResult(r)
	res["isError"], res[stepKey] = r.Failed(), sessions.Step{Run: r.ID}
	return approved(res, approvalID), nil
}

// step is a sentence about a plan as the approval keeps it: a value in it that the AI tool knows by
// a placeholder becomes that placeholder, and the words around the values stay. own says the task
// is one a person made: its titles and labels are that person's words, which can name anyone, so
// they are searched too.
func (s *server) step(m i18n.Msg, own bool) approval.Preview {
	if own {
		m = m.Map(s.table.HideKnown)
	} else {
		m = preview.MapValues(m, s.table.HideKnown)
	}
	return approval.Preview{Summary: m.English(), SummaryMsg: &m}
}

// planResult is a plan as a tool result for the AI tool: each step's state and the input it sends, with
// placeholders, never what the system holds. A report's page says what its steps read, so with one
// only the steps that had a problem or were skipped are given.
func (s *server) planResult(ctx context.Context, p *tasks.Plan) map[string]any {
	conns, _ := s.usable()
	page := s.cfg.Tasks.Report(ctx, p)
	var taint *readInfo
	var systems []map[string]any
	carried := carries(p)
	for _, sys := range p.Systems {
		ci := slices.IndexFunc(conns, func(c local.Connection) bool { return c.Name == sys.Conn })
		m := map[string]any{"connection": sys.Conn}
		if sys.List != nil || sys.Watch || sys.Model != nil {
			delete(m, "connection")
		}
		if sys.Stage != "" {
			m["step"], m["optional"], m["on"] = "@"+sys.Stage, sys.StageOptional, !sys.Off
		}
		if sys.LeftOut != nil {
			// The reason names the person or record: the AI tool gets it without the name.
			m["left_out"] = "not run here: a person or record the task needs is not in this system, or not in the place given for it"
			if p.Version2 {
				m["left_out"] = "not run here: a condition of the step does not hold, or nothing came from an earlier step"
			}
			if p.Task == tasks.UpToDate {
				m["left_out"] = "not run here: nothing differs that the system called right is sure of and that you can see, or incentru cannot change it here. The user can look at the page of this person or thing in incentru"
			}
			if p.Task == tasks.PrefixRecipe+contract.RecipeAdmins {
				m["left_out"] = "this system does not say who is an administrator"
			}
			if _, _, like := contract.Like(sys.Spec.Inputs); like || sys.Spec.Recipe == contract.RecipeChanging {
				m["left_out"] = "not run here: one of the two people has no working account in this system, or incentru cannot tell for certain which groups to change"
			}
		}
		var steps []map[string]any
		if sys.Things != nil {
			delete(m, "connection")
			m["things"], m["ended"] = sys.Things.Of, sys.Things.Counts
			systems = append(systems, m)
			continue
		}
		for _, st := range sys.Steps {
			step := map[string]any{"id": st.ID, "title": st.Title, "action": st.Action, "changes": st.Changes, "on": st.On}
			if st.Own {
				step["note"] = ownAction
			}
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
				if set := ownInput(sys, it.Input); st.Changes && ci >= 0 && set != nil {
					raw, _ := json.Marshal(set)
					text, rep := s.maskOutput(&conns[ci], raw, outputDetail)
					s.taintedBy(&conns[ci], rep, &taint)
					item["input"] = asJSON(text)
				}
				if set := setInTask(sys); st.Changes && len(set) > 0 {
					item["set_in_task"] = set
				}
				if len(it.Problems) > 0 && len(setInTask(sys)) > 0 {
					item["problems"] = []string{"the system found a problem with this step: the user can see it in the incentru app"}
				} else if len(it.Problems) > 0 && ci >= 0 {
					var ps []string
					for _, p := range it.Problems {
						shown, _, _ := s.maskDetail(&conns[ci], p)
						ps = append(ps, shown)
					}
					item["problems"] = ps
				}
				if len(it.Warnings) > 0 {
					var ws []string
					for _, w := range it.Warnings {
						ws = append(ws, preview.MapValues(w, s.table.HideKnown).English())
					}
					item["warnings"] = ws
				}
				if (sys.List != nil || sys.Watch || sys.Model != nil) && it.Out != nil {
					item["output"] = s.listShown(sys, p, conns, &taint)
				} else if !st.Changes && it.Out != nil && carried[sys.Stage] {
					item["output"] = notShown
				} else if !st.Changes && it.Out != nil && ci >= 0 {
					raw, _ := json.Marshal(it.Out)
					kind := outputRecords
					if page != nil {
						kind = outputDetail
					}
					text, rep := s.maskOutput(&conns[ci], raw, kind)
					s.taintedBy(&conns[ci], rep, &taint)
					item["output"] = asJSON(text)
				}
				if page != nil {
					delete(item, "output")
					if item["problems"] == nil {
						continue
					}
				}
				items = append(items, item)
			}
			if page != nil && items == nil && !st.Skipped {
				continue
			}
			if items != nil {
				step["items"] = items
			}
			steps = append(steps, step)
		}
		if page != nil && steps == nil && sys.LeftOut == nil {
			continue
		}
		m["steps"] = steps
		systems = append(systems, m)
	}
	out := map[string]any{"task": p.Task, "summary": p.Summary(), "report": p.Report}
	addCuts(out, p)
	addStopped(out, p)
	s.addRows(out, p)
	if systems != nil {
		out["systems"] = systems
	}
	if page != nil {
		out["page"] = s.pageResult(page, conns, &taint)
	}
	return withTaint(out, taint)
}

// readTask marks the answer of a task that ran and only read, for the record.
func readTask(m map[string]any, dryRun bool) map[string]any {
	if !dryRun {
		m[stepKey] = sessions.Step{What: sessions.Read}
	}
	return m
}

// notRun is what a check found, after the reason the task did not run.
func notRun(found map[string]any, why string) map[string]any {
	parts, _ := found["content"].([]map[string]any)
	found["content"] = append([]map[string]any{{"type": "text", "text": why}}, parts...)
	found["isError"], found[refusedKey], found[whyKey] = true, true, sessions.WhyInput
	return found
}

// addStopped tells the AI tool that the checked plan would change more than the task's rules allow.
func addStopped(out map[string]any, p *tasks.Plan) {
	if p.Brake != nil {
		out["stopped"] = p.Brake.Plain().English() + " Run without dry_run, it waits for the user's approval in the app."
	}
}

// addCuts tells the AI tool which steps leave out a part of their list, and how many things were left
// out because a fact about them is not known.
func addCuts(out map[string]any, p *tasks.Plan) {
	var cut []string
	for _, m := range p.Cuts() {
		cut = append(cut, m.English())
	}
	if cut != nil {
		out["cut"] = cut
	}
	var notKnown []string
	for _, m := range p.NotKnown() {
		notKnown = append(notKnown, m.English())
	}
	if notKnown != nil {
		out["not_known"] = notKnown
	}
}

// notShown stands for what a step gave when it was sent a value another system gave: the answer
// may repeat it, and it would be masked by the wrong system's rules.
const notShown = "not shown: the step uses a value from another system"

// carries are the steps of an own task that are sent a value another system gave, straight from
// it or through a step before it.
func carries(p *tasks.Plan) map[string]bool {
	out := map[string]bool{}
	for _, sys := range p.Systems {
		if p.Version2 {
			// A value can come through a list, a text or a formula, so any earlier step counts.
			out[sys.Stage] = slices.ContainsFunc(p.Systems, func(x *tasks.System) bool {
				return x.Stage != sys.Stage && (x.Conn != sys.Conn || out[x.Stage]) && sys.TakesFrom(x.Stage)
			}) || slices.ContainsFunc(p.Tables, func(t *tasks.PlanTable) bool { return t.Conn != sys.Conn && sys.TakesFrom(t.Key) })
			continue
		}
		for _, g := range sys.Given {
			if g.From != nil && (g.Conn != sys.Conn || out[g.From.Step]) {
				out[sys.Stage] = true
			}
		}
		if sys.Each != nil && (sys.Each.Conn != sys.Conn || out[sys.Each.Step]) {
			out[sys.Stage] = true
		}
	}
	return out
}

// setInTask says, by detail, which of an own task's details the AI tool did not give: those that
// are always the same, and those an earlier step finds. Their values stay with the user.
func setInTask(sys *tasks.System) map[string]string {
	out := map[string]string{}
	for _, g := range sys.Given {
		switch {
		case g.From != nil:
			out[g.Key] = "from an earlier step"
		case g.Item != "":
			out[g.Key] = "from the list it goes through"
		case g.Text != "", g.Formula != "":
			out[g.Key] = "worked out by the task"
		case g.Always != nil, g.DaysAgo != nil:
			out[g.Key] = "set in the task"
		}
	}
	return out
}

// ownInput is the part of a step's input an AI tool may see: all of it, but in an own task only
// what comes from its own answers. It is nil when the two cannot be told apart.
func ownInput(sys *tasks.System, in map[string]any) map[string]any {
	set := setInTask(sys)
	if len(set) == 0 {
		return in
	}
	if !sys.Action {
		return nil
	}
	out := map[string]any{}
	for k, v := range in {
		if set[k] == "" {
			out[k] = v
		}
	}
	return out
}

// asJSON is text, a masked output, as a part of a larger answer.
func asJSON(text string) any {
	if json.Valid([]byte(text)) {
		return json.RawMessage(text)
	}
	return text
}

// pageResult is a report's page for the AI tool. Titles and labels are the modules' own texts
// and go as they are, and so do figures that are numbers and the counts in a list. Any other value
// of a list is masked for its section's connection, together with its row, as the field of the
// system its column shows, or under its label when it shows no single field. The People section's
// names are masked like the index's people.
func (s *server) pageResult(r *tasks.Report, conns []local.Connection, taint **readInfo) map[string]any {
	settings := s.masking()
	sections := []map[string]any{}
	for _, sec := range r.Sections {
		conn := &local.Connection{}
		if sec.Conn != "" {
			ci := slices.IndexFunc(conns, func(c local.Connection) bool { return c.Name == sec.Conn })
			if ci < 0 {
				continue
			}
			conn = &conns[ci]
		}
		mask := func(v map[string]any) map[string]any {
			raw, _ := json.Marshal(v)
			read, _ := decode(raw)
			// No list is cut short: a report's own limit on rows applies already.
			masked, rep := masking.MaskReport(read, s.table, s.masking(), conn.ID, "", 0)
			if conn.ID != "" {
				s.taintedBy(conn, rep, taint)
			}
			s.rememberIDs(conn.ID, masked)
			var out map[string]any
			_ = json.Unmarshal([]byte(compactJSON(masked)), &out)
			return out
		}
		v := map[string]any{"title": sec.Title, "family": sec.Family}
		if sec.Problem != nil {
			v["problem"] = "some of it could not be read"
		}
		var figures []map[string]any
		for _, f := range sec.Figures {
			fv := map[string]any{"label": f.Label, "value": f.Value}
			if f.Group != "" {
				fv["group"] = f.Group
			}
			switch {
			case f.Signs:
				fv["value"] = signsNotShown
			case tasks.IsNumber(f.Value) && (f.Was == "" || tasks.IsNumber(f.Was)):
				// A count, a share or an amount: a figure of a whole period names nobody.
				if f.Was != "" {
					fv["was"], fv["change"] = f.Was, f.Change
				}
			default:
				key := fieldKey(f.Label)
				fv["value"] = mask(map[string]any{key: f.Value})[key]
			}
			figures = append(figures, fv)
		}
		v["figures"] = figures
		var lists []map[string]any
		for _, l := range sec.Lists {
			cols := make([]string, len(l.Columns))
			for i, c := range l.Columns {
				cols[i] = fieldKey(c)
			}
			if sec.Conn == "" {
				// The People section's columns are a person's name, the system and the date.
				cols = []string{"name", "system", "date"}
			}
			// names are the fields the columns are masked as; counts, the ones whose numbers go as
			// they are.
			names, counts := slices.Clone(cols), make([]bool, len(cols))
			for i := range cols {
				if sec.Conn != "" && i < len(l.Fields) && l.Fields[i] != "" {
					names[i] = l.Fields[i]
					counts[i] = settings.Counts(names[i], conn.ID)
				}
			}
			rows := []map[string]any{}
			for _, row := range l.Rows {
				out := map[string]any{}
				// The row is masked as one record, so a text in it hides the names in every other
				// column. Columns that show fields of the same name are a list under that name.
				record := map[string]any{}
				at := map[int]int{}
				for i := range min(len(cols), len(row)) {
					if i < len(l.Signs) && l.Signs[i] {
						// Not masked, because even an empty value would say there are no signs.
						out[cols[i]] = signsNotShown
						continue
					}
					v := typed(row[i])
					if _, number := v.(float64); number && counts[i] {
						out[cols[i]] = v
						continue
					}
					switch have := record[names[i]].(type) {
					case nil:
						at[i], record[names[i]] = 0, v
					case []any:
						at[i], record[names[i]] = len(have), append(have, v)
					default:
						at[i], record[names[i]] = 1, []any{have, v}
					}
				}
				if len(record) > 0 {
					masked := mask(record)
					for i, n := range at {
						// A field that is never sent is left out whole, not value by value.
						if values, ok := masked[names[i]].([]any); ok && n < len(values) {
							out[cols[i]] = values[n]
						} else {
							out[cols[i]] = masked[names[i]]
						}
					}
				}
				rows = append(rows, out)
			}
			list := map[string]any{"label": l.Label, "columns": l.Columns, "rows": rows, "more": l.More}
			if l.Cut {
				list["note"] = "only the first rows: the system has more"
			}
			lists = append(lists, list)
		}
		v["lists"] = lists
		sections = append(sections, v)
	}
	return map[string]any{"title": r.Title, "period": r.Period, "before": r.Before, "sections": sections}
}

// signsNotShown stands for the signs of a spam sign-up in a report. The AI tool gets signs only
// with the field itself, when the person chose hints for it.
const signsNotShown = "not shown: the user can see it in the incentru app"

var notField = regexp.MustCompile(`[^\p{L}\p{N}]+`)

// fieldKey is the field name a label's values are masked under, such as "times_down".
func fieldKey(label string) string {
	if k := strings.Trim(notField.ReplaceAllString(strings.ToLower(label), "_"), "_"); k != "" {
		return k
	}
	return "value"
}

// typed is a shown value as a number when it is one, so masking treats it as a number.
func typed(v string) any {
	if f, err := strconv.ParseFloat(strings.ReplaceAll(v, ",", ""), 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
		return f
	}
	return v
}

// runResult is a run as a tool result for the AI tool, each step's output masked for its connection.
func (s *server) runResult(r *tasks.Run) map[string]any {
	conns, _ := s.usable()
	var taint *readInfo
	var steps []map[string]any
	carried := carries(r.Plan)
	for _, sys := range r.Plan.Systems {
		if sys.Things != nil {
			steps = append(steps, map[string]any{"id": sys.Steps[0].ID, "title": sys.StageTitle, "state": sys.Steps[0].State,
				"things": sys.Things.Of, "ended": sys.Things.Counts})
			continue
		}
		i := slices.IndexFunc(conns, func(c local.Connection) bool { return c.Name == sys.Conn })
		for _, st := range sys.Steps {
			for _, it := range st.Items {
				item := map[string]any{"id": it.ID, "title": st.Title, "state": it.State}
				if (sys.List != nil || sys.Watch || sys.Model != nil) && it.Out != nil {
					item["output"] = s.listShown(sys, r.Plan, conns, &taint)
				} else if carried[sys.Stage] {
					if it.Message != "" || it.Note != nil {
						item["message"] = "the user can see what happened in the incentru app"
					}
					if it.Out != nil {
						item["output"] = notShown
					}
				} else if i >= 0 {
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
						text, rep := s.maskOutput(&conns[i], raw, outputRecords)
						s.taintedBy(&conns[i], rep, &taint)
						item["output"] = asJSON(text)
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
	addCuts(out, r.Plan)
	s.addWaiting(out, r)
	switch {
	case r.State == tasks.RunRunning:
		out["note"] = "still running: read it later with task_result"
	case r.State == tasks.RunPaused:
		out["note"] = pausedNote
	case r.State == tasks.RunScheduled && r.Plan.MakesPasswords():
		out["at"] = r.At
		out["note"] = "the incentru app runs it at that time, and shows the user the first passwords there, once. " +
			"You are never given them. If the app is closed, ask the user to open it."
	case len(r.Made) > 0:
		out["note"] = "the first passwords it made are for the user only: they see them in the incentru app, or set new ones"
	}
	return withTaint(out, taint)
}

// addWaiting says how many messages of the run wait for the user.
func (s *server) addWaiting(out map[string]any, r *tasks.Run) {
	if n := r.HeldOf(); n > 0 {
		out["waiting_messages"] = fmt.Sprintf("%d not sent yet: only the user can send them, in the incentru app", n)
	}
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

// listShown is what a list or watch step gave, as the AI tool sees it, or why it does not.
func (s *server) listShown(sys *tasks.System, p *tasks.Plan, conns []local.Connection, taint **readInfo) any {
	out := s.listResult(sys, p, nil)
	if out == nil {
		return "not shown: the user can see it in the incentru app"
	}
	s.taintedByReads(p, conns, taint)
	return out
}

// taintedByReads is taintedBy for what a step made from the outputs of earlier ones.
func (s *server) taintedByReads(p *tasks.Plan, conns []local.Connection, taint **readInfo) {
	for _, t := range p.Tables {
		if t.File != "" && *taint == nil {
			*taint = &readInfo{conn: t.File, outside: true, rep: masking.Report{Written: 1}}
		}
		// Its rows are not in the plan: any of them can have a text somebody else wrote.
		if i := slices.IndexFunc(conns, func(c local.Connection) bool { return c.Name == t.Conn }); i >= 0 {
			s.taintedBy(&conns[i], masking.Report{Written: 1}, taint)
		}
	}
	for _, sys := range p.Systems {
		i := slices.IndexFunc(conns, func(c local.Connection) bool { return c.Name == sys.Conn })
		if i < 0 {
			continue
		}
		for _, st := range sys.Steps {
			for _, it := range st.Items {
				if it.Out == nil || *taint != nil {
					continue
				}
				if _, rep, err := s.maskView(&conns[i], []byte(compactJSON(it.Out)), view{}); err == nil {
					s.taintedBy(&conns[i], rep, taint)
				}
			}
		}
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
