// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"context"
	"encoding/json"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/tasks"
)

// What tells the person goes through a queue in the state file, which Tick sends from. So two
// incentru on one machine send a message once, one that fails is tried again, and what happens
// in the quiet hours is told when they end. The state file is plain text: the queue holds
// sentences and stand-ins only.

// wayHere is the queue's name for this computer.
const wayHere = "computer"

// The levels a tell step may ask for, in place of going by what was found.
const (
	LevelUrgent = "urgent"
	LevelRest   = "rest"
)

const (
	// approvalAfter is how long a change waits for an OK before it is told of away from this
	// computer: someone in front of it has seen the notification by then.
	approvalAfter = 2 * time.Minute
	// keepHere is how long a notification waits for the app to show it, and keepQueued how long
	// a message that cannot be sent is tried.
	keepHere   = time.Hour
	keepQueued = 24 * time.Hour
	// maxSends messages in sendWindow go one way; what comes after waits and goes as one.
	maxSends   = 3
	sendWindow = 10 * time.Minute
	// maxQueue is how many messages wait at most; the oldest go first.
	maxQueue = 500
)

// retryAfter is how long to wait after each failed try; the last goes on repeating.
var retryAfter = []time.Duration{time.Minute, 2 * time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute}

// urgentTopics are the topics of what can't wait. A change waiting for an OK can't either.
var urgentTopics = []string{"site_down", "new_admin"}

// queued is one thing to tell, one way.
type queued struct {
	ID  string `json:"id"`
	Way string `json:"way"`
	// Run is the routine run that tells it; a notification here shows what one run found.
	Run   string `json:"run,omitempty"`
	Title string `json:"title,omitempty"`
	Line  string `json:"line,omitempty"`
	// Body is the text of a message that goes by itself, such as the morning summary.
	Body  string `json:"body,omitempty"`
	Route string `json:"route,omitempty"`
	// Key is what was found, by fingerprint, or the change that waits.
	Key    string    `json:"key,omitempty"`
	Urgent bool      `json:"urgent,omitempty"`
	Over   bool      `json:"over,omitempty"`
	At     time.Time `json:"at"`
}

// told is something the person was told of away from this computer, so it is told once however
// many routines find it, and once more when it is over.
type told struct {
	Finding Finding   `json:"finding,omitzero"`
	At      time.Time `json:"at"`
	Ways    []string  `json:"ways"`
	// Lasts says it is so until a check no longer finds it; Back says to tell of that.
	Lasts bool `json:"lasts,omitempty"`
	Back  bool `json:"back,omitempty"`
	// Settings is the fingerprint of the connection's settings, as in openFind.
	Settings string `json:"settings,omitempty"`
}

// wayState is how sending one way goes.
type wayState struct {
	Last time.Time `json:"last,omitzero"`
	// Problem is why the last message could not be sent; empty once one was.
	Problem string      `json:"problem,omitempty"`
	Tries   int         `json:"tries,omitempty"`
	Next    time.Time   `json:"next,omitzero"`
	Sent    []time.Time `json:"sent,omitempty"`
}

type reachState struct {
	Queue []queued             `json:"queue,omitempty"`
	Told  map[string]told      `json:"told,omitempty"`
	Ways  map[string]*wayState `json:"ways,omitempty"`
	// Asking says the changes waiting for an OK are told of away from this computer: those that
	// waited already when that was turned on are not.
	Asking bool `json:"asking,omitempty"`
}

func (r *reachState) add(q queued) {
	q.ID = newRunID()
	r.Queue = append(r.Queue, q)
	if n := len(r.Queue) - maxQueue; n > 0 {
		r.Queue = slices.Delete(r.Queue, 0, n)
	}
}

func (r *reachState) way(id string) *wayState {
	if r.Ways == nil {
		r.Ways = map[string]*wayState{}
	}
	if r.Ways[id] == nil {
		r.Ways[id] = &wayState{}
	}
	return r.Ways[id]
}

func (r *reachState) remember(key string, t told) {
	if r.Told == nil {
		r.Told = map[string]told{}
	}
	r.Told[key] = t
	if len(r.Told) <= maxSeen {
		return
	}
	keys := sortedKeys(r.Told)
	sort.SliceStable(keys, func(i, j int) bool { return r.Told[keys[i]].At.Before(r.Told[keys[j]].At) })
	for _, k := range keys[:len(keys)-maxSeen] {
		delete(r.Told, k)
	}
}

func (e *Engine) reach() local.Reach {
	if e.cfg.Reach == nil {
		return local.Settings{}.Reaching()
	}
	return e.cfg.Reach()
}

// WayState says how sending one way goes: when a message last went out, and why the last try
// failed, if it did.
func (e *Engine) WayState(id string) (last time.Time, problem string) {
	st, err := e.st.state()
	if err != nil || st.Reach.Ways[id] == nil {
		return last, ""
	}
	return st.Reach.Ways[id].Last, st.Reach.Ways[id].Problem
}

// ReachChanged forgets the failed tries, so what waits is sent at the next tick, the way the
// person now wants it.
func (e *Engine) ReachChanged() error {
	ways := e.reach().Ways
	defer e.Kick()
	return e.st.update(func(f *stateFile) error {
		for id, s := range f.Reach.Ways {
			if !slices.ContainsFunc(ways, func(w local.ReachWay) bool { return w.ID == id }) {
				delete(f.Reach.Ways, id)
				continue
			}
			s.Tries, s.Next, s.Problem = 0, time.Time{}, ""
		}
		return nil
	})
}

func urgent(t contract.DoTell, f found) bool {
	switch t.Level {
	case LevelUrgent:
		return true
	case LevelRest:
		return false
	}
	return slices.Contains(urgentTopics, f.Topic)
}

// waysOf picks the ways a tell step names: "computer", "email", "phone", the name or id of the
// connection a way goes through, or a way's id. It also gives the names that are none.
func (e *Engine) waysOf(ctx context.Context, r local.Reach, via []string) (here bool, out []local.ReachWay, unknown []string) {
	names := map[string]string{}
	for _, c := range e.conns(rules.OnMachine(ctx)) {
		names[c.ID] = c.Name
	}
	for _, v := range via {
		if v == wayHere {
			here = true
			continue
		}
		ok := false
		for _, w := range r.Ways {
			if w.ID != v && w.Connection != v && names[w.Connection] != v && (w.Kind != v || v == local.ReachChat) {
				continue
			}
			ok = true
			if !slices.ContainsFunc(out, func(x local.ReachWay) bool { return x.ID == w.ID }) {
				out = append(out, w)
			}
		}
		if !ok {
			unknown = append(unknown, v)
		}
	}
	return here, out, unknown
}

// tellFound queues what the run found for the ways it goes, and says so in the run.
func (e *Engine) tellFound(ctx context.Context, r contract.Routine, run *Run, t contract.DoTell, fs []found) {
	reach, lang, now := e.reach(), e.cfg.Lang(), e.cfg.Now()
	viaHere, viaWays, unknown := e.waysOf(ctx, reach, t.Via)
	for _, v := range unknown {
		run.Did = append(run.Did, i18n.F("%s is not one of the ways to reach you in Settings.", i18n.V(v)))
	}
	prints := e.settingsPrints(ctx)
	var sent []local.ReachWay
	err := e.st.update(func(sf *stateFile) error {
		q := &sf.Reach
		for _, f := range fs {
			here, ways := viaHere, viaWays
			if len(t.Via) == 0 {
				if urgent(t, f) {
					here, ways = reach.Here.Urgent, waysFor(reach, true)
				} else {
					here, ways = reach.Here.Rest, nil
					run.Summary = run.Summary || len(waysFor(reach, false)) > 0
				}
			}
			isUrgent := len(t.Via) > 0 || urgent(t, f)
			if here {
				q.add(queued{Way: wayHere, Run: run.ID, Title: r.Name, Line: e.says(ctx, lang, f.Finding), Route: "home",
					Urgent: isUrgent, Over: f.Over, At: now})
			}
			if f.Over {
				continue // settle told the ways that were told of it
			}
			for _, w := range ways {
				if e.tellWay(ctx, q, w, r, run, f, isUrgent, prints, lang, now) &&
					!slices.ContainsFunc(sent, func(x local.ReachWay) bool { return x.ID == w.ID }) {
					sent = append(sent, w)
				}
			}
		}
		return nil
	})
	if err != nil {
		e.cfg.Log.Warn("what a routine found cannot be told", "routine", r.ID, "error", err)
		return
	}
	for _, w := range sent {
		run.Did = append(run.Did, i18n.F("Sending it to you by %s.", e.wayName(ctx, w)))
	}
}

// tellWay queues what the way was not told of yet, and says whether there was any.
func (e *Engine) tellWay(ctx context.Context, q *reachState, w local.ReachWay, r contract.Routine, run *Run, f found, isUrgent bool,
	prints map[string]string, lang string, now time.Time) bool {
	var fresh []int
	for i, k := range f.keys {
		if !slices.Contains(q.Told[k].Ways, w.ID) {
			fresh = append(fresh, i)
		}
	}
	if len(f.keys) > 0 && len(fresh) == 0 {
		return false
	}
	part := f
	if len(fresh) < len(f.keys) && len(f.items) > 0 {
		part = e.only(f, fresh...)
	}
	key := ""
	if len(fresh) == 1 {
		key = f.keys[fresh[0]]
	}
	q.add(queued{Way: w.ID, Run: run.ID, Line: e.line(ctx, lang, part.Finding), Route: "home", Key: key, Urgent: isUrgent, At: now})
	for _, i := range fresh {
		k := f.keys[i]
		t, known := q.Told[k]
		if !known {
			t = told{Finding: f.Finding, At: now, Lasts: f.lasts, Settings: prints[f.Conn]}
			if len(f.keys) > 1 {
				t.Finding = e.only(f, i).Finding
			}
		}
		t.Back = t.Back || r.When.Found == nil || r.When.Found.Back
		t.Ways = append(t.Ways, w.ID)
		q.remember(k, t)
	}
	return true
}

// line is a finding's sentence with a few of the items' stand-ins.
func (e *Engine) line(ctx context.Context, lang string, f Finding) string {
	s := e.says(ctx, lang, f)
	var more []string
	for _, x := range f.Items {
		if !strings.Contains(s, x) {
			more = append(more, x)
		}
	}
	if len(more) > 0 {
		s += ": " + strings.Join(more, ", ")
	}
	return s
}

// settle tells the ways that were told of something that it is over, once a check that ran no
// longer finds it, whichever routine checks.
func (e *Engine) settle(ctx context.Context, fs []found, ok map[string]bool, now time.Time) {
	st, err := e.st.state()
	if err != nil || len(st.Reach.Told) == 0 {
		return
	}
	still := map[string]bool{}
	for _, f := range fs {
		for _, k := range f.keys {
			still[k] = true
		}
	}
	prints, lang := e.settingsPrints(ctx), e.cfg.Lang()
	err = e.st.update(func(sf *stateFile) error {
		q := &sf.Reach
		for _, k := range sortedKeys(q.Told) {
			t := q.Told[k]
			if !t.Lasts {
				continue
			}
			print := prints[t.Finding.Conn]
			if still[k] {
				t.Settings = print
				q.Told[k] = t
				continue
			}
			if !ok[t.Finding.Watch] {
				continue
			}
			delete(q.Told, k)
			if !t.Back || t.Settings != print {
				continue
			}
			f := t.Finding
			f.Over, f.Minutes, f.Fix = true, int(math.Round(now.Sub(t.At).Minutes())), ""
			for _, w := range t.Ways {
				// What was not sent yet and is over already is one line.
				q.Queue = slices.DeleteFunc(q.Queue, func(x queued) bool { return x.Way == w && x.Key == k && !x.Over })
				q.add(queued{Way: w, Line: e.line(ctx, lang, f), Route: "home", Key: k, Urgent: true, Over: true, At: now})
			}
		}
		return nil
	})
	if err != nil {
		e.cfg.Log.Warn("what is over cannot be told", "error", err)
	}
}

// settingsPrints are the fingerprints of the connections' settings, by connection id.
func (e *Engine) settingsPrints(ctx context.Context) map[string]string {
	out := map[string]string{}
	for _, c := range e.conns(ctx) {
		raw, _ := json.Marshal(tasks.Settings(c))
		out[c.ID] = fingerprint(string(raw))
	}
	return out
}

// waysFor are the ways for what can't wait, or for the rest.
func waysFor(r local.Reach, urgent bool) []local.ReachWay {
	var out []local.ReachWay
	for _, w := range r.Ways {
		if urgent && w.Urgent || !urgent && w.Rest {
			out = append(out, w)
		}
	}
	return out
}

func approvalKey(id string) string { return "approval/" + id }

// waiting are the changes that wait for the person's OK, by the key they are told under.
func (e *Engine) waiting(now time.Time) map[string]approval.Change {
	out := map[string]approval.Change{}
	if e.cfg.Approvals == nil {
		return out
	}
	cs, err := e.cfg.Approvals.List()
	if err != nil {
		return out
	}
	for _, c := range cs {
		if c.State == approval.Pending && !c.Expired(now) {
			out[approvalKey(c.ID)] = c
		}
	}
	return out
}

// askOutside queues the changes that have waited for an OK for a while, for the ways of what
// can't wait. The text names who asks and the system, never a value of the change.
func (e *Engine) askOutside(now time.Time) {
	ways := waysFor(e.reach(), true)
	st, err := e.st.state()
	if err != nil || len(ways) == 0 && !st.Reach.Asking {
		return
	}
	pending := map[string]approval.Change{}
	if len(ways) > 0 {
		for k, c := range e.waiting(now) {
			if _, done := st.Reach.Told[k]; !done && (!st.Reach.Asking || now.Sub(c.Requested) >= approvalAfter) {
				pending[k] = c
			}
		}
	}
	if len(pending) == 0 && st.Reach.Asking == (len(ways) > 0) {
		return
	}
	lang := e.cfg.Lang()
	err = e.st.update(func(sf *stateFile) error {
		q := &sf.Reach
		first := !q.Asking
		q.Asking = len(ways) > 0
		for _, k := range sortedKeys(pending) {
			if _, done := q.Told[k]; done {
				continue
			}
			t := told{At: now}
			for _, w := range ways {
				t.Ways = append(t.Ways, w.ID)
				if !first {
					q.add(queued{Way: w.ID, Title: i18n.T(lang, "A change waits for your approval"), Line: e.askLine(lang, pending[k]),
						Route: "approvals/" + pending[k].ID, Key: k, Urgent: true, At: now})
				}
			}
			q.remember(k, t)
		}
		return nil
	})
	if err != nil {
		e.cfg.Log.Warn("the changes that wait cannot be told", "error", err)
	}
}

func (e *Engine) askLine(lang string, c approval.Change) string {
	if c.Stopped != nil {
		who := plainName(c.Routine)
		if who == "" {
			who = i18n.T(lang, "Your AI tool")
		}
		return i18n.T(lang, "%s stopped before it changed anything: %s", who, c.Stopped.In(lang, nil))
	}
	who := plainName(c.Routine)
	if who == "" {
		who = plainName(c.AITool)
	}
	if what := plainName(c.Title); what != "" {
		if who == "" {
			who = i18n.T(lang, "Your AI tool")
		}
		what = i18n.T(lang, what)
		if c.Connection != "" {
			what = i18n.T(lang, "%s in %s", what, c.Connection)
		}
		return i18n.T(lang, "%s asks for your OK: %s", who, what)
	}
	switch {
	case who == "" && c.Connection == "":
		return i18n.T(lang, "An AI tool asks to make a change")
	case who == "":
		return i18n.T(lang, "An AI tool asks to make a change in %s", c.Connection)
	case c.Connection == "":
		return i18n.T(lang, "%s asks to make a change", who)
	}
	return i18n.T(lang, "%s asks to make a change in %s", who, c.Connection)
}

// dotted is a dot that would make an address of the words around it.
var dotted = regexp.MustCompile(`\.(\pL)`)

// plainName is a name an AI tool gave itself, or a person a routine, as a message shows it: on
// one line, short, and without what a chat reads as a mention or a link.
func plainName(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune(" .,-+'’&%?!", r) {
			return r
		}
		return ' '
	}, s)
	s = strings.Join(strings.Fields(dotted.ReplaceAllString(s, " $1")), " ")
	if r := []rune(s); len(r) > 60 {
		s = string(r[:60])
	}
	return s
}

// sendSoon sends what waits now, or leaves it to whoever is running the routines.
func (e *Engine) sendSoon(send func()) {
	unlock, err := fileutil.TryLock(filepath.Join(e.st.dir, "due.lock"))
	if err != nil {
		e.Kick()
		return
	}
	defer unlock()
	send()
}
