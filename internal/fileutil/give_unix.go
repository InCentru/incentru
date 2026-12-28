// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package fileutil

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// Give gives the folders and regular files in root, and root itself, to the user uid and the group
// gid (-1 keeps the group each has). It gives those for which want, told who owns one and when it
// last changed, answers true. It is for a process of root's on a folder that another user can
// change while it runs: what it checks is what it changes, the open file, whatever its name leads
// to by then.
//
// It follows no link, and leaves a file with a second name as it is, because the other name can be
// outside the folder. left names the files want chose that stay as they were for that reason.
//
// A second name that comes or goes meanwhile shows in the time the file last changed. Linux keeps
// that time to a few milliseconds only, and there it is fs.protected_hardlinks, on unless an
// administrator turned it off, that stops users from naming files that are not theirs.
func Give(root *os.Root, uid, gid int, want func(owner int, changed time.Time) bool) (left []string, err error) {
	var failed []error
	one := func(name string) {
		given, err := give(root, name, uid, gid, want)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			failed = append(failed, err)
		} else if err == nil && !given {
			if _, err := root.Lstat(name); err == nil {
				left = append(left, name)
			}
		}
	}
	walked := fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		switch {
		case errors.Is(err, fs.ErrNotExist): // gone since its folder was read
		case err != nil:
			failed = append(failed, err)
		case name != "." && (d.IsDir() || d.Type().IsRegular()):
			one(name)
		}
		return nil
	})
	// The folder itself comes last: until then its new owner may have no way in.
	one(".")
	return left, errors.Join(append(failed, walked)...)
}

// give gives one file or folder in root away, when want chooses it. given is false for one that
// want chose and that stays as it is.
func give(root *os.Root, name string, uid, gid int, want func(int, time.Time) bool) (given bool, err error) {
	// O_NONBLOCK: a pipe put in the file's place would keep this process waiting.
	f, err := root.OpenFile(name, os.O_RDONLY|unix.O_NONBLOCK, 0)
	if err != nil {
		return false, err
	}
	defer f.Close()
	var st unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &st); err != nil {
		return false, fmt.Errorf("%s: %w", name, err)
	}
	if !want(int(st.Uid), time.Unix(st.Ctim.Unix())) {
		return true, nil
	}
	if !onlyIn(root, name, f, st) {
		return false, nil
	}
	return true, f.Chown(uid, gid)
}

// onlyIn reports whether name in root is f itself, not a link to it, and the only name f has. st is
// what the open file f said before. A name added or removed since then, wherever it is, changes the
// time in it.
func onlyIn(root *os.Root, name string, f *os.File, st unix.Stat_t) bool {
	opened, err := f.Stat()
	if err != nil {
		return false
	}
	named, err := root.Lstat(name)
	if err != nil || !os.SameFile(opened, named) {
		return false
	}
	if opened.IsDir() {
		return true
	}
	if !opened.Mode().IsRegular() {
		return false
	}
	// A program that writes to the file changes the time as well: look again a few times.
	for range 20 {
		named, err := root.Lstat(name)
		if err != nil || !os.SameFile(opened, named) || st.Nlink != 1 {
			return false
		}
		before := st
		if unix.Fstat(int(f.Fd()), &st) != nil {
			return false
		}
		if st.Nlink == 1 && st.Ctim == before.Ctim {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return false
}

// sameOwner reports whether the file and the folder belong to the same user.
func sameOwner(file, folder os.FileInfo) bool {
	a, ok := file.Sys().(*syscall.Stat_t)
	b, ok2 := folder.Sys().(*syscall.Stat_t)
	return ok && ok2 && a.Uid == b.Uid
}

const nonblock = unix.O_NONBLOCK
