// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/repeats"
	"github.com/InCentru/incentru/internal/routines"
	"github.com/InCentru/incentru/internal/tasks"
)

// repeatedJobs are the jobs AI tools did several times that a task, or one of watches, covers.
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
	return repeats.Find(calls, defs, ws, now), nil
}

// usualJobs are the repeated jobs an AI tool is told of: those a task covers, without the ones the
// person said no to.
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

func (o *nodeOps) JobOffer(ctx context.Context) (*client.JobOffer, error) {
	te, err := o.taskEngine()
	if err != nil {
		return nil, err
	}
	re, err := o.routineEngine()
	if err != nil {
		return nil, err
	}
	jobs, err := repeatedJobs(ctx, o.directory, te, re.Watches)
	if err != nil || len(jobs) == 0 {
		return nil, err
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
	if j.Task != nil {
		out.Task, out.Systems = j.Task.ID, j.Task.Systems()
		out.Title = texts{lang: lang, module: j.Task.Module()}.of(j.Task.Title)
	} else {
		out.Title = re.WatchTitle(lang, j.Watches[0])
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

func (o *nodeOps) AnswerJobOffer(_ context.Context, key, answer string) error {
	if key == "" || len(key) > 1000 || !slices.Contains([]string{repeats.Shown, repeats.Opened, repeats.No}, answer) {
		return client.Problemf(http.StatusBadRequest, "The answer to an offer is shown, opened or no.")
	}
	return repeats.Answer(o.directory, key, answer, time.Now())
}
