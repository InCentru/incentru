// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package history keeps the node's local copy of run data: one record per sealed task result,
// as ciphertext under the org key. The org key lives in memory only, so a copy of the disk
// reveals nothing, and reading the history needs a connected node that holds the key.
package history

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/fileutil"
)

const (
	// DefaultKeepDays and DefaultMaxBytes are the retention when the node's settings name none.
	DefaultKeepDays = 30
	DefaultMaxBytes = int64(1) << 30
	dayLayout       = "2006-01-02"
	suffix          = ".jsonl"
)

// Record is one task result. Run data in it is sealed: `output` is the skeleton the control plane
// got, with markers, and `sealed` holds the blobs (base64 of the marshalled SealedData).
type Record struct {
	V             int               `json:"v"`
	At            time.Time         `json:"at"`
	TaskID        string            `json:"task_id"`
	Attempt       uint32            `json:"attempt"`
	RunID         string            `json:"run_id,omitempty"`
	StepID        string            `json:"step_id,omitempty"`
	Kind          string            `json:"kind"`
	Outcome       string            `json:"outcome"`
	ErrorCode     string            `json:"error_code,omitempty"`
	DurationMs    uint64            `json:"duration_ms"`
	Branch        string            `json:"branch,omitempty"`
	Count         uint64            `json:"count,omitempty"`
	Output        json.RawMessage   `json:"output,omitempty"`
	Sealed        map[string][]byte `json:"sealed,omitempty"`
	MessageSealed []byte            `json:"message_sealed,omitempty"`
}

// Store is the history directory: one JSONL file per UTC day.
type Store struct {
	dir      string
	keepDays int
	maxBytes int64
	log      *slog.Logger

	mu     sync.Mutex
	day    string
	total  int64 // bytes in the day files, as of the last Prune plus the Adds since
	full   bool
	warned bool
}

// Open opens (and creates) the history in dir. keepDays 0 disables recording: Add does nothing.
// maxBytes 0 means DefaultMaxBytes.
func Open(dir string, keepDays int, maxBytes int64, log *slog.Logger) (*Store, error) {
	if log == nil {
		log = slog.Default()
	}
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}
	s := &Store{dir: dir, keepDays: keepDays, maxBytes: maxBytes, log: log}
	if keepDays <= 0 {
		return s, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, err
	}
	s.Prune(time.Now())
	return s, nil
}

// Enabled reports whether the store records anything.
func (s *Store) Enabled() bool { return s != nil && s.keepDays > 0 }

// Add appends r to the file of its day (r.At, or now when unset).
func (s *Store) Add(r Record) error {
	if !s.Enabled() {
		return nil
	}
	if r.At.IsZero() {
		r.At = time.Now()
	}
	r.At = r.At.UTC()
	r.V = 1
	line, err := json.Marshal(r)
	if err != nil {
		return err
	}
	day := r.At.Format(dayLayout)
	s.mu.Lock()
	changed := day != s.day
	s.mu.Unlock()
	if changed {
		s.Prune(r.At)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.full || s.total+int64(len(line))+1 > s.maxBytes {
		s.full = true
		if !s.warned {
			s.log.Warn("run history is over its size cap; not recording until it shrinks", "dir", s.dir)
			s.warned = true
		}
		return nil
	}
	f, err := os.OpenFile(filepath.Join(s.dir, day+suffix), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	n, err := f.Write(append(line, '\n'))
	s.total += int64(n)
	return errors.Join(err, f.Close())
}

type dayFile struct {
	name string
	day  string
	size int64
}

// files lists the day files, oldest first.
func (s *Store) files() ([]dayFile, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	var out []dayFile
	for _, e := range entries {
		day, ok := strings.CutSuffix(e.Name(), suffix)
		if !ok || e.IsDir() {
			continue
		}
		if _, err := time.Parse(dayLayout, day); err != nil {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, dayFile{name: e.Name(), day: day, size: info.Size()})
	}
	slices.SortFunc(out, func(a, b dayFile) int { return strings.Compare(a.day, b.day) })
	return out, nil
}

// Prune deletes the day files older than keepDays, then the oldest files while the total is over
// maxBytes. It never deletes the file of now's day. While the total stays over the cap, Add
// records nothing.
func (s *Store) Prune(now time.Time) {
	if !s.Enabled() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	today := now.UTC().Format(dayLayout)
	s.day = today
	files, err := s.files()
	if err != nil {
		s.log.Warn("cannot list the run history", "error", err)
		return
	}
	cutoff := now.UTC().AddDate(0, 0, -s.keepDays).Format(dayLayout)
	var total int64
	kept := files[:0]
	for _, f := range files {
		if f.day < cutoff && f.day != today {
			s.remove(f)
			continue
		}
		total += f.size
		kept = append(kept, f)
	}
	for _, f := range kept {
		if total <= s.maxBytes || f.day == today {
			break
		}
		s.remove(f)
		total -= f.size
	}
	s.total, s.full = total, total > s.maxBytes
	if !s.full {
		s.warned = false
	}
}

func (s *Store) remove(f dayFile) {
	if err := os.Remove(filepath.Join(s.dir, f.name)); err != nil && !os.IsNotExist(err) {
		s.log.Warn("cannot delete an old run history file", "file", f.name, "error", err)
	}
}

// scan calls fn for each record, newest file first and, within a file, newest record first.
// fn returns false to stop.
func (s *Store) scan(fn func(Record) bool) error {
	if !s.Enabled() {
		return nil
	}
	s.mu.Lock()
	files, err := s.files()
	s.mu.Unlock()
	if err != nil {
		return err
	}
	for i := len(files) - 1; i >= 0; i-- {
		recs, err := s.read(files[i].name)
		if err != nil {
			return err
		}
		for j := len(recs) - 1; j >= 0; j-- {
			if !fn(recs[j]) {
				return nil
			}
		}
	}
	return nil
}

func (s *Store) read(name string) ([]Record, error) {
	f, err := os.Open(filepath.Join(s.dir, name))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	var out []Record
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 16<<20)
	for sc.Scan() {
		var r Record
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			continue // a torn last line from a crash; skip it
		}
		out = append(out, r)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	return out, nil
}

// Rewrite calls fn for every record, oldest first, and writes back each day file in which fn
// changed a record (it reports true), keeping the records' order. Each file is replaced at once,
// so a crash leaves it as it was or as rewritten. A line that does not parse, such as one torn by
// a crash, is not kept. fn's error stops the rewrite; the files already written stay rewritten.
func (s *Store) Rewrite(fn func(*Record) (bool, error)) error {
	if !s.Enabled() {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	files, err := s.files()
	if err != nil {
		return err
	}
	for _, f := range files {
		recs, err := s.read(f.name)
		if err != nil {
			return err
		}
		changed := false
		for i := range recs {
			c, err := fn(&recs[i])
			if err != nil {
				return err
			}
			changed = changed || c
		}
		if !changed {
			continue
		}
		var data []byte
		for _, r := range recs {
			line, err := json.Marshal(r)
			if err != nil {
				return err
			}
			data = append(append(data, line...), '\n')
		}
		if err := fileutil.WriteAtomic(s.dir, f.name, data, 0o600); err != nil {
			return err
		}
		s.total += int64(len(data)) - f.size
	}
	return nil
}

// Find returns the records of a run, newest first.
func (s *Store) Find(runID string) ([]Record, error) {
	var out []Record
	err := s.scan(func(r Record) bool {
		if r.RunID == runID {
			out = append(out, r)
		}
		return true
	})
	return out, err
}

// Get returns the record of one attempt of a task.
func (s *Store) Get(taskID string, attempt uint32) (Record, bool, error) {
	var found Record
	var ok bool
	err := s.scan(func(r Record) bool {
		if r.TaskID == taskID && r.Attempt == attempt {
			found, ok = r, true
			return false
		}
		return true
	})
	return found, ok, err
}
