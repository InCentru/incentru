// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/local"
)

func TestWatcherNotifiesOncePerNewChange(t *testing.T) {
	ops, ctx := testOps(t, map[string]string{"INCENTRU_APPROVE_CHANGES": "true"}), context.Background()
	var got [][3]string
	notify := func(n client.Notice) error {
		got = append(got, [3]string{n.Title, n.Body, n.Route})
		return nil
	}
	seen := map[string]bool{}

	heldChange(t, ops) // waiting before the Client started: not announced
	ops.notifyNew(ctx, seen, true, notify)
	ops.notifyNew(ctx, seen, false, notify)
	if len(got) != 0 {
		t.Fatalf("announced a change that was already waiting: %v", got)
	}

	c := heldChange(t, ops)
	ops.notifyNew(ctx, seen, false, notify)
	ops.notifyNew(ctx, seen, false, notify)
	if len(got) != 1 || got[0][0] != "A change waits for your approval" ||
		got[0][1] != "Example AI asks to modify in directory." || got[0][2] != "approvals/"+c.ID {
		t.Fatalf("one change: %v", got)
	}
	if strings.Contains(got[0][1], "ada") {
		t.Error("the text holds a value")
	}

	got = nil
	heldChange(t, ops)
	heldChange(t, ops)
	heldChange(t, ops)
	ops.notifyNew(ctx, seen, false, notify)
	if len(got) != 1 || got[0][0] != "3 changes wait for your approval" || got[0][2] != "approvals" {
		t.Fatalf("three changes: %v", got)
	}

	if err := ops.saveReach(t.Context(), local.Reach{}); err != nil {
		t.Fatal(err)
	}
	got = nil
	heldChange(t, ops)
	ops.notifyNew(ctx, seen, false, notify)
	if len(got) != 0 {
		t.Fatalf("notified with the setting off: %v", got)
	}
}
