// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package fileutil

import (
	"os"
	"syscall"
)

// toOwner gives f, a file this process just made in dir, to the user who owns dir when the process
// is root's: a service with a user of its own can then open what an administrator's command wrote.
func toOwner(f *os.File, dir string) {
	if os.Geteuid() != 0 {
		return
	}
	info, err := os.Stat(dir)
	if err != nil {
		return
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Uid != 0 {
		_ = f.Chown(int(st.Uid), int(st.Gid))
	}
}
