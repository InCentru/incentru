// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package repeats notices the jobs an AI tool did several times that a task or a routine does
// without AI, so the app can offer it.
//
// It works from a small record of its own: for each action an AI tool ran, the connection, the
// action, and which steps of the connection's tasks do the same thing. What the AI tool sent and
// what the system answered are compared while the call is made and never written down. The record
// stays in the state directory and is sent nowhere.
//
// A job is offered only when a task covers all of it. Where that is unclear, it is not offered.
package repeats

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/InCentru/incentru/internal/fileutil"
)

// The files in the state directory: the record, the answers to offers, and the lock both are
// written under.
const (
	RecordFile = "ai-jobs.jsonl"
	OffersFile = "ai-job-offers.json"
	LockFile   = "ai-jobs.lock"
)

const (
	keepFor = 35 * 24 * time.Hour
	maxSize = 512 << 10
	maxLine = 4 << 10
	maxFits = 16
)

// RunTask is the Action of a Call that ran a whole task.
const RunTask = "run_task"

// Call is one action an AI tool ran, as the record keeps it: names only.
type Call struct {
	Time    time.Time `json:"time"`
	Session string    `json:"session"`
	// Connection is the connection's name, empty for RunTask.
	Connection string `json:"connection,omitempty"`
	Action     string `json:"action"`
	Change     bool   `json:"change,omitempty"`
	OK         bool   `json:"ok"`
	// Lookup is a read that no task or watch does, of the things the index knows: a person or a
	// record looked up before a change.
	Lookup bool `json:"lookup,omitempty"`
	// Fits are the steps of tasks and the watches that do what the call did (Fits), or the id of
	// the task RunTask ran.
	Fits []string `json:"fits,omitempty"`
}

// Record adds c to the record in dir.
func Record(dir string, c Call) error {
	if c.Time.IsZero() {
		c.Time = time.Now()
	}
	c.Time = c.Time.UTC()
	if len(c.Fits) > maxFits {
		c.Fits = c.Fits[:maxFits]
	}
	line, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if len(line) >= maxLine {
		return errors.New("the call's names are too long to keep")
	}
	unlock, err := fileutil.Lock(filepath.Join(dir, LockFile))
	if err != nil {
		return err
	}
	defer unlock()
	if err := trim(dir, c.Time); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, RecordFile), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(line, '\n'))
	return errors.Join(err, f.Close())
}

// trim drops what is older than keepFor, and the older half of a record that grew over maxSize.
func trim(dir string, now time.Time) error {
	path := filepath.Join(dir, RecordFile)
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	// The oldest call is first; a day's slack keeps this from writing the file on every call.
	if info.Size() < maxSize && now.Sub(oldest(path)) < keepFor+24*time.Hour {
		return nil
	}
	calls, err := Read(dir, now.Add(-keepFor))
	if err != nil {
		return err
	}
	var lines [][]byte
	size := 0
	for i := len(calls) - 1; i >= 0; i-- {
		line, err := json.Marshal(calls[i])
		if err != nil {
			return err
		}
		if size += len(line) + 1; size > maxSize/2 {
			break
		}
		lines = append(lines, line)
	}
	var b bytes.Buffer
	for i := len(lines) - 1; i >= 0; i-- {
		b.Write(lines[i])
		b.WriteByte('\n')
	}
	return fileutil.WriteAtomic(dir, RecordFile, b.Bytes(), 0o600)
}

// oldest is the time of the record's first line, or the zero time when it cannot be read.
func oldest(path string) time.Time {
	f, err := os.Open(path)
	if err != nil {
		return time.Time{}
	}
	defer f.Close()
	line, _ := bufio.NewReaderSize(f, maxLine).ReadSlice('\n')
	var c Call
	_ = json.Unmarshal(line, &c)
	return c.Time
}

// Read returns the calls in dir's record since the time, oldest first. A line that cannot be read
// is left out.
func Read(dir string, since time.Time) ([]Call, error) {
	data, err := os.ReadFile(filepath.Join(dir, RecordFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Call
	for line := range bytes.Lines(data) {
		var c Call
		if json.Unmarshal(line, &c) == nil && c.Action != "" && !c.Time.Before(since) {
			out = append(out, c)
		}
	}
	return out, nil
}
