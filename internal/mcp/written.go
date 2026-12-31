// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/sessions"
	"github.com/InCentru/incentru/internal/tasks"
)

// A job is a task an AI tool writes, in the format of the tasks people make themselves. The AI
// tool may only run one that picks by what it can see: what is picked would otherwise tell it a
// value it is not given. See docs/security-model.md.

// writtenWaits is why a change waits when it is part of a job an AI tool wrote.
const writtenWaits = "a job an AI tool writes always waits until the user approves it in the app"

// userSees is what the AI tool reads of a failure whose words could hold a value it is not given.
const userSees = "the user can see what happened in the incentru app"

// handedBack is the answer for a task the user handed over and the AI tool sent back changed.
const handedBack = "The user now sees in incentru what this changes, and keeps it or not. Nothing was read or run. To change it once more, send the whole job again."

// noValuesKept is the answer for a job with a placeholder where the owner's no_reveal lock keeps no
// value behind one: the job would be kept with it.
const noValuesKept = `Not run: this machine keeps no value behind a placeholder, so a job cannot hold one. Nothing was read or changed. ` +
	`For a detail of a step, let the job ask for it: "inputs":[{"key":"who","label":"Who","type":"text"}] in the job, {"ask":"who"} in the step, ` +
	`and the placeholder in ` + "`inputs`" + ` of run_task.`

// passwordInMessage is the answer for a job that lets a password into a message.
const passwordInMessage = "Not run: only the user can let a message hold a password, in the incentru app. Leave passwords out of the message. " +
	"Better: the password is given by phone or in person, or the system asks for a new one at the first sign-in. Nothing was read or changed."

// writeExample is a job of version 2 that makes what is missing and changes what is there.
const writeExample = `{"version":2,"name":"Groups from a file","steps":[
 {"key":"rows","system":"files","action":"rows","input":{"file":{"always":"groups.csv"}}},
 {"key":"groups","each":{"step":"rows","list":"rows","steps":[
  {"key":"find","system":"dir","action":"search","input":{"filter":{"text":"(cn={item.name})"}}},
  {"key":"make","system":"dir","action":"add","if":[{"from":{"step":"find","value":"rows.dn"},"is":"empty"}],"input":{"dn":{"text":"cn={item.name},ou=groups,dc=example,dc=org"},"object_class":{"always":["groupOfNames"]}}},
  {"key":"change","system":"dir","action":"modify","if":[{"from":{"step":"find","value":"rows.dn"},"is":"not_empty"}],"input":{"dn":{"from":{"step":"find","value":"rows.dn"}},"changes":{"formula":"{'description': {'op': 'replace', 'values': [item.about]}}"}}}]}}],
 "results":{"groups":["item.name","ended"]}}`

// writeFormat explains the format of a job. It is sent only when asked for.
const writeFormat = `Send the job as ` + "`job`" + ` to run_task:
{"name":"Remove spam sign-ups","steps":[
 {"key":"list","system":"site","action":"list_users","input":{"registered_after":{"days_ago":30}}},
 {"key":"remove","system":"site","action":"remove_user",
  "each":{"step":"list","list":"users","where":[{"field":"username","is":"looks","value":["random","number"]}]},
  "input":{"user_id":{"item":"user_id"},"reason":{"always":"spam"}}}],
 "results":{"list":["user_id"]}}
- system: a connection's name. Steps run in order; a failure ends the job.
- Each input has one source: {"always": a value or placeholder}; {"days_ago": n}, a date that many days back; {"from":{"step":"list","value":"users.email","take":"first" or "all"}}, from an earlier step; {"item": a field}, in a step with each.
- inputs: what the job asks for at each run, used as {"ask":"role"}: "inputs":[{"key":"person","label":"Whose role","required":true},{"key":"role","label":"New role","type":"choice"}]. Types: text, number, yes_no, date, list, choice (the options are the action's). Leave type out for a detail in by_name: the person or thing (a channel) is then given by name. To try the job, give them in ` + "`inputs`" + ` of run_task.
- A script over a file of rows becomes a job for one row: an input for each column it uses, its key the column's name, read with ask, not item; no table, no each. incentru takes the file and runs the job for every row. A detail that takes several values gets a list input. To run a step for each value, use a table with a list column.
- each runs the step once for each thing in a list an earlier step gave, at most 200. where: all conditions must hold, a list as value means any of them. is: is, is_not, contains, contains_not, starts_with, ends_with, empty, not_empty (no value), more_than, less_than, newer_than_days, older_than_days (a number), looks ("number", "random", "word and number", "word", "promotional word"), mail_domain ("public", "disposable", "own"; for an email address). A fact (a field of input facts) that is null is not known: only empty fits.
- A field in hidden comes to you as placeholders. from and item may use it; a condition on it makes the job one that only the user can run, except looks and mail_domain on a field in hints.
- results: the fields you get back, by step; [] is all. Without it you get the last step's.
With "version":2 a job can decide and compute:
` + writeExample + `
- if: the step runs when all conditions hold. Each has from, item or ask, with is and value as in where.
- {"text":"Hello {item.name}"}, a text with values: {item.field}, {steps.key.field}, {ask.key}, {today}. In an LDAP filter or dn they are escaped.
- {"formula":"plain(lower(item.first + '.' + ask.last))"} is CEL over item, steps, ask and today, with lower, upper, capital, plain (no accent), trim, first(text, 3), part(text, from, to), split, join, replace, number, size, day(date, 7) and date(date, '%d.%m.%Y').
- each.steps: several steps for each thing in a list, at most 10,000. It gives {"item", "ended", "steps"} for each; ended is made, changed, already, read, left_out, failed or check. A failure does not stop the others. A step in it can go through a list of the thing: {"step":"groups","list":"item.members"}.
- A step can work on a list, with no action: {"key":"sales","list":{"step":"find","list":"users","do":"filter","where":[{"field":"title","is":"is","value":"Sales"}]}}. do: filter (where, fixed values), sort (by, down), keep (fields), unique (by), group (by), total (by, add), lookup (by, "in": {"step","list","by"}, as). It gives {"items","count"}.
- {"do":"compare","first":{"table":"staff","by":"login"},"second":{"step":"list","list":"users","by":"uid"},"fields":["title"]}: compare (by/formula, fields) gives only_first, only_second (item.uid), different, same (item.first.uid) and counts. To act on only_second, set stop_if.
- tables: read whole before the first step, up to 50,000 rows each: "tables":[{"key":"staff","label":"Staff","id":"login","columns":[{"key":"login","label":"Login","name":"uid","required":true}],"from":{"system":"site","action":"list_users","list":"users"}}]. name is the action's field, type text, number, yes_no, date or list (several values, split at line ends, commas and semicolons), id the column that names a row. A table without from takes the rows of a file the user gives. "table":"staff" stands for "step" and "list" in each, list and in.
- "stop_if":[{"more_than":20,"of":"removed"},{"more_than_percent":10}] asks the user before the job changes more; of is made, changed, turned_off or removed.
- "messages":{"welcome":{"name":"Welcome","language":"en","texts":{"en":{"subject":"Hello {item.first}","text":"...","html":"optional"}}}}: a mail, sent by a step with "message":{"use":"welcome"}. "language":{"item":"lang"} beside use picks the text; "hold":true: the user sends each. No passwords.
- from without take needs one value: a search that finds two changes neither.
- A hidden field may go whole into a text or detail. An order, sum or formula that looks into it, or matching it with a plain field or by more than fixed text, leaves the job to the user.
- Answer "checking": make the same call again.
Reads run at once. A job that changes something waits for the user's one approval. dry_run shows how many things it picks. With rows it tries up to 20 made-up ones: "rows":[{"name":"Sales","members":"ana;ion"}]. The user can keep the job: write it for next time too: days_ago, not a date; conditions, not ids.`

// maxWrite is the most actions one call asks the format for.
const maxWrite = 12

// writeModel explains the step that asks a model. Only a user with a model connected gets it.
const writeModel = `A step {"key":"sort","system":"model","ask_model":{"question":"What is it about?","look_at":[{"name":"Subject","value":{"item":"subject"}}],"choose":[{"value":"access"},{"value":"device"}]}} asks a model the user connected; instead of choose: "fields":[{"key","label","kind"}] or "write":{"most":800}. It gives answer, or the fields. Not sure: the thing is left alone, ended is not_sure. Only the user can run such a job.`

// describeWriting is the format of a job, with what each of the actions, named
// "<connection>/<action>", takes and gives.
func (s *server) describeWriting(ctx context.Context, list []any) (any, error) {
	if len(list) > maxWrite {
		return nil, invalid("ask for at most %d actions at a time", maxWrite)
	}
	tools, err := s.tools()
	if err != nil {
		return nil, err
	}
	conns, err := s.cfg.Tasks.Conns(ctx)
	if err != nil {
		return nil, err
	}
	actions, missing := map[string]any{}, []string{}
	for _, v := range list {
		name, _ := v.(string)
		conn, action, _ := strings.Cut(name, "/")
		i := slices.IndexFunc(tools, func(t tool) bool {
			return t.conn != nil && t.conn.Name == conn && t.action.Key == action && t.blocked == ""
		})
		j := slices.IndexFunc(conns, func(c tasks.Conn) bool { return c.Name == conn })
		if i < 0 || j < 0 {
			missing = append(missing, name)
			continue
		}
		t := tools[i]
		_, does := actionText(t)
		a := map[string]any{"input": t.schema["properties"].(map[string]any)["input"]}
		if does != "" {
			a["description"] = does
		}
		if !t.readOnly {
			a["changes"] = true
		}
		if m := conns[j].Module(); m != nil {
			maps.Copy(a, s.gives(conns[j], m.Actions[action]))
			if names := byName(m.Actions[action]); len(names) > 0 {
				a["by_name"] = names
			}
		}
		actions[name] = a
	}
	res := map[string]any{"format": writeFormat, "actions": actions}
	if slices.ContainsFunc(conns, tasks.Conn.AsModel) {
		res["ask_model"] = writeModel
	}
	if len(missing) > 0 {
		res["not_found"] = strings.Join(missing, ", ") + ": write connection/action, as `connections` lists them"
	}
	return textResult(compactJSON(res), false), nil
}

// byName are the details of an action's input that take a person or a thing, which a job can ask for
// by its name.
func byName(a *contract.Action) []string {
	if a == nil {
		return nil
	}
	props, _ := a.InputSchema["properties"].(map[string]any)
	var out []string
	for _, k := range slices.Sorted(maps.Keys(props)) {
		if p, _ := props[k].(map[string]any); len(contract.PropertyKinds(p)) > 0 && p[contract.WordWithin] == nil {
			out = append(out, k)
		}
	}
	return out
}

// gives says what an action gives, by the list each field stands in, and which fields the AI tool
// gets as placeholders.
func (s *server) gives(c tasks.Conn, a *contract.Action) map[string]any {
	outs := tasks.Outputs(a)
	if len(outs) == 0 {
		return map[string]any{"gives": "not described: run it once to see its fields"}
	}
	fields, lists := []string{}, map[string][]string{}
	var hidden, hints []string
	for _, o := range outs {
		if o.Many {
			if lists[o.List] == nil {
				lists[o.List] = []string{}
			}
			if field := strings.TrimPrefix(strings.TrimPrefix(o.Path, o.List), "."); field != "" {
				lists[o.List] = append(lists[o.List], field)
			}
		} else {
			fields = append(fields, o.Path)
		}
		switch {
		case s.visible(c.ID, o.Path, o.Number):
		case s.cfg.Masking.Rule(lastKey(o.Path), c.ID) == masking.Hints:
			hints = append(hints, o.Path)
			hidden = append(hidden, o.Path)
		default:
			hidden = append(hidden, o.Path)
		}
	}
	// A list whose things are not described is named, so that it can be asked for whole.
	props, _ := a.OutputSchema["properties"].(map[string]any)
	more := []string{}
	for _, k := range slices.Sorted(maps.Keys(props)) {
		p, _ := props[k].(map[string]any)
		if p["type"] == "array" && lists[k] == nil {
			lists[k] = []string{}
		}
		if items, _ := p["items"].(map[string]any); items["additionalProperties"] == true {
			more = append(more, k)
		}
	}
	out := map[string]any{}
	if len(more) > 0 {
		out["also_gives"] = "each thing in " + strings.Join(more, " and ") + " also has the fields the input asks for by name"
	}
	if len(fields) > 0 {
		out["gives"] = fields
	}
	if len(lists) > 0 {
		out["gives_lists"] = lists
	}
	if len(hidden) > 0 {
		out["hidden"] = hidden
	}
	if len(hints) > 0 {
		out["hints"] = hints
	}
	return out
}

func lastKey(path string) string { return path[strings.LastIndex(path, ".")+1:] }

// visible says the AI tool gets every value at the path in what an action of the connection gives.
func (s *server) visible(conn, path string, number bool) bool {
	field := lastKey(path)
	ok := s.cfg.Masking.PathVisible(path, conn, number)
	if parents := strings.TrimSuffix(path, "."+field); !ok && s.checkedFields != nil && (parents == path || !s.never(conn, parents)) {
		f := fieldRef{conn, strings.ToLower(field)}
		if !slices.Contains(*s.checkedFields, f) {
			*s.checkedFields = append(*s.checkedFields, f)
		}
	}
	return ok
}

// never says some part of the path is never given to an AI tool.
func (s *server) never(conn, path string) bool {
	return slices.ContainsFunc(strings.Split(path, "."), func(k string) bool {
		return s.cfg.Masking.Rule(k, conn) == masking.Never
	})
}

// picksHidden says a step of the task picks by a field the AI tool gets as a placeholder, with a
// condition or with a filter of the step's own task that is filled in already. What such a task
// does would tell the AI tool about the values, so only the user runs it.
func (s *server) picksHidden(d tasks.Def) bool {
	if s.fillsHidden(d) {
		return true
	}
	if d.Version2() {
		return s.tellsHidden(d, nil)
	}
	for _, st := range d.Stages {
		if st.Each == nil {
			continue
		}
		src := stageOf(d, st.Each.Step)
		if src == nil {
			return true
		}
		conn := src.Def.Parts[0].Conn.ID
		for _, w := range st.Each.Where {
			path := joined(st.Each.List, w.Field)
			if s.visible(conn, path, isNumber(src.Def.ActionOf(), path)) {
				continue
			}
			look := w.Is == contract.WhereLooks || w.Is == contract.WhereMailDomain
			if !look || s.never(conn, path) || s.cfg.Masking.Rule(lastKey(path), conn) != masking.Hints {
				return true
			}
		}
	}
	return false
}

func joined(list, field string) string {
	if list == "" {
		return field
	}
	return list + "." + field
}

func isNumber(a *contract.Action, path string) bool {
	return slices.ContainsFunc(tasks.Outputs(a), func(o tasks.Output) bool { return o.Path == path && o.Number })
}

// stageOf is the stage with the key, when it runs an action that is here.
func stageOf(d tasks.Def, key string) *tasks.Stage {
	for i, st := range d.Stages {
		if st.Key == key && len(st.Def.Parts) > 0 {
			return &d.Stages[i]
		}
	}
	return nil
}

// onlyUser is the answer for a task that picks by a hidden field. It is the same whatever the
// systems hold.
func (s *server) onlyUser(d tasks.Def) map[string]any {
	what, where := "task", " in the incentru app"
	if d.Written != nil {
		what = "job"
		if link := s.taskLink(d.ID); link != "" {
			where = " here: " + link + s.place("task")
		}
	}
	return refuse(sessions.WhyInput, "Not run: this "+what+" picks by a value that is hidden from you, so only the user can run it. "+
		"Nothing was read or changed. They find it"+where)
}

func (s *server) taskLink(id string) string {
	if s.cfg.TaskLink == nil {
		return ""
	}
	return s.cfg.TaskLink(id)
}

// writeJob checks a job the AI tool sent and keeps it, and returns the arguments that run it. The
// answer, when there is one, is given in place of running it. Nothing is read from a system.
func (s *server) writeJob(ctx context.Context, args map[string]any) (run, answer map[string]any, err error) {
	store := s.cfg.Tasks.Written()
	if store == nil {
		return nil, refuse(sessions.WhyInput, "Not run: this machine cannot keep a job. Call the tools of its actions one by one instead."), nil
	}
	if args["task"] != nil {
		return nil, nil, invalid("give `task` or `job`, not both")
	}
	job, ok := args["job"].(map[string]any)
	if text, isText := args["job"].(string); isText {
		dec := json.NewDecoder(strings.NewReader(text))
		dec.UseNumber()
		err := dec.Decode(&job)
		if ok = err == nil; !ok && strings.HasPrefix(strings.TrimSpace(text), "{") {
			return nil, nil, invalid("%s", brokenJob(text, err))
		}
	}
	if !ok {
		return nil, nil, invalid("job is an object: `tasks` with `write` explains it")
	}
	sum := sha256.Sum256([]byte(compactJSON(job)))
	w := tasks.Written{AITool: aiTool(s.client), Session: s.session, Time: time.Now(), Sent: hex.EncodeToString(sum[:])}
	for _, x := range store.List() {
		// The same job sent again is told by what was sent: comparing the values behind its
		// placeholders would tell the AI tool which of them are equal.
		if x.Session == w.Session && x.Sent == w.Sent {
			w.ID, w.Runs, w.Days, w.SavedAs, w.Dismissed = x.ID, x.Runs, x.Days, x.SavedAs, x.Dismissed
		}
	}
	job = maps.Clone(job)
	if err = s.scriptFields(job); err != nil {
		return nil, nil, err
	}
	if w.Results, err = resultsOf(job["results"]); err != nil {
		return nil, nil, err
	}
	delete(job, "results")
	if name, _ := job["name"].(string); strings.TrimSpace(name) == "" {
		job["name"] = "Job"
	}
	t, err := contract.ReadOwnTask([]byte(compactJSON(job)))
	if err != nil {
		return nil, nil, invalid("the job: %s", strings.TrimPrefix(err.Error(), "the file cannot be read as a task: "))
	}
	conns, err := s.cfg.Tasks.Conns(ctx)
	if err != nil {
		return nil, nil, err
	}
	tasks.Complete(&t, conns)
	if err := contract.CheckOwnTask(t); err != nil {
		return nil, nil, invalid("the job: %s", err)
	}
	for _, m := range t.Messages {
		if m.Passwords {
			return nil, refuse(sessions.WhyInput, passwordInMessage), nil
		}
	}
	for k := range w.Results {
		if !slices.ContainsFunc(t.Steps, func(x contract.OwnStep) bool { return x.Key == k }) {
			return nil, nil, invalid("the job: results names %q, which is not a step", k)
		}
	}
	d, err := s.cfg.Tasks.OwnDef(ctx, t)
	if err != nil {
		return nil, nil, err
	}
	if refusal := s.checkTaskIDs(d, nil, args); refusal != nil {
		return nil, refusal, nil
	}
	if s.cfg.Caller == nil && t.Script != nil && t.Script.ID != "" {
		if of := s.scriptStore().Find(t.Script.ID); len(of) == 1 && of[0].Words != "" {
			w.For = t.Script.ID
		}
	}
	// What the user handed over only goes back to them, to keep or not: it is not run here, so what
	// it takes from one system to another is theirs to decide, as in every task they make.
	if w.For == "" {
		if answer, err = s.mayUse(d); answer != nil || err != nil {
			return nil, answer, err
		}
	}
	tokens := masking.Tokens(compactJSON(job))
	if answer := s.refuseUnknown(tokens); answer != nil {
		return nil, answer, nil
	}
	w.Filled = len(tokens)
	if w.Filled > 0 && s.cfg.Locks.NoReveal {
		return nil, refuse(sessions.WhyLock, noValuesKept), nil
	}
	tells := d.Version2() && s.tellsHidden(d, nil)
	if t, w.OnlyUser, answer, err = s.fillJob(t, d); answer != nil || err != nil {
		return nil, answer, err
	}
	// Conditions filled from placeholders always stay user-only. A field rule
	// can instead be checked again at run time, on the saved definition, and so
	// can one over rows that are given for each run: the AI tool may read its own.
	if tells && !w.OnlyUser && (w.Filled > 0 || len(d.GivenTables()) == 0) {
		w.OnlyUser = len(s.fixes(func(p *server) bool { return p.picksHidden(d) })) == 0
	}
	if contract.CheckOwnTask(t) != nil {
		return nil, nil, invalid("the job: a value behind a placeholder cannot be used where it stands")
	}
	if d, err = s.cfg.Tasks.OwnDef(ctx, t); err != nil {
		return nil, nil, err
	}
	if found := wordsOf(d); len(found) > 0 {
		problems := make([]string, len(found))
		for i, p := range found {
			problems[i] = p.Map(s.table.HideKnown).English()
		}
		return nil, nil, invalid("the job cannot run as it is. %s", strings.Join(problems, " "))
	}
	if w.ID == "" && t.Script != nil && t.Script.ID != "" {
		for _, prior := range store.List() {
			if prior.Session == w.Session && prior.Runs == 0 && prior.SavedAs == "" && !prior.Dismissed && (prior.For == t.Script.ID || prior.Task.Script != nil && prior.Task.Script.ID == t.Script.ID) {
				w.ID = prior.ID
				break
			}
		}
	}
	if w.For != "" {
		t.Script = nil
	}
	w.Task = t
	if w, err = store.Save(w); err != nil {
		return nil, nil, err
	}
	if w.For != "" {
		answer := textResult(handedBack, false)
		s.comparisonNotes(answer, d)
		return nil, answer, nil
	}
	run = map[string]any{"task": tasks.PrefixWritten + w.ID}
	for _, k := range []string{"inputs", "steps", "dry_run", "at", "rows"} {
		if args[k] != nil && args[k] != false {
			run[k] = args[k]
		}
	}
	return run, nil, nil
}

// comparisonNotes tells the AI tool what is probably not meant in the job, such as a value from the wrong
// side of a comparison.
func (s *server) comparisonNotes(answer map[string]any, d tasks.Def) {
	for _, warning := range d.AllWarnings() {
		addNote(answer, warning.InStep().Map(s.table.HideKnown).English())
	}
}

// wordsOf says why d cannot run.
func wordsOf(d tasks.Def) []i18n.Msg {
	if len(d.Problems) == 0 && d.Problem != nil {
		return []i18n.Msg{*d.Problem}
	}
	return d.Problems
}

// resultsOf reads which fields of which steps the AI tool wants back.
func resultsOf(v any) (map[string][]string, error) {
	if v == nil {
		return nil, nil
	}
	bad := invalid("the job: results is an object from a step's key to a list of its fields")
	m, ok := v.(map[string]any)
	if !ok {
		return nil, bad
	}
	out := map[string][]string{}
	for k, x := range m {
		list, ok := x.([]any)
		if !ok {
			return nil, bad
		}
		out[k] = []string{}
		for _, f := range list {
			name, ok := f.(string)
			if !ok {
				return nil, bad
			}
			out[k] = append(out[k], name)
		}
	}
	return out, nil
}

// maskResult is what a step gave as the AI tool reads it, with only the fields it asked for: a
// name in the answer itself, or one of the things in a list there, alone or after the list's own
// ("total", "email", "users.email").
func (s *server) maskResult(conn *local.Connection, raw []byte, fields []string) (string, masking.Report, error) {
	read, err := decode(raw)
	answer, ok := read.(map[string]any)
	if lists := listsIn(read, nil); err == nil && ok && len(lists) > 0 && len(fields) > 0 {
		keep, inLists, whole := map[string]bool{}, []string{}, false
		for _, f := range fields {
			if _, there := answer[f]; there {
				keep[f] = true
				whole = whole || slices.ContainsFunc(lists, func(l listAt) bool { return l.objects && l.path[0] == f })
				continue
			}
			name := f
			for _, l := range lists {
				in, dotted := strings.CutPrefix(f, strings.Join(l.path, ".")+".")
				if !dotted {
					in = f
				}
				if slices.Contains(fieldsOf(l.items), in) {
					name, keep[l.path[0]] = in, true
				}
			}
			inLists = append(inLists, name)
		}
		if whole {
			inLists = nil // one of the lists is wanted as it is, and a choice of fields is for all of them
		}
		// It is masked whole, as what stands beside a value can say what it is.
		out, rep, err := s.maskLists(conn, read, view{fields: inLists})
		if err != nil {
			return "", rep, err
		}
		if m, ok := out.(map[string]any); ok {
			maps.DeleteFunc(m, func(k string, _ any) bool { return !keep[k] })
		}
		s.rememberIDs(conn.ID, out)
		return compactJSON(out), rep, nil
	}
	return s.maskView(conn, raw, view{fields: fields})
}

// mayUse checks, before anything is read, what the job's steps take from earlier ones: a field
// that is never given to an AI tool is not used, and a hidden one goes to another connection only
// where the user allowed a flow of its kind.
func (s *server) mayUse(d tasks.Def) (map[string]any, error) {
	data, err := s.cfg.Load()
	if err != nil {
		return nil, err
	}
	if d.Version2() {
		return s.mayUse2(d, data, false), nil
	}
	for _, st := range d.Stages {
		for _, k := range slices.Sorted(maps.Keys(st.Input)) {
			v := st.Input[k]
			from, path := "", ""
			switch {
			case v.From != nil:
				from, path = v.From.Step, v.From.Value
			case v.Item != "" && st.Each != nil:
				from, path = st.Each.Step, joined(st.Each.List, v.Item)
			default:
				continue
			}
			src := stageOf(d, from)
			if src == nil {
				continue // the step has a problem of its own
			}
			conn := src.Def.Parts[0].Conn
			if s.never(conn.ID, path) {
				return refuse(sessions.WhyInput, fmt.Sprintf("Not run: %s of the step %q is never given to an AI tool, so a job cannot use it. Nothing was changed.", path, from)), nil
			}
			if s.visible(conn.ID, path, isNumber(src.Def.ActionOf(), path)) {
				continue
			}
			kind := s.kind(lastKey(path), conn.ID)
			for _, p := range st.Def.Parts {
				if p.Conn.ID != conn.ID && !data.FlowAllowed(conn.ID, p.Conn.ID, kind) {
					return refused(data, p.Conn.Name, []masking.Stopped{{Token: path, Kind: kind, From: []string{conn.ID}}}), nil
				}
			}
		}
	}
	return nil, nil
}

// kind is the kind of the placeholder a value of the field gets.
func (s *server) kind(field, conn string) string {
	kind, class := s.cfg.Masking.Kind(field, conn), s.cfg.Masking.Class(field, conn).Class
	switch {
	case class == masking.FreeText:
		return "text"
	case kind == "value" && class == masking.Identifier:
		return "id"
	}
	return kind
}

// fillJob fills in the job's placeholders: a value for the connections its step runs on, as in any
// call, and the words and conditions for the user, who reads the job in the app. onlyUser says a
// condition compares with a placeholder.
func (s *server) fillJob(t contract.OwnTask, d tasks.Def) (out contract.OwnTask, onlyUser bool, answer map[string]any, err error) {
	conns, err := s.usable()
	if err != nil {
		return t, false, nil, err
	}
	reveal := func(st tasks.Stage, v any) (any, map[string]any, error) {
		out := v
		for _, p := range st.Def.Parts {
			i := slices.IndexFunc(conns, func(c local.Connection) bool { return c.ID == p.Conn.ID })
			if i < 0 {
				return nil, refuse(sessions.WhyInput, "Not run: "+p.Conn.Name+" cannot be used here. Nothing was changed."), nil
			}
			filled, refusal, _, err := s.reveal(&conns[i], v)
			if err != nil || refusal != nil {
				return nil, refusal, err
			}
			out = plainNumbers(filled)
		}
		return out, nil, nil
	}
	words := func(text string, most int) string {
		full, _ := s.table.Reveal(text).(string)
		if len([]rune(full)) > most {
			return text
		}
		return full
	}
	if t.Script != nil {
		t.Script.Name = words(t.Script.Name, 200)
	}
	for i, x := range t.LeftOut {
		t.LeftOut[i].What = words(x.What, 200)
		t.LeftOut[i].Why = words(x.Why, 200)
	}
	t.Name, t.Description = words(t.Name, contract.MaxOwnName), words(t.Description, contract.MaxOwnDescription)
	t.Inputs, t.Steps = slices.Clone(t.Inputs), slices.Clone(t.Steps)
	for i, in := range t.Inputs {
		t.Inputs[i].Label = words(in.Label, contract.MaxOwnLabel)
	}
	// A step inside a list comes after the step of the list, which can have the same key.
	stages := map[string]tasks.Stage{}
	for _, st := range d.AllStages() {
		stages[st.Key] = st
	}
	where := func(list []contract.OwnWhere) []contract.OwnWhere {
		list = slices.Clone(list)
		for j, w := range list {
			if full := s.table.Reveal(w.Value); !reflect.DeepEqual(full, w.Value) {
				onlyUser = true
				list[j].Value = plainNumbers(full)
			}
		}
		return list
	}
	details := func(key string, input map[string]contract.OwnValue) (map[string]contract.OwnValue, error) {
		st, in := stages[key], maps.Clone(input)
		for k, v := range in {
			var err error
			switch {
			case v.Formula != "":
				if len(masking.Tokens(v.Formula)) > 0 {
					return in, invalid("the job: a formula cannot hold a placeholder: use a text, or let the job ask for the value")
				}
			case v.Text != "":
				if v.Text, answer, err = fillText(v.Text, st.QueryOf(k), func(tok string) (any, map[string]any, error) { return reveal(st, tok) }); err != nil || answer != nil {
					return in, err
				}
				in[k] = v
			case v.Always != nil:
				if v.Always, answer, err = reveal(st, v.Always); err != nil || answer != nil {
					return in, err
				}
				in[k] = v
			case v.Ask != "":
				j := slices.IndexFunc(t.Inputs, func(x contract.OwnInput) bool { return x.Key == v.Ask })
				if t.Inputs[j].Default == nil {
					continue
				}
				for _, tok := range masking.Tokens(compactJSON(t.Inputs[j].Default)) {
					if s.table.Reveal(tok) != any(tok) {
						return in, invalid("the job: a default cannot hold a placeholder: give the value with always")
					}
				}
			}
		}
		return in, nil
	}
	t.Tables = slices.Clone(t.Tables)
	for i, tb := range t.Tables {
		tb.Label, tb.Columns = words(tb.Label, contract.MaxOwnLabel), slices.Clone(tb.Columns)
		for j, c := range tb.Columns {
			tb.Columns[j].Label = words(c.Label, contract.MaxOwnLabel)
		}
		if tb.From != nil {
			from := *tb.From
			if from.Input, err = details(tb.Key, from.Input); err != nil || answer != nil {
				return t, false, answer, err
			}
			tb.From = &from
		}
		t.Tables[i] = tb
	}
	t, err = t.EditSteps(func(step *contract.OwnStep) error {
		if answer != nil {
			return nil
		}
		if step.AskModel != nil && len(masking.Tokens(compactJSON(step.AskModel))) > 0 {
			return invalid("the job: a question to a model cannot hold a placeholder: give the value in look_at, from the step that reads it")
		}
		in, err := details(step.Key, step.Input)
		if err != nil || answer != nil {
			return err
		}
		step.Input, step.If = in, slices.Clone(step.If)
		for j, c := range step.If {
			if full := s.table.Reveal(c.Value); !reflect.DeepEqual(full, c.Value) {
				onlyUser = true
				step.If[j].Value = plainNumbers(full)
			}
		}
		if step.List != nil {
			list := *step.List
			for _, x := range list.Lists() {
				if len(masking.Tokens(x.Formula)) > 0 {
					return invalid("the job: a formula cannot hold a placeholder: use a text, or let the job ask for the value")
				}
			}
			list.Where = where(list.Where)
			step.List = &list
		}
		if step.Each != nil {
			each := *step.Each
			each.Where = where(each.Where)
			step.Each = &each
		}
		return nil
	})
	if err != nil || answer != nil {
		return t, false, answer, err
	}
	if t.Messages, answer, err = s.fillMessages(t, stages, words, reveal); err != nil || answer != nil {
		return t, false, answer, err
	}
	return t, onlyUser, nil, nil
}

// fillMessages fills in the placeholders in the words of the job's messages: each must be allowed for
// every system a step sends the message through.
func (s *server) fillMessages(t contract.OwnTask, stages map[string]tasks.Stage, words func(string, int) string,
	reveal func(tasks.Stage, any) (any, map[string]any, error)) (map[string]contract.OwnMessage, map[string]any, error) {
	out := maps.Clone(t.Messages)
	for key, m := range out {
		var through []tasks.Stage
		t.Walk(func(x contract.OwnStep, _ int) {
			if x.Message != nil && x.Message.Use == key {
				through = append(through, stages[x.Key])
			}
		})
		fill := func(tok string) (any, map[string]any, error) {
			var v any = tok
			for _, st := range through {
				var answer map[string]any
				var err error
				if v, answer, err = reveal(st, tok); err != nil || answer != nil {
					return nil, answer, err
				}
			}
			return v, nil, nil
		}
		m.Name, m.Texts = words(m.Name, contract.MaxOwnName), maps.Clone(m.Texts)
		for lang, w := range m.Texts {
			for _, part := range []struct {
				text  *string
				query string
			}{{&w.Subject, ""}, {&w.Text, ""}, {&w.HTML, tasks.QueryHTML}} {
				full, answer, err := fillText(*part.text, part.query, fill)
				if err != nil || answer != nil {
					return nil, answer, err
				}
				*part.text = full
			}
			m.Texts[lang] = w
		}
		out[key] = m
	}
	return out, nil, nil
}

// plainNumbers is v as JSON gives it: its numbers as float64.
func plainNumbers(v any) any {
	var out any
	if json.Unmarshal([]byte(compactJSON(v)), &out) != nil {
		return v
	}
	return out
}

// seen is what the AI tool may see of what an action of the connection gave: its masked copy.
func (s *server) seen(conn string, out any) any {
	id := conn
	if data, err := s.cfg.Load(); err == nil {
		for _, c := range data.Connections {
			if c.Name == conn {
				id = c.ID
				break // a file with the same name comes after the connections
			}
		}
	}
	return plainNumbers(s.copyFor(id, out))
}

// copyFor masks out, an output of the connection, whole. The values it hides are then known in
// every later answer.
func (s *server) copyFor(conn string, out any) any {
	ms := s.masking()
	ms.Summarizer, ms.MarkText = nil, false
	read, err := decode([]byte(compactJSON(out)))
	if err != nil {
		return nil
	}
	return masking.Mask(read, s.table, ms, conn, "", 0)
}

// carry says whether a value an earlier step of a job gave may go to connection to, as if the AI
// tool had passed on what it sees of it.
func (s *server) carry(to string, real, seen any) bool {
	if reflect.DeepEqual(real, seen) {
		return true
	}
	data, err := s.cfg.Load()
	if err != nil {
		return false
	}
	i := slices.IndexFunc(data.Connections, func(c local.Connection) bool { return c.Name == to })
	if i < 0 {
		return false
	}
	if m, ok := seen.(map[string]any); ok {
		if seen = m["value"]; seen == nil {
			seen = m["text"]
		}
	}
	full, stopped := s.table.RevealFor(seen, data.Connections[i].ID, data.FlowAllowed)
	if len(stopped) > 0 {
		return false
	}
	if text, ok := real.(string); ok {
		got, _ := full.(string)
		if n, ok := full.(json.Number); ok {
			got = n.String() // a number a step takes as text, such as an id
		}
		clean, _ := masking.CleanText(text)
		return got == text || got == clean
	}
	return bytes.Equal([]byte(compactJSON(full)), []byte(compactJSON(real)))
}

// learn masks what every step gave, also what is not sent, so that a value a step moved into a
// field that is sent as it is comes back as its placeholder.
func (s *server) learn(p *tasks.Plan) {
	for _, sys := range p.Systems {
		if sys.List != nil || sys.Watch || sys.Model != nil {
			continue // it gives what earlier steps gave, or findings that are hidden whole
		}
		for _, st := range sys.Steps {
			for _, it := range st.Items {
				if it.Out != nil {
					s.copyFor(sys.ConnID, it.Out)
				}
			}
		}
	}
}

// catchUp is learn for the jobs that went on after their call was answered.
func (s *server) catchUp() {
	if len(s.going) == 0 || s.catching {
		return
	}
	s.catching = true
	defer func() { s.catching = false }()
	s.going = slices.DeleteFunc(s.going, func(id string) bool {
		r, err := s.cfg.Tasks.Get(id)
		if err != nil {
			return errors.Is(err, tasks.ErrNotFound)
		}
		s.learn(r.Plan)
		return r.Over()
	})
}

// jobResult is a job's plan, or its run r, as a tool result: how each step went and how many things
// it did, and of what the steps gave only what the job asked for.
func (s *server) jobResult(p *tasks.Plan, r *tasks.Run, results map[string][]string) map[string]any {
	s.learn(p)
	conns, _ := s.usable()
	last := ""
	for _, sys := range p.Systems {
		last = sys.Stage
	}
	var taint *readInfo
	steps := []map[string]any{}
	for _, sys := range p.Systems {
		i := slices.IndexFunc(conns, func(c local.Connection) bool { return c.Name == sys.Conn })
		if sys.Off || sys.LeftOut != nil {
			why := "left out"
			if !sys.Off {
				why = "nothing to do: nothing came from an earlier step, a condition does not hold, or a person or thing is not in this system"
			}
			steps = append(steps, map[string]any{"step": sys.Stage, "state": why})
			continue
		}
		if sys.Things != nil {
			fields, wanted := results[sys.Stage]
			steps = append(steps, s.blockResult(p, sys, fields, wanted, conns, &taint))
			continue
		}
		fields, wanted := results[sys.Stage]
		if results == nil {
			wanted = sys.Stage == last && sys.Each == nil
		}
		for _, st := range sys.Steps {
			if !st.On || st.Skipped {
				continue
			}
			m := map[string]any{"step": sys.Stage, "state": st.State}
			if sys.List != nil && st.Later {
				m["state"] = "worked out when it runs"
			}
			if !sys.Action {
				m["part"], m["connection"] = st.Key, sys.Conn
			}
			var outs []any
			failed, problem := 0, ""
			for _, it := range st.Items {
				if it.Out != nil && (it.State == tasks.StateDone || it.State == tasks.StateRead) {
					outs = append(outs, it.Out)
				}
				if it.State == tasks.StateFailed {
					failed++
				}
				if problem == "" && i >= 0 {
					problem = s.jobProblem(&conns[i], sys, it)
				}
			}
			if r == nil && st.Changes {
				m["state"] = "would run"
				if st.Later {
					m["state"] = "worked out when it runs"
				}
			}
			if r != nil && st.State == "" {
				m["state"] = tasks.StatePending
			}
			if sys.Each != nil && (len(st.Items) > 0 || !st.Later) {
				m["items"] = len(st.Items)
				if failed > 0 {
					m["failed"] = failed
				}
			}
			if problem != "" {
				m["message"] = problem
			}
			if sys.List != nil || sys.Watch || sys.Model != nil {
				// Without them, what the step is not sure of would look like a plain answer.
				var warnings []string
				for _, it := range st.Items {
					for _, w := range it.Warnings {
						if !tasks.SaysValue(w) {
							warnings = append(warnings, w.English())
						}
					}
				}
				if len(warnings) > 0 {
					m["warnings"] = warnings
				}
			}
			if wanted && i >= 0 && len(outs) > 0 {
				var out any = outs
				if sys.Each == nil && len(outs) == 1 {
					out = outs[0]
				}
				raw := []byte(compactJSON(out))
				text, rep, err := s.maskResult(&conns[i], raw, fields)
				if err != nil {
					m["note"] = err.Error()
					text, rep, _ = s.maskView(&conns[i], raw, view{})
				}
				s.taintedBy(&conns[i], rep, &taint)
				m["output"] = asJSON(text)
			}
			if wanted && (sys.List != nil || sys.Watch || sys.Model != nil) && len(outs) > 0 {
				if out := s.listResult(sys, p, fields); out != nil {
					m["output"] = out
				} else {
					m["note"] = userSees
				}
				s.taintedByReads(p, conns, &taint)
			}
			steps = append(steps, m)
		}
	}
	out := map[string]any{"task": p.Task, "steps": steps}
	if r == nil {
		addStopped(out, p)
		s.addRows(out, p)
	}
	addCuts(out, p)
	if r != nil {
		s.addWaiting(out, r)
		out["run"], out["state"] = r.ID, r.State
		if r.State == tasks.RunRunning {
			out["note"] = "still running: read it later with task_result"
		} else if r.State == tasks.RunPaused {
			out["note"] = pausedNote
		}
	}
	if link := s.taskLink(p.Task); link != "" {
		out["keep"] = "The user can save this job and run it again without you: " + link + s.place("task")
	}
	return withTaint(out, taint)
}

// jobAsks is the answer for a job sent without something it asks for. The job is kept: the user gives
// that when they run it.
func (s *server) jobAsks(d tasks.Def) map[string]any {
	asks := map[string]any{}
	for _, in := range d.Inputs {
		asks[in.Key] = inputSchema(in)
	}
	out := map[string]any{"task": d.ID, "inputs": asks,
		"not_tried": "Nothing was read or changed: the job asks for `inputs`. Give an example of each in run_task, with dry_run, to see what it would do."}
	if link := s.taskLink(d.ID); link != "" {
		out["keep"] = "The job is kept as it is. The user gives the inputs, or a file with a row for each run, here: " + link + s.place("task")
	}
	return textResult(compactJSON(out), false)
}

// jobProblem is what the AI tool reads of what went wrong with one item. A step that was sent a
// value an earlier step gave may repeat it in the system's own words, so those stay with the user.
func (s *server) jobProblem(conn *local.Connection, sys *tasks.System, it *tasks.Item) string {
	text := it.Message
	if text == "" && it.State == tasks.StateFailed && it.Note != nil {
		// This instruction contains no values from the job.
		if msg := tasks.UnapprovedChangeMsg(); it.Note.Key == msg.Key {
			return msg.English()
		}
		text = it.Note.English()
	}
	if text == "" && len(it.Problems) > 0 {
		text = strings.Join(it.Problems, " ")
	}
	if text == "" {
		return ""
	}
	if slices.ContainsFunc(sys.Given, func(g tasks.Given) bool { return g.From != nil || g.Item != "" || g.Text != "" || g.Formula != "" }) {
		return userSees
	}
	shown, _, _ := s.maskDetail(conn, text)
	return shown
}

// jobBlocked is the answer for a job a step of which cannot be worked out.
func jobBlocked(sys *tasks.System) map[string]any {
	why := "The step " + sys.Stage + " needs a value from an earlier step, which could not be used: " + userSees + "."
	if !tasks.SaysValue(*sys.Blocked) {
		why = i18n.F("%s", *sys.Blocked).English()
	}
	return refuse(sessions.WhyInput, "Not run: "+why+" Nothing was changed.")
}

// noteRun counts a run of the job, for the offer to save one that is run again and again.
func (s *server) noteRun(d tasks.Def) {
	day := time.Now().Format(time.DateOnly)
	_ = s.cfg.Tasks.Written().Change(d.Written.ID, func(w *tasks.Written) {
		w.Runs++
		if !slices.Contains(w.Days, day) {
			w.Days = append(w.Days, day)
		}
	})
}

// brokenJob says where a job sent as text stops being JSON.
func brokenJob(text string, err error) string {
	var at *json.SyntaxError
	if !errors.As(err, &at) || at.Offset < 1 || at.Offset > int64(len(text)) {
		return "job is not complete JSON: a } or ] is missing at its end. Send it as an object, not as text"
	}
	before := []rune(strings.ToValidUTF8(text[:at.Offset-1], ""))
	return fmt.Sprintf("job is not valid JSON after %q: %v. A } or ] may be missing there. Send it as an object, not as text",
		string(before[max(0, len(before)-40):]), at)
}
