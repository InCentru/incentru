// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package identity

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"

	"github.com/InCentru/incentru/internal/fileutil"
)

const (
	fileName    = "identity.json"
	fileVersion = 1
)

// ErrNone means the directory holds no identity.
var ErrNone = errors.New("no identity")

// Store keeps a State in one file. Every Save replaces the file in a single step, so a crash or
// power loss leaves either the old state or the new one, never a mixture.
type Store struct {
	dir string
}

type file struct {
	Version int `json:"version"`
	State
}

// Open returns the store in dir, creating the directory if needed. The directory holds private
// keys: it is created for the owner only, and an existing one that others can enter is refused.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(dir)
		if err != nil {
			return nil, err
		}
		if info.Mode().Perm()&0o077 != 0 {
			return nil, fmt.Errorf("%s is accessible to other users (mode %04o): it holds the "+
				"node's private keys and must be owner-only (chmod 700)", dir, info.Mode().Perm())
		}
	}
	return &Store{dir: dir}, nil
}

// Path returns the file the state is kept in.
func (s *Store) Path() string { return filepath.Join(s.dir, fileName) }

// Load reads the state. It returns ErrNone if nothing has been saved.
func (s *Store) Load() (State, error) {
	raw, err := os.ReadFile(s.Path())
	if errors.Is(err, fs.ErrNotExist) {
		return State{}, ErrNone
	}
	if err != nil {
		return State{}, err
	}
	var f file
	if err := json.Unmarshal(raw, &f); err != nil {
		return State{}, fmt.Errorf("%s cannot be read: %w", s.Path(), err)
	}
	if f.Version != fileVersion {
		return State{}, fmt.Errorf("%s was written by another incentru version (format %d, this "+
			"version reads format %d)", s.Path(), f.Version, fileVersion)
	}
	return f.State, nil
}

// Save writes the state so that it survives a crash (fileutil.WriteAtomic).
func (s *Store) Save(state State) error {
	raw, err := json.MarshalIndent(file{Version: fileVersion, State: state}, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(s.dir, fileName, append(raw, '\n'), 0o600)
}

// Wipe deletes the identity. Nothing is left that could authenticate as this agent.
func (s *Store) Wipe() error {
	if err := os.Remove(s.Path()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return fileutil.SyncDir(s.dir)
}
