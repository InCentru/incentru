// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/access"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/checkup"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/tasks"
)

// CheckUpChanged names the finding that a check-up found something fixed or new.
const CheckUpChanged = "check_up"

// How long the check-ups of one step take at most, with more for each batch of systems when there
// are many, and how many systems are checked at once.
const (
	checkUpsTime     = 6 * time.Minute
	checkUpsBatch    = 90 * time.Second
	checkUpsParallel = 4
)

// TestResult is what a connection test said: that the system can't be used and why, or its
// checks.
type TestResult struct {
	Problem string
	Checks  []TestCheck
}

// TestCheck is one check of a connection test. OK is nil when the test could not tell.
type TestCheck struct {
	Key   string
	OK    *bool
	Title i18n.Msg
	Fix   string
}

// CheckUp checks one system, by its connection's id: a website with its own check-up, and any
// other with its connection test, its watches and what its list of people says. The check-up is
// not kept.
func (e *Engine) CheckUp(ctx context.Context, conn string, by tasks.By) (*checkup.Page, error) {
	conns := e.conns(ctx)
	i := slices.IndexFunc(conns, func(c Conn) bool { return c.ID == conn })
	if i < 0 || conns[i].Module() == nil {
		return nil, fmt.Errorf("connection %q: %w", conn, tasks.ErrNotFound)
	}
	c := conns[i]
	p := &checkup.Page{ID: checkup.NewID(), Made: e.cfg.Now().UTC(), Subject: checkup.Subject{Conn: c.ID, Name: c.Name}}
	p.Complete = true
	if a := c.Module().Actions["check_up"]; c.Module().Key == "website" && a != nil {
		p.Website = true
		raw, err := e.cfg.Tasks.Read(ctx, c.ID, "check_up", map[string]any{}, by)
		if err != nil {
			return nil, err
		}
		out, _ := raw.(map[string]any)
		p.Result, err = checkup.FromOutput(out)
		return p, err
	}
	if e.checkTest(ctx, c, p) {
		e.checkWatches(ctx, c, p, by)
		e.checkPeople(ctx, c, p)
	}
	p.Sort()
	return p, ctx.Err()
}

// checkTest adds what the system's connection test says. It says whether the system can be used.
func (e *Engine) checkTest(ctx context.Context, c Conn, p *checkup.Page) bool {
	if e.cfg.Test == nil || !slices.Contains(c.Module().Capabilities, "test") {
		return true
	}
	r, err := e.cfg.Test(ctx, c.ID)
	if err == nil && r.Problem == "" {
		p.Done("system", "")
		for _, t := range r.Checks {
			if t.OK == nil || t.Title.English() == "" {
				continue
			}
			f := checkup.Finding{Key: "test:" + t.Key, Group: checkup.Fine, Say: &t.Title}
			if !*t.OK {
				f.Group, f.Who, f.Fix = checkup.WorthDoing, checkup.Admin, t.Fix
			}
			p.Findings = append(p.Findings, f)
			p.Done(f.Key, "")
		}
		if len(p.Findings) == 0 {
			p.Findings = append(p.Findings, checkup.Finding{Key: "system_ok", Group: checkup.Fine})
		}
		return true
	}
	msg := r.Problem
	if err != nil {
		msg = err.Error()
	}
	p.Findings = append(p.Findings, checkup.Finding{Key: "system_down", Group: checkup.FixNow, Who: checkup.You,
		Values: map[string]string{"message": msg}})
	p.Done("system", "")
	return false
}

// checkWatches runs the system's watches that find what is so now.
func (e *Engine) checkWatches(ctx context.Context, c Conn, p *checkup.Page, by tasks.By) {
	v := e.view(ctx, e.cfg.Now())
	for _, w := range e.allWatches(ctx) {
		if w.conn.ID != c.ID || !w.lasts() || checkup.Reports(w.w.Topic) {
			continue
		}
		key := w.w.Topic
		known := checkup.HasTopic(key)
		if !known {
			key = "watch:" + w.w.Key
		}
		fs, _, err := e.runWatch(ctx, w, v, by)
		// A list that is not there yet says nothing about what is in it.
		if err != nil || w.w.Index != nil && v.snap(c.ID) == nil {
			if err != nil {
				e.cfg.Log.Warn("a check could not be made", "watch", w.ref(), "error", err)
			}
			s := checkup.Skip{Key: key, Why: checkup.WhyNoAnswer}
			if !known {
				s.Key = w.w.Title
			}
			p.Skipped = append(p.Skipped, s)
			continue
		}
		var items []checkup.Item
		count, admin := 0, false
		for _, f := range fs {
			count += f.Count
			for _, it := range f.items {
				url, _ := it["url"].(string)
				if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
					url = ""
				}
				items = append(items, checkup.Item{Title: titleOf(it), URL: url})
				admin = admin || it["admin"] == true
			}
		}
		p.Done(key, "")
		if known {
			// A second watch about the same topic adds to the first one's finding.
			if i := slices.IndexFunc(p.Findings, func(f checkup.Finding) bool { return f.Key == key }); i >= 0 {
				items, count = append(slices.Clone(p.Findings[i].Items), items...), count+p.Findings[i].Count
				p.Findings = slices.Delete(p.Findings, i, i+1)
			}
			f := checkup.Topic(key, items, count)
			if key == access.NoTwoStep && admin {
				f.Group = checkup.FixNow
			}
			p.Findings = append(p.Findings, f)
			continue
		}
		title := i18n.M(w.w.Title)
		f := checkup.Finding{Key: key, Group: checkup.Fine}
		say := i18n.F("%s: nothing found", title)
		if count > 0 {
			f.Group, f.Who = checkup.WorthDoing, checkup.You
			f.Set(items)
			f.Count = count
			say = i18n.F("%s: %s", title, i18n.P(count, "%d found", "%d found"))
		}
		f.Say = &say
		p.Findings = append(p.Findings, f)
	}
}

// checkPeople adds what the system's list of people says of a second step, unused accounts and
// people who left, unless a watch of the system told of it.
func (e *Engine) checkPeople(ctx context.Context, c Conn, p *checkup.Page) {
	if e.cfg.Index == nil || e.cfg.Index() == nil {
		return
	}
	t, snaps, err := e.accessTable(ctx)
	if err != nil || !slices.ContainsFunc(snaps, func(s *index.Snapshot) bool { return s.Conn == c.ID && len(s.Accounts) > 0 }) {
		return
	}
	told := func(key string) bool {
		return slices.ContainsFunc(p.Findings, func(f checkup.Finding) bool { return f.Key == key }) ||
			slices.ContainsFunc(p.Skipped, func(s checkup.Skip) bool { return s.Key == key })
	}
	for _, x := range []struct {
		key, filter string
		says        func(*access.Cell) bool
	}{
		{"no_two_step", access.NoTwoStep, func(c *access.Cell) bool { return c.Account.TwoStep != nil }},
		{"unused_accounts", access.Unused, func(c *access.Cell) bool { return !c.Account.LastSignIn.IsZero() }},
		{"left_with_access", access.Left, nil},
	} {
		if told(x.key) {
			continue
		}
		if x.says == nil {
			// The main list says who left, so it is not checked itself, nor without one.
			if t.Main == nil || t.Main.ID == c.ID {
				continue
			}
			if !t.Whole {
				p.Skipped = append(p.Skipped, checkup.Skip{Key: x.key, Why: checkup.WhyNoAnswer})
				continue
			}
		} else if !anyAccount(t, c.ID, x.says) {
			p.Skipped = append(p.Skipped, checkup.Skip{Key: x.key, Why: checkup.WhyNotSaid})
			continue
		}
		r, err := t.NewReview(access.Query{Filter: x.filter, Systems: []string{c.ID}, Now: e.cfg.Now()})
		if err != nil && !errors.Is(err, access.ErrNobody) {
			p.Skipped = append(p.Skipped, checkup.Skip{Key: x.key, Why: checkup.WhyNoAnswer})
			continue
		}
		var items []checkup.Item
		admin := false
		if r != nil {
			for _, row := range r.Rows {
				for _, a := range row.Accounts {
					title := row.Name
					if a.Login != "" && a.Login != row.Name {
						title += " (" + a.Login + ")"
					}
					items = append(items, checkup.Item{Title: title})
					admin = admin || a.Admin != nil && *a.Admin
				}
			}
		}
		f := checkup.Topic(x.key, items, len(items))
		if x.key == "no_two_step" && admin {
			f.Group = checkup.FixNow
		}
		p.Findings = append(p.Findings, f)
		p.Done(x.key, "")
	}
}

// anyAccount says the system tells what is asked of at least one account that is its own.
func anyAccount(t *access.Table, conn string, says func(*access.Cell) bool) bool {
	for _, r := range t.Rows {
		for i := range r.Cells {
			if x := &r.Cells[i]; x.Snap.Conn == conn && !x.Outside && says(x) {
				return true
			}
		}
	}
	return false
}

// HasClients says there is a client the systems are kept by.
func (e *Engine) HasClients() bool { return e.cfg.Clients != nil && len(e.cfg.Clients()) > 0 }

// HasSystems says there is a system to check.
func (e *Engine) HasSystems(ctx context.Context) bool { return len(e.conns(ctx)) > 0 }

// CheckUps are the check-ups kept on this machine, or nil when nothing can be kept.
func (e *Engine) CheckUps() *checkup.Store {
	if e.cfg.Env == nil {
		return nil
	}
	return &checkup.Store{State: e.cfg.State, Env: e.cfg.Env}
}

// toCheckUp are the systems d names, or all.
func (e *Engine) toCheckUp(ctx context.Context, d contract.DoCheckUp) []Conn {
	var conns []Conn
	for _, c := range e.conns(ctx) {
		if c.Module() != nil && (len(d.Systems) == 0 || slices.Contains(d.Systems, c.ID) || slices.Contains(d.Systems, c.Name)) {
			conns = append(conns, c)
		}
	}
	return conns
}

// checkUps checks the systems d names and keeps each check-up. It gives a finding for each
// system where something was fixed or is new since the last one, or where the first one found
// something to fix now.
func (e *Engine) checkUps(ctx context.Context, run *Run, d contract.DoCheckUp) []found {
	conns := e.toCheckUp(ctx, d)
	ctx, cancel := context.WithTimeout(ctx, max(checkUpsTime, checkUpsBatch*time.Duration((len(conns)+checkUpsParallel-1)/checkUpsParallel)))
	defer cancel()
	pages, errs := make([]*checkup.Page, len(conns)), make([]error, len(conns))
	sem := make(chan struct{}, checkUpsParallel)
	var wg sync.WaitGroup
	for i, c := range conns {
		sem <- struct{}{}
		wg.Go(func() {
			defer func() { <-sem }()
			pages[i], errs[i] = e.CheckUp(ctx, c.ID, tasks.By{Tool: activity.RoutineTool, RoutineRun: run.ID, Routine: run.Name})
		})
	}
	wg.Wait()
	var out []found
	for i, c := range conns {
		err := errs[i]
		if err == nil {
			pages[i].Routine = true
			err = e.CheckUps().Add(pages[i])
		}
		if err != nil {
			e.cfg.Log.Warn("a check-up could not be made", "system", c.Name, "error", err)
			run.Did = append(run.Did, i18n.F("Could not check %s.", i18n.V(c.Name)))
			continue
		}
		run.Worked = true
		p := pages[i]
		words, count := checkup.ChangeWords(p.Change), 0
		switch {
		case p.Change.Any():
			count = len(p.Change.Fixed) + len(p.Change.New)
		case p.Before == "" && len(p.In(checkup.FixNow)) > 0:
			words, count = p.Summary(), len(p.In(checkup.FixNow))
		default:
			continue
		}
		out = append(out, found{Finding: Finding{System: c.Name, Conn: c.ID, Watch: CheckUpChanged, Topic: CheckUpChanged,
			Count: count, CheckUp: p.ID, Words: &words, Says: c.Name + ": " + words.English()}})
	}
	if len(conns) > 0 && !run.Worked {
		run.State = StateFailed
	}
	return out
}
