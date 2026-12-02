// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package history

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAddFindGet(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "history")
	s, err := Open(dir, DefaultKeepDays, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for i, id := range []string{"t1", "t2", "t3"} {
		run := "r1"
		if id == "t2" {
			run = "r2"
		}
		if err := s.Add(Record{At: now.Add(time.Duration(i) * time.Second), TaskID: id, Attempt: 1, RunID: run,
			Kind: "invoke", Outcome: "succeeded", Sealed: map[string][]byte{"a": {1, 2}}}); err != nil {
			t.Fatal(err)
		}
	}
	recs, err := s.Find("r1")
	if err != nil || len(recs) != 2 || recs[0].TaskID != "t3" || recs[1].TaskID != "t1" {
		t.Fatalf("Find = %+v, %v", recs, err)
	}
	r, ok, err := s.Get("t2", 1)
	if err != nil || !ok || r.RunID != "r2" || r.V != 1 || string(r.Sealed["a"]) != "\x01\x02" {
		t.Fatalf("Get = %+v %v %v", r, ok, err)
	}
	if _, ok, _ := s.Get("t2", 2); ok {
		t.Fatal("found an attempt that was never recorded")
	}
	info, _ := os.Stat(dir)
	if info.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode %v", info.Mode())
	}
	files, _ := os.ReadDir(dir)
	finfo, _ := files[0].Info()
	if finfo.Mode().Perm() != 0o600 {
		t.Fatalf("file mode %v", finfo.Mode())
	}
}

func writeDay(t *testing.T, dir string, day time.Time, size int) {
	t.Helper()
	name := filepath.Join(dir, day.UTC().Format(dayLayout)+suffix)
	if err := os.WriteFile(name, make([]byte, size), 0o600); err != nil {
		t.Fatal(err)
	}
}

func exists(dir string, day time.Time) bool {
	_, err := os.Stat(filepath.Join(dir, day.UTC().Format(dayLayout)+suffix))
	return err == nil
}

func TestPruneByAge(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	old, recent := now.AddDate(0, 0, -10), now.AddDate(0, 0, -2)
	writeDay(t, dir, old, 10)
	writeDay(t, dir, recent, 10)
	if _, err := Open(dir, 5, 0, nil); err != nil {
		t.Fatal(err)
	}
	if exists(dir, old) || !exists(dir, recent) {
		t.Fatal("prune by age kept the wrong files")
	}
}

func TestPruneBySize(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	d3, d2, d1 := now.AddDate(0, 0, -3), now.AddDate(0, 0, -2), now.AddDate(0, 0, -1)
	writeDay(t, dir, d3, 100)
	writeDay(t, dir, d2, 100)
	writeDay(t, dir, d1, 100)
	writeDay(t, dir, now, 100)
	s, err := Open(dir, 30, 250, nil)
	if err != nil {
		t.Fatal(err)
	}
	if exists(dir, d3) || exists(dir, d2) || !exists(dir, d1) || !exists(dir, now) {
		t.Fatal("prune by size kept the wrong files")
	}
	// Today's file alone over the cap: kept, and recording stops.
	writeDay(t, dir, now, 300)
	s.Prune(now)
	if !exists(dir, now) || exists(dir, d1) {
		t.Fatal("today's file must stay")
	}
	if err := s.Add(Record{At: now, TaskID: "x"}); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(filepath.Join(dir, now.UTC().Format(dayLayout)+suffix)); info.Size() != 300 {
		t.Fatal("recorded while over the cap")
	}
}

func TestCapWithinDay(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, 30, 300, nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for range 20 {
		if err := s.Add(Record{At: now, TaskID: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	info, err := os.Stat(filepath.Join(dir, now.UTC().Format(dayLayout)+suffix))
	if err != nil || info.Size() > 300 || info.Size() == 0 {
		t.Fatalf("today's file is %v bytes, want at most the cap", info.Size())
	}
}

func TestRewriteChangesOnlyWhatItTouches(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "history")
	s, err := Open(dir, DefaultKeepDays, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	yesterday := now.AddDate(0, 0, -1)
	for i, id := range []string{"t1", "t2", "t3"} {
		if err := s.Add(Record{At: now.Add(time.Duration(i) * time.Millisecond), TaskID: id, Kind: "invoke", Outcome: "succeeded",
			Sealed: map[string][]byte{"a": []byte(id)}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Add(Record{At: yesterday, TaskID: "old", Kind: "invoke", Outcome: "succeeded"}); err != nil {
		t.Fatal(err)
	}
	oldFile := filepath.Join(dir, yesterday.Format(dayLayout)+suffix)
	before, err := os.Stat(oldFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Rewrite(func(r *Record) (bool, error) {
		if r.TaskID != "t2" {
			return false, nil
		}
		r.Sealed["a"] = []byte("moved")
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	if after, err := os.Stat(oldFile); err != nil || !after.ModTime().Equal(before.ModTime()) {
		t.Fatalf("a file with no change was written: %v", err)
	}
	var ids, sealed []string
	if err := s.scan(func(r Record) bool {
		ids = append(ids, r.TaskID)
		sealed = append(sealed, string(r.Sealed["a"]))
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(ids, ",") != "t3,t2,t1,old" || strings.Join(sealed, ",") != "t3,moved,t1," {
		t.Fatalf("after the rewrite: %v %v", ids, sealed)
	}
	if err := s.Add(Record{At: now.Add(time.Second), TaskID: "t4", Kind: "invoke", Outcome: "succeeded"}); err != nil {
		t.Fatal(err)
	}
	if r, ok, err := s.Get("t4", 0); err != nil || !ok || r.TaskID != "t4" {
		t.Fatalf("add after a rewrite: %v %v", ok, err)
	}
}
