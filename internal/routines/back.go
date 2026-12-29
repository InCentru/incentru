// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"time"

	"github.com/InCentru/incentru/contract"
)

// openFind is something a routine found that was still so at its last check. The state file is
// plain text, so it holds the finding's words and stand-ins only.
type openFind struct {
	Finding Finding   `json:"finding"`
	Since   time.Time `json:"since"`
	// Settings is the fingerprint of the connection's settings: something that is no longer found
	// because the person took it out of the settings is not over.
	Settings string `json:"settings,omitempty"`
}

// maxAlone is how many new items of one watch are told of in a sentence each.
const maxAlone = 5

// passing are the topics of the watches that find what changed since they last looked.
var passing = []string{"dns_changed", "broken_links"}

// lasts says the watch finds what is so now, so what it no longer finds is over.
func (w watch) lasts() bool {
	return (w.w.Index == nil || len(w.w.Index.Changes) == 0) && !slices.Contains(passing, w.w.Topic)
}

// tellsBack says the routine also tells the person when what it found is over.
func tellsBack(r contract.Routine) bool { return r.When.Found != nil && r.When.Found.Back }

func splitLasting(fs []found) (lasting, rest []found) {
	for _, f := range fs {
		if f.lasts {
			lasting = append(lasting, f)
		} else {
			rest = append(rest, f)
		}
	}
	return lasting, rest
}

func overOnly(fs []found) bool {
	return len(fs) > 0 && !slices.ContainsFunc(fs, func(f found) bool { return !f.Over })
}

// openAndOver compares what the watches found with what was still open, and remembers it. It
// gives what is new and what is over. A watch that could not run changes nothing, and neither a
// watch that is gone nor changed settings make anything over. ok says which watches ran, and rest
// those whose turn it was not: what they found stays as it was.
func (e *Engine) openAndOver(ctx context.Context, r contract.Routine, fs []found, ok, rest map[string]bool, now time.Time) (fresh, over []found) {
	settings := e.settingsPrints(ctx)
	// Each item with a sentence of its own can be told of again, by itself, once it is over.
	alone := map[string]found{}
	for _, f := range fs {
		for i, k := range f.keys {
			alone[k] = e.only(f, i)
		}
	}
	err := e.st.update(func(sf *stateFile) error {
		s := sf.of(r.ID)
		var newKeys []string
		for _, f := range fs {
			var keep []int
			for i, k := range f.keys {
				if _, open := s.Open[k]; !open && !slices.Contains(newKeys, k) {
					keep = append(keep, i)
					newKeys = append(newKeys, k)
				}
			}
			if len(keep) > maxAlone {
				fresh = append(fresh, e.only(f, keep...))
				continue
			}
			for _, i := range keep {
				fresh = append(fresh, e.only(f, i))
			}
		}
		// A condition that does not hold yet leaves what was found for the next check.
		if len(fresh) > 0 && r.If != "" && !holds(r.If, e.vars(r, map[string]any{"found": foundList(fresh)}, now)) {
			fresh, newKeys = nil, nil
		}
		for _, k := range sortedKeys(s.Open) {
			o := s.Open[k]
			print := settings[o.Finding.Conn]
			if _, still := alone[k]; still {
				o.Settings = print
				s.Open[k] = o
				continue
			}
			ran, known := ok[o.Finding.Watch]
			if known && !ran || rest[o.Finding.Watch] {
				continue
			}
			delete(s.Open, k)
			if known && o.Settings == print {
				f := o.Finding
				f.Over, f.Minutes = true, int(math.Round(now.Sub(o.Since).Minutes()))
				f.Fix = ""
				over = append(over, found{Finding: f, keys: []string{k}})
			}
		}
		for _, k := range newKeys {
			if s.Open == nil {
				s.Open = map[string]openFind{}
			}
			if len(s.Open) < maxSeen {
				f := alone[k].Finding
				s.Open[k] = openFind{Finding: f, Since: now, Settings: settings[f.Conn]}
			}
		}
		if len(s.Open) == 0 && len(over) > 0 {
			s.Told = ""
		}
		// With watches that rest, all have looked once each ran since the round began.
		whole := !s.Missed
		for ref := range rest {
			whole = whole && !s.Ran[ref].Before(s.Cursor)
		}
		if len(ok) > 0 && whole && !slices.Contains(slices.Collect(maps.Values(ok)), false) {
			s.Checked = now
		}
		return nil
	})
	if err != nil {
		e.cfg.Log.Warn("the routine's state cannot be written", "routine", r.ID, "error", err)
		return nil, nil
	}
	return fresh, over
}

// only is the finding with just the items at the places given.
func (e *Engine) only(f found, at ...int) found {
	out := f
	out.items, out.keys, out.Items = nil, nil, nil
	var titles []any
	for _, i := range at {
		out.keys = append(out.keys, f.keys[i])
		if i < len(f.items) {
			out.items = append(out.items, f.items[i])
			if t := titleOf(f.items[i]); t != "" && len(titles) < 5 {
				titles = append(titles, t)
			}
		}
	}
	if masked, ok := e.cfg.Mask(titles).([]any); ok {
		for _, t := range masked {
			out.Items = append(out.Items, fmt.Sprint(t))
		}
	}
	out.Count = max(len(out.items), 1)
	out.Says = Fill(out.Template, out.Count, out.System)
	return out
}

// tellOver tells the person what is over, in a run of its own: it only tells, and runs none of
// the routine's tasks.
func (e *Engine) tellOver(ctx context.Context, r contract.Routine, trigger string, over []found) *Run {
	if len(over) == 0 {
		return nil
	}
	run := e.newRun(r, trigger, e.cfg.Now())
	run.Worked = true
	for _, d := range r.Do {
		if d.Tell != nil {
			e.tell(ctx, r, run, *d.Tell, over)
		}
	}
	run.State = StateDone
	e.finishRun(run, over)
	return run
}

// SitesWatched says for which connections a routine that is on tells here when a website is down
// and when it is back. Those in down have a website that was down at the last check; looked is
// when the others were last checked.
func (e *Engine) SitesWatched(ctx context.Context) (down map[string]bool, looked map[string]time.Time, err error) {
	items, err := e.List()
	if err != nil {
		return nil, nil, err
	}
	st, err := e.st.state()
	if err != nil {
		return nil, nil, err
	}
	down, looked = map[string]bool{}, map[string]time.Time{}
	for _, it := range items {
		if !it.On || !tellsBack(it.Routine) || !slices.ContainsFunc(it.Do, func(d contract.Do) bool {
			return d.Tell != nil && (d.Tell.Here || len(d.Tell.Via) > 0)
		}) {
			continue
		}
		for _, o := range st.of(it.ID).Open {
			if o.Finding.Topic == siteDown {
				down[o.Finding.Conn] = true
			}
		}
		for _, w := range e.resolve(ctx, it.When.Found.Watches) {
			// A check from before the routine was turned on is not one it tells of.
			if at := st.Looked[w.ref()]; w.w.Topic == siteDown && at.After(st.of(it.ID).Since) {
				looked[w.conn.ID] = at
			}
		}
	}
	for conn := range down {
		delete(looked, conn)
	}
	return down, looked, nil
}

// stillOpen are the findings that are open, the oldest first.
func stillOpen(open map[string]openFind) []Finding {
	keys := sortedKeys(open)
	sort.SliceStable(keys, func(i, j int) bool { return open[keys[i]].Since.Before(open[keys[j]].Since) })
	out := make([]Finding, len(keys))
	for i, k := range keys {
		out[i] = open[k].Finding
	}
	return out
}
