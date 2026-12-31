// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
)

// SampleStep is what a step of a sample came to.
type SampleStep struct {
	Key string
	// Values are what its texts and formulas make.
	Values []SampleValue
	// Shown is what a list step gives.
	Shown *Shown
	// Note says why there are no values: the step is left out, waits for a change, or cannot run.
	Note *i18n.Msg
	// Steps are those of a block, for the first thing it goes through.
	Steps []SampleStep
}

// SampleValue is what a text or a formula makes, for the detail with the label.
type SampleValue struct{ Label, Value string }

// Sample works out what the texts, formulas and lists of the task t make now. It only reads: no
// change is made, and none is checked in its system either.
func (e *Engine) Sample(ctx context.Context, t contract.OwnTask, inputs map[string]any) ([]SampleStep, error) {
	d, err := e.OwnDef(ctx, t)
	if err != nil {
		return nil, err
	}
	p, err := e.plan(ctx, d, Request{Inputs: inputs, sample: true}, nil, planFrom{searcher: e.searcher(ctx), conns: e.conns})
	if err != nil {
		return nil, err
	}
	return sampleOf(p.Systems), nil
}

func sampleOf(systems []*System) []SampleStep {
	var out []SampleStep
	for _, s := range systems {
		x := SampleStep{Key: s.Stage}
		if n := len(out); n > 0 && out[n-1].Key == s.Stage {
			continue // the same step on another connection
		}
		switch failed := s.failedRead(); {
		case s.LeftOut != nil:
			x.Note = s.LeftOut
		case s.Blocked != nil:
			x.Note = s.Blocked
		case s.Things != nil:
			x.Steps = sampleOf(s.Things.inner)
		case s.Later:
			x.Note = note(i18n.F("It uses what a change before it gives, so it is worked out when the task runs."))
		case failed:
			x.Note = note(i18n.F("%s could not be read in %s.", i18n.M(s.StageTitle), i18n.V(s.Conn)))
		case s.NotSure != nil:
			x.Note = s.NotSure
		case s.List != nil || s.Watch || s.Model != nil:
			x.Shown = s.Steps[0].Items[0].Shown
		}
		for _, g := range s.Given {
			if v, ok := s.sampled[g.Key]; ok && (g.Text != "" || g.Formula != "") {
				x.Values = append(x.Values, SampleValue{g.Label, inWords(v)})
			}
		}
		out = append(out, x)
	}
	return out
}

func (s *System) failedRead() bool {
	for _, st := range s.Steps {
		if !st.Changes && st.State == StateFailed {
			return true
		}
	}
	return false
}
