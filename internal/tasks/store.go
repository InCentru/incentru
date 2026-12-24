// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/secrets"
)

// Dir is the tasks' directory in the state directory; runs are in its runs directory.
const Dir = "tasks"

// ErrBusy is returned by Store.Lock and Store.Hold while another process holds the lock.
var ErrBusy = errors.New("another incentru is working on the task runs")

// Store keeps runs on the machine, each in its own file, sealed under the local key. A run's
// passwords are never written.
type Store struct {
	State string
	Env   *secrets.Envelope

	mu sync.Mutex
}

// NewStore returns the store of the state directory state.
func NewStore(state string, env *secrets.Envelope) *Store { return &Store{State: state, Env: env} }

func (s *Store) dir() string { return filepath.Join(s.State, Dir, "runs") }

// dirOf is the folder of a run: the one of its list, when it is a row of one.
func (s *Store) dirOf(list string) string {
	if list != "" {
		return s.listDir(list)
	}
	return s.dir()
}

var runID = regexp.MustCompile(`^[a-f0-9]{16}$`)

func sealName(id string) string { return "incentru-task-run:" + id }

// Save writes the run, without its passwords.
func (s *Store) Save(r *Run) error {
	if !runID.MatchString(r.ID) || r.List != "" && !runID.MatchString(r.List) {
		return fmt.Errorf("bad run id %q", r.ID)
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if values := r.passwords(); len(values) > 0 {
		var c Run
		if err := json.Unmarshal(raw, &c); err != nil {
			return err
		}
		c.Plan.redactValues(values)
		if raw, err = json.Marshal(&c); err != nil {
			return err
		}
	}
	ref, err := s.Env.Put(sealName(r.ID), string(raw))
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.dirOf(r.List), 0o700); err != nil {
		return err
	}
	return fileutil.WriteAtomic(s.dirOf(r.List), r.ID, []byte(ref), 0o600)
}

// Load reads a run that is not a row of a list.
func (s *Store) Load(id string) (*Run, error) { return s.LoadRow("", id) }

// LoadRow reads the run of a row of the list.
func (s *Store) LoadRow(list, id string) (*Run, error) {
	if !runID.MatchString(id) || list != "" && !runID.MatchString(list) {
		return nil, fmt.Errorf("run %q: %w", id, ErrNotFound)
	}
	b, err := os.ReadFile(filepath.Join(s.dirOf(list), id))
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("run %q: %w", id, ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	name, plain, err := s.Env.Get(strings.TrimSpace(string(b)))
	if err != nil {
		return nil, err
	}
	if name != sealName(id) {
		return nil, errors.New("the run file belongs elsewhere")
	}
	var r Run
	if err := json.Unmarshal([]byte(plain), &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// List reads every run that is not a row of a list; a run that cannot be read is left out.
func (s *Store) List() ([]*Run, error) {
	entries, err := os.ReadDir(s.dir())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []*Run
	for _, e := range entries {
		if !runID.MatchString(e.Name()) {
			continue
		}
		if r, err := s.Load(e.Name()); err == nil {
			out = append(out, r)
		}
	}
	return out, nil
}

// Delete removes a run.
func (s *Store) Delete(id string) error {
	if !runID.MatchString(id) {
		return nil
	}
	_ = os.Remove(s.holdPath(id))
	err := os.Remove(filepath.Join(s.dir(), id))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Lock takes the lock for starting due runs, waiting for it at most wait, or returns ErrBusy.
// A run that is scheduled or waits changes only under this lock, so that no two processes
// start it or one cancels it while another starts it.
func (s *Store) Lock(wait time.Duration) (func(), error) {
	if err := os.MkdirAll(filepath.Join(s.State, Dir), 0o700); err != nil {
		return nil, err
	}
	return tryLock(filepath.Join(s.State, Dir, "due.lock"), wait)
}

func (s *Store) holdPath(id string) string { return filepath.Join(s.dir(), id+".lock") }

// Hold takes the lock a process keeps on a run while it runs the run's steps, without waiting,
// or returns ErrBusy. The system releases it when the process ends, so a run whose lock is free
// is not being run by any process.
func (s *Store) Hold(id string) (func(), error) {
	if !runID.MatchString(id) {
		return nil, fmt.Errorf("bad run id %q", id)
	}
	if err := os.MkdirAll(s.dir(), 0o700); err != nil {
		return nil, err
	}
	return tryLock(s.holdPath(id), 0)
}

func tryLock(path string, wait time.Duration) (func(), error) {
	deadline := time.Now().Add(wait)
	for {
		unlock, err := fileutil.TryLock(path)
		if !errors.Is(err, fileutil.ErrLocked) {
			return unlock, err
		}
		if time.Now().After(deadline) {
			return nil, ErrBusy
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (s *Store) listDir(id string) string { return filepath.Join(s.State, Dir, "lists", id) }
