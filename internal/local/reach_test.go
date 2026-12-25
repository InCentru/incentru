// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package local

import (
	"testing"
	"time"
)

func TestReachingFollowsTheEarlierSettings(t *testing.T) {
	if r := (Settings{}).Reaching(); !r.Here.Urgent || !r.Here.Rest || len(r.Ways) != 0 || r.SummaryAt != DefaultSummaryAt {
		t.Fatalf("nothing set: %+v", r)
	}
	s := Settings{NotifyOff: true, Summary: &Summary{On: true, At: "07:15", Connection: "m1", To: []string{"owner@example.org"}}}
	r := s.Reaching()
	if r.Here.Urgent || r.Here.Rest || r.SummaryAt != "07:15" || len(r.Ways) != 1 {
		t.Fatalf("summary: %+v", r)
	}
	if w := r.Ways[0]; w.Kind != ReachEmail || w.Connection != "m1" || w.To[0] != "owner@example.org" || !w.Rest || w.Urgent {
		t.Fatalf("way: %+v", w)
	}
	s.Summary.On = false
	if r := s.Reaching(); len(r.Ways) != 1 || r.Ways[0].Rest {
		t.Fatalf("a summary turned off loses its way or stays on: %+v", r)
	}
	d := Data{Settings: s}
	d.DropWaysThrough("other")
	if d.Settings.Reach != nil {
		t.Fatal("saved for nothing")
	}
	d.DropWaysThrough("m1")
	if r := d.Settings.Reaching(); len(r.Ways) != 0 || r.Here.Urgent || d.Settings.Summary != nil {
		t.Fatalf("after the connection went: %+v", r)
	}
}

func TestQuietHours(t *testing.T) {
	at := func(day, h, m int) time.Time { return time.Date(2026, 12, day, h, m, 0, 0, time.Local) }
	night := Reach{QuietFrom: "22:00", QuietTo: "07:00"}
	noon := Reach{QuietFrom: "12:00", QuietTo: "13:30"}
	for _, c := range []struct {
		r     Reach
		t     time.Time
		quiet bool
		ended time.Time
	}{
		{Reach{}, at(14, 3, 0), false, time.Time{}},
		{night, at(14, 21, 59), false, at(14, 7, 0)},
		{night, at(14, 22, 0), true, time.Time{}},
		{night, at(15, 3, 0), true, time.Time{}},
		{night, at(15, 7, 0), false, at(15, 7, 0)},
		{noon, at(14, 13, 0), true, time.Time{}},
		{noon, at(14, 9, 0), false, at(13, 13, 30)},
	} {
		if q, e := c.r.Quiet(c.t), c.r.QuietEnded(c.t); q != c.quiet || !e.Equal(c.ended) {
			t.Errorf("%s-%s at %s: quiet %v, ended %s", c.r.QuietFrom, c.r.QuietTo, c.t, q, e)
		}
	}
}
