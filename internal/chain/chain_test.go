// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package chain

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

type line struct {
	Link
	N int `json:"n"`
}

func appendN(t *testing.T, path string, max int64, from, n int) {
	t.Helper()
	for i := from; i < from+n; i++ {
		if err := Append(path, max, &line{N: i}); err != nil {
			t.Fatal(err)
		}
	}
}

func check(t *testing.T, path string) Report {
	t.Helper()
	rep, err := Check(path)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func lines(t *testing.T, path string) [][]byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Split(bytes.TrimSuffix(raw, []byte{'\n'}), []byte{'\n'})
}

func write(t *testing.T, path string, ls [][]byte) {
	t.Helper()
	if err := os.WriteFile(path, append(bytes.Join(ls, []byte{'\n'}), '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestIntact(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.log")
	appendN(t, path, 1<<20, 1, 20)
	rep := check(t, path)
	if !rep.Intact() || rep.Entries != 20 || rep.First != 1 || rep.Last != 20 {
		t.Fatalf("report = %+v", rep)
	}
	ls := lines(t, path)
	if rep.Head != (Head{20, Hash(ls[19])}) {
		t.Fatalf("head = %+v", rep.Head)
	}
	if !bytes.HasPrefix(ls[0], []byte(`{"seq":1,"n":1}`)) || !bytes.HasPrefix(ls[1], []byte(`{"seq":2,"prev":"`+Hash(ls[0])+`"`)) {
		t.Fatalf("lines = %s / %s", ls[0], ls[1])
	}
}

func TestChangedLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.log")
	appendN(t, path, 1<<20, 1, 10)
	ls := lines(t, path)
	ls[4] = bytes.Replace(ls[4], []byte(`"n":5`), []byte(`"n":6`), 1)
	write(t, path, ls)
	rep := check(t, path)
	if rep.Break == nil || rep.Break.Seq != 6 || rep.Break.After != 5 || !strings.Contains(rep.Break.Problem, "does not follow entry 5") {
		t.Fatalf("break = %+v", rep.Break)
	}
	if rep.Break.Line != 6 || rep.Break.File != "r.log" || !bytes.Equal(rep.Break.Before, ls[4]) || rep.Entries != 10 || rep.Last != 10 {
		t.Fatalf("report = %+v", rep)
	}
}

func TestRemovedLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.log")
	appendN(t, path, 1<<20, 1, 10)
	ls := lines(t, path)
	write(t, path, append(ls[:4:4], ls[5:]...))
	rep := check(t, path)
	if rep.Break == nil || rep.Break.Seq != 6 || !strings.Contains(rep.Break.Problem, "is numbered 6 where 5 was due") {
		t.Fatalf("break = %+v", rep.Break)
	}
}

func TestRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.log")
	appendN(t, path, 800, 1, 12)
	if _, err := os.Stat(path + ".1"); err != nil {
		t.Fatal("no rotation:", err)
	}
	rep := check(t, path)
	if !rep.Intact() || rep.First != 1 || rep.Last != 12 {
		t.Fatalf("report = %+v", rep)
	}
	appendN(t, path, 800, 13, 12)
	rep = check(t, path)
	if !rep.Intact() || rep.First <= 1 || rep.Last != 24 || rep.Entries != int(rep.Last-rep.First+1) {
		t.Fatalf("after a second rotation: %+v", rep)
	}
}

func TestUnchainedLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.log")
	write(t, path, [][]byte{[]byte(`{"n":0}`), []byte(`{"n":0}`)})
	appendN(t, path, 1<<20, 1, 3)
	rep := check(t, path)
	if !rep.Intact() || rep.Unchained != 2 || rep.Entries != 3 || rep.First != 1 {
		t.Fatalf("report = %+v", rep)
	}
}

func TestTornLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.log")
	appendN(t, path, 1<<20, 1, 3)
	f, _ := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	f.WriteString(`{"seq":4,"pr`)
	f.Close()
	appendN(t, path, 1<<20, 4, 2)
	rep := check(t, path)
	if !rep.Intact() || len(rep.Cut) != 1 || rep.Cut[0].Line != 4 || rep.Cut[0].After != 3 {
		t.Fatalf("break = %+v", rep.Break)
	}
	if rep.Last != 5 || rep.Entries != 5 {
		t.Fatalf("the entries after the torn line do not follow on: %+v", rep)
	}
}

func TestConcurrentAppends(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.log")
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				if err := Append(path, 1<<20, &line{N: g}); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	rep := check(t, path)
	if !rep.Intact() || rep.Entries != 400 || rep.Last != 400 {
		t.Fatalf("report = %+v", rep)
	}
}

func TestHashAt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.log")
	appendN(t, path, 1<<20, 1, 5)
	h, ok, err := HashAt(path, 3)
	if err != nil || !ok || h != Hash(lines(t, path)[2]) {
		t.Fatalf("HashAt(3) = %q %v %v", h, ok, err)
	}
	if _, ok, _ := HashAt(path, 9); ok {
		t.Fatal("HashAt(9) found an entry")
	}
}

func TestLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.log")
	appendN(t, path, 800, 1, 12)
	var got []uint64
	var files []string
	err := Lines(path, func(file string, _ int, b []byte) {
		var l line
		if err := json.Unmarshal(b, &l); err != nil {
			t.Fatal(err)
		}
		got = append(got, l.Seq)
		if len(files) == 0 || files[len(files)-1] != file {
			files = append(files, file)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 12 || got[0] != 1 || got[11] != 12 || len(files) != 2 || files[0] != "r.log.1" {
		t.Fatalf("seqs %v from %v", got, files)
	}
}

func TestCutWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.log")
	appendN(t, path, 1<<20, 1, 3)
	raw, _ := os.ReadFile(path)
	if err := os.WriteFile(path, bytes.TrimSuffix(raw, []byte("\n")), 0600); err != nil {
		t.Fatal(err)
	}
	appendN(t, path, 1<<20, 4, 1)
	if r := check(t, path); !r.Intact() || r.Last != 4 || len(r.Cut) != 0 {
		t.Fatal(r)
	}
	ls := lines(t, path)
	write(t, path, append(ls, []byte("{"), []byte("{")))
	if r := check(t, path); !r.Intact() || len(r.Cut) != 2 || r.Cut[1].After != 4 {
		t.Fatal(r)
	}
	appendN(t, path, 1<<20, 5, 1)
	if r := check(t, path); !r.Intact() || len(r.Cut) != 2 || r.Last != 5 {
		t.Fatal(r)
	}
	if _, err := StartNew(path, nil); err == nil {
		t.Fatal("set an intact log aside")
	}
}

func TestStartNew(t *testing.T) {
	for _, kind := range []string{"changed", "gap", "unreadable", "unnumbered", "restarted", "start"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "r.log")
			appendN(t, path, 1<<20, 1, 6)
			ls := lines(t, path)
			switch kind {
			case "changed":
				ls[1] = bytes.Replace(ls[1], []byte(`"n":2`), []byte(`"n":9`), 1)
			case "gap":
				ls = append(ls[:1:1], ls[2:]...)
			case "unreadable":
				ls[1] = []byte("{")
			case "unnumbered":
				ls = append(append(ls[:1:1], []byte(`{"n":0}`)), ls[1:]...)
			case "restarted":
				ls = append(ls[:2:2], ls...)
			case "start":
				ls[0] = []byte(`{"seq":1,"prev":"unknown"}`)
			}
			write(t, path+".1", ls[:2])
			write(t, path, ls[2:])
			r := check(t, path)
			if r.Intact() || r.Break.Kind != kind || r.Following < 3 || len(r.Cut) != 0 {
				t.Fatalf("%+v, %+v", r, r.Break)
			}
			name, err := ArchiveName(path)
			if err != nil {
				t.Fatal(err)
			}
			taken := filepath.Join(filepath.Dir(path), name+".1")
			write(t, taken, [][]byte{[]byte("existing")})
			old, err := StartNew(path, func(note Restart) Linked {
				if note.Kind != kind || note.Entries != r.Lines || !IsArchive("r.log", note.File) {
					t.Fatal(note)
				}
				return &line{N: 7}
			})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasSuffix(old, "-2.log") || string(lines(t, taken)[0]) != "existing" || !bytes.Equal(bytes.Join(append(lines(t, old+".1"), lines(t, old)...), nil), bytes.Join(ls, nil)) {
				t.Fatal(old)
			}
			var first Link
			if json.Unmarshal(lines(t, path)[0], &first) != nil || !first.Follows(r.Head) {
				t.Fatal(first)
			}
			appendN(t, path, 1<<20, 8, 1)
			if next := check(t, path); !next.Intact() || next.First != r.Last+1 || next.Last != r.Last+2 {
				t.Fatal(next)
			}
		})
	}
}

func TestOnlyRotatedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.log")
	write(t, path+".1", [][]byte{[]byte(`{"seq":1}`), []byte("{}")})
	old, err := StartNew(path, func(note Restart) Linked { return &line{N: 2} })
	if err != nil || !strings.HasSuffix(old, ".log.1") {
		t.Fatal(old, err)
	}
	if len(lines(t, old)) != 2 || !check(t, path).Intact() {
		t.Fatal("missing record")
	}
}

func TestArchiveCollisionLeavesBothOriginals(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.log")
	write(t, path+".1", [][]byte{[]byte(`{"seq":1}`)})
	write(t, path, [][]byte{[]byte("{}")})
	var taken string
	_, err := StartNew(path, func(note Restart) Linked {
		taken = filepath.Join(filepath.Dir(path), note.File) + ".1"
		write(t, taken, [][]byte{[]byte("existing")})
		return &line{N: 2}
	})
	if err == nil || string(lines(t, taken)[0]) != "existing" || string(lines(t, path)[0]) != "{}" || string(lines(t, path+".1")[0]) != `{"seq":1}` {
		t.Fatal(err)
	}
	if _, err := os.Stat(strings.TrimSuffix(taken, ".1")); !os.IsNotExist(err) {
		t.Fatal("left a partial archive")
	}
}

func TestStartNewWithoutHardLinks(t *testing.T) {
	t.Cleanup(func() { link = os.Link })
	link = func(string, string) error { return errors.New("no hard links here") }
	path := filepath.Join(t.TempDir(), "r.log")
	halves := map[string][]byte{path + ".1": []byte("{\"seq\":1}\n"), path: []byte("{}\n{")}
	for name, raw := range halves {
		if err := os.WriteFile(name, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// A dated name that is taken is left alone, and so are the originals.
	var taken string
	_, err := StartNew(path, func(note Restart) Linked {
		taken = filepath.Join(filepath.Dir(path), note.File) + ".1"
		write(t, taken, [][]byte{[]byte("existing")})
		return &line{N: 2}
	})
	if err == nil || string(lines(t, taken)[0]) != "existing" {
		t.Fatal(err)
	}
	if _, err := os.Stat(strings.TrimSuffix(taken, ".1")); !os.IsNotExist(err) {
		t.Fatal("left a partial archive")
	}
	for name, raw := range halves {
		if got, _ := os.ReadFile(name); !bytes.Equal(got, raw) {
			t.Fatalf("%s holds %q", name, got)
		}
	}

	old, err := StartNew(path, func(Restart) Linked { return &line{N: 2} })
	if err != nil {
		t.Fatal(err)
	}
	for name, raw := range halves {
		copied := old + strings.TrimPrefix(name, path)
		if got, _ := os.ReadFile(copied); !bytes.Equal(got, raw) {
			t.Fatalf("%s holds %q", copied, got)
		}
		if info, err := os.Stat(copied); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Fatal(info, err)
		}
	}
	if rep := check(t, path); !rep.Intact() || rep.First != 2 {
		t.Fatalf("%+v", rep)
	}
}
