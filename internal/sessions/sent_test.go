// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package sessions

import (
	"testing"
	"time"
)

func TestWhatWasSentGoesWithItsRecordAndItsRevisionStays(t *testing.T) {
	dir, env := t.TempDir(), envelope(t)
	w, err := New(dir, env, "abcd2345", nil)
	if err != nil {
		t.Fatal(err)
	}
	w.Begin(Start{Tool: "Example AI"})
	if err := w.Purpose("Look at Ada", "Look at [name 1]"); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir, w.ID(), env)
	if err != nil {
		t.Fatal(err)
	}
	if err := SaveSent(dir, env, s.ID, &Sent{Revision: 4, Acked: 4, Out: s.Out(Known{})}); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Hour)
	if err := SweepSent(dir, env, past); err != nil {
		t.Fatal(err)
	}
	if got, err := LoadSent(dir, env, s.ID); err != nil || got.Out.V == 0 {
		t.Fatalf("%+v, %v", got, err)
	}
	if err := ForgetWords(dir, env, s.ID); err != nil {
		t.Fatal(err)
	}
	if again, err := Open(dir, s.ID, env); err != nil || again.Purposes[0].Own != "" || again.Purposes[0].Clean != "Look at [name 1]" {
		t.Fatalf("%+v, %v", again, err)
	}
	if err := Delete(dir, s.ID); err != nil {
		t.Fatal(err)
	}
	if err := SweepSent(dir, env, past); err != nil {
		t.Fatal(err)
	}
	if got, err := LoadSent(dir, env, s.ID); err != nil || got == nil || got.Out.V != 0 || got.Revision != 4 {
		t.Fatalf("%+v, %v", got, err)
	}
}
