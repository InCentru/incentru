// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"math"
	"slices"
	"time"
)

const (
	// checkParallel is how many systems a check asks at once.
	checkParallel = 4
	// askedAtOnce is how many watches that ask a system run together. With more, they take turns
	// over the time between two checks.
	askedAtOnce = 10
	// spreadOver is the part of that time the turns take, which leaves some for a late one.
	spreadOver = 0.8
	// turnSlack is how much before its time a watch may run, so that a look every minute does not
	// put it off by one.
	turnSlack = 30 * time.Second
)

// asks says the watch asks its system, rather than the list incentru keeps of it.
func (w watch) asks() bool { return w.w.Index == nil }

// turn is what one look of a routine that checks for something runs: all its watches when they are
// few, and else those whose time came, those that waited longest first.
type turn struct {
	now []watch
	// rest are the watches that wait for their turn.
	rest map[string]bool
	// asked are the refs of all the watches that take turns, nil when they are few.
	asked []string
	// starts says a new round begins: the watches of the index run then.
	starts bool
	gap    time.Duration
}

// turn picks the watches of ws that run now, for a routine that checks each of them every gap.
func (e *Engine) turn(s state, ws []watch, gap time.Duration, now time.Time) turn {
	t := turn{gap: gap}
	for _, w := range ws {
		if w.asks() {
			t.asked = append(t.asked, w.ref())
		}
	}
	if len(t.asked) <= askedAtOnce {
		return turn{now: ws, gap: gap}
	}
	t.starts = s.Cursor.IsZero() || t.due(s.Cursor, now)
	var due []watch
	for _, w := range ws {
		switch {
		case w.asks() && t.due(s.Ran[w.ref()], now):
			due = append(due, w)
		case !w.asks() && t.starts:
			t.now = append(t.now, w)
		}
	}
	slices.SortStableFunc(due, func(a, b watch) int { return s.Ran[a.ref()].Compare(s.Ran[b.ref()]) })
	n := max(askedAtOnce, int(math.Ceil(float64(len(t.asked))/(spreadOver*gap.Minutes()))))
	t.now = append(t.now, due[:min(n, len(due))]...)
	t.rest = map[string]bool{}
	for _, w := range ws {
		t.rest[w.ref()] = true
	}
	for _, w := range t.now {
		delete(t.rest, w.ref())
	}
	return t
}

func (t turn) due(last, now time.Time) bool { return now.Sub(last) >= t.gap-turnSlack }

// done remembers what ran, and when the next watch is due.
func (t turn) done(s *state, ok map[string]bool, now time.Time) {
	if t.asked == nil {
		s.Cursor, s.Ran, s.Missed = now, nil, false
		return
	}
	if t.starts {
		s.Cursor, s.Missed = now, false
	}
	ran := map[string]time.Time{}
	for ref := range t.rest {
		if at := s.Ran[ref]; !at.IsZero() {
			ran[ref] = at
		}
	}
	for ref, worked := range ok {
		ran[ref] = now
		s.Missed = s.Missed || !worked
	}
	next := s.Cursor
	for _, ref := range t.asked {
		if ran[ref].Before(next) {
			next = ran[ref]
		}
	}
	s.Ran = ran
	s.Next = next.Add(t.gap - turnSlack)
	if s.Next.Before(now) {
		s.Next = now
	}
}
