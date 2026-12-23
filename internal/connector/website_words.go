// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/InCentru/incentru/internal/i18n"
)

// secondsWords says a duration in seconds with one decimal: "0.4 seconds", "1 second".
func secondsWords(d time.Duration) string { return secondsMsg(d).English() }

// secondsMsg is secondsWords in a form any language can be made from.
func secondsMsg(d time.Duration) i18n.Msg {
	s := math.Round(d.Seconds()*10) / 10
	if s < 0.1 {
		s = 0.1
	}
	if s == 1 {
		return i18n.F("1 second")
	}
	return i18n.F("%s seconds", i18n.V(trimZero(s)))
}

func trimZero(f float64) string {
	if f == math.Trunc(f) {
		return fmt.Sprintf("%.0f", f)
	}
	return fmt.Sprintf("%.1f", f)
}

// dateWords says a date as "3 March", with the year when it is not the year of now.
func dateWords(t, now time.Time) string { return dateMsg(t, now).English() }

// dateMsg is dateWords in a form any language can be made from.
func dateMsg(t, now time.Time) i18n.Msg {
	day, month := i18n.V(strconv.Itoa(t.Day())), monthMsg(t.Month())
	if t.Year() == now.Year() {
		return i18n.F("%s %s", day, month)
	}
	return i18n.F("%s %s %s", day, month, i18n.V(strconv.Itoa(t.Year())))
}

func monthMsg(m time.Month) i18n.Msg {
	switch m {
	case time.January:
		return i18n.F("January")
	case time.February:
		return i18n.F("February")
	case time.March:
		return i18n.F("March")
	case time.April:
		return i18n.F("April")
	case time.May:
		return i18n.F("May")
	case time.June:
		return i18n.F("June")
	case time.July:
		return i18n.F("July")
	case time.August:
		return i18n.F("August")
	case time.September:
		return i18n.F("September")
	case time.October:
		return i18n.F("October")
	case time.November:
		return i18n.F("November")
	}
	return i18n.F("December")
}

// daysWords says a number of days from today: "today", "tomorrow", "in 76 days", "3 days ago".
func daysWords(n int) string { return daysMsg(n).English() }

// daysMsg is daysWords in a form any language can be made from.
func daysMsg(n int) i18n.Msg {
	switch {
	case n == 0:
		return i18n.F("today")
	case n == 1:
		return i18n.F("tomorrow")
	case n == -1:
		return i18n.F("yesterday")
	case n < 0:
		return i18n.P(-n, "%d day ago", "%d days ago")
	}
	return i18n.P(n, "in %d day", "in %d days")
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
