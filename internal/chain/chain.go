// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package chain keeps a record file whose lines are linked: each JSON line carries its entry
// number and the SHA-256 of the line before it, so a line changed, removed or inserted anywhere
// but at the very end no longer fits the line after it. Appends from several processes are
// serialised by a lock file next to the record. When the record grows past its size it moves to
// path+".1" and the numbering carries on in a fresh file.
package chain

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/InCentru/incentru/internal/fileutil"
)

// tailWindow is how much of a record's end Append reads to find its last line.
const tailWindow = 64 << 10

// Link is the part of a line that ties it to the one before. Embed it first in a line's struct.
type Link struct {
	// Seq is the entry's number, counted from the record's first entry, across rotation.
	Seq uint64 `json:"seq,omitempty"`
	// Prev is the hex SHA-256 of the previous line's exact bytes, without its newline. Entry 1
	// has none.
	Prev string `json:"prev,omitempty"`
}

// SetLink sets the link; Append calls it.
func (l *Link) SetLink(n Link) { *l = n }

// Linked is a line that carries a Link.
type Linked interface{ SetLink(Link) }

// Hash is the hex SHA-256 of a line's bytes, without its newline.
func Hash(line []byte) string {
	sum := sha256.Sum256(line)
	return hex.EncodeToString(sum[:])
}

// Append links entry to the record's last line and appends it as one JSON line. The record moves
// to path+".1" first when the line would take it past max bytes.
func Append(path string, max int64, entry Linked) error {
	unlock, err := fileutil.Lock(path + ".lock")
	if err != nil {
		return err
	}
	defer unlock()

	tail, size, torn, err := lastLine(path)
	if err != nil {
		return err
	}
	if size == 0 {
		if tail, _, _, err = lastLine(path + ".1"); err != nil {
			return err
		}
	}
	next := Link{Seq: 1}
	var prev Link
	if tail != nil && json.Unmarshal(tail, &prev) == nil && prev.Seq > 0 {
		next = Link{Seq: prev.Seq + 1, Prev: Hash(tail)}
	}
	entry.SetLink(next)
	line, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	if size > 0 && size+int64(len(line))+1 > max {
		if err := os.Rename(path, path+".1"); err != nil {
			return err
		}
		torn = false
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	out := append(line, '\n')
	if torn {
		// The last write stopped part way: end that line so this one starts on its own.
		out = append([]byte{'\n'}, out...)
	}
	_, err = f.Write(out)
	return errors.Join(err, f.Close())
}

// lastLine returns the last whole line of path, the file's size, and whether the file ends part
// way through a line (a write that stopped). A part-written line is passed over: the line before
// it is returned. A missing file has no line and size 0.
func lastLine(path string) (line []byte, size int64, torn bool, err error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, false, nil
	}
	if err != nil {
		return nil, 0, false, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, 0, false, err
	}
	size = st.Size()
	if size == 0 {
		return nil, 0, false, nil
	}
	start := max(size-tailWindow, 0)
	buf := make([]byte, size-start)
	if _, err := f.ReadAt(buf, start); err != nil && !errors.Is(err, io.EOF) {
		return nil, 0, false, err
	}
	torn = buf[len(buf)-1] != '\n'
	buf = bytes.TrimSuffix(buf, []byte{'\n'})
	i := bytes.LastIndexByte(buf, '\n')
	tail := buf[i+1:]
	if !torn && (i >= 0 || start == 0) && json.Valid(tail) {
		return tail, size, false, nil
	}
	// A complete entry can lack only its newline. Read back through any
	// fragments, including across rotation, before assigning the next number.
	var before []byte
	err = readLines(path, func(_ string, _ int, raw []byte) {
		var l Link
		if json.Unmarshal(raw, &l) == nil && l.Seq > 0 {
			before, line = line, raw
		}
	})
	if torn && before != nil && bytes.Equal(line, tail) {
		var prev, last Link
		_ = json.Unmarshal(before, &prev)
		_ = json.Unmarshal(line, &last)
		if !last.Follows(Head{Seq: prev.Seq, Hash: Hash(before)}) {
			line = before
		}
	}
	return line, size, torn, err
}

// Follows reports whether l continues head, including the start of a record.
func (l Link) Follows(head Head) bool {
	return l.Seq != 0 && l.Seq == head.Seq+1 && l.Prev == head.Hash
}

// Head names a record's last entry: its number and the hash of its line.
type Head struct {
	Seq  uint64
	Hash string
}

// Break is the first line that does not fit the line before it.
type Break struct {
	Kind string
	// Seq is the entry's number, 0 when the line has none or cannot be read.
	Seq uint64
	// After is the number of the last entry that fitted, 0 when there is none.
	After uint64
	// File and Line say where the line is: the file's name and its line number in it, from 1.
	File string
	Line int
	// Problem says in words what does not fit.
	Problem string
	// Entry is the line that does not fit and Before the line before it, raw, for the record's
	// own code to describe. Before is nil when there is none.
	Entry, Before []byte
}

// String says in words which line does not fit and why.
func (b *Break) String() string {
	if b.Seq == 0 {
		return fmt.Sprintf("line %d of %s %s", b.Line, b.File, b.Problem)
	}
	return fmt.Sprintf("entry %d %s", b.Seq, b.Problem)
}

// Cut locates an interrupted write between linked entries or at the end.
type Cut struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	After  uint64 `json:"after"`
	Before []byte `json:"-"`
}

// Report is the result of checking a record.
type Report struct {
	// Entries is how many numbered entries the record holds.
	Entries int
	// Unchained is how many lines come before the first numbered entry without a number.
	Unchained int
	// First and Last are the numbers of the first and last entries held; entries before First
	// have rotated out.
	First, Last uint64
	// Head is the last entry, and Tail its line.
	Head Head
	Tail []byte
	// Break is the first line that does not fit, nil when every line does.
	Break *Break
	Cut   []Cut
	// Following counts the consecutive entries that fit after the last break.
	Following int
	// Lines counts readable entries, including those without a number.
	Lines int
}

// Intact reports whether every line fits the one before it.
func (r Report) Intact() bool { return r.Break == nil }

// Check reads path+".1" then path and checks that each line follows the one before it. It keeps
// the first line that does not fit and reads on, so the counts and the head cover the whole
// record. Missing files are empty.
func Check(path string) (Report, error) {
	if unlock, err := fileutil.Lock(path + ".lock"); err == nil {
		defer unlock()
	}
	return checkUnlocked(path)
}

func checkUnlocked(path string) (Report, error) {
	var rep Report
	var pending []Cut
	var fragment []byte
	fail := func(kind, file string, n int, seq uint64, problem string, line []byte) {
		rep.Following = 0
		if rep.Break == nil {
			rep.Break = &Break{Kind: kind, Seq: seq, After: rep.Last, File: file, Line: n, Problem: problem,
				Entry: line, Before: rep.Tail}
		}
	}
	err := readLines(path, func(file string, n int, line []byte) {
		var l Link
		if json.Unmarshal(line, &l) != nil {
			if !json.Valid(line) {
				if len(pending) == 0 {
					fragment = line
				}
				pending = append(pending, Cut{File: file, Line: n, After: rep.Last, Before: rep.Tail})
				return
			}
			// A readable line with a malformed link cannot be a partial write.
			l = Link{}
		}
		if len(pending) > 0 {
			if l.Follows(rep.Head) {
				rep.Cut = append(rep.Cut, pending...)
			} else {
				fail("unreadable", pending[0].File, pending[0].Line, 0, "cannot be read", fragment)
			}
			pending, fragment = nil, nil
		}
		rep.Lines++
		if l.Seq == 0 {
			if rep.Entries == 0 {
				rep.Unchained++
				return
			}
			fail("unnumbered", file, n, 0, "has no entry number", line)
			return
		}
		rep.Entries++
		switch {
		case rep.Entries == 1:
			rep.First = l.Seq
			if l.Seq == 1 && l.Prev != "" {
				fail("start", file, n, l.Seq, "is entry 1 but names an entry before it", line)
			} else if l.Seq > 1 && rep.Unchained > 0 {
				fail("start", file, n, l.Seq, fmt.Sprintf("is entry %d: the entries before it are missing", l.Seq), line)
			}
		case l.Seq == 1 && l.Prev == "":
			fail("restarted", file, n, l.Seq, "starts the numbering again", line)
		case l.Seq != rep.Last+1:
			fail("gap", file, n, l.Seq, fmt.Sprintf("is numbered %d where %d was due", l.Seq, rep.Last+1), line)
		case l.Prev != rep.Head.Hash:
			fail("changed", file, n, l.Seq, fmt.Sprintf("does not follow entry %d: one of the two was changed", rep.Last), line)
		case rep.Break != nil:
			rep.Following++
		}
		rep.Last = l.Seq
		rep.Head, rep.Tail = Head{Seq: l.Seq, Hash: Hash(line)}, line
	})
	rep.Cut = append(rep.Cut, pending...)
	return rep, err
}

// HashAt returns the hash of entry seq's line as the record holds it now; ok is false when the
// record holds no such entry.
func HashAt(path string, seq uint64) (hash string, ok bool, err error) {
	err = eachLine(path, func(_ string, _ int, line []byte) {
		var l Link
		if json.Unmarshal(line, &l) == nil && l.Seq == seq && seq > 0 {
			hash, ok = Hash(line), true
		}
	})
	return hash, ok, err
}

// Lines calls fn with each line of path+".1" then path, without its newline, and with the
// file's name and the line's number in it. Empty lines are skipped. fn may keep the line. The
// record's lock is held while fn runs, so fn should only collect: appends wait for it.
func Lines(path string, fn func(file string, n int, line []byte)) error { return eachLine(path, fn) }

// eachLine calls fn with each line of path+".1" then path, without its newline. Empty lines are
// skipped. It holds the record's lock while it reads, when it can take it, so a move to ".1"
// cannot happen between the two files.
func eachLine(path string, fn func(file string, n int, line []byte)) error {
	if unlock, err := fileutil.Lock(path + ".lock"); err == nil {
		defer unlock()
	}
	return readLines(path, fn)
}

func readLines(path string, fn func(file string, n int, line []byte)) error {
	for _, name := range []string{path + ".1", path} {
		f, err := os.Open(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		err = scanLines(f, filepath.Base(name), fn)
		f.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func scanLines(f *os.File, name string, fn func(string, int, []byte)) error {
	r := bufio.NewReader(f)
	for n := 1; ; n++ {
		line, err := r.ReadBytes('\n')
		line = bytes.TrimSuffix(line, []byte{'\n'})
		if len(line) > 0 {
			fn(name, n, line)
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				return err
			}
			break
		}
	}
	return nil
}

// ArchiveLines reads the two halves of an immutable record named by a
// restart note. Never follow a link or an arbitrary path from the log.
func ArchiveLines(path, name string) ([][]byte, error) {
	if !IsArchive(filepath.Base(path), name) {
		return nil, errors.New("invalid archive name")
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var lines [][]byte
	for _, part := range []string{name + ".1", name} {
		f, err := fileutil.OpenOwn(root, part)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		err = scanLines(f, part, func(_ string, _ int, line []byte) { lines = append(lines, line) })
		f.Close()
		if err != nil {
			return nil, err
		}
	}
	return lines, nil
}
