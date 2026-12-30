// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package extras

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/secrets"
)

// MissingFile holds what AI tools could not do for want of an action.
const MissingFile = "missing.json"

// maxMissing is the most notes kept for one connection, and MaxSentence the most characters of one.
const (
	maxMissing  = 50
	MaxSentence = 200
)

// Missing is something an AI tool needed that a system has no action for, in the AI tool's words.
type Missing struct {
	ID         string    `json:"id"`
	Connection string    `json:"connection"`
	Times      int       `json:"times"`
	Last       time.Time `json:"last"`
	// Tool is the name the AI tool gives itself.
	Tool string `json:"tool,omitempty"`
	Said
}

// Said is what is written encrypted: it can quote what the user asked for.
type Said struct {
	Need string `json:"need,omitempty"`
	Why  string `json:"why,omitempty"`
}

type sealedMissing struct {
	Missing
	Sealed string `json:"sealed"`
}

// MissingStore keeps the notes in the state directory Dir, encrypted with Key. Without a key it
// keeps none.
type MissingStore struct {
	Dir string
	Key *secrets.Envelope
}

func secretName(conn, id string) string { return "missing:" + conn + ":" + id }

func (s MissingStore) update(change func(*[]sealedMissing) error) error {
	unlock, err := fileutil.Lock(filepath.Join(s.Dir, LockFile))
	if err != nil {
		return err
	}
	defer unlock()
	data, err := os.ReadFile(filepath.Join(s.Dir, MissingFile))
	var all []sealedMissing
	if err == nil {
		if err = json.Unmarshal(data, &all); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := change(&all); err != nil {
		return err
	}
	if all == nil {
		all = []sealedMissing{}
	}
	out, err := json.Marshal(all)
	if err != nil || string(out) == string(data) || (len(all) == 0 && len(data) == 0) {
		return err
	}
	return fileutil.WriteAtomic(s.Dir, MissingFile, out, 0o600)
}

// Record notes that tool needed something of a connection, or counts it once more.
func (s MissingStore) Record(conn, tool string, said Said) error {
	if s.Key == nil {
		return nil
	}
	said.Need, said.Why = sentence(said.Need), sentence(said.Why)
	return s.update(func(all *[]sealedMissing) error {
		i := slices.IndexFunc(*all, func(x sealedMissing) bool {
			return x.Connection == conn && strings.EqualFold(s.open(x).Need, said.Need)
		})
		if i < 0 {
			var id [8]byte
			if _, err := rand.Read(id[:]); err != nil {
				return err
			}
			i = len(*all)
			*all = append(*all, sealedMissing{Missing: Missing{ID: hex.EncodeToString(id[:]), Connection: conn}})
		}
		x := &(*all)[i]
		x.Times, x.Last, x.Tool = x.Times+1, now(), tool
		if said.Why == "" {
			said.Why = s.open(*x).Why
		}
		raw, err := json.Marshal(said)
		if err != nil {
			return err
		}
		if x.Sealed, err = s.Key.Put(secretName(conn, x.ID), string(raw)); err != nil {
			return err
		}
		// The oldest go first.
		slices.SortStableFunc(*all, func(a, b sealedMissing) int { return b.Last.Compare(a.Last) })
		n := 0
		*all = slices.DeleteFunc(*all, func(x sealedMissing) bool {
			if x.Connection == conn {
				n++
			}
			return x.Connection == conn && n > maxMissing
		})
		return nil
	})
}

func sentence(s string) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	return string(r[:min(len(r), MaxSentence)])
}

func (s MissingStore) open(x sealedMissing) Said {
	var d Said
	if name, v, err := s.Key.Get(x.Sealed); err == nil && name == secretName(x.Connection, x.ID) {
		_ = json.Unmarshal([]byte(v), &d)
	}
	return d
}

// List returns the notes of the connection conn, the most often needed first.
func (s MissingStore) List(conn string) ([]Missing, error) {
	if s.Key == nil {
		return nil, nil
	}
	var out []Missing
	err := s.update(func(all *[]sealedMissing) error {
		for _, x := range *all {
			if x.Connection == conn {
				m := x.Missing
				if m.Said = s.open(x); m.Need != "" {
					out = append(out, m)
				}
			}
		}
		return nil
	})
	slices.SortStableFunc(out, func(a, b Missing) int { return cmp.Or(cmp.Compare(b.Times, a.Times), b.Last.Compare(a.Last)) })
	return out, err
}

// Met drops the notes of the connection conn that words begin with: what an AI tool needed, as it
// says it once more when it asks for the action.
func (s MissingStore) Met(conn, words string) error {
	if s.Key == nil {
		return nil
	}
	plain := func(s string) string {
		return strings.ToLower(strings.TrimRight(strings.Join(strings.Fields(s), " "), ". "))
	}
	words = plain(words)
	return s.update(func(all *[]sealedMissing) error {
		*all = slices.DeleteFunc(*all, func(x sealedMissing) bool {
			if x.Connection != conn {
				return false
			}
			need := s.open(x).Need
			rest, ok := strings.CutPrefix(words, plain(need))
			// A need that was cut can end in the middle of a sentence.
			return ok && need != "" && (rest == "" || rest[0] == '.' || len([]rune(need)) == MaxSentence)
		})
		return nil
	})
}

// Remove drops the notes drop picks.
func (s MissingStore) Remove(drop func(conn, id string) bool) error {
	return s.update(func(all *[]sealedMissing) error {
		*all = slices.DeleteFunc(*all, func(x sealedMissing) bool { return drop(x.Connection, x.ID) })
		return nil
	})
}
