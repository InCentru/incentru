// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/InCentru/incentru/internal/agent"
	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/local"
)

// containerUser is the user and group a container started as root runs incentru as, unless PUID
// and PGID name others: the image's own unprivileged user.
const containerUser = 65532

// folderMark is the file that says a folder is incentru's, written before anything else, so that a
// first start that fails halfway does not make the next one take the folder for someone else's.
const folderMark = ".incentru"

// stateMarks are files that only incentru's state folder holds: a folder with one of them is its
// own, whatever else is in it.
var stateMarks = []string{folderMark, local.DataFile, local.KeyFile, "identity.json", agent.HealthFile, "client.json", "server/tls.json"}

// notState are what an empty volume may already hold: a file system's own folder, the file
// that keeps an empty folder in a repository, the options Home Assistant writes for every app, and
// what Synology's index and a Mac's Finder leave in the folders they look at.
var notState = []string{"lost+found", "options.json", ".gitkeep", "@eaDir", ".DS_Store"}

// prepareContainer makes dir, the state folder of a server in a container, one that only the user
// incentru runs as can open. Started as root, it gives the folder to an ordinary user, becomes that
// user for good and starts this program again; it then returns only an error. Started as another
// user, it uses the folder as it is.
func prepareContainer(dir string, getenv func(string) string) error {
	// Root's home, or that of a user the image does not know, cannot be opened.
	if err := os.Setenv("HOME", dir); err != nil {
		return err
	}
	if os.Geteuid() != 0 {
		return checkStateFolder(dir)
	}
	uid, err := containerID(getenv, "PUID")
	if err != nil {
		return err
	}
	gid, err := containerID(getenv, "PGID")
	if err != nil {
		return err
	}
	if err := giveStateFolder(dir, uid, gid); err != nil {
		return err
	}
	if err := becomeUser(uid, gid); err != nil {
		return fmt.Errorf("cannot run as user %d, group %d: %w (the container needs the SETUID and SETGID capabilities)", uid, gid, err)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return fmt.Errorf("cannot start again as user %d: %w", uid, syscall.Exec(exe, os.Args, os.Environ()))
}

// containerID reads a user or group id from the environment. Root is refused: the keys to every
// system would then be open to a program that needs no such rights.
func containerID(getenv func(string) string, name string) (int, error) {
	v := strings.TrimSpace(getenv(name))
	if v == "" {
		return containerUser, nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 1 || n >= math.MaxUint32 {
		return 0, fmt.Errorf("%s must be the number of an ordinary user or group, not %q", name, v)
	}
	return int(n), nil
}

// becomeUser gives up root for uid and gid. The capabilities the process had go with it.
func becomeUser(uid, gid int) error {
	if err := syscall.Setgroups([]int{}); err != nil {
		return err
	}
	if err := syscall.Setgid(gid); err != nil {
		return err
	}
	if err := syscall.Setuid(uid); err != nil {
		return err
	}
	if os.Getuid() != uid || os.Geteuid() != uid || os.Getgid() != gid || os.Getegid() != gid {
		return errors.New("the system kept another user")
	}
	return nil
}

// giveStateFolder gives dir and what is in it to uid and gid and closes it to everyone else. It changes
// nothing in a folder that holds something else than incentru's state, so that a wrong path in the
// container's settings costs nobody their files. No link is followed.
func giveStateFolder(dir string, uid, gid int) error {
	if info, err := os.Lstat(dir); err != nil {
		return fmt.Errorf("the state folder %s cannot be opened: %w", dir, err)
	} else if !info.IsDir() {
		return fmt.Errorf("the state folder %s is not a folder", dir)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("the state folder %s cannot be opened: %w", dir, err)
	}
	defer root.Close()
	if err := isStateFolder(root, dir); err != nil {
		return err
	}
	err = fs.WalkDir(root.FS(), ".", func(name string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := root.Lstat(name)
		if err != nil {
			return err
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok || (int(st.Uid) == uid && int(st.Gid) == gid) {
			return nil
		}
		if info.Mode().IsRegular() && st.Nlink > 1 {
			return nil // it is also somewhere else, where it may be someone else's
		}
		return root.Lchown(name, uid, gid)
	})
	if err != nil {
		return fmt.Errorf("the state folder %s cannot be given to user %d: %w (the container needs the CHOWN and DAC_OVERRIDE capabilities)", dir, uid, err)
	}
	return nil
}

// isStateFolder returns an error unless root, opened from dir, is empty or incentru's own.
func isStateFolder(root *os.Root, dir string) error {
	for _, mark := range stateMarks {
		if info, err := root.Lstat(mark); err == nil && info.Mode().IsRegular() {
			return nil
		}
	}
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return fmt.Errorf("the state folder %s cannot be read: %w", dir, err)
	}
	for _, e := range entries {
		if !slices.Contains(notState, e.Name()) {
			return fmt.Errorf("the folder given to incentru at %s already holds something else (%s): give it an empty folder of its own", dir, path.Base(e.Name()))
		}
	}
	return nil
}

// checkStateFolder closes dir to other users when it is this user's, and returns an error unless
// incentru can then keep its state there: routines and tasks do not run from a folder that others
// can open.
func checkStateFolder(dir string) error {
	uid, gid := os.Geteuid(), os.Getegid()
	info, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("the state folder %s cannot be opened: %w", dir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("the state folder %s is not a folder", dir)
	}
	if info.Mode().Perm()&0o077 != 0 {
		if err := os.Chmod(dir, 0o700); err == nil {
			info, err = os.Stat(dir)
			if err != nil {
				return err
			}
		}
	}
	if err := fileutil.WriteAtomic(dir, folderMark, nil, 0o600); err != nil && !errors.Is(err, fs.ErrPermission) {
		return fmt.Errorf("the state folder %s cannot be written: %w", dir, err)
	} else if err != nil {
		return fmt.Errorf("incentru runs as user %d and cannot write to its state folder %s: start the container as root "+
			"(user \"0:0\"), and incentru makes the folder its own and then runs as an ordinary user, or give the folder to %d:%d",
			uid, dir, uid, gid)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("other users can open the state folder %s (mode %04o), and it holds the keys to your systems: "+
			"run chmod 700 on it, or keep it on a disk of this machine, not on a network share", dir, info.Mode().Perm())
	}
	return nil
}

// dropToOwner makes a command that root runs in the container run as the state folder's owner, so
// that the files it writes stay the server's.
func dropToOwner(dir string) {
	if os.Geteuid() != 0 {
		return
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid == 0 || st.Gid == 0 {
		return
	}
	if err := becomeUser(int(st.Uid), int(st.Gid)); err == nil {
		_ = os.Setenv("HOME", dir)
	}
}
