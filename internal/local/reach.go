// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package local

import (
	"slices"
	"time"
)

// The kinds of way to reach the person away from this computer.
const (
	ReachEmail = "email"
	ReachChat  = "chat"
	ReachPhone = "phone"
)

// DefaultSummaryAt is when the morning summary goes out unless the person chose another time.
const DefaultSummaryAt = "08:30"

// Reach is how the person hears from incentru: what shows on this computer, and the other ways,
// each for what can't wait, for the rest, or for both.
type Reach struct {
	Here ReachWhen  `json:"here"`
	Ways []ReachWay `json:"ways,omitempty"`
	// QuietFrom and QuietTo are the quiet hours, such as "22:00" and "07:00". They may pass
	// midnight; both are empty when there are none.
	QuietFrom string `json:"quiet_from,omitempty"`
	QuietTo   string `json:"quiet_to,omitempty"`
	// SummaryAt is when the morning summary goes out; DefaultSummaryAt when empty.
	SummaryAt string `json:"summary_at,omitempty"`
}

// ReachWhen says what is told: what can't wait (a website down, a new administrator, a change
// waiting for an OK) and the rest.
type ReachWhen struct {
	Urgent bool `json:"urgent"`
	Rest   bool `json:"rest"`
}

// ReachWay is one way to reach the person away from this computer: email through a connection
// that sends it, a connection that posts messages, or a phone, which is a private ntfy topic.
type ReachWay struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	// Connection is the id of the connection the messages go through.
	Connection string `json:"connection"`
	// Channel is the channel, room or topic a message is posted to, for the systems that need one.
	Channel string `json:"channel,omitempty"`
	// To are the addresses an email goes to.
	To []string `json:"to,omitempty"`
	ReachWhen
}

// Reaching is how the person wants to be reached. Until they say, it is what the notification
// switch and the email summary were set to.
func (s Settings) Reaching() Reach {
	if s.Reach != nil {
		r := *s.Reach
		r.Ways = slices.Clone(r.Ways)
		if r.SummaryAt == "" {
			r.SummaryAt = DefaultSummaryAt
		}
		return r
	}
	r := Reach{Here: ReachWhen{Urgent: !s.NotifyOff, Rest: !s.NotifyOff}, SummaryAt: DefaultSummaryAt}
	if m := s.Summary; m != nil {
		if m.At != "" {
			r.SummaryAt = m.At
		}
		if m.Connection != "" {
			// A summary turned off keeps its way: a routine's own email goes through it.
			r.Ways = []ReachWay{{ID: ReachEmail, Kind: ReachEmail, Connection: m.Connection,
				To: slices.Clone(m.To), ReachWhen: ReachWhen{Rest: m.On}}}
		}
	}
	return r
}

// SetReach keeps how the person wants to be reached, in place of the notification switch and the
// email summary.
func (s *Settings) SetReach(r Reach) {
	s.Reach, s.Summary, s.NotifyOff = &r, nil, false
}

// DropWaysThrough removes the ways to reach the person that go through the connection with id.
func (d *Data) DropWaysThrough(id string) {
	through := func(w ReachWay) bool { return w.Connection == id }
	if r := d.Settings.Reaching(); slices.ContainsFunc(r.Ways, through) {
		r.Ways = slices.DeleteFunc(r.Ways, through)
		d.Settings.SetReach(r)
	}
}

// quiet gives the start and end of the quiet hours that hold t or ended last before it.
func (r Reach) quiet(t time.Time) (from, to time.Time, ok bool) {
	a, err1 := time.Parse("15:04", r.QuietFrom)
	b, err2 := time.Parse("15:04", r.QuietTo)
	if err1 != nil || err2 != nil || a.Equal(b) {
		return from, to, false
	}
	for back := 0; ; back++ {
		from = time.Date(t.Year(), t.Month(), t.Day()-back, a.Hour(), a.Minute(), 0, 0, t.Location())
		if from.After(t) {
			continue
		}
		day := from.Day()
		if !b.After(a) {
			day++
		}
		return from, time.Date(from.Year(), from.Month(), day, b.Hour(), b.Minute(), 0, 0, t.Location()), true
	}
}

// Quiet says t is in the quiet hours.
func (r Reach) Quiet(t time.Time) bool {
	_, to, ok := r.quiet(t)
	return ok && t.Before(to)
}

// QuietEnded is when the quiet hours last ended before t; zero when there are none or t is in them.
func (r Reach) QuietEnded(t time.Time) time.Time {
	_, to, ok := r.quiet(t)
	if !ok || t.Before(to) {
		return time.Time{}
	}
	return to
}
