// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package local keeps what a node holds without a control plane: its connections, with their
// secrets sealed under a key only this node holds, and its settings.
package local

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/fileutil"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/secrets"
)

const (
	// DataFile holds the connections and settings.
	DataFile = "local.json"
	// KeyFile holds the key local secrets are sealed under. It is kept apart from DataFile, so a
	// copy of DataFile carries no usable secret.
	KeyFile     = "local.key"
	fileVersion = 1
)

// Data is everything the store keeps.
type Data struct {
	Version     int          `json:"version"`
	Connections []Connection `json:"connections"`
	Settings    Settings     `json:"settings"`
}

// Connection is a connection configured on this node. A secret field's value is
// `{"secret_ref": ref}`, a reference sealed under the local key and bound to the connection and
// field (secrets.ConnectionSecretName).
type Connection struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Connector string         `json:"connector"`
	Config    map[string]any `json:"config"`
	Created   time.Time      `json:"created"`
	Updated   time.Time      `json:"updated"`
	// Import is the owner's choice about bringing the connection into an organisation, or nil
	// when they have not chosen.
	Import *ImportChoice `json:"import,omitempty"`
}

// Settings are the node's own settings. The control plane's, once enrolled, take their place in
// memory; the stored ones stay as they are.
type Settings struct {
	Masking *Masking `json:"masking,omitempty"`
	History *History `json:"history,omitempty"`
}

// History sets how long and how much run history the node keeps. A nil field means the default;
// KeepDays 0 turns recording off.
type History struct {
	KeepDays *int   `json:"keep_days,omitempty"`
	MaxMB    *int64 `json:"max_mb,omitempty"`
}

// Masking is what the node may hand to a model (masking.Settings).
type Masking struct {
	Level       string      `json:"level"`
	Exceptions  []Exception `json:"exceptions,omitempty"`
	PlainFields []string    `json:"plain_fields,omitempty"`
}

// Exception decides for one field instead of the level; ConnectionID "" applies it everywhere.
type Exception struct {
	Field        string `json:"field"`
	ConnectionID string `json:"connection_id,omitempty"`
	Rule         string `json:"rule"`
}

// Store keeps Data in a state directory.
type Store struct {
	dir string
}

// Open returns the store in dir, creating the directory if needed. Like the identity, the
// directory must be owner-only.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(dir)
		if err != nil {
			return nil, err
		}
		if info.Mode().Perm()&0o077 != 0 {
			return nil, fmt.Errorf("%s is accessible to other users (mode %04o): it holds the "+
				"node's keys and must be owner-only (chmod 700)", dir, info.Mode().Perm())
		}
	}
	return &Store{dir: dir}, nil
}

// Path returns the file the data is kept in.
func (s *Store) Path() string { return filepath.Join(s.dir, DataFile) }

// Load reads the data. Nothing saved yet is empty data, not an error.
func (s *Store) Load() (Data, error) {
	raw, err := os.ReadFile(s.Path())
	if errors.Is(err, fs.ErrNotExist) {
		return Data{Version: fileVersion}, nil
	}
	if err != nil {
		return Data{}, err
	}
	var d Data
	if err := json.Unmarshal(raw, &d); err != nil {
		return Data{}, fmt.Errorf("%s cannot be read: %w", s.Path(), err)
	}
	if d.Version != fileVersion {
		return Data{}, fmt.Errorf("%s was written by another agent version (format %d, this "+
			"agent reads format %d)", s.Path(), d.Version, fileVersion)
	}
	return d, nil
}

// Save replaces the data in one step. Two writers at once: the last one wins.
func (s *Store) Save(d Data) error {
	d.Version = fileVersion
	raw, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(s.dir, DataFile, append(raw, '\n'), 0o600)
}

func (s *Store) keyPath() string { return filepath.Join(s.dir, KeyFile) }

// HasKey reports whether the local key exists.
func (s *Store) HasKey() bool {
	_, err := os.Stat(s.keyPath())
	return err == nil
}

// Key returns the envelope for the local key, creating the key on the first call. The key is
// written to a temporary file and then linked into place, so another process sees either no key
// or the whole key, and a crash never leaves an empty one behind.
func (s *Store) Key() (*secrets.Envelope, error) {
	raw, err := os.ReadFile(s.keyPath())
	if errors.Is(err, fs.ErrNotExist) {
		if err := s.createKey(); err != nil {
			return nil, err
		}
		raw, err = os.ReadFile(s.keyPath())
	}
	if err != nil {
		return nil, err
	}
	return secrets.NewEnvelope(strings.TrimSpace(string(raw)))
}

// createKey writes a new key unless one exists; when another process links its key first, that
// key stands.
func (s *Store) createKey() error {
	tmp, err := os.CreateTemp(s.dir, KeyFile+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	werr := tmp.Chmod(0o600)
	if runtime.GOOS == "windows" {
		werr = nil
	}
	if werr == nil {
		_, werr = tmp.WriteString(secrets.NewOrgKey() + "\n")
	}
	if werr == nil {
		werr = tmp.Sync()
	}
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return werr
	}
	if err := os.Link(tmp.Name(), s.keyPath()); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	return fileutil.SyncDir(s.dir)
}

// NewID returns a fresh connection id. The prefix keeps it apart from the control plane's ids.
func NewID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	return "local-" + hex.EncodeToString(b)
}

var nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

// ValidName checks a connection's name: lower-case letters, digits, '-' and '_'.
func ValidName(name string) error {
	if !nameRE.MatchString(name) {
		return fmt.Errorf("the name %q must be 1 to 63 lower-case letters, digits, '-' or '_', "+
			"starting with a letter or digit", name)
	}
	return nil
}

// Find returns the index of the connection called name, or -1.
func (d Data) Find(name string) int {
	for i, c := range d.Connections {
		if c.Name == name {
			return i
		}
	}
	return -1
}

// FindID returns the index of the connection with id, or -1.
func (d Data) FindID(id string) int {
	for i, c := range d.Connections {
		if c.ID == id {
			return i
		}
	}
	return -1
}

// Names returns the connections' names.
func (d Data) Names() []string {
	names := make([]string, len(d.Connections))
	for i, c := range d.Connections {
		names[i] = c.Name
	}
	return names
}

// SetSecret seals value under env, bound to c's field, and stores the reference in c.
func SetSecret(env *secrets.Envelope, c *Connection, field, value string) error {
	ref, err := env.Put(secrets.ConnectionSecretName(c.ID, field), value)
	if err != nil {
		return err
	}
	if c.Config == nil {
		c.Config = map[string]any{}
	}
	c.Config[field] = map[string]any{"secret_ref": ref}
	return nil
}

// IsSecret reports whether a config value is a sealed reference.
func IsSecret(v any) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	_, ok = m["secret_ref"].(string)
	return ok && len(m) == 1
}

// Proto returns the connection as a task carries it.
func (c Connection) Proto() (*agentv2.Connection, error) {
	config := c.Config
	if config == nil {
		config = map[string]any{}
	}
	raw, err := json.Marshal(config)
	if err != nil {
		return nil, err
	}
	return &agentv2.Connection{Id: c.ID, ConfigJson: raw}, nil
}

// Proto returns the settings as the control plane sends them, for masking.From; nil stays nil.
func (m *Masking) Proto() *agentv2.Masking {
	if m == nil {
		return nil
	}
	out := &agentv2.Masking{Level: m.Level, PlainFields: m.PlainFields}
	for _, e := range m.Exceptions {
		out.Exceptions = append(out.Exceptions, &agentv2.MaskingException{
			Field: e.Field, ConnectionId: e.ConnectionID, Rule: e.Rule,
		})
	}
	return out
}
