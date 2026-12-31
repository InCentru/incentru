// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/aitools"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/desktop"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/scripts"
	"github.com/InCentru/incentru/internal/tasks"
)

// taskEngine is the Client's engine, made on first use. Runs it starts go on in the Client's
// own context.
func (o *nodeOps) taskEngine() (*tasks.Engine, error) {
	o.tasksMu.Lock()
	defer o.tasksMu.Unlock()
	if o.tasks != nil && (o.tasksKeyed || !hasLocalKey(o.directory)) {
		return o.tasks, nil
	}
	// An engine made before the machine had a key cannot find people or keep scheduled runs: it is
	// made again once the key is there.
	keyed := hasLocalKey(o.directory)
	if o.made == nil {
		o.made = tasks.NewMadePasswords()
	}
	cache, err := o.index()
	if err != nil {
		return nil, err
	}
	e, err := newTaskEngine(o.directory, o.locksFile, o.getenv, o.log, o.taskFinished, o.made, cache, nil)
	if err != nil {
		return nil, err
	}
	o.tasks, o.tasksKeyed = e, keyed
	return e, nil
}

// taskFinished tells the person on the desktop that a scheduled run finished or waits for a later
// step, or that a run failed.
func (o *nodeOps) taskFinished(r *tasks.Run) {
	if !o.inBackground {
		return
	}
	ctx := rules.For(context.Background(), r.By.Who)
	_ = desktop.Notify(o.taskTitle(ctx, r.Plan), finishedText(ctx, r), "")
}

// finishedText says how a run went, in a notification.
func finishedText(ctx context.Context, r *tasks.Run) string {
	body := i18n.Tc(ctx, "Done.")
	switch {
	case r.State == tasks.RunPaused && r.Why != nil:
		body = r.Why.In(i18n.From(ctx), nil) + " " + i18n.Tc(ctx, "Open incentru to see why.")
	case r.Failed():
		body = i18n.Tc(ctx, "A step did not work. Open incentru to see what happened.")
	case r.State == tasks.RunWaiting:
		body = i18n.Tc(ctx, "A step will run later. Open incentru to see when.")
	}
	if n := r.HeldOf(); n > 0 {
		body += " " + tasks.HeldMsg(n).In(i18n.From(ctx), nil)
	}
	if len(r.Made) > 0 {
		body += " " + i18n.Tc(ctx, "The first passwords are ready: open incentru to see them.")
	}
	return body
}

// runDue starts the tasks whose time has come while the Client runs.
func (o *nodeOps) runDue(ctx context.Context) {
	e, err := o.taskEngine()
	if err != nil {
		o.log.Warn("tasks cannot run here", "error", err)
		return
	}
	runDue(ctx, e, o.log)
}

func (o *nodeOps) runCtx(ctx context.Context) context.Context {
	if o.base != nil {
		return rules.For(o.base, rules.From(ctx))
	}
	return context.WithoutCancel(ctx)
}

// taskProblem turns the engine's errors into what the person reads.
func taskProblem(ctx context.Context, err error) error {
	var in *tasks.InputError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &in):
		return client.Problemf(http.StatusBadRequest, "%s", in.Msg.In(i18n.From(ctx), nil))
	case errors.Is(err, tasks.ErrNotFound):
		return client.Problemf(http.StatusNotFound, "There is no such task, or it is no longer there. Start again.")
	case errors.Is(err, tasks.ErrNotMany):
		return client.Problemf(http.StatusBadRequest, "This task is for one person at a time.")
	case errors.Is(err, tasks.ErrTooMany):
		return client.Problemf(http.StatusBadRequest, "Choose at most %d people at once.", tasks.MaxEach)
	case errors.Is(err, tasks.ErrBlocked):
		return client.Problemf(http.StatusConflict, "Some steps cannot run on this computer.")
	case errors.Is(err, tasks.ErrNoSchedule):
		return client.Problemf(http.StatusConflict, "This computer cannot keep a task for later. Run it now.")
	case errors.Is(err, tasks.ErrPassword):
		return client.Problemf(http.StatusConflict, "A task that asks for a password runs at once.")
	case errors.Is(err, tasks.ErrTooLate):
		return client.Problemf(http.StatusConflict, "This task ran more than 30 days ago, so it can no longer be undone.")
	case errors.Is(err, tasks.ErrNotPending):
		return client.Problemf(http.StatusConflict, "This task has already run.")
	case errors.Is(err, tasks.ErrRunning):
		return client.Problemf(http.StatusConflict, "This task is still running. Wait until it is done.")
	}
	var stop *tasks.BrakeError
	if errors.As(err, &stop) {
		return client.Problemf(http.StatusConflict, "%s", stop.Msg.In(i18n.From(ctx), nil))
	}
	var ruled *tasks.RulesError
	if errors.As(err, &ruled) {
		return client.Problemf(http.StatusForbidden, "%s", ruled.Msg.In(i18n.From(ctx), nil))
	}
	var problem *tasks.ProblemError
	if errors.As(err, &problem) {
		return client.Problemf(http.StatusConflict, "%s", problem.Msg.In(i18n.From(ctx), nil))
	}
	return err
}

// texts translates a task's own words: a recipe's are incentru's, a module task's its module's.
// Those of a task a person made are shown as they wrote them.
type texts struct {
	lang   string
	module *contract.Module
	own    bool
}

func (t texts) of(s string) string {
	if t.own {
		return s
	}
	if t.module != nil {
		if tr := t.module.T(t.lang, s); tr != s {
			return tr
		}
	}
	return i18n.T(t.lang, s)
}

func (t texts) fn() func(string) string {
	if t.module == nil {
		return nil
	}
	return func(s string) string { return t.module.T(t.lang, s) }
}

// upperFirst is s with a capital first letter.
func upperFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}

func taskSummary(ctx context.Context, d tasks.Def) client.TaskSummary {
	t := texts{i18n.From(ctx), d.Module(), d.Own != nil}
	s := client.TaskSummary{ID: d.ID, Title: t.of(d.Title), Description: t.of(d.Description), Family: d.Family,
		Systems: d.Systems(), Joins: d.Joins, Changes: d.Changes(), Many: d.Many(), ForList: d.ListOffered() && !d.Every, Several: d.Every}
	s.Report, s.Alone, s.Written = !s.Changes, d.Alone(), d.Written != nil
	if s.Own = d.Own != nil && !strings.HasPrefix(d.ID, tasks.PrefixRecipe); s.Own {
		s.File = d.File != ""
		if d.Problem != nil {
			s.Problem = d.Problem.In(i18n.From(ctx), nil)
		}
	}
	for _, p := range d.Parts {
		s.Steps += len(p.Task.Steps)
	}
	if s.Problem != "" {
		return s // it is offered for nobody and nothing
	}
	for _, in := range d.Inputs {
		// The colleague whose access a new person gets does not make this a task about them.
		if contract.IsIndexKind(in.Type) && !in.Apart() && !slices.Contains(s.Picks, in.Type) {
			s.Picks = append(s.Picks, in.Type)
		}
	}
	if d.Job != nil {
		s.Job, s.Fits = d.Job.Key, d.Job.Fits
	}
	if !d.Recipe && len(d.Parts) == 1 {
		s.Job = contract.JobOf(d.Parts[0].Task)
		s.Fits = d.Parts[0].Task.Fits
		if strings.HasPrefix(d.ID, tasks.PrefixTask) {
			s.Same = d.Parts[0].Conn.Connector + ":" + d.Parts[0].Task.Key
		}
	}
	return s
}

// about are the people and things a plan was given, in the order of their input keys. A person
// typed in rather than picked has no id, and is left out.
func about(p *tasks.Plan) []client.TaskAbout {
	var out []client.TaskAbout
	for _, key := range slices.Sorted(maps.Keys(p.Kinds)) {
		given, several := p.Inputs[key].([]any)
		if !several {
			given = []any{p.Inputs[key]}
		}
		for _, g := range given {
			v, _ := g.(map[string]any)
			title, _ := v["title"].(string)
			a := client.TaskAbout{Kind: p.Kinds[key], Title: title}
			if a.Kind == "person" {
				a.ID, _ = v["person"].(string)
			} else {
				if k, _ := v["kind"].(string); contract.IsIndexKind(k) {
					a.Kind = k
				}
				a.ID, _ = v["id"].(string)
				a.System, _ = v["system"].(string)
			}
			if a.ID != "" {
				out = append(out, a)
			}
		}
	}
	return out
}

func (o *nodeOps) StepWords(ctx context.Context) ([]client.TaskSummary, error) {
	e, err := o.taskEngine()
	if err != nil {
		return nil, err
	}
	defs, err := e.WordSteps(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]client.TaskSummary, len(defs))
	for i, d := range defs {
		out[i] = taskSummary(ctx, d)
	}
	return out, nil
}

func (o *nodeOps) Tasks(ctx context.Context, system string) ([]client.TaskSummary, error) {
	e, err := o.taskEngine()
	if err != nil {
		return nil, err
	}
	defs, err := e.List(ctx)
	if err != nil {
		return nil, err
	}
	out := []client.TaskSummary{}
	covered := tasks.Covered(defs)
	words := e.Ready().Words
	used := map[string]bool{}
	var ready []client.TaskSummary
	for _, d := range defs {
		// A system's own page has its own tasks, not those for several systems at once.
		if system != "" && (d.Every || !slices.Contains(d.Systems(), system)) {
			continue
		}
		s := taskSummary(ctx, d)
		s.Every, s.PartOf = covered[d.ID], tasks.PartOf(d, defs)
		if job := contract.JobByKey(s.Job); job != nil && !d.Every && s.Every == "" {
			s.Same, s.SameTitle = tasks.PrefixJob+s.Job, i18n.Tc(ctx, job.Title)
		}
		if title := words.WorkTitle(s.Family); title != "" {
			s.FamilyTitle = i18n.Tc(ctx, title)
		}
		if strings.HasPrefix(d.ID, tasks.PrefixRecipe) {
			used[d.ID] = len(e.History(d.ID)) > 0
			ready = append(ready, s)
		} else {
			out = append(out, s)
		}
	}
	slices.SortStableFunc(ready, func(a, b client.TaskSummary) int {
		if used[a.ID] != used[b.ID] {
			if used[a.ID] {
				return -1
			}
			return 1
		}
		return len(b.Systems) - len(a.Systems)
	})
	return append(ready, out...), nil
}

func (o *nodeOps) Actions(ctx context.Context, system string) ([]client.ActionSummary, error) {
	e, err := o.taskEngine()
	if err != nil {
		return nil, err
	}
	list, err := e.Actions(ctx, system)
	if err != nil {
		return nil, err
	}
	out := make([]client.ActionSummary, 0, len(list))
	for _, a := range list {
		t := texts{lang: i18n.From(ctx), module: a.Conn.Module()}
		v := client.ActionSummary{ID: a.ID, Key: a.Key, Title: t.of(a.Title), Description: t.of(a.Description),
			System: a.Conn.Name, Connector: a.Conn.Connector, About: actionAbout(ctx, t, a.About), Changes: a.Changes,
			Expert: a.Expert, AlwaysApprove: a.AlwaysApprove, Blocked: a.Blocked, Own: a.Own}
		for _, p := range a.Picks {
			v.Picks = append(v.Picks, client.ActionPick{Key: p.Key, Kinds: p.Kinds, List: t.of(p.List)})
		}
		out = append(out, v)
	}
	return out, nil
}

// actionAbout names what an action is about in the person's language.
func actionAbout(ctx context.Context, t texts, a tasks.About) client.ActionAbout {
	switch {
	case a.Kind == "":
		return client.ActionAbout{Label: i18n.Tc(ctx, "Other")}
	case a.Kind == "person" || a.Kind == "group":
		return client.ActionAbout{Key: a.Kind, Kind: a.Kind, Label: kindLabel(ctx, nil, nil, a.Kind)}
	case a.Label == "":
		return client.ActionAbout{Key: a.Kind, Kind: a.Kind, Label: kindWords(ctx, a.Kind)}
	}
	return client.ActionAbout{Key: a.Kind + "/" + a.Label, Kind: a.Kind, Label: t.of(a.Label)}
}

// kindWords names the things of a kind a system keeps no list of.
func kindWords(ctx context.Context, kind string) string {
	switch kind {
	case "page":
		return i18n.Tc(ctx, "Pages")
	case "post":
		return i18n.Tc(ctx, "Posts")
	case "comment":
		return i18n.Tc(ctx, "Comments")
	case "order":
		return i18n.Tc(ctx, "Orders")
	case "product":
		return i18n.Tc(ctx, "Products")
	case "ticket":
		return i18n.Tc(ctx, "Tickets")
	case "issue":
		return i18n.Tc(ctx, "Issues")
	case "task":
		return i18n.Tc(ctx, "Tasks")
	case "file":
		return i18n.Tc(ctx, "Files")
	case "device":
		return i18n.Tc(ctx, "Devices")
	case "licence":
		return i18n.Tc(ctx, "Licences")
	case "plugin":
		return i18n.Tc(ctx, "Plugins")
	case "site":
		return i18n.Tc(ctx, "Websites")
	case "domain":
		return i18n.Tc(ctx, "Domains")
	case "dns_record":
		return i18n.Tc(ctx, "DNS records")
	case "message":
		return i18n.Tc(ctx, "Messages")
	case "event":
		return i18n.Tc(ctx, "Events")
	}
	return i18n.Tc(ctx, "Other")
}

func (o *nodeOps) TaskForm(ctx context.Context, id string) (client.TaskForm, error) {
	e, err := o.taskEngine()
	if err != nil {
		return client.TaskForm{}, err
	}
	return o.formOf(ctx, e, id)
}

// formOf is the form of a task of the engine e.
func (o *nodeOps) formOf(ctx context.Context, e *tasks.Engine, id string) (client.TaskForm, error) {
	d, err := e.Def(ctx, id)
	if err != nil {
		return client.TaskForm{}, taskProblem(ctx, err)
	}
	lang := i18n.From(ctx)
	t := texts{lang, d.Module(), d.Own != nil}
	f := client.TaskForm{TaskSummary: taskSummary(ctx, d), Inputs: []client.TaskInput{}, StepsBySystem: []client.TaskFormSystem{}, Choose: d.Job != nil}
	f.Tables, f.Through, f.PickOne = taskTables(ctx, d), d.HasBlock(), d.Picks()
	if f.Through {
		f.FailedLast = e.FailedLast(id)
	}
	for _, l := range d.Lists() {
		f.Lists = append(f.Lists, client.TaskList{ID: l[0], System: l[1]})
	}
	password := false
	action := d.ActionOf()
	for _, in := range d.Inputs {
		if in.Type == contract.NewPassword {
			continue // incentru makes it: nobody fills it in
		}
		v := client.TaskInput{Key: in.Key, Label: t.of(in.Label), Help: upperFirst(t.of(in.Help)), Type: in.Type, Required: in.Required, Default: in.Default,
			Kinds: in.Kinds, List: t.of(in.List), Many: in.Many, Within: in.Within, More: in.More, Stages: d.AskedBy(in.Key)}
		if action != nil {
			v.Query, _ = action.InputProperty(in.Key)[contract.WordQuery].(string)
		}
		if contract.IsIndexKind(in.Type) {
			v.Pick, v.System = in.Type, d.PicksFrom(in.Key)
			if in.Type == index.KindPerson {
				// Without the index, people of every system are offered.
				s, _, _ := o.searcher(ctx)
				v.System = d.PersonPicksFrom(in.Key, s)
			}
		}
		options := in.Options
		if in.Type == "period" && len(options) == 0 {
			for _, p := range contract.PeriodOptions {
				options = append(options, contract.Option{Value: p})
			}
		}
		for _, op := range options {
			label := t.of(op.Label)
			if op.Label == "" {
				label = periodLabel(ctx, op.Value)
			}
			v.Options = append(v.Options, client.TaskOption{Value: op.Value, Label: label})
		}
		password = password || in.Type == "password"
		f.Inputs = append(f.Inputs, v)
	}
	if d.Own != nil {
		f.StepsBySystem = stageSteps(lang, d)
	} else {
		f.StepsBySystem = formSteps(lang, d.Parts, "", d.Inputs)
		if d.ID == tasks.UpToDate { // its steps are known once it is known what differs
			for i := range f.StepsBySystem {
				f.StepsBySystem[i].Steps = []client.TaskFormStep{}
			}
		}
	}
	for _, out := range tasks.Outputs(d.ActionOf()) {
		f.Outputs = append(f.Outputs, taskOutput(t, out))
	}
	f.CanSchedule = !password && o.canKeepRuns()
	f.Suggests, f.Starts = d.Suggests(), d.Starts()
	if strings.HasPrefix(id, tasks.PrefixOwn) && d.Own != nil && len(d.Own.When) > 0 {
		// The task still runs by hand when the routines can't be read.
		if f.Routines, err = o.suggestedRoutines(ctx, id, *d.Own); err != nil {
			o.log.Warn("the routines a task suggests could not be read", "error", err)
		}
	}
	if d.Written != nil {
		if look, err := o.lookAtWritten(ctx, e, d.Written.Task); err == nil {
			f.Look = &look
		}
		o.revealedJob(ctx, d.Written)
	} else if d.Own != nil && (d.Own.Script != nil || len(d.Own.LeftOut) > 0) {
		if look, err := o.lookAtWritten(ctx, e, *d.Own); err == nil {
			f.Look = &look
		}
	}
	if f.Look != nil && f.Look.Task.Script != nil && f.Look.Task.Script.ID != "" && e.Written() != nil {
		store := scripts.Store{WrittenStore: e.Written()}
		for _, x := range store.Find(f.Look.Task.Script.ID) {
			for _, m := range x.Marks {
				if m.Token == x.Reads && m.Value != "" {
					f.Look.Reads = filepath.Base(strings.ReplaceAll(m.Value, "\\", "/"))
				}
			}
		}
	}
	return f, nil
}

// stageSteps are the steps of a task a person made, each with the systems it runs on.
func stageSteps(lang string, d tasks.Def) []client.TaskFormSystem {
	out := []client.TaskFormSystem{}
	for _, st := range d.Stages {
		title := texts{lang: lang, module: st.Def.Module()}.of(st.Def.Title)
		for _, sys := range formSteps(lang, st.Def.Parts, "@"+st.Key, nil) {
			sys.Stage, sys.StageTitle, sys.StageOptional, sys.StageOn = st.Key, title, st.Optional, !st.Off
			out = append(out, sys)
		}
	}
	return out
}

// needs lists the optional picks without which the step cannot run.
func needs(when string, inputs []contract.TaskInput) []string {
	var out []string
	for _, key := range connector.RequiredPicks(when) {
		if slices.ContainsFunc(inputs, func(in contract.TaskInput) bool {
			return in.Key == key && !in.Required && contract.IsIndexKind(in.Type)
		}) {
			out = append(out, key)
		}
	}
	return out
}

// formSteps are the steps on each system. A step's id is the one a request turns it on or off
// by; stage is "@" and the key of the own task's step they are part of, or "". inputs are what the
// form asks for.
func formSteps(lang string, parts []tasks.Part, stage string, inputs []contract.TaskInput) []client.TaskFormSystem {
	out := []client.TaskFormSystem{}
	for _, p := range parts {
		mt := texts{lang: lang, module: p.Conn.Module()}
		sys := client.TaskFormSystem{System: p.Conn.Name, Steps: []client.TaskFormStep{}}
		m := p.Conn.Module()
		for _, s := range p.Task.Steps {
			a := m.Actions[s.Action]
			step := client.TaskFormStep{ID: p.Conn.Name + stage + "/" + s.Key, Title: mt.of(s.Title), Optional: s.Optional || s.Off,
				On: !s.Off, Admin: s.Admin, Changes: a == nil || !a.ReadOnly, Own: a != nil && a.Own, WaitDays: s.WaitDays, Needs: needs(s.When, inputs)}
			if a != nil && !a.ReadOnly {
				switch {
				case s.Undo != nil || a.Undo.Action != "":
					step.Undo = "yes"
				case a.Undo.Never:
					step.Undo = "no"
				}
			}
			sys.Steps = append(sys.Steps, step)
		}
		out = append(out, sys)
	}
	return out
}

// periodLabel names a period in words.
func periodLabel(ctx context.Context, key string) string {
	switch key {
	case "this_month":
		return i18n.Tc(ctx, "This month")
	case "last_month":
		return i18n.Tc(ctx, "Last month")
	case "last_week":
		return i18n.Tc(ctx, "Last week")
	case "last_7_days":
		return i18n.Tc(ctx, "The last 7 days")
	case "last_30_days":
		return i18n.Tc(ctx, "The last 30 days")
	}
	return key
}

func (o *nodeOps) canKeepRuns() bool {
	store, _, err := o.open()
	return err == nil && store.HasKey()
}

func (o *nodeOps) PreviewTask(ctx context.Context, id string, req client.TaskRequest) (client.TaskPlan, error) {
	e, err := o.taskEngine()
	if err != nil {
		return client.TaskPlan{}, err
	}
	return o.previewOn(ctx, e, id, req)
}

// previewOn works out on the engine e what the task would change.
func (o *nodeOps) previewOn(ctx context.Context, e *tasks.Engine, id string, req client.TaskRequest) (client.TaskPlan, error) {
	only, err := o.onlySystems(ctx, req.Only, req.Client)
	if err != nil {
		return client.TaskPlan{}, err
	}
	each := make([]tasks.Each, 0, len(req.Each))
	for _, x := range req.Each {
		each = append(each, tasks.Each{Person: x.Person, Systems: x.Systems})
	}
	in := tasks.Request{Inputs: req.Inputs, Steps: req.Steps, Systems: req.Systems, Each: each, Only: only, Client: o.clientName(req.Client)}
	if in.Tables, err = rowsFor(ctx, e, id, req.Tables); err != nil {
		return client.TaskPlan{}, taskProblem(ctx, err)
	}
	if req.Pick != nil && (req.Pick.First > 0 || req.Pick.FailedLast || len(req.Pick.IDs) > 0) {
		in.Pick = &tasks.Choice{First: req.Pick.First, FailedLast: req.Pick.FailedLast, IDs: req.Pick.IDs}
	}
	return o.checkTask(ctx, e, id, in)
}

// checkTask works out what the task would change. A task that goes through a list can take long, and is
// asked about again until its check is done.
func (o *nodeOps) checkTask(ctx context.Context, e *tasks.Engine, id string, in tasks.Request) (client.TaskPlan, error) {
	if d, err := e.Def(ctx, id); err == nil && d.HasBlock() {
		return o.startCheck(ctx, e, id, in)
	}
	p, err := e.Plan(ctx, id, in, nil)
	if err != nil {
		return client.TaskPlan{}, taskProblem(ctx, err)
	}
	return o.planView(ctx, e, p), nil
}

// clientName is the name of the client with the id, or "".
func (o *nodeOps) clientName(id string) string {
	if id == "" {
		return ""
	}
	_, d, err := o.open()
	if err != nil {
		return ""
	}
	c, _ := d.Client(id)
	return c.Name
}

// onlySystems are the ids of the connections a task may run on: those of the client with the id
// under, and of them those called names. It is nil when neither is given, which is every system.
func (o *nodeOps) onlySystems(ctx context.Context, names []string, under string) ([]string, error) {
	if names == nil && under == "" {
		return nil, nil
	}
	seen, err := o.seen(ctx)
	if err != nil {
		return nil, err
	}
	d := seen.data
	ids := []string{}
	if under != "" {
		if _, ok := d.Client(under); !ok {
			return nil, clientProblem(local.ErrNoClient)
		}
		ids = d.ClientConns(under)
	}
	if names == nil {
		return ids, nil
	}
	out := []string{}
	for _, n := range names {
		i := d.Find(n)
		if i < 0 {
			return nil, noSystem(n)
		}
		if id := d.Connections[i].ID; under == "" || slices.Contains(ids, id) {
			out = append(out, id)
		}
	}
	return out, nil
}

func (o *nodeOps) planView(ctx context.Context, e *tasks.Engine, p *tasks.Plan) client.TaskPlan {
	lang := i18n.From(ctx)
	changes, systems := p.Changes()
	v := client.TaskPlan{ID: p.ID, Task: p.Task, Title: o.taskTitle(ctx, p), Summary: changesSummary(ctx, changes, systems),
		Changes: changes, Report: p.Report, Expires: p.Expires, Systems: o.systemViews(ctx, p), At: p.At}
	for _, b := range p.Blocked() {
		v.Blocked = append(v.Blocked, b.In(lang, o.wordsOf(lang, p)))
	}
	if p.Brake != nil {
		v.Brake = p.Brake.Msg.In(lang, o.wordsOf(lang, p))
		v.Over = &client.BrakeOver{OwnStop: p.Brake.Rule, N: p.Brake.N}
	}
	v.Cut, v.NotKnown = o.noteViews(ctx, p, p.Cuts()), o.noteViews(ctx, p, p.NotKnown())
	v.Questions, v.Results = questionsView(lang, p), o.shownViews(ctx, p)
	if p.Report {
		v.Page = reportView(lang, e.Report(ctx, p), o.moduleOf)
	}
	return v
}

// questionsView says what the plan asked a model, or "".
func questionsView(lang string, p *tasks.Plan) string {
	if p.Questions == nil || p.Questions.Asked == 0 {
		return ""
	}
	return p.Questions.Msg().In(lang, nil)
}

// noteViews are notes on the plan in the person's language.
func (o *nodeOps) noteViews(ctx context.Context, p *tasks.Plan, notes []i18n.Msg) []string {
	var out []string
	for _, m := range notes {
		out = append(out, m.In(i18n.From(ctx), o.wordsOf(i18n.From(ctx), p)))
	}
	return out
}

// taskTitle is the plan's task's title in the person's language.
func (o *nodeOps) taskTitle(ctx context.Context, p *tasks.Plan) string {
	t := texts{lang: i18n.From(ctx), own: strings.HasPrefix(p.Task, tasks.PrefixOwn)}
	if !t.own && !strings.HasPrefix(p.Task, tasks.PrefixRecipe) && !strings.HasPrefix(p.Task, tasks.PrefixWritten) && len(p.Systems) > 0 {
		t.module = o.moduleOf(p.Systems[0].Connector)
	}
	return t.of(p.Title)
}

func (o *nodeOps) moduleOf(connectorKey string) *contract.Module {
	_, registry, err := nodeLocks(o.directory, o.locksFile, o.getenv)
	if err != nil || registry == nil {
		return nil
	}
	return registry.Module(connectorKey)
}

func changesSummary(ctx context.Context, changes, systems int) string {
	if changes == 0 {
		return i18n.Tc(ctx, "Nothing will change")
	}
	return i18n.Tc(ctx, "%s in %s", i18n.Nc(ctx, changes, "%d change", "%d changes", changes),
		i18n.Nc(ctx, systems, "%d system", "%d systems", systems))
}

func taskPerson(f *tasks.For) *client.TaskPerson {
	if f == nil {
		return nil
	}
	return &client.TaskPerson{N: f.N, ID: f.ID, Name: f.Name}
}

func (o *nodeOps) systemViews(ctx context.Context, p *tasks.Plan) []client.TaskSystemView {
	lang := i18n.From(ctx)
	out := []client.TaskSystemView{}
	for _, s := range p.Systems {
		t := texts{lang: lang, module: o.moduleOf(s.Connector)}
		sv := client.TaskSystemView{For: taskPerson(s.For), System: s.Conn, Off: s.Off, Steps: []client.TaskStepView{}}
		sv.Things = thingsView(lang, s)
		words := t.fn()
		if s.Stage != "" {
			// A step's note may name an earlier step, which is another module's.
			words = o.wordsOf(lang, p)
			sv.Stage, sv.StageTitle, sv.StageOptional = s.Stage, t.of(s.StageTitle), s.StageOptional
			for _, m := range p.Details(s) {
				sv.Details = append(sv.Details, m.In(lang, words))
			}
		}
		if s.LeftOut != nil {
			sv.LeftOut = s.LeftOut.In(lang, words)
		}
		for _, st := range s.Steps {
			step := client.TaskStepView{ID: st.ID, Title: t.of(st.Title), State: st.State, Changes: st.Changes,
				Optional: st.Optional, On: st.On, Later: st.Later, Skipped: st.Skipped, Undo: st.Undo, Own: st.Own,
				WaitDays: st.WaitDays, Items: []client.TaskItemView{}}
			if st.Says != nil {
				step.Title = st.Says.In(lang, t.fn())
			}
			step.Names = st.Names
			for _, m := range st.Does {
				step.Does = append(step.Does, m.In(lang, t.fn()))
			}
			for _, l := range st.Left {
				step.Left = append(step.Left, t.of(l))
			}
			if st.Blocked != nil {
				step.Blocked = st.Blocked.In(lang, nil)
			}
			for _, it := range st.Items {
				iv := client.TaskItemView{ID: it.ID, State: it.State, Preview: translatePreview(it.Preview, lang, t.fn()),
					Due: it.Due, CanUndo: it.CanUndo(), Unchanged: it.Unchanged, Same: it.Idle()}
				if iv.Preview != nil && st.Undo == "yes" && connector.IsRunToUndo(it.Preview.UndoMsg) {
					iv.Preview.UndoHow = "" // incentru runs that action itself
				}
				var why, how string
				iv.Problems, why = explainFailures(ctx, it.Problems)
				iv.Message, how = explainFailure(ctx, it.Message)
				iv.Detail = strings.Trim(why+"\n"+how, "\n")
				for _, w := range it.Warnings {
					iv.Problems = append(slices.Clone(iv.Problems), w.In(lang, words))
				}
				if it.Note != nil {
					iv.Message = it.Note.In(lang, words)
				}
				if it.Shown != nil {
					sh := shownView(t, it.Shown)
					iv.Shown = &sh
				}
				step.CanUndo = step.CanUndo || iv.CanUndo
				step.Items = append(step.Items, iv)
			}
			sv.Steps = append(sv.Steps, step)
		}
		out = append(out, sv)
	}
	return out
}

// wordsOf translates a text of any module the plan runs on.
func (o *nodeOps) wordsOf(lang string, p *tasks.Plan) func(string) string {
	modules := []*contract.Module{}
	for _, s := range p.Systems {
		if m := o.moduleOf(s.Connector); m != nil && !slices.Contains(modules, m) {
			modules = append(modules, m)
		}
	}
	return func(s string) string {
		for _, m := range modules {
			if tr := m.T(lang, s); tr != s {
				return tr
			}
		}
		return i18n.T(lang, s)
	}
}

func shownView(t texts, s *tasks.Shown) client.TaskShown {
	v := client.TaskShown{Label: t.of(s.Label), Says: s.Says, Value: s.Value, Rows: s.Rows, More: s.More, Cut: s.Cut, Links: s.Links}
	for _, p := range s.Parts {
		v.Parts = append(v.Parts, shownView(t, p))
	}
	for _, c := range s.Columns {
		v.Columns = append(v.Columns, t.of(c))
	}
	return v
}

func (o *nodeOps) shownViews(ctx context.Context, p *tasks.Plan) []client.TaskShown {
	var out []client.TaskShown
	lang := i18n.From(ctx)
	if p.OnEach() {
		t := texts{lang: lang, module: o.moduleOf(p.Systems[0].Connector)}
		for _, s := range p.Together() {
			out = append(out, shownView(t, s))
		}
		return out
	}
	for _, s := range p.Systems {
		t := texts{lang: lang, module: o.moduleOf(s.Connector)}
		for _, st := range s.Steps {
			for _, it := range st.Items {
				if it.Shown != nil {
					out = append(out, shownView(t, it.Shown))
				}
			}
		}
	}
	return out
}

func (o *nodeOps) runView(ctx context.Context, r *tasks.Run) client.TaskRun {
	changes, systems := r.Changes()
	summary := changesSummary(ctx, changes, systems)
	if changes == 0 && r.Over() {
		summary = i18n.Tc(ctx, "Nothing changed")
	}
	v := client.TaskRun{ID: r.ID, Task: r.Plan.Task, Title: o.taskTitle(ctx, r.Plan), State: r.State, Failed: r.Failed(),
		Summary: summary, At: r.At, Started: r.Started, Finished: r.Finished,
		Late: r.Late, Systems: o.systemViews(ctx, r.Plan), Cut: o.noteViews(ctx, r.Plan, r.Plan.Cuts()), NotKnown: o.noteViews(ctx, r.Plan, r.Plan.NotKnown()), Questions: questionsView(i18n.From(ctx), r.Plan), Results: o.shownViews(ctx, r.Plan), About: about(r.Plan)}
	if r.Why != nil {
		v.Why = r.Why.In(i18n.From(ctx), nil)
	}
	if n := r.HeldOf(); n > 0 {
		v.Held = tasks.HeldMsg(n).In(i18n.From(ctx), nil)
	}
	if r.State == tasks.RunAsked {
		v.WaitsFor = o.waitsFor(r)
	}
	v.CanStop = r.Plan.HasBlock() && (r.State == tasks.RunRunning || r.State == tasks.RunUndoing)
	if e, err := o.taskEngine(); err == nil {
		v.Passwords = e.PasswordsState(r)
		v.Welcome = o.welcome(ctx, e, r)
	}
	switch {
	case r.By.AITool != "":
		v.By, v.ByKind, v.Session = aitools.DisplayName(r.By.AITool), "ai", r.By.Session
	case r.By.Tool == activity.RoutineTool:
		v.By, v.ByKind = r.By.Tool, "routine"
	case r.By.Tool != "" && r.By.Tool != activity.ClientTool:
		v.By, v.ByKind = r.By.Tool, "ai"
	default:
		v.By, v.ByKind = i18n.Tc(ctx, "You"), "you"
	}
	for _, s := range r.Plan.Blocks() {
		v.CanUndo = v.CanUndo || r.Over() && (s.Things.Undo == "yes" || s.Things.Undo == "part")
	}
	for _, s := range v.Systems {
		for _, st := range s.Steps {
			v.CanUndo = v.CanUndo || st.CanUndo
		}
	}
	return v
}

// welcome is a text for the person the run made accounts for: the accounts it made and still
// has and they can sign in with, with where to sign in. It never holds a password.
func (o *nodeOps) welcome(ctx context.Context, e *tasks.Engine, r *tasks.Run) *client.TaskWelcome {
	p := r.Plan.Person
	if p == nil || !r.Over() {
		return nil
	}
	var accounts []string
	password := false
	for _, s := range r.Plan.Systems {
		if !slices.ContainsFunc(s.Steps, func(st *tasks.Step) bool {
			return st.Changes && slices.ContainsFunc(st.Items, func(it *tasks.Item) bool { return it.State == tasks.StateDone })
		}) || s.CannotSignIn() {
			continue
		}
		login, _ := s.Bound["login"].(string)
		line := i18n.Tc(ctx, "- %s: sign in as %s", s.Conn, login)
		if s.SignIn != "" {
			line = i18n.Tc(ctx, "- %s: sign in as %s at %s", s.Conn, login, s.SignIn)
		}
		accounts = append(accounts, line)
		password = password || slices.Contains(r.Made, s.Conn)
	}
	if len(accounts) == 0 {
		return nil
	}
	parts := []string{
		i18n.Tc(ctx, "Hello %s,", p.FirstName),
		i18n.Tc(ctx, "Welcome! Your accounts are ready:"),
		strings.Join(accounts, "\n"),
		i18n.Tc(ctx, "Your email address is %s.", p.Email),
	}
	if password {
		parts = append(parts, i18n.Tc(ctx, "You get your first password in person or by phone. Choose your own when you first sign in."))
	}
	w := &client.TaskWelcome{Subject: i18n.Tc(ctx, "Welcome, %s", p.FirstName), Text: strings.Join(parts, "\n\n")}
	if conns, err := e.Conns(ctx); err == nil {
		for _, c := range conns {
			m := c.Module()
			if m != nil && m.SendsMail(c.Config) {
				w.Send = tasks.PrefixAction + c.Name + ":send"
				break
			}
		}
	}
	return w
}

func (o *nodeOps) SuggestTask(ctx context.Context, id string, inputs map[string]any) (client.TaskSuggestion, error) {
	e, err := o.taskEngine()
	if err != nil {
		return client.TaskSuggestion{}, err
	}
	s, err := e.Suggest(ctx, id, inputs)
	if err != nil {
		return client.TaskSuggestion{}, taskProblem(ctx, err)
	}
	v := client.TaskSuggestion{Login: s.Login, Email: s.Email, Missing: s.Missing}
	for _, x := range s.Taken {
		v.Taken = append(v.Taken, client.TaskTaken{Input: x.Field, System: x.Conn})
	}
	return v, nil
}

func (o *nodeOps) WithinTask(ctx context.Context, id, input string, value any) (any, error) {
	e, err := o.taskEngine()
	if err != nil {
		return nil, err
	}
	v, err := e.Within(ctx, id, input, value)
	if err != nil {
		return nil, taskProblem(ctx, err)
	}
	return v, nil
}

func (o *nodeOps) TaskPasswords(ctx context.Context, id string) ([]client.TaskPassword, error) {
	e, err := o.taskEngine()
	if err != nil {
		return nil, err
	}
	if err := o.myRun(ctx, e, id); err != nil {
		return nil, taskProblem(ctx, err)
	}
	made, err := e.ShowPasswords(id)
	if err != nil {
		return nil, taskProblem(ctx, err)
	}
	out := []client.TaskPassword{}
	for _, p := range made {
		out = append(out, client.TaskPassword{System: p.Conn, Login: p.Login, Password: p.Password, Change: p.Change})
	}
	return out, nil
}

func (o *nodeOps) RunTask(ctx context.Context, plan string, at time.Time, overBrake bool) (client.TaskRun, error) {
	e, err := o.taskEngine()
	if err != nil {
		return client.TaskRun{}, err
	}
	return o.startOn(ctx, e, plan, at, overBrake, o.askForTask)
}

// askFor has a plan wait for somebody else's OK.
type askFor func(ctx, rctx context.Context, e *tasks.Engine, plan string, by tasks.By, at time.Time, needs []rules.Need) (*tasks.Run, error)

// startOn runs a plan of the engine e. ask deals with one that needs somebody else's OK.
func (o *nodeOps) startOn(ctx context.Context, e *tasks.Engine, plan string, at time.Time, overBrake bool, ask askFor) (client.TaskRun, error) {
	by := tasks.By{Tool: activity.ClientTool, Released: overBrake}
	by.App, by.AppKey = appBy(ctx) // read before runCtx, which may not carry the request's values
	who := rules.From(ctx)
	rctx := o.runCtx(ctx)
	if who.Person != "" {
		by.OK = []string{who.Person} // their click is the OK they may give themselves
	}
	r, err := e.Start(rctx, plan, by, at)
	var needs *tasks.NeedsOKError
	if errors.As(err, &needs) {
		r, err = ask(ctx, rctx, e, plan, by, at, needs.Needs)
	}
	if err != nil {
		return client.TaskRun{}, taskProblem(ctx, err)
	}
	return o.runView(ctx, r), nil
}

// taskSession is the session of the changes that tasks started in the app wait with. It has the shape
// of an approval session id.
const taskSession = "apptasks"

// askForTask keeps the plan as a run that waits for the OKs in needs, and asks for them.
func (o *nodeOps) askForTask(ctx, rctx context.Context, e *tasks.Engine, plan string, by tasks.By, at time.Time, needs []rules.Need) (*tasks.Run, error) {
	st, inForce, err := o.approvals()
	if err != nil {
		return nil, err
	}
	if st == nil {
		return nil, client.Problemf(http.StatusConflict, "This task needs somebody else's OK, and this computer can't keep it until then.")
	}
	r, err := e.Ask(rctx, plan, by, at, time.Now().Add(approval.OthersExpiry))
	if err != nil {
		return nil, err
	}
	title := i18n.M(r.Plan.Title)
	summary := i18n.F("%s: %s", title, r.Plan.SummaryMsg())
	c := approval.Change{Session: taskSession, Tool: activity.ClientTool, Task: r.Plan.Title, Run: r.ID,
		Asker: rules.From(ctx).Person, Needs: approval.NeedsOf(needs), Preview: &approval.Preview{Summary: summary.English(), SummaryMsg: &summary}}
	r.Plan.Describe(&c, inForce.NoReveal)
	if _, err := st.Add(c); err != nil {
		_ = e.Reject(rctx, r.ID)
		return nil, err
	}
	return r, nil
}

// taskDecided goes on with the task that waited for the change c, or ends it.
func (o *nodeOps) taskDecided(ctx context.Context, st *approval.Store, c approval.Change) error {
	e, err := o.taskEngine()
	if err != nil {
		return err
	}
	switch c.State {
	case approval.Rejected:
		err = e.Reject(ctx, c.Run)
	case approval.Approved:
		if _, err := st.Use(c.Session, c.ID); err != nil {
			return err
		}
		if err = e.Allow(c.Run, c.OKs()); err == nil {
			err = e.Due(o.runCtx(ctx))
		}
	}
	if errors.Is(err, tasks.ErrNotAsked) || errors.Is(err, tasks.ErrNotFound) {
		return client.Problemf(http.StatusConflict, "This task no longer waits for an OK.")
	}
	return err
}

// dropAsked takes back the question for the run id, which somebody cancelled.
func (o *nodeOps) dropAsked(ctx context.Context, id string) {
	st, _, err := o.approvals()
	if err != nil || st == nil {
		return
	}
	cs, _ := st.List()
	for _, c := range cs {
		if c.Run == id && c.State == approval.Pending {
			_, _ = st.DecideAs(c.ID, false, "", approval.Decider{Person: c.Asker, Rules: o.rulesInForce()})
		}
	}
}

func (o *nodeOps) TaskRuns(ctx context.Context) ([]client.TaskRun, error) {
	e, err := o.taskEngine()
	if err != nil {
		return nil, err
	}
	runs, err := e.Runs()
	if err != nil {
		return nil, err
	}
	out := []client.TaskRun{}
	created := map[string]int64{}
	for _, r := range runs {
		if !o.sharesRun(ctx, r) {
			continue
		}
		out = append(out, o.runView(ctx, r))
		created[r.ID] = r.Plan.Created.UnixNano()
	}
	return o.withLists(ctx, e, out, func(id string) int64 { return created[id] })
}

func (o *nodeOps) TaskRun(ctx context.Context, id string) (client.TaskRun, error) {
	e, err := o.taskEngine()
	if err != nil {
		return client.TaskRun{}, err
	}
	if err := o.myRun(ctx, e, id); err != nil {
		return client.TaskRun{}, taskProblem(ctx, err)
	}
	r, err := e.Get(id)
	if err != nil {
		return client.TaskRun{}, taskProblem(ctx, err)
	}
	return o.runView(ctx, r), nil
}

func (o *nodeOps) UndoTaskRun(ctx context.Context, id string, steps []string, preview bool) (client.TaskUndo, error) {
	e, err := o.taskEngine()
	if err != nil {
		return client.TaskUndo{}, err
	}
	if err := o.myRun(ctx, e, id); err != nil {
		return client.TaskUndo{}, taskProblem(ctx, err)
	}
	app, appKey := appBy(ctx)
	done, r, err := e.Undo(tasks.UndoneBy(ctx, app, appKey), id, steps, preview)
	if err != nil {
		return client.TaskUndo{}, taskProblem(ctx, err)
	}
	lang := i18n.From(ctx)
	view := func(u tasks.UndoStep) client.TaskUndoStep {
		var conn string
		for _, s := range r.Plan.Systems {
			if s.Conn == u.Conn {
				conn = s.Connector
			}
		}
		t := texts{lang: lang, module: o.moduleOf(conn)}
		us := client.TaskUndoStep{ID: u.ID, For: taskPerson(u.For), System: u.Conn, Title: t.of(u.Title), Preview: translatePreview(u.Preview, lang, t.fn()),
			OK: u.OK}
		us.Message, us.Detail = explainFailure(ctx, u.Message)
		if u.Note != nil {
			us.Message = u.Note.In(lang, t.fn())
		}
		return us
	}
	out := client.TaskUndo{Steps: []client.TaskUndoStep{}, Run: o.runView(ctx, r)}
	for _, u := range done {
		out.Steps = append(out.Steps, view(u))
	}
	for _, u := range r.Stays(steps) {
		out.Stays = append(out.Stays, view(u))
	}
	return out, nil
}

func (o *nodeOps) CancelTaskRun(ctx context.Context, id string) (client.TaskRun, error) {
	e, err := o.taskEngine()
	if err != nil {
		return client.TaskRun{}, err
	}
	if err := o.myRun(ctx, e, id); err != nil {
		return client.TaskRun{}, taskProblem(ctx, err)
	}
	r, err := e.Cancel(ctx, id)
	if err != nil {
		return client.TaskRun{}, taskProblem(ctx, err)
	}
	o.dropAsked(ctx, id)
	return o.runView(ctx, r), nil
}
