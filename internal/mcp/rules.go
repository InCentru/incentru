// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/preview"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/sessions"
	"github.com/InCentru/incentru/internal/tasks"
)

// An AI tool may do what the person of this computer may (package rules). What they may not use is not
// offered, and a call of it anyway reads the same as a call of something that isn't there.

// errRuled is the error of a call for something the rules keep from this person, or that does not
// exist.
var errRuled = errors.New(rules.Refusal)

// rulesNow are the rules in force and the person this session belongs to. Without rules set is nil,
// and nil allows everything.
func (s *server) rulesNow() (set *rules.Set, who rules.Caller) {
	set = s.cfg.Rules.Current()
	if s.cfg.Caller != nil {
		return set, *s.cfg.Caller
	}
	return set, set.Asker(rules.Caller{})
}

// as is ctx for the calls of this session.
func (s *server) as(ctx context.Context) context.Context {
	_, who := s.rulesNow()
	return rules.For(ctx, who)
}

// unknown is the error of a call that names something that isn't here. Under rules it doesn't say
// whether it exists.
func (s *server) unknown(format string, a ...any) error {
	if s.cfg.Rules.Current() != nil {
		return errRuled
	}
	return invalid(format, a...)
}

// ruled answers a call that failed with err when it is the rules that refuse it, and marks e. noted
// says the entry of the refusal is in the activity log already.
func (s *server) ruled(e *activity.Entry, err error) (answer map[string]any, ok bool) {
	var no *tasks.RulesError
	switch {
	case errors.Is(err, errRuled), s.cfg.Rules.Current() != nil && errors.Is(err, tasks.ErrNotFound):
		answer = refuse(sessions.WhyRules, rules.Refusal)
	case errors.As(err, &no):
		answer = refuse(sessions.WhyRules, "Not run: "+preview.MapValues(no.Msg, s.table.HideKnown).English())
	default:
		return nil, false
	}
	if tasks.Recorded(err) {
		answer[recordedKey] = true
	}
	e.RefusedBy = activity.RefusedByRules
	return answer, true
}

// kinds are the lists of the index this person may see, for the connections among conns that only
// allows.
func (s *server) kinds(conns []local.Connection, only func(id string) bool) func(id string) (index.Kinds, bool) {
	set, who := s.rulesNow()
	now := time.Now()
	return func(id string) (index.Kinds, bool) {
		if !only(id) {
			return nil, false
		}
		i := slices.IndexFunc(conns, func(c local.Connection) bool { return c.ID == id })
		if set == nil || i < 0 {
			return nil, set == nil
		}
		c, _ := s.cfg.Registry.Get(conns[i].Connector)
		return set.Kinds(who, id, connector.ModuleOf(c), now)
	}
}

// fields puts the fields the rules let this person's AI tool see in ms.
func (s *server) fields(ms masking.Settings) masking.Settings {
	if s.cfg.Rules == nil {
		return ms
	}
	ms.Allowed = nil
	if set, who := s.rulesNow(); set != nil {
		now := time.Now()
		ms.Allowed = func(conn string) ([]string, bool) { return set.Fields(who, conn, now) }
	}
	return ms
}

// others reports whether needs hold an OK that this person can't give.
func others(needs []rules.Need) bool {
	return slices.ContainsFunc(needs, func(n rules.Need) bool { return !n.Self })
}

// approvers says who has to approve a change with needs, for the AI tool: "the user", or the groups
// the rules name. It names no person.
func approvers(set *rules.Set, needs []rules.Need) string {
	if !others(needs) {
		return "the user"
	}
	var all []string
	for _, n := range needs {
		var who []string
		if n.Self {
			who = append(who, "the user")
		}
		for _, w := range n.By {
			name := "a person their organisation chose"
			if w.Group != "" {
				name = "somebody else in " + set.Name(contract.RuleWho{Group: w.Group})
			}
			if !slices.Contains(who, name) {
				who = append(who, name)
			}
		}
		if one := strings.Join(who, " or "); !slices.Contains(all, one) {
			all = append(all, one)
		}
	}
	return strings.Join(all, " and also ")
}

// waitsFor is how long a change with needs waits, in words.
func waitsFor(needs []rules.Need) string {
	if others(needs) {
		return "24 hours"
	}
	return approvalWaits
}

// asked puts who asks for c, and whose OK it needs, on c.
func (s *server) asked(c *approval.Change, needs []rules.Need) {
	set, who := s.rulesNow()
	if set == nil {
		return
	}
	c.Asker, c.Needs = who.Person, approval.NeedsOf(needs)
}

// offers reports whether tools holds the action that args, given to a general tool, name.
func offers(tools []tool, args map[string]any) bool {
	conn, _ := args["connection"].(string)
	action, _ := args["action"].(string)
	return slices.ContainsFunc(tools, func(t tool) bool { return t.conn != nil && t.conn.Name == conn && t.action.Key == action })
}

// refuseRuled answers a call of a tool, or of an action through a general tool, that this person is
// not offered. The activity log has the connection and the action when there is one like that.
func (s *server) refuseRuled(name string, args map[string]any) map[string]any {
	e := activity.Entry{Tool: s.client, Action: "tools/call", RefusedBy: activity.RefusedByRules}
	integration, title := "", ""
	general := name == toolReadAction || name == toolRunAction
	conn, _ := args["connection"].(string)
	action, _ := args["action"].(string)
	if data, err := s.cfg.Load(); err == nil {
		for _, c := range data.Connections {
			in, ok := s.cfg.Registry.Get(c.Connector)
			if !ok || general && c.Name != conn {
				continue
			}
			for _, a := range in.Manifest().Actions {
				if general && a.Key == action || !general &&
					(name == toolName(c.Name, a.Key, nil) || name == toolName(readPrefix+c.Name, a.Key, nil)) {
					e.Connection, e.Action, e.Change = c.Name, a.Key, !a.ReadOnly
					integration, title = c.Connector, titleOf(in, a.Key)
				}
			}
		}
	}
	answer := refuse(sessions.WhyRules, rules.Refusal)
	s.record(e, answer, nil)
	s.addStep(sessions.Step{What: sessions.Refused, Why: sessions.WhyRules, System: e.Connection, Integration: integration,
		Action: e.Action, Title: title})
	delete(answer, refusedKey)
	delete(answer, whyKey)
	return answer
}
