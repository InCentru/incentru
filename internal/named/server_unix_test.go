// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package named

import (
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

const theUser = 4321

// serve has a server with rules open files for this process, until the test ends.
func serve(t *testing.T, s *Server) {
	t.Helper()
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	var ends [2]*net.UnixConn
	for i, fd := range fds {
		f := os.NewFile(uintptr(fd), "end")
		c, err := net.FileConn(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		ends[i] = c.(*net.UnixConn)
	}
	s.UID, s.Groups = theUser, []int{theUser}
	done := make(chan struct{})
	go func() { defer close(done); _ = s.Serve(ends[0]) }()
	Use(ends[1])
	t.Cleanup(func() {
		remote = nil
		ends[1].Close()
		<-done
		ends[0].Close()
	})
}

// open asks the server alone, with no second try of this process's own.
func open(path string, may May) error {
	f, _, err := remote(request{May: may, Path: path, Data: []byte("new")})
	if f != nil {
		f.Close()
	}
	return err
}

func put(t *testing.T, path, text string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func holds(t *testing.T, path, want string) {
	t.Helper()
	if b, err := os.ReadFile(path); err != nil || string(b) != want {
		t.Errorf("%s holds %q, %v; want %q", path, b, err, want)
	}
}

// Without a server each function is the one of package os.
func TestFilesAreOpenedHereWithoutAServer(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a")
	if err := WriteFile(path, []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ReplaceFile(path, []byte("two"), 0o600); err != nil {
		t.Fatal(err)
	}
	if b, err := ReadFile(path); err != nil || string(b) != "two" {
		t.Errorf("read %q, %v", b, err)
	}
	if err := Remove(path); err != nil {
		t.Error(err)
	}
	if _, err := Open(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing file gives %v", err)
	}
	if _, err := Ask("anything"); err == nil {
		t.Error("an action was done with nobody to do it")
	}
}

func TestRootOpensEachFileForItsUse(t *testing.T) {
	needsRoot(t)
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	put(t, at("read"), "text")
	put(t, at("write"), "longer than before")
	put(t, at("append"), "one,")
	put(t, at("replace"), "old")
	put(t, at("other"), "not named")
	if err := os.MkdirAll(at("tree/in"), 0o700); err != nil {
		t.Fatal(err)
	}
	put(t, at("tree/in/file"), "deep")
	var asked atomic.Int32
	serve(t, &Server{Rules: []Rule{{at("read"), Read}, {at("write"), Write}, {at("new"), New}, {at("append"), Append},
		{at("append2"), Append}, {at("replace"), Replace}, {at("missing"), Read}, {at("no/folder"), Write}, {at("tree"), Tree}, {at("write"), New}},
		Actions: map[string]func() (bool, error){"act": func() (bool, error) { asked.Add(1); return true, errors.New("half done") }}})

	if b, err := ReadFile(at("read")); err != nil || string(b) != "text" {
		t.Errorf("read %q, %v", b, err)
	}
	if err := WriteFile(at("write"), []byte("short"), 0o600); err != nil {
		t.Error(err)
	}
	holds(t, at("write"), "short")
	for _, name := range []string{"append", "append2"} {
		f, err := OpenFile(at(name), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.WriteString("two")
		f.Close()
	}
	holds(t, at("append"), "one,two")
	holds(t, at("append2"), "two")
	if err := ReplaceFile(at("replace"), []byte("new"), 0o600); err != nil {
		t.Error(err)
	}
	holds(t, at("replace"), "new")

	// What the system answers stays what it is.
	for path, want := range map[string]error{at("missing"): fs.ErrNotExist, at("no/folder"): fs.ErrNotExist} {
		may := Read
		if path == at("no/folder") {
			may = Write
		}
		err := open(path, may)
		var p *fs.PathError
		if !errors.Is(err, want) || !errors.As(err, &p) || p.Path != path {
			t.Errorf("%s: %v", path, err)
		}
	}
	if err := open(at("write"), New); !errors.Is(err, fs.ErrExist) {
		t.Errorf("a new file in the place of an old one: %v", err)
	}

	// The command may remove the file it made, and no other.
	f, err := OpenFile(at("new"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		t.Fatal(err)
	}
	if info, err := f.Stat(); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("a new file is open to others: %v, %v", info.Mode(), err)
	}
	f.Close()
	if _, _, err := remote(request{Remove: true, Path: at("write")}); !errors.Is(err, errYourself) {
		t.Errorf("a file that was there before was removed: %v", err)
	}
	if err := Remove(at("new")); err != nil {
		t.Error(err)
	}
	if _, err := os.Lstat(at("new")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the new file is still there: %v", err)
	}

	// A folder with everything in it.
	var seen []string
	if err := fs.WalkDir(DirFS(at("tree")), ".", func(name string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			info, ierr := d.Info()
			if ierr != nil || info.Size() != 4 {
				t.Errorf("%s: %v, %v", name, info, ierr)
			}
			seen = append(seen, name)
		}
		return err
	}); err != nil || strings.Join(seen, " ") != "in/file" {
		t.Errorf("the folder holds %v, %v", seen, err)
	}

	// Another path, or another use of a named one.
	for _, c := range []struct {
		path string
		may  May
	}{{at("other"), Read}, {at("read"), Write}, {at("read"), Append}, {at("write"), Read}, {at("tree/in/file"), Write},
		{at("tree/../other"), Read}, {at("tree2"), Read}, {at("read"), Tree}, {at("read"), "else"}, {"", Read}} {
		if err := open(c.path, c.may); !errors.Is(err, errYourself) {
			t.Errorf("%s was opened to %s: %v", c.path, c.may, err)
		}
	}
	if done, err := Ask("act"); !done || err == nil || err.Error() != "half done" || asked.Load() != 1 {
		t.Errorf("the action: %v, %v, done %d times", done, err, asked.Load())
	}
	if _, err := Ask("other"); err == nil {
		t.Error("an action nobody offered was done")
	}
}

// A path the command's user can lead elsewhere is theirs to open, not root's.
func TestRootOpensNothingTheUserSteers(t *testing.T) {
	needsRoot(t)
	base := t.TempDir()
	dir := func(name string, mode fs.FileMode, uid, gid int) string {
		path := filepath.Join(base, name)
		if err := errors.Join(os.Mkdir(path, 0o700), os.Chown(path, uid, gid), os.Chmod(path, mode)); err != nil {
			t.Fatal(err)
		}
		return path
	}
	link := func(target, path string, uid int) string {
		if err := errors.Join(os.Symlink(target, path), os.Lchown(path, uid, uid)); err != nil {
			t.Fatal(err)
		}
		return path
	}
	roots := dir("roots", 0o755, 0, 0)
	secret := put(t, filepath.Join(roots, "secret"), "secret")
	theirs := dir("theirs", 0o755, theUser, theUser)
	group := dir("group", 0o775, 0, theUser)
	everyone := dir("everyone", 0o777, 0, 0)
	shared := dir("shared", 0o777|fs.ModeSticky, 0, 0)
	other := dir("other", 0o775, 77, 77)
	for _, d := range []string{theirs, group, everyone, shared, other} {
		put(t, filepath.Join(d, "file"), "text")
	}
	theirFile := put(t, filepath.Join(shared, "their-file"), "text")
	if err := os.Chown(theirFile, theUser, theUser); err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(shared, "second")
	if err := os.Link(put(t, filepath.Join(roots, "linked"), "linked"), second); err != nil {
		t.Fatal(err)
	}
	secondLink := filepath.Join(shared, "second-link")
	if err := os.Link(link(secret, filepath.Join(roots, "linked-link"), 0), secondLink); err != nil {
		t.Fatal(err)
	}
	refused := []string{secondLink, filepath.Join(theirs, "file"), filepath.Join(theirs, "none"), filepath.Join(group, "file"),
		filepath.Join(everyone, "file"), filepath.Join(everyone, "none"), second,
		link(secret, filepath.Join(shared, "their-link"), theUser), link(roots, filepath.Join(shared, "their-way"), theUser) + "/secret",
		link(filepath.Join(theirs, "file"), filepath.Join(roots, "into-theirs"), 0)}
	opened := []string{secret, filepath.Join(shared, "file"), filepath.Join(other, "file"),
		link("secret", filepath.Join(roots, "own-link"), 0), link("../roots/secret", filepath.Join(shared, "roots-link"), 0)}
	loop := link(filepath.Join(roots, "loop"), filepath.Join(roots, "loop"), 0)

	s := &Server{}
	for _, p := range append(append([]string{loop, theirFile}, refused...), opened...) {
		for _, may := range []May{Read, Write, New, Append, Replace} {
			s.Rules = append(s.Rules, Rule{p, may})
		}
	}
	serve(t, s)
	for _, p := range refused {
		for _, may := range []May{Read, Write, New, Append, Replace} {
			if err := open(p, may); !errors.Is(err, errYourself) {
				t.Errorf("%s was opened to %s: %v", p, may, err)
			}
		}
		if !s.Steered(p) {
			t.Errorf("%s does not count as theirs", p)
		}
	}
	for _, may := range []May{Write, Append, Replace} {
		if err := open(theirFile, may); !errors.Is(err, errYourself) {
			t.Errorf("their file was opened to %s: %v", may, err)
		}
	}
	if err := open(theirFile, Read); err != nil {
		t.Errorf("their file in a shared folder: %v", err)
	}
	if err := open(loop, Read); !errors.Is(err, syscall.ELOOP) {
		t.Errorf("a loop of links gives %v", err)
	}
	holds(t, secret, "secret")
	for _, p := range opened {
		if s.Steered(p) {
			t.Errorf("%s counts as theirs", p)
		}
		for _, may := range []May{Read, Append, Write, Replace} {
			if err := open(p, may); err != nil {
				t.Errorf("%s was not opened to %s: %v", p, may, err)
			}
		}
	}
	holds(t, filepath.Join(roots, "linked"), "linked")
}

// A pipe that a shell made for root's process is the one the command reads.
func TestRootReadsItsOwnPipe(t *testing.T) {
	needsRoot(t)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	_, _ = w.WriteString("through a pipe")
	w.Close()
	path := "/dev/fd/" + strconv.Itoa(int(r.Fd()))
	serve(t, &Server{Rules: []Rule{{path, Read}}})
	f, _, err := remote(request{May: Read, Path: path})
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if b, err := io.ReadAll(f); err != nil || string(b) != "through a pipe" {
		t.Errorf("read %q, %v", b, err)
	}
}

func needsRoot(t *testing.T) {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
}
