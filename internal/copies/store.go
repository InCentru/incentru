// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package copies

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/secrets"
)

// Dir is the directory of the copies in the state directory.
const Dir = "copies"

// ErrNotFound is returned for a copy that is not kept here.
var ErrNotFound = errors.New("no such copy")

// Store keeps the copies of this computer, each in its own file encrypted under the node key.
type Store struct {
	// State is the node's state directory.
	State string
	Env   *secrets.Envelope
}

// NewStore returns the store of the state directory state.
func NewStore(state string, env *secrets.Envelope) *Store { return &Store{State: state, Env: env} }

var validID = regexp.MustCompile(`^[a-z2-7]{8}$`)

// ValidID reports whether id has the shape of a copy's id. Check it before using an id from
// outside in a path.
func ValidID(id string) bool { return validID.MatchString(id) }

var idEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewID returns a new copy id.
func NewID() string {
	b := make([]byte, 5)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return strings.ToLower(idEncoding.EncodeToString(b))
}

func (s *Store) dir() string { return filepath.Join(s.State, Dir) }

func binding(id string) string { return "incentru-copy:" + id }

// Save writes c, giving it an id and a time when it has none.
func (s *Store) Save(c *Copy) error {
	if c.ID == "" {
		c.ID = NewID()
	}
	if !ValidID(c.ID) {
		return ErrNotFound
	}
	if c.Made.IsZero() {
		c.Made = time.Now().UTC()
	}
	raw, err := json.Marshal(c)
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
	ref, err := s.Env.Put(binding(c.ID), buf.String())
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir(), 0o700); err != nil {
		return err
	}
	return fileutil.WriteAtomic(s.dir(), c.ID, []byte(ref), 0o600)
}

// Load reads the copy id.
func (s *Store) Load(id string) (*Copy, error) {
	if !ValidID(id) {
		return nil, ErrNotFound
	}
	b, err := os.ReadFile(filepath.Join(s.dir(), id))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	name, plain, err := s.Env.Get(strings.TrimSpace(string(b)))
	if err != nil {
		return nil, err
	}
	if name != binding(id) {
		return nil, errors.New("the copy file belongs elsewhere")
	}
	zr, err := gzip.NewReader(strings.NewReader(plain))
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		return nil, err
	}
	var c Copy
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

// List returns the copies kept here, newest first. A file that cannot be read is skipped.
func (s *Store) List() ([]*Copy, error) {
	entries, err := os.ReadDir(s.dir())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []*Copy
	for _, e := range entries {
		if e.IsDir() || !ValidID(e.Name()) {
			continue
		}
		if c, err := s.Load(e.Name()); err == nil {
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Made.After(out[j].Made) })
	return out, nil
}

// Delete forgets the copy id: what its stand-ins stand for is gone with it.
func (s *Store) Delete(id string) error {
	if !ValidID(id) {
		return ErrNotFound
	}
	err := os.Remove(filepath.Join(s.dir(), id))
	if errors.Is(err, fs.ErrNotExist) {
		return ErrNotFound
	}
	return err
}

// AddHash records the SHA-256 sum of a file saved from the copy id.
func (s *Store) AddHash(id, hash string) error {
	c, err := s.Load(id)
	if err != nil {
		return err
	}
	for _, h := range c.Hashes {
		if h == hash {
			return nil
		}
	}
	c.Hashes = append(c.Hashes, hash)
	return s.Save(c)
}

// Match returns the copy a text or file with the stand-ins stands is most likely from: the
// newest copy whose table holds every one of them. It is nil when none does.
func Match(list []*Copy, stands []string) *Copy {
	if len(stands) == 0 {
		return nil
	}
	for _, c := range list {
		all := true
		for _, tok := range stands {
			if _, ok := c.Table[tok]; !ok {
				all = false
				break
			}
		}
		if all {
			return c
		}
	}
	return nil
}
