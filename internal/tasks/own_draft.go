// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"errors"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
)

// DraftProblem is one thing that keeps a task somebody is still writing from running here.
type DraftProblem struct {
	// Step and Part are as in contract.OwnProblem. Part is "stop" when the step needs a rule that
	// stops the task.
	Step, Part string
	Msg        i18n.Msg
	// Stops are the rules it needs.
	Stops []contract.OwnStop
}

// Draft is a task somebody is still writing, on this machine's systems.
type Draft struct {
	Def      Def
	Problems []DraftProblem
}

// draftBuild is what an ownBuild keeps for a draft.
type draftBuild struct {
	broken map[string]bool
	found  []DraftProblem
}

// trouble is the problem, or nil when a draft collected it and the build can go on.
func (b *ownBuild) trouble(step, part string, problem *i18n.Msg) *i18n.Msg {
	if problem == nil || b.draft == nil {
		return problem
	}
	// One thing to put right at a time for a value: what is missing comes before what it leads to.
	if !strings.HasPrefix(part, "input.") || !slices.ContainsFunc(b.draft.found, func(p DraftProblem) bool { return p.Step == step && p.Part == part }) {
		b.draft.found = append(b.draft.found, DraftProblem{Step: step, Part: part, Msg: *problem})
	}
	return nil
}

func (b *ownBuild) broken(step string) bool { return b.draft != nil && b.draft.broken[step] }

// Draft finds everything that keeps the task from running here, and what each of its steps gives as
// far as that can be told. A task it finds nothing wrong with is one OwnDef finds no problem in.
func (e *Engine) Draft(ctx context.Context, t contract.OwnTask) (Draft, error) {
	cs, err := e.conns(ctx)
	if err != nil {
		return Draft{}, err
	}
	t.Version = contract.OwnTaskVersion
	checked := contract.CheckOwnDraft(t)
	b := &draftBuild{broken: checked.Broken}
	for _, p := range checked.Problems {
		b.found = append(b.found, DraftProblem{Step: p.Step, Part: p.Part, Msg: draftMsg(t, p)})
	}
	d := e.buildOwn(ctx, Def{}, checked.Task, cs, b)
	if len(b.found) == 0 {
		full, err := e.OwnDef(ctx, t)
		if err != nil {
			return Draft{}, err
		}
		if full.Problem != nil {
			b.found = append(b.found, DraftProblem{Msg: *full.Problem})
		}
	}
	return Draft{Def: d, Problems: b.found}, nil
}

func draftMsg(t contract.OwnTask, p contract.OwnProblem) i18n.Msg {
	switch p.Why {
	case contract.DraftNoStep:
		return i18n.F("Add a step.")
	case contract.DraftNotUsed:
		return i18n.F("No step uses it yet.")
	case contract.DraftNoItem:
		return i18n.F("No step uses the thing in hand yet: put one of its fields into a step.")
	case contract.DraftTooLarge:
		return i18n.F("The task is too large.")
	}
	if m := unsaid(t, p); m != nil {
		return *m
	}
	if gone := contract.NotEarlierError(""); errors.As(p.Err, &gone) {
		return i18n.F("It uses a step that is gone or comes later. Choose again.")
	}
	return i18n.V(p.Err.Error())
}

func ifPart(i int) string { return fmt.Sprintf("if.%d", i) }

func wherePart(i int) string { return fmt.Sprintf("each.where.%d", i) }

func inputPart(key string) string { return "input." + key }

// compared is checkCompared for a draft.
func (b *draftBuild) compared(d Def, st Stage) {
	missing := unstoppedIn(allStages(d.Stages), st, d.Own.StopIf, false)
	if hasStop(missing, contract.OwnStop{}) {
		missing = []contract.OwnStop{missing[slices.IndexFunc(missing, func(r contract.OwnStop) bool { return r.Of == "" })]}
	}
	if len(missing) > 0 {
		b.found = append(b.found, DraftProblem{Step: st.Key, Part: "stop", Stops: missing,
			Msg: i18n.F("It changes what a comparison found, so say when that is too much and the task has to stop.")})
		return
	}
	if problem := d.checkCompared(st); problem != nil {
		b.found = append(b.found, DraftProblem{Step: st.Key, Msg: *problem})
	}
}
