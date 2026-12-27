// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package fileutil

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// A file root replaces in a folder of another user is that user's, whoever owned it before. In a
// folder of root's it stays root's.
func TestRootWritesForTheFoldersOwner(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	const user = 4321
	theirs, own := t.TempDir(), t.TempDir()
	if err := os.Chown(theirs, user, user); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(theirs, "old.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		dir, name string
		want      uint32
	}{{theirs, "new.json", user}, {theirs, "old.json", user}, {own, "new.json", 0}} {
		if err := WriteAtomic(c.dir, c.name, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(filepath.Join(c.dir, c.name))
		if err != nil {
			t.Fatal(err)
		}
		if st := info.Sys().(*syscall.Stat_t); st.Uid != c.want || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: user %d, mode %v, want user %d", c.name, st.Uid, info.Mode(), c.want)
		}
	}
}
