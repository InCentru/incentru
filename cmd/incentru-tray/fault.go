// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !darwin || (desktop && cgo)

package main

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"github.com/InCentru/incentru/internal/i18n"
)

// faultKind is why the Client cannot be shown.
type faultKind int

const (
	faultSilent  faultKind = iota // it runs and does not answer
	faultMissing                  // its program is not there
	faultDenied                   // the computer does not let it run
	faultBroken                   // its program does not start
	faultStops                    // it starts and stops
)

// fault is why the Client cannot be shown: detail is what the system or the Client said.
type fault struct {
	kind   faultKind
	path   string
	detail string
}

// startFault is the fault behind err, which starting the program at path gave.
func startFault(path string, err error) fault {
	f := fault{kind: faultBroken, path: path, detail: err.Error()}
	if _, there := os.Stat(path); errors.Is(there, fs.ErrNotExist) {
		return fault{kind: faultMissing, path: path}
	}
	if errors.Is(err, fs.ErrPermission) {
		f.kind = faultDenied
	}
	return f
}

// say is f in plain words in lang.
func (f fault) say(lang string) string {
	switch f.kind {
	case faultMissing:
		return i18n.T(lang, "A part of InCentru is missing: there is no %s. Install InCentru again.", f.path)
	case faultDenied:
		return i18n.T(lang, "This computer does not allow %s to run.", f.path)
	case faultBroken:
		return i18n.T(lang, "%s does not start. It may be damaged, or made for another kind of computer. Install InCentru again.", f.path)
	case faultStops:
		return i18n.T(lang, "InCentru starts and stops again at once.")
	}
	return i18n.T(lang, "InCentru was started, but it does not answer.")
}

// message is the page that says f, with another try and the log. It offers the download where
// only installing again helps.
func (f fault) message() message {
	return message{
		title: func(lang string) string { return i18n.T(lang, "InCentru did not start") },
		text:  f.say, detail: f.detail, again: true, log: true,
		get: f.kind == faultMissing || f.kind == faultBroken,
	}
}

// maxLog is the size of the app's log above which only its end is kept when the app starts.
const maxLog = 1 << 20

// openLog opens the app's log at path, which the Client the app runs writes to as well.
func openLog(path string) (*os.File, error) {
	if st, err := os.Stat(path); err == nil && st.Size() > maxLog {
		_ = os.WriteFile(path, []byte(tail(path, 0, maxLog/4)), 0o600)
	}
	return os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
}

// tail is the end of the file at path after from: at most limit bytes, from the start of a line.
func tail(path string, from, limit int64) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return ""
	}
	cut := st.Size()-from > limit
	if cut {
		from = st.Size() - limit
	}
	raw, _ := io.ReadAll(io.NewSectionReader(f, from, limit))
	text := strings.ToValidUTF8(string(raw), "")
	if cut {
		if _, rest, ok := strings.Cut(text, "\n"); ok {
			text = rest
		}
	}
	return text
}

// ownLine is a line the app itself wrote to its log.
var ownLine = regexp.MustCompile(`^\d{4}/\d\d/\d\d \d\d:\d\d:\d\d `)

// maxDetail is the most characters shown of what the Client said.
const maxDetail = 400

// lastWords is what the Client said before it stopped, out of what the log got since it started:
// the first line of a crash, or else its last line.
func lastWords(log string) string {
	said := ""
	for line := range strings.Lines(log) {
		line = strings.TrimSpace(strings.Map(func(r rune) rune {
			if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
				return ' '
			}
			return r
		}, line))
		if line == "" || ownLine.MatchString(line) {
			continue
		}
		said = line
		if strings.HasPrefix(line, "panic:") || strings.HasPrefix(line, "fatal error:") {
			break
		}
	}
	if r := []rune(said); len(r) > maxDetail {
		said = string(r[:maxDetail]) + "…"
	}
	return said
}

// logPath is the app's log in stateDir.
func logPath(stateDir string) string { return filepath.Join(stateDir, "tray.log") }
