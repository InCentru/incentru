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
	"cmp"
	"errors"
	"strings"
	"sync"
	"unsafe"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/local"
)

// gtkClipboard is the clipboard on Linux. GTK runs on the main thread; every call goes there.
type gtkClipboard struct{ a *app }

// taken is what an ask of the clipboard gave.
type taken struct {
	text   string
	mark   uint64
	status C.int
}

var (
	takingMu sync.Mutex
	takingID uintptr
	taking   = map[uintptr]chan taken{}
)

// asked makes a channel for the answer to an ask of the clipboard, and its number.
func asked() (uintptr, <-chan taken) {
	ch := make(chan taken, 1)
	takingMu.Lock()
	defer takingMu.Unlock()
	takingID++
	taking[takingID] = ch
	return takingID, ch
}

func answered(id C.uintptr_t, t taken) {
	takingMu.Lock()
	ch := taking[uintptr(id)]
	delete(taking, uintptr(id))
	takingMu.Unlock()
	if ch != nil {
		ch <- t
	}
}

//export goClipTaken
func goClipTaken(id C.uintptr_t, status C.int, text *C.char, mark C.uint64_t) {
	answered(id, taken{text: C.GoString(text), mark: uint64(mark), status: status})
}

//export goClipPut
func goClipPut(id C.uintptr_t, status C.int) { answered(id, taken{status: status}) }

func (g gtkClipboard) take(holding string) (string, uint64, error) {
	id, answer := asked()
	meanwhile := cmp.Or(holding, g.a.text("clip_reading"))
	onMain(func() {
		c, doing := C.CString(holding), C.CString(meanwhile)
		C.incentru_clip_take(C.uintptr_t(id), c, doing)
		C.free(unsafe.Pointer(c))
		C.free(unsafe.Pointer(doing))
	})
	got := <-answer
	switch got.status {
	case C.CLIP_OK:
		return got.text, got.mark, nil
	case C.CLIP_NO_TEXT:
		return "", 0, errNoText
	}
	return "", 0, errors.New("the desktop or the app it was copied from gave no text")
}

func (gtkClipboard) put(mark uint64, text string) error {
	id, answer := asked()
	onMain(func() {
		c := C.CString(strings.ReplaceAll(text, "\x00", ""))
		C.incentru_clip_put(C.uintptr_t(id), C.uint64_t(mark), c)
		C.free(unsafe.Pointer(c))
	})
	switch (<-answer).status {
	case C.CLIP_OK:
		return nil
	case C.CLIP_CHANGED:
		return errChanged
	}
	return errors.New("the desktop did not take the text")
}

func (gtkClipboard) say(title, body string) bool {
	ch := make(chan bool, 1)
	onMain(func() {
		cs := []*C.char{C.CString(title), C.CString(body)}
		ch <- C.incentru_clip_say(cs[0], cs[1]) == 1
		for _, c := range cs {
			C.free(unsafe.Pointer(c))
		}
	})
	return <-ch
}

// comeForward lets the small window come to the front, with the token a shortcut came with.
func (gtkClipboard) comeForward(token string) {
	onMain(func() {
		c := C.CString(token)
		C.incentru_clip_token(c)
		C.free(unsafe.Pointer(c))
	})
}

// x11Keys are the shortcuts on X11.
type x11Keys struct{}

func (k x11Keys) bind(safe, back local.Keys, press func(what string)) client.ShortcutState {
	onPress(press)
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
	c := C.CString(key)
	defer C.free(unsafe.Pointer(c))
	return C.incentru_key_grab(C.int(which), c, cBool(k.Ctrl), cBool(k.Alt), cBool(k.Shift), cBool(k.Cmd)) == 1
}
