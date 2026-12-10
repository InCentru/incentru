// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package reveal

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/secrets"
)

func envelope(t *testing.T) *secrets.Envelope {
	t.Helper()
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	return env
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func TestRoundTripKeepsOnlyTheLinesValues(t *testing.T) {
	dir, env := t.TempDir(), envelope(t)
	c := &clock{time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)}
	w, err := New(dir, env, 24*time.Hour, c.now)
	if err != nil {
		t.Fatal(err)
	}
	if !ValidID(w.ID()) {
		t.Fatalf("id %q", w.ID())
	}
	values := map[string]any{"[name 1]": "Jonas Berg", "[name 2]": "Omar Haddad", "[email 1]": "unused@example.org"}
	n, err := w.Add(Line{Kind: KindCall, AITool: "Example AI", Tool: "read_people",
		Input: `{"filter":"(cn=[name 1])"}`, Output: `{"manager":"[name 2]"}`, Values: values, OK: true,
		Fields: []FieldCount{{Field: "manager", Hidden: 1}}})
	if err != nil || n != 1 {
		t.Fatalf("Add = %d, %v", n, err)
	}
	c.t = c.t.Add(time.Minute)
	if n, _ := w.Add(Line{Kind: KindShown, Tool: "show_user", Output: "Plan for [name 1]", Values: values}); n != 2 {
		t.Fatalf("second line is %d", n)
	}
	s, err := Open(dir, w.ID(), env, 24*time.Hour, c.now)
	if err != nil {
		t.Fatal(err)
	}
	if s.Calls != 2 || s.AITool != "Example AI" || len(s.Lines[0].Values) != 2 || len(s.Lines[1].Values) != 1 {
		t.Fatalf("session = %+v", s)
	}
	if f := s.Lines[0].Fields; len(f) != 1 || f[0].Field != "manager" || f[0].Hidden != 1 {
		t.Fatalf("fields = %+v", f)
	}
	out, filled, unknown := Fill(s.Lines[0].Output, s.Lines[0].Values)
	if !strings.Contains(out, "Omar Haddad") || filled != 1 || len(unknown) != 0 {
		t.Fatalf("Fill = %q %d %v", out, filled, unknown)
	}
	if out, filled, unknown := Fill("ask [name 1] and [name 9]", values); out != "ask Jonas Berg and [name 9]" || filled != 1 || len(unknown) != 1 {
		t.Fatalf("Fill text = %q %d %v", out, filled, unknown)
	}
	list, err := List(dir, env, 24*time.Hour, c.now)
	if err != nil || len(list) != 1 || list[0].Calls != 2 || list[0].Lines != nil {
		t.Fatalf("List = %+v, %v", list, err)
	}

	// The values rest sealed: no file holds them in the clear.
	_ = filepath.WalkDir(filepath.Join(dir, Dir), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			raw, _ := os.ReadFile(p)
			if bytes.Contains(raw, []byte("Jonas")) || bytes.Contains(raw, []byte("Omar")) {
				t.Errorf("%s holds a value in the clear", p)
			}
			if info, _ := d.Info(); info.Mode().Perm() != 0o600 {
				t.Errorf("%s has mode %v", p, info.Mode().Perm())
			}
		}
		return nil
	})
}

func TestExpiredLinesAndSegmentsGo(t *testing.T) {
	dir, env := t.TempDir(), envelope(t)
	start := time.Now().Add(-30 * time.Hour)
	c := &clock{start}
	w, _ := New(dir, env, 24*time.Hour, c.now)
	if _, err := w.Add(Line{Kind: KindCall, Tool: "old", Output: "[name 1]"}); err != nil {
		t.Fatal(err)
	}
	segs, _ := filepath.Glob(filepath.Join(dir, Dir, w.ID(), "*.log"))
	for _, s := range segs {
		_ = os.Chtimes(s, start, start)
	}
	c.t = time.Now()
	if _, err := w.Add(Line{Kind: KindCall, Tool: "new", Output: "[name 1]"}); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir, w.ID(), env, 24*time.Hour, c.now)
	if err != nil || s.Calls != 1 || s.Lines[0].Tool != "new" {
		t.Fatalf("Open = %+v, %v", s, err)
	}
	if err := Sweep(dir, 24*time.Hour, c.now); err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, Dir, w.ID(), "*.log")); len(left) != 1 {
		t.Fatalf("segments left: %v", left)
	}
}

func TestClearAndBadIDs(t *testing.T) {
	dir, env := t.TempDir(), envelope(t)
	a, _ := New(dir, env, time.Hour, nil)
	b, _ := New(dir, env, time.Hour, nil)
	_, _ = a.Add(Line{Kind: KindCall, Tool: "x", Output: "[name 1]"})
	_, _ = b.Add(Line{Kind: KindCall, Tool: "y", Output: "[name 1]"})
	if err := Clear(dir, a.ID()); err != nil {
		t.Fatal(err)
	}
	if list, _ := List(dir, env, time.Hour, nil); len(list) != 1 || list[0].ID != b.ID() {
		t.Fatalf("after clearing one: %+v", list)
	}
	for _, id := range []string{"", "../x", "ABCDEFGH", "abcdefg1"} {
		if _, err := Open(dir, id, env, time.Hour, nil); err == nil {
			t.Errorf("Open(%q) worked", id)
		}
	}
	if err := Clear(dir, "../.."); err == nil {
		t.Error("Clear took a bad id")
	}
	if err := Clear(dir, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, Dir)); err == nil {
		t.Fatal("clear all left the directory")
	}
}

func TestLineMovedToAnotherSessionOrKeyDoesNotOpen(t *testing.T) {
	dir, env := t.TempDir(), envelope(t)
	a, _ := New(dir, env, time.Hour, nil)
	b, _ := New(dir, env, time.Hour, nil)
	_, _ = a.Add(Line{Kind: KindCall, Tool: "x", Output: "[name 1]"})
	_, _ = b.Add(Line{Kind: KindCall, Tool: "y", Output: "[name 1]"})
	segs, _ := filepath.Glob(filepath.Join(dir, Dir, a.ID(), "*.log"))
	raw, _ := os.ReadFile(segs[0])
	_ = os.WriteFile(filepath.Join(dir, Dir, b.ID(), "9.log"), raw, 0o600)
	s, err := Open(dir, b.ID(), env, time.Hour, nil)
	if err != nil || s.Calls != 1 || s.Lines[0].Tool != "y" {
		t.Fatalf("moved line opened: %+v, %v", s, err)
	}
	if _, err := Open(dir, a.ID(), envelope(t), time.Hour, nil); err == nil {
		t.Fatal("a line opened under another key")
	}
}

func TestLongPartsAreCut(t *testing.T) {
	dir, env := t.TempDir(), envelope(t)
	w, _ := New(dir, env, time.Hour, nil)
	long := strings.Repeat("é", MaxOutput) + " [name 1]"
	if _, err := w.Add(Line{Kind: KindCall, Tool: "x", Input: "[name 1]", Output: long,
		Values: map[string]any{"[name 1]": "Ada Example"}}); err != nil {
		t.Fatal(err)
	}
	s, _ := Open(dir, w.ID(), env, time.Hour, nil)
	l := s.Lines[0]
	if len(l.Output) > MaxOutput+64 || !strings.Contains(l.Output, "(cut:") || l.Values["[name 1]"] != "Ada Example" {
		t.Fatalf("cut line: %d bytes, values %v", len(l.Output), l.Values)
	}
}
