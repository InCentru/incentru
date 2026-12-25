// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"crypto/rand"
	"errors"
	"maps"
	"math/big"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/contract"
)

// MadeMarker stands for a password incentru makes, everywhere a plan or a run is shown, kept or
// approved. The password itself exists only while the step that sends it runs, and in
// MadePasswords until the person has seen it.
const MadeMarker = "(made when it runs)"

// MadeFor is how long a made password waits in memory to be shown.
const MadeFor = 7 * 24 * time.Hour

// MadePassword is a first password incentru made on one system, for the person to pass on.
type MadePassword struct {
	Conn     string `json:"conn"`
	Login    string `json:"login"`
	Password string `json:"password"`
	// Change says the system asks for a new password at the first sign-in.
	Change bool `json:"change,omitempty"`

	made time.Time
}

// MadePasswords keeps the passwords runs made, in this process's memory only, until they are
// shown once, their step is undone, or MadeFor passes. Nothing writes them anywhere.
type MadePasswords struct {
	mu   sync.Mutex
	runs map[string][]MadePassword
}

// NewMadePasswords is an empty MadePasswords.
func NewMadePasswords() *MadePasswords { return &MadePasswords{runs: map[string][]MadePassword{}} }

func (m *MadePasswords) add(run string, p MadePassword) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.runs[run] = slices.DeleteFunc(m.runs[run], func(x MadePassword) bool { return x.Conn == p.Conn })
	m.runs[run] = append(m.runs[run], p)
}

// forget drops the run's password on the connection.
func (m *MadePasswords) forget(run, conn string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.runs[run] = slices.DeleteFunc(m.runs[run], func(x MadePassword) bool { return x.Conn == conn })
	if len(m.runs[run]) == 0 {
		delete(m.runs, run)
	}
}

// expire drops the passwords older than MadeFor.
func (m *MadePasswords) expire(now time.Time) {
	for run, ps := range m.runs {
		ps = slices.DeleteFunc(ps, func(x MadePassword) bool { return now.Sub(x.made) > MadeFor })
		if len(ps) == 0 {
			delete(m.runs, run)
		} else {
			m.runs[run] = ps
		}
	}
}

// has says the run has passwords nobody has seen yet.
func (m *MadePasswords) has(run string, now time.Time) bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.expire(now)
	return len(m.runs[run]) > 0
}

// take gives the run's passwords and forgets them.
func (m *MadePasswords) take(run string, now time.Time) []MadePassword {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.expire(now)
	out := m.runs[run]
	delete(m.runs, run)
	return out
}

// The states of a run's made passwords.
const (
	MadeReady = "ready" // waiting to be shown, once
	MadeShown = "shown"
	MadeGone  = "gone" // nobody saw them, and they are no longer in memory
)

// PasswordsState says whether the passwords the run made can still be shown, and "" for a run
// that made none.
func (e *Engine) PasswordsState(r *Run) string {
	switch {
	case len(r.Made) == 0:
		return ""
	case e.cfg.Made.has(r.ID, e.cfg.Now()):
		return MadeReady
	case r.PasswordsShown:
		return MadeShown
	}
	return MadeGone
}

// ShowPasswords gives the passwords the run made, once: after it they are gone from memory. It
// gives none when the run made none, they were shown before, or another process made them.
func (e *Engine) ShowPasswords(id string) ([]MadePassword, error) {
	if !e.claim(id) {
		return nil, ErrRunning
	}
	defer e.release(id)
	r, done, err := e.pending(id)
	switch {
	case errors.Is(err, ErrBusy):
		return nil, ErrRunning
	case err != nil:
		return nil, err
	}
	defer done()
	if r.State == RunScheduled {
		return nil, nil
	}
	out := e.cfg.Made.take(id, e.cfg.Now())
	if len(out) == 0 {
		return nil, nil
	}
	r.PasswordsShown = true
	if err := e.save(r); err != nil {
		// The person sees them all the same: they are kept nowhere else.
		e.cfg.Log.Warn("a task run could not be saved", "run", r.ID, "err", err)
	}
	return out, nil
}

// MakesPasswords says the plan has a step that sends a password incentru makes.
func (p *Plan) MakesPasswords() bool {
	if len(p.Made) == 0 {
		return false
	}
	for _, s := range p.Systems {
		if s.LeftOut != nil || s.Off {
			continue
		}
		for _, st := range s.Steps {
			if !st.On || st.Skipped {
				continue
			}
			cs, _ := specOf(s.steps(), st.Key)
			for _, expr := range cs.Input {
				if slices.ContainsFunc(p.Made, func(k string) bool { return contract.ReadsInput(expr, k) }) {
					return true
				}
			}
		}
	}
	return false
}

// The characters of a made password: no 0, O, 1, l or I, which look alike on paper.
const (
	madeUpper = "ABCDEFGHJKLMNPQRSTUVWXYZ"
	madeLower = "abcdefghijkmnopqrstuvwxyz"
	madeDigit = "23456789"
)

// newPassword makes a password of 16 letters and digits in four groups with hyphens between
// them, with at least one capital, one small letter and one digit.
func newPassword() string {
	pick := func(from string) byte {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(from))))
		if err != nil {
			panic("tasks: no randomness: " + err.Error())
		}
		return from[n.Int64()]
	}
	for {
		var b strings.Builder
		for i := range 16 {
			if i > 0 && i%4 == 0 {
				b.WriteByte('-')
			}
			b.WriteByte(pick(madeUpper + madeLower + madeDigit))
		}
		if s := b.String(); strings.ContainsAny(s, madeUpper) && strings.ContainsAny(s, madeLower) && strings.ContainsAny(s, madeDigit) {
			return s
		}
	}
}

// hasMade says a made password stands somewhere in v.
func hasMade(v any) bool { return holds(v, MadeMarker) }

// withMade is a step's input with password in the fields the step passes a made password in, and
// whether it has one. The marker anywhere else is text somebody gave, such as a name: it stays as
// it is, so that a password never ends up where people can read it.
func (p *Plan) withMade(cs contract.Step, in map[string]any, password func() string) (map[string]any, bool) {
	var out map[string]any
	for field, expr := range cs.Input {
		key, ok := strings.CutPrefix(strings.TrimSpace(expr), "input.")
		if !ok || !slices.Contains(p.Made, key) || in[field] != MadeMarker {
			continue
		}
		if out == nil {
			out = maps.Clone(in)
		}
		out[field] = password()
	}
	if out == nil {
		return in, false
	}
	return out, true
}

// unmade is v with the marker where the password is.
func unmade(v any, password string) any {
	switch x := v.(type) {
	case string:
		return strings.ReplaceAll(x, password, MadeMarker)
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, y := range x {
			out[k] = unmade(y, password)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, y := range x {
			out[i] = unmade(y, password)
		}
		return out
	}
	return v
}

// sent is an item's input as it goes to the system, with the password made for the run and the
// system in place, and the password, or "" when the input has none. The steps of one system
// share its password.
func (e *Engine) sent(r *Run, s *System, cs contract.Step, in map[string]any) (map[string]any, string) {
	pw := ""
	out, _ := r.Plan.withMade(cs, in, func() string {
		key := r.ID + "/" + s.ConnID
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.making[key] == "" {
			e.making[key] = newPassword()
		}
		pw = e.making[key]
		return pw
	})
	return out, pw
}

// doneMaking forgets the passwords the run's steps shared.
func (e *Engine) doneMaking(run string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for k := range e.making {
		if strings.HasPrefix(k, run+"/") {
			delete(e.making, k)
		}
	}
}

// made keeps the password a step set, for the person to see once, unless nobody can sign in with it.
func (e *Engine) made(r *Run, s *System, out any, password string) {
	if noSignIn(out) {
		return
	}
	p := MadePassword{Conn: s.Conn, Password: password, made: e.cfg.Now()}
	m, _ := out.(map[string]any)
	p.Change, _ = m["must_change"].(bool)
	if p.Login, _ = m["login"].(string); p.Login == "" {
		p.Login, _ = s.Bound["login"].(string)
	}
	e.cfg.Made.add(r.ID, p)
	if !slices.Contains(r.Made, s.Conn) {
		r.Made = append(r.Made, s.Conn)
	}
	r.PasswordsShown = false
}
