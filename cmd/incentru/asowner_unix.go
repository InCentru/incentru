// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/InCentru/incentru/internal/named"
)

// A command that root types on a state folder of another user runs as that user: they can put links
// and other files in the folder, and root would follow them. Root's process starts this program
// again, and the new process gives up root before it does anything else (resumeAsOwner). Root's
// process stays beside it to open the files named on the command line, and does nothing in the
// folder.

// asOwnerEnv tells the new process whom to become. Only root's word counts.
const asOwnerEnv = "INCENTRU_AS_OWNER"

// The files the new process gets beside its standard ones.
const (
	openerFD = 3 // the socket to root's process
	aliveFD  = 4 // the read end of a pipe that closes when root's process is gone
)

// folderOwner is the user a command runs as.
type folderOwner struct {
	Dir    string `json:"dir"`
	UID    int    `json:"uid"`
	GID    int    `json:"gid"`
	Groups []int  `json:"groups"`
	Name   string `json:"name,omitempty"`
	Home   string `json:"home"`
}

// maxGroups is how many groups macOS lets a process have.
const maxGroups = 16

// ownerOfFolder finds the user who owns dir, with the groups the system gives them.
func ownerOfFolder(dir string) (folderOwner, error) {
	uid, gid, ok := folderUser(dir)
	if !ok {
		return folderOwner{}, errors.New("the folder is root's")
	}
	o := folderOwner{Dir: dir, UID: uid, GID: gid, Groups: []int{}, Home: dir}
	u, err := user.LookupId(strconv.Itoa(uid))
	if err != nil {
		// A user this machine has no name for, such as one from a container: all it says of their
		// groups is the folder's.
		if gid == 0 {
			return o, errors.New("this machine does not know the user, and the folder's group is root's")
		}
		return o, nil
	}
	if o.GID, err = strconv.Atoi(u.Gid); err != nil {
		return o, err
	}
	o.Name, o.Home = u.Username, cmp.Or(u.HomeDir, dir)
	ids, err := u.GroupIds()
	if err != nil {
		return o, fmt.Errorf("the user's groups cannot be read: %w", err)
	}
	for _, id := range ids {
		if n, err := strconv.Atoi(id); err == nil {
			o.Groups = append(o.Groups, n)
		}
	}
	if runtime.GOOS == "darwin" && len(o.Groups) > maxGroups {
		o.Groups = o.Groups[:maxGroups]
	}
	return o, nil
}

// folderUser returns the user whose rights a command of root's on dir needs, when that is not root:
// the owner of dir, or of a link on the way to it, or of the folder dir would be made in.
func folderUser(dir string) (uid, gid int, ok bool) {
	if os.Geteuid() != 0 {
		return 0, 0, false
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return 0, 0, false
	}
	var last unix.Stat_t
	follow(abs, func(_, _ string, st unix.Stat_t, _ []string) bool {
		link := st.Mode&unix.S_IFMT == unix.S_IFLNK
		if !link || st.Uid != 0 {
			last = st
		}
		return !link || st.Uid == 0
	})
	return int(last.Uid), int(last.Gid), last.Uid != 0
}

// follow goes along the path abs from the root folder, links included. It calls see for each part
// that is there, with the folder the part is in and the parts still to come, until see returns false.
func follow(abs string, see func(folder, name string, st unix.Stat_t, rest []string) bool) {
	folder, rest := "/", strings.Split(abs, "/")
	for links := 0; len(rest) > 0; {
		name := rest[0]
		rest = rest[1:]
		if name == "" || name == "." {
			continue
		}
		next := filepath.Join(folder, name)
		var st unix.Stat_t
		if unix.Lstat(next, &st) != nil || !see(folder, name, st, rest) {
			return
		}
		if st.Mode&unix.S_IFMT != unix.S_IFLNK {
			folder = next
			continue
		}
		target, err := os.Readlink(next)
		if links++; err != nil || links > 40 {
			return
		}
		if filepath.IsAbs(target) {
			folder = "/"
		}
		rest = append(strings.Split(target, "/"), rest...)
	}
}

// splitAtOwner splits the path dir for root where another user's folder begins: that user can lead
// what comes after base elsewhere, so root opens it with os.Root. For anybody else, and when all of
// the path is root's, base is dir and rest is ".".
func splitAtOwner(dir string) (base, rest string) {
	base, rest = dir, "."
	abs, err := filepath.Abs(dir)
	if os.Geteuid() != 0 || err != nil {
		return base, rest
	}
	follow(abs, func(folder, name string, st unix.Stat_t, more []string) bool {
		if st.Uid == 0 {
			return true
		}
		if st.Mode&unix.S_IFMT == unix.S_IFLNK {
			base, more = folder, append([]string{name}, more...)
		} else {
			base = filepath.Join(folder, name)
		}
		rest = cmp.Or(filepath.Join(more...), ".")
		return false
	})
	return base, rest
}

// becomeUser gives up root for uid, gid and groups, for good. The capabilities the process had go
// with it.
func becomeUser(uid, gid int, groups []int) error {
	if err := syscall.Setgroups(groups); err != nil {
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
	if uid != 0 && syscall.Setuid(0) == nil {
		return errors.New("the system would let it become root again")
	}
	return nil
}

// runAsOwner runs the command in args as the user who owns dir, and returns its exit code. This
// process stays root's: it opens the files the command names, passes signals on and waits.
func runAsOwner(dir string, args []string, getenv func(string) string) int {
	owner, err := ownerOfFolder(dir)
	if err != nil {
		return complain(os.Stderr, 1, "can't go on as user %d, who owns %s: %v", owner.UID, dir, err)
	}
	cmd, conn, alive, err := startAsOwner(owner)
	if err != nil {
		return complain(os.Stderr, 1, "can't go on as user %d, who owns %s: %v", owner.UID, dir, err)
	}
	defer alive.Close()
	opener := &named.Server{UID: owner.UID, Groups: append([]int{owner.GID}, owner.Groups...)}
	opener.Rules = namedFiles(args, getenv, opener.Steered)
	if len(args) > 0 && args[0] == "update" {
		opener.Actions = map[string]func() (bool, error){
			restartAction: func() (bool, error) { return restartForOwner(dir, os.Stderr) }}
	}
	if len(args) > 1 && args[0] == "server" && args[1] == "status" {
		opener.Actions = map[string]func() (bool, error){runningAction: serviceRunning}
	}
	go func() {
		defer conn.Close()
		_ = opener.Serve(conn)
	}()
	_ = cmd.Wait() // the state says how it ended
	if ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal())
	}
	return cmd.ProcessState.ExitCode()
}

// restartForOwner starts the service again for `update`, with root's rights. Replaced in tests.
var restartForOwner = restartService

// startAsOwner starts this program again as root, for it to become owner at once. It returns the
// socket the new process asks for files on, and what to keep open while this process lives.
func startAsOwner(owner folderOwner) (*exec.Cmd, *net.UnixConn, io.Closer, error) {
	mark, err := json.Marshal(owner)
	if err != nil {
		return nil, nil, nil, err
	}
	ours, theirs, err := socketPair()
	if err != nil {
		return nil, nil, nil, err
	}
	defer theirs.Close()
	r, w, err := os.Pipe()
	if err != nil {
		ours.Close()
		return nil, nil, nil, err
	}
	defer r.Close()
	exe := thisProgram
	if _, err := os.Stat(exe); err != nil {
		if exe, err = os.Executable(); err != nil {
			ours.Close()
			w.Close()
			return nil, nil, nil, err
		}
	}
	cmd := exec.Command(exe)
	cmd.Args = os.Args
	cmd.Env = append(os.Environ(), asOwnerEnv+"="+string(mark))
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.ExtraFiles = []*os.File{openerFD - 3: theirs, aliveFD - 3: r}
	// In a session of its own no program of the owner's can type in the administrator's terminal.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	// The terminal's Ctrl+C reaches this process alone.
	signals := make(chan os.Signal, 8)
	for _, s := range []os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT} {
		if !signal.Ignored(s) {
			signal.Notify(signals, s)
		}
	}
	if err := cmd.Start(); err != nil {
		ours.Close()
		w.Close()
		return nil, nil, nil, err
	}
	go func() {
		for s := range signals {
			_ = cmd.Process.Signal(s)
		}
	}()
	return cmd, ours, w, nil
}

// socketPair returns the two ends of a socket, which the programs this process starts do not get.
func socketPair() (*net.UnixConn, *os.File, error) {
	syscall.ForkLock.RLock()
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err == nil {
		unix.CloseOnExec(fds[0])
		unix.CloseOnExec(fds[1])
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return nil, nil, err
	}
	theirs := os.NewFile(uintptr(fds[1]), "opener")
	ours, err := socketAt(fds[0])
	if err != nil {
		theirs.Close()
		return nil, nil, err
	}
	return ours, theirs, nil
}

// socketAt makes a connection of the socket fd, which it closes: the connection has its own.
func socketAt(fd int) (*net.UnixConn, error) {
	f := os.NewFile(uintptr(fd), "opener")
	if f == nil {
		return nil, os.ErrInvalid
	}
	defer f.Close()
	c, err := net.FileConn(f)
	if err != nil {
		return nil, err
	}
	conn, ok := c.(*net.UnixConn)
	if !ok {
		c.Close()
		return nil, errors.New("not a unix socket")
	}
	return conn, nil
}

// resumeAsOwner is the first thing the program does. In the process runAsOwner started it gives up
// root for the folder's owner, or ends the process. Starting another program after that would open
// this process to the owner's other processes, so the command goes on in it.
func resumeAsOwner() {
	mark, marked := os.LookupEnv(asOwnerEnv)
	_ = os.Unsetenv(asOwnerEnv)
	if !marked || os.Geteuid() != 0 {
		return
	}
	var owner folderOwner
	err := json.Unmarshal([]byte(mark), &owner)
	if err == nil && (owner.UID <= 0 || owner.Dir == "") {
		err = errors.New("it is not said which user")
	}
	if err == nil {
		err = becomeOwner(owner)
	}
	if err != nil {
		os.Exit(complain(os.Stderr, 1, "can't go on as user %d, who owns %s: %v", owner.UID, owner.Dir, err))
	}
}

func becomeOwner(owner folderOwner) error {
	keepFiles()
	conn, err := socketAt(openerFD)
	if err != nil {
		return err
	}
	if err := becomeUser(owner.UID, owner.GID, owner.Groups); err != nil {
		return err
	}
	if err := closeToItsUser(); err != nil {
		return err
	}
	named.Use(conn)
	alive := os.NewFile(aliveFD, "alive")
	go func() {
		_, _ = io.Copy(io.Discard, alive)
		_ = syscall.Kill(os.Getpid(), syscall.SIGTERM) // root's process is gone
	}()
	asOwner = &ownerRun{dir: owner.Dir, getenv: ownerEnvironment(owner)}
	return nil
}

// keepFiles closes what this process got from root's shell besides its own files, and keeps those
// from the programs it starts.
func keepFiles() {
	var fds []int
	if f, err := os.Open("/dev/fd"); err == nil {
		names, _ := f.Readdirnames(-1)
		f.Close()
		for _, name := range names {
			if fd, err := strconv.Atoi(name); err == nil {
				fds = append(fds, fd)
			}
		}
	}
	if len(fds) == 0 {
		for fd := range 1024 {
			fds = append(fds, fd)
		}
	}
	for _, fd := range fds {
		if fd <= 2 {
			continue
		}
		if fd == openerFD || fd == aliveFD {
			unix.CloseOnExec(fd)
			continue
		}
		// The runtime's own files are closed for other programs already.
		if flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0); err == nil && flags&unix.FD_CLOEXEC == 0 {
			_ = unix.Close(fd)
		}
	}
}

// Variables the programs a command starts keep from root's environment. The others can hold what is
// not for the folder's owner, who can read the environment of their programs.
var (
	passedOn         = []string{"PATH", "LANG", "LANGUAGE", "TERM", "TZ", "NO_COLOR", "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "ALL_PROXY"}
	passedOnPrefixes = []string{"LC_", "SSL_CERT_", "INCENTRU_"}
	// Secrets for the command itself, which looks them up in root's environment.
	secret         = []string{"INCENTRU_SETUP_KEY"}
	secretPrefixes = []string{"INCENTRU_SECRET_"}
	// Root's desktop and temporary folder, which are of no use to another user.
	rootsOwn         = []string{"DISPLAY", "WAYLAND_DISPLAY", "XAUTHORITY", "DBUS_SESSION_BUS_ADDRESS", "TMPDIR"}
	rootsOwnPrefixes = []string{"XDG_"}
)

// ownerEnvironment makes this process's environment owner's, and returns what looks a variable up
// in the environment root typed the command in, with the same home and user. The programs the
// command starts are told the folder it works in: they could find another one, such as the owner's
// own. The command itself is not, as it treats a folder somebody chose differently.
func ownerEnvironment(owner folderOwner) func(string) string {
	all := map[string]string{}
	for _, kv := range os.Environ() {
		if name, v, ok := strings.Cut(kv, "="); ok && !matches(name, rootsOwn, rootsOwnPrefixes) {
			all[name] = v
		}
	}
	all["HOME"], all["USER"], all["LOGNAME"] = owner.Home, owner.Name, owner.Name
	os.Clearenv()
	for name, v := range all {
		if v != "" && (name == "HOME" || name == "USER" || name == "LOGNAME" ||
			matches(strings.ToUpper(name), passedOn, passedOnPrefixes) && !matches(name, secret, secretPrefixes)) {
			_ = os.Setenv(name, v)
		}
	}
	if dir, err := filepath.Abs(owner.Dir); err == nil && owner.Dir != "" {
		_ = os.Setenv("INCENTRU_STATE_DIR", dir)
	}
	return func(name string) string { return all[name] }
}

func matches(name string, names, prefixes []string) bool {
	return slices.Contains(names, name) ||
		slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(name, p) })
}
