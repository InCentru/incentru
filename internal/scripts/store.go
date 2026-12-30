// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package scripts

import (
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/tasks"
)

// Store shares the local key and privacy rules of the jobs written from scripts.
type Store struct{ *tasks.WrittenStore }

var idPattern = regexp.MustCompile(`^[A-Z2-7]{26}$`)

func (s Store) dir() string { return filepath.Join(s.State, "scripts") }

func (s Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s Store) strip(x Script) Script {
	x.Marks = slices.Clone(x.Marks)
	x.Systems = slices.Clone(x.Systems)
	if s.NoValues != nil && s.NoValues() {
		x.Ask = true
	}
	if x.Ask {
		x.Original = nil
	}
	for i, m := range x.Marks {
		if x.Ask || m.SignIn || m.Kind == "password" || m.Kind == "key" {
			x.Marks[i].Value = ""
		}
	}
	for i := range x.Systems {
		x.Systems[i].Choices = nil
		x.Systems[i].Suggest = ""
	}
	return x
}

func (s Store) Save(p Preview) (Script, error) {
	x := s.strip(p.Script)
	x.ID = rand.Text()
	x.Time = s.now()
	if err := s.write(x); err != nil {
		return Script{}, err
	}
	s.List()
	return x, nil
}

func (s Store) write(x Script) error {
	raw, err := json.Marshal(x)
	if err != nil {
		return err
	}
	ref, err := s.Env.Put("incentru-script:"+x.ID, string(raw))
	if err != nil {
		return err
	}
	if err = os.MkdirAll(s.dir(), 0700); err != nil {
		return err
	}
	return fileutil.WriteAtomic(s.dir(), x.ID, []byte(ref), 0600)
}

func (s Store) Delete(id string) error {
	if !idPattern.MatchString(id) {
		return os.ErrNotExist
	}
	return os.Remove(filepath.Join(s.dir(), id))
}

func (s Store) read(id string) (Script, error) {
	var x Script
	if !idPattern.MatchString(id) {
		return x, os.ErrNotExist
	}
	raw, err := os.ReadFile(filepath.Join(s.dir(), id))
	if err != nil {
		return x, err
	}
	name, plain, err := s.Env.Get(string(raw))
	if err != nil || name != "incentru-script:"+id || json.Unmarshal([]byte(plain), &x) != nil || x.ID != id {
		return Script{}, os.ErrNotExist
	}
	clean := s.strip(x)
	// Once a lock forbids keeping values, a later unlock must not restore them.
	if clean.Ask && !x.Ask {
		if err := s.write(clean); err != nil {
			return Script{}, err
		}
	}
	return clean, nil
}

// List also sweeps unused copies. A saved task keeps its source available.
func (s Store) List() []Script {
	if s.WrittenStore == nil {
		return nil
	}
	files, _ := os.ReadDir(s.dir())
	if len(files) == 0 {
		return nil
	}
	keep := map[string]bool{}
	for _, f := range tasks.NewOwnStore(s.State, nil).List() {
		if x := f.Task.Script; x != nil {
			keep[x.ID] = true
		}
	}
	var all []Script
	for _, f := range files {
		if x, err := s.read(f.Name()); err == nil {
			all = append(all, x)
		}
	}
	slices.SortFunc(all, func(a, b Script) int { return b.Time.Compare(a.Time) })
	n := 0
	return slices.DeleteFunc(all, func(x Script) bool {
		if keep[x.ID] {
			return false
		}
		n++
		if n > 50 || s.now().Sub(x.Time) > 30*24*time.Hour {
			_ = s.Delete(x.ID)
			return true
		}
		return false
	})
}

func (s Store) Find(name string) []Script {
	list := s.List()
	if name != "" {
		return slices.DeleteFunc(list, func(x Script) bool { return x.ID != name && x.Name != name })
	}
	if s.WrittenStore == nil {
		return nil
	}
	done := map[string]bool{}
	for _, w := range s.WrittenStore.List() {
		if x := w.Task.Script; x != nil {
			done[x.ID] = true
		}
	}
	return slices.DeleteFunc(list, func(x Script) bool { return done[x.ID] || x.Words != "" })
}
