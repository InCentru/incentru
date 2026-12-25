// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/health"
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

func TestAWebsiteThatIsDownIsOneCard(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	ops, ctx := testOps(t, map[string]string{"INCENTRU_DOWNLOAD_URL": "http://127.0.0.1:1"}), context.Background()
	old := clockOffset
	clockOffset = func(context.Context, func(string) string) (time.Duration, bool) { return 0, true }
	t.Cleanup(func() { clockOffset = old })
	site := httptest.NewServer(http.NotFoundHandler())
	defer site.Close()
	if _, err := ops.SaveConnection(ctx, client.ConnectionEdit{New: true, Name: "shop", Connector: "website", TellDown: true,
		Set: map[string]any{"addresses": site.URL}}); err != nil {
		t.Fatal(err)
	}
	site.Close()
	// cards counts the routine's cards and the health check's own.
	cards := func(check bool) (routine, own int) {
		t.Helper()
		runs, err := ops.UnseenRoutineRuns(ctx)
		if err != nil {
			t.Fatal(err)
		}
		v, err := ops.Health(ctx, client.HealthLocal{Port: client.DefaultPort}, check)
		if err != nil {
			t.Fatal(err)
		}
		it, ok := healthItem(v, "system-unreachable")
		if !ok || !it.Problem || it.Subject != "shop" || it.Fix.Action != health.ActionTestSystem {
			t.Fatalf("Health does not say that the website is down: %+v", v)
		}
		if !it.Watched {
			own = 1
		}
		return len(runs), own
	}
	if r, own := cards(true); r != 0 || own != 1 {
		t.Fatalf("before the routine looked: %d of the routine, %d of the health check", r, own)
	}
	e, err := ops.routineEngine()
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if r, own := cards(false); r != 1 || own != 0 {
		t.Fatalf("with the routine on: %d of the routine, %d of the health check", r, own)
	}
	if _, err := ops.SetRoutineOn(ctx, "site-down", false); err != nil {
		t.Fatal(err)
	}
	if r, own := cards(false); r != 0 || own != 1 {
		t.Fatalf("with the routine off: %d of the routine, %d of the health check", r, own)
	}
}
