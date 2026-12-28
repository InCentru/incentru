// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package fileutil

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func file(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("text"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func openRoot(t *testing.T, dir string) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestRootGivesOnlyWhatIsInTheFolder(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	const user, third = 4321, 4322
	owner := func(path string) uint32 {
		info, err := os.Lstat(path)
		must(t, err)
		return info.Sys().(*syscall.Stat_t).Uid
	}
	dir, outside := t.TempDir(), t.TempDir()
	in := func(name string) string { return filepath.Join(dir, name) }
	secret, theirs := file(t, filepath.Join(outside, "secret")), file(t, filepath.Join(outside, "theirs"))
	must(t, os.Chown(theirs, third, third))
	given := []string{dir, file(t, in("a.json")), file(t, in("deep/er/b.json")), in("deep"), in("deep/er"), file(t, in("third.json"))}
	must(t, os.Chown(in("third.json"), third, third))
	must(t, os.Symlink(outside, in("folder-link")))
	must(t, os.Symlink(secret, in("link")))
	must(t, os.Link(secret, in("deep/second")))
	must(t, os.Link(theirs, in("second")))
	must(t, syscall.Mkfifo(in("pipe"), 0o600))

	left, err := Give(openRoot(t, dir), user, -1, func(owner int, _ time.Time) bool { return owner != user })
	must(t, err)
	if slices.Sort(left); !slices.Equal(left, []string{"deep/second", "second"}) {
		t.Errorf("left %q", left)
	}
	for _, path := range given {
		if owner(path) != user {
			t.Errorf("%s belongs to user %d", path, owner(path))
		}
	}
	for path, want := range map[string]uint32{outside: 0, secret: 0, theirs: third, in("link"): 0, in("folder-link"): 0} {
		if got := owner(path); got != want {
			t.Errorf("%s belongs to user %d, want %d", path, got, want)
		}
	}
	if left, err := Give(openRoot(t, dir), third, third, func(int, time.Time) bool { return false }); err != nil || left != nil || owner(dir) != user {
		t.Errorf("with nothing chosen: left %q, %v, and the folder is user %d's", left, err, owner(dir))
	}
}

// A file outside is not taken for one of the folder when its second name goes or comes back after
// it was opened.
func TestASecondNameThatComesAndGoes(t *testing.T) {
	dir := t.TempDir()
	outside, name := file(t, filepath.Join(t.TempDir(), "secret")), filepath.Join(dir, "a")
	root := openRoot(t, dir)
	stat := func(f *os.File) (st unix.Stat_t) {
		must(t, unix.Fstat(int(f.Fd()), &st))
		return st
	}
	must(t, os.Link(outside, name))
	f, err := root.Open("a")
	must(t, err)
	defer f.Close()
	if onlyIn(root, "a", f, stat(f)) {
		t.Error("a file with two names passes")
	}
	must(t, os.Remove(name))
	alone := stat(f)
	if alone.Nlink != 1 || onlyIn(root, "a", f, alone) {
		t.Error("a file passes that has no name in the folder any more")
	}
	time.Sleep(20 * time.Millisecond)
	must(t, os.Link(outside, name))
	if onlyIn(root, "a", f, alone) {
		t.Error("a file passes that got its name in the folder back")
	}
	must(t, os.Remove(name))
	file(t, name)
	if onlyIn(root, "a", f, stat(f)) {
		t.Error("a file passes whose name is another file's by now")
	}
	own, err := root.Open("a")
	must(t, err)
	defer own.Close()
	if !onlyIn(root, "a", own, stat(own)) {
		t.Error("a file of the folder does not pass")
	}
}

func TestOpenOwnReadsNoLink(t *testing.T) {
	dir := t.TempDir()
	file(t, filepath.Join(dir, "own"))
	must(t, os.Symlink("own", filepath.Join(dir, "inside")))
	must(t, os.Symlink(file(t, filepath.Join(t.TempDir(), "secret")), filepath.Join(dir, "outside")))
	must(t, syscall.Mkfifo(filepath.Join(dir, "pipe"), 0o600))
	must(t, os.Mkdir(filepath.Join(dir, "folder"), 0o700))
	root := openRoot(t, dir)
	for _, name := range []string{"inside", "outside", "pipe", "folder"} {
		if f, err := OpenOwn(root, name); !errors.Is(err, ErrNotOwn) {
			t.Errorf("%s: %v, %v", name, f, err)
		}
	}
	if _, err := OpenOwn(root, "none"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a missing file: %v", err)
	}
	f, err := OpenOwn(root, "own")
	must(t, err)
	defer f.Close()
	if b, _ := io.ReadAll(f); string(b) != "text" {
		t.Errorf("read %q", b)
	}
}

func TestRootOpensOnlyTheOwnersFiles(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	dir := t.TempDir()
	file(t, filepath.Join(dir, "a"))
	must(t, os.Chown(dir, 4321, 4321))
	root := openRoot(t, dir)
	if _, err := OpenOwn(root, "a"); !errors.Is(err, ErrNotOwn) {
		t.Errorf("root's file in another user's folder: %v", err)
	}
	must(t, os.Chown(filepath.Join(dir, "a"), 4321, 4321))
	f, err := OpenOwn(root, "a")
	must(t, err)
	f.Close()
}
