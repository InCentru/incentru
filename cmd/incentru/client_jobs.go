// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/repeats"
	"github.com/InCentru/incentru/internal/routines"
	"github.com/InCentru/incentru/internal/tasks"
)

// repeatedJobs are the jobs AI tools did several times: those a task, or one of watches, covers,
// and those nothing does yet.
func repeatedJobs(ctx context.Context, directory string, te *tasks.Engine, watches func() []routines.WatchInfo) ([]repeats.Job, error) {
	now := time.Now()
	calls, err := repeats.Read(directory, now.AddDate(0, 0, -repeats.Days))
	if err != nil || len(calls) == 0 {
		return nil, err
	}
	defs, err := te.List(ctx)
	if err != nil {
		return nil, err
	}
	var ws []routines.WatchInfo
	if watches != nil {
		ws = watches()
	}
	conns, err := te.Conns(ctx)
	if err != nil {
		return nil, err
	}
	return repeats.Find(calls, defs, ws, conns, now), nil
}

// usualJobs are the repeated jobs an AI tool is told of: those a task covers or could, without the
// ones the person said no to.
func usualJobs(ctx context.Context, directory string, te *tasks.Engine) ([]repeats.Job, error) {
	jobs, err := repeatedJobs(ctx, directory, te, nil)
	if err != nil || len(jobs) == 0 {
		return nil, err
	}
	offers, err := repeats.LoadOffers(directory)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(jobs, func(j repeats.Job) bool { return offers[j.Key].Answer == repeats.No }), nil
}

// writtenJobs are the tasks AI tools wrote and sent several times that nobody saved or turned
// down: the same one is one job, whichever conversation wrote it.
func writtenJobs(te *tasks.Engine) (jobs []repeats.Job, latest map[string]tasks.Written) {
	type sent struct {
		runs int
		days map[string]bool
		over bool
	}
	all := map[string]*sent{}
	latest = map[string]tasks.Written{}
	since := time.Now().AddDate(0, 0, -repeats.Days).Format(time.DateOnly)
	for _, w := range te.Written().List() {
		t := w.Task
		t.Name, t.Description = "", ""
		raw, err := json.Marshal(t)
		if err != nil {
			continue
		}
		sum := sha256.Sum256(raw)
		key := tasks.PrefixWritten + hex.EncodeToString(sum[:8])
		s := all[key]
		if s == nil {
			s = &sent{days: map[string]bool{}}
			all[key], latest[key] = s, w // the list has the last one sent first
		}
		s.runs += w.Runs
		s.over = s.over || w.SavedAs != "" || w.Dismissed
		for _, d := range w.Days {
			if d >= since {
				s.days[d] = true
			}
		}
	}
	for key, s := range all {
		if !s.over && s.runs >= repeats.MinTimes && len(s.days) >= repeats.MinDays {
			jobs = append(jobs, repeats.Job{Key: key, Times: s.runs})
		}
	}
	slices.SortFunc(jobs, func(a, b repeats.Job) int {
		return cmp.Or(cmp.Compare(b.Times, a.Times), cmp.Compare(a.Key, b.Key))
	})
	return jobs, latest
}

func (o *nodeOps) JobOffer(ctx context.Context) (*client.JobOffer, error) {
	te, err := o.taskEngine()
	if err != nil {
		return nil, err
	}
	re, err := o.routineEngine()
	if err != nil {
		return nil, err
	}
	jobs, err := repeatedJobs(ctx, o.directory, te, func() []routines.WatchInfo { return re.Watches(ctx) })
	if err != nil {
		return nil, err
	}
	// One with all its details written comes before those that are only known by their steps.
	written, latest := writtenJobs(te)
	if jobs = append(written, jobs...); len(jobs) == 0 {
		return nil, nil
	}
	items, err := re.List()
	if err != nil {
		return nil, err
	}
	var on []contract.Routine
	for _, it := range items {
		if it.On {
			on = append(on, it.Routine)
		}
	}
	jobs = slices.DeleteFunc(jobs, func(j repeats.Job) bool { return j.Runs(on) })
	offers, err := repeats.LoadOffers(o.directory)
	if err != nil {
		return nil, err
	}
	j := offers.Next(jobs, time.Now())
	if j == nil {
		return nil, nil
	}
	lang := i18n.From(ctx)
	out := &client.JobOffer{Key: j.Key, Times: j.Times, Routine: j.Routine}
	if w, ok := latest[j.Key]; ok {
		out.Title, out.Written = w.Task.Name, tasks.PrefixWritten+w.ID
		for _, k := range slices.Sorted(maps.Keys(w.Task.Systems)) {
			out.Systems = append(out.Systems, w.Task.Systems[k].Name)
		}
	} else if len(j.Steps) > 0 {
		conns, err := te.Conns(ctx)
		if err != nil {
			return nil, err
		}
		stepsOffered(lang, j.Steps, conns, out)
	} else if j.Task != nil {
		out.Task, out.Systems = j.Task.ID, j.Task.Systems()
		out.Title = texts{lang: lang, module: j.Task.Module()}.of(j.Task.Title)
	} else {
		out.Title = re.WatchTitle(ctx, lang, j.Watches[0])
		for _, w := range j.Watches {
			if !slices.Contains(out.Systems, w.System) {
				out.Systems = append(out.Systems, w.System)
			}
		}
	}
	if out.Routine != nil {
		out.Routine.Name = repeats.Name(out.Title)
	}
	return out, nil
}

// stepsOffered fills in an offer to make a task of the steps, and what to ask an AI tool so that
// it writes the task with its details. Both name systems and actions, never what they were given.
func stepsOffered(lang string, steps []repeats.Step, conns []tasks.Conn, out *client.JobOffer) {
	var titles, list []string
	for n, s := range steps {
		title := s.Action
		if i := slices.IndexFunc(conns, func(c tasks.Conn) bool { return c.Name == s.Connection }); i >= 0 {
			m := conns[i].Module()
			title = texts{lang: lang, module: m}.of(m.Actions[s.Action].Title)
		}
		titles = append(titles, title)
		list = append(list, fmt.Sprintf("%d. %s (%s: %s)", n+1, title, s.Connection, s.Action))
		out.Steps = append(out.Steps, tasks.PrefixAction+s.Connection+":"+s.Action)
		if !slices.Contains(out.Systems, s.Connection) {
			out.Systems = append(out.Systems, s.Connection)
		}
	}
	out.Title = strings.Join(titles, ", ")
	out.Request = i18n.T(lang, "Write the job you usually do for me with these steps as a job for incentru, run it, and give me the link to save it:") +
		"\n" + strings.Join(list, "\n")
}

func (o *nodeOps) AnswerJobOffer(_ context.Context, key, answer string) error {
	if key == "" || len(key) > 1000 || !slices.Contains([]string{repeats.Shown, repeats.Opened, repeats.No}, answer) {
		return client.Problemf(http.StatusBadRequest, "The answer to an offer is shown, opened or no.")
	}
	return repeats.Answer(o.directory, key, answer, time.Now())
}
