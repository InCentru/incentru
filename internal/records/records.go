// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package records lists the linked records incentru keeps in its state directory, for the code
// that checks them and the code that reports their heads.
package records

import (
	"path/filepath"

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
}

// All is every linked record.
var All = []Record{
	{Name: "activity", File: activity.File, Describe: activity.Describe},
	{Name: "lock-refusals", File: locks.RefusalsFile, Describe: locks.DescribeRefusal},
}

// Path is where r is kept in dir.
func (r Record) Path(dir string) string { return filepath.Join(dir, r.File) }

// Check checks r in dir.
func Check(dir string, r Record) (chain.Report, error) { return chain.Check(r.Path(dir)) }
