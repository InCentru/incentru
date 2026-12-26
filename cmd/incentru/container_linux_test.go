// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRootGivesAwayOnlyIncentrusOwnFolder(t *testing.T) {
	uid, gid := os.Getuid(), os.Getgid() // giving a folder to oneself needs no rights
	write := func(t *testing.T, dir string, names ...string) {
		t.Helper()
		for _, n := range names {
			p := filepath.Join(dir, n)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, c := range []struct {
		name  string
		files []string
		ok    bool
	}{
		{"empty", nil, true},
		{"what an empty volume holds", []string{"lost+found/x", "options.json", "@eaDir/x"}, true},
		{"its own", []string{"local.json", "lists/people.csv"}, true},
		{"a new server's", []string{"server/tls.json"}, true},
		{"someone's photos", []string{"photos/1.jpg"}, false},
		{"another program's server folder", []string{"server/index.html"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, c.files...)
			err := giveStateFolder(dir, uid, gid)
			if (err == nil) != c.ok {
				t.Fatalf("error %v", err)
			}
			if err != nil && !strings.Contains(err.Error(), "already holds something else") {
				t.Fatalf("error %v", err)
			}
		})
	}
	t.Run("after a first start that failed", func(t *testing.T) {
		dir := t.TempDir()
		if err := checkStateFolder(dir); err != nil {
			t.Fatal(err)
		}
		write(t, dir, "history/x")
		if err := giveStateFolder(dir, uid, gid); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("a link", func(t *testing.T) {
		dir := t.TempDir()
		link := filepath.Join(t.TempDir(), "state")
		if err := os.Symlink(dir, link); err != nil {
			t.Fatal(err)
		}
		if err := giveStateFolder(link, uid, gid); err == nil {
			t.Fatal("a link was followed")
		}
		// A link inside marks nothing as incentru's.
		write(t, dir, "photos/1.jpg")
		if err := os.Symlink("photos/1.jpg", filepath.Join(dir, "local.json")); err != nil {
			t.Fatal(err)
		}
		if err := giveStateFolder(dir, uid, gid); err == nil {
			t.Fatal("a link counted as incentru's file")
		}
	})
}

func TestTheStateFolderIsClosedToOthers(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := checkStateFolder(dir); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(dir); info.Mode().Perm() != 0o700 {
		t.Fatalf("mode %v", info.Mode())
	}
	if os.Getuid() == 0 {
		t.Skip("root writes everywhere")
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)
	if err := checkStateFolder(dir); err == nil || !strings.Contains(err.Error(), "0:0") {
		t.Fatalf("a folder it cannot write: %v", err)
	}
}

func TestContainerUser(t *testing.T) {
	for v, want := range map[string]int{"": containerUser, "1000": 1000, " 99 ": 99, "0": -1, "-1": -1, "root": -1, "4294967295": -1} {
		got, err := containerID(func(string) string { return v }, "PUID")
		if want < 0 {
			if err == nil {
				t.Errorf("PUID %q gave %d", v, got)
			}
		} else if err != nil || got != want {
			t.Errorf("PUID %q gave %d, %v", v, got, err)
		}
	}
}

func TestServerCommandsInAContainer(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("INCENTRU_CONTAINER", "1")
	t.Setenv("INCENTRU_STATE_DIR", dir)
	var out, errs strings.Builder
	if got, _, ok := serviceDir("server pair", &errs); !ok || got != dir {
		t.Fatalf("serviceDir = %q, %v: %s", got, ok, &errs)
	}
	for _, args := range [][]string{{"install"}, {"uninstall"}, {"logs"}} {
		errs.Reset()
		if code := runServer(t.Context(), args, &out, &errs, os.Getenv); code != 2 || !strings.Contains(errs.String(), "container") {
			t.Errorf("server %v: %d %s", args, code, &errs)
		}
	}
	for _, c := range []struct {
		args string
		want bool
	}{{"server run", true}, {"up", true}, {"relay", true}, {"server pair", false}, {"server", false}, {"health", false}, {"", false}} {
		if got := preparesItself(strings.Fields(c.args)); got != c.want {
			t.Errorf("preparesItself(%q) = %v", c.args, got)
		}
	}
}
