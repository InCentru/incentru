// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"slices"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/repeats"
	"github.com/InCentru/incentru/internal/tasks"
)

const (
	// maxUsual is how many usual jobs `connections` names.
	maxUsual = 3
	// minUsualCalls is how many calls a job takes, at least, before one run_task is worth naming.
	minUsualCalls = 3
)

// noteJob tells Config.Jobs of a call that ran: an action of a connection, or a whole task. A dry
// run, a refused call and one that waits for approval are left out, so a change counts once, when
// it runs. What the AI tool sent is compared with the steps of tasks here and goes no further.
func (s *server) noteJob(ctx context.Context, t tool, args, m map[string]any, callErr error) {
	if s.cfg.Jobs == nil || callErr != nil || m == nil || m[refusedKey] == true || held(m) {
		return
	}
	if dry, _ := args["dry_run"].(bool); dry && !t.readOnly {
		return
	}
	c := repeats.Call{Time: time.Now(), Session: s.session, Change: !t.readOnly, OK: m["isError"] != true}
	switch {
	case t.conn != nil:
		c.Connection, c.Action = t.conn.Name, t.action.Key
		conn := tasks.Conn{Connection: *t.conn, C: t.c}
		if several, ok := args["inputs"].([]any); ok {
			for i, v := range several {
				in, _ := v.(map[string]any)
				fits, _ := repeats.Fits(conn, c.Action, in, c.Time)
				if i == 0 {
					c.Fits = fits
				} else {
					c.Fits = slices.DeleteFunc(c.Fits, func(f string) bool { return !slices.Contains(fits, f) })
				}
			}
			break
		}
		in, _ := args["input"].(map[string]any)
		c.Fits, c.Lookup = repeats.Fits(conn, c.Action, in, c.Time)
	case t.name == toolRunTask && c.OK && args["at"] == nil:
		id, _ := args["task"].(string)
		d, err := s.cfg.Tasks.Def(ctx, id)
		if err != nil || d.Own != nil {
			return
		}
		in, _ := args["inputs"].(map[string]any)
		c.Action, c.Change, c.Fits = repeats.RunTask, d.Changes(), []string{repeats.TaskFit(d, in)}
	default:
		return
	}
	s.cfg.Jobs(c)
}

// usualJob is a job done action by action before that one run_task does: with Task, or as a job
// the AI tool writes with these steps.
type usualJob struct {
	Task  string   `json:"task,omitempty"`
	Title string   `json:"title,omitempty"`
	Steps []string `json:"steps,omitempty"`
}

// usualJobs are the tasks that do in one call what AI tools did several times in many: only those
// that can run here from an AI tool, and that do the whole job without a step turned on for it.
// After them come the jobs no task does, by their steps.
func (s *server) usualJobs() []usualJob {
	if s.cfg.UsualJobs == nil || s.cfg.Tasks == nil {
		return nil
	}
	jobs := s.cfg.UsualJobs()
	if len(jobs) == 0 {
		return nil
	}
	conns, err := s.usable()
	if err != nil {
		return nil
	}
	gate := s.orgGate()
	var out []usualJob
	for _, j := range jobs {
		if j.Calls < minUsualCalls || len(out) == maxUsual {
			continue
		}
		if j.Task != nil && !j.Extra && s.runsHere(*j.Task, conns, gate) {
			out = append(out, usualJob{Task: j.Task.ID, Title: j.Task.Title})
		}
		if len(j.Steps) > 0 && s.canWrite(j.Steps, conns, gate) {
			u := usualJob{}
			for _, st := range j.Steps {
				u.Steps = append(u.Steps, st.Connection+"/"+st.Action)
			}
			out = append(out, u)
		}
	}
	return out
}

// canWrite says whether a job of these steps may run here.
func (s *server) canWrite(steps []repeats.Step, conns []local.Connection, gate func(*local.Connection) (bool, string)) bool {
	if s.cfg.Tasks.Written() == nil || s.cfg.Locks.ReadOnly {
		return false
	}
	set, who := s.rulesNow()
	for _, st := range steps {
		i := slices.IndexFunc(conns, func(c local.Connection) bool { return c.Name == st.Connection })
		if i < 0 {
			return false
		}
		c, ok := s.cfg.Registry.Get(conns[i].Connector)
		if !ok {
			return false
		}
		m := tasks.Conn{Connection: conns[i], C: c}.Module()
		if m == nil || m.Actions[st.Action] == nil {
			return false
		}
		if !set.May(who, conns[i].ID, st.Action, m.Actions[st.Action].ReadOnly, time.Now()).Allowed() {
			return false
		}
		if held, blocked := gate(&conns[i]); !m.Actions[st.Action].ReadOnly && (held || blocked != "") {
			return false
		}
	}
	return true
}

// runsHere says whether run_task may run d as a whole: it needs no password, and neither the
// owner's locks nor the organisation keep its changes from running.
func (s *server) runsHere(d tasks.Def, conns []local.Connection, gate func(*local.Connection) (bool, string)) bool {
	if slices.ContainsFunc(d.Inputs, func(in contract.TaskInput) bool { return in.Type == "password" }) {
		return false
	}
	for _, p := range d.Parts {
		i := slices.IndexFunc(conns, func(c local.Connection) bool { return c.Name == p.Conn.Name })
		if i < 0 {
			return false
		}
		if !p.Task.Changes(p.Conn.Module()) {
			continue
		}
		if held, blocked := gate(&conns[i]); held || blocked != "" || s.cfg.Locks.ReadOnly {
			return false
		}
	}
	return true
}
