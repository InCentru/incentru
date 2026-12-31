// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/secrets"
)

// PrefixWritten starts the id of a task an AI tool wrote, until the person saves it as their own.
const PrefixWritten = "written:"

// WrittenMsg is what a task an AI tool wrote is called in approvals, runs and notifications.
func WrittenMsg() i18n.Msg { return i18n.F("A job from your AI tool") }

// WrittenTitle is WrittenMsg in English.
var WrittenTitle = WrittenMsg().English()

// Limits on the tasks AI tools write.
const (
	WrittenFor = 30 * 24 * time.Hour
	MaxWritten = 100
)

// Written is a task an AI tool wrote. It has the real values, which the AI tool may not know.
type Written struct {
	// ID is random: it says nothing of what the task holds.
	ID   string           `json:"id"`
	Task contract.OwnTask `json:"task"`
	// AITool and Session are who wrote it, and Time when it was last sent.
	AITool  string    `json:"ai_tool,omitempty"`
	Session string    `json:"session,omitempty"`
	Time    time.Time `json:"time"`
	// Sent tells the same task sent again in the session, by what the AI tool sent and not by the
	// values it stands for.
	Sent string `json:"sent,omitempty"`
	// Results are the fields the AI tool gets of what each step gave, by the step's key.
	Results map[string][]string `json:"results,omitempty"`
	// OnlyUser says a condition compares with a value the AI tool knows only by a placeholder.
	OnlyUser bool `json:"only_user,omitempty"`
	// Filled is how many placeholders of the AI tool the task holds the real values of.
	Filled int `json:"filled,omitempty"`
	// SavedAs is the id of the own task it was saved as. Dismissed says the person does not want
	// it in their list.
	SavedAs   string `json:"saved_as,omitempty"`
	Dismissed bool   `json:"dismissed,omitempty"`
	// For is the id of the copy of a person's task that this is a changed version of.
	For string `json:"for,omitempty"`
	// Days are the days it was run on, and Runs how often.
	Days []string `json:"days,omitempty"`
	Runs int      `json:"runs,omitempty"`
}

// WrittenStore keeps the tasks AI tools write, each in its own file, sealed under the local key.
type WrittenStore struct {
	State string
	Env   *secrets.Envelope
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// NoValues, when set and true, says no value behind a placeholder is kept here: a task that
	// holds one is not found, and Sweep and Save delete it.
	NoValues func() bool

	mu sync.Mutex
}

// NewWrittenStore returns the store of the state directory state.
func NewWrittenStore(state string, env *secrets.Envelope) *WrittenStore {
	return &WrittenStore{State: state, Env: env}
}

func (s *WrittenStore) dir() string { return filepath.Join(s.State, Dir, "written") }

func (s *WrittenStore) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func writtenSeal(id string) string { return "incentru-written-task:" + id }

// Save keeps the task, new or changed, and removes those that are too old or too many. A new one
// gets its id.
func (s *WrittenStore) Save(w Written) (Written, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.save(w)
}

func (s *WrittenStore) save(w Written) (Written, error) {
	added := w.ID == ""
	if added {
		w.ID = newID()
	}
	if !runID.MatchString(w.ID) {
		return w, fmt.Errorf("bad id %q", w.ID)
	}
	w.Task.ID = ""
	raw, err := json.Marshal(w)
	if err != nil {
		return w, err
	}
	ref, err := s.Env.Put(writtenSeal(w.ID), string(raw))
	if err != nil {
		return w, err
	}
	if err := os.MkdirAll(s.dir(), 0o700); err != nil {
		return w, err
	}
	if err := fileutil.WriteAtomic(s.dir(), w.ID, []byte(ref), 0o600); err != nil {
		return w, err
	}
	if added {
		s.sweep(w.ID)
	}
	return w, nil
}

// Sweep deletes the tasks that are no longer kept.
func (s *WrittenStore) Sweep() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweep("")
}

func (s *WrittenStore) sweep(but string) {
	for i, x := range s.all() {
		if x.ID != but && (i >= MaxWritten || s.gone(x)) {
			_ = os.Remove(filepath.Join(s.dir(), x.ID))
		}
	}
}

// gone says the task is no longer kept: it is too old, or holds a value that may not be.
func (s *WrittenStore) gone(w Written) bool {
	return s.now().Sub(w.Time) > WrittenFor || w.Filled > 0 && s.NoValues != nil && s.NoValues()
}

// Get is the task with the id, without its prefix.
func (s *WrittenStore) Get(id string) (Written, error) {
	w, err := s.read(id)
	if err == nil && s.gone(w) {
		err = fmt.Errorf("task %q: %w", PrefixWritten+id, ErrNotFound)
	}
	return w, err
}

func (s *WrittenStore) read(id string) (Written, error) {
	var w Written
	gone := fmt.Errorf("task %q: %w", PrefixWritten+id, ErrNotFound)
	if !runID.MatchString(id) {
		return w, gone
	}
	b, err := os.ReadFile(filepath.Join(s.dir(), id))
	if errors.Is(err, os.ErrNotExist) {
		return w, gone
	}
	if err != nil {
		return w, err
	}
	name, plain, err := s.Env.Get(strings.TrimSpace(string(b)))
	if err != nil {
		return w, err
	}
	if name != writtenSeal(id) {
		return w, errors.New("the task's file belongs elsewhere")
	}
	return w, json.Unmarshal([]byte(plain), &w)
}

// List is every task still kept, the last sent first.
func (s *WrittenStore) List() []Written {
	if s == nil {
		return nil
	}
	return slices.DeleteFunc(s.all(), s.gone)
}

func (s *WrittenStore) all() []Written {
	entries, _ := os.ReadDir(s.dir())
	var out []Written
	for _, e := range entries {
		if w, err := s.read(e.Name()); err == nil {
			out = append(out, w)
		}
	}
	slices.SortFunc(out, func(a, b Written) int { return b.Time.Compare(a.Time) })
	return out
}

// Change changes the task with the id.
func (s *WrittenStore) Change(id string, f func(*Written)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, err := s.Get(id)
	if err != nil {
		return err
	}
	f(&w)
	_, err = s.save(w)
	return err
}

// Written is where the tasks AI tools write are kept, or nil.
func (e *Engine) Written() *WrittenStore { return e.cfg.Written }

// SaveWritten saves the task an AI tool wrote as one of the person's own, as it is or as they
// changed it, and returns it. A task with the id of a saved one takes its place; without an id it
// gets a new one.
func (e *Engine) SaveWritten(id string, t contract.OwnTask, seen *string) (contract.OwnTask, error) {
	who := ""
	if w, err := e.cfg.Written.Get(id); err == nil {
		who = w.AITool
	}
	saved, err := e.SaveOwn(t, who, seen)
	if err != nil {
		return saved, err
	}
	return saved, e.cfg.Written.Change(id, func(w *Written) { w.SavedAs = saved.ID })
}
