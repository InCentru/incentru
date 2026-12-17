// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"fmt"
	"math"
	"time"
)

// secondsWords says a duration in seconds with one decimal: "0.4 seconds", "1 second".
func secondsWords(d time.Duration) string {
	s := math.Round(d.Seconds()*10) / 10
	if s < 0.1 {
		s = 0.1
	}
	if s == 1 {
		return "1 second"
	}
	return fmt.Sprintf("%s seconds", trimZero(s))
}

func trimZero(f float64) string {
	if f == math.Trunc(f) {
		return fmt.Sprintf("%.0f", f)
	}
	return fmt.Sprintf("%.1f", f)
}

// dateWords says a date as "3 March", with the year when it is not the year of now.
func dateWords(t, now time.Time) string {
	if t.Year() == now.Year() {
		return t.Format("2 January")
	}
	return t.Format("2 January 2006")
}

// daysWords says a number of days from today: "today", "tomorrow", "in 76 days", "3 days ago".
func daysWords(n int) string {
	switch {
	case n == 0:
		return "today"
	case n == 1:
		return "tomorrow"
	case n == -1:
		return "yesterday"
	case n < 0:
		return fmt.Sprintf("%d days ago", -n)
	}
	return fmt.Sprintf("in %d days", n)
}

// daysUntil counts the calendar days from now to t.
func daysUntil(t, now time.Time) int {
	y1, m1, d1 := now.Date()
	y2, m2, d2 := t.In(now.Location()).Date()
	a := time.Date(y1, m1, d1, 0, 0, 0, 0, time.UTC)
	b := time.Date(y2, m2, d2, 0, 0, 0, 0, time.UTC)
	return int(math.Round(b.Sub(a).Hours() / 24))
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
