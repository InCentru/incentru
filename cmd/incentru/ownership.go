// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"syscall"

	"github.com/InCentru/incentru/internal/tasks"
)

// handOver gives the files a command run as root wrote in a state directory to the user who owns
// the directory (the service's user), so that the running service can read them. It looks at the
// directory's files and those of its folders of routines and tasks, and changes only what root owns. For any
// other user, or a directory root owns, it does nothing.
func handOver(dir string) {
	if os.Geteuid() != 0 {
		return
	}
	info, err := os.Stat(dir)
	if err != nil {
		return
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid == 0 {
		return
	}
	for _, d := range []string{dir, filepath.Join(dir, "routines.d"), filepath.Join(dir, tasks.FilesDir), filepath.Join(dir, tasks.Dir)} {
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		if d != dir {
			chownRoot(d, st)
		}
		for _, e := range entries {
			if !e.IsDir() {
				chownRoot(filepath.Join(d, e.Name()), st)
			}
		}
	}
}

func chownRoot(path string, owner *syscall.Stat_t) {
	info, err := os.Lstat(path)
	if err != nil {
		return
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Uid == 0 {
		_ = os.Lchown(path, int(owner.Uid), int(owner.Gid))
	}
}
