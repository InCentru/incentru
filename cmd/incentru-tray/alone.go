// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !darwin || (desktop && cgo)

package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	ossignal "os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"

	"github.com/InCentru/incentru/internal/background"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
)

// The app's program is of no use alone: it shows what the incentru program beside it serves. A
// copy without one, such as the bare file from the release page, hands over to the installed app,
// or says what is missing. It leaves the applications menu, the start at sign-in and desktop.json,
// which belong to the installed app, as they are.

// alone does that for the options args and returns the exit code. With quiet it opens no window,
// as at sign-in.
func (a *app) alone(args []string, quiet bool) int {
	for _, tray := range installedApps(a.self, a.stateDir, places(runtime.GOOS, os.Getenv)) {
		err := startApart(tray, args)
		if err == nil {
			return 0
		}
		log.Printf("the installed app at %s cannot start: %v", tray, err)
	}
	a.sayAlone(message{
		title: func(lang string) string { return i18n.T(lang, "This file is only InCentru's window.") },
		text:  func(lang string) string { return i18n.T(lang, "It needs the rest of InCentru to work.") },
		get:   true,
	}, quiet)
	return 1
}

// startApart starts the app at tray with args as a process of its own.
func startApart(tray string, args []string) error {
	cmd := detach(exec.Command(tray, args...))
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// places are the folders InCentru is installed in on goos, this person's own first.
func places(goos string, getenv func(string) string) []string {
	home, _ := os.UserHomeDir()
	var dirs []string
	switch goos {
	case "windows":
		if d := getenv("LOCALAPPDATA"); d != "" {
			dirs = append(dirs, filepath.Join(d, "Programs", "InCentru"))
		}
	case "darwin":
		for _, d := range []string{filepath.Join(home, "Applications"), "/Applications"} {
			dirs = append(dirs, filepath.Join(d, "InCentru.app", "Contents", "MacOS"))
		}
	default:
		dirs = append(dirs, filepath.Join(home, ".local", "bin"), "/usr/local/bin", "/usr/bin")
	}
	if p, err := exec.LookPath("incentru"); err == nil {
		if real, err := filepath.EvalSymlinks(p); err == nil {
			p = real
		}
		dirs = append(dirs, filepath.Dir(p))
	}
	return dirs
}

// installedApps are the apps other than self that stand beside an incentru program: the one that
// last ran for stateDir, then those in dirs.
func installedApps(self, stateDir string, dirs []string) []string {
	if d, ok := client.ReadDesktop(stateDir); ok && filepath.IsAbs(d.Tray) {
		dirs = append([]string{filepath.Dir(d.Tray)}, dirs...)
	}
	var found []string
	for _, dir := range dirs {
		incentru := besideApp(filepath.Join(dir, "x"))
		tray, ok := background.TrayBeside(incentru)
		if !ok || !runnable(incentru) || !runnable(tray) || sameFile(tray, self) || slices.Contains(found, tray) {
			continue
		}
		found = append(found, tray)
	}
	return found
}

// runnable says path is a program this computer can be asked to run.
func runnable(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular() && (runtime.GOOS == "windows" || st.Mode()&0o111 != 0)
}

// aloneSize is the size of the window that shows only a message.
var aloneSize = geometry{Width: 560, Height: 400}

// sayAlone shows m from an app that runs nothing else: in a window, or as a notification with
// quiet and where this computer shows no window. The process ends once the person has seen it.
func (a *app) sayAlone(m message, quiet bool) {
	lang := a.lang()
	text := m.title(lang) + " " + m.text(lang)
	fmt.Fprintln(os.Stderr, text)
	if m.detail != "" {
		fmt.Fprintln(os.Stderr, m.detail)
	}
	if m.get {
		fmt.Fprintln(os.Stderr, downloadURL)
	}
	// The window keeps what it needs in a folder that goes with it.
	stateDir := a.stateDir
	a.stateDir = ""
	exit := func() {
		if a.stateDir != "" {
			_ = os.RemoveAll(a.stateDir)
		}
		os.Exit(1)
	}
	tell := func() {
		button, link := i18n.T(lang, "Get InCentru"), downloadURL
		if !m.get {
			button, link = "", ""
		}
		if err := tellAlone(text, button, link); err != nil {
			log.Printf("the notification could not be shown: %v", err)
		}
		exit()
	}
	if quiet {
		tell()
	}
	pages := &messages{logPath: logPath(stateDir), owner: func() string { return ownerLang(stateDir) }}
	link, origin, err := pages.put(m)
	if err == nil {
		a.stateDir, err = os.MkdirTemp("", "incentru-window-")
	}
	if err != nil {
		log.Printf("the window cannot open: %v", err)
		tell()
	}
	saveGeometry(a.stateDir, aloneSize)
	a.onClosed = exit
	stop := make(chan os.Signal, 1)
	ossignal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-stop
		exit()
	}()
	a.runAlone(func() {
		if !a.showWindow(link, origin) {
			tell()
		}
	})
}
