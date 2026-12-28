// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package siem

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/chain"
	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/named"
)

// Cursor is the last entry sent. A follower that starts from a cursor sends what came after it,
// and raises an alert when the log no longer follows on from it.
type Cursor struct {
	// Seq is the last entry sent, and Hash the hash of its line; Hash may be empty when only
	// the number is known.
	Seq  uint64 `json:"seq"`
	Hash string `json:"hash,omitempty"`
	// Loose is how many lines without a number that come after Seq were sent too.
	Loose int `json:"loose,omitempty"`
}

// ReadCursor reads a cursor file. A missing file is the zero cursor: send everything.
func ReadCursor(path string) (Cursor, error) {
	var c Cursor
	b, err := named.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("%s is not a cursor: %v", path, err)
	}
	return c, nil
}

// WriteCursor replaces the cursor file.
func WriteCursor(path string, c Cursor) error {
	b, _ := json.Marshal(c)
	return named.ReplaceFile(path, append(b, '\n'), 0o600)
}

// Follower sends the entries of an activity log to a sink, each once, in order.
type Follower struct {
	// Path is the log's path; its rotated half, Path+".1", is read first.
	Path   string
	Format Format
	// Host names this machine in the events.
	Host string
	Out  Sink
	// From is where to start. Run moves it on as entries are sent.
	From Cursor
	// CursorFile, when set, keeps From between runs: it is written after each pass that sent
	// something.
	CursorFile string
	// Interval is how often Run looks for new entries; 2 seconds when 0.
	Interval time.Duration
	// Alertf, when set, is told about each alert as it is raised.
	Alertf func(Alert)
	// Alerts counts the alerts raised.
	Alerts int

	// retry is set by Run: a failed send waits and is tried again instead of ending the pass.
	retry bool
}

// Once sends what the log holds after From and returns. It stops at the first event that cannot
// be sent.
func (f *Follower) Once(ctx context.Context) error {
	return f.pass(ctx)
}

// Run sends what the log holds after From, then keeps sending new entries as they are written,
// until ctx ends. A send that fails is tried again, waiting longer each time up to a minute; no
// entry is skipped. It returns nil when ctx ends.
func (f *Follower) Run(ctx context.Context) error {
	f.retry = true
	interval := f.Interval
	if interval <= 0 {
		interval = 2 * time.Second
	}
	var seen [2]fileState
	for first := true; ; first = false {
		now := [2]fileState{statFile(f.Path + ".1"), statFile(f.Path)}
		if first || now != seen {
			if err := f.pass(ctx); err != nil {
				if ctx.Err() != nil {
					return nil
				}
				return err
			}
			seen = now
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(interval):
		}
	}
}

type fileState struct {
	size int64
	mod  time.Time
}

func statFile(path string) fileState {
	st, err := os.Stat(path)
	if err != nil {
		return fileState{}
	}
	return fileState{st.Size(), st.ModTime()}
}

// pass reads the log once and sends what comes after From.
func (f *Follower) pass(ctx context.Context) error {
	var lines [][]byte
	// Collect under the log's lock and send after it is released, so a slow sink never holds
	// up the calls that write the log.
	if err := chain.Lines(f.Path, func(_ string, _ int, line []byte) { lines = append(lines, line) }); err != nil {
		return err
	}
	lines, err := f.history(lines)
	if err != nil {
		return err
	}
	start := f.From
	err = f.send(ctx, lines)
	if err == nil && f.From.Seq > 0 && !f.anchored(lines) {
		// Nothing the log holds comes at or after the last entry sent: it was cut or replaced.
		last := lastSeq(lines)
		a := Alert{After: f.From.Seq}
		if last == 0 {
			a.Problem = fmt.Sprintf("The activity log holds no entries, but entry %d was already sent: it was removed or replaced.", f.From.Seq)
		} else {
			a.Problem = fmt.Sprintf("The activity log ends at entry %d, but entry %d was already sent: it was cut or replaced.", last, f.From.Seq)
		}
		f.From = Cursor{}
		if err = f.emit(ctx, f.Format.Alert(a, f.Host), &a); err == nil {
			err = f.send(ctx, lines)
		}
	}
	if f.CursorFile != "" && f.From != start {
		if werr := WriteCursor(f.CursorFile, f.From); werr != nil {
			err = errors.Join(err, fmt.Errorf("saving the cursor: %w", werr))
		}
	}
	return err
}

// history walks back through restart notes until it reaches the cursor.
// Only the first line of a record can name an older pair of files.
func (f *Follower) history(lines [][]byte) ([][]byte, error) {
	seen := map[string]bool{}
	var parts [][][]byte
	for len(lines) > 0 {
		parts = append(parts, lines)
		var first struct {
			chain.Link
			Restart *chain.Restart `json:"restart"`
		}
		if json.Unmarshal(lines[0], &first) != nil || first.Restart == nil || first.Seq == 0 {
			break
		}
		if f.From.Seq >= first.Seq && (f.From.Hash == "" || cursorIndex(lines, f.From) >= 0) {
			break
		}
		name := strings.TrimSuffix(first.Restart.File, ".1")
		if seen[name] || !chain.IsArchive(filepath.Base(f.Path), name) {
			break
		}
		seen[name] = true
		old, err := chain.ArchiveLines(f.Path, name)
		if errors.Is(err, fileutil.ErrNotOwn) {
			break // not a file incentru kept: what it held counts as missing
		}
		if err != nil {
			return nil, err
		}
		lines = old
	}
	if len(parts) == 1 {
		return parts[0], nil
	}
	slices.Reverse(parts)
	all := slices.Concat(parts...)
	if f.From.Hash != "" && cursorIndex(all, f.From) < 0 && f.From.Seq >= firstSeq(parts[len(parts)-1]) {
		// No file holds the last entry sent as it was sent, and its number is in the current
		// log: it was changed there. An older file can hold the same number once more.
		return parts[len(parts)-1], nil
	}
	return all, nil
}

func firstSeq(lines [][]byte) uint64 {
	var l chain.Link
	_ = json.Unmarshal(lines[0], &l)
	return l.Seq
}

// cursorIndex finds the line c names by its hash: a number can occur twice when the numbering
// has restarted.
func cursorIndex(lines [][]byte, c Cursor) int {
	for i, line := range lines {
		if chain.Hash(line) == c.Hash {
			return i
		}
	}
	return -1
}

// anchored reports whether the log holds an entry at or after From.
func (f *Follower) anchored(lines [][]byte) bool { return lastSeq(lines) >= f.From.Seq }

func lastSeq(lines [][]byte) uint64 {
	var last uint64
	for _, line := range lines {
		var l chain.Link
		if json.Unmarshal(line, &l) == nil && l.Seq > last {
			last = l.Seq
		}
	}
	return last
}

// send sends the lines that come after From, with an alert before each line that does not
// follow on from the one before it, and moves From on.
func (f *Follower) send(ctx context.Context, lines [][]byte) error {
	if f.From.Hash != "" {
		if i := cursorIndex(lines, f.From); i >= 0 {
			lines = lines[i:]
		}
	}
	started := f.From.Seq == 0 // past the last entry sent
	numbered := false
	loose := 0 // lines without a number since the last entry sent
	// A run of unreadable lines needs only one look ahead.
	var unreadableUntil int
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		var l chain.Link
		readable := json.Unmarshal(line, &l) == nil
		if !readable && i >= unreadableUntil && !json.Valid(line) {
			// A partial write is harmless only if the next whole line
			// still links to the last entry sent. Wait at end of file.
			j := i + 1
			for j < len(lines) && !json.Valid(lines[j]) {
				j++
			}
			unreadableUntil = j
			if j == len(lines) {
				break
			}
			var next chain.Link
			if json.Unmarshal(lines[j], &next) == nil && next.Follows(chain.Head{Seq: f.From.Seq, Hash: f.From.Hash}) {
				i = j - 1
				continue
			}
		}
		if !started {
			if !readable || l.Seq < f.From.Seq {
				continue
			}
			started = true
			if l.Seq == f.From.Seq {
				// The last entry sent: check it is still the line that was sent.
				numbered = true
				if h := chain.Hash(line); f.From.Hash != h {
					if f.From.Hash != "" {
						a := Alert{Seq: l.Seq, Problem: "changed after it was sent"}
						if err := f.emit(ctx, f.Format.Alert(a, f.Host), &a); err != nil {
							return err
						}
					}
					f.From.Hash = h
				}
				continue
			}
		}
		restarted := readable && l.Seq == 1 && l.Prev == "" && f.From.Seq > 0
		if !readable || l.Seq <= f.From.Seq && !restarted {
			// A line out of place: sent once, counted so a later pass does not send it again.
			loose++
			if loose <= f.From.Loose {
				continue
			}
			a := &Alert{After: f.From.Seq}
			switch {
			case !readable && f.From.Seq == 0:
				a.Problem = "A line before the first entry cannot be read."
			case !readable:
				a.Problem = fmt.Sprintf("A line after entry %d cannot be read.", f.From.Seq)
			case l.Seq > 0:
				a.Seq, a.Problem = l.Seq, fmt.Sprintf("comes after entry %d: the numbering went back", f.From.Seq)
			case numbered:
				a.Problem = fmt.Sprintf("A line after entry %d has no entry number.", f.From.Seq)
			default:
				a = nil // written before the log numbered its entries
			}
			if a != nil {
				if err := f.emit(ctx, f.Format.Alert(*a, f.Host), a); err != nil {
					return err
				}
			}
			if err := f.emit(ctx, f.Format.Entry(line, f.Host), nil); err != nil {
				return err
			}
			f.From.Loose++
			continue
		}
		// A new entry.
		if f.From.Seq > 0 {
			var problem string
			switch {
			case restarted:
				problem = fmt.Sprintf("comes after entry %d: the numbering went back", f.From.Seq)
			case l.Seq > f.From.Seq+1:
				problem = fmt.Sprintf("comes after entry %d: the entries between are missing, removed or rotated out before they were sent", f.From.Seq)
			case f.From.Hash != "" && l.Prev != f.From.Hash:
				problem = fmt.Sprintf("does not follow entry %d: one of the two was changed", f.From.Seq)
			}
			if problem != "" {
				a := Alert{Seq: l.Seq, After: f.From.Seq, Problem: problem}
				if err := f.emit(ctx, f.Format.Alert(a, f.Host), &a); err != nil {
					return err
				}
			}
		}
		if err := f.emit(ctx, f.Format.Entry(line, f.Host), nil); err != nil {
			return err
		}
		numbered = true
		f.From = Cursor{Seq: l.Seq, Hash: chain.Hash(line)}
		loose = 0
	}
	return nil
}

// emit sends one event; a is the alert it carries, if any. In Run a failed send is tried again
// until it goes through or ctx ends.
func (f *Follower) emit(ctx context.Context, ev Event, a *Alert) error {
	if a != nil {
		f.Alerts++
		if f.Alertf != nil {
			f.Alertf(*a)
		}
	}
	wait := time.Second
	for {
		err := f.Out.Send(ev)
		if err == nil || !f.retry {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
		wait = min(2*wait, time.Minute)
	}
}
