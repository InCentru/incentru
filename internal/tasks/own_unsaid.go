// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"slices"
	"strconv"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
)

// unsaid is what to do about a problem that is only something the person has not said yet, or nil.
// The part is empty until they choose, so it says what to choose and not what is wrong with the file.
func unsaid(t contract.OwnTask, p contract.OwnProblem) *i18n.Msg {
	say := func(empty bool, m i18n.Msg) *i18n.Msg {
		if !empty {
			return nil
		}
		return &m
	}
	name, rest, _ := strings.Cut(p.Part, ".")
	if p.Step == "" {
		n, err := strconv.Atoi(rest)
		switch name {
		case "name":
			return say(strings.TrimSpace(t.Name) == "", i18n.F("Give the task a name."))
		case "ask":
			i := slices.IndexFunc(t.Inputs, func(q contract.OwnInput) bool { return q.Key == rest })
			return say(i >= 0 && strings.TrimSpace(t.Inputs[i].Label) == "", i18n.F("Write the question."))
		case "message":
			m := t.Messages[rest]
			if strings.TrimSpace(m.Name) == "" {
				return say(true, i18n.F("Name the message."))
			}
			empty := len(m.Texts) == 0
			for _, w := range m.Texts {
				empty = empty || strings.TrimSpace(w.Text) == ""
			}
			return say(empty, i18n.F("Write the message."))
		case "stop_if":
			return say(slices.ContainsFunc(t.StopIf, func(s contract.OwnStop) bool { return s.MoreThan == nil && s.MoreThanPercent == nil }),
				i18n.F("Say how many is too much."))
		case "result":
			if t.Result == nil || err != nil || n >= len(t.Result.Columns) {
				return nil
			}
			c := t.Result.Columns[n]
			if strings.TrimSpace(c.Name) == "" {
				return say(true, i18n.F("Name the column."))
			}
			return unsaidValue(c.Value)
		}
		return nil
	}
	if i := slices.IndexFunc(t.Tables, func(x contract.OwnTable) bool { return x.Key == p.Step }); i >= 0 {
		x := t.Tables[i]
		blank := func(c contract.OwnColumn) bool { return strings.TrimSpace(c.Label) == "" }
		switch {
		case p.Part != "":
			return nil
		case strings.TrimSpace(x.Label) == "":
			return say(true, i18n.F("Name the list."))
		case len(x.Columns) == 0:
			return say(true, i18n.F("Add a column, or choose where the list is read."))
		}
		return say(slices.ContainsFunc(x.Columns, blank), i18n.F("Name the column."))
	}
	s := stepNamed(t.Steps, p.Step)
	if s == nil {
		return nil
	}
	list := i18n.F("Choose a list.")
	switch name {
	case "each":
		if s.Each == nil {
			return nil
		}
		if n, err := strconv.Atoi(strings.TrimPrefix(rest, "where.")); err == nil && n < len(s.Each.Where) {
			return unsaidWhere(s.Each.Where[n])
		}
		return say(s.Each.Step == "" && s.Each.Table == "", list)
	case "if":
		n, err := strconv.Atoi(rest)
		if err != nil || n >= len(s.If) {
			return nil
		}
		c := s.If[n]
		if c.Ask == "" && c.Item == "" && (c.From == nil || c.From.Value == "") {
			return unsaidWhere(contract.OwnWhere{})
		}
		return unsaidWhere(contract.OwnWhere{Field: "it", Is: c.Is, Value: c.Value})
	case "message":
		return say(s.Message != nil && s.Message.Use == "", i18n.F("Choose a message."))
	case "input":
		return unsaidValue(s.Input[rest])
	case "ask_model":
		if s.AskModel != nil {
			return unsaidAsk(*s.AskModel, rest)
		}
	case "list":
		if s.List != nil {
			return unsaidList(*s.List, list)
		}
	}
	return nil
}

func stepNamed(steps []contract.OwnStep, key string) *contract.OwnStep {
	for i := range steps {
		if steps[i].Key == key {
			return &steps[i]
		}
		if e := steps[i].Each; e != nil {
			if s := stepNamed(e.Steps, key); s != nil {
				return s
			}
		}
	}
	return nil
}

func unsaidWhere(w contract.OwnWhere) *i18n.Msg {
	m := i18n.F("Choose the value the condition is about.")
	if w.Field != "" {
		if w.Is == contract.WhereEmpty || w.Is == contract.WhereNotEmpty || len(w.Values()) > 0 {
			return nil
		}
		m = i18n.F("Say what to compare it with.")
	}
	return &m
}

// unsaidAsk is what a question to a model still needs. part is the part of it a problem is at.
func unsaidAsk(m contract.OwnModelAsk, part string) *i18n.Msg {
	var out i18n.Msg
	if n, err := strconv.Atoi(strings.TrimPrefix(part, "look_at.")); err == nil {
		if n < 0 || n >= len(m.LookAt) {
			return nil
		}
		if wrong := unsaidValue(m.LookAt[n].Value); wrong != nil || strings.TrimSpace(m.LookAt[n].Name) != "" {
			return wrong
		}
		out = i18n.F("Name what the model looks at.")
		return &out
	}
	nameless := func(list []contract.OwnChoice) bool {
		return len(list) < 2 || slices.ContainsFunc(list, func(c contract.OwnChoice) bool { return strings.TrimSpace(c.Value) == "" })
	}
	switch {
	case strings.TrimSpace(m.Question) == "":
		out = i18n.F("Write the question.")
	case len(m.LookAt) == 0:
		out = i18n.F("Choose what the model looks at.")
	case m.Write != nil:
		return nil
	case len(m.Fields) == 0 && nameless(m.Choose):
		out = i18n.F("Write at least two answers it can choose from.")
	case slices.ContainsFunc(m.Fields, func(f contract.OwnAnswerField) bool { return strings.TrimSpace(f.Label) == "" }):
		out = i18n.F("Name the field.")
	case slices.ContainsFunc(m.Fields, func(f contract.OwnAnswerField) bool {
		return f.Kind == contract.AnswerChoice && nameless(f.Choose)
	}):
		out = i18n.F("Write at least two answers it can choose from.")
	default:
		return nil
	}
	return &out
}

func unsaidValue(v contract.OwnValue) *i18n.Msg {
	if v.Always != nil || v.Ask != "" || v.Item != "" || v.DaysAgo != nil || v.Text != "" || v.Formula != "" || v.From != nil && v.From.Value != "" {
		return nil
	}
	m := i18n.F("Say what goes here.")
	return &m
}

func unsaidList(l contract.OwnList, list i18n.Msg) *i18n.Msg {
	var m i18n.Msg
	none := func(step, table string) bool { return step == "" && table == "" }
	if l.Do == contract.ListCompare {
		var a, b contract.OwnSide
		if l.First != nil {
			a = *l.First
		}
		if l.Second != nil {
			b = *l.Second
		}
		switch {
		case none(a.Step, a.Table) || none(b.Step, b.Table):
			m = i18n.F("Choose the two lists.")
		case l.By == "" && (a.By == "" && a.Formula == "" || b.By == "" && b.Formula == ""):
			m = i18n.F("Choose what is the same in both lists.")
		case slices.ContainsFunc(l.Fields, func(f contract.OwnField) bool { return f.First == "" || f.Second == "" }):
			m = i18n.F("Choose the field to compare in both lists.")
		default:
			return nil
		}
		return &m
	}
	if none(l.Step, l.Table) {
		return &list
	}
	needsBy := l.Do == contract.ListSort || l.Do == contract.ListGroup || l.Do == contract.ListLookup
	switch {
	case l.Do == contract.ListFilter && len(l.Where) == 0:
		m = i18n.F("Add a condition.")
	case l.Do == contract.ListFilter:
		for _, w := range l.Where {
			if wrong := unsaidWhere(w); wrong != nil {
				return wrong
			}
		}
		return nil
	case l.Do == contract.ListKeep && len(l.Fields) == 0:
		m = i18n.F("Choose what to keep.")
	case l.Do == contract.ListLookup && (l.In == nil || none(l.In.Step, l.In.Table)):
		m = i18n.F("Choose the list to look in.")
	case needsBy && l.By == "", l.Do == contract.ListLookup && l.In.By == "":
		m = i18n.F("Choose the field to go by.")
	default:
		return nil
	}
	return &m
}
