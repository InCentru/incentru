// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build desktop && cgo

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework WebKit -framework UserNotifications
#include <stdlib.h>
#include "native_darwin.h"
*/
import "C"

import (
	"fmt"
	"strings"
	"sync"
	"unsafe"

	"fyne.io/systray"

	"github.com/InCentru/incentru/internal/applink"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/desktop"
)

// cocoaWindow is the window on macOS. AppKit runs on the main thread; every call goes there.
type cocoaWindow struct{ a *app }

func canShowWindow() bool { return true }

// main runs the menu bar's run loop on the main thread; the window joins it when it opens.
func (a *app) main(first request) {
	the = a
	a.win = cocoaWindow{a: a}
	a.clip, a.binder = macClipboard{}, macKeys{}
	C.incentru_apple_events()
	systray.Run(func() {
		a.ready(first)
		events.ready()
	}, nil)
}

// runAlone runs show, which shows a window or ends the process, with nothing in the menu bar.
func (a *app) runAlone(show func()) {
	the = a
	a.win = cocoaWindow{a: a}
	systray.Run(func() { go show() }, nil)
}

// events holds what macOS asks of the app before it is ready, such as the link it was opened
// with, which comes as an Apple event rather than as an argument.
var events = &early{}

type early struct {
	mu     sync.Mutex
	done   bool
	queued []request
}

// deliver hands r to the app, or keeps it until the app is ready.
func (e *early) deliver(r request) {
	e.mu.Lock()
	if !e.done {
		e.queued = append(e.queued, r)
		e.mu.Unlock()
		return
	}
	e.mu.Unlock()
	go the.handle(r)
}

func (e *early) ready() {
	e.mu.Lock()
	e.done = true
	queued := e.queued
	e.queued = nil
	e.mu.Unlock()
	for _, r := range queued {
		go the.handle(r)
	}
}

//export goOpenLink
func goOpenLink(url *C.char) {
	link := C.GoString(url)
	if _, err := applink.Parse(link); err != nil {
		return
	}
	events.deliver(request{Cmd: "link", URL: link})
}

//export goReopen
func goReopen() { events.deliver(request{Cmd: "open"}) }

func (w cocoaWindow) show(link, origin string) bool {
	g := loadGeometry(w.a.stateDir)
	w.a.mu.Lock()
	st := w.a.st
	w.a.mu.Unlock()
	keys := []string{"hide", "quit", "edit", "undo", "redo", "cut", "copy", "paste", "select_all", "window", "close"}
	labels := make([]string, len(keys))
	for i, k := range keys {
		labels[i] = strings.ReplaceAll(label(st, k), "\n", " ")
	}
	onMain(func() {
		cs := []*C.char{C.CString(link), C.CString(origin), C.CString(fmt.Sprintf(pageScript, "window.webkit.messageHandlers.incentru.postMessage")), C.CString(strings.Join(labels, "\n"))}
		C.incentru_window_show(cs[0], cs[1], cs[2], cs[3], C.int(g.Width), C.int(g.Height), unsafe.Pointer(&iconLarge[0]), C.int(len(iconLarge)))
		for _, c := range cs {
			C.free(unsafe.Pointer(c))
		}
	})
	return true
}

func (w cocoaWindow) eval(js string) {
	onMain(func() {
		c := C.CString(js)
		C.incentru_window_eval(c)
		C.free(unsafe.Pointer(c))
	})
}

func (w cocoaWindow) quit() {}

func dispatch(id uintptr) { C.incentru_dispatch(C.uintptr_t(id)) }

// Notifications: the system's own, with Approve and Open buttons, in an app bundle that may
// show them; otherwise the plain kind osascript shows.

var notes struct {
	once   sync.Once
	native bool
	mu     sync.Mutex
	shown  map[string]client.Notice
}

func (a *app) notify(n client.Notice) {
	a.mu.Lock()
	st := a.st
	a.mu.Unlock()
	notes.once.Do(func() {
		notes.shown = map[string]client.Notice{}
		done := make(chan bool)
		onMain(func() {
			ap, op := C.CString(label(st, "approve")), C.CString(label(st, "open_n"))
			done <- C.incentru_notify_init(ap, op) == 1
			C.free(unsafe.Pointer(ap))
			C.free(unsafe.Pointer(op))
		})
		notes.native = <-done
	})
	if notes.native {
		notes.mu.Lock()
		notes.shown[n.ID] = n
		notes.mu.Unlock()
		done := make(chan bool)
		onMain(func() {
			cs := []*C.char{C.CString(n.ID), C.CString(n.Title), C.CString(n.Body)}
			approvable := 0
			if n.ApproveID != "" {
				approvable = 1
			}
			done <- C.incentru_notify(cs[0], cs[1], cs[2], C.int(approvable)) == 1
			for _, c := range cs {
				C.free(unsafe.Pointer(c))
			}
		})
		if <-done {
			return
		}
	}
	_ = desktop.Notify(n.Title, n.Body, "")
}

//export goNotificationAction
func goNotificationAction(id, action *C.char) {
	notes.mu.Lock()
	n, ok := notes.shown[C.GoString(id)]
	notes.mu.Unlock()
	if !ok || the == nil {
		return
	}
	if C.GoString(action) == "approve" && n.ApproveID != "" {
		go the.approve(n.ApproveID)
		return
	}
	the.start()
	go the.open(n.Route)
}

//export goQuit
func goQuit() {
	if the != nil {
		go the.quit()
	}
}
