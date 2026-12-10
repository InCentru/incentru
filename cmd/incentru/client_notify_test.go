// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"strings"
	"testing"
)

func TestWatcherNotifiesOncePerNewChange(t *testing.T) {
	ops, ctx := testOps(t, map[string]string{"INCENTRU_APPROVE_CHANGES": "true"}), context.Background()
	var got [][3]string
	notify := func(title, body, link string) error {
		got = append(got, [3]string{title, body, link})
		return nil
	}
	port := func() int { return 7 }
	seen := map[string]bool{}

	heldChange(t, ops) // waiting before the Client started: not announced
	ops.notifyNew(ctx, seen, true, port, notify)
	ops.notifyNew(ctx, seen, false, port, notify)
	if len(got) != 0 {
		t.Fatalf("announced a change that was already waiting: %v", got)
	}

	c := heldChange(t, ops)
	ops.notifyNew(ctx, seen, false, port, notify)
	ops.notifyNew(ctx, seen, false, port, notify)
	if len(got) != 1 || got[0][0] != "A change waits for your approval" ||
		got[0][1] != "Example AI asks to modify in directory." || !strings.HasSuffix(got[0][2], "#approvals/"+c.ID) {
		t.Fatalf("one change: %v", got)
	}
	if strings.Contains(got[0][1], "ada") {
		t.Error("the text holds a value")
	}

	got = nil
	heldChange(t, ops)
	heldChange(t, ops)
	heldChange(t, ops)
	ops.notifyNew(ctx, seen, false, port, notify)
	if len(got) != 1 || got[0][0] != "3 changes wait for your approval" || !strings.HasSuffix(got[0][2], "#approvals") {
		t.Fatalf("three changes: %v", got)
	}

	if err := ops.SetNotify(ctx, false); err != nil {
		t.Fatal(err)
	}
	got = nil
	heldChange(t, ops)
	ops.notifyNew(ctx, seen, false, port, notify)
	if len(got) != 0 {
		t.Fatalf("notified with the setting off: %v", got)
	}
}
