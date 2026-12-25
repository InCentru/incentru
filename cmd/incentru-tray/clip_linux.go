// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build desktop && cgo

package main

/*
#cgo pkg-config: gtk+-3.0 x11
#include <stdlib.h>
#include "clip_linux.h"
*/
import "C"

import (
	"errors"
	"strings"
	"sync"
	"unsafe"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/local"
)

// gtkClipboard is the clipboard on Linux. GTK runs on the main thread; every call goes there.
type gtkClipboard struct{}

// taken is what an ask for the clipboard's text gave.
type taken struct {
	text string
	mark uint64
	err  error
}

var (
	takingMu sync.Mutex
	takingID uintptr
	taking   = map[uintptr]chan taken{}
)

//export goClipTaken
func goClipTaken(id C.uintptr_t, status C.int, text *C.char, mark C.uint64_t) {
	takingMu.Lock()
	ch := taking[uintptr(id)]
	delete(taking, uintptr(id))
	takingMu.Unlock()
	if ch == nil {
		return
	}
	switch status {
	case C.CLIP_OK:
		ch <- taken{text: C.GoString(text), mark: uint64(mark)}
	case C.CLIP_NO_TEXT:
		ch <- taken{err: errNoText}
	default:
		ch <- taken{err: errors.New("the app it was copied from did not answer")}
	}
}

func (gtkClipboard) take(holding string) (string, uint64, error) {
	ch := make(chan taken, 1)
	takingMu.Lock()
	takingID++
	id := takingID
	taking[id] = ch
	takingMu.Unlock()
	onMain(func() {
		c := C.CString(holding)
		C.incentru_clip_take(C.uintptr_t(id), c)
		C.free(unsafe.Pointer(c))
	})
	got := <-ch
	return got.text, got.mark, got.err
}

func (gtkClipboard) put(mark uint64, text string) error {
	ch := make(chan C.int, 1)
	onMain(func() {
		c := C.CString(strings.ReplaceAll(text, "\x00", ""))
		ch <- C.incentru_clip_put(C.uint64_t(mark), c)
		C.free(unsafe.Pointer(c))
	})
	switch <-ch {
	case C.CLIP_OK:
		return nil
	case C.CLIP_CHANGED:
		return errChanged
	}
	return errors.New("the clipboard could not be changed")
}

func (gtkClipboard) say(string, string) bool { return false }

// x11Keys are the shortcuts on X11.
type x11Keys struct{}

var (
	pressMu sync.Mutex
	pressed func(what string)
)

//export goShortcut
func goShortcut(which C.int) {
	pressMu.Lock()
	press := pressed
	pressMu.Unlock()
	if press != nil {
		press([]string{copySafe, copyBack}[which])
	}
}

func (k x11Keys) bind(safe, back local.Keys, press func(what string)) client.ShortcutState {
	pressMu.Lock()
	pressed = press
	pressMu.Unlock()
	ch := make(chan bool, 1)
	onMain(func() {
		ok := grabKey(0, safe) && grabKey(1, back)
		if !ok {
			C.incentru_keys_free()
		}
		ch <- ok
	})
	if !<-ch {
		return client.ShortcutState{State: client.ShortcutsTaken}
	}
	return client.ShortcutState{State: client.ShortcutsOn}
}

func (k x11Keys) unbind() {
	done := make(chan struct{})
	onMain(func() { C.incentru_keys_free(); close(done) })
	<-done
}

func grabKey(which int, k local.Keys) bool {
	key := k.Key
	if len(key) == 1 {
		key = strings.ToLower(key)
	}
	held := func(on bool) C.int {
		if on {
			return 1
		}
		return 0
	}
	c := C.CString(key)
	defer C.free(unsafe.Pointer(c))
	return C.incentru_key_grab(C.int(which), c, held(k.Ctrl), held(k.Alt), held(k.Shift), held(k.Cmd)) == 1
}
