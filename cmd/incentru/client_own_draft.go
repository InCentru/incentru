// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/copies"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/scripts"
	"github.com/InCentru/incentru/internal/tasks"
	"github.com/InCentru/incentru/internal/values"
)

// maxWords is how much a person can say of what a task should do otherwise.
const maxWords = 2000

// systemsByName fills in the systems the task gives by their names alone.
func systemsByName(t contract.OwnTask, conns []tasks.Conn) {
	for k, s := range t.Systems {
		for _, c := range conns {
			if s.ID == "" && s.Name == c.Name {
				t.Systems[k] = contract.OwnSystem{Integration: c.Connector, ID: c.ID, Name: c.Name}
			}
		}
	}
}

func (o *nodeOps) DraftOwnTask(ctx context.Context, t contract.OwnTask) (client.OwnTaskDraft, error) {
	out := client.OwnTaskDraft{Problems: []client.OwnTaskProblem{}, Steps: map[string]client.OwnTaskPlace{}, Tables: map[string]client.OwnTaskPlace{}}
	e, err := o.taskEngine()
	if err != nil {
		return out, err
	}
	conns, err := e.Conns(ctx)
	if err != nil {
		return out, err
	}
	systemsByName(t, conns)
	draft, err := e.Draft(ctx, t)
	if err != nil {
		return out, taskProblem(ctx, err)
	}
	_, data, err := o.open()
	if err != nil {
		return out, err
	}
	settings, err := maskingHere(o.directory, o.locksFile, o.getenv, data)
	if err != nil {
		return out, err
	}
	lang, words := i18n.From(ctx), o.anyModule(draft.Def)
	v := draftView{lang: lang, words: func(s string) string { return words(lang, s) }, visible: func(conn, path string, number bool) bool { return settings.PathVisible(path, conn, number) }}
	for _, p := range draft.Def.AllWarnings() {
		out.Warnings = append(out.Warnings, client.OwnTaskProblem{Step: p.Step, Part: p.Part, Says: v.label(p.Msg)})
	}
	for _, p := range draft.Problems {
		out.Problems = append(out.Problems, client.OwnTaskProblem{Step: p.Step, Part: p.Part, Says: v.label(p.Msg), Missing: p.Missing, Stops: p.Stops})
	}
	for _, st := range draft.Def.AllStages() {
		p := v.step(st)
		p.Watch = o.watchWords(lang, st.Watch)
		// A step that does one action for each thing is told as the two it is, with one key.
		if of, ok := out.Steps[st.Key]; ok {
			p.Item, p.Gives, p.Hidden = of.Item, of.Gives, append(of.Hidden, p.Hidden...)
		}
		out.Steps[st.Key] = p
	}
	for _, tb := range draft.Def.Tables {
		p := client.OwnTaskPlace{}
		if tb.Source != nil {
			p = v.step(*tb.Source)
		}
		p.Item, p.Gives = v.shape(tb.Row, 0), nil
		out.Tables[tb.Key] = p
	}
	if r := draft.Def.Own.Result; r != nil {
		out.Hidden = v.result(draft.Def, r)
	}
	return out, nil
}

// draftView says what a draft's steps have, in the person's language.
type draftView struct {
	lang    string
	words   func(string) string
	visible func(conn, path string, number bool) bool
}

func (v draftView) label(m i18n.Msg) string { return m.In(v.lang, v.words) }

func (v draftView) step(st tasks.Stage) client.OwnTaskPlace {
	p := client.OwnTaskPlace{Form: st.Def.ID, Changes: len(st.Def.Parts) > 0 && st.Def.Changes(), Gives: v.shape(st.Gives, 0)}
	if st.Def.ID != "" {
		p.Title = v.words(st.Def.Title)
	}
	if len(st.Def.Parts) == 1 {
		p.System = st.Def.Parts[0].Conn.Name
		if st.Model != nil {
			p.Model = tasks.ModelWhere(modelRunsHere(st.Def.Parts[0].Conn)).In(v.lang, nil)
		}
	}
	if st.Each != nil {
		p.Item = v.shape(st.ListThing(st.Each.Step, st.Each.Table, st.Each.List), 0)
	}
	if st.List != nil && st.List.Do != contract.ListCompare {
		p.Item = v.shape(st.ListThing(st.List.Step, st.List.Table, st.List.List), 0)
	}
	for _, k := range slices.Sorted(maps.Keys(st.Input)) {
		if v.hides(st.Input[k], st.Place) {
			in := "input."
			if st.Model != nil {
				in = "ask_model."
			}
			p.Hidden = append(p.Hidden, in+k)
		}
	}
	if st.List != nil {
		for name, side := range map[string]*contract.OwnSide{"first": st.List.First, "second": st.List.Second} {
			if side == nil {
				continue
			}
			of := contract.OwnValue{Formula: side.Formula}
			if of.Formula == "" {
				of.Item = side.By
			}
			thing := st.ListThing(side.Step, side.Table, side.List)
			if v.hides(of, func(path []string) *tasks.Shape { return placeIn(thing, nil, path) }) {
				p.Hidden = append(p.Hidden, "list."+name)
			}
		}
		slices.Sort(p.Hidden)
	}
	return p
}

// placeIn is what stands at the path of a value, for a thing and the steps that ran for it.
func placeIn(item *tasks.Shape, steps map[string]*tasks.Shape, path []string) *tasks.Shape {
	switch {
	case path[0] == values.NameItem && item != nil:
		return item.At(strings.Join(path[1:], "."))
	case path[0] == values.NameSteps && len(path) > 1 && steps[path[1]] != nil:
		return steps[path[1]].At(strings.Join(path[2:], "."))
	}
	return nil
}

// result are the columns of the result that AI tools do not get as they are.
func (v draftView) result(d tasks.Def, r *contract.OwnResult) []string {
	var out []string
	for i, c := range r.Columns {
		for _, b := range d.Own.ResultBlocks() {
			at := slices.IndexFunc(d.Stages, func(st tasks.Stage) bool { return st.Key == b.Key && st.Each != nil })
			if at < 0 {
				continue
			}
			st, steps := d.Stages[at], map[string]*tasks.Shape{}
			for _, x := range st.Block {
				steps[x.Key] = x.Gives
			}
			item := st.ListThing(st.Each.Step, st.Each.Table, st.Each.List)
			if v.hides(c.Value, func(path []string) *tasks.Shape { return placeIn(item, steps, path) }) {
				out = append(out, "result."+strconv.Itoa(i))
				break
			}
		}
	}
	return out
}

// hides says the value reads something AI tools do not get as it is. An answer is the person's to
// give, and says nothing here.
func (v draftView) hides(x contract.OwnValue, place func([]string) *tasks.Shape) bool {
	for _, r := range x.Reads() {
		if r.Path[0] != values.NameItem && r.Path[0] != values.NameSteps {
			continue
		}
		if sh := place(r.Path); sh != nil && !(r.Size && sh.Whole()) && !sh.Clear(v.visible) {
			return true
		}
	}
	return false
}

// maxDeep is how many lists and objects in one another the editor is told of.
const maxDeep = 4

func (v draftView) shape(s *tasks.Shape, deep int) *client.OwnTaskShape {
	if s == nil {
		return nil
	}
	out := &client.OwnTaskShape{Fields: []client.OwnTaskField{}, Lists: []client.OwnTaskList{}, Open: s.Open}
	var walk func(s *tasks.Shape, path, in string, deep int)
	walk = func(s *tasks.Shape, path, in string, deep int) {
		switch {
		case s.Items != nil:
			if thing := s.Thing(); thing != nil && deep < maxDeep {
				out.Lists = append(out.Lists, client.OwnTaskList{Path: path, Label: v.label(s.Label), Item: *v.shape(thing, deep+1)})
			}
		case s.Fields != nil:
			if deep >= maxDeep {
				return
			}
			if path != "" {
				in = v.label(s.Label)
			}
			if s.Looked && path != "" {
				out.Fields = append(out.Fields, client.OwnTaskField{Path: path, Label: in, Whole: true})
			}
			for _, k := range slices.Sorted(maps.Keys(s.Fields)) {
				walk(s.Fields[k], strings.TrimPrefix(path+"."+k, "."), in, deep+1)
			}
		case path != "":
			out.Fields = append(out.Fields, client.OwnTaskField{Path: path, Label: v.label(s.Label), In: in, Number: s.Number, YesNo: s.YesNo, Hidden: !s.Clear(v.visible)})
		}
	}
	if s.Items != nil {
		walk(s, "", "", deep)
		return out
	}
	walk(s, "", "", deep)
	return out
}

func (o *nodeOps) OwnTaskExamples(ctx context.Context, t contract.OwnTask, of client.OwnTaskExampleOf) (client.OwnTaskExamples, error) {
	out := client.OwnTaskExamples{Reads: []string{}, Rows: []client.OwnTaskExample{}, Counts: map[string]map[string]int{}}
	e, err := o.taskEngine()
	if err != nil {
		return out, err
	}
	conns, err := e.Conns(ctx)
	if err != nil {
		return out, err
	}
	systemsByName(t, conns)
	x, err := e.Examples(ctx, t, tasks.ExampleOf{Step: of.Step, Value: of.Value, Side: of.Side, Inputs: of.Inputs, Compare: of.Compare, Tables: of.Tables})
	if err != nil {
		return out, taskProblem(ctx, err)
	}
	lang := i18n.From(ctx)
	if x.Comparison != nil {
		shown := shownView(texts{lang: lang}, x.Comparison)
		for _, warning := range x.Warnings {
			shown.Says = append(shown.Says, warning.In(lang, nil))
		}
		out.Comparison = &shown
	}
	if x.Reads != nil {
		out.Reads = x.Reads
	}
	if x.Counts != nil {
		out.Counts = x.Counts
	}
	if len(x.Unread) > 0 {
		out.Unread = make(map[string]string, len(x.Unread))
		for key, problem := range x.Unread {
			out.Unread[key] = problem.In(lang, nil)
		}
	}
	for _, r := range x.Rows {
		row := client.OwnTaskExample{Name: r.Name, Read: r.Read, Value: r.Value}
		if row.Read == nil {
			row.Read = []string{}
		}
		if r.Why != nil {
			row.Why = r.Why.In(lang, nil)
		}
		out.Rows = append(out.Rows, row)
	}
	out.Of = x.Of
	if x.Note != nil {
		out.Note = x.Note.In(lang, nil)
	}
	return out, nil
}

func (o *nodeOps) OwnTaskAnswers(ctx context.Context, t contract.OwnTask, of client.OwnTaskAnswersOf) (client.OwnTaskAnswers, error) {
	out := client.OwnTaskAnswers{Rows: []client.OwnTaskAnswer{}}
	e, err := o.taskEngine()
	if err != nil {
		return out, err
	}
	conns, err := e.Conns(ctx)
	if err != nil {
		return out, err
	}
	systemsByName(t, conns)
	x, err := e.LookAnswers(o.runCtx(ctx), t, tasks.AnswersAsk{Step: of.Step, Inputs: of.Inputs, Tables: of.Tables, By: tasks.By{Tool: activity.ClientTool, Who: rules.From(ctx)}})
	if err != nil {
		return out, taskProblem(ctx, err)
	}
	lang := i18n.From(ctx)
	for _, r := range x.Rows {
		row := client.OwnTaskAnswer{Name: r.Name}
		if r.Shown != nil {
			shown := shownView(texts{lang: lang}, r.Shown)
			row.Shown = &shown
		}
		if r.NotSure != nil {
			row.NotSure = r.NotSure.In(lang, nil)
		}
		if why := cmp.Or(r.LeftOut, r.Note); why != nil {
			row.Why = why.In(lang, nil)
		}
		out.Rows = append(out.Rows, row)
	}
	out.Of = x.Of
	if x.Note != nil {
		out.Note = x.Note.In(lang, nil)
	}
	if x.Questions != nil {
		out.Questions = x.Questions.Msg().In(lang, nil)
	}
	return out, nil
}

func (o *nodeOps) OwnTaskInWords(ctx context.Context, id, words string, t contract.OwnTask) (client.OwnTaskWords, error) {
	var out client.OwnTaskWords
	switch {
	case strings.TrimSpace(words) == "":
		return out, client.Problemf(http.StatusBadRequest, "Say what the task should do otherwise.")
	case utf8.RuneCountInString(words) > maxWords:
		return out, client.Problemf(http.StatusBadRequest, "Say it in at most %d characters.", maxWords)
	}
	e, err := o.taskEngine()
	if err != nil {
		return out, err
	}
	conns, err := e.Conns(ctx)
	if err != nil {
		return out, err
	}
	systemsByName(t, conns)
	cs, err := o.copyState(true)
	if err != nil {
		return out, err
	}
	x, err := scripts.HandOver(t, words, copies.NewScanner(cs.words).Scan)
	if errors.Is(err, scripts.ErrFormulaNames) {
		return out, client.Problemf(http.StatusBadRequest, "A formula in this task holds a value your AI tool does not get, so change the task here instead.")
	}
	if err != nil {
		return out, err
	}
	store, err := o.scriptStore()
	if err != nil {
		return out, err
	}
	if len(x.Marks) > 0 && store.NoValues != nil && store.NoValues() {
		return out, client.Problemf(http.StatusBadRequest, "This computer keeps no value for an AI tool to name, and the task holds some: change the task here instead.")
	}
	x.Own = id
	if x, err = store.Save(scripts.Preview{Script: x}); err != nil {
		return out, err
	}
	return client.OwnTaskWords{ID: x.ID, Request: x.Request()}, nil
}

func (o *nodeOps) OwnTaskWords(ctx context.Context, id string) (client.OwnTaskWords, error) {
	var out client.OwnTaskWords
	store, err := o.scriptStore()
	if err != nil {
		return out, err
	}
	list := store.Find(id)
	if len(list) != 1 || list[0].Words == "" {
		return out, client.Problemf(http.StatusNotFound, "This request is no longer here.")
	}
	out.ID, out.Request = list[0].ID, list[0].Request()
	for _, w := range store.WrittenStore.List() {
		if w.For == out.ID && !w.Dismissed {
			o.revealedJob(ctx, &w)
			out.Written, out.Task = w.ID, &w.Task
			break
		}
	}
	return out, nil
}

// changedFrom is the person's own task that w, which an AI tool wrote, is a newer version of, or nil.
func (o *nodeOps) changedFrom(e *tasks.Engine, w *tasks.Written) *client.OwnTaskOver {
	if w.For == "" {
		return newerThan(e, &w.Task)
	}
	for _, x := range (scripts.Store{WrittenStore: e.Written()}).Find(w.For) {
		if f, err := e.Own().Get(x.Own); err == nil && x.Own != "" && f.Path == "" {
			return &client.OwnTaskOver{ID: f.Task.ID, Name: f.Task.Name}
		}
	}
	return nil
}
