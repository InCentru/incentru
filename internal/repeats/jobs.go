// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package repeats

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/routines"
	"github.com/InCentru/incentru/internal/tasks"
)

const (
	// Days is how far back Find looks.
	Days = 30
	// MinTimes and MinDays are how many times, and on how many different days, a job was done
	// before it counts as repeated.
	MinTimes = 3
	MinDays  = 2
	// jobGap is the pause after which a session's next call starts another job.
	jobGap = 10 * time.Minute
	// minSteps and maxSteps are how many different steps a job no task covers has, to be worth a
	// task of its own.
	minSteps = 2
	maxSteps = 12
)

// Step is an action of a connection, by their names.
type Step struct {
	Connection string
	Action     string
}

// Job is a job an AI tool did several times: Task covers it, or Watches do, or neither does and
// Steps are what it did.
type Job struct {
	// Key is the task's id, the watches' refs, or made from the names of the steps.
	Key     string
	Task    *tasks.Def
	Watches []routines.WatchInfo
	Steps   []Step
	// Times is how many times the job was done in the last Days days, and Calls how many actions
	// it took, the median of those times.
	Times int
	Calls int
	// Extra says the job had a step the task leaves out unless the person turns it on, such as
	// removing what a search found: running the task as it is does less than the job.
	Extra bool
	// Routine does the job at the time the AI tool usually did it. It is only set when neither
	// the job nor the task changes anything, nothing has to be filled in and the job was done
	// every day, every working day or every week. Its Name is in English.
	Routine *contract.Routine
}

// job is one time a job was done: a session's calls without a long pause between them.
type job struct {
	calls []Call
}

func (j job) start() time.Time { return j.calls[0].Time }

// Find returns the jobs done several times in the last Days days of calls: those that one of defs
// covers or, for jobs that only read at regular times, watches, then those nothing covers whose
// steps conns still have. Those done most often come first.
func Find(calls []Call, defs []tasks.Def, watches []routines.WatchInfo, conns []tasks.Conn, now time.Time) []Job {
	all := defs
	// A task a person made is not offered: they know it, and may run it whenever they want.
	defs = slices.DeleteFunc(slices.Clone(defs), func(d tasks.Def) bool { return d.Own != nil })
	byShape := map[string][]job{}
	for _, j := range split(calls, now.AddDate(0, 0, -Days)) {
		if s := j.shape(); s != "" {
			byShape[s] = append(byShape[s], j)
		}
	}
	best := map[string]Job{}
	// In a fixed order, so that the same calls always give the same jobs.
	for _, shape := range slices.Sorted(maps.Keys(byShape)) {
		same := byShape[shape]
		found, ok := byTask(same, defs, now)
		if !ok {
			found, ok = byWatches(same, watches, now)
		}
		if !ok {
			found, ok = bySteps(same, all, conns, now)
		}
		if ok && found.Times > best[found.Key].Times {
			best[found.Key] = found
		}
	}
	out := make([]Job, 0, len(best))
	for _, j := range best {
		out = append(out, j)
	}
	slices.SortFunc(out, func(a, b Job) int {
		return cmp.Or(cmp.Compare(min(len(a.Steps), 1), min(len(b.Steps), 1)), cmp.Compare(b.Times, a.Times), cmp.Compare(a.Key, b.Key))
	})
	return out
}

// split cuts the calls since the time into jobs, without the reads that failed.
func split(calls []Call, since time.Time) []job {
	bySession := map[string][]Call{}
	for _, c := range calls {
		if !c.Time.Before(since) && (c.OK || c.Change) {
			bySession[c.Session] = append(bySession[c.Session], c)
		}
	}
	var out []job
	for _, cs := range bySession {
		slices.SortStableFunc(cs, func(a, b Call) int { return a.Time.Compare(b.Time) })
		from := 0
		for i := 1; i <= len(cs); i++ {
			if i == len(cs) || cs[i].Time.Sub(cs[i-1].Time) > jobGap {
				out = append(out, job{cs[from:i]})
				from = i
			}
		}
	}
	slices.SortFunc(out, func(a, b job) int { return a.start().Compare(b.start()) })
	return out
}

// shape is what the job did, in order: a run of the same action counts once, and looking
// something up not at all. A task that was run is told apart by its id.
func (j job) shape() string {
	var parts []string
	for _, c := range j.calls {
		if c.Lookup {
			continue
		}
		p := c.Connection + "\x00" + c.Action
		if c.Action == RunTask && len(c.Fits) > 0 {
			p += "\x00" + strings.TrimSuffix(c.Fits[0], filledIn)
		}
		if len(parts) == 0 || parts[len(parts)-1] != p {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, "\x01")
}

// repeated says whether js are enough times on enough days.
func repeated(js []job, now time.Time) bool {
	return len(js) >= MinTimes && len(days(js, now)) >= MinDays
}

// days are the different local days js started on, each with the time of its first job.
func days(js []job, now time.Time) []time.Time {
	var out []time.Time
	for _, j := range js {
		t := j.start().In(now.Location())
		if len(out) == 0 || date(out[len(out)-1]) != date(t) {
			out = append(out, t)
		}
	}
	return out
}

// date is t's local day, as a number of days that has no daylight saving in it.
func date(t time.Time) int64 {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC).Unix() / (24 * 60 * 60)
}

func calls(js []job) int {
	n := make([]int, len(js))
	for i, j := range js {
		n[i] = len(j.calls)
	}
	slices.Sort(n)
	return n[len(n)/2]
}

// byTask finds the task that covers the jobs, which have the same shape: the one with the fewest
// steps the jobs did not have, and a task of one system before a recipe.
func byTask(js []job, defs []tasks.Def, now time.Time) (Job, bool) {
	var best Job
	bestMissing := 0
	for i := range defs {
		d := &defs[i]
		var covered []job
		missing, change, filled, extra := 0, d.Changes(), false, false
		for _, j := range js {
			c, ok := covers(*d, j)
			if !ok {
				continue
			}
			covered = append(covered, j)
			missing = max(missing, c.missing)
			change, filled, extra = change || c.change, filled || c.filled, extra || c.extra
		}
		if !repeated(covered, now) {
			continue
		}
		if best.Task != nil && (missing > bestMissing || missing == bestMissing && (d.Recipe || !best.Task.Recipe)) {
			continue
		}
		bestMissing = missing
		best = Job{Key: d.ID, Task: d, Times: len(covered), Calls: calls(covered), Extra: extra}
		if s := schedule(covered, now); s != nil && !change && !filled && runsAsIs(*d) {
			do := contract.DoTask{ID: d.ID}
			for _, in := range d.Inputs {
				if in.Type == "period" && s.Every == "week" {
					do.Input = map[string]string{in.Key: "'last_week'"}
				}
			}
			best.Routine = &contract.Routine{Name: Name(d.Title), When: contract.When{Schedule: s},
				Do: []contract.Do{{Task: &do}, {Tell: &contract.DoTell{Here: true}}}}
		}
	}
	return best, best.Task != nil
}

// runsAsIs says the task needs nothing filled in.
func runsAsIs(d tasks.Def) bool {
	return !slices.ContainsFunc(d.Inputs, func(in contract.TaskInput) bool {
		return contract.IsIndexKind(in.Type) || in.Required && in.Default == nil
	})
}

// Name is title cut to the length a routine's name may have.
func Name(title string) string {
	if r := []rune(title); len(r) > 60 {
		return string(r[:60])
	}
	return title
}

type coverage struct {
	// missing counts the steps the task runs by default that the job did not have.
	missing int
	change  bool
	filled  bool
	extra   bool
}

// covers says whether running d does all the job did, and changes nothing the job did not.
func covers(d tasks.Def, j job) (coverage, bool) {
	var c coverage
	if slices.ContainsFunc(j.calls, func(c Call) bool { return c.Action == RunTask }) {
		for _, call := range j.calls {
			if call.Lookup {
				continue
			}
			if call.Action != RunTask || !call.OK || len(call.Fits) == 0 || strings.TrimSuffix(call.Fits[0], filledIn) != d.ID {
				return c, false
			}
			c.change = c.change || call.Change
			c.filled = c.filled || call.Fits[0] != d.ID
		}
		return c, true
	}
	picks := slices.ContainsFunc(d.Inputs, func(in contract.TaskInput) bool { return contract.IsIndexKind(in.Type) })
	type at struct{ part, step int }
	steps := map[string]at{}
	for p, part := range d.Parts {
		for i, st := range part.Task.Steps {
			steps[tasks.PrefixTask+part.Conn.Name+":"+part.Task.Key+"/"+st.Key] = at{p, i}
		}
	}
	done := map[at]bool{}
	last := map[int]int{} // by part, the latest step that changed something
	for _, call := range j.calls {
		if call.Lookup {
			if !picks {
				return c, false
			}
			continue
		}
		if !call.OK {
			return c, false
		}
		// The first step in the task's order the call may be, one not done yet if there is one.
		found, fit := at{-1, -1}, ""
		for _, f := range call.Fits {
			s, ok := steps[strings.TrimSuffix(f, filledIn)]
			if !ok || call.Change && s.step < last[s.part] {
				continue
			}
			if found.part < 0 || done[found] && !done[s] || done[found] == done[s] && s.step < found.step {
				found, fit = s, f
			}
		}
		if found.part < 0 {
			return c, false
		}
		done[found] = true
		c.filled = c.filled || strings.HasSuffix(fit, filledIn)
		if call.Change {
			c.change = true
			last[found.part] = found.step
		}
	}
	for p, part := range d.Parts {
		m := part.Conn.Module()
		for i, st := range part.Task.Steps {
			if done[at{p, i}] {
				c.extra = c.extra || st.Off
				// A step that goes through what an earlier one found is only the same job after it.
				for _, m := range stepName.FindAllStringSubmatch(quoted.ReplaceAllString(st.Each, "''"), -1) {
					if from, ok := steps[tasks.PrefixTask+part.Conn.Name+":"+part.Task.Key+"/"+m[1]]; ok && !done[from] {
						return c, false
					}
				}
				continue
			}
			if st.Off {
				continue
			}
			a := m.Actions[st.Action]
			change := a == nil || !a.ReadOnly
			if change && !c.change {
				return c, false // the job only read
			}
			if optional(st.When, d.Inputs) {
				continue
			}
			if change {
				return c, false
			}
			c.missing++
		}
	}
	// A task that mostly does other things is another job.
	return c, len(done) >= c.missing
}

// optional says that when, a step's condition, depends on something the person may leave empty.
func optional(when string, inputs []contract.TaskInput) bool {
	for _, m := range inputName.FindAllStringSubmatch(quoted.ReplaceAllString(when, "''"), -1) {
		if slices.ContainsFunc(inputs, func(in contract.TaskInput) bool { return in.Key == m[1] && !in.Required }) {
			return true
		}
	}
	return false
}

// byWatches finds the watches that look at all the jobs read, when the jobs were done at regular
// times: a routine then checks them.
func byWatches(js []job, watches []routines.WatchInfo, now time.Time) (Job, bool) {
	known := map[string]routines.WatchInfo{}
	for _, w := range watches {
		known[watchPrefix+w.System+":"+w.Key] = w
	}
	// The watches of the latest job; an earlier one counts when they cover it too.
	var use []string
	for _, c := range js[len(js)-1].calls {
		i := slices.IndexFunc(c.Fits, func(f string) bool { _, ok := known[f]; return ok })
		if i < 0 {
			return Job{}, false
		}
		if !slices.Contains(use, c.Fits[i]) {
			use = append(use, c.Fits[i])
		}
	}
	var covered []job
	for _, j := range js {
		if !slices.ContainsFunc(j.calls, func(c Call) bool {
			return c.Change || !slices.ContainsFunc(c.Fits, func(f string) bool { return slices.Contains(use, f) })
		}) {
			covered = append(covered, j)
		}
	}
	if !repeated(covered, now) {
		return Job{}, false
	}
	s := schedule(covered, now)
	if s == nil {
		return Job{}, false
	}
	out := Job{Times: len(covered), Calls: calls(covered)}
	var refs []string
	for _, f := range use {
		out.Watches = append(out.Watches, known[f])
		refs = append(refs, known[f].Ref)
	}
	out.Key = strings.Join(slices.Sorted(slices.Values(refs)), " ")
	out.Routine = &contract.Routine{Name: Name(out.Watches[0].Title), When: contract.When{Schedule: s},
		Do: []contract.Do{{Check: &contract.DoCheck{Watches: refs}}, {Tell: &contract.DoTell{Here: true}}}}
	return out, true
}

// bySteps names the steps of the jobs, which have the same shape, when no task does any of them:
// neither one of the systems' own nor one a person made of the same steps.
func bySteps(js []job, defs []tasks.Def, conns []tasks.Conn, now time.Time) (Job, bool) {
	if !repeated(js, now) {
		return Job{}, false
	}
	var steps []Step
	for _, c := range js[0].calls {
		s := Step{c.Connection, c.Action}
		if c.Lookup || slices.Contains(steps, s) {
			continue
		}
		i := slices.IndexFunc(conns, func(x tasks.Conn) bool { return x.Name == s.Connection })
		if i < 0 || conns[i].Module() == nil || conns[i].Module().Actions[s.Action] == nil {
			return Job{}, false // it is gone, or a whole task was run
		}
		steps = append(steps, s)
	}
	if len(steps) < minSteps || len(steps) > maxSteps {
		return Job{}, false
	}
	for _, d := range defs {
		if d.Own == nil {
			if slices.ContainsFunc(js, func(j job) bool { _, ok := covers(d, j); return ok }) {
				return Job{}, false
			}
			continue
		}
		if !slices.ContainsFunc(steps, func(s Step) bool {
			return !slices.ContainsFunc(d.Stages, func(st tasks.Stage) bool {
				return st.Def.ID == tasks.PrefixAction+s.Connection+":"+s.Action
			})
		}) {
			return Job{}, false
		}
	}
	sum := sha256.Sum256([]byte(js[0].shape()))
	return Job{Key: "steps:" + hex.EncodeToString(sum[:8]), Steps: steps, Times: len(js), Calls: calls(js)}, true
}

// schedule is when the jobs were done, if that was every day, every working day or every week for
// at least three quarters of the time; else nil. The time of day is the median one, rounded down
// to the half hour.
func schedule(js []job, now time.Time) *contract.Schedule {
	on := days(js, now)
	if len(on) < MinTimes {
		return nil
	}
	var daily, working, weekly int
	weekend := false
	var minutes []int
	weekdays := map[time.Weekday]int{}
	for i, t := range on {
		minutes = append(minutes, t.Hour()*60+t.Minute())
		weekdays[t.Weekday()]++
		weekend = weekend || t.Weekday() == time.Saturday || t.Weekday() == time.Sunday
		if i == 0 {
			continue
		}
		gap := date(t) - date(on[i-1])
		if gap == 1 {
			daily++
		}
		if gap == 1 || gap == 3 && t.Weekday() == time.Monday {
			working++
		}
		if gap >= 6 && gap <= 8 {
			weekly++
		}
	}
	slices.Sort(minutes)
	m := minutes[len(minutes)/2] / 30 * 30
	s := &contract.Schedule{At: fmt.Sprintf("%02d:%02d", m/60, m%60)}
	mostly := func(n int) bool { return 4*n >= 3*(len(on)-1) }
	switch {
	case !weekend && mostly(working):
		s.Every = "weekdays"
	case mostly(daily):
		s.Every = "day"
	case mostly(weekly):
		day := on[len(on)-1].Weekday()
		for d := time.Sunday; d <= time.Saturday; d++ {
			if weekdays[d] > weekdays[day] {
				day = d
			}
		}
		s.Every, s.Days = "week", []string{contract.WeekDays[day]}
	default:
		return nil
	}
	return s
}

// Runs says whether one of the routines already does the job: it runs the task, or every one of
// the watches, named by themselves or by their topic.
func (j Job) Runs(rs []contract.Routine) bool {
	for _, r := range rs {
		var refs []string
		if r.When.Found != nil {
			refs = append(refs, r.When.Found.Watches...)
		}
		for _, d := range r.Do {
			if d.Task != nil && j.Task != nil && d.Task.ID == j.Key {
				return true
			}
			if d.Check != nil {
				refs = append(refs, d.Check.Watches...)
			}
		}
		if len(j.Watches) > 0 && !slices.ContainsFunc(j.Watches, func(w routines.WatchInfo) bool {
			return !slices.Contains(refs, w.Ref) && !slices.Contains(refs, w.System+":"+w.Key) &&
				(w.Topic == "" || !slices.Contains(refs, w.Topic))
		}) {
			return true
		}
	}
	return false
}
