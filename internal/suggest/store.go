// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package suggest keeps the plain fields AI calls needed, on this machine.
package suggest

import (
	"cmp"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/secrets"
)

const File = "suggestions.json"
const LockFile = "suggestions.lock"

type Details struct {
	Examples []string `json:"examples,omitempty"`
	Why      string   `json:"why,omitempty"`
}

type Entry struct {
	Connection string    `json:"connection"`
	Field      string    `json:"field"`
	Moment     string    `json:"moment"`
	Action     string    `json:"action,omitempty"`
	Times      int       `json:"times,omitempty"`
	Last       time.Time `json:"last,omitzero"`
	// Session is the last AI session that met the field.
	Session string `json:"session,omitempty"`
	Details
	Shown
}

// Shown is what the person is told about the field when they are asked. The store does not keep it.
type Shown struct {
	// Label is what the integration calls the field.
	Label string `json:"label,omitempty"`
	// Values are the field's most frequent values, and Total how many different ones there are.
	Values []string `json:"values,omitempty"`
	Total  int      `json:"total,omitempty"`
	// Check says nothing is known of the field but its values, which the person has to judge.
	Check bool `json:"check,omitempty"`
}

func Key(conn, field string) string { return "show:" + conn + ":" + field }

type stored struct {
	Entry
	Sealed string `json:"sealed,omitempty"`
}

// Store never writes examples or an explanation without a key.
type Store struct {
	Dir string
	Key *secrets.Envelope
}

func (s Store) update(change func(*[]stored) error) error {
	unlock, err := fileutil.Lock(filepath.Join(s.Dir, LockFile))
	if err != nil {
		return err
	}
	defer unlock()
	data, err := os.ReadFile(filepath.Join(s.Dir, File))
	var all []stored
	if err == nil {
		if err = json.Unmarshal(data, &all); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	before := len(all)
	cutoff := time.Now().Add(-30 * 24 * time.Hour)
	all = slices.DeleteFunc(all, func(x stored) bool { return x.Last.Before(cutoff) })
	if err := change(&all); err != nil {
		return err
	}
	if before == 0 && len(all) == 0 {
		return nil
	}
	out, err := json.Marshal(all)
	if err != nil {
		return err
	}
	if string(out) == string(data) {
		return nil
	}
	return fileutil.WriteAtomic(s.Dir, File, out, 0600)
}

func (s Store) Record(e Entry) error {
	return s.update(func(all *[]stored) error {
		i := slices.IndexFunc(*all, func(x stored) bool { return x.Connection == e.Connection && x.Field == e.Field })
		if i < 0 {
			i = len(*all)
			*all = append(*all, stored{})
		}
		x := &(*all)[i]
		e.Times = x.Times + 1
		e.Last = time.Now().UTC()
		if s.Key != nil {
			d := s.details(*x)
			if len(e.Examples) > 0 {
				d.Examples = e.Examples[:min(len(e.Examples), 3)]
			}
			if e.Why != "" {
				r := []rune(e.Why)
				d.Why = string(r[:min(len(r), 200)])
			}
			raw, err := json.Marshal(d)
			if err != nil {
				return err
			}
			if x.Sealed, err = s.Key.Put(Key(e.Connection, e.Field), string(raw)); err != nil {
				return err
			}
		} else {
			x.Sealed = ""
		}
		e.Details, e.Shown = Details{}, Shown{}
		x.Entry = e
		return nil
	})
}

func (s Store) details(x stored) Details {
	var d Details
	if s.Key != nil && x.Sealed != "" {
		name, v, err := s.Key.Get(x.Sealed)
		if err == nil && name == Key(x.Connection, x.Field) {
			_ = json.Unmarshal([]byte(v), &d)
		}
	}
	return d
}

// Open drops resolved entries and returns up to two per system, most often needed first.
func (s Store) Open(keep func(conn, field string) bool) (map[string][]Entry, error) {
	out := map[string][]Entry{}
	err := s.update(func(all *[]stored) error {
		*all = slices.DeleteFunc(*all, func(x stored) bool { return !keep(x.Connection, x.Field) })
		slices.SortStableFunc(*all, func(a, b stored) int { return cmp.Or(cmp.Compare(b.Times, a.Times), b.Last.Compare(a.Last)) })
		for i, x := range *all {
			if s.Key == nil {
				(*all)[i].Sealed = ""
			}
			if len(out[x.Connection]) < 2 {
				e := x.Entry
				e.Details = s.details(x)
				out[x.Connection] = append(out[x.Connection], e)
			}
		}
		return nil
	})
	return out, err
}
