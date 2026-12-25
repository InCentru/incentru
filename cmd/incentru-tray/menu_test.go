// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !darwin || (desktop && cgo)

package main

import (
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/client"
)

func TestMenuBeforeTheClientAnswers(t *testing.T) {
	m := menuItems(nil, false, true)
	if m[slotStatus].text != "incentru is starting…" || m[slotPause].enabled || !m[slotOpen].enabled || m[slotApprove].shown {
		t.Fatalf("starting: %+v", m)
	}
	if m := menuItems(nil, true, true); m[slotStatus].text != "incentru stopped. Choose Open incentru to try again." {
		t.Fatalf("stopped: %+v", m[slotStatus])
	}
}

func TestMenuShowsWhatNeedsTheOwner(t *testing.T) {
	st := &client.AppState{
		Labels: map[string]string{"needs": "3 things need you", "approve": "Aprobă", "open": "Deschide incentru"},
		Paused: true,
		Needs: client.AppNeeds{Count: 3, Newest: &client.AppChange{ID: "aaaaaaaa", Ask: "Example AI asks", Summary: "Lock an account"},
			More: []client.AppItem{{Text: "1 more change waits for your OK", Route: "approvals"}, {Text: "Example Desk: sign in again", Route: "connections/desk"}}},
	}
	m := menuItems(st, false, true)
	if m[slotStatus].text != "3 things need you" || m[slotAsk].text != "Example AI asks" || m[slotSummary].text != "Lock an account" {
		t.Fatalf("newest: %+v", m)
	}
	if m[slotApprove].approve != "aaaaaaaa" || m[slotApprove].text != "Aprobă" || m[slotDetails].route != "approvals/aaaaaaaa" {
		t.Fatalf("buttons: %+v %+v", m[slotApprove], m[slotDetails])
	}
	if m[slotMore2].route != "connections/desk" || m[slotMore3].shown || !m[slotPause].checked || m[slotOpen].text != "Deschide incentru" {
		t.Fatalf("rest: %+v", m)
	}

	m = menuItems(&client.AppState{Labels: map[string]string{}}, false, false)
	if m[slotStatus].text != "Nothing needs you right now." || m[slotAsk].shown || m[slotMore1].shown || m[slotRoutines].shown {
		t.Fatalf("nothing: %+v", m)
	}

	m = menuItems(&client.AppState{Labels: map[string]string{}, NextRoutine: &client.AppItem{Text: "Routines (next: tomorrow at 08:00)", Route: "tasks"}}, false, false)
	if r := m[slotRoutines]; !r.shown || !r.enabled || r.route != "tasks" || r.text != "Routines (next: tomorrow at 08:00)" {
		t.Fatalf("routines: %+v", r)
	}
}

func TestApproveSettlesOnEachChange(t *testing.T) {
	a := newApp("incentru-tray", t.TempDir())
	show := func(id string) time.Time {
		a.st = &client.AppState{Labels: map[string]string{}, Needs: client.AppNeeds{Count: 1, Newest: &client.AppChange{ID: id}}}
		a.remember(menuItems(a.st, false, false))
		return a.settled
	}
	first := show("aaaaaaaa")
	if first.IsZero() || !show("aaaaaaaa").Equal(first) {
		t.Fatal("the same change started over")
	}
	time.Sleep(time.Millisecond)
	if !show("bbbbbbbb").After(first) {
		t.Fatal("a newer change took the place of the one shown without starting over")
	}
}
