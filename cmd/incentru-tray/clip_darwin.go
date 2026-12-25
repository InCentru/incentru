// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build desktop && cgo

package main

/*
#cgo LDFLAGS: -framework Carbon
#include <stdlib.h>
#include "clip_darwin.h"
*/
import "C"

import (
	"errors"
	"unsafe"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/local"
)

// macClipboard is the clipboard on macOS, and macKeys the shortcuts. AppKit runs on the main
// thread; every call goes there.
type (
	macClipboard struct{}
	macKeys      struct{}
)

// mainly runs f on the main thread and waits for it.
func mainly(f func()) {
	done := make(chan struct{})
	onMain(func() { f(); close(done) })
	<-done
}

func (macClipboard) take(holding string) (text string, mark uint64, err error) {
	mainly(func() {
		c := C.CString(holding)
		defer C.free(unsafe.Pointer(c))
		var m C.int64_t
		var status C.int
		raw := C.incentru_clip_take(c, &m, &status)
		if raw != nil {
			text, mark = C.GoString(raw), uint64(m)
			C.free(unsafe.Pointer(raw))
			return
		}
		if err = errNoText; status != C.CLIP_NO_TEXT {
			err = errors.New("macOS gave no text")
		}
	})
	return text, mark, err
}

func (macClipboard) put(mark uint64, text string) (err error) {
	mainly(func() {
		c := C.CString(text)
		defer C.free(unsafe.Pointer(c))
		switch C.incentru_clip_put(C.int64_t(mark), c) {
		case C.CLIP_OK:
		case C.CLIP_CHANGED:
			err = errChanged
		default:
			err = errors.New("the clipboard could not be changed")
		}
	})
	return err
}

func (macClipboard) say(string, string) bool { return false }

func (macKeys) bind(safe, back local.Keys, press func(what string)) client.ShortcutState {
	onPress(press)
	got := C.int(1)
	mainly(func() {
		for i, k := range []local.Keys{safe, back} {
			c := C.CString(k.Key)
			got = C.incentru_key_register(C.int(i), c, cBool(k.Ctrl), cBool(k.Alt), cBool(k.Shift), cBool(k.Cmd))
			C.free(unsafe.Pointer(c))
			if got != 1 {
				C.incentru_keys_free()
				return
			}
		}
	})
	switch got {
	case 1:
		return client.ShortcutState{State: client.ShortcutsOn}
	case 0:
		return client.ShortcutState{State: client.ShortcutsTaken}
	}
	return client.ShortcutState{State: client.ShortcutsRefused}
}

func (macKeys) unbind() { mainly(func() { C.incentru_keys_free() }) }
