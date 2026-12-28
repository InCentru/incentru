// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package named

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/InCentru/incentru/internal/fileutil"
)

const (
	maxMessage = 2 << 20 // a request or an answer
	maxLinks   = 40      // links followed on the way to one file, as the kernel does
	newPerm    = 0o600
)

// answer is what the process that stayed root says to a request; an open file comes beside it.
type answer struct {
	Yourself bool          `json:"yourself,omitempty"` // not opened here: try with your own rights
	Done     bool          `json:"done,omitempty"`
	Op       string        `json:"op,omitempty"`
	Errno    syscall.Errno `json:"errno,omitempty"`
	Problem  string        `json:"problem,omitempty"`
}

// Server opens named files for a command that runs as another user.
type Server struct {
	// UID and Groups are the user the command runs as. A path that user can lead elsewhere is not
	// opened for the command: it would be the user who chooses what root opens.
	UID    int
	Groups []int
	// Rules are the files the command may ask for, relative to this process's folder.
	Rules []Rule
	// Actions are what the command may ask to be done (Ask).
	Actions map[string]func() (bool, error)

	made map[string]unix.Stat_t // the files made for New, which the command may remove
}

// Serve answers the requests on conn, one at a time, until the other end closes it.
func (s *Server) Serve(conn *net.UnixConn) error {
	rules := make([]Rule, 0, len(s.Rules))
	for _, r := range s.Rules {
		abs, err := filepath.Abs(r.Path)
		if err != nil {
			return err
		}
		rules = append(rules, Rule{Path: abs, May: r.May})
	}
	s.Rules, s.made = rules, map[string]unix.Stat_t{}
	for {
		raw, fd, err := receive(conn)
		if fd >= 0 {
			_ = unix.Close(fd)
		}
		if err != nil {
			return err
		}
		var req request
		var a answer
		fd = -1
		if err := json.Unmarshal(raw, &req); err != nil {
			a.Problem = "the request cannot be read"
		} else {
			fd, a = s.answer(req)
		}
		err = send(conn, a, fd)
		if fd >= 0 {
			_ = unix.Close(fd)
		}
		if err != nil {
			return err
		}
	}
}

// answer does what req asks for, when the rules let the command have it.
func (s *Server) answer(req request) (int, answer) {
	if req.Do != "" {
		do := s.Actions[req.Do]
		if do == nil {
			return -1, answer{Yourself: true}
		}
		done, err := do()
		a := answer{Done: done}
		if err != nil {
			a.Problem = err.Error()
		}
		return -1, a
	}
	abs, err := filepath.Abs(req.Path)
	if err != nil || req.Path == "" {
		return -1, answer{Yourself: true}
	}
	var fd = -1
	var op string
	switch {
	case req.Remove:
		op, err = "remove", s.remove(abs)
	case !s.allows(abs, req.May):
		err = errYourself
	case req.May == Replace:
		op, err = "open", s.replace(abs, req.Data)
	default:
		op = "open"
		fd, err = s.open(abs, req.May)
	}
	var errno syscall.Errno
	switch {
	case err == nil:
		return fd, answer{}
	case errors.Is(err, errYourself):
		return -1, answer{Yourself: true}
	case errors.As(err, &errno):
		return -1, answer{Op: op, Errno: errno}
	}
	return -1, answer{Problem: err.Error()}
}

func (s *Server) allows(abs string, may May) bool {
	return slices.ContainsFunc(s.Rules, func(r Rule) bool {
		return r.May == may && r.Path == abs ||
			r.May == Tree && may == Read && (r.Path == abs || strings.HasPrefix(abs, strings.TrimSuffix(r.Path, "/")+"/"))
	})
}

// ownFile is a path that names a file this process has open, such as a pipe a shell made.
var ownFile = regexp.MustCompile(`^(/dev/(stdin|stdout|stderr|fd/[0-9]+)|/proc/self/fd/[0-9]+)$`)

// open opens a file for one use of it.
func (s *Server) open(abs string, may May) (int, error) {
	flag := unix.O_WRONLY
	switch may {
	case Read:
		flag = unix.O_RDONLY
	case Append:
		flag = unix.O_WRONLY | unix.O_APPEND
	}
	if ownFile.MatchString(abs) {
		if may == New {
			return -1, syscall.EEXIST
		}
		return openFD(abs, flag)
	}
	at, err := s.find(abs)
	if err != nil {
		return -1, err
	}
	if at.missing && may == Read {
		return -1, syscall.ENOENT
	}
	if at.missing {
		fd, err := openFD(at.path, flag|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW)
		if err == nil && may == New {
			var st unix.Stat_t
			if err = unix.Fstat(fd, &st); err == nil {
				s.made[at.path] = st
			}
		}
		return fd, err
	}
	if may == New {
		return -1, syscall.EEXIST
	}
	if may != Read && s.theirs(at) {
		return -1, errYourself
	}
	fd, err := openFD(at.path, flag|unix.O_NOFOLLOW)
	if err != nil {
		return -1, err
	}
	var st unix.Stat_t
	if err = unix.Fstat(fd, &st); err == nil && !sameFile(st, at.st) {
		err = errYourself
	}
	if err == nil && may == Write && st.Mode&unix.S_IFMT == unix.S_IFREG {
		err = unix.Ftruncate(fd, 0)
	}
	if err != nil {
		_ = unix.Close(fd)
		return -1, err
	}
	return fd, nil
}

// replace puts a file with data in the place of a file.
func (s *Server) replace(abs string, data []byte) error {
	at, err := s.find(abs)
	if err != nil {
		return err
	}
	if !at.missing && s.theirs(at) {
		return errYourself
	}
	return fileutil.WriteAtomic(filepath.Dir(at.path), filepath.Base(at.path), data, newPerm)
}

// remove removes a file that this server made for the command.
func (s *Server) remove(abs string) error {
	at, err := s.find(abs)
	if err != nil {
		return err
	}
	made, ok := s.made[at.path]
	if !ok || at.missing || !sameFile(made, at.st) {
		return errYourself
	}
	delete(s.made, at.path)
	return unix.Unlink(at.path)
}

func sameFile(a, b unix.Stat_t) bool { return a.Dev == b.Dev && a.Ino == b.Ino }

// place is where a path leads: the path with no link left in it, and the file there.
type place struct {
	path    string
	st      unix.Stat_t
	missing bool // there is no file, but the folder for it is there
}

// theirs reports whether the command's user owns the file, or whether it has a second name, which
// can be a file they were not to write.
func (s *Server) theirs(at place) bool {
	return int(at.st.Uid) == s.UID || at.st.Mode&unix.S_IFMT == unix.S_IFREG && at.st.Nlink > 1
}

// find follows abs from the root folder, one part at a time. It returns errYourself when the
// command's user can lead the path elsewhere: a folder or link on the way is theirs, or they can
// change what is in such a folder. What is left cannot change under root's hands.
func (s *Server) find(abs string) (place, error) {
	at := "/"
	var here unix.Stat_t
	if err := unix.Lstat(at, &here); err != nil {
		return place{}, err
	}
	rest := strings.Split(abs, "/")
	links := 0
	for len(rest) > 0 {
		part := rest[0]
		rest = rest[1:]
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			at = filepath.Dir(at)
			if err := unix.Lstat(at, &here); err != nil {
				return place{}, err
			}
			continue
		}
		if here.Mode&unix.S_IFMT != unix.S_IFDIR {
			return place{}, syscall.ENOTDIR
		}
		shared, err := s.enter(here)
		if err != nil {
			return place{}, err
		}
		next := filepath.Join(at, part)
		var st unix.Stat_t
		if err := unix.Lstat(next, &st); err != nil {
			last := !slices.ContainsFunc(rest, func(p string) bool { return p != "" && p != "." })
			if errors.Is(err, syscall.ENOENT) && last {
				return place{path: next, missing: true}, nil
			}
			return place{}, err
		}
		switch st.Mode & unix.S_IFMT {
		case unix.S_IFLNK:
			// In a folder like /tmp they can give anybody's file or link a second name.
			if int(st.Uid) == s.UID || shared && st.Nlink > 1 {
				return place{}, errYourself
			}
			if links++; links > maxLinks {
				return place{}, syscall.ELOOP
			}
			target, err := os.Readlink(next)
			if err != nil {
				return place{}, err
			}
			if filepath.IsAbs(target) {
				at = "/"
				if err := unix.Lstat(at, &here); err != nil {
					return place{}, err
				}
			}
			rest = append(strings.Split(target, "/"), rest...)
			continue
		case unix.S_IFREG:
			if shared && st.Nlink > 1 {
				return place{}, errYourself
			}
		}
		at, here = next, st
	}
	if here.Mode&unix.S_IFMT == unix.S_IFDIR {
		if _, err := s.enter(here); err != nil {
			return place{}, err
		}
	}
	return place{path: at, st: here}, nil
}

// enter returns errYourself when the command's user can move, remove or replace what is in the
// folder dir. In a folder like /tmp, where people touch only what is theirs, they can but add
// something: shared is then true.
func (s *Server) enter(dir unix.Stat_t) (shared bool, err error) {
	if int(dir.Uid) == s.UID {
		return false, errYourself
	}
	if dir.Mode&unix.S_IWOTH == 0 && (dir.Mode&unix.S_IWGRP == 0 || !slices.Contains(s.Groups, int(dir.Gid))) {
		return false, nil
	}
	if dir.Mode&unix.S_ISVTX == 0 {
		return false, errYourself
	}
	return true, nil
}

// Steered reports whether the command's user can choose what is in the file or folder at path: it
// is theirs, they can write in it, or they can lead the path elsewhere.
func (s *Server) Steered(path string) bool {
	abs, err := filepath.Abs(path)
	if err != nil {
		return true
	}
	if ownFile.MatchString(abs) {
		return false
	}
	at, err := s.find(abs)
	if err != nil || at.missing || s.theirs(at) {
		return true
	}
	return at.st.Mode&unix.S_IFMT != unix.S_IFDIR &&
		(at.st.Mode&unix.S_IWOTH != 0 || at.st.Mode&unix.S_IWGRP != 0 && slices.Contains(s.Groups, int(at.st.Gid)))
}

func openFD(path string, flag int) (int, error) {
	for {
		fd, err := unix.Open(path, flag|unix.O_CLOEXEC|unix.O_NOCTTY, newPerm)
		if !errors.Is(err, syscall.EINTR) {
			return fd, err
		}
	}
}

// Use has the process at the other end of conn open the named files from now on.
func Use(conn *net.UnixConn) {
	var mu sync.Mutex
	remote = func(req request) (*os.File, bool, error) {
		mu.Lock()
		defer mu.Unlock()
		gone := func(err error) (*os.File, bool, error) {
			return nil, false, &fs.PathError{Op: "open", Path: req.Path, Err: err}
		}
		if err := send(conn, req, -1); err != nil {
			return gone(err)
		}
		raw, fd, err := receive(conn)
		if err != nil {
			return gone(err)
		}
		var file *os.File
		if fd >= 0 {
			file = os.NewFile(uintptr(fd), req.Path)
		}
		var a answer
		if err := json.Unmarshal(raw, &a); err != nil {
			return gone(err)
		}
		switch {
		case a.Yourself:
			err = errYourself
		case a.Errno != 0:
			err = &fs.PathError{Op: a.Op, Path: req.Path, Err: a.Errno}
		case a.Problem != "":
			err = errors.New(a.Problem)
		case file == nil && req.Do == "" && !req.Remove && req.May != Replace:
			err = errors.New("no file came with the answer")
		default:
			return file, a.Done, nil
		}
		if file != nil {
			file.Close()
		}
		return nil, a.Done, err
	}
}

// send writes v as a line of JSON, with the open file fd beside it unless that is -1.
func send(conn *net.UnixConn, v any, fd int) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if len(b) > maxMessage {
		return syscall.EMSGSIZE
	}
	var beside []byte
	if fd >= 0 {
		beside = unix.UnixRights(fd)
	}
	n, _, err := conn.WriteMsgUnix(b, beside, nil)
	if err == nil && n < len(b) {
		_, err = conn.Write(b[n:])
	}
	return err
}

// receive reads what send wrote: the line, and the open file beside it or -1.
func receive(conn *net.UnixConn) ([]byte, int, error) {
	fd := -1
	var line []byte
	fail := func(err error) ([]byte, int, error) {
		if fd >= 0 {
			_ = unix.Close(fd)
		}
		return nil, -1, err
	}
	b, beside := make([]byte, 64<<10), make([]byte, unix.CmsgSpace(4))
	for {
		n, nb, _, _, err := conn.ReadMsgUnix(b, beside)
		if err != nil {
			return fail(err)
		}
		if n == 0 {
			return fail(io.EOF)
		}
		if nb > 0 {
			messages, err := unix.ParseSocketControlMessage(beside[:nb])
			if err != nil {
				return fail(err)
			}
			for _, m := range messages {
				fds, err := unix.ParseUnixRights(&m)
				if err != nil {
					continue
				}
				for _, got := range fds {
					if fd >= 0 {
						_ = unix.Close(fd)
					}
					fd = got
				}
			}
		}
		line = append(line, b[:n]...)
		if bytes.HasSuffix(line, []byte("\n")) {
			return line, fd, nil
		}
		if len(line) > maxMessage {
			return fail(syscall.EMSGSIZE)
		}
	}
}
