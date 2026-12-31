// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build desktop && cgo && (linux || darwin)

package main

// #include <stdint.h>
import "C"

import "sync"

// the is the running app, for the calls the native window makes into Go.
var the *app

var (
	queueMu sync.Mutex
	queueID uintptr
	queue   = map[uintptr]func(){}
)

// onMain runs f on the main thread, where the window lives.
func onMain(f func()) {
	queueMu.Lock()
	queueID++
	id := queueID
	queue[id] = f
	queueMu.Unlock()
	dispatch(id)
}

//export goDispatch
func goDispatch(id C.uintptr_t) {
	queueMu.Lock()
	f := queue[uintptr(id)]
	delete(queue, uintptr(id))
	queueMu.Unlock()
	if f != nil {
		f()
	}
}

//export goPageMessage
func goPageMessage(msg *C.char) {
	s := C.GoString(msg)
	if the != nil {
		go the.fromPage(s)
	}
}

//export goOpenOutside
func goOpenOutside(uri *C.char) {
	s := C.GoString(uri)
	go openOutside(s)
}

//export goWindowHidden
func goWindowHidden(width, height, x, y C.int) {
	if the != nil {
		g := geometry{Width: int(width), Height: int(height), X: int(x), Y: int(y)}
		go func() {
			saveGeometry(the.stateDir, g)
			the.windowClosed()
		}()
	}
}

// pressed is called with what a shortcut is for each time it is pressed.
var (
	pressMu sync.Mutex
	pressed func(what string)
)

func onPress(press func(what string)) {
	pressMu.Lock()
	defer pressMu.Unlock()
	pressed = press
}

//export goShortcut
func goShortcut(which C.int) {
	pressMu.Lock()
	press := pressed
	pressMu.Unlock()
	if press != nil && (which == 0 || which == 1) {
		press([]string{copySafe, copyBack}[which])
	}
}

// cBool is on as C takes it.
func cBool(on bool) C.int {
	if on {
		return 1
	}
	return 0
}
