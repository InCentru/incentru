// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"context"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/tasks"
)

// TaskWatches resolves a task's topics once, so the actions checked against the
// caller's rules are the ones the step reads. A preview never marks a finding seen.
func TaskWatches(cache *index.Cache) func(context.Context, *tasks.Engine, *rules.Source, []string) ([]tasks.Part, tasks.ReadWatches) {
	return func(ctx context.Context, te *tasks.Engine, source *rules.Source, topics []string) ([]tasks.Part, tasks.ReadWatches) {
		cfg := Config{Tasks: te, Rules: source}
		if cache != nil {
			cfg.Index = func() *index.Store { return cache.Store }
		}
		e := New(cfg)
		ws := e.resolve(ctx, topics)
		if len(ws) == 0 {
			return nil, nil
		}
		var parts []tasks.Part
		for _, w := range ws {
			if w.conn.ID == "" {
				continue
			}
			t := contract.Task{Key: w.w.Key, Title: w.w.Title}
			if r := w.w.Read; r != nil {
				t.Steps = []contract.Step{{Key: w.w.Key, Title: w.w.Title, Action: r.Action}}
			}
			parts = append(parts, tasks.Part{Conn: w.conn, Task: t})
		}
		return parts, func(ctx context.Context, by tasks.By, now time.Time) ([]any, error) {
			at := cfg
			at.Now = func() time.Time { return now }
			e := New(at)
			v := e.view(ctx, now.Add(-24*time.Hour))
			var findings []found
			for _, w := range ws {
				fs, _, err := e.runWatch(ctx, w, v, by)
				if err != nil {
					return nil, &tasks.ProblemError{Msg: i18n.F("Could not check %s on %s.", i18n.M(w.w.Title), i18n.V(w.conn.Name))}
				}
				findings = append(findings, fs...)
			}
			return foundList(findings), nil
		}
	}
}
