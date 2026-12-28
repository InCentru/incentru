// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package chain

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/fileutil"
)

// Restart records who set a record aside and what the check found.
type Restart struct {
	User    string `json:"user"`
	File    string `json:"file"`
	Kind    string `json:"kind"`
	Entries int    `json:"entries"`
}

var dateSuffix = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}(-[0-9]+)?$`)

// IsArchive accepts only dated sibling names made for this record.
func IsArchive(file, name string) bool {
	ext := filepath.Ext(file)
	prefix := strings.TrimSuffix(file, ext) + "-until-"
	return strings.HasPrefix(name, prefix) && strings.HasSuffix(name, ext) &&
		dateSuffix.MatchString(strings.TrimSuffix(strings.TrimPrefix(name, prefix), ext))
}

// ArchiveName previews the next available name. Both halves share the same suffix.
func ArchiveName(path string) (string, error) {
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(path, ext) + "-until-" + time.Now().Format(time.DateOnly)
	for i := 1; ; i++ {
		name := base
		if i > 1 {
			name += fmt.Sprintf("-%d", i)
		}
		name += ext
		free := true
		for _, p := range []string{name, name + ".1"} {
			if _, err := os.Lstat(p); err == nil {
				free = false
				break
			} else if !errors.Is(err, fs.ErrNotExist) {
				return "", err
			}
		}
		if free {
			// A move to .1 can finish before the new current file is created.
			if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
				if _, err := os.Lstat(path + ".1"); err == nil {
					name += ".1"
				}
			}
			return filepath.Base(name), nil
		}
	}
}

// StartNew preserves both halves of a broken record and links the first entry
// of its replacement to the last numbered entry, under the same lock as Append.
func StartNew(path string, first func(Restart) Linked) (string, error) {
	unlock, err := fileutil.Lock(path + ".lock")
	if err != nil {
		return "", err
	}
	defer unlock()
	rep, err := checkUnlocked(path)
	if err != nil {
		return "", err
	}
	if rep.Intact() {
		return "", errors.New("the record is intact")
	}
	if rep.Last == ^uint64(0) {
		return "", errors.New("no entry number is available")
	}
	name, err := ArchiveName(path)
	if err != nil {
		return "", err
	}
	entry := first(Restart{File: name, Kind: rep.Break.Kind, Entries: rep.Lines})
	entry.SetLink(Link{Seq: rep.Last + 1, Prev: rep.Head.Hash})
	line, err := json.Marshal(entry)
	if err != nil {
		return "", err
	}

	// Finish writing and syncing the note before touching either original.
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(append(line, '\n')); err == nil {
		err = tmp.Sync()
	}
	if err = errors.Join(err, tmp.Close()); err != nil {
		return "", err
	}

	// Creating another name for each original cannot overwrite existing
	// evidence. Keep the current file in place until the atomic replacement.
	archive := filepath.Join(dir, name)
	old := strings.TrimSuffix(archive, ".1")
	current, err := preserve(path, old)
	if err != nil {
		return "", err
	}
	rotated, err := preserve(path+".1", old+".1")
	if err == nil {
		// Make the dated names durable before either original name goes away.
		err = fileutil.SyncDir(dir)
		if err != nil && rotated {
			err = errors.Join(err, os.Remove(old+".1"))
		}
	}
	if err == nil && rotated {
		err = os.Remove(path + ".1")
		if err != nil {
			err = errors.Join(err, os.Remove(old+".1"))
		}
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
		if err == nil {
			return archive, fileutil.SyncDir(dir)
		}
		if rotated {
			err = errors.Join(err, os.Rename(old+".1", path+".1"))
		}
	}
	if current {
		err = errors.Join(err, os.Remove(old))
	}
	return "", err
}

func preserve(path, old string) (bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, fmt.Errorf("%s is not a regular file", path)
	}
	err = os.Link(path, old)
	return err == nil, err
}

func (r Restart) String() string {
	return fmt.Sprintf("%s set %s aside (%s, %d entries)", r.User, r.File, r.Kind, r.Entries)
}
