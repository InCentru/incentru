// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package activity keeps a local log of what AI tools asked this machine to do: which tool, which
// connection and action, whether it was a change, and how many values were hidden. It holds names
// and counts only, never inputs, outputs or values. `incentru mcp` writes it and the Client reads it.
package activity

import (
	"bufio"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/chain"
)

// File is the log's name in the state directory.
const File = "activity.log"

// MaxSize is the size at which the log moves to File+".1" and starts afresh.
const MaxSize = 1 << 20

// Entry is one call an AI tool made. Its link ties it to the entry before, so a changed entry
// shows (see package chain).
type Entry struct {
	chain.Link
	Time       time.Time `json:"time"`
	Tool       string    `json:"tool"`
	Connection string    `json:"connection,omitempty"`
	Action     string    `json:"action,omitempty"`
	Change     bool      `json:"change,omitempty"`
	DryRun     bool      `json:"dry_run,omitempty"`
	OK         bool      `json:"ok"`
	// Refused is set when incentru did not run the call because it would have carried values to
	// a connection they did not come from.
	Refused bool `json:"refused,omitempty"`
	Hidden  int  `json:"hidden,omitempty"`
	// Texts is how many of the hidden values are free texts held back whole.
	Texts int `json:"texts,omitempty"`
	// Reveal is set when the person was shown values for real: "session" for an AI session's
	// calls, "text" for a pasted text filled in.
	Reveal string `json:"reveal,omitempty"`
	// Revealed is how many distinct values were shown, never the values.
	Revealed int `json:"revealed,omitempty"`
}

// Recorder appends entries to the log in Dir.
type Recorder struct {
	Dir string
	mu  sync.Mutex
}

// Record appends e as one JSON line, linked to the line before it.
func (r *Recorder) Record(e Entry) error {
	if e.Time.IsZero() {
		e.Time = time.Now()
	}
	e.Tool = ToolName(e.Tool)
	e.Connection, e.Action = clip(e.Connection), clip(e.Action)
	r.mu.Lock()
	defer r.mu.Unlock()
	return chain.Append(filepath.Join(r.Dir, File), MaxSize, &e)
}

// ToolName is an AI tool's self-reported name as the log keeps it: printable ASCII, at most 64
// characters, or "unknown".
func ToolName(name string) string {
	if s := clip(name); s != "" {
		return s
	}
	return "unknown"
}

// clip keeps a name the log records short and on one line: printable ASCII, at most 64
// characters. Connection names come from the AI tool's arguments, so they are clipped too.
func clip(name string) string {
	var b strings.Builder
	for _, c := range name {
		if c >= 0x20 && c < 0x7f {
			b.WriteRune(c)
		}
		if b.Len() == 64 {
			break
		}
	}
	return strings.TrimSpace(b.String())
}

// Read returns the entries in dir's log from since on, oldest first. A line it cannot read is
// skipped; a missing log is no entries.
func Read(dir string, since time.Time) ([]Entry, error) {
	var out []Entry
	for _, name := range []string{File + ".1", File} {
		f, err := os.Open(filepath.Join(dir, name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 4096), 64<<10)
		for sc.Scan() {
			var e Entry
			if json.Unmarshal(sc.Bytes(), &e) != nil || e.Time.Before(since) {
				continue
			}
			out = append(out, e)
		}
		f.Close()
	}
	return out, nil
}

// Summary is a count of entries.
type Summary struct {
	Requests int `json:"requests"`
	Changes  int `json:"changes"`
	Hidden   int `json:"hidden"`
	Texts    int `json:"texts"`
	// Reveals counts the entries where values were shown for real, and Revealed the values in them.
	// Those entries are not counted as requests or changes.
	Reveals  int           `json:"reveals"`
	Revealed int           `json:"revealed"`
	Tools    []ToolSummary `json:"tools"`
}

// ToolSummary is one AI tool's share of a Summary.
type ToolSummary struct {
	Tool     string    `json:"tool"`
	Requests int       `json:"requests"`
	Changes  int       `json:"changes"`
	Last     time.Time `json:"last"`
}

// Summarise counts entries, per tool too; tools come most recent first.
func Summarise(entries []Entry) Summary {
	s := Summary{Tools: []ToolSummary{}}
	idx := map[string]int{}
	for _, e := range entries {
		if e.Reveal != "" {
			s.Reveals++
			s.Revealed += e.Revealed
			continue
		}
		s.Requests++
		s.Hidden += e.Hidden
		s.Texts += e.Texts
		i, ok := idx[e.Tool]
		if !ok {
			i = len(s.Tools)
			idx[e.Tool] = i
			s.Tools = append(s.Tools, ToolSummary{Tool: e.Tool})
		}
		t := &s.Tools[i]
		t.Requests++
		if e.Change && !e.DryRun {
			s.Changes++
			t.Changes++
		}
		if e.Time.After(t.Last) {
			t.Last = e.Time
		}
	}
	sort.SliceStable(s.Tools, func(a, b int) bool { return s.Tools[a].Last.After(s.Tools[b].Last) })
	return s
}

// Describe says what one line of the log records, for a person checking it: its time, tool,
// connection and action. Names and counts only.
func Describe(line []byte) string {
	var e Entry
	if json.Unmarshal(line, &e) != nil {
		return "a line that cannot be read"
	}
	parts := []string{e.Time.UTC().Format("2006-01-02 15:04 UTC"), e.Tool}
	switch {
	case e.Reveal != "":
		parts = append(parts, "reveal")
	default:
		if what := strings.TrimSpace(e.Connection + " " + e.Action); what != "" {
			parts = append(parts, what)
		}
	}
	return strings.Join(parts, ", ")
}
