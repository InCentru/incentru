// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !darwin || (desktop && cgo)

package main

import (
	"testing"
	"time"
)

func TestTheTrayRestartsTheClientAfterAnUpdate(t *testing.T) {
	var s supervisor
	if n := s.exited(restartCode, time.Now()); !n.again || n.wait != 0 {
		t.Fatalf("after an update: %+v", n)
	}
	if n := s.exited(0, time.Now()); n.again || n.gaveUp {
		t.Fatalf("after a clean stop: %+v", n)
	}
}

func TestTheTrayGivesUpOnAClientThatKeepsFailing(t *testing.T) {
	var s supervisor
	now := time.Now()
	var n next
	for i := 0; i < maxFailures; i++ {
		n = s.exited(1, now.Add(time.Duration(i)*time.Second))
		if i < maxFailures-1 && (!n.again || n.wait == 0) {
			t.Fatalf("failure %d: %+v", i+1, n)
		}
	}
	if !n.gaveUp || n.again {
		t.Fatalf("after %d failures: %+v", maxFailures, n)
	}
}

func TestTheTrayHandsOverToItsNewBuild(t *testing.T) {
	var s supervisor
	s.exited(1, time.Now())
	if n := s.exited(appUpdatedCode, time.Now()); !n.replace || n.again || len(s.failures) != 0 {
		t.Fatalf("after the app was updated: %+v, %d failures", n, len(s.failures))
	}
}
