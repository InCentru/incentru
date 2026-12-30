// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package extras keeps the actions a user added to integrations, on this machine: one file for each,
// extras/<integration>/<key>.json, in the format of an action in connector.json. See
// docs/connector-language.md.
package extras

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/fileutil"
)

// Dir is the folder of the added actions inside the state directory, and LockFile the lock of
// everything this package keeps there.
const (
	Dir      = "extras"
	LockFile = "extras.lock"
)

const (
	// MaxSize is the most bytes of one action, and MaxActions the most actions of one integration.
	MaxSize    = 64 << 10
	MaxActions = 100
)

var integrationRE = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

// ErrNone is returned for an action that is not kept.
var ErrNone = errors.New("no such added action")

// Problem is why an added action is left out.
type Problem struct {
	Integration string `json:"integration"`
	// Key is the action's key without contract.OwnPrefix.
	Key string `json:"key"`
	Why string `json:"why"`
}

func (p Problem) Error() string { return p.Integration + "/" + p.Key + ": " + p.Why }

// Entry is one kept action.
type Entry struct {
	Integration string
	// Key is the action's key without contract.OwnPrefix.
	Key    string
	Raw    []byte
	Action *contract.Action
}

// Name is the key the action goes by beside its integration's own.
func (e Entry) Name() string { return contract.OwnPrefix + e.Key }

// Store is the added actions kept in the state directory Dir.
type Store struct{ Dir string }

func (s Store) root() string { return filepath.Join(s.Dir, Dir) }

func (s Store) file(integration, key string) (string, error) {
	if !integrationRE.MatchString(integration) || !connector.OwnKey(key) {
		return "", fmt.Errorf("%q and %q cannot name an integration and an action", integration, key)
	}
	return filepath.Join(s.root(), integration, key+".json"), nil
}

// List returns the actions that can be read, by integration and key, and what is wrong with the
// others.
func (s Store) List() ([]Entry, []Problem) {
	var out []Entry
	var bad []Problem
	for _, f := range s.files() {
		e, err := s.read(f.integration, f.key)
		if err != nil {
			bad = append(bad, Problem{f.integration, f.key, err.Error()})
			continue
		}
		out = append(out, *e)
	}
	return out, bad
}

type file struct {
	integration, key string
	info             fs.FileInfo
}

// files are the files that name an action, in order, at most MaxActions for each integration.
func (s Store) files() []file {
	var out []file
	dirs, _ := os.ReadDir(s.root())
	for _, d := range dirs {
		if !d.IsDir() || !integrationRE.MatchString(d.Name()) {
			continue
		}
		names, _ := os.ReadDir(filepath.Join(s.root(), d.Name()))
		n := 0
		for _, f := range names {
			key, ok := strings.CutSuffix(f.Name(), ".json")
			info, err := f.Info()
			if !ok || err != nil || !connector.OwnKey(key) || n == MaxActions {
				continue
			}
			n++
			out = append(out, file{d.Name(), key, info})
		}
	}
	return out
}

// Get returns one kept action.
func (s Store) Get(integration, key string) (*Entry, error) { return s.read(integration, key) }

func (s Store) read(integration, key string) (*Entry, error) {
	path, err := s.file(integration, key)
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, ErrNone
	case err != nil:
		return nil, err
	case !info.Mode().IsRegular():
		return nil, errors.New("not a plain file")
	case info.Size() > MaxSize:
		return nil, fmt.Errorf("larger than %d KiB", MaxSize>>10)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	a, err := contract.ParseAction(raw)
	if err != nil {
		return nil, err
	}
	return &Entry{Integration: integration, Key: key, Raw: raw, Action: a}, nil
}

// Save keeps raw, an action as it is written in connector.json, in place of one with the same key.
// The caller has checked it with connector.CheckAction.
func (s Store) Save(integration, key string, raw []byte) error {
	path, err := s.file(integration, key)
	if err != nil {
		return err
	}
	if _, err := contract.ParseAction(raw); err != nil {
		return err
	}
	var b bytes.Buffer
	if err := json.Indent(&b, raw, "", "  "); err != nil {
		return err
	}
	b.WriteByte('\n')
	if b.Len() > MaxSize {
		return fmt.Errorf("an added action has at most %d KiB", MaxSize>>10)
	}
	unlock, err := fileutil.Lock(filepath.Join(s.Dir, LockFile))
	if err != nil {
		return err
	}
	defer unlock()
	if _, err := os.Lstat(path); err != nil {
		n := 0
		for _, f := range s.files() {
			if f.integration == integration {
				n++
			}
		}
		if n >= MaxActions {
			return fmt.Errorf("an integration has at most %d added actions", MaxActions)
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return fileutil.WriteAtomic(filepath.Dir(path), filepath.Base(path), b.Bytes(), 0o600)
}

// Remove deletes one kept action.
func (s Store) Remove(integration, key string) error {
	path, err := s.file(integration, key)
	if err != nil {
		return err
	}
	unlock, err := fileutil.Lock(filepath.Join(s.Dir, LockFile))
	if err != nil {
		return err
	}
	defer unlock()
	if err := os.Remove(path); errors.Is(err, fs.ErrNotExist) {
		return ErrNone
	} else if err != nil {
		return err
	}
	_ = os.Remove(filepath.Dir(path)) // only when it is empty
	if form, err := s.formFile(integration, key); err == nil {
		_ = os.Remove(form)
		_ = os.Remove(filepath.Dir(form))
	}
	return nil
}

// Signature changes when a kept action is added, changed or removed.
func (s Store) Signature() string {
	var b strings.Builder
	for _, f := range s.files() {
		fmt.Fprintf(&b, "%s/%s %d %d\n", f.integration, f.key, f.info.Size(), f.info.ModTime().UnixNano())
	}
	return b.String()
}

// applied is what Apply worked out for the files of one signature and the modules they stand beside.
type applied struct {
	signature string
	modules   map[string]*contract.Module
	good      map[string]map[string]*contract.Action
	bad       []Problem
}

// lastApplied holds, by state directory, what was last applied there: a registry is built in nearly
// every operation.
var lastApplied sync.Map

// Apply returns reg with the actions kept in the state directory dir. An action that does not read
// or pass connector.CheckAction is left out and reported, and the rest works without it. One whose
// undo names an action that is gone stays, and cannot be undone.
func Apply(reg *connector.Registry, dir string) (*connector.Registry, []Problem) {
	s := Store{Dir: dir}
	sig := s.Signature()
	if sig == "" {
		return reg, nil
	}
	var a *applied
	if v, ok := lastApplied.Load(dir); ok && v.(*applied).current(sig, reg) {
		a = v.(*applied)
	} else {
		a = s.check(reg, sig)
		lastApplied.Store(dir, a)
	}
	out, errs := reg.WithActions(a.good, s.saw)
	bad := slices.Clone(a.bad)
	for _, err := range errs {
		bad = append(bad, Problem{Why: err.Error()})
	}
	return out, bad
}

func (a *applied) current(sig string, reg *connector.Registry) bool {
	if a.signature != sig {
		return false
	}
	for key, m := range a.modules {
		if moduleOf(reg, key) != m {
			return false
		}
	}
	return true
}

func moduleOf(reg *connector.Registry, key string) *contract.Module {
	c, ok := reg.Get(key)
	if !ok {
		return nil
	}
	if m := connector.ModuleOf(c); m != nil {
		return m.Official()
	}
	return nil
}

func (s Store) check(reg *connector.Registry, sig string) *applied {
	entries, bad := s.List()
	a := &applied{signature: sig, modules: map[string]*contract.Module{}, good: map[string]map[string]*contract.Action{}, bad: bad}
	for _, e := range entries {
		m := moduleOf(reg, e.Integration)
		a.modules[e.Integration] = m
		c, ok := reg.Get(e.Integration)
		switch {
		case !ok || m == nil:
			a.bad = append(a.bad, Problem{e.Integration, e.Key, "the integration is not on this computer"})
			continue
		case !connector.Extendable(c):
			a.bad = append(a.bad, Problem{e.Integration, e.Key, "no actions can be added to this integration"})
			continue
		}
		if a.good[e.Integration] == nil {
			a.good[e.Integration] = map[string]*contract.Action{}
		}
		a.good[e.Integration][e.Name()] = e.Action
	}
	for integration, actions := range a.good {
		m := a.modules[integration]
		// An action left out can be the one another names, so go on until nothing changes.
		for changed := true; changed; {
			changed = false
			for _, e := range entries {
				act := actions[e.Name()]
				if e.Integration != integration || act == nil {
					continue
				}
				if u := act.Undo.Action; u != "" && m.Actions[u] == nil && actions[u] == nil {
					c := *act
					c.Undo = contract.Undo{Never: true}
					actions[e.Name()], act, changed = &c, &c, true
				}
				if p := act.Preview; p != nil && p.Read != "" && m.Actions[p.Read] == nil && actions[p.Read] == nil {
					c := *act
					c.Preview = nil
					actions[e.Name()], act, changed = &c, &c, true
				}
				if why := failure(connector.CheckAction(m, e.Key, act, actions)); why != "" {
					delete(actions, e.Name())
					a.bad = append(a.bad, Problem{integration, e.Key, why})
					changed = true
				}
			}
		}
	}
	return a
}

// failure is the first error of problems.
func failure(problems []connector.Problem) string {
	for _, p := range problems {
		if p.Severity == "error" {
			return p.String()
		}
	}
	return ""
}

// failures are all the errors of problems.
func failures(problems []connector.Problem) string {
	var out []string
	for _, p := range problems {
		if p.Severity == "error" {
			out = append(out, p.String())
		}
	}
	return strings.Join(out, "; ")
}

// now is replaced by tests.
var now = func() time.Time { return time.Now().UTC() }
