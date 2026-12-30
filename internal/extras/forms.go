// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package extras

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/fileutil"
)

// FormsDir is the folder, inside the state directory, of what the last run of each added action was
// made of, one file for each: names of fields and kinds of values, and never a value a system gave
// (connector.RunForm). A test of the action is made from it.
const FormsDir = "extras-shapes"

// keptForm is a file of FormsDir.
type keptForm struct {
	// Action is the digest of the action that ran: a changed action needs a new run.
	Action string            `json:"action"`
	Run    connector.RunForm `json:"run"`
}

func digest(raw []byte) string {
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:])
}

func (s Store) formFile(integration, key string) (string, error) {
	if _, err := s.file(integration, key); err != nil {
		return "", err
	}
	return filepath.Join(s.Dir, FormsDir, integration, key+".json"), nil
}

// Form is what a run of the kept action e was made of, or nil when it has not run since it was
// kept or changed.
func (s Store) Form(e *Entry) *connector.RunForm {
	k := s.readForm(e.Integration, e.Key)
	if k == nil || k.Action != digest(e.Raw) {
		return nil
	}
	return &k.Run
}

func (s Store) readForm(integration, key string) *keptForm {
	path, err := s.formFile(integration, key)
	if err != nil {
		return nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var k keptForm
	if json.Unmarshal(raw, &k) != nil {
		return nil
	}
	return &k
}

// saw keeps what a run of the action was made of, unless an earlier run of the same action had
// more to show. A run never fails because this does.
func (s Store) saw(integration, name string, run connector.RunForm) {
	key := strings.TrimPrefix(name, contract.OwnPrefix)
	path, err := s.formFile(integration, key)
	if err != nil {
		return
	}
	e, err := s.read(integration, key)
	if err != nil {
		return
	}
	now := keptForm{Action: digest(e.Raw), Run: run}
	if had := s.readForm(integration, key); had != nil && had.Action == now.Action && size(had.Run) >= size(run) {
		return
	}
	raw, err := json.Marshal(now)
	if err != nil || len(raw) > MaxSize {
		return
	}
	unlock, err := fileutil.Lock(filepath.Join(s.Dir, LockFile))
	if err != nil {
		return
	}
	defer unlock()
	if _, err := s.read(integration, key); err != nil {
		return // removed in the meantime
	}
	if os.MkdirAll(filepath.Dir(path), 0o700) == nil {
		_ = fileutil.WriteAtomic(filepath.Dir(path), filepath.Base(path), raw, 0o600)
	}
}

// size is how many values run shows.
func size(run connector.RunForm) int {
	var of func(f connector.Form) int
	of = func(f connector.Form) int {
		n := 1
		for _, x := range f.Fields {
			n += of(x)
		}
		for _, x := range f.Items {
			n += of(x)
		}
		return n
	}
	n := len(run.Input)
	for _, list := range run.Answers {
		for _, a := range list {
			n += of(a.Body)
		}
	}
	return n
}
