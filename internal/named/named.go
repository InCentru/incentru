// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package named opens the files a person names on the command line.
//
// Usually each function is the one of package os with the same name. A command that root types on
// another user's state folder runs as that user, who may not reach a file root names. A small
// process that stays root then opens the named files for the command (Server), and only those: the
// command asks it over a socket (Use) and gets the open file back. What that process does not open,
// the command opens with its own rights. The files it makes are root's, and only root can open them.
package named

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"

	"github.com/InCentru/incentru/internal/fileutil"
)

// May is what a command may do with a file it was given.
type May string

const (
	Read    May = "read"    // read the file, or list the folder
	Write   May = "write"   // make the file, or replace what is in it
	New     May = "new"     // make the file, which must not exist, and remove it again
	Append  May = "append"  // add to the file's end, making it when there is none
	Replace May = "replace" // put a whole new file in its place at once
	Tree    May = "tree"    // read everything in the folder
)

// Rule lets a command do one thing with one path.
type Rule struct {
	Path string
	May  May
}

// request asks the process that stayed root for something. Do is an action's name (Ask); the
// others are about Path.
type request struct {
	May    May    `json:"may,omitempty"`
	Remove bool   `json:"remove,omitempty"`
	Path   string `json:"path,omitempty"`
	Data   []byte `json:"data,omitempty"`
	Do     string `json:"do,omitempty"`
}

// remote sends a request and returns its answer, or errYourself. It is nil when this process opens
// every file itself.
var remote func(request) (*os.File, bool, error)

// errYourself is the answer for a path this process must open with its own rights.
var errYourself = errors.New("not opened for this command")

// OpenFile opens a named file as os.OpenFile does.
func OpenFile(name string, flag int, perm fs.FileMode) (*os.File, error) {
	if may := mayFor(flag); remote != nil && may != "" {
		f, _, err := remote(request{May: may, Path: name})
		if !errors.Is(err, errYourself) {
			return f, err
		}
	}
	return os.OpenFile(name, flag, perm)
}

// mayFor is what opening a file with flag does, or "" for a way no command opens a named file.
func mayFor(flag int) May {
	switch flag {
	case os.O_RDONLY:
		return Read
	case os.O_WRONLY | os.O_CREATE | os.O_TRUNC:
		return Write
	case os.O_WRONLY | os.O_CREATE | os.O_EXCL:
		return New
	case os.O_WRONLY | os.O_CREATE | os.O_APPEND:
		return Append
	}
	return ""
}

// Open opens a named file or folder to read it.
func Open(name string) (*os.File, error) { return OpenFile(name, os.O_RDONLY, 0) }

// ReadFile reads a named file.
func ReadFile(name string) ([]byte, error) {
	if remote == nil {
		return os.ReadFile(name)
	}
	f, err := Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// WriteFile makes a named file with data in it, or replaces what is in it.
func WriteFile(name string, data []byte, perm fs.FileMode) error {
	if remote == nil {
		return os.WriteFile(name, data, perm)
	}
	f, err := OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Close())
}

// ReplaceFile puts a file with data in the place of a named file: a crash leaves the old one or the
// new one.
func ReplaceFile(name string, data []byte, perm fs.FileMode) error {
	if remote != nil {
		_, _, err := remote(request{May: Replace, Path: name, Data: data})
		if !errors.Is(err, errYourself) {
			return err
		}
	}
	return fileutil.WriteAtomic(filepath.Dir(name), filepath.Base(name), data, perm)
}

// Remove removes a file that this command made with os.O_EXCL.
func Remove(name string) error {
	if remote != nil {
		_, _, err := remote(request{Remove: true, Path: name})
		if !errors.Is(err, errYourself) {
			return err
		}
	}
	return os.Remove(name)
}

// Ask has the process that stayed root do an action it offers this command, and returns whether
// there was anything to do. Without such a process it fails.
func Ask(action string) (bool, error) {
	if remote == nil {
		return false, errors.New("no process does this for the command")
	}
	_, done, err := remote(request{Do: action})
	if errors.Is(err, errYourself) {
		err = errors.New("this command may not ask for it")
	}
	return done, err
}

// DirFS is a named folder and what is in it.
func DirFS(dir string) fs.FS {
	if remote == nil {
		return os.DirFS(dir)
	}
	return dirFS(dir)
}

type dirFS string

func (d dirFS) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	f, err := Open(filepath.Join(string(d), filepath.FromSlash(name)))
	if err != nil {
		var p *fs.PathError
		if errors.As(err, &p) {
			err = &fs.PathError{Op: p.Op, Path: name, Err: p.Err}
		}
		return nil, err
	}
	return openedFile{File: f, fsys: d, name: name}, nil
}

// openedFile is a file of a dirFS. What a folder's entries say of themselves comes from opening
// them, as this process may not reach them by their path.
type openedFile struct {
	*os.File
	fsys fs.FS
	name string
}

func (f openedFile) ReadDir(n int) ([]fs.DirEntry, error) {
	entries, err := f.File.ReadDir(n)
	for i, e := range entries {
		entries[i] = openedEntry{DirEntry: e, fsys: f.fsys, name: path.Join(f.name, e.Name())}
	}
	return entries, err
}

type openedEntry struct {
	fs.DirEntry
	fsys fs.FS
	name string
}

func (e openedEntry) Info() (fs.FileInfo, error) {
	if e.Type()&^fs.ModeDir != 0 { // a link, or something that is not to be opened for its size
		return e.DirEntry.Info()
	}
	return fs.Stat(e.fsys, e.name)
}
