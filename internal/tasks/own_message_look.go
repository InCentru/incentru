// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
)

// maxLookedIn is how many things of an outer list are gone through to find the one that is asked for.
const maxLookedIn = 50

// MessageAsk asks for a message as a task would send it.
type MessageAsk struct {
	// Message is the key of the message, and Step the step that sends it: without one, the first that does.
	Message, Step string
	// N is the number of the thing it is for, when the step runs for each one in a list. 0 is the first.
	N int
	// Language is the one of its languages to show, instead of the one the step would choose.
	Language string
	// Inputs answer the task's questions, and Tables are the rows of the tables a person gives, as text.
	Inputs map[string]any
	Tables map[string]string
}

// MessageLook is a message as the task would send it now.
type MessageLook struct {
	// Name is what the thing it is for is called, N its number and Of how many there are; Of is 0 when the
	// step runs once.
	Name  string
	N, Of int
	// Language is the one it is in, and Subject, Text and HTML the words with the values in them.
	Language            string
	Subject, Text, HTML string
	// Hides says a password in it is shown as Dots.
	Hides bool
	// LeftOut says why this one would not be sent, when a condition leaves it out.
	LeftOut *i18n.Msg
	// Note says why there is nothing to see.
	Note *i18n.Msg

	// Conn is the connection it goes through, and Asks the details of the action a test needs beside the
	// message: the required ones and those the step fills in, such as "to".
	Conn Conn
	Asks []contract.TaskInput

	action string
	// input are the details of the action the message fills in, by the parts, and subject the one of the subject.
	input map[string]any
	first string
}

// lookingWords is what looking keeps while it looks for a message.
type lookingWords struct {
	ask    MessageAsk
	out    *MessageLook
	passed int // the things of earlier lists
	found  bool
}

// LookMessage works out a message for one thing of the task, which can be unfinished. It only reads.
func (e *Engine) LookMessage(ctx context.Context, t contract.OwnTask, ask MessageAsk) (MessageLook, error) {
	out := MessageLook{N: max(1, ask.N), input: map[string]any{}}
	if m, ok := t.Messages[ask.Message]; ok && ask.Language != "" {
		if _, there := m.Texts[ask.Language]; !there {
			return out, &InputError{Msg: i18n.F("The message has no text in %s.", i18n.V(ask.Language))}
		}
	}
	step := ""
	t.Walk(func(s contract.OwnStep, _ int) {
		if s.Message != nil && s.Message.Use == ask.Message && step == "" && (ask.Step == "" || ask.Step == s.Key) {
			step = s.Key
			if s.Each != nil {
				step = s.Block()[0].Key // it is a block of one step
			}
		}
	})
	if step == "" {
		out.Note = note(i18n.F("No step sends this message yet."))
		return out, nil
	}
	w := &lookingWords{ask: ask, out: &out}
	x, err := e.examples(ctx, t, ExampleOf{Step: step, Inputs: ask.Inputs, Tables: ask.Tables}, w, nil)
	if err != nil {
		return out, err
	}
	out.Of = w.passed
	switch {
	case w.found:
	case x.Note != nil:
		out.Note = x.Note
	case w.passed > 0:
		out.Note = note(i18n.P(w.passed, "There is only %d.", "There are only %d."))
	default:
		out.Note = note(i18n.F("There is nothing in the list now, so there is nothing to show."))
	}
	return out, nil
}

// lookWords finds the thing of the block the message is asked for.
func (e *Engine) lookWords(ctx context.Context, p *Plan, d Def, st Stage, s *System, sc scope, rows rowSet) error {
	l := p.req.look
	from, to := 0, min(rows.Len(), maxLookedIn)
	if slices.ContainsFunc(st.Block, func(x Stage) bool { return x.Key == l.Step }) {
		from = l.words.out.N - 1 - l.words.passed
		l.words.passed += rows.Len()
		if from < 0 || from >= rows.Len() {
			return nil
		}
		to = from + 1
	}
	id := sc.rowID(st.Each.Step, st.Each.Table, st.Each.List)
	for i := from; i < to && !l.words.found; i++ {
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

// message works out the parts of the message at the step.
func (l *looking) message(ctx context.Context, e *Engine, p *Plan, d Def, st Stage, sc scope, done map[string]*System) error {
	x := l.words.out
	if len(st.Def.Parts) == 0 {
		l.cannot(whyNot(i18n.F("The system that sends it is not set up on this computer.")))
		return nil
	}
	l.words.found = true
	x.Name = strings.Join(l.names, " · ")
	part := st.Def.Parts[0]
	if st.Def.Action && len(part.Task.Steps) == 1 {
		x.Conn, x.action = part.Conn, part.Task.Steps[0].Action
		for _, in := range st.Def.Inputs {
			if v, set := st.Input[in.Key]; v.Worded == nil && (set || in.Required) {
				x.Asks = append(x.Asks, in)
			}
		}
	}
	s := p.stageSystem(d, st, part, done, map[string]bool{}, false)
	s.judge(e, sc, p.Created)
	x.LeftOut, s.LeftOut, s.Blocked = s.LeftOut, nil, nil
	for _, g := range s.Given {
		if g.Worded == nil {
			continue
		}
		w := *g.Worded
		if l.words.ask.Language != "" {
			w.Default, w.Language = l.words.ask.Language, ""
		}
		g.Worded = &w
		lang, _, err := sc.languageOf(e, w, s)
		if err == nil {
			var v both
			v, err = sc.text(e, g, s)
			x.Language = lang
			text, _ := v.real.(string)
			x.put(w.Part, g.Key, text)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			x.Note = l.whyOf(err)
			return nil
		}
	}
	return nil
}

func (x *MessageLook) put(part, key, text string) {
	switch part {
	case contract.PartSubject:
		x.Subject, x.first = text, key
	case contract.PartHTML:
		x.HTML = text
	default:
		x.Text = text
		if x.first == "" {
			x.first = key
		}
	}
	x.Hides = x.Hides || strings.Contains(text, Dots)
	if text != "" {
		x.input[key] = text
	}
}

// TestMessage sends the message as LookMessage shows it to whoever the person says, with "Test: " before
// it. with are the other details of the action, such as "to": what the task itself has there is never used.
func (e *Engine) TestMessage(ctx context.Context, t contract.OwnTask, ask MessageAsk, with map[string]any, by By) (MessageLook, *Run, error) {
	x, err := e.LookMessage(ctx, t, ask)
	if err != nil {
		return x, nil, err
	}
	if x.Note != nil {
		return x, nil, &ProblemError{*x.Note}
	}
	if x.action == "" {
		return x, nil, &ProblemError{i18n.F("Only a message of a step that runs a single action can be tested.")}
	}
	input := maps.Clone(with)
	if input == nil {
		input = map[string]any{}
	}
	for k, v := range x.input {
		if _, twice := input[k]; twice {
			return x, nil, &InputError{Input: k, Msg: i18n.F("The message fills in %s itself.", i18n.V(k))}
		}
		input[k] = v
	}
	first, _ := input[x.first].(string)
	input[x.first] = "Test: " + first
	p, err := e.planCall(ctx, x.Conn.Name, x.Conn.Connector, x.action, input, by)
	if err != nil {
		return x, nil, err
	}
	r, err := e.Start(context.WithoutCancel(ctx), p.ID, by, time.Time{})
	if err != nil {
		return x, nil, err
	}
	wait, stop := context.WithTimeout(ctx, heldSend)
	defer stop()
	if r, err = e.Wait(wait, r.ID); err != nil {
		return x, nil, err
	}
	if r.State == RunFailed || r.State == RunStopped {
		return x, r, &HeldError{*heldWhy(r)}
	}
	return x, r, nil
}
