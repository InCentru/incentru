// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rules"
)

// needsOK is what a caller reads whose change nobody has given the OK for.
const needsOK = "This change needs an OK first, and nobody who may give it has done so."

// rulesRefusal asks the rules in force about t, for the caller in ctx. It is the last place every
// local call passes, so whatever let a call through by mistake ends here. It returns what the caller
// reads and why for the log, or "" when t may run.
func (a *Agent) rulesRefusal(ctx context.Context, t *agentv2.Task) (text, why string) {
	set := a.cfg.Rules.Current()
	if set == nil {
		return "", ""
	}
	who, now, system := rules.From(ctx), time.Now(), taskConnection(t).GetId()
	switch t.GetKind().(type) {
	case *agentv2.Task_TestConnection, *agentv2.Task_Discover:
		if !set.Sees(who, system, now) {
			return rules.Refusal, rules.WhySystem
		}
		return "", ""
	case *agentv2.Task_Search:
		if !set.Searches(who, system, now) {
			return rules.Refusal, rules.WhySearch
		}
		return "", ""
	}
	inv := t.GetInvoke()
	reads := a.readOnly(inv)
	answer := set.May(who, system, inv.GetAction(), reads, now)
	undo := false
	if part, ok := rules.PartFrom(ctx); ok && a.belongs(inv, reads, part) {
		// The action it belongs to is what the person was allowed.
		if of := set.May(who, system, part.Action, false, now); of.Allowed() {
			answer, undo = of, part.Undo
		}
	}
	switch {
	case !answer.Allowed():
		return rules.Refusal, answer.Why
	case reads || undo || t.GetDryRun() || !answer.Asks() || set.HasOK(ctx, answer.Need):
		return "", ""
	}
	return needsOK, rules.WhyOK
}

// belongs reports whether the integration itself names inv as part of another action: the read
// that shows what the action changes, or what undoes it.
func (a *Agent) belongs(inv *agentv2.Invoke, reads bool, part rules.Part) bool {
	c, ok := a.cfg.Registry.Get(inv.GetConnector())
	if !ok {
		return false
	}
	m := connector.ModuleOf(c)
	if m == nil || m.Actions[part.Action] == nil {
		return false
	}
	shows := func(action string) bool {
		x := m.Actions[action]
		return x != nil && x.Preview != nil && x.Preview.Read == inv.GetAction()
	}
	if reads && shows(part.Action) {
		return true
	}
	if !part.Undo {
		return false
	}
	for _, undo := range undoes(m, part.Action) {
		if inv.GetAction() == undo || reads && shows(undo) {
			return true
		}
	}
	return false
}

// undoes are the actions m names to undo action: its own undo, and those of the task steps that
// run it.
func undoes(m *contract.Module, action string) []string {
	var out []string
	if u := m.Actions[action].Undo.Action; u != "" {
		out = append(out, u)
	}
	for _, t := range m.Tasks {
		for _, s := range t.Steps {
			if s.Action == action && s.Undo != nil && s.Undo.Action != "" {
				out = append(out, s.Undo.Action)
			}
		}
	}
	return out
}
