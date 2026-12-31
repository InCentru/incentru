// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/secrets"
)

// Dir is the index's directory inside the state directory.
const Dir = "index"

const (
	snapExt    = ".snap"
	statusFile = "status.json"
	linksFile  = "links"
	lockFile   = "refresh.lock"
)

// Store reads and writes the index's files. Snapshots, links, changes and notes are sealed
// under the node's key; status.json holds names, counts and times only.
type Store struct {
	// State is the node's state directory.
	State string
	Env   *secrets.Envelope

	mu sync.Mutex // guards status.json writes within the process
}

// NewStore returns the store of the state directory state.
func NewStore(state string, env *secrets.Envelope) *Store { return &Store{State: state, Env: env} }

func (s *Store) dir() string { return filepath.Join(s.State, Dir) }

func (s *Store) ensure() error { return os.MkdirAll(s.dir(), 0o700) }

func snapName(conn string) string { return "incentru-index:" + conn }

func (s *Store) seal(name string, v any) ([]byte, error) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	write := func(w io.Writer) error { return writeJSON(w, v) }
	if snap, ok := v.(*Snapshot); ok {
		write = snap.write
	}
	if err := write(zw); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	ref, err := s.Env.Put(name, buf.String())
	if err != nil {
		return nil, err
	}
	return []byte(ref), nil
}

func (s *Store) open(name string, sealed []byte, v any) error {
	got, plain, err := s.Env.Get(strings.TrimSpace(string(sealed)))
	if err != nil {
		return err
	}
	if got != name {
		return errors.New("the index file belongs elsewhere")
	}
	zr, err := gzip.NewReader(strings.NewReader(plain))
	if err != nil {
		return err
	}
	if snap, ok := v.(*Snapshot); ok {
		return snap.read(zr)
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

// Save writes the connection's snapshot.
func (s *Store) Save(snap *Snapshot) error {
	if err := s.ensure(); err != nil {
		return err
	}
	b, err := s.seal(snapName(snap.Conn), snap)
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(s.dir(), snap.Conn+snapExt, b, 0o600)
}

// Load reads the connection's snapshot; nil when there is none yet.
func (s *Store) Load(conn string) (*Snapshot, error) {
	b, err := os.ReadFile(filepath.Join(s.dir(), conn+snapExt))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var snap Snapshot
	if err := s.open(snapName(conn), b, &snap); err != nil {
		return nil, err
	}
	snap.upgrade()
	return &snap, nil
}

// Remove deletes the connection's snapshot with the counts of its field values, what was found by
// asking its system, and what the main
// list of people kept of it.
func (s *Store) Remove(conn string) error {
	var errs []error
	for _, ext := range []string{snapExt, valuesExt, foundExt} {
		if err := os.Remove(filepath.Join(s.dir(), conn+ext)); !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(append(errs, s.forgetAccess(conn))...)
}

// Stamps are the snapshot files' modification times by connection id: a cheap way to tell
// whether a loaded index is still current.
func (s *Store) Stamps() map[string]time.Time { return s.stamps(snapExt) }

func (s *Store) stamps(exts ...string) map[string]time.Time {
	out := map[string]time.Time{}
	ents, _ := os.ReadDir(s.dir())
	for _, e := range ents {
		for _, ext := range exts {
			conn, ok := strings.CutSuffix(e.Name(), ext)
			if !ok {
				continue
			}
			if info, err := e.Info(); err == nil && info.ModTime().After(out[conn]) {
				out[conn] = info.ModTime()
			}
		}
	}
	return out
}

// Status is where one connection's indexing stands. It holds no personal details.
type Status struct {
	Conn string `json:"conn"`
	Name string `json:"name"`
	// State is idle, refreshing, failed, off or unsupported.
	State   string `json:"state"`
	Fetched int    `json:"fetched,omitempty"`
	People  int    `json:"people"`
	Groups  int    `json:"groups"`
	Records int    `json:"records"`
	// Last is when the last refresh that worked started, Tried when the last one started.
	Last     time.Time `json:"last,omitzero"`
	Tried    time.Time `json:"tried,omitzero"`
	LastFull time.Time `json:"last_full,omitzero"`
	TookMS   int64     `json:"took_ms,omitempty"`
	Error    string    `json:"error,omitempty"`
	Partial  bool      `json:"partial,omitempty"`
	Limit    int       `json:"limit,omitempty"`
	// Unread are the entries the system refused to list in the last refresh that worked.
	Unread []UnreadKind `json:"unread,omitempty"`
	// Lists say where each entry's list stands.
	Lists []ListStatus `json:"lists,omitempty"`
}

// ListStatus is where the list of one index entry stands, which its Kind and Label tell.
type ListStatus struct {
	Kind  string `json:"kind"`
	Label string `json:"label"`
	// Read is when the list was last read, Whole when it was last read whole rather than only
	// what changed, and Tried when the system was last asked for it.
	Read  time.Time `json:"read,omitzero"`
	Whole time.Time `json:"whole,omitzero"`
	Tried time.Time `json:"tried,omitzero"`
	// Of is a hash of what decides what the list holds: the entry, the connection's settings
	// without its secrets, and the limit.
	Of string `json:"of,omitempty"`
	// Cut says the list was cut at the connection's limit.
	Cut bool `json:"cut,omitempty"`
	// Short says that the system itself gave only a part of the list and has more. Given is how
	// many things are kept of the list.
	Short bool `json:"short,omitempty"`
	Given int  `json:"given,omitempty"`
	// Error is why the list could not be read when it was last tried, other than the system
	// refusing it.
	Error string `json:"error,omitempty"`
}

// List is the status of the entry k's list, or nil.
func (st *Status) List(k *contract.IndexKind) *ListStatus {
	for i := range st.Lists {
		if l := &st.Lists[i]; l.Kind == k.Kind && l.Label == k.Label {
			return l
		}
	}
	return nil
}

// UnreadKind is an index entry the system refused to list: incentru may not read it there.
type UnreadKind struct {
	Kind  string `json:"kind"`
	Label string `json:"label"`
	// Code is permission_denied or not_found.
	Code string `json:"code"`
}

// States a connection's indexing can be in.
const (
	StateIdle        = "idle"
	StateRefreshing  = "refreshing"
	StateFailed      = "failed"
	StateOff         = "off"
	StateUnsupported = "unsupported"
)

// Statuses reads status.json, by connection id.
func (s *Store) Statuses() map[string]Status {
	out := map[string]Status{}
	b, err := os.ReadFile(filepath.Join(s.dir(), statusFile))
	if err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

// SetStatus changes one connection's status.
func (s *Store) SetStatus(st Status) error {
	return s.updateStatuses(func(all map[string]Status) { all[st.Conn] = st })
}

// KeepStatuses drops the status of every connection not in ids.
func (s *Store) KeepStatuses(ids map[string]bool) error {
	return s.updateStatuses(func(all map[string]Status) {
		for id := range all {
			if !ids[id] {
				delete(all, id)
			}
		}
	})
}

func (s *Store) updateStatuses(f func(map[string]Status)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensure(); err != nil {
		return err
	}
	all := s.Statuses()
	f(all)
	b, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(s.dir(), statusFile, b, 0o600)
}

// ErrBusy is returned when another refresh is running.
var ErrBusy = errors.New("a refresh is already running")

// TryLock takes the refresh lock without waiting, or returns ErrBusy.
func (s *Store) TryLock() (func(), error) {
	if err := s.ensure(); err != nil {
		return nil, err
	}
	unlock, err := fileutil.TryLock(filepath.Join(s.dir(), lockFile))
	if errors.Is(err, fileutil.ErrLocked) {
		return nil, ErrBusy
	}
	return unlock, err
}

// Decision is a person's answer to "is this the same person?" about two accounts, each named
// by AccountKey.
type Decision struct {
	A    string    `json:"a"`
	B    string    `json:"b"`
	Same bool      `json:"same"`
	At   time.Time `json:"at"`
}

// AccountKey names an account across the index: its connection id and its id there.
func AccountKey(conn, id string) string { return conn + "/" + id }

// Decisions reads the saved answers.
func (s *Store) Decisions() ([]Decision, error) {
	b, err := os.ReadFile(filepath.Join(s.dir(), linksFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Decision
	err = s.open("incentru-index-links", b, &out)
	return out, err
}

// Decide saves an answer about two accounts, replacing an earlier one about the same pair.
func (s *Store) Decide(d Decision) error {
	if err := s.ensure(); err != nil {
		return err
	}
	unlock, err := fileutil.Lock(filepath.Join(s.dir(), linksFile+".lock"))
	if err != nil {
		return err
	}
	defer unlock()
	all, err := s.Decisions()
	if err != nil {
		return err
	}
	kept := all[:0]
	for _, x := range all {
		if !(x.A == d.A && x.B == d.B) && !(x.A == d.B && x.B == d.A) {
			kept = append(kept, x)
		}
	}
	b, err := s.seal("incentru-index-links", append(kept, d))
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(s.dir(), linksFile, b, 0o600)
}
