// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"math"
	"strconv"
	"sync"
	"time"
)

// The uptime of a site is measured from incentru's own checks: each check of status or of the
// "website is down" watch is counted in a day, and each time the site stops answering starts an
// outage that ends at the first check that finds it up again.
const (
	uptimeDays    = 400
	uptimeOutages = 200
	dayFormat     = "2006-01-02"
)

// uptimeMemory is what the checks remember of a site's uptime, kept apart from its other
// memory under "uptime " and the site's name.
type uptimeMemory struct {
	Days    []dayCheck `json:"days,omitempty"`
	Outages []outage   `json:"outages,omitempty"`
}

// dayCheck counts one day's checks of a site: how many, how many found it down, and the
// seconds the answers took in all.
type dayCheck struct {
	Day     string  `json:"day"`
	Checks  int     `json:"checks"`
	Down    int     `json:"down,omitempty"`
	Seconds float64 `json:"seconds,omitempty"`
}

// outage is a time the site did not answer; To is zero while it still does not.
type outage struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to,omitzero"`
}

var uptimeMu sync.Mutex

// noteCheck adds a check of the site to its uptime.
func (w Website) noteCheck(s site, st siteStatus) {
	uptimeMu.Lock()
	defer uptimeMu.Unlock()
	key := "uptime " + s.Name
	var m uptimeMemory
	recallJSON(w.Dir, "website", key, &m)
	now := w.now()
	day := now.Format(dayFormat)
	if n := len(m.Days); n == 0 || m.Days[n-1].Day != day {
		m.Days = append(m.Days, dayCheck{Day: day})
	}
	d := &m.Days[len(m.Days)-1]
	d.Checks++
	open := len(m.Outages) > 0 && m.Outages[len(m.Outages)-1].To.IsZero()
	if st.Up {
		d.Seconds += st.Seconds
		if open {
			m.Outages[len(m.Outages)-1].To = now
		}
	} else {
		d.Down++
		if !open {
			m.Outages = append(m.Outages, outage{From: now})
		}
	}
	if len(m.Days) > uptimeDays {
		m.Days = m.Days[len(m.Days)-uptimeDays:]
	}
	if len(m.Outages) > uptimeOutages {
		m.Outages = m.Outages[len(m.Outages)-uptimeOutages:]
	}
	_ = rememberJSON(w.Dir, "website", key, m)
}

// uptimeAction tells, for the days from to to (both included), how often each site was found up
// by incentru's checks, how fast it answered, and when it was down.
func (w Website) uptimeAction(ss []site, in map[string]any) (map[string]any, error) {
	from, _ := in["from"].(string)
	to, _ := in["to"].(string)
	start, err1 := time.ParseInLocation(dayFormat, from, time.Local)
	end, err2 := time.ParseInLocation(dayFormat, to, time.Local)
	if err1 != nil || err2 != nil {
		return nil, invalidf("from and to are dates, such as 2026-11-01")
	}
	end = end.AddDate(0, 0, 1)
	now := w.now()
	type totals struct {
		checks, down int
		seconds      float64
	}
	sum := func(t totals) map[string]any {
		out := map[string]any{"checks": t.checks, "down": t.down, "up_percent": "", "average_seconds": 0.0}
		if t.checks > 0 {
			out["up_percent"] = percent(t.checks-t.down, t.checks)
		}
		if up := t.checks - t.down; up > 0 {
			out["average_seconds"] = math.Round(t.seconds/float64(up)*10) / 10
		}
		return out
	}
	var all totals
	var rows, outages []any
	for _, s := range ss {
		uptimeMu.Lock()
		var m uptimeMemory
		recallJSON(w.Dir, "website", "uptime "+s.Name, &m)
		uptimeMu.Unlock()
		var t totals
		for _, d := range m.Days {
			if d.Day >= from && d.Day <= to {
				t.checks += d.Checks
				t.down += d.Down
				t.seconds += d.Seconds
			}
		}
		for _, o := range m.Outages {
			stop := o.To
			if stop.IsZero() {
				stop = now
			}
			if !o.From.Before(end) || stop.Before(start) {
				continue
			}
			row := map[string]any{"address": s.Name, "from": o.From.Local().Format("2006-01-02 15:04"),
				"minutes": int(math.Ceil(stop.Sub(o.From).Minutes()))}
			if !o.To.IsZero() {
				row["to"] = o.To.Local().Format("2006-01-02 15:04")
			}
			outages = append(outages, row)
		}
		row := sum(t)
		row["address"] = s.Name
		rows = append(rows, row)
		all.checks += t.checks
		all.down += t.down
		all.seconds += t.seconds
	}
	out := sum(all)
	out["sites"] = plain(rows)
	out["outages"] = plain(outages)
	if out["outages"] == nil {
		out["outages"] = []any{}
	}
	return out, nil
}

// percent is up out of all as a percentage with at most two decimals, such as "99.95%".
func percent(up, all int) string {
	return strconv.FormatFloat(math.Floor(float64(up)/float64(all)*10000)/100, 'f', -1, 64) + "%"
}
