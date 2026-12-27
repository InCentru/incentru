// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package update

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/fileutil"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// binaryName is a staged build's file name: Windows runs programs by their .exe name.
var binaryName = map[bool]string{false: "incentru", true: "incentru.exe"}[runtime.GOOS == "windows"]

// Dir is the releases directory under the state directory.
const Dir = "releases"

const (
	stateFile = "state.json"
	tmpPrefix = ".tmp-"
	// MaxAttempts is how many times a staged build may start without being confirmed
	// before the machine goes back to the build before it.
	MaxAttempts = 3
)

// Report is the latest update outcome, kept until the control plane has it.
type Report struct {
	From     string                       `json:"from"`
	To       string                       `json:"to"`
	Outcome  agentv2.UpdateReport_Outcome `json:"outcome"`
	Message  string                       `json:"message,omitempty"`
	AtUnixMs uint64                       `json:"at_unix_ms"`
	Sent     bool                         `json:"sent"`
}

// Proto is the report as sent.
func (r *Report) Proto() *agentv2.UpdateReport {
	return &agentv2.UpdateReport{FromVersion: r.From, ToVersion: r.To, Outcome: r.Outcome,
		Message: r.Message, AtUnixMs: r.AtUnixMs}
}

// State is releases/state.json. Readers ignore fields they do not know, so an older build can
// read what a newer one wrote.
type State struct {
	// Current is the staged version the base runs; "" runs the base.
	Current string `json:"current,omitempty"`
	// Previous is the version to go back to when Current fails.
	Previous string `json:"previous,omitempty"`
	// Confirmed is set once Current reached the control plane or ran for a while.
	Confirmed bool `json:"confirmed"`
	// Attempts counts starts of an unconfirmed Current.
	Attempts int      `json:"attempts"`
	Bad      []string `json:"bad,omitempty"`
	Report   *Report  `json:"report,omitempty"`
}

// Store is a node's releases directory. Its methods are safe for concurrent use in one process.
type Store struct {
	Dir string
	mu  sync.Mutex
}

// Open returns the store under stateDir. It creates nothing.
func Open(stateDir string) *Store { return &Store{Dir: filepath.Join(stateDir, Dir)} }

// Binary is the path of version v's staged build.
func (s *Store) Binary(v string) string { return filepath.Join(s.Dir, v, binaryName) }

// Load reads the state; a missing file is the zero State.
func (s *Store) Load() (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

func (s *Store) load() (State, error) {
	var st State
	b, err := os.ReadFile(filepath.Join(s.Dir, stateFile))
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return st, fmt.Errorf("%s cannot be read: %w", filepath.Join(s.Dir, stateFile), err)
	}
	return st, nil
}

func (s *Store) save(st State) error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(s.Dir, stateFile, b, 0o600)
}

// Update loads the state, applies f and saves it when f returns true.
func (s *Store) Update(f func(*State) bool) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.load()
	if err != nil {
		return st, err
	}
	if f(&st) {
		err = s.save(st)
	}
	return st, err
}

// TempFile creates a file for a download in the releases directory.
func (s *Store) TempFile() (*os.File, error) {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return nil, err
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return os.OpenFile(filepath.Join(s.Dir, tmpPrefix+hex.EncodeToString(b)), os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o700)
}

// Stage moves the verified build at tmp into place as version v, from version `from`, and makes
// it Current, unconfirmed. The report it records is OUTCOME_DOWNLOADED.
func (s *Store) Stage(tmp, v, from string, manifest, sig []byte, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	dir := filepath.Join(s.Dir, v)
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for name, b := range map[string][]byte{ManifestFile: manifest, SignatureFile: sig} {
		if err := fileutil.WriteAtomic(dir, name, b, 0o600); err != nil {
			return err
		}
	}
	if err := os.Rename(tmp, s.Binary(v)); err != nil {
		return err
	}
	if err := fileutil.SyncDir(dir); err != nil {
		return err
	}
	st, err := s.load()
	if err != nil {
		return err
	}
	if st.Current != "" && st.Current != v && st.Confirmed {
		st.Previous = st.Current
	}
	st.Current, st.Confirmed, st.Attempts = v, false, 0
	st.Report = &Report{From: from, To: v, Outcome: agentv2.UpdateReport_OUTCOME_DOWNLOADED,
		AtUnixMs: uint64(now.UnixMilli())}
	return s.save(st)
}

// CopyVerified copies the staged build of version v into dir and returns the copy's path. It is
// for a process that does not trust everybody who can write in the store: it checks the signature
// of the manifest beside the build with keys, and hashes the very bytes it copies. A copy that is
// there already is used as it is, so nobody else may be able to write in dir. Copies of other
// versions are deleted.
func (s *Store) CopyVerified(v, dir string, keys map[string]ed25519.PublicKey) (string, error) {
	if !Valid(v) {
		return "", fmt.Errorf("%q is not a version", v)
	}
	path := filepath.Join(dir, v, binaryName)
	if _, err := os.Lstat(path); err == nil {
		return path, nil
	}
	manifest, err := os.ReadFile(filepath.Join(s.Dir, v, ManifestFile))
	if err != nil {
		return "", err
	}
	sig, err := os.ReadFile(filepath.Join(s.Dir, v, SignatureFile))
	if err != nil {
		return "", err
	}
	m, err := Verify(manifest, sig, keys)
	if err != nil {
		return "", err
	}
	e, ok := m.Entry(runtime.GOOS, runtime.GOARCH)
	if !ok || m.Version != v {
		return "", fmt.Errorf("the manifest beside version %s is for another one", v)
	}
	from, err := os.Open(s.Binary(v))
	if err != nil {
		return "", err
	}
	defer from.Close()
	if err := os.MkdirAll(filepath.Join(dir, v), 0o700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Join(dir, v), tmpPrefix+"*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name()) // a no-op once it has its name
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(from, e.Size+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	if n != e.Size || hex.EncodeToString(h.Sum(nil)) != e.SHA256 {
		return "", fmt.Errorf("the build of version %s on disk does not match its manifest", v)
	}
	if err := os.Chmod(tmp.Name(), 0o700); err != nil {
		return "", err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return "", err
	}
	others, _ := os.ReadDir(dir)
	for _, o := range others {
		if o.IsDir() && o.Name() != v && Valid(o.Name()) {
			_ = os.RemoveAll(filepath.Join(dir, o.Name()))
		}
	}
	return path, nil
}

// fallBack marks Current bad and goes back to Previous when that is still newer than the base,
// or else to the base. It records the outcome.
func (st *State) fallBack(base string, outcome agentv2.UpdateReport_Outcome, msg string, now time.Time) {
	bad := st.Current
	if bad != "" && !slices.Contains(st.Bad, bad) {
		st.Bad = append(st.Bad, bad)
	}
	to := base
	st.Current = ""
	if p := st.Previous; p != "" && p != bad && Newer(p, base) && !slices.Contains(st.Bad, p) {
		st.Current, to = p, p
	}
	st.Previous, st.Confirmed, st.Attempts = "", true, 0
	st.Report = &Report{From: bad, To: to, Outcome: outcome, Message: msg, AtUnixMs: uint64(now.UnixMilli())}
}

// MarkBad marks version v bad when it is Current, and goes back as fallBack does.
func (s *Store) MarkBad(v, base string, outcome agentv2.UpdateReport_Outcome, msg string) error {
	_, err := s.Update(func(st *State) bool {
		if st.Current != v {
			return false
		}
		st.fallBack(base, outcome, msg, time.Now())
		return true
	})
	return err
}

// Prune deletes every staged version but Current and Previous, and leftover downloads.
func (s *Store) Prune() error {
	st, err := s.Load()
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(s.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		n := e.Name()
		if n == stateFile || strings.HasSuffix(n, ".tmp") && !strings.HasPrefix(n, tmpPrefix) {
			continue
		}
		if n == st.Current || n == st.Previous {
			continue
		}
		if strings.HasPrefix(n, tmpPrefix) || e.IsDir() && Valid(n) {
			_ = os.RemoveAll(filepath.Join(s.Dir, n))
		}
	}
	return nil
}

// ConfirmRunning marks version v good when it is the unconfirmed Current, so it is no longer
// rolled back, and records a downloaded update to v as applied. Machines without a control plane
// call it once v has started properly.
func (s *Store) ConfirmRunning(v string, now time.Time) error {
	_, err := s.Update(func(st *State) bool {
		changed := false
		if st.Current == v && !st.Confirmed {
			st.Confirmed, st.Attempts = true, 0
			changed = true
		}
		if r := st.Report; r != nil && r.To == v && r.Outcome == agentv2.UpdateReport_OUTCOME_DOWNLOADED {
			r.Outcome, r.Message, r.AtUnixMs = agentv2.UpdateReport_OUTCOME_APPLIED, "", uint64(now.UnixMilli())
			changed = true
		}
		return changed
	})
	return err
}
