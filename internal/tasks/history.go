// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/fileutil"
)

// Counts are how much a run of a task was to change.
type Counts struct {
	At time.Time `json:"at"`
	// Tool or Routine is what started it.
	Tool    string `json:"tool,omitempty"`
	Routine string `json:"routine,omitempty"`
	Kinds   Kinds  `json:"kinds,omitzero"`
	// Read is how many things the longest of its lists had, and Share the largest part of a list
	// that had each kind of change, in percent.
	Read  int   `json:"read,omitempty"`
	Share Kinds `json:"share,omitzero"`
	// Released says it changed more than its rules allowed and a person let it go on, and Picked
	// that a person chose some of the things.
	Released bool `json:"released,omitempty"`
	Picked   bool `json:"picked,omitempty"`
}

const (
	countsDir  = "counts"
	seenDir    = "seen"
	keptCounts = 60
	// notesFor is how long the notes about a task that does not run any more are kept.
	notesFor = 400 * 24 * time.Hour
)

// noteName is the file of the notes about what is named by the parts.
func noteName(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(sum[:])
}

func noteSeal(dir, name string) string { return "incentru-task-" + dir + ":" + name }

func (s *Store) notePath(dir, name string) string { return filepath.Join(s.State, Dir, dir, name) }

// readNote reads notes about a task; there are none is no error.
func (s *Store) readNote(dir, name string, v any) error {
	b, err := os.ReadFile(s.notePath(dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	sealed, plain, err := s.Env.Get(strings.TrimSpace(string(b)))
	if err != nil {
		return err
	}
	if sealed != noteSeal(dir, name) {
		return errors.New("the file belongs elsewhere")
	}
	return json.Unmarshal([]byte(plain), v)
}

// editNote changes the notes that v points to while no other process does.
func (s *Store) editNote(dir, name string, v any, edit func()) error {
	if err := os.MkdirAll(filepath.Join(s.State, Dir, dir), 0o700); err != nil {
		return err
	}
	unlock, err := tryLock(filepath.Join(s.State, Dir, dir+".lock"), 5*time.Second)
	if err != nil {
		return err
	}
	defer unlock()
	if err := s.readNote(dir, name, v); err != nil {
		return err
	}
	edit()
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	ref, err := s.Env.Put(noteSeal(dir, name), string(raw))
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(filepath.Join(s.State, Dir, dir), name, []byte(ref), 0o600)
}

// dropOldNotes removes the notes about tasks that have not run for long.
func (s *Store) dropOldNotes(now time.Time) {
	for _, dir := range []string{countsDir, seenDir, besideNotes} {
		entries, _ := os.ReadDir(filepath.Join(s.State, Dir, dir))
		for _, e := range entries {
			if i, err := e.Info(); err == nil && now.Sub(i.ModTime()) > notesFor {
				_ = os.Remove(s.notePath(dir, e.Name()))
			}
		}
	}
}

// counts are those of the task's last runs, the oldest first.
func (e *Engine) counts(task string) []Counts {
	var out []Counts
	if e.cfg.Store != nil {
		if err := e.cfg.Store.readNote(countsDir, noteName(task), &out); err != nil {
			e.cfg.Log.Warn("the counts of a task's last runs cannot be read", "err", err)
		}
	}
	return out
}

// History is how much the task's last runs were to change, the newest first.
func (e *Engine) History(task string) []Counts {
	all := slices.Clone(e.counts(task))
	slices.Reverse(all)
	return all[:min(len(all), suggestFrom)]
}

// lastCounts are those of the task's last run on all of its list.
func (e *Engine) lastCounts(task string) *Counts {
	all := e.counts(task)
	for i := len(all) - 1; i >= 0; i-- {
		if !all[i].Picked {
			return &all[i]
		}
	}
	return nil
}

// countsOf are the plan's.
func (p *Plan) countsOf() Counts {
	c := Counts{Kinds: p.AllKinds(), Picked: p.req.Pick != nil || p.kept}
	for _, s := range p.Blocks() {
		if s.Off || s.LeftOut != nil {
			continue
		}
		t := s.Things
		c.Picked = c.Picked || t.NotPicked > 0
		c.Read = max(c.Read, t.Read)
		if t.Read < shareFrom {
			continue
		}
		part := func(n int) int { return (n*100 + t.Read - 1) / t.Read }
		c.Share.TurnedOff = max(c.Share.TurnedOff, part(t.Touched.TurnedOff+t.Touched.Unsure))
		c.Share.Removed = max(c.Share.Removed, part(t.Touched.Removed+t.Touched.Unsure))
	}
	return c
}

// Settled keeps the counts of a plan that was started, or that had nothing to change: Start calls
// it, and whoever ends at a plan with nothing to change does.
func (e *Engine) Settled(p *Plan, by By) {
	e.keepSeen(p)
	if e.cfg.Store == nil || p.Report || strings.HasPrefix(p.Task, PrefixWritten) {
		return
	}
	c := p.countsOf()
	c.At, c.Tool, c.Routine, c.Released = e.cfg.Now(), by.tool(), by.Routine, p.Brake != nil && by.Released
	var all []Counts
	if err := e.cfg.Store.editNote(countsDir, noteName(p.Task), &all, func() {
		all = append(all, c)
		all = all[max(0, len(all)-keptCounts):]
	}); err != nil {
		e.cfg.Log.Warn("the counts of a task's run cannot be kept", "err", err)
	}
}

const (
	// shareFrom is from how many things on a share of a list says something.
	shareFrom    = 50
	leastNumber  = 5
	leastPercent = 10
	suggestFrom  = 30
)

// SuggestStop suggests rules for what the task takes away: twice the most of its last runs, or
// without any, of the plan, which can be nil.
func (e *Engine) SuggestStop(ctx context.Context, id string, p *Plan) ([]contract.OwnStop, error) {
	d, err := e.Def(ctx, id)
	if err != nil {
		return nil, err
	}
	all := e.counts(id)
	var runs []Counts
	for _, c := range all[max(0, len(all)-suggestFrom):] {
		if !c.Released && !c.Picked {
			runs = append(runs, c)
		}
	}
	if len(runs) == 0 && p != nil {
		runs = []Counts{p.countsOf()}
	}
	var out []contract.OwnStop
	for _, kind := range d.TakesAway() {
		n, share, long := 0, 0, false
		for _, c := range runs {
			n, share, long = max(n, c.Kinds.of(kind)+c.Kinds.Unsure), max(share, c.Share.of(kind)), long || c.Read >= shareFrom
		}
		n = max(leastNumber, 2*n)
		out = append(out, contract.OwnStop{MoreThan: &n, Of: kind})
		if long {
			share = min(100, max(leastPercent, 2*share))
			out = append(out, contract.OwnStop{MoreThanPercent: &share, Of: kind})
		}
	}
	return out, nil
}
