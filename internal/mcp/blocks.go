// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"crypto/sha256"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/tasks"
)

// A task that goes through a list checks everything in it first, which can take minutes. The check
// goes on after the call that started it was answered, and its plan is kept, so that the same call
// made again, also once the user approved it, does not check everything again.

// heldCheck is a check in the background, or its plan. s.mu is held.
type heldCheck struct {
	key  string // of the engine's check
	plan *tasks.Plan
	at   time.Time
	// running says the plan's questions about what the AI tool may see come from outside a call.
	running *atomic.Bool
}

const pausedNote = "stopped with a part of the list left: the user can go on with it in the incentru app within 24 hours"

func checkSum(d tasks.Def, args map[string]any) [sha256.Size]byte {
	return sha256.Sum256([]byte(compactJSON(map[string]any{"call": args, "task": d.Own})))
}

// planBlocks is Plan for a task that goes through a list. The answer, when there is one, says how
// far the check is. The plan's functions lock s.mu while running is set.
func (s *server) planBlocks(ctx context.Context, d tasks.Def, args map[string]any, req tasks.Request, prepare tasks.Prepare, running *atomic.Bool) (*tasks.Plan, *atomic.Bool, map[string]any, error) {
	now := time.Now()
	for k, h := range s.checks {
		if h.plan == nil && now.Sub(h.at) > tasks.PlanTTL || h.plan != nil && now.After(h.plan.Expires) {
			s.cfg.Tasks.StopCheck(h.key)
			delete(s.checks, k)
		}
	}
	sum := checkSum(d, args)
	h := s.checks[sum]
	if h == nil {
		running.Store(true)
		h = &heldCheck{at: now, running: running}
		h.key = s.cfg.Tasks.StartCheck(context.WithoutCancel(ctx), d.ID, req, prepare)
		if s.checks == nil {
			s.checks = map[[sha256.Size]byte]*heldCheck{}
		}
		s.checks[sum] = h
	}
	if h.plan != nil {
		return h.plan, h.running, nil, nil
	}
	wctx, cancel := context.WithTimeout(ctx, s.wait())
	defer cancel()
	s.mu.Unlock() // the check asks what the AI tool may see
	p, at, err := s.cfg.Tasks.WaitCheck(wctx, h.key)
	s.mu.Lock()
	if err != nil {
		delete(s.checks, sum)
		return nil, nil, nil, err
	}
	if p == nil {
		return nil, nil, textResult(compactJSON(map[string]any{"task": d.ID, "state": "checking", "checked": at.Checked, "of": at.Of,
			"note": "Nothing was changed. incentru checks everything in the list first: call run_task again with `task`: \"" + d.ID +
				"\" and the same inputs and steps to go on."}), false), nil
	}
	h.running.Store(false)
	h.plan = p
	return p, h.running, nil, nil
}

func (s *server) wait() time.Duration {
	if s.cfg.TaskWait > 0 {
		return s.cfg.TaskWait
	}
	return taskWait
}

// dropCheck forgets the plan once it runs.
func (s *server) dropCheck(plan *tasks.Plan) {
	for k, h := range s.checks {
		if h.plan == plan {
			s.cfg.Tasks.StopCheck(h.key)
			delete(s.checks, k)
		}
	}
}

// blockThings are the plan's lists as an approval keeps them, each with a line that says how many
// things it changes. The app reads the things themselves.
func blockThings(p *tasks.Plan) (out []approval.Things, lines []i18n.Msg) {
	for _, sys := range p.Blocks() {
		if sys.Off || sys.LeftOut != nil {
			continue
		}
		b := sys.Things
		out = append(out, approval.Things{ID: b.ID, Title: sys.StageTitle, Of: b.Of, Counts: b.Counts, Undo: b.Undo, Digest: b.Digest})
		lines = append(lines, tasks.ThingsMsg(sys))
	}
	return out, lines
}

// blockResult says how a list went: how many things ended how, and the first that need a look. What
// the things are and gave comes only when the job asked for it, as the AI tool sees it.
func (s *server) blockResult(p *tasks.Plan, sys *tasks.System, fields []string, wanted bool, conns []local.Connection, taint **readInfo) map[string]any {
	b := sys.Things
	m := map[string]any{"step": sys.Stage, "things": b.Of, "ended": b.Counts}
	st := sys.Steps[0]
	if m["state"] = st.State; st.State == "" {
		m["state"] = "would run"
	}
	most := maxListRows
	if s.cfg.Rows > 0 {
		most = min(most, s.cfg.Rows)
	}
	var problems []map[string]any
	for _, state := range []string{tasks.ThingWrong, tasks.ThingFailed, tasks.ThingCheck} {
		some, _, err := s.cfg.Tasks.SeenThings(b.ID, tasks.ThingQuery{State: state, Max: 20 - len(problems)})
		if len(problems) >= 20 || err != nil {
			break
		}
		for _, t := range some {
			x := map[string]any{"n": t.N, "ended": t.State, "why": thingWhy(t.Thing)}
			if t.Row > 0 {
				x["row"] = t.Row
			}
			if t.Name != "" {
				x["thing"] = t.Name
			}
			problems = append(problems, x)
		}
	}
	if problems != nil {
		m["problems"] = problems
		s.taintedByReads(p, conns, taint)
	}
	if !wanted {
		return m
	}
	things, n, err := s.cfg.Tasks.SeenThings(b.ID, tasks.ThingQuery{Max: most})
	if err != nil {
		m["note"] = userSees
		return m
	}
	s.taintedByReads(p, conns, taint)
	rows := make([]any, len(things))
	for i, t := range things {
		steps := map[string]any{}
		for _, o := range t.Outs {
			switch j := slices.IndexFunc(conns, func(c local.Connection) bool { return c.ID == o.ConnID }); {
			case o.List:
				steps[o.Step] = "not shown: the user can see it in the incentru app"
			case o.Out == nil || j < 0:
			default:
				steps[o.Step] = s.copyFor(o.ConnID, o.Out)
				if *taint == nil {
					if _, rep, err := s.maskView(&conns[j], []byte(compactJSON(o.Out)), view{}); err == nil {
						s.taintedBy(&conns[j], rep, taint)
					}
				}
			}
		}
		row := map[string]any{"item": t.Item, "ended": t.State, "steps": steps}
		if len(fields) > 0 {
			some := map[string]any{}
			for _, f := range fields {
				if v := deepAll(row, strings.Split(f, ".")); v != nil {
					some[f] = v
				}
			}
			row = some
		}
		rows[i] = row
	}
	m["output"] = rows
	if n > len(rows) {
		m["not_shown"] = n - len(rows)
	}
	return m
}

// deepAll is deep, and goes through lists on its way.
func deepAll(v any, path []string) any {
	list, ok := v.([]any)
	if !ok || len(path) == 0 {
		m, isMap := v.(map[string]any)
		if len(path) == 0 || !isMap {
			if len(path) > 0 {
				return nil
			}
			return v
		}
		return deepAll(m[path[0]], path[1:])
	}
	var out []any
	for _, x := range list {
		if y := deepAll(x, path); y != nil {
			out = append(out, y)
		}
	}
	if out == nil {
		return nil
	}
	return out
}

// thingWhy is what the AI tool reads of why a thing was not done. A reason can hold a value, and a
// system can repeat one in its own words, so only those known to hold none are given.
func thingWhy(t tasks.Thing) string {
	if t.Why != nil && t.Text == "" && tasks.PlainWhy(*t.Why) {
		return t.Why.English()
	}
	return userSees
}
