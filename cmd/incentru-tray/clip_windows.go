// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"fmt"
	"log"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/local"
)

// The clipboard and the shortcuts on Windows live on a thread of their own, with a window that
// is never shown: the clipboard belongs to a window, and shortcuts reach the thread that asked
// for them.

var (
	procOpenClipboard     = user32.NewProc("OpenClipboard")
	procCloseClipboard    = user32.NewProc("CloseClipboard")
	procEmptyClipboard    = user32.NewProc("EmptyClipboard")
	procGetClipboardData  = user32.NewProc("GetClipboardData")
	procSetClipboardData  = user32.NewProc("SetClipboardData")
	procIsFormatAvailable = user32.NewProc("IsClipboardFormatAvailable")
	procSequenceNumber    = user32.NewProc("GetClipboardSequenceNumber")
	procRegisterFormat    = user32.NewProc("RegisterClipboardFormatW")
	procCreateWindowEx    = user32.NewProc("CreateWindowExW")
	procGetMessage        = user32.NewProc("GetMessageW")
	procDispatchMessage   = user32.NewProc("DispatchMessageW")
	procPostMessage       = user32.NewProc("PostMessageW")
	procRegisterHotKey    = user32.NewProc("RegisterHotKey")
	procUnregisterHotKey  = user32.NewProc("UnregisterHotKey")

	kernel32         = windows.NewLazySystemDLL("kernel32.dll")
	procGlobalAlloc  = kernel32.NewProc("GlobalAlloc")
	procGlobalFree   = kernel32.NewProc("GlobalFree")
	procGlobalLock   = kernel32.NewProc("GlobalLock")
	procGlobalUnlock = kernel32.NewProc("GlobalUnlock")
	procGlobalSize   = kernel32.NewProc("GlobalSize")
	procMoveMemory   = kernel32.NewProc("RtlMoveMemory")
)

const (
	cfUnicodeText = 13
	gmemMoveable  = 0x0002
	wmHotKey      = 0x0312
	wmDo          = 0x8000 // WM_APP: run what waits in deskThread.work
	hwndMessage   = ^uintptr(2)

	modAlt      = 0x0001
	modControl  = 0x0002
	modShift    = 0x0004
	modWin      = 0x0008
	modNoRepeat = 0x4000

	errorHotKeyTaken = windows.Errno(1409) // ERROR_HOTKEY_ALREADY_REGISTERED
)

// clipboardWait is how long another program may keep the clipboard open before this one gives up.
const clipboardWait = time.Second

// deskThread is the thread with the hidden window.
type deskThread struct {
	hwnd uintptr
	work chan func()

	mu    sync.Mutex
	press func(what string)
}

// winMessage is MSG.
type winMessage struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	x, y    int32
}

// startDesk starts the thread; it is nil when Windows gives it no window.
func startDesk() *deskThread {
	d := &deskThread{work: make(chan func(), 16)}
	ready := make(chan bool)
	go d.run(ready)
	if !<-ready {
		return nil
	}
	return d
}

func (d *deskThread) run(ready chan<- bool) {
	runtime.LockOSThread()
	class, _ := windows.UTF16PtrFromString("STATIC")
	hwnd, _, err := procCreateWindowEx.Call(0, uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 0, 0, hwndMessage, 0, 0, 0)
	if hwnd == 0 {
		log.Printf("the clipboard cannot be reached: %v", err)
		ready <- false
		return
	}
	d.hwnd = hwnd
	ready <- true
	var m winMessage
	for {
		if r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0); int32(r) <= 0 {
			return
		}
		switch m.message {
		case wmDo:
			(<-d.work)()
		case wmHotKey:
			d.mu.Lock()
			press := d.press
			d.mu.Unlock()
			if press != nil && m.wParam < 2 {
				press([]string{copySafe, copyBack}[m.wParam])
			}
		default:
			procDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
		}
	}
}

// do runs f on the thread and waits for it.
func (d *deskThread) do(f func() error) error {
	done := make(chan error, 1)
	d.work <- func() { done <- f() }
	if r, _, err := procPostMessage.Call(d.hwnd, wmDo, 0, 0); r == 0 {
		return fmt.Errorf("the clipboard's thread does not answer: %w", err)
	}
	return <-done
}

// open opens the clipboard, which one program at a time can have open.
func (d *deskThread) open() error {
	for end := time.Now().Add(clipboardWait); ; time.Sleep(20 * time.Millisecond) {
		r, _, err := procOpenClipboard.Call(d.hwnd)
		if r != 0 {
			return nil
		}
		if time.Now().After(end) {
			return fmt.Errorf("another program keeps the clipboard open: %w", err)
		}
	}
}

func sequence() uint64 {
	n, _, _ := procSequenceNumber.Call()
	return uint64(uint32(n))
}

func (d *deskThread) take(holding string) (text string, mark uint64, err error) {
	err = d.do(func() error {
		if err := d.open(); err != nil {
			return err
		}
		defer func() {
			procCloseClipboard.Call()
			mark = sequence() // closing the clipboard may count as a change too
		}()
		if r, _, _ := procIsFormatAvailable.Call(cfUnicodeText); r == 0 {
			return errNoText
		}
		h, _, err := procGetClipboardData.Call(cfUnicodeText)
		if h == 0 {
			return fmt.Errorf("the text could not be read: %w", err)
		}
		if text, err = globalText(h); err != nil {
			return err
		}
		if text == "" {
			return errNoText
		}
		if holding == "" {
			return nil
		}
		return leaveText(holding, true)
	})
	return text, mark, err
}

func (d *deskThread) put(mark uint64, text string) error {
	return d.do(func() error {
		if err := d.open(); err != nil {
			return err
		}
		defer procCloseClipboard.Call()
		// Nobody else can change it while it is open here.
		if sequence() != mark {
			return errChanged
		}
		return leaveText(text, false)
	})
}

func (d *deskThread) say(string, string) bool { return false }

// globalText is the text in the clipboard's memory h, up to its first zero.
func globalText(h uintptr) (string, error) {
	size, _, _ := procGlobalSize.Call(h)
	p, _, err := procGlobalLock.Call(h)
	if p == 0 {
		return "", fmt.Errorf("the text could not be read: %w", err)
	}
	defer procGlobalUnlock.Call(h)
	if size < 2 {
		return "", nil
	}
	buf := make([]uint16, size/2)
	procMoveMemory.Call(uintptr(unsafe.Pointer(&buf[0])), p, uintptr(len(buf)*2))
	return windows.UTF16ToString(buf), nil
}

// leaveText empties the open clipboard and puts text there, as plain text only. It stays out of
// the clipboard Windows shares with the person's other computers, and passing text stays out of
// its history too.
func leaveText(text string, passing bool) error {
	raw, err := windows.UTF16FromString(text)
	if err != nil {
		return errors.New("the text holds a zero character")
	}
	if r, _, err := procEmptyClipboard.Call(); r == 0 {
		return fmt.Errorf("the clipboard could not be changed: %w", err)
	}
	if err := setData(cfUnicodeText, unsafe.Pointer(&raw[0]), uintptr(len(raw)*2)); err != nil {
		return err
	}
	no := uint32(0)
	formats := []string{"CanUploadToCloudClipboard"}
	if passing {
		formats = append(formats, "ExcludeClipboardContentFromMonitorProcessing")
	}
	for _, name := range formats {
		ptr, _ := windows.UTF16PtrFromString(name)
		if f, _, _ := procRegisterFormat.Call(uintptr(unsafe.Pointer(ptr))); f != 0 {
			_ = setData(f, unsafe.Pointer(&no), unsafe.Sizeof(no))
		}
	}
	return nil
}

// setData hands Windows a copy of the size bytes at p as the clipboard's format.
func setData(format uintptr, p unsafe.Pointer, size uintptr) error {
	h, _, err := procGlobalAlloc.Call(gmemMoveable, size)
	if h == 0 {
		return fmt.Errorf("no memory for the clipboard: %w", err)
	}
	at, _, err := procGlobalLock.Call(h)
	if at == 0 {
		procGlobalFree.Call(h)
		return fmt.Errorf("no memory for the clipboard: %w", err)
	}
	procMoveMemory.Call(at, uintptr(p), size)
	procGlobalUnlock.Call(h)
	if r, _, err := procSetClipboardData.Call(format, h); r == 0 {
		procGlobalFree.Call(h) // Windows owns it only once this worked
		return fmt.Errorf("the clipboard could not be changed: %w", err)
	}
	return nil
}

func (d *deskThread) bind(safe, back local.Keys, press func(what string)) client.ShortcutState {
	d.mu.Lock()
	d.press = press
	d.mu.Unlock()
	err := d.do(func() error {
		for id, k := range []local.Keys{safe, back} {
			if r, _, err := procRegisterHotKey.Call(d.hwnd, uintptr(id), held(k), virtualKey(k.Key)); r == 0 {
				for i := range id {
					procUnregisterHotKey.Call(d.hwnd, uintptr(i))
				}
				return err
			}
		}
		return nil
	})
	switch {
	case err == nil:
		return client.ShortcutState{State: client.ShortcutsOn}
	case errors.Is(err, errorHotKeyTaken):
		return client.ShortcutState{State: client.ShortcutsTaken}
	}
	log.Printf("Windows gave no shortcuts: %v", err)
	return client.ShortcutState{State: client.ShortcutsRefused}
}

func (d *deskThread) unbind() {
	_ = d.do(func() error {
		for id := range 2 {
			procUnregisterHotKey.Call(d.hwnd, uintptr(id))
		}
		return nil
	})
}

func held(k local.Keys) uintptr {
	m := uintptr(modNoRepeat)
	for flag, on := range map[uintptr]bool{modControl: k.Ctrl, modAlt: k.Alt, modShift: k.Shift, modWin: k.Cmd} {
		if on {
			m |= flag
		}
	}
	return m
}

// virtualKey is Windows' code for key: that of a letter or a digit is the character itself.
func virtualKey(key string) uintptr {
	if len(key) == 1 {
		return uintptr(key[0])
	}
	var n uintptr
	_, _ = fmt.Sscanf(key, "F%d", &n)
	return 0x70 + n - 1 // VK_F1
}
