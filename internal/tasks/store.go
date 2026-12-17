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

	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/secrets"
)

// Dir is the tasks' directory in the state directory; runs are in its runs directory.
const Dir = "tasks"

// ErrBusy is returned by Store.Lock while another process starts due runs.
var ErrBusy = errors.New("another incentru is starting the due runs")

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

var runID = regexp.MustCompile(`^[a-f0-9]{16}$`)

func sealName(id string) string { return "incentru-task-run:" + id }

// Save writes the run, without its passwords.
func (s *Store) Save(r *Run) error {
	if !runID.MatchString(r.ID) {
		return fmt.Errorf("bad run id %q", r.ID)
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if values := r.passwords(); len(values) > 0 {
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			return err
		}
		if raw, err = json.Marshal(redact(v, values)); err != nil {
			return err
		}
	}
	ref, err := s.Env.Put(sealName(r.ID), string(raw))
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.dir(), 0o700); err != nil {
		return err
	}
	return fileutil.WriteAtomic(s.dir(), r.ID, []byte(ref), 0o600)
}

// Load reads a run.
func (s *Store) Load(id string) (*Run, error) {
	if !runID.MatchString(id) {
		return nil, fmt.Errorf("run %q: %w", id, ErrNotFound)
	}
	b, err := os.ReadFile(filepath.Join(s.dir(), id))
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

// List reads every run; a run that cannot be read is left out.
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
	err := os.Remove(filepath.Join(s.dir(), id))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Lock takes the lock for starting due runs without waiting, or returns ErrBusy.
func (s *Store) Lock() (func(), error) {
	if err := os.MkdirAll(filepath.Join(s.State, Dir), 0o700); err != nil {
		return nil, err
	}
	unlock, err := fileutil.TryLock(filepath.Join(s.State, Dir, "due.lock"))
	if errors.Is(err, fileutil.ErrLocked) {
		return nil, ErrBusy
	}
	return unlock, err
}
