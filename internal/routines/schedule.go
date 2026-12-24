// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"fmt"
	"slices"
	"time"

	"github.com/InCentru/incentru/contract"
)

// Late is how long after its time a scheduled run counts as late: the computer was asleep or
// incentru was not running.
const Late = 5 * time.Minute

// at reads a time of day, "08:00".
func at(s string) (hour, minute int, err error) {
	if s == "" {
		return 0, 0, nil
	}
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, 0, fmt.Errorf("%q is not a time of day such as 08:00", s)
	}
	return t.Hour(), t.Minute(), nil
}

// checkSchedule says what is wrong with a schedule, if anything.
func checkSchedule(s contract.Schedule) error {
	if !slices.Contains(contract.ScheduleEvery, s.Every) {
		return fmt.Errorf("every is one of day, weekdays, week, month, quarter and hours, not %q", s.Every)
	}
	if _, _, err := at(s.At); err != nil {
		return err
	}
	switch s.Every {
	case "week":
		if len(s.Days) == 0 {
			return fmt.Errorf("a weekly schedule names its days")
		}
		for _, d := range s.Days {
			if !slices.Contains(contract.WeekDays, d) {
				return fmt.Errorf("%q is not a day: mon, tue, wed, thu, fri, sat or sun", d)
			}
		}
	case "month", "quarter":
		if s.Day < 1 || s.Day > 31 {
			return fmt.Errorf("the day of a month is 1 to 31")
		}
	case "hours":
		if s.Hours < 1 || s.Hours > 24 {
			return fmt.Errorf("an hourly schedule's hours are 1 to 24")
		}
	}
	return nil
}

// Next is the first time the schedule names after from, in from's time zone.
func Next(s contract.Schedule, from time.Time) time.Time {
	if s.Every == "hours" {
		return from.Truncate(time.Minute).Add(time.Duration(max(s.Hours, 1)) * time.Hour)
	}
	hour, minute, _ := at(s.At)
	for i := 0; i < 800; i++ {
		day := time.Date(from.Year(), from.Month(), from.Day()+i, hour, minute, 0, 0, from.Location())
		if day.After(from) && on(s, day) {
			return day
		}
	}
	return from.Add(24 * time.Hour)
}

// on says the schedule runs on the day of t.
func on(s contract.Schedule, t time.Time) bool {
	switch s.Every {
	case "weekdays":
		return t.Weekday() != time.Saturday && t.Weekday() != time.Sunday
	case "week":
		return slices.Contains(s.Days, contract.WeekDays[t.Weekday()])
	case "month", "quarter":
		if s.Every == "quarter" && t.Month()%3 != 1 {
			return false
		}
		last := time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, t.Location()).Day()
		return t.Day() == min(s.Day, last)
	}
	return true
}
