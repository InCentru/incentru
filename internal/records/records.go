// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package records lists the linked records incentru keeps in its state directory, for the code
// that checks them and the code that reports their heads.
package records

import (
	"encoding/json"
	"os/user"
	"path/filepath"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/chain"
	"github.com/InCentru/incentru/internal/locks"
)

// Record is one linked record.
type Record struct {
	// Name is what people and the control plane call it.
	Name string
	// File is its name in the state directory.
	File string
	// Describe says what one of its lines holds, names and counts only.
	Describe func([]byte) string
	first    func(chain.Restart) chain.Linked
}

// All is every linked record.
var All = []Record{
	{Name: "activity", File: activity.File, Describe: activity.Describe, first: func(note chain.Restart) chain.Linked {
		return &activity.Entry{Time: time.Now().UTC(), Tool: activity.ClientTool, OK: true, Restart: &note}
	}},
	{Name: "lock-refusals", File: locks.RefusalsFile, Describe: locks.DescribeRefusal, first: func(note chain.Restart) chain.Linked {
		return &locks.NewRecord{At: time.Now().UTC(), Restart: note}
	}},
}

// Path is where r is kept in dir.
func (r Record) Path(dir string) string { return filepath.Join(dir, r.File) }

// Check checks r in dir.
func Check(dir string, r Record) (chain.Report, error) { return chain.Check(r.Path(dir)) }

// StartNew records the system account and the reason for setting the old record aside.
func (r Record) StartNew(dir string) (string, error) {
	u, err := user.Current()
	if err != nil {
		return "", err
	}
	return chain.StartNew(r.Path(dir), func(note chain.Restart) chain.Linked {
		note.User = u.Username
		return r.first(note)
	})
}

// Time returns the time of either kind of record entry, or zero when unknown.
func Time(line []byte) time.Time {
	var e struct{ Time, At time.Time }
	if json.Unmarshal(line, &e) != nil {
		return time.Time{}
	}
	if !e.At.IsZero() {
		return e.At
	}
	return e.Time
}
