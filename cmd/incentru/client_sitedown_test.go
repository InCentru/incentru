// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"testing"

	"github.com/InCentru/incentru/internal/client"
)

func TestAWebsiteAddedInTheAppIsWatched(t *testing.T) {
	ops, ctx := testOps(t, nil), context.Background()
	add := func(name, connector string, inApp bool) {
		t.Helper()
		edit := client.ConnectionEdit{New: true, Name: name, Connector: connector, TellDown: inApp}
		if connector == "website" {
			edit.Set = map[string]any{"addresses": name + ".example.org"}
		}
		if _, err := ops.SaveConnection(ctx, edit); err != nil {
			t.Fatal(err)
		}
	}
	// watched is the routine that tells when the website is down, if it is there.
	watched := func() (here, on bool) {
		t.Helper()
		rs, err := ops.Routines(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rs {
			if r.Ready == siteDown {
				return true, r.On
			}
		}
		return false, false
	}
	add("echo", "echo", true)
	add("files", "website", false)
	if here, _ := watched(); here {
		t.Fatal("turned on by a system that is no website, or one added outside the app")
	}
	if hasLocalKey(ops.directory) {
		t.Fatal("systems without a sign-in made a local key")
	}
	add("shop", "website", true)
	if here, on := watched(); !here || !on {
		t.Fatalf("a website added in the app: there %v, on %v", here, on)
	}
	// Routines run only with the local key, which a website has no other reason to make.
	if _, keyed, err := ops.keyedRoutineEngine(); err != nil || !keyed {
		t.Fatalf("the routine is on but cannot run: %v", err)
	}
	if _, err := ops.SetRoutineOn(ctx, "site-down", false); err != nil {
		t.Fatal(err)
	}
	add("blog", "website", true)
	if here, on := watched(); !here || on {
		t.Fatal("a routine the person turned off was turned on again")
	}
}
