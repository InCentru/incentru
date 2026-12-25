// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package copies makes copies of lists, pages and texts with people's details replaced by
// stand-ins such as "[name 1]", to send to someone else. What each stand-in stands for stays on
// this computer, encrypted, so that the names can be put back in the copy or in a reply to it.
// Only the details incentru can recognise are replaced: the people its index knows and values
// shaped like an email address, a phone number, an IBAN or a personal numeric code.
package copies

import (
	"encoding/json"
	"time"
)

// LeftOut is what a copy holds in place of a value it never holds, such as a password.
const LeftOut = "[left out]"

// Kinds of copy.
const (
	KindPage = "page"
	KindList = "list"
	KindText = "text"
)

// Formats of a copy's file.
const (
	CSV  = "csv"
	XLSX = "xlsx"
	PDF  = "pdf"
)

// Sheet is what a copy shows: a title and sections of rows.
type Sheet struct {
	Title    string    `json:"title"`
	Sections []Section `json:"sections"`
}

// Section is one table of a sheet.
type Section struct {
	Title   string     `json:"title"`
	Columns []string   `json:"columns"`
	Rows    [][]string `json:"rows"`
}

// Copy is a copy kept on this computer: its stand-ins with what they stand for, and what was
// handed out. Title is the real title, shown only on this computer.
type Copy struct {
	ID     string          `json:"id"`
	Made   time.Time       `json:"made"`
	Title  string          `json:"title"`
	Kind   string          `json:"kind"`
	Format string          `json:"format,omitempty"`
	Source json.RawMessage `json:"source,omitempty"`
	// Table maps each stand-in to what it stands for.
	Table map[string]any `json:"table"`
	// Sheet is the copy as handed out, with its stand-ins; Text is that of a text copy.
	Sheet *Sheet `json:"sheet,omitempty"`
	Text  string `json:"text,omitempty"`
	// Hashes are the SHA-256 sums of the files saved from the copy, in hex.
	Hashes []string `json:"hashes,omitempty"`
	// Replaced counts the stand-ins of each kind.
	Replaced map[string]int `json:"replaced,omitempty"`
	// Running marks the copy that texts made safe from the menu or a shortcut continue, so that
	// the same person keeps one stand-in through a conversation. Its Text is the latest text.
	Running bool `json:"running,omitempty"`
	// Foreign are stand-ins the running copy's texts held that are not its own: it never gives
	// them out.
	Foreign []string `json:"foreign,omitempty"`
}
