// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package main

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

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
	_ = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err == nil && (d.IsDir() || d.Type().IsRegular()) {
			give(root, name, uid, gid, since)
		}
		return nil
	})
}

// give gives a file or folder that root owns and that changed after since to uid and gid. What it
// checks is what it changes, the open file, whatever its name points to by then. A file with a
// second name is left alone: the other name can be outside the directory.
func give(root *os.Root, name string, uid, gid int, since time.Time) {
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return
	}
	defer f.Close()
	var st unix.Stat_t
	if unix.Fstat(int(f.Fd()), &st) != nil || st.Uid != 0 || time.Unix(st.Ctim.Unix()).Before(since) {
		return
	}
	if kind := st.Mode & unix.S_IFMT; kind == unix.S_IFDIR || kind == unix.S_IFREG && st.Nlink == 1 {
		_ = f.Chown(uid, gid)
	}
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

// ownerRunsVersion returns what runs a downloaded build's `version` command as the user who owns
// dir, when this is root and dir is not root's: the build lies in dir, where its owner could put
// another one in its place. Otherwise it returns nil, and the build runs as this user.
func ownerRunsVersion(dir string) func(ctx context.Context, path string) (string, error) {
	uid, gid, ok := otherOwner(dir)
	if !ok {
		return nil
	}
	return func(ctx context.Context, path string) (string, error) {
		handOver(dir) // the build is root's until now, in a folder only root can open
		cmd := exec.CommandContext(ctx, path, "version")
		cmd.Dir, cmd.Env = "/", []string{}
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid)}}
		out, err := cmd.Output()
		return string(out), err
	}
}

// othersFolder reports whether this is root working in another user's state directory.
func othersFolder(dir string) bool {
	_, _, ok := otherOwner(dir)
	return ok
}
