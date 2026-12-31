// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/tasks"
)

// showModel prints what a step asks a model, and what the model gets to see.
func showModel(w io.Writer, st tasks.Stage, titles map[string]string, indent string) {
	m := st.Model
	fmt.Fprintf(w, "%sQuestion: %s\n", indent, m.Question)
	for _, l := range m.LookAt {
		fmt.Fprintf(w, "%sLooks at %s: %s\n", indent, l.Name, comesFrom(l.Value, titles))
	}
	values := func(list []contract.OwnChoice) string {
		out := make([]string, len(list))
		for i, c := range list {
			out[i] = c.Value
		}
		return strings.Join(out, ", ")
	}
	switch {
	case m.Write != nil:
		fmt.Fprintf(w, "%sAnswers with a text of at most %d characters\n", indent, m.Write.Longest())
	case len(m.Choose) > 0:
		fmt.Fprintf(w, "%sAnswers with one of: %s\n", indent, values(m.Choose))
	}
	for _, f := range m.Fields {
		kind := map[string]string{contract.AnswerYesNo: "yes or no"}[f.Kind]
		if f.Kind == contract.AnswerChoice {
			kind = "one of " + values(f.Choose)
		}
		fmt.Fprintf(w, "%sFinds %s (%s): %s\n", indent, f.Label, f.Key, cmp.Or(kind, "a "+f.Kind))
	}
	for _, p := range st.Def.Parts {
		fmt.Fprintf(w, "%s%s\n", indent, tasks.ModelWhere(modelRunsHere(p.Conn)).English())
	}
}

// tasksAnswers asks the model of a step about the first things of its list.
func tasksAnswers(ctx context.Context, e *tasks.Engine, id string, ask tasks.AnswersAsk, inputs, rows []string, asJSON bool, stdout, stderr io.Writer) int {
	own, err := e.Own().Get(strings.TrimPrefix(id, tasks.PrefixOwn))
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if ask.Inputs, err = givenInputs(inputs); err != nil {
		return complain(stderr, 2, "%v", err)
	}
	if ask.Tables, err = messageTables(own.Task, rows); err != nil {
		return complain(stderr, 2, "%v", err)
	}
	ask.By = tasks.By{Tool: activity.ClientTool}
	x, err := e.LookAnswers(ctx, own.Task, ask)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if asJSON {
		type row struct {
			Name    string         `json:"name,omitempty"`
			Answer  map[string]any `json:"answer,omitempty"`
			NotSure bool           `json:"not_sure,omitempty"`
			Why     string         `json:"why,omitempty"`
		}
		out := []row{}
		for _, r := range x.Rows {
			y := row{Name: r.Name, Answer: r.Out, NotSure: r.NotSure != nil}
			if why := cmp.Or(r.NotSure, r.LeftOut, r.Note); why != nil {
				y.Why = why.English()
			}
			out = append(out, y)
		}
		return printJSON(stdout, stderr, out)
	}
	for _, r := range x.Rows {
		if r.Name != "" {
			fmt.Fprintln(stdout, r.Name)
		}
		switch {
		case r.NotSure != nil:
			fmt.Fprintf(stdout, "      Not sure: %s\n", r.NotSure.English())
		case r.LeftOut != nil:
			fmt.Fprintf(stdout, "      Not asked: %s\n", r.LeftOut.English())
		case r.Note != nil:
			fmt.Fprintf(stdout, "      %s\n", r.Note.English())
		case r.Shown != nil:
			printShown(stdout, r.Shown)
		}
	}
	if x.Note != nil {
		fmt.Fprintln(stdout, x.Note.English())
	}
	if x.Questions != nil {
		fmt.Fprintf(stdout, "\n%s Nothing was changed.\n", x.Questions.Msg().English())
	}
	return 0
}
