// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"fmt"
	"strings"
	"testing"
)

// askTask is a task whose block asks a model about each order: ask is the step's ask_model, more what
// else the step has, and top what else the task has.
func askTask(ask, more, top string) string {
	return `{"version":2,"name":"Sort","systems":{"shop":{"integration":"shop"},"model":{"integration":"llm"}}` + top + `,"steps":[
 {"key":"find","system":"shop","action":"list"},
 {"key":"each","each":{"step":"find","list":"orders","steps":[
  {"key":"sort","system":"model","ask_model":` + ask + more + `},
  {"key":"note","system":"shop","action":"note","input":{"id":{"item":"id"},"text":{"from":{"step":"sort","value":"answer"}}}}]}}]}`
}

const (
	askLook   = `"question":"What is it about?","look_at":[{"name":"Subject","value":{"item":"subject"}}]`
	askChoose = `,"choose":[{"value":"access","means":"Accounts"},{"value":"device"}]`
)

func TestAQuestionToAModelIsChecked(t *testing.T) {
	many := func(n int, one string) string {
		return strings.TrimSuffix(strings.Repeat(one+",", n), ",")
	}
	choices := func(n int) string {
		var out []string
		for i := range n {
			out = append(out, fmt.Sprintf(`{"value":"v%d"}`, i))
		}
		return `,"choose":[` + strings.Join(out, ",") + `]`
	}
	right := `{` + askLook + askChoose + `}`
	for name, c := range map[string]struct{ file, want string }{
		"choose":            {askTask(right, "", ""), ""},
		"write":             {askTask(`{`+askLook+`,"write":{"most":300}}`, "", `,"most_questions":5`), ""},
		"with a condition":  {askTask(right, `,"if":[{"item":"subject","is":"not_empty"}]`, ""), ""},
		"no question":       {askTask(`{"question":" ","look_at":[{"name":"S","value":{"item":"subject"}}]`+askChoose+`}`, "", ""), "the question"},
		"nothing to see":    {askTask(`{"question":"What?","look_at":[]`+askChoose+`}`, "", ""), "look_at"},
		"always the same":   {askTask(`{"question":"What?","look_at":[{"name":"S","value":{"always":"x"}}]`+askChoose+`}`, "", ""), "look_at"},
		"eleven looks":      {askTask(`{"question":"What?","look_at":[`+many(11, `{"name":"S","value":{"item":"subject"}}`)+`]`+askChoose+`}`, "", ""), "at most 10"},
		"two forms":         {askTask(`{`+askLook+askChoose+`,"write":{}}`, "", ""), "exactly one"},
		"no form":           {askTask(`{`+askLook+`}`, "", ""), "exactly one"},
		"one choice":        {askTask(`{`+askLook+choices(1)+`}`, "", ""), "choose"},
		"too many choices":  {askTask(`{`+askLook+choices(31)+`}`, "", ""), "choose"},
		"a choice twice":    {askTask(`{`+askLook+`,"choose":[{"value":"a"},{"value":"A"}]}`, "", ""), "twice"},
		"too long a text":   {askTask(`{`+askLook+`,"write":{"most":5001}}`, "", ""), "5000"},
		"too many":          {askTask(right, "", `,"most_questions":1001`), "1000"},
		"optional":          {askTask(right, `,"optional":true`, ""), "cannot be left out by a choice"},
		"with an input":     {askTask(right, `,"input":{"id":{"item":"id"}}`, ""), "has only system"},
		"on an action":      {askTask(right, `,"action":"chat"`, ""), "exactly one"},
		"unknown system":    {strings.Replace(askTask(right, "", ""), `"system":"model"`, `"system":"other"`, 1), `no system "other"`},
		"version 1":         {strings.Replace(askTask(right, "", ""), `"version":2,`, "", 1), "version"},
		"version 1, at top": {`{"name":"Sort","systems":{"model":{"integration":"llm"}},"steps":[{"key":"sort","system":"model","ask_model":` + right + `}]}`, "version"},
	} {
		_, err := ParseOwnTask([]byte(c.file))
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: %v, not %q", name, err, c.want)
		}
	}
}

func TestTheFieldsAModelFindsAreChecked(t *testing.T) {
	file := func(fields string) string {
		return strings.Replace(askTask(`{`+askLook+`,"fields":[`+fields+`]}`, "", ""), `"value":"answer"`, `"value":"device"`, 1)
	}
	device := `{"key":"device","label":"Device","kind":"text"}`
	for name, c := range map[string]struct{ fields, want string }{
		"right":        {device + `,{"key":"due","label":"Due","kind":"date"},{"key":"how","label":"How","kind":"choice","choose":[{"value":"a"},{"value":"b"}]}`, ""},
		"no such kind": {device + `,{"key":"x","label":"X","kind":"money"}`, "kind"},
		"same key":     {device + "," + device, "device"},
		"no label":     {`{"key":"device","label":"","kind":"text"}`, "the label"},
		"no choices":   {device + `,{"key":"how","label":"How","kind":"choice"}`, "choose"},
		"extra choose": {`{"key":"device","label":"Device","kind":"text","choose":[{"value":"a"},{"value":"b"}]}`, "choose"},
	} {
		_, err := ParseOwnTask([]byte(file(c.fields)))
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: %v, not %q", name, err, c.want)
		}
	}
}

func TestARuleThatBoundsAllChanges(t *testing.T) {
	for name, c := range map[string]struct {
		rules string
		want  bool
	}{
		"none":        {``, false},
		"a number":    {`{"more_than":20}`, true},
		"of one kind": {`{"more_than":20,"of":"removed"}`, false},
		"a share":     {`{"more_than_percent":10}`, false},
	} {
		x, err := ParseOwnTask([]byte(askTask(`{`+askLook+askChoose+`}`, "", `,"stop_if":[`+c.rules+`]`)))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := BoundsChanges(x.StopIf); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
