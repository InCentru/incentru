// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package doing shares work in progress between processes using the same state
// directory. Only the writer holds the lock. A process exit releases it even
// when the writer never got to End.
package doing

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/i18n"
)

// settle is the shortest wait between two answers to the same page.
const settle = time.Second

const (
	List         = "list"
	Search       = "search"
	Ask          = "ask"
	Test         = "test"
	Sample       = "sample"
	File         = "file"
	Plan         = "plan"
	Task         = "task"
	Undo         = "undo"
	Call         = "call"
	Install      = "install"
	Integrations = "integrations"
	Update       = "update"
	Check        = "check"
)

// Work contains only names from setup, never arguments, answers or diagnostics.
// Query is reserved for words the person typed in Find.
type Work struct {
	Kind, System, Name, Query string
	Tool, Task                string
	Automatic                 bool
	// Rows says the count is of rows, each of which has steps of its own.
	Rows bool
}

type record struct {
	Work
	Since        time.Time
	Step         string
	Count, Total int
	// Titles are the translations of Name and Step an integration brings, by language and text.
	Titles map[string]string `json:",omitempty"`
}

func (r record) stoppable() bool {
	switch r.Kind {
	case List, Search, Ask, Test, Sample, File:
		return true
	}
	return false
}

// ErrStopped is why the context of work ended that a person stopped, as opposed to a program that
// closed or a time that ran out.
var ErrStopped = errors.New("stopped by the person")

// Stopped reports whether a person stopped the work ctx belongs to.
func Stopped(ctx context.Context) bool { return errors.Is(context.Cause(ctx), ErrStopped) }

type key struct{}
type automaticKey struct{}

// Automatic marks background checks that also run at a person's request.
func Automatic(ctx context.Context) context.Context {
	return context.WithValue(ctx, automaticKey{}, true)
}

// Job belongs to the operation that started it. Nested calls share the outer
// operation's context and get a nil job, whose methods do nothing.
type Job struct {
	dir    string
	r      record
	cancel context.CancelFunc
	mu     sync.Mutex
	ended  bool
}

// Current is the job ctx belongs to, or nil. Work that goes on after the job it came from ended is
// work of its own.
func Current(ctx context.Context) *Job {
	j, _ := ctx.Value(key{}).(*Job)
	if j == nil {
		return nil
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.ended {
		return nil
	}
	return j
}

// Start is best effort. A failure to show work must not prevent it.
func Start(ctx context.Context, state string, w Work) (context.Context, *Job) {
	if state == "" || Current(ctx) != nil {
		return ctx, nil
	}
	dir := filepath.Join(state, "doing", rand.Text())
	if os.MkdirAll(dir, 0700) != nil {
		return ctx, nil
	}
	unlock, err := fileutil.TryLock(filepath.Join(dir, "lock"))
	if err != nil {
		return ctx, nil
	}
	if ctx.Value(automaticKey{}) == true {
		w.Automatic = true
	}
	j := &Job{dir: dir, r: record{Work: w, Since: time.Now().UTC()}}
	j.publish()
	var cancel context.CancelCauseFunc
	if j.r.stoppable() {
		ctx, cancel = context.WithCancelCause(ctx)
		go watch(ctx, dir, cancel)
	}
	j.cancel = func() {
		if cancel != nil {
			cancel(nil)
		}
		unlock()
		clean(dir)
	}
	return context.WithValue(ctx, key{}, j), j
}

func watch(ctx context.Context, dir string, cancel context.CancelCauseFunc) {
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if _, err := os.Stat(filepath.Join(dir, "stop")); err == nil {
				cancel(ErrStopped)
				return
			}
		}
	}
}

func (j *Job) End() {
	if j == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if !j.ended {
		j.ended = true
		j.cancel()
	}
}

// Progress counts only observed items. Zero total means it is unknown.
func (j *Job) Progress(count, total int) {
	if j != nil {
		j.mu.Lock()
		defer j.mu.Unlock()
		j.r.Count, j.r.Total = count, total
		j.publish()
	}
}

func (j *Job) Step(system, step string, count, total int) {
	j.TaskStep(system, step, count, total, nil)
}

// TaskStep keeps the module's translations of the two titles so another process
// can show them in its own language without loading the integration.
func (j *Job) TaskStep(system, step string, count, total int, mod *contract.Module) {
	if j == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.r.System, j.r.Step = system, step
	if !j.r.Rows {
		j.r.Count, j.r.Total = count, total
	}
	j.r.Titles = nil
	if mod != nil {
		for _, lang := range i18n.Supported() {
			for _, text := range []string{j.r.Name, step} {
				if tr := mod.T(lang, text); tr != text {
					if j.r.Titles == nil {
						j.r.Titles = map[string]string{}
					}
					j.r.Titles[lang+"\x00"+text] = tr
				}
			}
		}
	}
	j.publish()
}

// The record only matters while the writer lives. Publish atomically without
// waiting for a disk sync on every page of a list.
func (j *Job) publish() {
	if j.ended {
		return
	}
	b, _ := json.Marshal(j.r)
	tmp := filepath.Join(j.dir, "new")
	if os.WriteFile(tmp, b, 0600) == nil {
		_ = os.Rename(tmp, filepath.Join(j.dir, "work"))
	}
}

func clean(dir string) {
	for _, name := range []string{"work", "new", "stop", "lock"} {
		_ = os.Remove(filepath.Join(dir, name))
	}
	_ = os.Remove(dir)
}

var idPattern = regexp.MustCompile(`^[A-Z2-7]{26}$`)

func read(dir string) (record, bool) {
	var r record
	b, err := os.ReadFile(filepath.Join(dir, "work"))
	if err != nil || json.Unmarshal(b, &r) != nil {
		return r, false
	}
	unlock, err := fileutil.TryLock(filepath.Join(dir, "lock"))
	if err == nil {
		unlock()
		clean(dir)
	}
	return r, errors.Is(err, fileutil.ErrLocked)
}

// Stop only signals a live, cancellable read. An id is never reused.
func Stop(state, id string) bool {
	if !idPattern.MatchString(id) {
		return false
	}
	dir := filepath.Join(state, "doing", id)
	r, ok := read(dir)
	return ok && r.stoppable() && os.WriteFile(filepath.Join(dir, "stop"), nil, 0600) == nil
}

// Snapshot returns the live work and a revision of it. Given the revision of the answer before, it
// waits up to 20 seconds for live work, the activity log or one of the files in changes to change,
// and at least settle, so that a page following fast progress asks once a second.
// The revision also covers the directory, so a short job between reads wakes a waiter.
func Snapshot(ctx context.Context, state, after string, changes ...string) ([]Entry, string) {
	tick := time.NewTicker(350 * time.Millisecond)
	defer tick.Stop()
	limit := time.NewTimer(20 * time.Second)
	defer limit.Stop()
	if after != "" {
		select {
		case <-ctx.Done():
		case <-time.After(settle):
		}
	}
	for {
		now := []Entry{}
		root := filepath.Join(state, "doing")
		dirs, _ := os.ReadDir(root)
		for _, d := range dirs {
			if !d.IsDir() || !idPattern.MatchString(d.Name()) {
				continue
			}
			if r, ok := read(filepath.Join(root, d.Name())); ok {
				now = append(now, r.entry(d.Name(), i18n.From(ctx)))
			}
		}
		slices.SortStableFunc(now, func(a, b Entry) int { return a.Since.Compare(b.Since) })
		h := sha256.New()
		_ = json.NewEncoder(h).Encode(now)
		for _, path := range append([]string{root, filepath.Join(state, activity.File)}, changes...) {
			if st, err := os.Stat(path); err == nil {
				fmt.Fprintln(h, st.ModTime().UnixNano(), st.Size())
			}
		}
		revision := fmt.Sprintf("%x", h.Sum(nil))
		if revision != after {
			return now, revision
		}
		select {
		case <-ctx.Done():
			return now, revision
		case <-limit.C:
			return now, revision
		case <-tick.C:
		}
	}
}
