// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/statedir"
)

// stubApp records what `incentru app` opens and sets up, for the test's length.
func stubApp(t *testing.T) (opened *string, setups *int) {
	t.Helper()
	opened, setups = new(string), new(int)
	oldOpen, oldSetup, oldGOOS, oldFind := openLink, clientSetup, appGOOS, findDesktopApp
	openLink = func(link string, _ func(string) string) error { *opened = link; return nil }
	clientSetup = func(string, bool, io.Writer, io.Writer) { *setups++ }
	appGOOS = "linux"
	findDesktopApp = func(string, func(string) string) (string, bool) { return "", false }
	t.Cleanup(func() { openLink, clientSetup, appGOOS, findDesktopApp = oldOpen, oldSetup, oldGOOS, oldFind })
	return opened, setups
}

func TestAppSetsTheClientUpAndOpensIt(t *testing.T) {
	opened, setups := stubApp(t)
	dir := t.TempDir()
	runningClient(t, dir)
	code, _, errOut := invoke(t, map[string]string{"INCENTRU_STATE_DIR": dir}, "app", "--page", "settings/update")
	if code != 0 {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	if *setups != 1 {
		t.Fatalf("background set up %d times, want once", *setups)
	}
	if !strings.Contains(*opened, "#t=") || !strings.HasSuffix(*opened, "&page=settings/update") {
		t.Fatalf("opened %q", *opened)
	}
}

func TestAppLeavesTheBackgroundOffWhenTheOwnerTurnedItOff(t *testing.T) {
	opened, setups := stubApp(t)
	dir := t.TempDir()
	runningClient(t, dir)
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := saveBackgroundOff(dir, true); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := invoke(t, map[string]string{"INCENTRU_STATE_DIR": dir}, "app"); code != 0 {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	if *setups != 0 || *opened == "" {
		t.Fatalf("setups %d, opened %q", *setups, *opened)
	}
}

func TestTheMacAppOpenedFromFinderRunsApp(t *testing.T) {
	exe := "/Applications/InCentru.app/Contents/MacOS/incentru"
	for _, args := range [][]string{nil, {"-psn_0_12345"}} {
		if !appStart(args, exe) {
			t.Errorf("%q from the app: want app", args)
		}
	}
	if appStart([]string{"version"}, exe) || appStart(nil, "/usr/local/bin/incentru") {
		t.Error("a command, or a program outside an app, must run as given")
	}
	if !onDiskImage("/Volumes/InCentru/InCentru.app/Contents/MacOS/incentru") {
		t.Error("the disk image is not recognised")
	}
}

func TestPauseAndResume(t *testing.T) {
	dir := t.TempDir()
	env := map[string]string{"INCENTRU_STATE_DIR": dir}
	if code, out, _ := invoke(t, env, "pause"); code != 0 || !statedir.Paused(dir) || !strings.Contains(out, "paused") {
		t.Fatalf("pause: code %d, out %q, paused %v", code, out, statedir.Paused(dir))
	}
	if code, _, _ := invoke(t, env, "resume"); code != 0 || statedir.Paused(dir) {
		t.Fatalf("resume: code %d, paused %v", code, statedir.Paused(dir))
	}
}

func TestPlatformRefusal(t *testing.T) {
	none := func(string) string { return "" }
	if why := platformRefusal("darwin", none); why != "" {
		t.Fatalf("macOS refused: %q", why)
	}
	if why := platformRefusal("windows", none); why == "" {
		t.Fatal("Windows without the tray must not update itself")
	}
	tray := func(n string) string { return map[string]string{trayEnv: "1"}[n] }
	if why := platformRefusal("windows", tray); why != "" {
		t.Fatalf("Windows with the tray refused: %q", why)
	}
}

func TestAppHandsOverToTheDesktopApp(t *testing.T) {
	opened, setups := stubApp(t)
	var started []string
	oldStart := startDesktopApp
	findDesktopApp = func(string, func(string) string) (string, bool) { return "/apps/incentru-tray", true }
	startDesktopApp = func(tray string, args ...string) error {
		started = append([]string{tray}, args...)
		return nil
	}
	t.Cleanup(func() { startDesktopApp = oldStart })
	home := t.TempDir()
	getenv := func(k string) string { return map[string]string{"HOME": home}[k] }
	if code := runApp(context.Background(), []string{"--page", "approvals/abcd2345"}, io.Discard, io.Discard, getenv); code != 0 {
		t.Fatalf("code %d", code)
	}
	if strings.Join(started, " ") != "/apps/incentru-tray --page approvals/abcd2345" || *opened != "" || *setups != 0 {
		t.Fatalf("started %v, opened %q, setups %d", started, *opened, *setups)
	}
}
