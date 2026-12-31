// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package rules

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/identity"
	"github.com/InCentru/incentru/internal/roster"
)

// FileName is the rules document in force, in the state directory.
const FileName = "rules.json"

// ErrOlder means a document is older than the one in force, or another one with its number.
var ErrOlder = errors.New("the rules are older than the ones in force")

// Signed is a rules document that verified when it arrived.
type Signed struct {
	Statement []byte `json:"statement"`
	Signature []byte `json:"signature"`
	// Key is the signing key of the administrator who signed it. The document stays in force when
	// that administrator leaves later.
	Key []byte `json:"key"`
}

type fileJSON struct {
	Version int `json:"version"`
	Signed
}

// Digest identifies a document: the hex SHA-256 of its bytes.
func (s Signed) Digest() string {
	sum := sha256.Sum256(s.Statement)
	return hex.EncodeToString(sum[:])
}

// Load reads the document in force and checks its signature again. Without one it returns a nil
// document; a file it can't read or that doesn't verify is an error, never no document.
func Load(stateDir string) (*contract.RulesDocument, Signed, error) {
	data, err := os.ReadFile(filepath.Join(stateDir, FileName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, Signed{}, nil
	}
	if err != nil {
		return nil, Signed{}, err
	}
	var f fileJSON
	if err := json.Unmarshal(data, &f); err != nil || f.Version != 1 {
		return nil, Signed{}, fmt.Errorf("%s is damaged", FileName)
	}
	doc, err := roster.RulesSignedBy(f.Key, f.Statement, f.Signature)
	if err != nil {
		return nil, Signed{}, fmt.Errorf("%s is damaged: %w", FileName, err)
	}
	return doc, f.Signed, nil
}

// Take puts a document that verified in force, unless the one in force is newer (ErrOlder). The
// same document again changes nothing. A damaged file, or one of another organisation, is replaced.
func Take(stateDir string, doc *contract.RulesDocument, s Signed) (changed bool, err error) {
	now, held, err := Load(stateDir)
	if err == nil && now != nil && now.Org == doc.Org {
		switch {
		case doc.Number == now.Number && bytes.Equal(s.Statement, held.Statement):
			return false, nil
		case doc.Number == now.Number:
			return false, fmt.Errorf("%w: another document has number %d", ErrOlder, now.Number)
		case doc.Number < now.Number:
			return false, fmt.Errorf("%w: number %d, and number %d is in force", ErrOlder, doc.Number, now.Number)
		}
	}
	data, err := json.Marshal(fileJSON{Version: 1, Signed: s})
	if err != nil {
		return false, err
	}
	return true, fileutil.WriteAtomic(stateDir, FileName, append(data, '\n'), 0o600)
}

// Required returns a source that refuses every action when no rules apply.
func Required(dir string) *Source { return &Source{dir: dir, required: true} }

// HasPerson reports whether the rules identify this person.
func (s *Set) HasPerson(id string) bool {
	return s != nil && s.broken == nil && id != "" && s.people[id] != nil && !s.doc.Open
}

// Source gives the rules in force in a state directory, also when another process of incentru
// changes them.
type Source struct {
	required bool
	dir      string

	mu   sync.Mutex
	read bool
	info fs.FileInfo // of the file set was read from; nil without one
	set  *Set
	// fixed says the Set was given and no file is read.
	fixed bool
}

// Fixed returns a Source of the rules in doc on the machine with the id node, for tests. Set changes
// them; a nil document is no rules.
func Fixed(doc *contract.RulesDocument, node string) *Source {
	s := &Source{fixed: true}
	s.Set(doc, node)
	return s
}

// Set replaces the rules of a Source made with Fixed.
func (s *Source) Set(doc *contract.RulesDocument, node string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.set = nil; doc != nil {
		s.set = newSet(doc, node)
	}
}

// NewSource returns the rules in stateDir.
func NewSource(stateDir string) *Source { return &Source{dir: stateDir} }

// Current returns the rules in force, or nil when there are none. When they can't be read, the
// Set refuses everything. Ask it for every decision instead of keeping the Set.
func (s *Source) Current() *Set {
	set := s.current()
	if s != nil && s.required && set == nil {
		return &Set{broken: errors.New("rules are required")}
	}
	return set
}
func (s *Source) current() *Set {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fixed {
		return s.set
	}
	info, err := os.Stat(filepath.Join(s.dir, FileName))
	if errors.Is(err, fs.ErrNotExist) {
		s.read, s.info, s.set = true, nil, nil
		return nil
	}
	if err != nil {
		s.read = false
		return &Set{broken: err}
	}
	if s.read && s.info != nil && os.SameFile(info, s.info) && info.ModTime().Equal(s.info.ModTime()) && info.Size() == s.info.Size() {
		return s.set
	}
	set, err := load(s.dir)
	if err != nil {
		s.read = false // read it again next time
		return &Set{broken: err}
	}
	s.read, s.info, s.set = true, info, set
	return set
}

func load(dir string) (*Set, error) {
	doc, _, err := Load(dir)
	if err != nil || doc == nil || doc.Open {
		return nil, err
	}
	store, err := identity.Open(dir)
	if err != nil {
		return nil, err
	}
	state, err := store.Load()
	if err != nil && !errors.Is(err, identity.ErrNone) {
		return nil, err
	}
	return newSet(doc, state.AgentID), nil
}

// Manages reports whether c may manage this machine: its connections, locks and settings. Under
// rules that takes an administrator's device in the organisation; it gives no access to systems.
func (s *Source) Manages(c Caller) bool {
	set := s.Current()
	if set == nil || c.Machine {
		return true
	}
	if set.broken != nil {
		return false
	}
	f, err := roster.Load(s.dir)
	return err == nil && f.Head != nil && f.Head.Manages(c.Person)
}
