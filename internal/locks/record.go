// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package locks

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/InCentru/incentru/internal/chain"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// RefusalsFile records every refused attempt to loosen a lock, one JSON object per line.
const RefusalsFile = "lock-refusals.jsonl"

const (
	maxRecordSize = 1 << 20   // the record rotates to .1 past this
	maxPending    = 64        // refusals kept for the control plane while there is no stream
	quietWindow   = time.Hour // an identical refusal with no task is recorded once per window
	maxSeen       = 1024      // refusals remembered for the quiet window
	maxWhat       = 512       // bytes of What kept: it can name what the control plane sent
)

// Refusal is one refused attempt. What is safe to show: it never holds a secret value.
type Refusal struct {
	Lock    string `json:"lock"`
	What    string `json:"what"`
	TaskID  string `json:"task_id,omitempty"`
	Attempt uint32 `json:"attempt,omitempty"`
}

// Recorder records refusals three ways: a warning in the log, a line in the state directory's
// record, and a LockRefused message to the control plane.
type Recorder struct {
	log  *slog.Logger
	path string // "" keeps no record file
	now  func() time.Time

	mu      sync.Mutex
	send    func(*agentv2.LockRefused) bool
	pending []*agentv2.LockRefused
	seen    map[Refusal]time.Time
}

// NewRecorder records into stateDir; "" logs only.
func NewRecorder(stateDir string, log *slog.Logger) *Recorder {
	if log == nil {
		log = slog.Default()
	}
	r := &Recorder{log: log, now: time.Now, seen: map[Refusal]time.Time{}}
	if stateDir != "" {
		r.path = filepath.Join(stateDir, RefusalsFile)
	}
	return r
}

// SetSend gives the recorder the way to the control plane; send reports false when there is no
// stream, and the refusal is kept for Flush.
func (r *Recorder) SetSend(send func(*agentv2.LockRefused) bool) {
	r.mu.Lock()
	r.send = send
	r.mu.Unlock()
}

// Record records one refused attempt.
func (r *Recorder) Record(f Refusal) {
	f.What = clip(f.What, maxWhat)
	now := r.now()
	r.mu.Lock()
	if f.TaskID == "" {
		if last, ok := r.seen[f]; ok && now.Sub(last) < quietWindow {
			r.mu.Unlock()
			return
		}
		if len(r.seen) >= maxSeen {
			// What can name a recipient the control plane chose, so distinct refusals are
			// unbounded: forget the quiet ones, or all, rather than grow.
			for k, at := range r.seen {
				if now.Sub(at) >= quietWindow {
					delete(r.seen, k)
				}
			}
			if len(r.seen) >= maxSeen {
				clear(r.seen)
			}
		}
		r.seen[f] = now
	}
	r.mu.Unlock()

	r.log.Warn("refused: this node's owner locked it", "lock", f.Lock, "what", f.What, "task_id", f.TaskID, "attempt", f.Attempt)
	r.append(f, now)
	m := &agentv2.LockRefused{Lock: f.Lock, What: f.What, TaskId: f.TaskID, Attempt: f.Attempt, AtUnixMs: uint64(now.UnixMilli())}
	r.mu.Lock()
	send := r.send
	r.mu.Unlock()
	if send != nil && send(m) {
		return
	}
	r.mu.Lock()
	r.pending = append(r.pending, m)
	if len(r.pending) > maxPending {
		r.pending = r.pending[len(r.pending)-maxPending:]
	}
	r.mu.Unlock()
}

// Flush sends the refusals kept while there was no stream; the agent calls it after Welcome.
func (r *Recorder) Flush() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.send == nil {
		return
	}
	for len(r.pending) > 0 && r.send(r.pending[0]) {
		r.pending = r.pending[1:]
	}
}

func (r *Recorder) append(f Refusal, at time.Time) {
	if r.path == "" {
		return
	}
	line := refusalLine{At: at.UTC().Format(time.RFC3339Nano), Refusal: f}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := chain.Append(r.path, maxRecordSize, &line); err != nil {
		r.log.Warn("the lock refusal record cannot be written", "problem", err)
	}
}

// refusalLine is one line of the record, linked to the line before it (see package chain).
type refusalLine struct {
	chain.Link
	At string `json:"at"`
	Refusal
}

// NewRecord is the note at the start of a refusal record.
type NewRecord struct {
	chain.Link
	At      time.Time     `json:"at"`
	Restart chain.Restart `json:"restart"`
}

// RecordedRefusal holds a refusal or the note that started the record.
type RecordedRefusal struct {
	Restart *chain.Restart `json:"restart,omitempty"`
	At      time.Time      `json:"at"`
	Refusal
}

// ReadRefusals returns the refusals recorded in stateDir from since on, oldest first, the moved
// file's included. A line it cannot read is skipped; no record is no refusals.
func ReadRefusals(stateDir string, since time.Time) ([]RecordedRefusal, error) {
	var out []RecordedRefusal
	for _, name := range []string{RefusalsFile + ".1", RefusalsFile} {
		raw, err := os.ReadFile(filepath.Join(stateDir, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, line := range bytes.Split(raw, []byte("\n")) {
			var r RecordedRefusal
			if len(line) == 0 || json.Unmarshal(line, &r) != nil || r.At.Before(since) {
				continue
			}
			out = append(out, r)
		}
	}
	return out, nil
}

// clip shortens s to at most n bytes, on a character boundary, marking the cut with "…".
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n - len("…")
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

// DescribeRefusal says what one line of the record holds, for a person checking it: its time,
// the lock, and what was refused, shortened.
func DescribeRefusal(line []byte) string {
	var r RecordedRefusal
	if json.Unmarshal(line, &r) != nil {
		return "a line that cannot be read"
	}
	if r.Restart != nil {
		return r.At.UTC().Format("2006-01-02 15:04 UTC") + ", " + r.Restart.String()
	}
	return r.At.UTC().Format("2006-01-02 15:04 UTC") + ", lock " + r.Lock + ", " + clip(r.What, 80)
}
