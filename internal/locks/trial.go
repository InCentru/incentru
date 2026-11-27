// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package locks

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// TrialFile holds the locks the user is trying, in the state directory. A trial never changes
// what is enforced: nothing that runs AI calls reads this file. The Client and `incentru locks`
// replay the activity log against it to show what the locks would have refused.
const TrialFile = "lock-trial.json"

// Trial is a set of locks being tried from Since on.
type Trial struct {
	Locks Locks     `json:"locks"`
	Since time.Time `json:"since"`
}

// LoadTrial reads the running trial; nil when there is none.
func LoadTrial(stateDir string) (*Trial, error) {
	raw, err := os.ReadFile(filepath.Join(stateDir, TrialFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var t struct {
		Locks json.RawMessage `json:"locks"`
		Since time.Time       `json:"since"`
	}
	if err := json.Unmarshal(raw, &t); err != nil {
		return nil, fmt.Errorf("the locks being tried are not valid: %w", err)
	}
	l, err := Parse(t.Locks)
	if err == nil {
		err = l.ForUser()
	}
	if err != nil {
		return nil, fmt.Errorf("the locks being tried: %w", err)
	}
	return &Trial{Locks: l, Since: t.Since}, nil
}

// SaveTrial starts trying t.Locks from t.Since on, in place of any trial before.
func SaveTrial(stateDir string, t Trial) error {
	if err := t.Locks.ForUser(); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(stateDir, TrialFile)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// DropTrial stops the running trial, if any.
func DropTrial(stateDir string) error {
	if err := os.Remove(filepath.Join(stateDir, TrialFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
