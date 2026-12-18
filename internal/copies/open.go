// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package copies

import (
	"bytes"
	"errors"
	"slices"
)

// ErrNoCopy is returned for a file whose copy is not kept on this computer.
var ErrNoCopy = errors.New("this file was not made on this computer, or its copy was forgotten")

// Opened is a file of a copy, read back.
type Opened struct {
	Copy   *Copy
	Format string
	// Sheet is the file as read, with its stand-ins; Back is it with the names put back.
	Sheet   *Sheet
	Back    *Sheet
	Filled  int
	Unknown []string
}

// FormatOf tells a file's format by its first bytes: XLSX or PDF, otherwise CSV.
func FormatOf(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("PK\x03\x04")):
		return XLSX
	case bytes.HasPrefix(b, []byte("%PDF")):
		return PDF
	}
	return CSV
}

// Open reads a file saved from a copy, also one someone else changed and sent back, and finds
// its copy in list (newest first): the copy the file's SHA-256 sum was recorded for, then the
// copy whose id the file holds, then the newest copy that holds every stand-in in the file.
func Open(b []byte, list []*Copy) (*Opened, error) {
	if len(b) > MaxFile {
		return nil, errors.New("the file is too large")
	}
	o := &Opened{Format: FormatOf(b)}
	hash := Hash(b)
	for _, c := range list {
		if slices.Contains(c.Hashes, hash) {
			o.Copy = c
			break
		}
	}
	byID := func(id string) *Copy {
		for _, c := range list {
			if id != "" && c.ID == id {
				return c
			}
		}
		return nil
	}
	switch o.Format {
	case PDF:
		if o.Copy == nil {
			o.Copy = byID(pdfID(b))
		}
		if o.Copy == nil || o.Copy.Sheet == nil {
			return nil, ErrNoCopy
		}
		o.Sheet = o.Copy.Sheet
	case XLSX:
		sheet, id, err := readXLSX(b)
		if err != nil {
			return nil, errFormat
		}
		o.Sheet = sheet
		if o.Copy == nil {
			o.Copy = byID(id)
		}
	default:
		sheet, err := readCSV(b)
		if err != nil {
			return nil, errFormat
		}
		o.Sheet = sheet
	}
	if o.Copy == nil {
		var stands []string
		for _, text := range o.Sheet.texts() {
			stands = append(stands, Stands(text)...)
		}
		o.Copy = Match(list, stands)
	}
	if o.Copy == nil {
		return nil, ErrNoCopy
	}
	o.Back, o.Filled, o.Unknown = SheetBack(o.Sheet, o.Copy.Table)
	return o, nil
}
