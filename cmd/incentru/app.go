// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/update"
)

// pageName is a Client page as `incentru app --page` takes it, such as settings/update.
var pageName = regexp.MustCompile(`^[a-z0-9-]+(/[a-z0-9_-]+)*$`)

// Replaced in tests.
var (
	// appGOOS is the system `incentru app` behaves for.
	appGOOS = runtime.GOOS
	// openLink opens a Client link in the browser.
	openLink = func(link string, getenv func(string) string) error { return client.OpenBrowser(link, getenv) }
	// tellUser shows a message in a window, for a program started with no terminal.
	tellUser = showDialog
)

// runApp is `incentru app`, what the desktop shortcut, the macOS app and the Windows tray run: it
// makes sure the Client runs, in the background at every sign-in unless the owner turned that off,
// and opens it. It asks nothing and needs no terminal.
func runApp(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	l := newLocalFlags("app", stderr)
	noOpen := l.flags.Bool("no-open", false, "make sure the Client runs, without opening it")
	page := l.flags.String("page", "", "the Client page to open, such as settings/update")
	positional, code, ok := l.parse(args)
	if !ok {
		return code
	}
	if len(positional) > 0 {
		return complain(stderr, 2, "app takes options only, not %q", positional[0])
	}
	if *page != "" && !pageName.MatchString(*page) {
		return complain(stderr, 2, "--page takes a page name such as settings/update")
	}
	if exe, err := update.Base(getenv); err == nil && appGOOS == "darwin" && onDiskImage(exe) {
		tellUser("Drag InCentru to Applications, then open it from there.")
		return 0
	}
	explicitDir := *l.dir != "" || getenv("INCENTRU_STATE_DIR") != ""
	dir := stateDir(*l.dir, getenv)
	// The incentru app opens incentru in its own window, and runs the Client itself.
	if tray, ok := findDesktopApp(dir, getenv); ok && !explicitDir {
		args := []string{}
		switch {
		case *noOpen:
			args = append(args, "--background")
		case *page != "":
			args = append(args, "--page", *page)
		}
		if err := startDesktopApp(tray, args...); err == nil {
			return 0
		}
	}
	// On Windows the tray starts the Client at sign-in, as the installer set it up.
	if appGOOS != "windows" && !backgroundOff(dir) {
		clientSetup(dir, explicitDir, io.Discard, stderr)
	}
	link, err := ensureClient(ctx, dir, explicitDir, stderr)
	if err != nil {
		tellUser("InCentru could not start. Open it again in a moment; if it still does not start, restart your computer.")
		return complain(stderr, 1, "%v", err)
	}
	if *noOpen {
		return 0
	}
	if *page != "" {
		link += "&page=" + *page // pageName allows nothing that needs escaping
	}
	if err := openLink(link, getenv); err != nil {
		showLink(stdout, link, true, getenv)
	}
	return 0
}

// backgroundOff says the owner turned the background Client off in the Client's Settings.
func backgroundOff(dir string) bool {
	store, err := local.Open(dir)
	if err != nil {
		return false
	}
	data, err := store.Load()
	return err == nil && data.Settings.BackgroundOff
}

// saveBackgroundOff keeps the owner's choice to run the Client in the background or not, which
// `incentru app` follows.
func saveBackgroundOff(dir string, off bool) error {
	store, err := local.Open(dir)
	if err != nil {
		return err
	}
	data, err := store.Load()
	if err != nil {
		return err
	}
	if data.Settings.BackgroundOff == off {
		return nil
	}
	data.Settings.BackgroundOff = off
	return store.Save(data)
}

// onDiskImage says exe runs from a mounted disk image, before it was copied to Applications.
func onDiskImage(exe string) bool {
	return strings.HasPrefix(exe, "/Volumes/")
}

// inAppBundle says exe is the program of a macOS app, which Finder starts with no command.
func inAppBundle(exe string) bool {
	return strings.Contains(exe, ".app/Contents/MacOS/")
}

// appStart says main should run `app`: the macOS app was opened from Finder, which gives no
// command, or only the process serial number older systems add.
func appStart(args []string, exe string) bool {
	if !inAppBundle(exe) {
		return false
	}
	return len(args) == 0 || (len(args) == 1 && strings.HasPrefix(args[0], "-psn_"))
}

// showDialog shows message in a window on macOS; elsewhere it does nothing.
func showDialog(message string) {
	if runtime.GOOS != "darwin" {
		return
	}
	script := fmt.Sprintf("display dialog %q buttons {\"OK\"} default button \"OK\" with title \"InCentru\"", message)
	_ = exec.Command("osascript", "-e", script).Run()
}

// appArgs is the command line main runs: `app` for the macOS app opened from Finder. The
// installed program decides, so a staged build the app runs in its place opens the Client too.
func appArgs(args []string) []string {
	exe, err := update.Base(os.Getenv)
	if err == nil && appStart(args, exe) {
		return []string{"app"}
	}
	return args
}
