// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/values"
)

// MaxExamples is how many things examples are worked out for.
const MaxExamples = 4

// ExampleOf asks what a value comes to where a step stands.
type ExampleOf struct {
	// Step is the step the value is in. Leave it empty for list counts or a comparison.
	Step  string
	Value contract.OwnValue
	// Side is the list a comparison takes the value over, when it is how the things of that list are
	// matched.
	Side *contract.OwnSide
	// Inputs answer the task's questions.
	Inputs map[string]any
	// Compare asks for the rows of this comparison. Tables supplies pasted rows for its inputs.
	Compare string
	Tables  map[string]string
}

// Examples are what a value comes to for the first things it is worked out for.
type Examples struct {
	// Reads are the paths of the values it reads, as they are written.
	Reads []string
	Rows  []Example
	// Of is how many things there are in all; 0 when the step runs once.
	Of int
	// Note says why there are none.
	Note *i18n.Msg
	// Counts are how many things each step gives, by the step's key and the path of the list. The
	// things a block goes through are at "", as are the rows of a table.
	Counts map[string]map[string]int
	// Unread says why the lists of a step or table could not be read.
	Unread map[string]*i18n.Msg
	// Comparison is the same limited view of the rows as in a run.
	Comparison *Shown
	Warnings   []i18n.Msg
}

// Example is what the value comes to for one thing.
type Example struct {
	// Name is what the thing is called, "" when the step runs once, and Read what stands at each of
	// Reads.
	Name  string
	Read  []string
	Value string
	// Why says why there is no value.
	Why *i18n.Msg
}

// looking is what a plan is made for that only works out examples.
type looking struct {
	ExampleOf
	around map[string]bool // the blocks the step is in
	broken map[string]bool // the steps that are not finished
	before *i18n.Msg       // what went wrong before the step
	names  []string        // the things in hand
	words  *lookingWords   // set when a message is looked for, and not what a value comes to
	// answers is set when the answers of a model are asked for.
	answers *lookingAnswers
	of      int
	out     *Examples
}

// Examples works out what the value comes to now. The task can be unfinished, as long as what the
// value needs is there. It only reads.
func (e *Engine) Examples(ctx context.Context, t contract.OwnTask, of ExampleOf) (Examples, error) {
	return e.examples(ctx, t, of, nil, nil)
}

func (e *Engine) examples(ctx context.Context, t contract.OwnTask, of ExampleOf, words *lookingWords, answers *lookingAnswers) (Examples, error) {
	out := Examples{Counts: map[string]map[string]int{}, Unread: map[string]*i18n.Msg{}}
	draft, err := e.Draft(ctx, t)
	if err != nil {
		return out, err
	}
	d := draft.Def
	d.Problem = nil
	d.Inputs = slices.Clone(d.Inputs)
	for i := range d.Inputs {
		d.Inputs[i].Required = false
	}
	l := &looking{ExampleOf: of, around: map[string]bool{}, broken: map[string]bool{}, out: &out, words: words, answers: answers}
	for _, p := range draft.Problems {
		if p.Step != "" && !strings.HasPrefix(p.Part, "input.") && p.Part != "used" && p.Part != "stop" {
			l.broken[p.Step] = true
		}
	}
	blocksOver(d.Stages, of.Step, l.around)
	d.Tables = slices.DeleteFunc(slices.Clone(d.Tables), func(t TableDef) bool { return l.broken[t.Key] })
	if len(d.Stages) == 0 && len(d.Tables) == 0 {
		return out, nil
	}
	ctx = context.WithValue(ctx, readsKey{}, &e.looks)
	tables := map[string]TableGiven{}
	if of.Compare != "" {
		// Stop at the chosen comparison, before the steps that act on it.
		at := slices.IndexFunc(d.Stages, func(st Stage) bool {
			return st.Key == of.Compare && st.List != nil && st.List.Do == contract.ListCompare
		})
		if at < 0 || l.broken[of.Compare] {
			out.Note = note(i18n.F("Finish the steps before this one to see what it comes to."))
			return out, nil
		}
		d.Stages = d.Stages[:at+1]
	}
	if of.Compare != "" || words != nil || answers != nil {
		for _, t := range d.Tables {
			if text := of.Tables[t.Key]; t.From == nil && text != "" {
				tables[t.Key] = TableGiven{Text: text}
			}
		}
	}
	_, err = e.plan(ctx, d, Request{Inputs: of.Inputs, Tables: tables, sample: true, look: l}, nil, planFrom{searcher: e.searcher(ctx), conns: e.conns})
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	if err != nil {
		out.Note = why(err)
		return out, nil
	}
	if out.Of = l.of; len(out.Rows) == 0 && out.Note == nil && of.Step != "" {
		out.Note = l.before
	}
	return out, nil
}

// blocksOver adds the keys of the blocks the step is in, and reports whether it is among the stages.
func blocksOver(stages []Stage, step string, around map[string]bool) bool {
	for _, st := range stages {
		if st.Key == step {
			return true
		}
		if blocksOver(st.Block, step, around) {
			around[st.Key] = true
			return true
		}
	}
	return false
}

// went keeps the first thing that went wrong before the step.
func (l *looking) went(wrong *i18n.Msg) {
	if l.before == nil {
		l.before = wrong
	}
}

// saw keeps what is known of a step that was worked out.
func (l *looking) saw(s *System) {
	problem := s.Blocked
	if problem == nil && s.failedRead() {
		problem = note(i18n.F("%s could not be read in %s.", i18n.M(s.StageTitle), i18n.V(s.Conn)))
		for _, step := range s.Steps {
			if step.Changes {
				continue
			}
			for _, item := range step.Items {
				if item.State == StateFailed && item.Message != "" {
					problem = note(i18n.F("%s could not be read in %s: %s", i18n.M(s.StageTitle), i18n.V(s.Conn), i18n.V(item.Message)))
					break
				}
			}
		}
	}
	if problem != nil && s.List != nil {
		// Without one of its lists, the step has the same reason as that list.
		for _, from := range s.List.Lists() {
			if unread := l.out.Unread[cmp.Or(from.Step, from.Table)]; unread != nil {
				problem = unread
				break
			}
		}
	}
	if problem != nil {
		l.went(problem)
	}
	if len(l.names) > 0 {
		return // what happens to one thing says little of the task
	}
	switch {
	case problem != nil:
		l.out.Unread[s.Stage] = problem
		return
	case s.LeftOut != nil:
		l.out.Unread[s.Stage] = s.LeftOut
		return
	case s.Later:
		l.out.Unread[s.Stage] = note(i18n.F("It uses what a change before it gives, so it is worked out when the task runs."))
		return
	}
	counts := map[string]int{}
	if s.Things != nil {
		counts[""] = s.Things.Of
	} else if out, state := s.output(); state == StateDone && s.LeftOut == nil && s.Blocked == nil {
		countLists(out, counts)
	}
	if l.Compare != "" && s.Stage == l.Compare && len(s.Steps[0].Items) > 0 {
		it := s.Steps[0].Items[0]
		l.out.Comparison, l.out.Warnings = it.Shown, it.Warnings
	}
	if len(counts) > 0 {
		l.out.Counts[s.Stage] = counts
	}
}

func countLists(out any, counts map[string]int) {
	switch v := out.(type) {
	case []any:
		counts[""] = len(v)
	case map[string]any:
		for k, x := range v {
			if list, ok := x.([]any); ok {
				counts[k] = len(list)
			}
		}
		// The numbers a list step gives count, however much of its lists is here.
		if n, ok := numberOf(v["count"]); ok {
			if _, there := counts[listItems]; there {
				counts[listItems] = int(n)
			}
		}
		if all, ok := v[contract.ListCounts].(map[string]any); ok {
			for k, x := range all {
				if n, ok := numberOf(x); ok {
					counts[k] = int(n)
				}
			}
		}
	}
}

// work is what the value comes to at the step, for the thing in hand or for the first ones of the
// list a comparison matches by it.
func (l *looking) work(ctx context.Context, e *Engine, sc scope) error {
	if l.Side == nil {
		return l.one(ctx, e, sc, strings.Join(l.names, " · "))
	}
	rows, err := sc.things(l.Side.Step, l.Side.Table, l.Side.List)
	if err != nil {
		l.cannot(err)
		return nil
	}
	l.of = rows.Len()
	id := sc.rowID(l.Side.Step, l.Side.Table, l.Side.List)
	for i := range min(rows.Len(), MaxExamples) {
		x, err := rows.At(i)
		if err != nil {
			l.cannot(err)
			return nil
		}
		in := sc
		in.item = &x.both
		if err := l.one(ctx, e, in, rowName(x.real, id)); err != nil {
			return err
		}
	}
	return nil
}

func (l *looking) one(ctx context.Context, e *Engine, sc scope, name string) error {
	paths, err := readsOf(l.Value)
	if err != nil {
		l.out.Note = note(i18n.V(err.Error()))
		return nil
	}
	l.out.Reads = l.out.Reads[:0]
	x := Example{Name: name}
	for _, p := range paths {
		l.out.Reads = append(l.out.Reads, strings.Join(p, "."))
		text := ""
		if v, rest, err := sc.root(e, p, nil); err == nil {
			if found := allAt(v.real, rest); !empty(found) {
				text = inWords(found)
			}
		}
		x.Read = append(x.Read, text)
	}
	var v both
	g := Given{OwnValue: l.Value}
	switch {
	case l.Value.Formula != "":
		v, err = sc.formula(ctx, e, g, nil)
	case l.Value.Text != "":
		v, err = sc.text(e, g, nil)
	default:
		return nil
	}
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case err != nil:
		x.Why = l.whyOf(err)
	case !empty(v.real):
		x.Value = inWords(v.real)
	}
	l.out.Rows = append(l.out.Rows, x)
	return nil
}

func (l *looking) whyOf(err error) *i18n.Msg {
	switch {
	case errors.Is(err, errWaits):
		return note(i18n.F("It uses what a change before it gives, so it is worked out when the task runs."))
	case l.before != nil:
		return l.before
	}
	return msgOf(err)
}

func (l *looking) cannot(err error) {
	if l.out.Note == nil {
		l.out.Note = l.whyOf(err)
	}
}

// readsOf are the paths a text or a formula reads.
func readsOf(v contract.OwnValue) ([][]string, error) {
	var out [][]string
	add := func(p []string) {
		if len(p) > 0 && !slices.ContainsFunc(out, func(x []string) bool { return slices.Equal(x, p) }) {
			out = append(out, p)
		}
	}
	switch {
	case v.Formula != "":
		f, err := values.ParseFormula(v.Formula)
		if err != nil {
			return nil, err
		}
		for _, r := range f.Refs {
			add(r.Path)
		}
	case v.Text != "":
		parts, err := values.ParseText(v.Text)
		if err != nil {
			return nil, err
		}
		for _, p := range parts {
			add(p.Path)
		}
	}
	return out, nil
}

// lookBlock works out the examples for the first things of a block the step is in.
func (e *Engine) lookBlock(ctx context.Context, p *Plan, d Def, st Stage, s *System, sc scope, rows rowSet) error {
	l := p.req.look
	s.Steps[0].Later = true
	if !l.around[st.Key] {
		return nil
	}
	if l.words != nil {
		return e.lookWords(ctx, p, d, st, s, sc, rows)
	}
	if l.answers != nil {
		return e.lookAnswers(ctx, p, d, st, s, sc, rows)
	}
	l.of = rows.Len()
	id := sc.rowID(st.Each.Step, st.Each.Table, st.Each.List)
	for i := range min(rows.Len(), MaxExamples) {
		if len(l.out.Rows) >= MaxExamples {
			break
		}
		row, err := rows.At(i)
		if err != nil {
			l.cannot(err)
			return nil
		}
		l.names = append(l.names, rowName(row.real, id))
		_, err = e.planThing(ctx, &clock{stop: ctx.Done()}, p, d, st, s, sc, row.both, nil)
		l.names = l.names[:len(l.names)-1]
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			l.cannot(whyNot(*why(err)))
		}
	}
	return nil
}

// recentReads are what the systems answered a moment ago, so that the examples of a formula somebody
// is writing do not ask them again for every letter.
type recentReads struct {
	mu   sync.Mutex
	kept map[string]recentRead
}

type recentRead struct {
	r  *agentv2.Result
	at time.Time
}

type readsKey struct{}

const (
	readsKept = time.Minute
	readsMost = 40
)

func (x *recentReads) find(key string, now time.Time) *agentv2.Result {
	x.mu.Lock()
	defer x.mu.Unlock()
	for k, v := range x.kept {
		if now.Sub(v.at) > readsKept {
			delete(x.kept, k)
		}
	}
	return x.kept[key].r
}

func (x *recentReads) keep(key string, r *agentv2.Result, now time.Time) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.kept == nil || len(x.kept) >= readsMost {
		x.kept = map[string]recentRead{}
	}
	x.kept[key] = recentRead{r, now}
}
