// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/rules"
)

// The kinds of comparison.
const (
	// BesideFile compares the file the script wrote with the table the task gives.
	BesideFile = "file"
	// BesideChange compares what the script changed between two reads with what the task would
	// have changed.
	BesideChange = "change"
)

// The states of a comparison.
const (
	BesideReading  = "reading"  // what the task would touch is being read, before the script runs
	BesideWaiting  = "waiting"  // the script can run now
	BesideChecking = "checking" // what the script gave or left is being compared
	BesideDone     = "done"
	BesideFailed   = "failed"
)

// What a person says of differences that look alike.
const (
	BesideFine = "fine" // they count as the same
	BesideFix  = "fix"  // the task is to do it like the script
)

const (
	besideDir = "beside"
	// BesideKept is how long the values that were read are kept.
	BesideKept = 7 * 24 * time.Hour
	// besidePast is how many comparisons of a task are kept as counts.
	besidePast = 50
	// besideOld is how old a Before is once everything that changed since is a lot to put down to
	// the script.
	besideOld = 24 * time.Hour
)

// Beside is a comparison of a task with the script it replaces.
type Beside struct {
	ID    string `json:"id"`
	Task  string `json:"task"`
	Kind  string `json:"kind"`
	State string `json:"state"`
	// Error says why a comparison failed.
	Error *i18n.Msg `json:"error,omitempty"`
	// File is the name of the script's file.
	File string `json:"file,omitempty"`
	// By is the task's column that names a row, and Columns the task's column for each of the
	// script's that has one.
	By      string            `json:"by,omitempty"`
	Columns map[string]string `json:"columns,omitempty"`
	// ScriptColumns and TaskColumns are all the columns of the two, those of the task once it was
	// checked.
	ScriptColumns []string `json:"script_columns,omitempty"`
	TaskColumns   []string `json:"task_columns,omitempty"`
	Sheet         string   `json:"sheet,omitempty"`
	// ScriptOnly and TaskOnly are the columns that only one of the two has: they aren't compared.
	ScriptOnly []string `json:"script_only,omitempty"`
	TaskOnly   []string `json:"task_only,omitempty"`

	// ScriptAt distinguishes a nightly comparison from one started by hand.
	ScriptAt   time.Time `json:"script_at,omitzero"`
	Started    time.Time `json:"started"`
	BeforeDone time.Time `json:"before_done,omitzero"`
	AfterStart time.Time `json:"after_start,omitzero"`
	Finished   time.Time `json:"finished,omitzero"`

	Verdict string `json:"verdict,omitempty"`
	// Why says what got in the way of the comparison, when the verdict is BesideUnsure.
	Why []i18n.Msg `json:"why,omitempty"`
	// Notes say what else there is to know about it.
	Notes []i18n.Msg `json:"notes,omitempty"`
	BesideCounts
	// ByScript are the changes the script made as the task would have, and ByTask those the task
	// would make.
	ByScript Kinds         `json:"by_script,omitzero"`
	ByTask   Kinds         `json:"by_task,omitzero"`
	Groups   []BesideGroup `json:"groups,omitempty"`
	// Marks has a letter for each thing, in their order, followed by a number where several in a
	// row have the same one.
	Marks string `json:"marks,omitempty"`
	// Current says the task is still as it was when it was compared.
	Current bool `json:"current,omitempty"`
}

// Over says nothing more happens to the comparison by itself.
func (b *Beside) Over() bool { return b.State == BesideDone || b.State == BesideFailed }

// besideHead is a comparison as it is kept.
type besideHead struct {
	Beside
	// Sum is the task's file as it was at the start.
	Sum string `json:"sum"`
	// Raw are the marks before what the person said is fine, and Into the group of each number
	// that the rows kept have.
	Raw  string `json:"raw,omitempty"`
	Into []int  `json:"into,omitempty"`
	Rows int    `json:"rows,omitempty"`
	// Given is how many rows of the script's file are kept.
	Given  int               `json:"given,omitempty"`
	Change *besideChangeHead `json:"change,omitempty"`
	// Who asked for it. Nobody else gets it while incentru has rules.
	Who rules.Caller `json:"who,omitzero"`
}

// BesidePast is a comparison of a task as it is remembered: how it ended, without a value.
type BesidePast struct {
	ID       string    `json:"id"`
	Kind     string    `json:"kind"`
	At       time.Time `json:"at"`
	ScriptAt time.Time `json:"script_at,omitzero"`
	Missed   *i18n.Msg `json:"missed,omitempty"`
	Verdict  string    `json:"verdict"`
	BesideCounts
	// Sum is the task's file as it was compared.
	Sum string `json:"sum,omitempty"`
}

// besideNote is what is remembered of a task's comparisons when their values are gone.
type besideNote struct {
	By      string            `json:"by,omitempty"`
	Columns map[string]string `json:"columns,omitempty"`
	Choices map[string]string `json:"choices,omitempty"`
	Past    []BesidePast      `json:"past,omitempty"`
}

// inARow is how many of the latest comparisons agreed with the task as it is now. One that something
// got in the way of, or that had nothing to compare, says nothing either way.
func (n *besideNote) inARow(sum string) int {
	count := 0
	for _, p := range slices.Backward(n.Past) {
		switch {
		case p.Verdict == BesideUnsure, p.Verdict == BesideNothing:
			continue
		case p.Sum != sum, p.Verdict != BesideSame:
			return count
		}
		count++
	}
	return count
}

// besideFiles keep the parts of a comparison, each sealed under its own name.
type besideFiles struct{ s *Store }

var (
	besideID   = regexp.MustCompile(`^[a-f0-9]{16}$`)
	besideName = regexp.MustCompile(`^[a-z0-9-]+$`)
)

func newBesideID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (s *Store) besideRoot() string { return filepath.Join(s.State, Dir, besideDir) }

func (f besideFiles) dir(id string) string { return filepath.Join(f.s.besideRoot(), id) }

func besideSeal(id, name string) string { return "incentru-task-beside:" + id + "/" + name }

func (f besideFiles) write(id, name string, v any) error {
	if !besideID.MatchString(id) || !besideName.MatchString(name) {
		return fmt.Errorf("bad comparison %q", id)
	}
	b, err := zipped(v)
	if err != nil {
		return err
	}
	ref, err := f.s.Env.Put(besideSeal(id, name), string(b))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(f.dir(id), 0o700); err != nil {
		return err
	}
	return fileutil.WriteAtomic(f.dir(id), name, []byte(ref), 0o600)
}

func (f besideFiles) read(id, name string, v any) error {
	if !besideID.MatchString(id) || !besideName.MatchString(name) {
		return fmt.Errorf("comparison %q: %w", id, ErrNotFound)
	}
	b, err := os.ReadFile(filepath.Join(f.dir(id), name))
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("comparison %q: %w", id, ErrNotFound)
	}
	if err != nil {
		return err
	}
	sealed, plain, err := f.s.Env.Get(strings.TrimSpace(string(b)))
	if err != nil {
		return err
	}
	if sealed != besideSeal(id, name) {
		return errors.New("the file belongs elsewhere")
	}
	return unzipped([]byte(plain), v)
}

func (f besideFiles) drop(id string) {
	if besideID.MatchString(id) {
		_ = os.RemoveAll(f.dir(id))
	}
}

// besideList writes a list of any length in parts.
type besideList[T any] struct {
	files besideFiles
	id    string
	kind  string
	buf   []T
	n     int
}

func (l *besideList[T]) add(v T) error {
	l.buf = append(l.buf, v)
	l.n++
	if len(l.buf) < partRows {
		return nil
	}
	return l.flush()
}

func (l *besideList[T]) flush() error {
	if len(l.buf) == 0 {
		return nil
	}
	err := l.files.write(l.id, l.kind+"-"+strconv.Itoa((l.n-1)/partRows), l.buf)
	l.buf = nil
	return err
}

// eachKept goes through a list of n that a besideList wrote, from the one at from on, until visit
// says stop.
func eachKept[T any](files besideFiles, id, kind string, from, n int, visit func(i int, v T) (bool, error)) error {
	for part := from / partRows; part*partRows < n; part++ {
		var rows []T
		if err := files.read(id, kind+"-"+strconv.Itoa(part), &rows); err != nil {
			return err
		}
		for i, v := range rows {
			at := part*partRows + i
			if at < from {
				continue
			}
			if more, err := visit(at, v); err != nil || !more {
				return err
			}
		}
	}
	return nil
}

func (s *Store) loadBeside(id string) (*besideHead, error) {
	h := &besideHead{}
	if err := (besideFiles{s}).read(id, "head", h); err != nil {
		return nil, err
	}
	return h, nil
}

func (s *Store) saveBeside(h *besideHead) error { return besideFiles{s}.write(h.ID, "head", h) }

// besidesOf are the comparisons that are kept with their values, those of one task or of all, the
// newest first.
func (s *Store) besidesOf(task string) []*besideHead {
	dirs, _ := os.ReadDir(s.besideRoot())
	var out []*besideHead
	for _, d := range dirs {
		if !d.IsDir() || !besideID.MatchString(d.Name()) {
			continue
		}
		if h, err := s.loadBeside(d.Name()); err == nil && (task == "" || h.Task == task) {
			out = append(out, h)
		}
	}
	slices.SortFunc(out, func(a, b *besideHead) int { return b.Started.Compare(a.Started) })
	return out
}

// holdBeside takes the lock a process keeps while it compares a task. The system releases it when
// the process ends, so a comparison that says it is reading while the lock is free was stopped.
func (s *Store) holdBeside(task string, wait time.Duration) (func(), error) {
	if err := os.MkdirAll(s.besideRoot(), 0o700); err != nil {
		return nil, err
	}
	return tryLock(filepath.Join(s.besideRoot(), noteName(task)+".lock"), wait)
}

// dropOldBeside removes the values of comparisons that started long ago. What is remembered of
// them stays.
func (s *Store) dropOldBeside(now time.Time) {
	dirs, _ := os.ReadDir(s.besideRoot())
	for _, d := range dirs {
		if !d.IsDir() || !besideID.MatchString(d.Name()) {
			continue
		}
		h, err := s.loadBeside(d.Name())
		started := time.Time{}
		if err == nil {
			started = h.Started
		} else if i, ierr := d.Info(); ierr == nil {
			started = i.ModTime()
		}
		if now.Sub(started) >= BesideKept {
			besideFiles{s}.drop(d.Name())
		}
	}
}

func (s *Store) besideNote(task string) (besideNote, error) {
	var n besideNote
	err := s.readNote(besideNotes, noteName(task), &n)
	return n, err
}

func (s *Store) editBesideNote(task string, edit func(n *besideNote)) error {
	var n besideNote
	return s.editNote(besideNotes, noteName(task), &n, func() { edit(&n) })
}

// besideNotes is the folder of the notes, apart from that of the values.
const besideNotes = "beside-notes"
