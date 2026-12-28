// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package main

import (
	"os"
	"runtime"
	"syscall"
	"time"

	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/service"
)

// started is when this command started, and a second before it, as the times of files run a little
// behind.
var started = time.Now().Add(-time.Second)

// handOver gives what a command run as root wrote in a state directory to the user who owns the
// directory, so that the service that runs as that user can use it. In the service's own folder it
// gives everything root owns, what earlier commands left there included. For any other user, or a
// directory root owns, it does nothing.
func handOver(dir string) {
	since := started
	if dir == service.StateDirFor(runtime.GOOS) {
		since = time.Time{}
	}
	giveChanged(dir, since)
}

// giveChanged gives the files and folders in dir that root owns and that changed after since to
// the user who owns dir.
func giveChanged(dir string, since time.Time) {
	uid, gid, ok := otherOwner(dir)
	if !ok {
		return
	}
	// The owner can put links in the directory. Through root none of them leads out of it.
	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}
	defer root.Close()
	_, _ = fileutil.Give(root, uid, gid, func(owner int, changed time.Time) bool {
		return owner == 0 && !changed.Before(since)
	})
}

// otherOwner returns the user and group that own dir, when this process is root's and they are
// not root.
func otherOwner(dir string) (uid, gid int, ok bool) {
	if os.Geteuid() != 0 {
		return 0, 0, false
	}
	info, err := os.Stat(dir)
	if err != nil {
		return 0, 0, false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid == 0 {
		return 0, 0, false
	}
	return int(st.Uid), int(st.Gid), true
}

// othersFolder reports whether this is root, and dir another user's to change or to lead elsewhere.
func othersFolder(dir string) bool {
	_, _, ok := folderUser(dir)
	return ok
}
