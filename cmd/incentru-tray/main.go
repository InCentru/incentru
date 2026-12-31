// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !darwin || (desktop && cgo)

// Command incentru-tray is the incentru app: it opens incentru in a window of its own, shows a
// menu in the taskbar or menu bar, starts when the owner signs in, shows notifications and
// opens incentru:// links. It runs the Client (`incentru client --background`) as its own child
// process. It opens no console window; its messages go to tray.log in the state directory.
//
// With no options it opens the window, starting what is needed first. A second start hands
// what it was asked to the app that runs already and exits.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"runtime"
	"time"

	"github.com/InCentru/incentru/internal/applink"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/statedir"
	"github.com/InCentru/incentru/internal/version"
)

func init() {
	// The window and the menu belong to the main thread on every system.
	runtime.LockOSThread()
}

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	fl := flag.NewFlagSet("incentru-tray", flag.ContinueOnError)
	bg := fl.Bool("background", false, "start without opening the window, as at sign-in")
	page := fl.String("page", "", "the page to open, such as approvals")
	link := fl.String("link", "", "an incentru:// link to open")
	what := fl.String("copy", "", `make what you copied "safe", or put the names "back" in it`)
	quit := fl.Bool("quit", false, "ask the running app to stop the Client and quit")
	after := fl.Int("after", 0, "wait for the process with this id to exit first")
	check := fl.Bool("check", false, "exit 0 when this computer can show the window")
	ver := fl.Bool("version", false, "print the app's version")
	installed := fl.Bool("installed", false, "say that InCentru was just installed")
	renew := fl.Bool("renew", false, "ask the running app to make way for this build")
	fl.Bool("open", false, "open the window (the same as no options)")
	if err := fl.Parse(args); err != nil {
		return 2
	}
	// A link handed over by the system may come as the only argument.
	if *link == "" && fl.NArg() == 1 {
		*link = fl.Arg(0)
	} else if fl.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "incentru-tray takes options only, not %q\n", fl.Arg(0))
		return 2
	}
	if *ver {
		// The first line of `incentru version`, which programs read.
		fmt.Printf("incentru %s %s/%s\n", version.Version, runtime.GOOS, runtime.GOARCH)
		return 0
	}
	if *check {
		if canShowWindow() {
			return 0
		}
		return 1
	}

	req := request{Cmd: "open"}
	switch {
	case *quit:
		req = request{Cmd: "quit"}
	case *what != "":
		req = request{Cmd: "copy", What: *what}
		if !req.valid() {
			fmt.Fprintln(os.Stderr, "--copy takes safe or back")
			return 2
		}
	case *link != "":
		if _, err := applink.Parse(*link); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		req = request{Cmd: "link", URL: *link}
	case *page != "":
		if _, err := applink.ParseRoute(*page); err != nil {
			fmt.Fprintln(os.Stderr, "--page takes a page such as approvals or settings/update")
			return 2
		}
		req = request{Cmd: "open", Route: *page}
	case *bg:
		req = request{Cmd: "start"}
	}

	self, err := os.Executable()
	if err != nil {
		return 1
	}
	a := newApp(self, statedir.Find("", os.Getenv))
	a.installed = *installed
	quiet := req.Cmd != "open" && req.Cmd != "link"
	if _, err := os.Stat(a.incentru); errors.Is(err, fs.ErrNotExist) && !*quit && !*renew {
		return a.alone(args, quiet)
	}
	if err := os.MkdirAll(a.stateDir, 0o700); err == nil {
		if f, err := openLog(logPath(a.stateDir)); err == nil {
			a.log = f
			log.SetOutput(f)
		}
	}
	if *after > 0 {
		waitExit(*after, 30*time.Second)
	}

	inst, err := acquire(a.stateDir)
	if *renew {
		if err == nil {
			inst.release() // no app runs: the next start is this build
			return 0
		}
		if !errors.Is(err, errRunning) {
			return 1
		}
		if sendSocket(a.stateDir, request{Cmd: "renew"}) == nil {
			return 0
		}
		// The running build does not know the request: it quits, and this one takes its place.
		if !canShowWindow() || send(a.stateDir, request{Cmd: "quit"}) != nil {
			return 1
		}
		if inst, err = acquireSoon(a.stateDir, 30*time.Second); err != nil {
			log.Printf("the running app did not quit: %v", err)
			return 1
		}
		req = request{Cmd: "start"}
	}
	if errors.Is(err, errRunning) {
		// One app per user: the running one does what was asked.
		if err := sendSoon(a.stateDir, req, 5*time.Second); err != nil {
			log.Printf("the running app could not be reached: %v", err)
			a.sayAlone(message{
				title: func(lang string) string { return i18n.T(lang, "InCentru does not answer") },
				text: func(lang string) string {
					return i18n.T(lang, "It runs already, but it does not answer. Sign out of this computer and in again, then open InCentru.")
				},
				detail: err.Error(), log: true,
			}, quiet)
			return 1
		}
		return 0
	}
	if err != nil {
		log.Printf("the app cannot start: %v", err)
		folder := a.stateDir
		a.sayAlone(message{
			title:  func(lang string) string { return i18n.T(lang, "InCentru did not start") },
			text:   func(lang string) string { return i18n.T(lang, "It can't use its folder, %s.", folder) },
			detail: err.Error(), log: true,
		}, quiet)
		return 1
	}
	defer inst.release()
	if req.Cmd == "quit" {
		fmt.Fprintln(os.Stderr, "incentru is not running")
		return 0
	}
	a.serve = func() { inst.serve(a.handle) }
	a.main(req)
	return 0
}

// sendSoon is send, tried again up to limit: the running app may only just be starting.
func sendSoon(stateDir string, r request, limit time.Duration) error {
	deadline := time.Now().Add(limit)
	for {
		err := send(stateDir, r)
		if err == nil || time.Now().After(deadline) {
			return err
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// acquireSoon is acquire, tried again up to limit while another app still runs.
func acquireSoon(stateDir string, limit time.Duration) (*instance, error) {
	deadline := time.Now().Add(limit)
	for {
		inst, err := acquire(stateDir)
		if !errors.Is(err, errRunning) || time.Now().After(deadline) {
			return inst, err
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// waitExit waits up to limit for the process pid to exit, as a new build of the app does for
// the one it replaces.
func waitExit(pid int, limit time.Duration) {
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) && processRuns(pid) {
		time.Sleep(200 * time.Millisecond)
	}
}
