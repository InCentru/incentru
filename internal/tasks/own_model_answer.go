// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/localmodel"
	"github.com/InCentru/incentru/internal/masking"
)

// answerWith tells the model the form of the answer.
func answerWith(m contract.OwnModelAsk) any {
	switch {
	case m.Write != nil:
		return map[string]any{"text": map[string]any{"most_characters": m.Write.Longest()}}
	case len(m.Choose) > 0:
		return map[string]any{"one_of": m.Choose}
	}
	fields := make([]any, len(m.Fields))
	for i, f := range m.Fields {
		x := map[string]any{"key": f.Key, "label": f.Label, "kind": kindSays(f.Kind)}
		if f.Kind == contract.AnswerChoice {
			x["one_of"] = f.Choose
		}
		fields[i] = x
	}
	return map[string]any{"object_with": fields, "not_there": nil}
}

func kindSays(kind string) string {
	switch kind {
	case contract.AnswerDate:
		return "a date as YYYY-MM-DD"
	case contract.AnswerYesNo:
		return "true or false"
	case contract.AnswerChoice:
		return "one of the values"
	case contract.AnswerNumber:
		return "a number"
	}
	return fmt.Sprintf("a text of at most %d characters", contract.MaxFieldText)
}

// answerFormat is the form of the answer as a JSON Schema, for a service that keeps to one.
func answerFormat(m contract.OwnModelAsk) map[string]any {
	object := func(props map[string]any, keys []any) map[string]any {
		return map[string]any{"type": "object", "properties": props, "required": keys, "additionalProperties": false}
	}
	oneOf := func(list []contract.OwnChoice) map[string]any {
		values := make([]any, 0, len(list)+1)
		for _, c := range list {
			values = append(values, c.Value)
		}
		return map[string]any{"type": []any{"string", "null"}, "enum": append(values, nil)}
	}
	maybe := func(kind string) map[string]any { return map[string]any{"type": []any{kind, "null"}} }
	var answer map[string]any
	switch {
	case m.Write != nil:
		answer = maybe("string")
	case len(m.Choose) > 0:
		answer = oneOf(m.Choose)
	default:
		props, keys := map[string]any{}, []any{}
		for _, f := range m.Fields {
			switch f.Kind {
			case contract.AnswerNumber:
				props[f.Key] = maybe("number")
			case contract.AnswerYesNo:
				props[f.Key] = maybe("boolean")
			case contract.AnswerChoice:
				props[f.Key] = oneOf(f.Choose)
			default:
				props[f.Key] = maybe("string")
			}
			keys = append(keys, f.Key)
		}
		answer = object(props, keys)
		answer["type"] = []any{"object", "null"}
	}
	return map[string]any{"type": "json_schema", "json_schema": map[string]any{"name": "answer", "strict": true,
		"schema": object(map[string]any{"sure": map[string]any{"type": "boolean"}, "answer": answer}, []any{"sure", "answer"})}}
}

// readAnswer reads what the model said. wrong says, in words of incentru's own, why it cannot be used.
func readAnswer(m contract.OwnModelAsk, said map[string]any) (out map[string]any, sure bool, wrong string) {
	if calls, _ := said["tool_calls"].([]any); len(calls) > 0 {
		return nil, false, "you have no tools. Answer with the JSON object alone."
	}
	if said["finish_reason"] == "length" {
		return nil, false, "it was cut off because it was too long."
	}
	content, _ := said["content"].(string)
	var x struct {
		Sure   *bool `json:"sure"`
		Answer any   `json:"answer"`
	}
	if raw := localmodel.JSONObject(content); raw == nil || json.Unmarshal(raw, &x) != nil || x.Sure == nil {
		return nil, false, `it was not a JSON object with "sure" and "answer".`
	}
	if !*x.Sure {
		return nil, false, ""
	}
	if len(m.Fields) == 0 {
		var v any
		if m.Write != nil {
			v, wrong = writtenText(x.Answer, m.Write.Longest())
			if v == nil && wrong == "" {
				wrong = "the text was empty."
			}
		} else {
			v, wrong = chosenValue(x.Answer, m.Choose)
		}
		if wrong != "" {
			return nil, false, wrong
		}
		return map[string]any{contract.ModelAnswer: v}, true, ""
	}
	fields, ok := x.Answer.(map[string]any)
	if !ok {
		return nil, false, `"answer" was not an object with the keys that were asked for.`
	}
	out = map[string]any{}
	for _, f := range m.Fields {
		v, wrong := fieldValue(f, fields[f.Key])
		if wrong != "" {
			return nil, false, fmt.Sprintf("%q: %s", f.Key, wrong)
		}
		out[f.Key] = v
	}
	return out, true, ""
}

func fieldValue(f contract.OwnAnswerField, v any) (any, string) {
	if v == nil {
		return nil, ""
	}
	switch f.Kind {
	case contract.AnswerNumber:
		if n, ok := v.(float64); ok && !math.IsInf(n, 0) && !math.IsNaN(n) {
			return n, ""
		}
		return nil, "it was not a number."
	case contract.AnswerYesNo:
		if yes, ok := v.(bool); ok {
			return yes, ""
		}
		return nil, "it was not true or false."
	case contract.AnswerDate:
		if day, ok := v.(string); ok {
			if _, err := time.Parse(time.DateOnly, day); err == nil {
				return day, ""
			}
		}
		return nil, "it was not a date that exists, written as YYYY-MM-DD."
	case contract.AnswerChoice:
		return chosenValue(v, f.Choose)
	}
	return writtenText(v, contract.MaxFieldText)
}

func chosenValue(v any, list []contract.OwnChoice) (any, string) {
	text, _ := v.(string)
	for _, c := range list {
		if c.Value == text {
			return text, ""
		}
	}
	return nil, "it was not one of the values, written exactly as they are."
}

// writtenText is a text the model wrote, without what nobody sees. It is nil when nothing is left.
func writtenText(v any, most int) (any, string) {
	text, ok := v.(string)
	if !ok {
		return nil, "it was not a text."
	}
	text, _ = masking.CleanText(text)
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if text == "" {
		return nil, ""
	}
	if utf8.RuneCountInString(text) > most {
		return nil, fmt.Sprintf("the text had more than %d characters.", most)
	}
	return text, ""
}

// answersDir holds the answers of models, and answersFor is how long: a task somebody says yes to is
// worked out again before it runs, and has to come to the same.
const (
	answersDir = "answers"
	answersFor = 48 * time.Hour
)

type keptAnswer struct {
	At time.Time   `json:"at"`
	Is modelAnswer `json:"is"`
}

// keptAnswer is the answer to the question with the key, or nil when there is none that still counts.
func (e *Engine) keptAnswer(key string) *modelAnswer {
	if e.cfg.Store == nil {
		return nil
	}
	var kept keptAnswer
	if err := e.cfg.Store.readNote(answersDir, key, &kept); err != nil || kept.Is.Took == 0 || e.cfg.Now().Sub(kept.At) > answersFor {
		return nil
	}
	return &kept.Is
}

func (e *Engine) keepAnswer(key string, got *modelAnswer) {
	if e.cfg.Store == nil {
		return
	}
	var kept keptAnswer
	if err := e.cfg.Store.editNote(answersDir, key, &kept, func() { kept = keptAnswer{At: e.cfg.Now(), Is: *got} }); err != nil {
		e.cfg.Log.Warn("the answer of a model cannot be kept, so it is asked again", "err", err)
	}
}

// AnswersAsk asks for a model's answers for the first things of an unfinished task.
type AnswersAsk struct {
	Step string
	// N is how many things to ask about: 0 is 3, and 5 the most.
	N int
	// Inputs answer the task's questions, and Tables are the rows of the tables a person gives, as text.
	Inputs map[string]any
	Tables map[string]string
	By     By
}

// AnswerLook is a model's answer for one thing.
type AnswerLook struct {
	// Name is what the thing is called, "" when the step runs once.
	Name string
	// Out is the answer by its keys, and Shown the same for a person.
	Out   map[string]any
	Shown *Shown
	// NotSure says why there is no sure answer, LeftOut why the thing is not asked about, and Note why
	// it could not be.
	NotSure, LeftOut, Note *i18n.Msg
}

// AnswersLook are the answers for the first of Of things.
type AnswersLook struct {
	Rows      []AnswerLook
	Of        int
	Questions *Questions
	Note      *i18n.Msg
}

const (
	answersLooked     = 3
	mostAnswersLooked = 5
)

// lookingAnswers is what looking keeps while it asks a model.
type lookingAnswers struct {
	most int
	by   By
	out  *AnswersLook
}

// LookAnswers asks the model of the step about the first things it would be asked about. It changes
// nothing, and the check of the task uses the same answers again.
func (e *Engine) LookAnswers(ctx context.Context, t contract.OwnTask, ask AnswersAsk) (AnswersLook, error) {
	out := AnswersLook{Rows: []AnswerLook{}}
	there := false
	t.Walk(func(s contract.OwnStep, _ int) { there = there || s.Key == ask.Step && s.AskModel != nil })
	if !there {
		return out, &InputError{Msg: i18n.F("No step %s of the task asks a model.", i18n.V(ask.Step))}
	}
	if ask.N <= 0 {
		ask.N = answersLooked
	}
	l := &lookingAnswers{most: min(ask.N, mostAnswersLooked), by: ask.By, out: &out}
	x, err := e.examples(ctx, t, ExampleOf{Step: ask.Step, Inputs: ask.Inputs, Tables: ask.Tables}, nil, l)
	if err != nil {
		return out, err
	}
	if len(out.Rows) == 0 {
		if out.Note = x.Note; out.Note == nil {
			out.Note = note(i18n.F("There is nothing in the list now, so there is nothing to show."))
		}
	}
	return out, nil
}

// lookAnswers goes through the things of a block until there are enough answers.
func (e *Engine) lookAnswers(ctx context.Context, p *Plan, d Def, st Stage, s *System, sc scope, rows rowSet) error {
	l := p.req.look
	l.answers.out.Of += rows.Len()
	id := sc.rowID(st.Each.Step, st.Each.Table, st.Each.List)
	for i := 0; i < min(rows.Len(), maxLookedIn) && len(l.answers.out.Rows) < l.answers.most; i++ {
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

// answer asks the model at the step, for the thing in hand.
func (l *looking) answer(ctx context.Context, e *Engine, p *Plan, d Def, st Stage, off bool, sc scope, done map[string]*System) error {
	s := e.planModel(ctx, p, d, st, off, sc, done)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	x := AnswerLook{Name: strings.Join(l.names, " · "), NotSure: s.NotSure, LeftOut: s.LeftOut}
	if len(s.Steps) > 0 && len(s.Steps[0].Items) > 0 {
		it := s.Steps[0].Items[0]
		x.Out, _ = it.Out.(map[string]any)
		x.Shown = it.Shown
		if it.State == StateFailed && it.Message != "" {
			x.Note = note(i18n.V(it.Message))
		}
	}
	if x.Note == nil && x.NotSure == nil {
		x.Note = s.Blocked
	}
	l.answers.out.Rows = append(l.answers.out.Rows, x)
	l.answers.out.Questions = p.asks.count()
	return nil
}
