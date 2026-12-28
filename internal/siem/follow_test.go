// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package siem

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/chain"
	"github.com/InCentru/incentru/internal/records"
)

// memory is a Sink that keeps what it is sent; it fails while fail is above 0.
type memory struct {
	events []Event
	fail   int
}

func (m *memory) Send(ev Event) error {
	if m.fail > 0 {
		m.fail--
		return errors.New("down")
	}
	m.events = append(m.events, ev)
	return nil
}
func (m *memory) Close() error { return nil }

// seqs lists the entries sent, with 0 for an alert.
func (m *memory) seqs() []uint64 {
	var out []uint64
	for _, ev := range m.events {
		var l struct {
			chain.Link
			Alert string `json:"alert"`
		}
		_ = json.Unmarshal(ev.Data, &l)
		if l.Alert != "" {
			out = append(out, 0)
		} else {
			out = append(out, l.Seq)
		}
	}
	return out
}

func record(t *testing.T, path string, max int64, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		e := &activity.Entry{Tool: "tool-a", Connection: "hr", Action: "find", OK: true, Time: time.Now()}
		if err := chain.Append(path, max, e); err != nil {
			t.Fatal(err)
		}
	}
}

func follower(path, cursor string, out Sink) *Follower {
	f := &Follower{Path: path, Format: JSONL, Host: "h", Out: out, CursorFile: cursor}
	f.From, _ = ReadCursor(cursor)
	return f
}

func eq(a, b []uint64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestFollowFromACursorAcrossRotation(t *testing.T) {
	dir := t.TempDir()
	path, cursor := filepath.Join(dir, activity.File), filepath.Join(dir, "siem.cursor")
	record(t, path, 1500, 3)
	out := &memory{}
	if err := follower(path, cursor, out).Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !eq(out.seqs(), []uint64{1, 2, 3}) {
		t.Fatalf("first run sent %v", out.seqs())
	}
	// More entries, enough to move the log to ".1": a restart sends only those.
	record(t, path, 1500, 8)
	if _, err := os.Stat(path + ".1"); err != nil {
		t.Fatal("no rotation:", err)
	}
	out = &memory{}
	f := follower(path, cursor, out)
	if err := f.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !eq(out.seqs(), []uint64{4, 5, 6, 7, 8, 9, 10, 11}) || f.Alerts != 0 {
		t.Fatalf("second run sent %v, %d alerts", out.seqs(), f.Alerts)
	}
	// Nothing new: nothing sent.
	out = &memory{}
	if err := follower(path, cursor, out).Once(context.Background()); err != nil || len(out.events) != 0 {
		t.Fatalf("third run sent %v, %v", out.seqs(), err)
	}
}

func TestFollowAlerts(t *testing.T) {
	dir := t.TempDir()
	path, cursor := filepath.Join(dir, activity.File), filepath.Join(dir, "siem.cursor")
	record(t, path, activity.MaxSize, 3)
	if err := follower(path, cursor, &memory{}).Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)

	// The last entry sent is changed, then a new entry is written after it.
	os.WriteFile(path, bytes.Replace(raw, []byte(`"seq":3,`), []byte(`"seq":3,"hidden":9,`), 1), 0o600)
	record(t, path, activity.MaxSize, 1)
	out := &memory{}
	f := follower(path, cursor, out)
	var said []string
	f.Alertf = func(a Alert) { said = append(said, a.String()) }
	if err := f.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !eq(out.seqs(), []uint64{0, 4}) || len(said) != 1 || said[0] != "entry 3 changed after it was sent" {
		t.Fatalf("sent %v, said %q", out.seqs(), said)
	}

	// An entry in the middle of what is new is removed.
	record(t, path, activity.MaxSize, 3)
	ls := bytes.SplitAfter(mustRead(t, path), []byte("\n"))
	os.WriteFile(path, bytes.Join(append(ls[:5:5], ls[6:]...), nil), 0o600) // drops entry 6
	out, said = &memory{}, nil
	f = follower(path, cursor, out)
	f.Alertf = func(a Alert) { said = append(said, a.String()) }
	if err := f.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !eq(out.seqs(), []uint64{5, 0, 7}) || len(said) != 1 || !strings.Contains(said[0], "entry 7 comes after entry 5") {
		t.Fatalf("sent %v, said %q", out.seqs(), said)
	}

	// The log is replaced by a shorter one: an alert, then the new log from its start.
	os.Remove(path)
	record(t, path, activity.MaxSize, 2)
	out, said = &memory{}, nil
	f = follower(path, cursor, out)
	f.Alertf = func(a Alert) { said = append(said, a.String()) }
	if err := f.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !eq(out.seqs(), []uint64{0, 1, 2}) || len(said) != 1 || !strings.Contains(said[0], "ends at entry 2, but entry 7 was already sent") {
		t.Fatalf("sent %v, said %q", out.seqs(), said)
	}
}

func TestFollowLinesOutOfPlace(t *testing.T) {
	path := filepath.Join(t.TempDir(), activity.File)
	// A line from before the log numbered its entries is passed on as is; a torn line after
	// the numbered ones leaves the chain intact.
	os.WriteFile(path, []byte(`{"tool":"tool-a","ok":true}`+"\n"), 0o600)
	record(t, path, activity.MaxSize, 1)
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(`{"seq":2,"to`)
	f.Close()
	record(t, path, activity.MaxSize, 1)
	out := &memory{}
	fl := follower(path, "", out)
	if err := fl.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !eq(out.seqs(), []uint64{0, 1, 2}) || fl.Alerts != 0 {
		t.Fatalf("sent %v, %d alerts", out.seqs(), fl.Alerts)
	}
	out.events = nil
	if err := fl.Once(context.Background()); err != nil || len(out.events) != 0 {
		t.Fatalf("again: sent %v, %v", out.seqs(), err)
	}
}

func TestRunRetriesAndSendsNewEntries(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, activity.File)
	record(t, path, activity.MaxSize, 2)
	out := &memory{fail: 1}
	f := &Follower{Path: path, Format: CEF, Host: "h", Out: &locked{m: out}, Interval: 20 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- f.Run(ctx) }()
	time.Sleep(1500 * time.Millisecond) // the first send fails and is tried again after a second
	record(t, path, activity.MaxSize, 1)
	deadline := time.Now().Add(5 * time.Second)
	for f.Out.(*locked).n() < 3 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if n := len(out.events); n != 3 {
		t.Fatalf("sent %d events", n)
	}
	for i, ev := range out.events {
		if !strings.Contains(string(ev.Data), "cn1="+string(rune('1'+i))+" ") {
			t.Fatalf("event %d: %s", i, ev.Data)
		}
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// locked guards a memory sink shared between Run and the test.
type locked struct {
	mu sync.Mutex
	m  *memory
}

func (l *locked) Send(ev Event) error { l.mu.Lock(); defer l.mu.Unlock(); return l.m.Send(ev) }
func (l *locked) Close() error        { return nil }
func (l *locked) n() int              { l.mu.Lock(); defer l.mu.Unlock(); return len(l.m.events) }

func TestFollowAcrossNewLog(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, activity.File)
	record(t, path, activity.MaxSize, 2)
	out := &memory{}
	f := follower(path, filepath.Join(dir, "cursor"), out)
	send := func(want ...uint64) {
		t.Helper()
		if err := f.Once(context.Background()); err != nil {
			t.Fatal(err)
		}
		if !eq(out.seqs(), want) {
			t.Fatalf("sent %v, want %v", out.seqs(), want)
		}
		out.events = nil
	}
	send(1, 2)
	file, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	file.WriteString("{")
	file.Close()
	send()
	record(t, path, activity.MaxSize, 2)
	send(3, 4)
	if f.Alerts != 0 {
		t.Fatal(f.Alerts)
	}
	record(t, path, activity.MaxSize, 3)
	raw := mustRead(t, path)
	raw = bytes.Replace(raw, []byte(`"seq":5,`), []byte(`"seq":5,"hidden":1,`), 1)
	split := bytes.Index(raw, []byte(`{"seq":6`))
	os.WriteFile(path+".1", raw[:split], 0600)
	os.WriteFile(path, raw[split:], 0600)
	if _, err := records.All[0].StartNew(dir, "alex"); err != nil {
		t.Fatal(err)
	}
	record(t, path, activity.MaxSize, 1)
	send(5, 0, 6, 7, 8, 9)
	if f.Alerts != 1 {
		t.Fatalf("got %d alerts", f.Alerts)
	}
	f = follower(path, f.CursorFile, out)
	send()
}

func TestFollowDoesNotReadOtherFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, activity.File)
	other := filepath.Join(dir, "other")
	record(t, other, activity.MaxSize, 1)
	for _, name := range []string{"other", "../activity-until-2026-01-02.log", other} {
		os.Remove(path)
		note := &activity.Entry{Restart: &chain.Restart{File: name}}
		if err := chain.Append(path, activity.MaxSize, note); err != nil {
			t.Fatal(err)
		}
		out := &memory{}
		if err := follower(path, "", out).Once(context.Background()); err != nil || len(out.events) != 1 {
			t.Fatalf("%v: %v", name, err)
		}
	}
}

func TestFollowAcrossRestartedNumbers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, activity.File)
	record(t, path, activity.MaxSize, 5)
	out := &memory{}
	f := follower(path, filepath.Join(dir, "cursor"), out)
	if err := f.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	out.events = nil
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	file.WriteString("{\"tool\":\"old\"}\n")
	file.Close()
	record(t, path, activity.MaxSize, 2)
	if _, err := records.All[0].StartNew(dir, "alex"); err != nil {
		t.Fatal(err)
	}
	if err := f.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !eq(out.seqs(), []uint64{0, 0, 0, 1, 2, 3}) || f.Alerts != 2 {
		t.Fatalf("sent %v with %d alerts", out.seqs(), f.Alerts)
	}
	out.events = nil
	if err := follower(path, f.CursorFile, out).Once(context.Background()); err != nil || len(out.events) != 0 {
		t.Fatal(err, out.seqs())
	}
}

func TestFollowAFragmentBeforeAGap(t *testing.T) {
	path := filepath.Join(t.TempDir(), activity.File)
	record(t, path, activity.MaxSize, 3)
	lines := bytes.Split(mustRead(t, path), []byte("\n"))
	lines[1] = []byte("{")
	os.WriteFile(path, bytes.Join(lines, []byte("\n")), 0600)
	out := &memory{}
	f := follower(path, "", out)
	if err := f.Once(context.Background()); err != nil || f.Alerts != 2 {
		t.Fatal(err, f.Alerts)
	}
	out.events = nil
	if err := f.Once(context.Background()); err != nil || len(out.events) != 0 {
		t.Fatal(err, out.seqs())
	}
}

// The numbering restarted in the old log, so it holds the numbers of the new one too.
func TestFollowAnEditedEntryAfterANewLog(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, activity.File)
	record(t, path, activity.MaxSize, 5)
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	file.WriteString("{\"tool\":\"old\"}\n")
	file.Close()
	record(t, path, activity.MaxSize, 2)
	if _, err := records.All[0].StartNew(dir, "alex"); err != nil {
		t.Fatal(err)
	}
	record(t, path, activity.MaxSize, 1)
	out := &memory{}
	f := follower(path, filepath.Join(dir, "cursor"), out)
	if err := f.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	out.events, f.Alerts = nil, 0
	os.WriteFile(path, bytes.Replace(mustRead(t, path), []byte(`"seq":4,`), []byte(`"seq":4,"hidden":1,`), 1), 0o600)
	if err := f.Once(context.Background()); err != nil || f.Alerts != 1 || len(out.events) != 1 {
		t.Fatalf("%v, %d alerts, sent %v", err, f.Alerts, out.seqs())
	}
}

func TestFollowPassesOverALinkedArchive(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, activity.File)
	other := filepath.Join(t.TempDir(), "other")
	record(t, other, activity.MaxSize, 1)
	name := "activity-until-2026-01-02.log"
	if err := os.Symlink(other, filepath.Join(dir, name)); err != nil {
		t.Skip(err)
	}
	if err := chain.Append(path, activity.MaxSize, &activity.Entry{Restart: &chain.Restart{File: name}}); err != nil {
		t.Fatal(err)
	}
	out := &memory{}
	if err := follower(path, "", out).Once(context.Background()); err != nil || len(out.events) != 1 {
		t.Fatalf("%v: sent %v", err, out.seqs())
	}
}
