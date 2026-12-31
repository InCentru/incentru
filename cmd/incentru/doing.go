// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/doing"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/routines"
	"github.com/InCentru/incentru/internal/rules"
)

func (o *nodeOps) Doing(ctx context.Context, after string) (doing.View, error) {
	now, rev := doing.Snapshot(ctx, o.directory, after, filepath.Join(o.directory, local.DataFile), filepath.Join(o.directory, routines.Dir))
	if err := ctx.Err(); err != nil {
		return doing.View{}, err
	}
	v := doing.View{Revision: rev, Now: now, Next: o.nextWork(ctx, now), Just: []doing.Ended{}, Problems: map[string]contract.ProblemText{}, Read: o.allRead()}
	for kind := range problemTexts {
		title, fix := problemText(i18n.From(ctx), kind, nil)
		v.Problems[kind] = contract.ProblemText{Title: title, Fix: fix}
	}
	// Activity also holds refused requests. Only use a name if it belongs to a configured system.
	data, _ := loadLocal(o.directory)
	for _, e := range activity.Recent(o.directory, 30) {
		if e.Restart != nil || quietCheck(e) {
			continue
		}
		what := i18n.Tc(ctx, "Answered a request")
		switch {
		case e.Reveal != "":
			what = i18n.Tc(ctx, "Showed hidden details")
		case e.File != "":
			what = i18n.Tc(ctx, "Read a file")
		case e.Connection != "" && data.Find(e.Connection) >= 0:
			if e.Change && !e.DryRun {
				what = i18n.Tc(ctx, "Change in %s", e.Connection)
			} else {
				what = i18n.Tc(ctx, "Read from %s", e.Connection)
			}
		case e.Task != "":
			what = i18n.Tc(ctx, "Ran a task")
		case e.Routine != "":
			what = i18n.Tc(ctx, "Ran a routine")
		}
		state, outcome := doing.Finished, i18n.Tc(ctx, "Finished")
		switch {
		case e.Refused || e.RefusedBy != "" || e.Approval == activity.ApprovalRejected:
			state, outcome = doing.Refused, i18n.Tc(ctx, "Refused")
		case e.Approval == activity.ApprovalRequested:
			state, outcome = doing.Waiting, i18n.Tc(ctx, "Waiting for approval")
		case !e.OK:
			state, outcome = doing.Failed, i18n.Tc(ctx, "Failed")
		}
		v.Just = append(v.Just, doing.Ended{What: what, When: e.Time, State: state, Outcome: outcome, TookMS: e.TookMS})
		if len(v.Just) == 10 {
			break
		}
	}
	return v, nil
}

func (o *nodeOps) StopDoing(ctx context.Context, id string) error {
	if !doing.Stop(o.directory, id) {
		return client.Problemf(http.StatusConflict, "This work cannot be stopped here.")
	}
	return nil
}

// allRead is since when every list has been read at least once: the time of the one read longest
// ago. It is zero while one has never been read, or none is kept.
func (o *nodeOps) allRead() (oldest time.Time) {
	conns, err := indexConns(o.directory, o.locksFile, o.getenv)()
	if err != nil {
		return oldest
	}
	statuses := index.NewStore(o.directory, nil).Statuses()
	for _, c := range conns {
		if c.Off || c.Spec == nil || len(c.Spec.Kinds) == 0 {
			continue
		}
		at := statuses[c.ID].Last
		if at.IsZero() {
			return at
		}
		if oldest.IsZero() || at.Before(oldest) {
			oldest = at
		}
	}
	return oldest
}

// nextWork uses the same schedules as the engines. An on-demand check has no exact start time.
func (o *nodeOps) nextWork(ctx context.Context, now []doing.Entry) []doing.Due {
	next := []doing.Due{}
	data, ok := loadLocal(o.directory)
	if !ok {
		return next
	}
	if hasLocalKey(o.directory) {
		if rs, err := o.Routines(ctx); err == nil {
			for _, r := range rs {
				if r.On && !r.Next.IsZero() {
					next = append(next, doing.Due{What: i18n.Tc(ctx, "Run “%s”", r.Name), When: r.Next})
				}
			}
		}
	}
	if len(data.Connections) > 0 {
		store := index.NewStore(o.directory, nil)
		statuses, stamps := store.Statuses(), store.Stamps()
		conns, _ := indexConns(o.directory, o.locksFile, o.getenv)()
		every := cmp.Or(time.Duration(data.Settings.IndexEveryMinutes)*time.Minute, index.DefaultEvery)
		for _, c := range conns {
			if c.Off || c.Spec == nil || len(c.Spec.Kinds) == 0 || slices.ContainsFunc(now, func(e doing.Entry) bool { return e.Kind == doing.List && e.System == c.Name }) {
				continue
			}
			_, have := stamps[c.ID]
			at := index.NextRead(c, statuses[c.ID], every, have)
			next = append(next, doing.Due{What: i18n.Tc(ctx, "Read the list from %s", c.Name), When: at})
		}
	}
	if !data.Settings.UpdateCheckOff {
		if !enrolled(o.directory) {
			next = append(next, doing.Due{What: i18n.Tc(ctx, "Check for an incentru update at the next health check")})
		}
		at := marketSource(o.directory, o.getenv).KeptAt()
		if !at.IsZero() {
			at = at.Add(indexKept)
		}
		o.updates.mu.Lock()
		if tried := o.updates.tried; !tried.IsZero() && tried.Add(indexRetry).After(at) {
			at = tried.Add(indexRetry)
		}
		o.updates.mu.Unlock()
		next = append(next, doing.Due{What: i18n.Tc(ctx, "Check for integration updates"), When: at})
	}
	slices.SortStableFunc(next, func(a, b doing.Due) int {
		if a.When.IsZero() != b.When.IsZero() {
			if a.When.IsZero() {
				return 1
			}
			return -1
		}
		return a.When.Compare(b.When)
	})
	return next
}

func printDoing(directory string, getenv func(string) string, out io.Writer) {
	ctx := rules.Itself(context.Background())
	ops := &nodeOps{directory: directory, getenv: getenv, log: quietLog()}
	now, _ := doing.Snapshot(ctx, directory, "")
	plain := func(s string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return ' '
			}
			return r
		}, s)
	}
	for _, e := range now {
		fmt.Fprintf(out, "now:            %s (%s, since %s)", plain(e.What), plain(e.Who), e.Since.Format(time.RFC3339))
		if e.Step != "" {
			fmt.Fprintf(out, " — %s", plain(e.Step))
		}
		if e.Total > 0 && e.Kind != doing.Integrations {
			fmt.Fprintf(out, " %d of %d", e.Count, e.Total)
		} else if e.Total == 0 && e.Count > 0 {
			fmt.Fprintf(out, " %d so far", e.Count)
		}
		fmt.Fprintln(out)
	}
	for _, n := range ops.nextWork(ctx, now) {
		fmt.Fprintf(out, "next:           %s", plain(n.What))
		if !n.When.IsZero() {
			fmt.Fprintf(out, " (%s)", n.When.Format(time.RFC3339))
		}
		fmt.Fprintln(out)
	}
}

func problemSentence(ctx context.Context, kind string) string {
	title, fix := problemText(i18n.From(ctx), kind, nil)
	return strings.TrimSpace(title + " " + fix)
}

func stoppedProblem(ctx context.Context) error {
	return client.Problemf(http.StatusConflict, "%s", problemSentence(ctx, "stopped"))
}
