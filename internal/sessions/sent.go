// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package sessions

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/secrets"
)

// SentDir is the directory under the state directory that holds what an organisation has of the
// records, a file for each session, sealed under the machine's local key.
const SentDir = "ai-sessions-sent"

// Sent is what was last sent of a session.
type Sent struct {
	// Revision grows with each change that is sent, and Acked is the last one the organisation has.
	Revision uint64 `json:"revision"`
	Acked    uint64 `json:"acked,omitempty"`
	Person   string `json:"person"`
	OrgName  string `json:"org_name"`
	// Setting is the number of the document it was sent under.
	Setting int64     `json:"setting"`
	At      time.Time `json:"at"`
	Out     Out       `json:"out"`
}

func sentBinding(id string) string { return "incentru-session-sent:" + id }

func sentFile(stateDir, id string) string { return filepath.Join(stateDir, SentDir, id+suffix) }

// LoadSent returns what was last sent of session id, or nil when nothing was.
func LoadSent(stateDir string, env *secrets.Envelope, id string) (*Sent, error) {
	if !ValidID(id) || env == nil {
		return nil, ErrNoSession
	}
	data, err := os.ReadFile(sentFile(stateDir, id))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	name, value, err := env.Get(strings.TrimSpace(string(data)))
	if err != nil || name != sentBinding(id) {
		return nil, errors.New("what was sent of the session cannot be read")
	}
	s := &Sent{}
	if err := json.Unmarshal([]byte(value), s); err != nil {
		return nil, err
	}
	return s, nil
}

// SaveSent keeps s as what was last sent of session id.
func SaveSent(stateDir string, env *secrets.Envelope, id string, s *Sent) error {
	if !ValidID(id) || env == nil {
		return ErrNoSession
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	ref, err := env.Put(sentBinding(id), string(raw))
	if err != nil {
		return err
	}
	dir := filepath.Join(stateDir, SentDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return fileutil.WriteAtomic(dir, id+suffix, []byte(ref+"\n"), 0o600)
}

// forgetSent forgets what was sent of session id, and keeps only how far its revisions got: a session
// that goes on after its record was deleted starts a new one.
func forgetSent(stateDir string, env *secrets.Envelope, id string) error {
	s, err := LoadSent(stateDir, env, id)
	if err != nil || s == nil || s.Out.V == 0 {
		return err
	}
	s.Out = Out{}
	return SaveSent(stateDir, env, id, s)
}

// SweepSent forgets what was sent of the sessions that have no record here any more, and everything
// about those last sent before oldest.
func SweepSent(stateDir string, env *secrets.Envelope, oldest time.Time) error {
	entries, err := os.ReadDir(filepath.Join(stateDir, SentDir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), suffix)
		if !ok || !ValidID(id) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if !info.ModTime().Before(oldest) {
			if !Has(stateDir, id) {
				if err := forgetSent(stateDir, env, id); err != nil {
					return err
				}
			}
			continue
		}
		if err := os.Remove(sentFile(stateDir, id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}
