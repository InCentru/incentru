// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/i18n"
)

// HeldMessage is a message of a task that waits until a person sends it.
type HeldMessage struct {
	ID string `json:"id"`
	// Task and Title are the task that made it, Run the run, Step the title of the step and Thing what a
	// person calls the thing it is for, when the step runs for each one in a list.
	Task  string `json:"task"`
	Title string `json:"title"`
	Run   string `json:"run"`
	Step  string `json:"step"`
	Thing string `json:"thing,omitempty"`
	// Message is the name of the message.
	Message   string `json:"message"`
	Conn      string `json:"conn"`
	Connector string `json:"connector"`
	Action    string `json:"action"`
	// Input is what the action is given when it is sent.
	Input map[string]any `json:"input"`
	At    time.Time      `json:"at"`
	By    By             `json:"by"`
	// State is one of the Held states, and Sending the id of the run that sends it.
	State   string `json:"state,omitempty"`
	Sending string `json:"sending,omitempty"`
	// Why says why it could not be sent the last time.
	Why *i18n.Msg `json:"why,omitempty"`
}

// The states of a held message. One that was sent is not kept.
const (
	HeldWaiting = ""
	HeldSending = "sending"
	// HeldUnclear is one incentru stopped at while it was sent: nobody can tell whether it went.
	HeldUnclear = "unclear"
)

const (
	heldDir = "held"
	// HeldFor is how long a message waits.
	HeldFor = 14 * 24 * time.Hour
	// heldSend is how long sending one message may take.
	heldSend = 10 * time.Minute
)

// ErrUnclear is the error of sending a message again that may have been sent already.
var ErrUnclear = errors.New("it is not clear whether this message was sent")

var heldID = regexp.MustCompile(`^[0-9a-f]{16}$`)

// keepMessage keeps the message the item would send, for a person to send.
func (e *Engine) keepMessage(r *Run, s *System, st *Step, it *Item, in map[string]any, made string) (string, error) {
	switch {
	case e.cfg.Given != nil:
		return "", whyNot(i18n.F("A message that waits for an OK is only for a task that is started on this computer."))
	case e.cfg.Store == nil:
		return "", whyNot(i18n.F("This computer keeps no runs, so the message cannot wait for an OK."))
	}
	secret := made != ""
	for p := r.Plan; p != nil; p = p.outer() {
		secret = secret || sends(in, p.passwordValues())
	}
	if secret {
		return "", whyNot(i18n.F("The message has a password in it, so it cannot wait for an OK: the password would be kept until then."))
	}
	m := HeldMessage{ID: newID(), Task: r.Plan.Task, Title: r.Plan.Title, Run: cmp.Or(r.Root, r.ID), Step: st.Title, Message: s.Holds,
		Conn: s.Conn, Connector: s.Connector, Action: st.Action, Input: in, At: e.cfg.Now(), By: r.By}
	if r.Thing != nil {
		m.Thing = rowName(r.Thing.Real, r.ThingIDPath)
	}
	var kept HeldMessage
	if err := e.cfg.Store.editNote(heldDir, m.ID, &kept, func() { kept = m }); err != nil {
		return "", whyNot(i18n.F("Not done: this computer could not keep the message (%s).", i18n.V(err.Error())))
	}
	e.recordHeld(m, r.info(it.ID, r.By), activity.ApprovalRequested)
	return m.ID, nil
}

// recordHeld writes in the activity record what became of a held message: names only.
func (e *Engine) recordHeld(m HeldMessage, info callInfo, what string) {
	if e.cfg.Activity == nil {
		return
	}
	entry := activityEntry(e.cfg.Now(), info.by.tool(), m.Conn, m.Action, true, true, info)
	entry.Approval, entry.ApprovalID = what, m.ID
	e.cfg.Activity(entry)
}

func (s *Store) heldIDs() []string {
	entries, _ := os.ReadDir(filepath.Join(s.State, Dir, heldDir))
	var out []string
	for _, x := range entries {
		if heldID.MatchString(x.Name()) {
			out = append(out, x.Name())
		}
	}
	return out
}

// lockHeld takes the message in hand, so that nobody else sends or drops it. It is ErrBusy when
// somebody has it.
func (s *Store) lockHeld(id string) (func(), error) {
	return tryLock(s.notePath(heldDir, id+".lock"), 0)
}

func (s *Store) held(id string) (HeldMessage, error) {
	var m HeldMessage
	if !heldID.MatchString(id) {
		return m, fmt.Errorf("message %q: %w", id, ErrNotFound)
	}
	if err := s.readNote(heldDir, id, &m); err != nil {
		return m, err
	}
	if m.ID == "" {
		return m, fmt.Errorf("message %q: %w", id, ErrNotFound)
	}
	return m, nil
}

// dropHeld removes the message. Whoever calls it has it in hand.
func (s *Store) dropHeld(id string) error {
	err := os.Remove(s.notePath(heldDir, id))
	_ = os.Remove(s.notePath(heldDir, id+".lock"))
	return err
}

// Held are the messages that wait for a person's OK, the oldest first.
func (e *Engine) Held() ([]HeldMessage, error) {
	if e.cfg.Store == nil {
		return nil, nil
	}
	var out []HeldMessage
	for _, id := range e.cfg.Store.heldIDs() {
		m, err := e.cfg.Store.held(id)
		if errors.Is(err, ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			continue // it was sent just now
		}
		if err != nil {
			return nil, err
		}
		if m.State == HeldSending {
			unlock, err := e.cfg.Store.lockHeld(id)
			if err == nil {
				// Nobody is sending it any more.
				sent := e.settleHeld(&m)
				unlock()
				if sent {
					continue
				}
			}
		}
		out = append(out, m)
	}
	slices.SortStableFunc(out, func(a, b HeldMessage) int { return a.At.Compare(b.At) })
	return out, nil
}

// settleHeld works out what became of a message whose sending was cut off, from the run that sent it, and
// reports whether it was sent. Whoever calls it has the message in hand.
func (e *Engine) settleHeld(m *HeldMessage) (sent bool) {
	if m.State != HeldSending {
		return false
	}
	state, why := HeldUnclear, note(i18n.F("It is not clear whether this was sent: check it in %s.", i18n.V(m.Conn)))
	if r, err := e.Get(m.Sending); m.Sending != "" && err == nil {
		switch {
		case r.State == RunRunning && e.heldElsewhere(r.ID):
			return false
		case r.State == RunDone || r.State == RunScheduled || r.State == RunWaiting:
			_ = e.cfg.Store.dropHeld(m.ID)
			return true
		case r.State == RunFailed:
			state, why = HeldWaiting, heldWhy(r)
		}
	}
	_ = e.markHeld(m, state, "", why)
	return false
}

func (e *Engine) markHeld(m *HeldMessage, state, run string, why *i18n.Msg) error {
	m.State, m.Sending, m.Why = state, run, why
	var kept HeldMessage
	return e.cfg.Store.editNote(heldDir, m.ID, &kept, func() { kept = *m })
}

// heldWhy is why the run did not send its message.
func heldWhy(r *Run) *i18n.Msg {
	if why, text := failure(r); why != nil {
		return why
	} else if text != "" {
		return note(i18n.V(text))
	}
	return note(i18n.F("It could not be sent."))
}

// SendHeld sends the message that waits, as a task that runs its action, so all that holds for such a task
// holds for it. again sends one that may have been sent already. An error that is a *HeldError leaves
// the message waiting.
func (e *Engine) SendHeld(ctx context.Context, id string, by By, again bool) (*Run, error) {
	if e.cfg.Store == nil {
		return nil, fmt.Errorf("message %q: %w", id, ErrNotFound)
	}
	if _, err := e.cfg.Store.held(id); err != nil {
		return nil, err
	}
	unlock, err := e.cfg.Store.lockHeld(id)
	if err != nil {
		return nil, err
	}
	defer unlock()
	m, err := e.cfg.Store.held(id)
	if err != nil {
		return nil, err
	}
	if e.settleHeld(&m) {
		return nil, fmt.Errorf("message %q: %w", id, ErrNotFound)
	}
	switch {
	case m.State == HeldSending:
		return nil, ErrBusy
	case m.State == HeldUnclear && !again:
		return nil, ErrUnclear
	}
	p, err := e.planCall(ctx, m.Conn, m.Connector, m.Action, m.Input, by)
	if err != nil {
		_ = e.markHeld(&m, m.State, "", why(err))
		return nil, err
	}
	was := m.State
	// Marked before it is sent: after a crash nobody can tell whether it went.
	if err := e.markHeld(&m, HeldSending, "", nil); err != nil {
		return nil, err
	}
	for _, st := range p.Systems[0].Steps {
		for _, it := range st.Items {
			it.Input = m.Input // what the person saw, as it is
		}
	}
	r, err := e.Start(context.WithoutCancel(ctx), p.ID, by, time.Time{})
	if err != nil {
		_ = e.markHeld(&m, was, "", why(err))
		return nil, err
	}
	_ = e.markHeld(&m, HeldSending, r.ID, nil)
	wait, stop := context.WithTimeout(context.WithoutCancel(ctx), heldSend)
	defer stop()
	if done, err := e.Wait(wait, r.ID); err == nil {
		r = done
	}
	if !e.settleHeld(&m) && m.Why != nil {
		return r, &HeldError{*m.Why}
	}
	return r, nil
}

// HeldError is why a held message could not be sent.
type HeldError struct{ Msg i18n.Msg }

func (e *HeldError) Error() string { return e.Msg.English() }

// SendAllHeld sends the messages with the ids one after another, or without ids all that wait. One that may
// have been sent already is left. done, when set, is told of each.
func (e *Engine) SendAllHeld(ctx context.Context, ids []string, by By, done func(HeldMessage, error)) (sent int, err error) {
	all, err := e.Held()
	if err != nil {
		return 0, err
	}
	for _, m := range all {
		if len(ids) > 0 && !slices.Contains(ids, m.ID) || m.State != HeldWaiting {
			continue
		}
		if e.stopping() || ctx.Err() != nil {
			return sent, ctx.Err()
		}
		_, err := e.SendHeld(ctx, m.ID, by, false)
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrBusy) {
			continue // somebody else has just sent it, or is sending it
		}
		if err == nil {
			sent++
		}
		if done != nil {
			done(m, err)
		}
	}
	return sent, nil
}

// DropHeld takes a message out without sending it.
func (e *Engine) DropHeld(id string, by By) error {
	return e.endHeld(id, by, activity.ApprovalRejected)
}

func (e *Engine) endHeld(id string, by By, what string) error {
	if e.cfg.Store == nil {
		return fmt.Errorf("message %q: %w", id, ErrNotFound)
	}
	if _, err := e.cfg.Store.held(id); err != nil {
		return err
	}
	unlock, err := e.cfg.Store.lockHeld(id)
	if err != nil {
		return err
	}
	defer unlock()
	m, err := e.cfg.Store.held(id)
	if err != nil {
		return err
	}
	if e.settleHeld(&m) {
		return fmt.Errorf("message %q: %w", id, ErrNotFound)
	}
	if m.State == HeldSending {
		return ErrBusy
	}
	if err := e.cfg.Store.dropHeld(id); err != nil {
		return err
	}
	e.recordHeld(m, callInfo{task: m.Task, run: m.Run, by: by}, what)
	return nil
}

// dropOldHeld takes out the messages nobody sent in time.
func (e *Engine) dropOldHeld(now time.Time) {
	for _, id := range e.cfg.Store.heldIDs() {
		i, err := os.Stat(e.cfg.Store.notePath(heldDir, id))
		if err != nil {
			continue
		}
		if m, err := e.cfg.Store.held(id); err == nil && now.Sub(m.At) > HeldFor {
			if err := e.endHeld(id, m.By, activity.ApprovalExpired); err != nil && !errors.Is(err, ErrBusy) {
				e.cfg.Log.Warn("a message that waited too long could not be taken out", "err", err)
			}
		} else if err != nil && now.Sub(i.ModTime()) > HeldFor {
			_ = e.cfg.Store.dropHeld(id) // nobody can read it
		}
	}
}

// planCall is the plan of the task that runs one action with the input as it is.
func (e *Engine) planCall(ctx context.Context, conn, connector, action string, input map[string]any, by By) (*Plan, error) {
	d, err := e.Def(ctx, PrefixAction+conn+":"+action)
	if err != nil || len(d.Parts) != 1 || connector != "" && d.Parts[0].Conn.Connector != connector {
		if err != nil && !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		return nil, &ProblemError{i18n.F("%s is no longer set up on this computer.", i18n.V(conn))}
	}
	d.Inputs = slices.Clone(d.Inputs)
	for i := range d.Inputs {
		d.Inputs[i].Plain = true // a text that reads as JSON is still a text
	}
	p, err := e.planDef(ctx, d, Request{Inputs: input, By: by}, nil)
	if err != nil {
		return nil, err
	}
	if stopped := p.Stopped(); len(stopped) > 0 {
		return nil, &ProblemError{stopped[0]}
	}
	return p, nil
}

// HeldOf counts the messages the run left for a person's OK.
func (r *Run) HeldOf() int {
	n := 0
	if r.Plan == nil {
		return 0
	}
	for _, s := range r.Plan.Systems {
		if s.Things != nil {
			n += s.Things.Held
		}
		for _, st := range s.Steps {
			for _, it := range st.Items {
				if it.Held != "" {
					n++
				}
			}
		}
	}
	return n
}

// HeldMsg says how many messages wait for a person's OK.
func HeldMsg(n int) i18n.Msg {
	return i18n.P(n, "%d message waits for your OK.", "%d messages wait for your OK.")
}
