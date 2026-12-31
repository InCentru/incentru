// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build desktop && cgo

package main

/*
#cgo pkg-config: gtk+-3.0 webkit2gtk-4.1
#include <stdlib.h>
#include "clip_linux.h"
#include "native_linux.h"
*/
import "C"

import (
	"fmt"
	"os"
	"time"
	"unsafe"

	"fyne.io/systray"
)

// gtkWindow is the window on Linux. GTK runs on the main thread; every call goes there.
type gtkWindow struct{ a *app }

// canShowWindow says GTK can open a window on this display.
func canShowWindow() bool { return C.incentru_gtk_init() == 1 }

// main runs the app: GTK on the main thread, and the menu, which Linux shows over D-Bus, beside it.
func (a *app) main(first request) {
	if C.incentru_gtk_init() != 1 {
		a.win = noWindow{}
		systray.Run(func() { a.ready(first) }, nil)
		return
	}
	the = a
	a.win = gtkWindow{a: a}
	clip := gtkClipboard{a: a}
	a.clip = clip
	if C.incentru_on_x11() == 1 {
		a.binder = x11Keys{}
	} else {
		a.binder = &portalKeys{text: a.text, activated: clip.comeForward, answerIn: 2 * time.Minute}
	}
	go systray.Run(func() { a.ready(first) }, nil)
	C.incentru_gtk_main()
}

// runAlone runs show, which shows a window or ends the process, with no icon in the panel.
func (a *app) runAlone(show func()) {
	if C.incentru_gtk_init() != 1 {
		a.win = noWindow{}
		show()
		return
	}
	the = a
	a.win = gtkWindow{a: a}
	go show()
	C.incentru_gtk_main()
}

func (w gtkWindow) show(link, origin string) bool {
	g := loadGeometry(w.a.stateDir)
	dir := webviewDir(w.a.stateDir)
	_ = os.MkdirAll(dir, 0o700)
	onMain(func() {
		cs := []*C.char{C.CString(link), C.CString(origin), C.CString(fmt.Sprintf(pageScript, "window.webkit.messageHandlers.incentru.postMessage")), C.CString(dir)}
		C.incentru_window_show(cs[0], cs[1], cs[2], cs[3], C.int(g.Width), C.int(g.Height))
		for _, c := range cs {
			C.free(unsafe.Pointer(c))
		}
	})
	return true
}

func (w gtkWindow) eval(js string) {
	onMain(func() {
		c := C.CString(js)
		C.incentru_window_eval(c)
		C.free(unsafe.Pointer(c))
	})
}

func (w gtkWindow) quit() { onMain(func() { C.incentru_clip_keep(); C.incentru_gtk_quit() }) }

func dispatch(id uintptr) { C.incentru_dispatch(C.uintptr_t(id)) }
