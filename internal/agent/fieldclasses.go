// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/masking"
)

// FieldClassesFile, in the state directory, holds what the systems' schemas say fields hold, per
// connection, as the node last read them.
const FieldClassesFile = "field-classes.json"

// How often a connection's schema is read again, and how long a read may take.
const (
	relearnAfter = time.Hour
	learnTimeout = 10 * time.Second
)

// LearnedClasses are what a connection's schema says its fields hold.
type LearnedClasses struct {
	// Connector is the connection's connector key.
	Connector string `json:"connector"`
	// Schema maps lower-case field names to their class.
	Schema map[string]connector.FieldClass `json:"schema,omitempty"`
	// Learned is when the schema was read.
	Learned time.Time `json:"learned"`
}

// LoadFieldClasses reads FieldClassesFile from dir, keyed by connection id. It returns an empty
// map when there is none.
func LoadFieldClasses(dir string) (map[string]LearnedClasses, error) {
	out := map[string]LearnedClasses{}
	raw, err := os.ReadFile(filepath.Join(dir, FieldClassesFile))
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	var file struct {
		Connections map[string]LearnedClasses `json:"connections"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, err
	}
	for id, c := range file.Connections {
		out[id] = c
	}
	return out, nil
}

// fieldClasses knows, per connection, the classes its connector and its system's schema give its
// fields. It is the agent's masking.Schemas.
type fieldClasses struct {
	reg *connector.Registry
	dir string // "" keeps what is learned in memory only
	log *slog.Logger

	mu        sync.Mutex
	conns     map[string]LearnedClasses
	declared  map[string]map[string]connector.FieldClass // classes a connection's settings carry
	attempted map[string]time.Time                       // last read of the schema, whether it worked
}

func newFieldClasses(reg *connector.Registry, dir string, log *slog.Logger) *fieldClasses {
	f := &fieldClasses{reg: reg, dir: dir, log: log, conns: map[string]LearnedClasses{},
		declared: map[string]map[string]connector.FieldClass{}, attempted: map[string]time.Time{}}
	if dir != "" {
		loaded, err := LoadFieldClasses(dir)
		if err != nil {
			log.Warn("the fields' classes cannot be read", "error", err)
		}
		for id, c := range loaded {
			f.conns[id] = c
		}
	}
	return f
}

// note records that connection id uses connector key.
func (f *fieldClasses) note(id, key string) {
	if f == nil || id == "" || key == "" {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.conns[id]
	c.Connector = key
	f.conns[id] = c
}

// declare sets the classes a connection's own settings carry, such as those an API document gave
// it, with the connector it uses.
func (f *fieldClasses) declare(id, key string, classes map[string]connector.FieldClass) {
	if f == nil {
		return
	}
	f.note(id, key)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.declared[id] = classes
}

// learn reads connection id's schema when its connector can and it was not read in the last hour.
// A failure is logged and keeps what was learned before.
func (f *fieldClasses) learn(ctx context.Context, id, key string, config map[string]any) {
	if f == nil {
		return
	}
	f.note(id, key)
	if id == "" || f.reg == nil {
		return
	}
	c, ok := f.reg.Get(key)
	if !ok {
		return
	}
	cl, ok := c.(connector.Classifier)
	if !ok {
		return
	}
	f.mu.Lock()
	if time.Since(f.attempted[id]) < relearnAfter {
		f.mu.Unlock()
		return
	}
	f.attempted[id] = time.Now()
	f.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, learnTimeout)
	defer cancel()
	classes, err := cl.FieldClasses(ctx, config)
	if err != nil {
		f.log.Debug("the schema could not be read for the fields' classes", "connection", id, "error", err)
		return
	}
	learned := LearnedClasses{Connector: key, Schema: classes, Learned: time.Now().UTC()}
	f.mu.Lock()
	f.conns[id] = learned
	if f.dir != "" {
		if err := saveFieldClasses(f.dir, id, learned); err != nil {
			f.log.Warn("the fields' classes cannot be saved", "error", err)
		}
	}
	f.mu.Unlock()
}

// saveFieldClasses writes one connection's classes into FieldClassesFile, keeping the others it
// holds: other processes on the node write it too.
func saveFieldClasses(dir, id string, c LearnedClasses) error {
	conns, err := LoadFieldClasses(dir)
	if err != nil {
		conns = map[string]LearnedClasses{}
	}
	conns[id] = c
	raw, err := json.MarshalIndent(map[string]any{"connections": conns}, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(dir, FieldClassesFile)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Classes are the classes connection conn's connector and schema give its fields.
func (f *fieldClasses) Classes(conn string) map[string]masking.Classed {
	if f == nil {
		return nil
	}
	f.mu.Lock()
	c := f.conns[conn]
	declared := f.declared[conn]
	f.mu.Unlock()
	return ConnectionClasses(f.reg, c.Connector, c.Schema, declared)
}

// ConnectionClasses combines what a connection's connector module, its learned schema and the
// schema its own settings carry say its fields hold; of two classes for a field the stricter
// wins. It also carries the placeholder kinds the module names.
func ConnectionClasses(reg *connector.Registry, key string, schemas ...map[string]connector.FieldClass) map[string]masking.Classed {
	out := map[string]masking.Classed{}
	var kinds map[string]string
	if reg != nil && key != "" {
		if c, ok := reg.Get(key); ok {
			m := c.Manifest()
			for field, class := range m.Classes {
				if masking.ValidClass(class) {
					name := strings.ToLower(field)
					out[name] = masking.Stricter(out[name], masking.Classed{
						Class: masking.Class(class), Source: masking.SourceConnector, Why: "the connector says so"})
				}
			}
			kinds = m.Kinds
		}
	}
	for _, schema := range schemas {
		for field, fc := range schema {
			if masking.ValidClass(fc.Class) {
				name := strings.ToLower(field)
				out[name] = masking.Stricter(out[name], masking.Classed{
					Class: masking.Class(fc.Class), Source: masking.SourceSchema, Why: fc.Why})
			}
		}
	}
	// The connector's placeholder kinds apply whatever class wins, and to fields it does not class.
	for field, kind := range kinds {
		name := strings.ToLower(field)
		c := out[name]
		c.Kind = kind
		out[name] = c
	}
	return out
}

// DeclareFieldClasses sets the classes connection id's own settings carry, such as the fields an
// API document marks as passwords, and the connector it uses.
func (a *Agent) DeclareFieldClasses(id, key string, classes map[string]connector.FieldClass) {
	a.classes.declare(id, key, classes)
}
