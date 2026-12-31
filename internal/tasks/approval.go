// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"slices"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/i18n"
)

// Own reports whether a step of the plan that is on runs an action the user added.
func (p *Plan) Own() bool {
	return slices.ContainsFunc(p.Systems, func(s *System) bool {
		return !s.Off && s.LeftOut == nil && slices.ContainsFunc(s.Steps, func(st *Step) bool { return st.Own && st.On })
	})
}

// Comparisons keeps just the comparisons that were read when the plan was made.
// A comparison inside a block is shown with the thing it ran for.
func (p *Plan) Comparisons(noReveal bool) []*Shown {
	var out []*Shown
	for _, sys := range p.Systems {
		if sys.Off || sys.LeftOut != nil || sys.List == nil || sys.List.Do != contract.ListCompare || len(sys.Steps) == 0 {
			continue
		}
		// A list step has one item once it has run.
		items := sys.Steps[0].Items
		if len(items) == 0 || items[0].Shown == nil {
			continue
		}
		sh := *items[0].Shown
		if noReveal {
			sh.Parts = nil
		}
		out = append(out, &sh)
	}
	return out
}

// Describe puts what the plan changes on c, step by step, for the person who decides on it.
func (p *Plan) Describe(c *approval.Change, noReveal bool) {
	c.Comparisons = p.Comparisons(noReveal)
	c.Own = p.Own()
	if m := p.AtMsg(); m != nil {
		c.Steps = append(c.Steps, approval.Preview{Summary: m.English(), SummaryMsg: m})
	}
	if p.Questions != nil && p.Questions.Asked > 0 {
		m := i18n.F("Answers of a model decide what is done. %s", p.Questions.Msg())
		c.Steps = append(c.Steps, approval.Preview{Summary: m.English(), SummaryMsg: &m})
	}
	for _, m := range append(p.Cuts(), p.NotKnown()...) {
		c.Steps = append(c.Steps, approval.Preview{Summary: m.English(), SummaryMsg: &m})
	}
	for _, sys := range p.Systems {
		if sys.Off || sys.LeftOut != nil {
			continue
		}
		if b := sys.Things; b != nil {
			m := ThingsMsg(sys)
			c.Things = append(c.Things, approval.Things{ID: b.ID, Title: sys.StageTitle, Of: b.Of, Counts: b.Counts, Undo: b.Undo, Digest: b.Digest})
			c.Steps = append(c.Steps, approval.Preview{Summary: m.English(), SummaryMsg: &m})
			continue
		}
		for _, st := range sys.Steps {
			if !st.Changes || !st.On || st.Skipped {
				continue
			}
			if len(st.Items) == 0 {
				for _, m := range LaterMsgs(sys, st) {
					c.Steps = append(c.Steps, approval.Preview{Summary: m.English(), SummaryMsg: &m})
				}
				for _, m := range p.Details(sys) {
					c.Steps = append(c.Steps, approval.Preview{Summary: m.English(), SummaryMsg: &m})
				}
			}
			for _, it := range st.Items {
				if it.Idle() {
					continue
				}
				step := approval.Preview{Summary: st.Title}
				if it.Preview != nil {
					step = *it.Preview
				}
				step.Warnings = it.Warnings
				c.Steps = append(c.Steps, step)
			}
		}
	}
}
