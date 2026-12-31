// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"errors"
	"fmt"
	"maps"
	"slices"
)

// OwnProblem is one thing that is wrong with a task somebody is still writing.
type OwnProblem struct {
	// Step is the key of the step or the table it is in, or "" for the task itself.
	Step string
	// Part is what in it is wrong: "run", "each", "each.where.<n>", "list", "message", "if.<n>", "input.<key>",
	// "ask_model", "ask_model.question", "ask_model.look_at" or "ask_model.look_at.<n>".
	// Of the task itself: "name", "description", "steps", "ask.<key>", "message.<key>", "stop_if", "when", "most_questions", "result"
	// or "result.<n>". The numbers count from 0. It is "" for the step as a whole.
	Part string
	// Why is one of the DraftWhy words when what is wrong is only that something is not there yet.
	Why string
	Err error
}

// What a task somebody is still writing can still need.
const (
	DraftNoStep   = "no step"   // the task, or a block, has no step
	DraftNotUsed  = "not used"  // no step uses the answer or the table
	DraftNoItem   = "no item"   // no step of the block uses the thing it runs for
	DraftTooLarge = "too large" // the file is
)

// draft collects what is wrong with a task, in place of stopping at the first of it.
type draft struct {
	found []OwnProblem
	// broken are the steps and tables of which too little is right to say what they do.
	broken map[string]bool
}

// wrong is err, or nil when it was collected. Of a part "", "run", "each", "list" or "ask_model" the step is
// broken.
func (o ownSight) wrong(step, part string, err error) error {
	if err == nil || o.draft == nil {
		return err
	}
	o.draft.found = append(o.draft.found, OwnProblem{Step: step, Part: part, Err: err})
	switch part {
	case "", "run", "each", "list", "ask_model":
		o.draft.broken[step] = true
	}
	return nil
}

// lacks is wrong for what is only not there yet.
func (o ownSight) lacks(step, part, why string, err error) error {
	if o.draft == nil {
		return err
	}
	o.draft.found = append(o.draft.found, OwnProblem{Step: step, Part: part, Why: why, Err: err})
	return nil
}

// OwnDraft is a task of version 2 that somebody is still writing.
type OwnDraft struct {
	// Task is the task without the parts that are wrong, so that the rest can still be looked at.
	Task     OwnTask
	Problems []OwnProblem
	// Broken are the keys of the steps and tables of which too little is right to say what they do.
	Broken map[string]bool
}

// CheckOwnDraft finds everything that is wrong with the task where CheckOwnTask stops at the first
// of it. It finds nothing exactly when CheckOwnTask does.
func CheckOwnDraft(t OwnTask) OwnDraft {
	d := &draft{broken: map[string]bool{}}
	o := ownSight{t: t, inputs: map[string]OwnInput{}, before: map[string]OwnStep{}, inside: map[string]OwnStep{}, all: map[string]bool{}, tables: map[string]OwnTable{}, draft: d}
	_ = o.wrong("", "name", ownText("the name", t.Name, MaxOwnName, true, false))
	_ = o.wrong("", "description", ownText("the description", t.Description, MaxOwnDescription, false, true))
	for _, in := range t.Inputs {
		if _, twice := o.inputs[in.Key]; twice {
			_ = o.wrong("", "ask."+in.Key, fmt.Errorf("input %q is there twice", in.Key))
			continue
		}
		if _, err := checkOwnInputs([]OwnInput{in}); err != nil {
			_ = o.wrong("", "ask."+in.Key, err)
		}
		o.inputs[in.Key] = in // the steps that use it are not wrong too
	}
	if len(t.Steps) == 0 {
		_ = o.lacks("", "steps", DraftNoStep, errors.New("a task has at least one step"))
	}
	_ = checkOwnSteps2In(o)
	asked := t.asked()
	for _, in := range t.Inputs {
		if !asked[in.Key] {
			_ = o.lacks("", "ask."+in.Key, DraftNotUsed, fmt.Errorf("no step uses the answer to %q", in.Label))
		}
	}
	if len(d.found) == 0 {
		// Whatever the rest of the check says.
		if err := checkOwnSize(t); err != nil {
			_ = o.lacks("", "", DraftTooLarge, err)
		} else {
			_ = o.wrong("", "", CheckOwnTask(t))
		}
	}
	return OwnDraft{Task: d.without(t), Problems: d.found, Broken: d.broken}
}

// without is the task without its wrong details and conditions, rules and result.
func (d *draft) without(t OwnTask) OwnTask {
	bad := map[[2]string]bool{}
	for _, p := range d.found {
		bad[[2]string{p.Step, p.Part}] = true
	}
	details := func(step string, in map[string]OwnValue) map[string]OwnValue {
		out := maps.Clone(in)
		maps.DeleteFunc(out, func(k string, _ OwnValue) bool { return bad[[2]string{step, "input." + k}] })
		return out
	}
	out, _ := t.EditSteps(func(s *OwnStep) error {
		if u := s.Message; u != nil {
			gone := bad[[2]string{s.Key, "message"}] || bad[[2]string{"", "message." + u.Use}]
			for _, key := range u.Fills(t.Messages[u.Use]) {
				gone = gone || bad[[2]string{s.Key, "input." + key}]
			}
			if gone {
				s.Message = nil
			}
		}
		s.Input = details(s.Key, s.Input)
		if s.AskModel != nil {
			ask := *s.AskModel
			ask.LookAt = nil
			for i, l := range s.AskModel.LookAt {
				if !bad[[2]string{s.Key, fmt.Sprintf("ask_model.look_at.%d", i)}] {
					ask.LookAt = append(ask.LookAt, l)
				}
			}
			s.AskModel = &ask
		}
		conditions := []OwnCondition{}
		for i, c := range s.If {
			if !bad[[2]string{s.Key, fmt.Sprintf("if.%d", i)}] {
				conditions = append(conditions, c)
			}
		}
		s.If = conditions
		if s.Each != nil {
			each := *s.Each
			each.Where = nil
			for i, w := range s.Each.Where {
				if !bad[[2]string{s.Key, fmt.Sprintf("each.where.%d", i)}] {
					each.Where = append(each.Where, w)
				}
			}
			s.Each = &each
		}
		return nil
	})
	out.Messages = maps.Clone(t.Messages)
	maps.DeleteFunc(out.Messages, func(k string, _ OwnMessage) bool { return bad[[2]string{"", "message." + k}] })
	out.Tables = slices.Clone(t.Tables)
	for i, tb := range out.Tables {
		if tb.From != nil {
			from := *tb.From
			from.Input = details(tb.Key, from.Input)
			out.Tables[i].From = &from
		}
	}
	if bad[[2]string{"", "stop_if"}] {
		out.StopIf = nil
	}
	if bad[[2]string{"", "most_questions"}] {
		out.MostQuestions = 0
	}
	if bad[[2]string{"", "when"}] {
		out.When = nil
	}
	return out
}

// NotEarlierError is the key of a step that something uses, when no step before it has the key: it
// is gone, or it comes later.
type NotEarlierError string

func (e NotEarlierError) Error() string { return fmt.Sprintf("%q is not an earlier step", string(e)) }
