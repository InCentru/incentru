// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/copies"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/preview"
	"github.com/InCentru/incentru/internal/routines"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/tasks"
	"github.com/InCentru/incentru/internal/values"
)

func ownTaskProblem(ctx context.Context, err error) error {
	if errors.Is(err, tasks.ErrMessagesChanged) {
		return client.Problemf(http.StatusConflict, "A message of this task was changed meanwhile. Open the task again to see it.")
	}
	if errors.Is(err, tasks.ErrFromFile) {
		return client.Problemf(http.StatusConflict, "This task is written in a file on this computer: change the file.")
	}
	return taskProblem(ctx, err)
}

func (o *nodeOps) ReadyTask(ctx context.Context, key string) (client.OwnTaskLook, error) {
	e, err := o.taskEngine()
	if err != nil {
		return client.OwnTaskLook{}, err
	}
	ready := e.Ready().Task(key)
	if ready == nil {
		return client.OwnTaskLook{}, taskProblem(ctx, tasks.ErrNotFound)
	}
	if o.rulesInForce() != nil {
		if _, err := e.Def(ctx, tasks.PrefixRecipe+key); err != nil {
			return client.OwnTaskLook{}, taskProblem(ctx, err)
		}
	}
	// The editor keeps the words the person sees. Leave the shared file untouched.
	t := ready.File
	lang := i18n.From(ctx)
	t.Name, t.Description = i18n.T(lang, t.Name), i18n.T(lang, t.Description)
	t.Inputs = slices.Clone(t.Inputs)
	for i, in := range t.Inputs {
		t.Inputs[i].Label, t.Inputs[i].Help = i18n.T(lang, in.Label), i18n.T(lang, in.Help)
	}
	t.When = slices.Clone(t.When)
	for i, w := range t.When {
		t.When[i].Name, t.When[i].Description = i18n.T(lang, w.Name), i18n.T(lang, w.Description)
		t.When[i].Asks = slices.Clone(w.Asks)
		for j, a := range w.Asks {
			t.When[i].Asks[j].Label, t.When[i].Asks[j].Help = i18n.T(lang, a.Label), i18n.T(lang, a.Help)
		}
	}
	return o.lookAt(ctx, e, t, nil)
}

func (o *nodeOps) OwnTask(ctx context.Context, id string) (client.OwnTask, error) {
	e, err := o.taskEngine()
	if err != nil {
		return client.OwnTask{}, err
	}
	f, err := e.Own().Get(id)
	if err != nil {
		return client.OwnTask{}, ownTaskProblem(ctx, err)
	}
	d, err := e.Def(ctx, tasks.PrefixOwn+id)
	if err != nil {
		return client.OwnTask{}, ownTaskProblem(ctx, err)
	}
	conns, err := e.Conns(ctx)
	if err != nil {
		return client.OwnTask{}, err
	}
	// The editor knows systems by the names they have now.
	for k, s := range f.Task.Systems {
		if c, ok := tasks.OwnConn(s, conns); ok {
			f.Task.Systems[k] = contract.OwnSystem{Integration: c.Connector, ID: c.ID, Name: c.Name}
		}
	}
	v := client.OwnTask{ID: id, Task: f.Task, Messages: tasks.MessagesDigest(f.Task), Forms: stageForms(d), File: f.Path != ""}
	if d.Problem != nil {
		v.Problem = d.Problem.In(i18n.From(ctx), nil)
	}
	return v, o.addLook(ctx, e, &v)
}

// addLook shows the whole file when the editor cannot take it apart without losing details.
func (o *nodeOps) addLook(ctx context.Context, e *tasks.Engine, v *client.OwnTask) error {
	if v.Task.Version < contract.OwnTaskVersion && v.Task.Script == nil && len(v.Task.LeftOut) == 0 {
		return nil
	}
	chosen := map[string]string{}
	for k, s := range v.Task.Systems {
		chosen[k] = s.Name
	}
	look, err := o.lookAt(ctx, e, v.Task, chosen)
	if err != nil {
		return err
	}
	look.Task, v.Look = v.Task, &look
	return nil
}

// stageForms are the ids of what the task's steps run. A step that cannot run here has the id it
// would have on the system named in the task, which leads nowhere.
func stageForms(d tasks.Def) []string {
	out := make([]string, len(d.Own.Steps))
	for i, s := range d.Own.Steps {
		conn := d.Own.Systems[s.System].Name
		switch {
		case i < len(d.Stages) && d.Stages[i].Def.ID != "":
			out[i] = d.Stages[i].Def.ID
		case s.Recipe != "":
			out[i] = tasks.PrefixRecipe + s.Recipe
		case s.Every != "":
			out[i] = tasks.WordID(s.Every, s.Work)
		case s.Task != "":
			out[i] = tasks.PrefixTask + conn + ":" + s.Task
		default:
			out[i] = tasks.PrefixAction + conn + ":" + s.Action
		}
	}
	return out
}

func (o *nodeOps) SaveOwnTask(ctx context.Context, id, written string, t contract.OwnTask, messages *string) (client.OwnTask, error) {
	if len(t.Messages) > 0 {
		// The earlier versions of a message, and those that wait for an OK, are kept sealed.
		if err := ensureLocalKey(o.directory); err != nil {
			return client.OwnTask{}, err
		}
	}
	e, err := o.taskEngine()
	if err != nil {
		return client.OwnTask{}, err
	}
	conns, err := e.Conns(ctx)
	if err != nil {
		return client.OwnTask{}, err
	}
	systemsByName(t, conns)
	d, err := e.OwnDef(ctx, t)
	if err != nil {
		return client.OwnTask{}, err
	}
	if d.Problem != nil {
		return client.OwnTask{}, client.Problemf(http.StatusBadRequest, "%s", d.Problem.In(i18n.From(ctx), nil))
	}
	if id != "" {
		if _, err := e.Own().Get(id); err != nil {
			return client.OwnTask{}, ownTaskProblem(ctx, err)
		}
	}
	t.ID = id
	if written != "" {
		if e.Written() == nil {
			return client.OwnTask{}, ownTaskProblem(ctx, tasks.ErrNotFound)
		}
		t, err = e.SaveWritten(written, t, messages)
	} else {
		t, err = e.SaveOwn(t, rules.From(ctx).Person, messages)
	}
	if err != nil {
		return client.OwnTask{}, ownTaskProblem(ctx, err)
	}
	return client.OwnTask{ID: t.ID, Task: t, Messages: tasks.MessagesDigest(t), Forms: stageForms(d)}, nil
}

func (o *nodeOps) WrittenTasks(ctx context.Context) ([]client.WrittenTask, error) {
	e, err := o.taskEngine()
	if err != nil {
		return nil, err
	}
	out := []client.WrittenTask{}
	for _, w := range e.Written().List() {
		if w.SavedAs != "" || w.Dismissed {
			continue
		}
		d, err := e.Def(ctx, tasks.PrefixWritten+w.ID)
		if err != nil {
			continue // it went in the meantime
		}
		out = append(out, client.WrittenTask{TaskSummary: taskSummary(ctx, d), AITool: w.AITool, Time: w.Time})
	}
	return out, nil
}

func (o *nodeOps) WrittenTask(ctx context.Context, id string) (client.OwnTask, error) {
	e, err := o.taskEngine()
	if err != nil {
		return client.OwnTask{}, err
	}
	d, err := e.Def(ctx, tasks.PrefixWritten+id)
	if err != nil {
		return client.OwnTask{}, ownTaskProblem(ctx, err)
	}
	o.revealedJob(ctx, d.Written)
	v := client.OwnTask{Task: d.Written.Task, Forms: stageForms(d), Over: o.changedFrom(e, d.Written)}
	return v, o.addLook(ctx, e, &v)
}

// revealedJob records that the person was shown the values the job holds in place of placeholders.
func (o *nodeOps) revealedJob(ctx context.Context, w *tasks.Written) {
	if w.Filled > 0 {
		o.recordReveal(ctx, "job", "", w.Filled)
	}
}

func (o *nodeOps) DismissWrittenTask(ctx context.Context, id string) error {
	e, err := o.taskEngine()
	if err != nil {
		return err
	}
	if e.Written() == nil {
		return ownTaskProblem(ctx, tasks.ErrNotFound)
	}
	return ownTaskProblem(ctx, e.Written().Change(id, func(w *tasks.Written) { w.Dismissed = true }))
}

// writtenOf is the task an AI tool wrote that change c runs, or nil when it runs another.
func (o *nodeOps) writtenOf(c approval.Change) *tasks.Written {
	var in struct {
		Task string `json:"task"`
	}
	if json.Unmarshal([]byte(c.Input), &in) != nil {
		return nil
	}
	id, written := strings.CutPrefix(in.Task, tasks.PrefixWritten)
	if !written {
		return nil
	}
	e, err := o.taskEngine()
	if err != nil || e.Written() == nil {
		return nil
	}
	w, err := e.Written().Get(id)
	if err != nil {
		return nil
	}
	return &w
}

// approvalWritten is what an approval shows of the task an AI tool wrote.
func (o *nodeOps) approvalWritten(ctx context.Context, w *tasks.Written) *client.ApprovalWritten {
	e, err := o.taskEngine()
	if err != nil {
		return nil
	}
	look, err := o.lookAtWritten(ctx, e, w.Task)
	if err != nil {
		return nil
	}
	return &client.ApprovalWritten{ID: w.ID, Look: look, Saved: w.SavedAs}
}

// lookAtWritten says all a task an AI tool wrote does, on the systems it named.
func (o *nodeOps) lookAtWritten(ctx context.Context, e *tasks.Engine, t contract.OwnTask) (client.OwnTaskLook, error) {
	chosen := map[string]string{}
	for k, s := range t.Systems {
		chosen[k] = s.Name
	}
	t.Systems = maps.Clone(t.Systems)
	return o.lookAt(ctx, e, t, chosen)
}

func (o *nodeOps) DeleteOwnTask(ctx context.Context, id string) error {
	e, err := o.taskEngine()
	if err != nil {
		return err
	}
	re, err := o.routineEngine()
	if err != nil {
		return err
	}
	items, err := re.List()
	if err != nil {
		return err
	}
	for _, it := range items {
		for _, d := range it.Do {
			if d.Task != nil && d.Task.ID == tasks.PrefixOwn+id {
				return client.Problemf(http.StatusConflict, "The routine %s runs this task: delete or change the routine first.", it.Name)
			}
		}
	}
	if err := e.DeleteOwn(ctx, id); err != nil {
		return ownTaskProblem(ctx, err)
	}
	// One that somebody else set goes when it is next due, as its task is gone.
	if err := re.SetBesideNight(ctx, tasks.PrefixOwn+id, nil); err != nil && !errors.Is(err, routines.ErrNotFound) {
		return err
	}
	return nil
}

func (o *nodeOps) OwnTaskFromRuns(ctx context.Context, runs []string) (client.OwnTask, error) {
	e, err := o.taskEngine()
	if err != nil {
		return client.OwnTask{}, err
	}
	t, err := e.OwnFromRuns(ctx, runs)
	if err != nil {
		return client.OwnTask{}, ownTaskProblem(ctx, err)
	}
	d, err := e.OwnDef(ctx, t)
	if err != nil {
		return client.OwnTask{}, err
	}
	// Whatever is still wrong with it is said when it is saved: the person may change it first.
	return client.OwnTask{Task: t, Forms: stageForms(d)}, nil
}

func (o *nodeOps) ShareOwnTask(ctx context.Context, id string) (client.OwnTaskFile, error) {
	e, err := o.taskEngine()
	if err != nil {
		return client.OwnTaskFile{}, err
	}
	d, err := e.Def(ctx, tasks.PrefixOwn+id)
	if err != nil {
		return client.OwnTaskFile{}, ownTaskProblem(ctx, err)
	}
	cs, err := o.copyState(true)
	if err != nil {
		return client.OwnTaskFile{}, err
	}
	scanner, table := copies.NewScanner(cs.words), masking.NewTable()
	shared, err := d.Share(func(s string) string { return scanner.Scan(s, table) })
	if err != nil {
		return client.OwnTaskFile{}, ownTaskProblem(ctx, err)
	}
	raw, err := json.MarshalIndent(shared.Task, "", "  ")
	if err != nil {
		return client.OwnTaskFile{}, err
	}
	name := copies.Slug(shared.Task.Name)
	if name == "" {
		name = "task"
	}
	look, err := o.lookShared(ctx, e, shared.Task)
	if err != nil {
		return client.OwnTaskFile{}, err
	}
	v := client.OwnTaskFile{Name: name + ".json", Text: string(raw) + "\n", Look: look, Asked: []string{}, Reworded: shared.Reworded, Passwords: shared.Passwords}
	for _, label := range shared.Asked {
		if l := o.anyModule(d)(i18n.From(ctx), label); !slices.Contains(v.Asked, l) {
			v.Asked = append(v.Asked, l)
		}
	}
	return v, nil
}

// lookShared says what t, a task as somebody else gets it, does.
func (o *nodeOps) lookShared(ctx context.Context, e *tasks.Engine, t contract.OwnTask) (client.OwnTaskLook, error) {
	look, err := o.lookAt(ctx, e, t, nil)
	if err != nil {
		return look, err
	}
	// The file names integrations, not the systems here, and so does what is shown of it.
	names := map[string]string{}
	for _, s := range look.Systems {
		for _, c := range s.Choices {
			names[c] = s.Name
		}
	}
	for i, st := range look.Steps {
		if (t.Steps[i].Recipe != "" || t.Steps[i].Every != "") && len(t.Steps[i].Systems) == 0 {
			look.Steps[i].Systems, look.Steps[i].Parts = []string{}, nil // every system that can
			continue
		}
		for j, name := range st.Systems {
			st.Systems[j] = names[name]
		}
		for j := range st.Parts {
			st.Parts[j].System = names[st.Parts[j].System]
		}
	}
	return look, nil
}

// anyModule translates a text of any of the task's modules.
func (o *nodeOps) anyModule(d tasks.Def) func(lang, s string) string {
	return func(lang, s string) string {
		for _, p := range d.Parts {
			if m := p.Conn.Module(); m != nil {
				if tr := m.T(lang, s); tr != s {
					return tr
				}
			}
		}
		return i18n.T(lang, s)
	}
}

func (o *nodeOps) OpenOwnTask(ctx context.Context, file string, systems map[string]string) (client.OwnTaskLook, error) {
	e, err := o.taskEngine()
	if err != nil {
		return client.OwnTaskLook{}, err
	}
	t, err := contract.ParseOwnTask([]byte(file))
	if err != nil {
		return client.OwnTaskLook{}, client.Problemf(http.StatusBadRequest, "This file is not a task incentru can open: %v", err)
	}
	dropped := dropPasswords(t)
	look, err := o.lookAt(ctx, e, t, systems)
	for _, name := range dropped {
		look.Warnings = append(look.Warnings, i18n.Tc(ctx, "The file lets the message “%s” hold a password. That is yours to choose, so it is off here.", name))
	}
	return look, err
}

func (o *nodeOps) SampleOwnTask(ctx context.Context, t contract.OwnTask) (client.OwnTaskSample, error) {
	out := client.OwnTaskSample{}
	e, err := o.taskEngine()
	if err != nil {
		return out, err
	}
	steps, err := e.Sample(ctx, t, nil)
	if err != nil {
		return out, taskProblem(ctx, err)
	}
	out.Steps = sampleViews(texts{lang: i18n.From(ctx)}, steps)
	return out, nil
}

func sampleViews(tx texts, steps []tasks.SampleStep) []client.OwnTaskSampleStep {
	out := []client.OwnTaskSampleStep{}
	for _, s := range steps {
		v := client.OwnTaskSampleStep{Values: []client.OwnTaskSampleValue{}}
		for _, x := range s.Values {
			v.Values = append(v.Values, client.OwnTaskSampleValue{Label: tx.of(x.Label), Value: x.Value})
		}
		if s.Shown != nil {
			sh := shownView(tx, s.Shown)
			v.Shown = &sh
		}
		if s.Note != nil {
			v.Note = s.Note.In(tx.lang, nil)
		}
		if s.Steps != nil {
			v.Steps = sampleViews(tx, s.Steps)
		}
		out = append(out, v)
	}
	return out
}

// lookAt says all a task from a file does, with its steps on the connections chosen for its
// systems, or on the only one there is. What the file itself says of the systems beyond their
// integration is ignored: it is about another computer.
func (o *nodeOps) lookAt(ctx context.Context, e *tasks.Engine, t contract.OwnTask, chosen map[string]string) (client.OwnTaskLook, error) {
	lang := i18n.From(ctx)
	conns, err := e.Conns(ctx)
	if err != nil {
		return client.OwnTaskLook{}, err
	}
	look := client.OwnTaskLook{Systems: []client.OwnTaskSystem{}, Questions: []client.OwnTaskQuestion{}, Steps: []client.OwnTaskStep{}}
	systems := map[string]contract.OwnSystem{}
	// shown are the systems the steps are described on: the chosen ones, else any of the
	// integration, whose words are the same.
	shown := map[string]contract.OwnSystem{}
	missing := ""
	for _, k := range slices.Sorted(maps.Keys(t.Systems)) {
		s := client.OwnTaskSystem{Key: k, Integration: t.Systems[k].Integration, Name: t.Systems[k].Integration, Choices: []string{}}
		if m := o.moduleOf(s.Integration); m != nil {
			s.Name = m.Name
		}
		systems[k] = contract.OwnSystem{Integration: s.Integration}
		shown[k] = systems[k]
		for _, c := range conns {
			if c.Connector != s.Integration {
				continue
			}
			s.Choices = append(s.Choices, c.Name)
			sys := contract.OwnSystem{Integration: s.Integration, ID: c.ID, Name: c.Name}
			if len(s.Choices) == 1 {
				shown[k] = sys
			}
			if chosen[k] == c.Name {
				s.Chosen, systems[k], shown[k] = c.Name, sys, sys
			}
		}
		if len(s.Choices) == 1 {
			s.Chosen, systems[k] = s.Choices[0], shown[k]
		}
		switch {
		case missing != "" || s.Chosen != "":
		case len(s.Choices) == 0:
			missing = i18n.T(lang, "This task needs %s: add it as a system first.", s.Name)
		default:
			missing = i18n.T(lang, "Choose which %s to use.", s.Name)
		}
		look.Systems = append(look.Systems, s)
	}
	t.Systems = shown
	d, err := e.OwnDef(ctx, t)
	if err != nil {
		return look, err
	}
	names, all := map[string]string{}, d.AllStages() // the titles of the tables and of the steps so far, by key
	for _, tb := range t.Tables {
		names[tb.Key] = tb.Label
	}
	words := o.anyModule(d)
	// item is what is known of the thing in hand, for the steps that run for each thing in a list.
	var steps func(list []contract.OwnStep, stages []tasks.Stage, item *tasks.Shape) []client.OwnTaskStep
	steps = func(list []contract.OwnStep, stages []tasks.Stage, item *tasks.Shape) []client.OwnTaskStep {
		out := []client.OwnTaskStep{}
		for i, st := range list {
			var stage tasks.Stage
			if i < len(stages) {
				stage = stages[i]
			}
			thing := item
			if st.Each != nil {
				thing = stage.ListThing(st.Each.Step, st.Each.Table, st.Each.List)
			}
			def := stage.Def
			if st.Each != nil && len(st.Each.Steps) == 0 && len(stage.Block) == 1 {
				def = stage.Block[0].Def // the one action it does for each thing
			}
			v := o.lookAtStep(ctx, t, st, def, names, all, thing, words)
			if st.Each != nil && len(st.Each.Steps) > 0 {
				v.Title, v.Known, v.Systems = i18n.T(lang, "For each one in a list"), true, []string{}
				v.Steps = steps(st.Each.Steps, stage.Block, thing)
				v.Changes = slices.ContainsFunc(v.Steps, func(x client.OwnTaskStep) bool { return x.Changes })
			}
			names[st.Key] = v.Title
			out = append(out, v)
		}
		return out
	}
	look.Steps = steps(t.Steps, d.Stages, nil)
	look.Messages = o.lookAtMessages(lang, t, names, all)
	for _, tb := range t.Tables {
		look.Tables = append(look.Tables, o.lookAtTable(ctx, e, t, tb, d))
	}
	for _, r := range t.StopIf {
		look.Stops = append(look.Stops, tasks.StopWords(r).In(lang, nil))
	}
	if t.Result != nil {
		for _, c := range t.Result.Columns {
			look.Result = append(look.Result, c.Name)
		}
	}
	for _, w := range t.When {
		look.Whens = append(look.Whens, lookAtWhen(ctx, t, w))
	}
	for _, in := range t.Inputs {
		q := client.OwnTaskQuestion{Lines: in.Lines, Label: in.Label, Help: in.Help, Type: in.Type, Required: in.Required}
		if in.Default != nil {
			q.Preset = sayInput(lang, in.Type, in.Default)
		}
		look.Questions = append(look.Questions, q)
	}
	t.Systems = systems
	look.Task = t
	for _, warning := range d.AllWarnings() {
		look.Warnings = append(look.Warnings, warning.InStep().In(lang, nil))
	}
	if look.Problem = missing; missing == "" && d.Problem != nil {
		look.Problem = d.Problem.In(lang, nil)
	} else if err := checkWhens(t); missing == "" && err != nil {
		look.Problem = err.Error()
	}
	return look, nil
}

func (o *nodeOps) lookAtStep(ctx context.Context, t contract.OwnTask, st contract.OwnStep, d tasks.Def, names map[string]string, stages []tasks.Stage, item *tasks.Shape, itemWords func(lang, s string) string) client.OwnTaskStep {
	lang := i18n.From(ctx)
	key := st.Action + st.Task + st.Recipe + st.Every
	v := client.OwnTaskStep{Lines: st.Lines, Title: key, Systems: d.Systems(), Changes: true, Optional: st.Optional || st.Off, Off: st.Off, Details: []client.TaskDetail{}}
	tx := texts{lang: lang, module: d.Module()}
	form := map[string]contract.TaskInput{}
	switch {
	case st.Watch != nil:
		v.Title, v.Known, v.Changes = tasks.WatchTitle().In(lang, nil), true, false
		v.Watch = o.watchWords(lang, st.Watch)
	case st.AskModel != nil:
		v.Title, v.Known, v.Changes = tasks.ModelTitle().In(lang, nil), true, false
		for _, m := range tasks.ModelWords(*st.AskModel) {
			v.Asks = append(v.Asks, m.In(lang, nil))
		}
		if len(d.Parts) > 0 {
			v.Asks = append(v.Asks, tasks.ModelWhere(modelRunsHere(d.Parts[0].Conn)).In(lang, nil))
		}
		st.Input = st.Details()
		for i, l := range st.AskModel.LookAt {
			form[contract.LookKey(i)] = contract.TaskInput{Key: contract.LookKey(i), Label: l.Name}
		}
	case len(d.Parts) > 0:
		v.Title, v.Known, v.Changes = tx.of(d.Title), true, d.Changes()
		if !d.Action {
			v.Parts = formSteps(lang, d.Parts, "", d.Inputs)
		}
	default:
		// No connection of the integration is here. Its words may be, when it is installed.
		if tx.module = o.moduleOf(t.Systems[st.System].Integration); tx.module != nil {
			if a := tx.module.Actions[st.Action]; a != nil {
				if v.Known = a.Title != ""; v.Known {
					v.Title = tx.of(a.Title)
				}
				v.Changes = !a.ReadOnly
			}
			for _, mt := range tx.module.Tasks {
				if mt.Key == st.Task && st.Task != "" {
					v.Title, v.Known, v.Changes = tx.of(mt.Title), true, mt.Changes(tx.module)
				}
			}
		}
		if r := contract.Recipe(st.Recipe); r != nil {
			v.Title, v.Known = i18n.T(lang, r.Title), true
		}
		if w := o.wordOf(st.Every); w != nil {
			v.Title, v.Known = i18n.T(lang, w.Title), true
		}
	}
	if st.Every != "" && len(st.Systems) == 0 {
		v.Every = everyWords(lang, st.Work)
	}
	if v.Systems == nil {
		v.Systems = []string{}
	}
	for _, in := range d.Inputs {
		form[in.Key] = in
	}
	// The form's order first, then what the form does not know, so that nothing goes unsaid.
	keys := []string{}
	for _, in := range d.Inputs {
		if _, ok := st.Input[in.Key]; ok {
			keys = append(keys, in.Key)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(st.Input)) {
		if !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	if st.Message != nil {
		v.Details = append(v.Details, client.TaskDetail{Label: i18n.T(lang, "Message"), Kind: "always", Says: t.Messages[st.Message.Use].Name})
	}
	for _, c := range st.If {
		v.If = append(v.If, tasks.ConditionWords(c, o.conditionLabel(lang, t, c, names, stages)).In(lang, nil))
	}
	if st.List != nil {
		v.Title, v.Known, v.Changes = tasks.ListTitle(st.List.Do).In(lang, nil), true, false
		label := func(field string) i18n.Msg { return i18n.V(preview.Humanize(field)) }
		for _, m := range tasks.ListWords(*st.List, label, func(step string) i18n.Msg { return i18n.V("“" + names[step] + "”") }) {
			v.List = append(v.List, m.In(lang, nil))
		}
	}
	// The step it goes through the things of, whose words name their fields.
	var from tasks.Def
	field := func(field string) i18n.Msg { return tasks.FieldLabel(from.ActionOf(), st.Each.List, field) }
	if st.Each != nil {
		source := cmp.Or(st.Each.Step, st.Each.Table)
		if tb, ok := t.Table(st.Each.Table); ok {
			field = func(field string) i18n.Msg {
				for _, c := range tb.Columns {
					if c.Key == field {
						return i18n.V(c.Label)
					}
				}
				return i18n.V(field)
			}
		}
		for _, s := range stages {
			if s.Key == source {
				from = s.Def
			}
		}
		conn := ""
		if len(from.Parts) > 0 {
			conn = from.Parts[0].Conn.Name
		}
		words := texts{lang: lang, module: from.Module()}.fn()
		for _, m := range tasks.EachWords(*st.Each, i18n.V("“"+names[source]+"”"), conn, field) {
			v.Each = append(v.Each, m.In(lang, words))
		}
	}
	for _, k := range keys {
		if path := st.Input[k].Item; path != "" {
			name := preview.Humanize(path)
			if x := item.At(path); x != nil && x.Label.English() != "" {
				name = x.Label.In(lang, func(s string) string { return itemWords(lang, s) })
			} else if st.Each != nil {
				name = field(path).In(lang, texts{lang: lang, module: from.Module()}.fn())
			}
			says := i18n.T(lang, "“%s” of each one", name)
			switch item.Side(path) {
			case contract.SideFirst:
				says = i18n.T(lang, "“%s” from the first list of the comparison", name)
			case contract.SideSecond:
				says = i18n.T(lang, "“%s” from the second list of the comparison", name)
			}
			v.Details = append(v.Details, client.TaskDetail{Label: detailLabel(tx, form[k], k), Kind: "from", Says: says})
			continue
		}
		v.Details = append(v.Details, o.lookAtDetail(lang, tx, t, k, st.Input[k], form[k], names, stages))
	}
	return v
}

// wordOf is the word as incentru describes it, or nil.
func (o *nodeOps) wordOf(key string) *contract.Word {
	e, err := o.taskEngine()
	if err != nil || key == "" {
		return nil
	}
	return e.Ready().Words.Task(key)
}

// watchWords say what a step that checks watches looks for.
func (o *nodeOps) watchWords(lang string, topics []string) []string {
	words := contract.BundledWords()
	if e, err := o.taskEngine(); err == nil {
		words = e.Ready().Words
	}
	var out []string
	for _, m := range tasks.WatchWords(words, topics) {
		out = append(out, m.In(lang, nil))
	}
	return out
}

// everyWords says where a step that runs a word does so.
func everyWords(lang string, work []string) string {
	if len(work) == 0 {
		return i18n.T(lang, "Every system that can")
	}
	kinds := make([]string, len(work))
	for i, w := range work {
		kinds[i] = w
		if title := contract.BundledWords().WorkTitle(w); title != "" {
			kinds[i] = i18n.T(lang, title)
		}
	}
	return i18n.T(lang, "Every system that can, for: %s", strings.Join(kinds, ", "))
}

// checkWhens says what is wrong with a routine the file suggests, if anything.
func checkWhens(t contract.OwnTask) error {
	for i, w := range t.When {
		if err := routines.Check(w.Routine(tasks.PrefixOwn + "this")); err != nil {
			return fmt.Errorf("when %d: %w", i+1, err)
		}
	}
	return nil
}

// lookAtWhen says what a routine the file suggests would do.
func lookAtWhen(ctx context.Context, t contract.OwnTask, w contract.OwnWhen) client.OwnTaskWhen {
	lang := i18n.From(ctx)
	v := client.OwnTaskWhen{Name: w.Name, Description: w.Description, When: routines.WhenWords(w.Routine("")).In(lang, nil),
		If: w.If, Systems: w.Systems, Details: []client.TaskDetail{}}
	for _, in := range t.Inputs {
		if e, ok := w.Input[in.Key]; ok {
			v.Details = append(v.Details, whenDetail(ctx, in.Label, e, w))
		}
	}
	for _, d := range w.Then {
		if d.Tell != nil && len(d.Tell.To) > 0 {
			v.Details = append(v.Details, whenDetail(ctx, i18n.T(lang, "Email to"), strings.Join(d.Tell.To, ", "), w))
		}
		if d.Result != nil && len(d.Result.To) > 0 {
			v.Details = append(v.Details, whenDetail(ctx, i18n.T(lang, "Its table goes to"), strings.Join(d.Result.To, ", "), w))
		}
		if d.Result != nil && d.Result.AsTheyAre {
			v.Details = append(v.Details, client.TaskDetail{Label: i18n.T(lang, "Values in its table"), Kind: "from", Says: i18n.T(lang, "The real ones, not stand-ins")})
		}
	}
	for _, a := range w.Asks {
		v.Asks = append(v.Asks, a.Label)
	}
	return v
}

// aText is an expression that is only a text, such as 'last_month'.
var aText = regexp.MustCompile(`^(?:'([^'"\\]*)'|"([^'"\\]*)")$`)

// whenDetail says where a value of a suggested routine comes from: what starts it, an answer
// given when it is turned on, or a text. Any other expression stays as it is written.
func whenDetail(ctx context.Context, label, expr string, w contract.OwnWhen) client.TaskDetail {
	d := client.TaskDetail{Label: label, Kind: "formula", Says: expr}
	if expr == "item" {
		d.Kind, d.Says = "from", i18n.Tc(ctx, "Taken from what starts it")
	} else if m := aText.FindStringSubmatch(expr); m != nil {
		d.Kind, d.Says = "always", periodLabel(ctx, m[1]+m[2])
	}
	for _, a := range w.Asks {
		if expr == "input."+a.Key {
			d.Kind, d.Says = "ask", a.Label
		}
	}
	return d
}

// conditionLabel names the value a condition is on, with the step it comes from.
func (o *nodeOps) conditionLabel(lang string, t contract.OwnTask, c contract.OwnCondition, names map[string]string, stages []tasks.Stage) i18n.Msg {
	if c.From != nil {
		return i18n.V(i18n.T(lang, "“%s” from “%s”", o.fromWords(lang, c.From.Step, c.From.Value, stages), names[c.From.Step]))
	}
	return tasks.ConditionLabel(c, func(key string) string { return questionLabel(t, key) })
}

func questionLabel(t contract.OwnTask, key string) string {
	for _, x := range t.Inputs {
		if x.Key == key {
			return x.Label
		}
	}
	return key
}

// fromWords names the value at the path in what a step gives.
func (o *nodeOps) fromWords(lang, step, path string, stages []tasks.Stage) string {
	for _, s := range stages {
		if s.Key != step {
			continue
		}
		for _, out := range tasks.Outputs(s.Def.ActionOf()) {
			if out.Path == path {
				return outputLabel(texts{lang: lang, module: s.Def.Module()}, out)
			}
		}
	}
	return path
}

// textWords is a text with the values in it named between « and ».
func (o *nodeOps) textWords(lang, text string, t contract.OwnTask, names map[string]string, stages []tasks.Stage) string {
	parts, err := values.ParseTextUpTo(text, contract.MaxMessageText)
	if err != nil {
		return text
	}
	var out strings.Builder
	for _, p := range parts {
		switch {
		case p.Path == nil:
			out.WriteString(p.Words)
		case p.Path[0] == values.NameToday:
			out.WriteString("«" + i18n.T(lang, "The day it runs") + "»")
		case p.Path[0] == values.NameAsk:
			out.WriteString("«" + questionLabel(t, p.Path[1]) + "»")
		case p.Path[0] == values.NameSteps:
			out.WriteString("«" + i18n.T(lang, "%s from “%s”", o.fromWords(lang, p.Path[1], strings.Join(p.Path[2:], "."), stages), names[p.Path[1]]) + "»")
		default:
			out.WriteString("«" + preview.Humanize(strings.Join(p.Path[1:], ".")) + "»")
		}
	}
	return out.String()
}

func (o *nodeOps) lookAtDetail(lang string, tx texts, t contract.OwnTask, key string, from contract.OwnValue, in contract.TaskInput, names map[string]string, stages []tasks.Stage) client.TaskDetail {
	v := client.TaskDetail{Label: detailLabel(tx, in, key), Kind: "always"}
	switch {
	case from.DaysAgo != nil:
		v.Kind, v.Says = "from", daysAgoWords(lang, *from.DaysAgo)
	case from.Ask != "":
		v.Kind = "ask"
		v.Says = questionLabel(t, from.Ask)
	case from.Text != "":
		v.Kind, v.Says = "text", o.textWords(lang, from.Text, t, names, stages)
	case from.Formula != "":
		v.Kind, v.Says = "formula", from.Formula
	case from.From != nil:
		v.Kind = "from"
		what := o.fromWords(lang, from.From.Step, from.From.Value, stages)
		if from.From.Take == contract.TakeAll {
			v.Says = i18n.T(lang, "all of “%s” from “%s”", what, names[from.From.Step])
		} else {
			v.Says = i18n.T(lang, "“%s” from “%s”", what, names[from.From.Step])
		}
	default:
		name := func(value any) string {
			for _, op := range in.Options {
				if s, _ := value.(string); s == op.Value && op.Label != "" {
					return tx.of(op.Label)
				}
			}
			return sayInput(lang, in.Type, value)
		}
		v.Says = name(from.Always)
		if list, ok := from.Always.([]any); ok && len(in.Options) > 0 {
			names := make([]string, len(list))
			for i, x := range list {
				names[i] = name(x)
			}
			v.Says = strings.Join(names, ", ")
		}
	}
	return v
}

func detailLabel(tx texts, in contract.TaskInput, key string) string {
	if in.Label == "" {
		return preview.Humanize(key)
	}
	return tx.of(in.Label)
}

// daysAgoWords says a date counted from the day the task runs.
func daysAgoWords(lang string, n int) string {
	if n == 0 {
		return i18n.T(lang, "The day it runs")
	}
	return i18n.N(lang, n, "%d day before the day it runs", "%d days before the day it runs", n)
}

// taskOutput is a value an action gives, for the editor.
func taskOutput(t texts, out tasks.Output) client.TaskOutput {
	v := client.TaskOutput{Path: out.Path, Label: outputLabel(t, out), Many: out.Many, YesNo: out.YesNo, Fact: out.Fact}
	if !out.Many {
		return v
	}
	v.List, v.Field = out.List, out.Path
	n := 0
	if out.List != "" {
		n = strings.Count(out.List, ".") + 1
		v.Field = strings.TrimPrefix(out.Path, out.List+".")
	}
	if v.Field == out.List || n >= len(out.Labels) {
		v.Many, v.List, v.Field = true, "", "" // a list of plain values has no fields to go by
		return v
	}
	v.ListLabel = outputLabel(t, tasks.Output{Labels: out.Labels[:n]})
	return v
}

// outputLabel names a value an action gives, such as "Orders · Number".
func outputLabel(t texts, out tasks.Output) string {
	labels := make([]string, len(out.Labels))
	for i, l := range out.Labels {
		labels[i] = t.of(l)
	}
	return strings.Join(labels, " · ")
}

// sayInput describes a stored answer before the step has bound it to a system.
// For a pick only its identifier is known at this point.
func sayInput(lang, kind string, v any) string {
	if contract.IsIndexKind(kind) {
		switch x := v.(type) {
		case map[string]any:
			if kind == "person" {
				v = x["person"]
			} else {
				v = x["id"]
			}
		case []any:
			names := make([]string, len(x))
			for i, y := range x {
				names[i] = sayInput(lang, kind, y)
			}
			return strings.Join(names, ", ")
		}
	}
	return sayValue(lang, v)
}

// sayValue is a value a file holds, whole, as a person reads it. What is not plain is shown as
// it is written.
func sayValue(lang string, v any) string {
	switch x := v.(type) {
	case bool:
		if x {
			return i18n.T(lang, "Yes")
		}
		return i18n.T(lang, "No")
	case string:
		if p := periodLabel(i18n.WithLang(context.Background(), lang), x); p != x {
			return p
		}
		return x
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	if list, ok := v.([]any); ok && !slices.ContainsFunc(list, func(y any) bool { _, text := y.(string); return !text }) {
		return preview.Words(v)
	}
	return string(raw)
}

// dropPasswords turns off what lets the messages of a task from elsewhere hold a password, and gives their
// names: whoever uses the task chooses that.
func dropPasswords(t contract.OwnTask) []string {
	var out []string
	for _, k := range slices.Sorted(maps.Keys(t.Messages)) {
		if m := t.Messages[k]; m.Passwords {
			m.Passwords = false
			t.Messages[k] = m
			out = append(out, m.Name)
		}
	}
	return out
}

// lookAtMessages says the words of the task's messages.
func (o *nodeOps) lookAtMessages(lang string, t contract.OwnTask, names map[string]string, stages []tasks.Stage) []client.OwnTaskMessage {
	var out []client.OwnTaskMessage
	for _, k := range slices.Sorted(maps.Keys(t.Messages)) {
		m := t.Messages[k]
		v := client.OwnTaskMessage{Key: k, Name: m.Name, Hold: m.Hold}
		if m.Passwords {
			v.Passwords = passwordsMean(lang)
		}
		for _, l := range slices.Sorted(maps.Keys(m.Texts)) {
			w := m.Texts[l]
			v.Texts = append(v.Texts, client.OwnTaskWording{Language: l, Main: l == m.Main(), HTML: w.HTML != "",
				Subject: o.textWords(lang, w.Subject, t, names, stages), Text: o.textWords(lang, w.Text, t, names, stages)})
		}
		out = append(out, v)
	}
	return out
}

// passwordsMean says what it means that a message may hold a password.
func passwordsMean(lang string) string {
	return i18n.T(lang, "Everybody who can read this message, now or later, can read the password.")
}
