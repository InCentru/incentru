// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"context"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
)

// summary queues the morning summary when its time comes, for every way that is for the rest:
// every run to tell of since the last one, the changes that wait for an OK, and how many changes
// were noticed, with people's details replaced. A summary missed while the computer slept is
// sent once, late.
func (e *Engine) summary(ctx context.Context, v *indexView, now time.Time) {
	reach := e.reach()
	ways := waysFor(reach, false)
	st, err := e.st.state()
	if err != nil {
		return
	}
	sum := st.Summary
	if len(ways) == 0 {
		if !sum.Next.IsZero() {
			// Turned on again later, it starts from then.
			_ = e.st.update(func(f *stateFile) error {
				f.Summary.Next = time.Time{}
				return nil
			})
		}
		return
	}
	sched := contract.Schedule{Every: "day", At: reach.SummaryAt}
	if checkSchedule(sched) != nil {
		sched.At = local.DefaultSummaryAt
	}
	next := Next(sched, now)
	if sum.Next.IsZero() {
		_ = e.st.update(func(f *stateFile) error {
			f.Summary.Next, f.Summary.Cursor, f.Summary.Runs = next, now, nil
			return nil
		})
		return
	}
	if now.Before(sum.Next) {
		if next.Before(sum.Next) || sum.Next.Format("15:04") != sched.At {
			// The person chose another time.
			_ = e.st.update(func(f *stateFile) error {
				f.Summary.Next = next
				return nil
			})
		}
		return
	}
	lang := e.cfg.Lang()
	body := e.SummaryText(ctx, lang, sum, now)
	if now.Sub(sum.Next) > Late {
		body = i18n.T(lang, "Sent at %s instead of %s because the computer was asleep or incentru was not running.",
			now.Format("15:04"), sum.Next.Format("15:04")) + "\n\n" + body
	}
	title := i18n.T(lang, "incentru summary, %s", now.Format("2006-01-02"))
	err = e.st.update(func(f *stateFile) error {
		for _, w := range ways {
			f.Reach.add(queued{Way: w.ID, Title: title, Body: e.maskText(body), Route: "home", At: now})
		}
		f.Summary.Next, f.Summary.Last, f.Summary.Cursor, f.Summary.Runs = next, now, now, nil
		return nil
	})
	if err != nil {
		e.cfg.Log.Warn("the morning summary cannot be sent", "error", err)
	}
}

// SummaryText is the body of the morning summary: what each routine found and did since the
// last one, the changes that wait for an OK, and how many changes were noticed.
func (e *Engine) SummaryText(ctx context.Context, lang string, sum summaryState, now time.Time) string {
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
		b.WriteString(run.Name + ", " + When(lang, run.Started, now) + ": " + e.Headline(ctx, lang, run) + "\n")
		b.WriteString(e.runText(ctx, lang, run, foundOf(run)) + "\n")
	}
	if told == 0 {
		b.WriteString(i18n.T(lang, "Nothing needed your attention.") + "\n\n")
	}
	if waiting > 0 {
		b.WriteString(i18n.N(lang, waiting, "%d change waits for your OK in the incentru app.",
			"%d changes wait for your OK in the incentru app.", waiting) + "\n")
	}
	if n := len(e.view(ctx, sum.Cursor).events); n > 0 {
		b.WriteString(i18n.N(lang, n, "incentru noticed %d change in your systems.", "incentru noticed %d changes in your systems.", n) + "\n")
	}
	return b.String()
}
