// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/i18n"
)

// A list has a folder of its own, with the list in listFile and the run of each row that started
// in a file of its own, as other runs are.
const listFile = "list"

func listSeal(id string) string { return "incentru-task-list:" + id }

func (s *Store) listsDir() string { return filepath.Join(s.State, Dir, "lists") }

func (s *Store) listDir(id string) string { return filepath.Join(s.listsDir(), id) }

// saveList writes the list, which holds no password (see runRow).
func (s *Store) saveList(l *RowList) error {
	raw, err := json.Marshal(l)
	if err != nil {
		return err
	}
	ref, err := s.Env.Put(listSeal(l.ID), string(raw))
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.listDir(l.ID), 0o700); err != nil {
		return err
	}
	return fileutil.WriteAtomic(s.listDir(l.ID), listFile, []byte(ref), 0o600)
}

func (s *Store) loadList(id string) (*RowList, error) {
	if !runID.MatchString(id) {
		return nil, fmt.Errorf("list %q: %w", id, ErrNotFound)
	}
	b, err := os.ReadFile(filepath.Join(s.listDir(id), listFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("list %q: %w", id, ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	name, plain, err := s.Env.Get(strings.TrimSpace(string(b)))
	if err != nil {
		return nil, err
	}
	if name != listSeal(id) {
		return nil, errors.New("the list file belongs elsewhere")
	}
	var l RowList
	if err := json.Unmarshal([]byte(plain), &l); err != nil {
		return nil, err
	}
	return &l, nil
}

// lists reads every list; one that cannot be read is left out.
func (s *Store) lists() ([]*RowList, error) {
	entries, err := os.ReadDir(s.listsDir())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []*RowList
	for _, en := range entries {
		if l, err := s.loadList(en.Name()); err == nil {
			out = append(out, l)
		}
	}
	return out, nil
}

// holdList is Hold for a list. The lock is next to the list's folder, which can then be deleted.
func (s *Store) holdList(id string) (func(), error) {
	if !runID.MatchString(id) {
		return nil, fmt.Errorf("bad list id %q", id)
	}
	if err := os.MkdirAll(s.listsDir(), 0o700); err != nil {
		return nil, err
	}
	return tryLock(s.listDir(id)+".lock", 0)
}

func (s *Store) deleteList(id string) {
	if runID.MatchString(id) {
		_ = os.RemoveAll(s.listDir(id))
		_ = os.Remove(s.listDir(id) + ".lock")
	}
}

// dueLists marks as stopped the lists whose process ended while it ran or undid them, and removes
// those older than UndoFor.
func (e *Engine) dueLists(now time.Time) error {
	e.lists.mu.Lock()
	e.pruneLists(now)
	e.lists.mu.Unlock()
	all, err := e.cfg.Store.lists()
	if err != nil {
		return err
	}
	for _, l := range all {
		switch {
		case !l.Over():
			e.stopListIfGone(l.ID)
		case now.Sub(l.Finished) > UndoFor:
			e.lists.mu.Lock()
			delete(e.lists.jobs, l.ID)
			e.lists.mu.Unlock()
			e.cfg.Store.deleteList(l.ID)
		}
	}
	return nil
}

func (e *Engine) stopListIfGone(id string) {
	unhold, err := e.cfg.Store.holdList(id)
	if err != nil {
		return
	}
	defer unhold()
	// The process may have saved the list's last state just before it let go.
	l, err := e.cfg.Store.loadList(id)
	if err != nil || l.Over() {
		return
	}
	undoing := l.State == ListUndoing
	for i := range l.Rows {
		switch r := &l.Rows[i]; {
		case r.State == RowReady:
			r.State = RowNotRun
		case r.State == StateRunning:
			// What the row's run saved says how far it got.
			r.State = StateStopped
			r.Why = note(i18n.F("incentru stopped while it worked on this row: check it in the system itself."))
			if run, err := e.cfg.Store.LoadRow(id, r.Run); err == nil {
				switch {
				case !run.Over():
					e.stopped(run)
				case run.Failed():
					r.State = StateFailed
					r.Why, r.Text = failure(run)
				case run.State == RunDone:
					r.State, r.Why = StateDone, nil
				}
				r.Undo = undoOf(run)
			}
		case undoing && (r.Undo == "yes" || r.Undo == "part"):
			// The list is saved less often than the runs of its rows.
			if run, err := e.cfg.Store.LoadRow(id, r.Run); err == nil {
				if r.Undo = undoOf(run); run.State == RunUndone {
					r.State, r.Why, r.Text = StateUndone, nil, ""
				}
			}
		}
	}
	if l.State = ListStopped; undoing && l.Count(RowNotRun, StateStopped) == 0 {
		l.State = ListDone
		if can, _ := l.CanUndo(); can == 0 && l.Count(StateUndone) > 0 {
			l.State = ListUndone
		}
	}
	if l.Finished.IsZero() {
		l.Finished = e.cfg.Now()
	}
	if err := e.cfg.Store.saveList(l); err != nil {
		e.cfg.Log.Warn("a list could not be saved", "list", l.ID, "err", err)
	}
}

// RunsOfRows are the runs of the rows of the task's lists that started since.
func (e *Engine) RunsOfRows(task string, since time.Time) ([]*Run, error) {
	all, err := e.Lists()
	if err != nil {
		return nil, err
	}
	var out []*Run
	for _, l := range all {
		if l.Task != task || l.Created.Before(since) {
			continue
		}
		for _, r := range l.Rows {
			if r.Run == "" {
				continue
			}
			if run, err := e.rowRun(l.ID, r.Run); err == nil {
				out = append(out, run)
			}
		}
	}
	return out, nil
}

// rowRun reads the run of a row.
func (e *Engine) rowRun(list, id string) (*Run, error) {
	if e.cfg.Store == nil {
		return e.Get(id)
	}
	return e.cfg.Store.LoadRow(list, id)
}
