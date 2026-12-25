// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package local

import (
	"errors"
	"regexp"
	"strings"
)

// Shortcuts are the keys that make what the person copied safe, or put the names back in it,
// from any app. They are off until the person turns them on.
type Shortcuts struct {
	On bool `json:"on"`
	// Safe and Back are the keys, as Keys writes them; "" is the usual ones (DefaultShortcuts).
	Safe string `json:"safe,omitempty"`
	Back string `json:"back,omitempty"`
}

// DefaultShortcuts are the usual keys on goos. Ctrl+Alt alone types characters on many
// keyboards, and Ctrl+Shift+C belongs to browsers.
func DefaultShortcuts(goos string) (safe, back string) {
	if goos == "darwin" {
		return "Ctrl+Alt+Cmd+C", "Ctrl+Alt+Cmd+V"
	}
	return "Ctrl+Alt+Shift+C", "Ctrl+Alt+Shift+V"
}

// Shortcut is what the settings say about the shortcuts on goos, with the usual keys filled in.
func (s Settings) Shortcut(goos string) Shortcuts {
	var out Shortcuts
	if s.Shortcuts != nil {
		out = *s.Shortcuts
	}
	safe, back := DefaultShortcuts(goos)
	if out.Safe == "" {
		out.Safe = safe
	}
	if out.Back == "" {
		out.Back = back
	}
	return out
}

// Keys is one key pressed with others held. Alt is Option on a Mac; Cmd is Command there, and
// the Windows or Super key elsewhere.
type Keys struct {
	Ctrl, Alt, Shift, Cmd bool
	// Key is a letter A to Z, a digit, or F1 to F12.
	Key string
}

// ErrKeys is keys that cannot be a shortcut.
var ErrKeys = errors.New("a shortcut is two of Ctrl, Alt, Shift and Cmd with a letter or a digit, or one of them with F1 to F12")

var (
	plainKey    = regexp.MustCompile(`^[A-Z0-9]$`)
	functionKey = regexp.MustCompile(`^F(?:[1-9]|1[0-2])$`)
)

// ParseKeys reads keys written as "Ctrl+Alt+Shift+C".
func ParseKeys(s string) (Keys, error) {
	var k Keys
	parts := strings.Split(s, "+")
	held := 0
	for _, p := range parts[:len(parts)-1] {
		var one *bool
		switch strings.ToLower(strings.TrimSpace(p)) {
		case "ctrl":
			one = &k.Ctrl
		case "alt":
			one = &k.Alt
		case "shift":
			one = &k.Shift
		case "cmd":
			one = &k.Cmd
		}
		if one == nil || *one {
			return Keys{}, ErrKeys
		}
		*one = true
		held++
	}
	k.Key = strings.ToUpper(strings.TrimSpace(parts[len(parts)-1]))
	if plainKey.MatchString(k.Key) && held >= 2 || functionKey.MatchString(k.Key) && held >= 1 {
		return k, nil
	}
	return Keys{}, ErrKeys
}

// String writes k as ParseKeys reads it.
func (k Keys) String() string {
	var b strings.Builder
	for _, h := range []struct {
		on   bool
		name string
	}{{k.Ctrl, "Ctrl+"}, {k.Alt, "Alt+"}, {k.Shift, "Shift+"}, {k.Cmd, "Cmd+"}} {
		if h.on {
			b.WriteString(h.name)
		}
	}
	return b.String() + k.Key
}
