// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package checkup

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/secrets"
)

// Dir is the directory of the check-ups in the state directory.
const Dir = "check-ups"

// Keep is how many check-ups of one subject are kept.
const Keep = 24

// ErrNone is the error of a check-up that is not kept.
var ErrNone = errors.New("no such check-up")

// Store keeps the check-ups of this computer, each in a file encrypted under the node key.
type Store struct {
	// State is the node's state directory.
	State string
	Env   *secrets.Envelope
}

func (s *Store) dir() string { return filepath.Join(s.State, Dir) }

const sealName = "incentru-check-up:"

// Add compares the check-up with the latest one of its subject, keeps it, and drops the oldest
// ones beyond Keep.
func (s *Store) Add(p *Page) error {
	if err := os.MkdirAll(s.dir(), 0o700); err != nil {
		return err
	}
	unlock, err := fileutil.Lock(filepath.Join(s.dir(), "lock"))
	if err != nil {
		return err
	}
	defer unlock()
	all, err := s.List()
	if err != nil {
		return err
	}
	var same []*Page
	for _, x := range all {
		if x.Subject.Key() == p.Subject.Key() {
			same = append(same, x)
		}
	}
	if len(same) > 0 {
		p.CompareWith(same[0])
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(raw); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	ref, err := s.Env.Put(sealName+p.ID, buf.String())
	if err != nil {
		return err
	}
	if err := fileutil.WriteAtomic(s.dir(), p.ID, []byte(ref), 0o600); err != nil {
		return err
	}
	for i := Keep - 1; i < len(same); i++ {
		_ = os.Remove(filepath.Join(s.dir(), same[i].ID))
	}
	return nil
}

// Load reads a check-up.
func (s *Store) Load(id string) (*Page, error) {
	if !ValidID(id) {
		return nil, ErrNone
	}
	b, err := os.ReadFile(filepath.Join(s.dir(), id))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNone
	}
	if err != nil {
		return nil, err
	}
	name, plain, err := s.Env.Get(strings.TrimSpace(string(b)))
	if err != nil {
		return nil, err
	}
	if name != sealName+id {
		return nil, errors.New("the check-up's file belongs elsewhere")
	}
	zr, err := gzip.NewReader(strings.NewReader(plain))
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		return nil, err
	}
	p := &Page{}
	return p, json.Unmarshal(raw, p)
}

// List gives every check-up, newest first. One that cannot be read is skipped.
func (s *Store) List() ([]*Page, error) {
	entries, err := os.ReadDir(s.dir())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []*Page
	for _, e := range entries {
		if ValidID(e.Name()) {
			if p, err := s.Load(e.Name()); err == nil {
				out = append(out, p)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b *Page) int { return b.Made.Compare(a.Made) })
	return out, nil
}

// Latest is the newest check-up of a subject, or nil.
func (s *Store) Latest(sub Subject) *Page {
	all, _ := s.List()
	for _, p := range all {
		if p.Subject.Key() == sub.Key() {
			return p
		}
	}
	return nil
}

// Delete forgets a check-up.
func (s *Store) Delete(id string) error {
	if !ValidID(id) {
		return ErrNone
	}
	err := os.Remove(filepath.Join(s.dir(), id))
	if errors.Is(err, fs.ErrNotExist) {
		return ErrNone
	}
	return err
}
