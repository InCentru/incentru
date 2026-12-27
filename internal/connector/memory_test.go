// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import "testing"

// Every connector with a state directory of its own setting is given the one incentru works in.
func TestKeepIn(t *testing.T) {
	dir := t.TempDir()
	r := Builtin()
	kept := r.KeepIn(dir)
	got := map[string]string{}
	for _, key := range kept.Keys() {
		switch c, _ := kept.Get(key); c := c.(type) {
		case Website:
			got[key] = c.Dir
		case Spreadsheet:
			got[key] = c.Dir
		case Files:
			got[key] = c.Dir
		case Mailbox:
			got[key] = c.Dir
		}
	}
	for _, key := range []string{"website", "spreadsheet", "files", "mailbox"} {
		if got[key] != dir {
			t.Errorf("%s keeps what it remembers in %q, want %q", key, got[key], dir)
		}
	}
	if c, _ := r.Get("website"); c.(Website).Dir != "" {
		t.Error("the registry it was asked of changed")
	}
	if len(kept.Keys()) != len(r.Keys()) || kept.Source("website") != r.Source("website") {
		t.Error("a connector or its source was lost")
	}
}
