// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// OwnModelAsk is a step that asks a connected model one question. The model gets the question and
// what to look at, no tools, and gives an answer of a fixed form: exactly one of Choose, Fields and
// Write is set.
type OwnModelAsk struct {
	// Question is a fixed text. What a system says is never put into it: that is in LookAt, which the
	// model gets apart, as data.
	Question string    `json:"question"`
	LookAt   []OwnLook `json:"look_at"`
	// Choose are the values the answer can be, Fields the values to find, and Write asks for a text.
	Choose []OwnChoice      `json:"choose,omitempty"`
	Fields []OwnAnswerField `json:"fields,omitempty"`
	Write  *OwnWrite        `json:"write,omitempty"`
}

// OwnLook is a value the model gets to look at.
type OwnLook struct {
	Name  string   `json:"name"`
	Value OwnValue `json:"value"`
}

// OwnChoice is a value an answer can be. Means says when it is the right one.
type OwnChoice struct {
	Value string `json:"value"`
	Means string `json:"means,omitempty"`
}

// OwnAnswerField is a value the model finds in what it looks at. It is empty when it is not there.
type OwnAnswerField struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	// Kind is one of AnswerKinds, and Choose the values of AnswerChoice.
	Kind   string      `json:"kind"`
	Choose []OwnChoice `json:"choose,omitempty"`
}

// OwnWrite asks for a text.
type OwnWrite struct {
	// Most is how many characters it may have; 0 is DefaultAnswerText.
	Most int `json:"most,omitempty"`
}

// What OwnAnswerField.Kind can be.
const (
	AnswerText   = "text"
	AnswerNumber = "number"
	AnswerDate   = "date"
	AnswerYesNo  = "yes_no"
	AnswerChoice = "choice"
)

// AnswerKinds are the kinds of a field of an answer.
var AnswerKinds = []string{AnswerText, AnswerNumber, AnswerDate, AnswerYesNo, AnswerChoice}

// ModelAnswer is what a step that asks for a choice or a text gives.
const ModelAnswer = "answer"

// Limits on what a step asks a model.
const (
	MaxModelQuestion  = 2000
	MaxModelLooks     = 10
	MaxModelChoices   = 30
	MaxModelFields    = 10
	MaxAnswerText     = 5000
	DefaultAnswerText = 1500
	// MaxFieldText is the most characters of a text field.
	MaxFieldText = 500
	// DefaultQuestions is how many questions a run asks at most when the task does not say, and
	// MaxQuestions the most it can say.
	DefaultQuestions = 100
	MaxQuestions     = 1000
)

// Questions is how many questions one run of the task asks a model at most.
func (t OwnTask) Questions() int { return cmp.Or(t.MostQuestions, DefaultQuestions) }

// AsksModel says a step of the task asks a model.
func (t OwnTask) AsksModel() bool {
	asks := false
	t.Walk(func(s OwnStep, _ int) { asks = asks || s.AskModel != nil })
	return asks
}

// Longest is how many characters the text may have.
func (w OwnWrite) Longest() int { return cmp.Or(w.Most, DefaultAnswerText) }

// Gives are the names of the values the answer has.
func (m OwnModelAsk) Gives() []string {
	if len(m.Fields) == 0 {
		return []string{ModelAnswer}
	}
	out := make([]string, len(m.Fields))
	for i, f := range m.Fields {
		out[i] = f.Key
	}
	return out
}

// LookKey is the name of the n-th value a step looks at, counted from 0, as a detail of the step.
func LookKey(n int) string { return fmt.Sprintf("look_at.%d", n) }

// Looks are the values the step looks at as details of it, by LookKey.
func (m OwnModelAsk) Looks() map[string]OwnValue {
	out := map[string]OwnValue{}
	for i, l := range m.LookAt {
		out[LookKey(i)] = l.Value
	}
	return out
}

// Details are the values the step is given: its input, or what a model looks at.
func (s OwnStep) Details() map[string]OwnValue {
	if s.AskModel == nil {
		return s.Input
	}
	out := maps.Clone(s.Input)
	if out == nil {
		out = map[string]OwnValue{}
	}
	maps.Copy(out, s.AskModel.Looks())
	return out
}

// askModel checks a step that asks a model.
func (o ownSight) askModel(s OwnStep) error {
	if len(s.Systems) > 0 || len(s.Choices) > 0 || len(s.Input) > 0 || s.Each != nil || len(s.Work) > 0 || s.Message != nil || s.Optional || s.Off {
		return errors.New("a step that asks a model has only system, ask_model and if. To ask for each thing in a list, put it in each.steps")
	}
	if err := checkOwnTarget(o.t, s); err != nil {
		return err
	}
	if _, ok := o.t.Systems[s.System]; !ok {
		if err := o.wrong(s.Key, "run", fmt.Errorf("there is no system %q in the task", s.System)); err != nil {
			return err
		}
	}
	m := s.AskModel
	if err := o.wrong(s.Key, "ask_model.question", checkQuestion(m.Question)); err != nil {
		return err
	}
	if err := o.wrong(s.Key, "ask_model.look_at", checkLooks(m.LookAt)); err != nil {
		return err
	}
	for i, l := range m.LookAt {
		if err := o.wrong(s.Key, fmt.Sprintf("ask_model.look_at.%d", i), o.look(l)); err != nil {
			return fmt.Errorf("look_at %d: %w", i+1, err)
		}
	}
	return o.wrong(s.Key, "ask_model", checkAnswer(*m))
}

func checkQuestion(q string) error {
	if err := ownText("the question", q, MaxModelQuestion, true, true); err != nil {
		return err
	}
	if strings.ContainsAny(q, "{}") {
		return errors.New("the question is a fixed text, without { and }: give the values in look_at, so that nothing in them reads as a part of the question")
	}
	return nil
}

func checkLooks(looks []OwnLook) error {
	if len(looks) == 0 {
		return errors.New("look_at: give at least one value for the model to look at")
	}
	if len(looks) > MaxModelLooks {
		return fmt.Errorf("look_at: at most %d values", MaxModelLooks)
	}
	for i, l := range looks {
		if slices.ContainsFunc(looks[:i], func(x OwnLook) bool { return sameWord(x.Name, l.Name) }) {
			return fmt.Errorf("look_at: %q is there twice", l.Name)
		}
	}
	return nil
}

func sameWord(a, b string) bool { return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) }

func (o ownSight) look(l OwnLook) error {
	if err := ownText("the name", l.Name, MaxOwnLabel, true, false); err != nil {
		return err
	}
	switch v := l.Value; {
	case v.Always != nil || v.DaysAgo != nil || v.Worded != nil:
		return errors.New("give one of item, from, ask, text and formula. What is always the same belongs in the question")
	case v.Ask != "":
		if in, ok := o.inputs[v.Ask]; ok && o.asked(v.Ask) != nil {
			return fmt.Errorf("a model does not get the answer to %q: it is a password, a period or something picked from a system", in.Label)
		}
	}
	return o.value(l.Value)
}

func checkAnswer(m OwnModelAsk) error {
	n := 0
	for _, set := range []bool{len(m.Choose) > 0, len(m.Fields) > 0, m.Write != nil} {
		if set {
			n++
		}
	}
	if n != 1 {
		return errors.New("ask_model: give exactly one of choose, fields and write")
	}
	switch {
	case m.Write != nil:
		if m.Write.Most < 0 || m.Write.Most > MaxAnswerText {
			return fmt.Errorf("write: most is from 1 to %d characters", MaxAnswerText)
		}
		return nil
	case len(m.Choose) > 0:
		return checkChoices(m.Choose)
	case len(m.Fields) > MaxModelFields:
		return fmt.Errorf("fields: at most %d", MaxModelFields)
	}
	for i, f := range m.Fields {
		where := fmt.Sprintf("field %d", i+1)
		switch {
		case !ownKey.MatchString(f.Key):
			return fmt.Errorf("%s: a key is lower-case letters, digits and _, starting with a letter", where)
		case slices.ContainsFunc(m.Fields[:i], func(x OwnAnswerField) bool { return x.Key == f.Key }):
			return fmt.Errorf("the field %q is there twice", f.Key)
		case !slices.Contains(AnswerKinds, f.Kind):
			return fmt.Errorf("%s: the kinds are %s", where, strings.Join(AnswerKinds, ", "))
		case f.Kind != AnswerChoice && len(f.Choose) > 0:
			return fmt.Errorf("%s: only a choice has choose", where)
		}
		if err := ownText(where+": the label", f.Label, MaxOwnLabel, true, false); err != nil {
			return err
		}
		if f.Kind == AnswerChoice {
			if err := checkChoices(f.Choose); err != nil {
				return fmt.Errorf("%s: %w", where, err)
			}
		}
	}
	return nil
}

func checkChoices(list []OwnChoice) error {
	if len(list) < 2 || len(list) > MaxModelChoices {
		return fmt.Errorf("choose: give from 2 to %d values", MaxModelChoices)
	}
	for i, c := range list {
		if err := ownText("choose: a value", c.Value, MaxOwnLabel, true, false); err != nil {
			return err
		}
		if c.Value != strings.TrimSpace(c.Value) {
			return fmt.Errorf("choose: %q starts or ends with a space", c.Value)
		}
		if err := ownText("choose: what a value means", c.Means, 300, false, false); err != nil {
			return err
		}
		if slices.ContainsFunc(list[:i], func(x OwnChoice) bool { return sameWord(x.Value, c.Value) }) {
			return fmt.Errorf("choose: %q is there twice", c.Value)
		}
	}
	return nil
}

func checkMostQuestions(n int) error {
	if n < 0 || n > MaxQuestions {
		return fmt.Errorf("most_questions is from 1 to %d", MaxQuestions)
	}
	return nil
}

// BoundsChanges says one of the rules stops the task at a number of changes, of whatever kind.
func BoundsChanges(rules []OwnStop) bool {
	return slices.ContainsFunc(rules, func(r OwnStop) bool { return r.MoreThan != nil && r.Of == "" })
}
