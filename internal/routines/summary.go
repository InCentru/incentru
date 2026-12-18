// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"context"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
)

// summary sends the email summary when its time comes: every run to tell of since the last
// one, the changes that wait for an OK, and how many changes were noticed, with people's
// details replaced. A summary missed while the computer slept is sent once, late.
func (e *Engine) summary(ctx context.Context, v *indexView, now time.Time) {
	if e.cfg.Summary == nil {
		return
	}
	cfg := e.cfg.Summary()
	if !cfg.On || cfg.Connection == "" || len(cfg.To) == 0 {
		return
	}
	st, err := e.st.state()
	if err != nil {
		return
	}
	sched := contract.Schedule{Every: "day", At: cfg.At}
	if cfg.At == "" {
		sched.At = "08:30"
	}
	sum := st.Summary
	if sum.Next.IsZero() {
		_ = e.st.update(func(f *stateFile) error {
			f.Summary.Next, f.Summary.Cursor = Next(sched, now), now
			return nil
		})
		return
	}
	if now.Before(sum.Next) {
		return
	}
	lang := e.cfg.Lang()
	body := e.SummaryText(lang, sum, now)
	if now.Sub(sum.Next) > Late {
		body = i18n.T(lang, "Sent at %s instead of %s because the computer was asleep or incentru was not running.",
			now.Format("15:04"), sum.Next.Format("15:04")) + "\n\n" + body
	}
	run := &Run{ID: newRunID(), Name: i18n.T(lang, "Email summary"), Started: now}
	err = e.email(ctx, run, cfg.To, i18n.T(lang, "incentru summary, %s", now.Format("2006-01-02")), body, nil)
	if err != nil {
		e.cfg.Log.Warn("the email summary could not be sent", "error", err)
	}
	_ = e.st.update(func(f *stateFile) error {
		f.Summary.Next = Next(sched, now)
		if err == nil {
			f.Summary.Last, f.Summary.Cursor, f.Summary.Runs = now, now, nil
		}
		return nil
	})
}

// SummaryText is the body of the email summary: what each routine found and did since the
// last one, the changes that wait for an OK, and how many changes were noticed.
func (e *Engine) SummaryText(lang string, sum summaryState, now time.Time) string {
	var b strings.Builder
	waiting := 0
	told := 0
	for _, id := range sum.Runs {
		run, err := e.st.run(id)
		if err != nil {
			continue
		}
		if run.State == StateWaiting {
			waiting++
		}
		told++
		b.WriteString(run.Name + ", " + When(lang, run.Started, now) + ": " + e.Headline(lang, run) + "\n")
		b.WriteString(e.runText(lang, run, foundOf(run)) + "\n")
	}
	if told == 0 {
		b.WriteString(i18n.T(lang, "Nothing needed your attention.") + "\n\n")
	}
	if waiting > 0 {
		b.WriteString(i18n.N(lang, waiting, "%d change waits for your OK in the incentru app.",
			"%d changes wait for your OK in the incentru app.", waiting) + "\n")
	}
	if n := len(e.view(sum.Cursor).events); n > 0 {
		b.WriteString(i18n.N(lang, n, "incentru noticed %d change in your systems.", "incentru noticed %d changes in your systems.", n) + "\n")
	}
	return b.String()
}
