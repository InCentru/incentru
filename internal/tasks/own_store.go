// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/fileutil"
)

// FilesDir is the folder, in the state folder and next to the locks file, of the own tasks
// written as files. Those made in the app are in Dir, each in a file of its own.
const FilesDir = "tasks.d"

var (
	// ErrFromFile is the error of a change to a task written as a file.
	ErrFromFile = errors.New("the task is written in a file: change the file")
	ownID       = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
)

// ValidOwnID says id may name an own task.
func ValidOwnID(id string) bool { return ownID.MatchString(id) }

// OwnStore keeps the tasks people make themselves.
type OwnStore struct {
	// Dir is where those made in the app are kept.
	Dir string
	// Files are the folders of those written as files, which incentru never changes. A task in
	// an earlier folder wins.
	Files []string
}

// NewOwnStore is the store of the state directory state, with the folders of tasks written as
// files.
func NewOwnStore(state string, files []string) *OwnStore {
	return &OwnStore{Dir: filepath.Join(state, Dir), Files: files}
}

// OwnFile is an own task as it is kept.
type OwnFile struct {
	Task contract.OwnTask
	// Path is the file a task written as a file is in, and "" for one made in the app.
	Path string
	// Problem says why the file cannot be read as a task, when it cannot.
	Problem string
}

// List is every own task: those made in the app, then those written as files.
func (s *OwnStore) List() []OwnFile {
	if s == nil {
		return nil
	}
	var out []OwnFile
	seen := map[string]bool{}
	for i, dir := range append([]string{s.Dir}, s.Files...) {
		names, _ := filepath.Glob(filepath.Join(dir, "*.json"))
		slices.Sort(names)
		for _, name := range names {
			id := strings.TrimSuffix(filepath.Base(name), ".json")
			if seen[id] {
				continue
			}
			seen[id] = true
			f := readOwn(name, id)
			if i > 0 {
				f.Path = name
			}
			out = append(out, f)
		}
	}
	return out
}

func readOwn(path, id string) OwnFile {
	f := OwnFile{Task: contract.OwnTask{ID: id, Name: id}}
	if !ValidOwnID(id) {
		f.Problem = "the file's name is not a task id: lower-case letters, digits, - and _"
		return f
	}
	t, err := ReadOwnFile(path)
	if err != nil {
		f.Problem = err.Error()
		return f
	}
	t.ID = id
	f.Task = t
	return f
}

// ReadOwnFile reads the own task in the file at path.
func ReadOwnFile(path string) (contract.OwnTask, error) {
	h, err := os.Open(path)
	if err != nil {
		return contract.OwnTask{}, err
	}
	defer h.Close()
	b, err := io.ReadAll(io.LimitReader(h, contract.MaxOwnTask+1))
	if err != nil {
		return contract.OwnTask{}, err
	}
	return contract.ParseOwnTask(b)
}

// Get is the own task with the id.
func (s *OwnStore) Get(id string) (OwnFile, error) {
	for _, f := range s.List() {
		if f.Task.ID == id {
			return f, nil
		}
	}
	return OwnFile{}, fmt.Errorf("task %q: %w", PrefixOwn+id, ErrNotFound)
}

// Save keeps a task made in the app, new or changed. A task without an id gets one from its
// name.
func (s *OwnStore) Save(t contract.OwnTask) (contract.OwnTask, error) {
	if t.ID == "" {
		t.ID = ownIDFrom(t.Name)
	}
	if !ValidOwnID(t.ID) {
		return t, fmt.Errorf("the id %q is not lower-case letters, digits, - and _", t.ID)
	}
	if err := contract.CheckOwnTask(t); err != nil {
		return t, err
	}
	if s.written(t.ID) {
		return t, ErrFromFile
	}
	raw, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return t, err
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return t, err
	}
	return t, fileutil.WriteAtomic(s.Dir, t.ID+".json", append(raw, '\n'), 0o600)
}

// Delete removes a task made in the app.
func (s *OwnStore) Delete(id string) error {
	if !ValidOwnID(id) {
		return fmt.Errorf("task %q: %w", PrefixOwn+id, ErrNotFound)
	}
	err := os.Remove(filepath.Join(s.Dir, id+".json"))
	if errors.Is(err, os.ErrNotExist) {
		if s.written(id) {
			return ErrFromFile
		}
		return fmt.Errorf("task %q: %w", PrefixOwn+id, ErrNotFound)
	}
	return err
}

// written says the task is written as a file, and none made in the app has its id.
func (s *OwnStore) written(id string) bool {
	f, err := s.Get(id)
	return err == nil && f.Path != ""
}

// ownIDFrom makes a new task's id from its name.
func ownIDFrom(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	id := b.String()
	id = strings.Trim(id[:min(len(id), 40)], "-")
	if id == "" {
		id = "task"
	}
	var x [3]byte
	_, _ = rand.Read(x[:])
	return id + "-" + hex.EncodeToString(x[:])
}
