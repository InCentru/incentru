// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"log"
	"os"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"fyne.io/systray"
	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

// The window on Windows is WebView2 in a window of its own thread, beside the taskbar icon's
// thread, which is the main one.

var (
	user32             = windows.NewLazySystemDLL("user32.dll")
	procSetWindowLong  = user32.NewProc("SetWindowLongPtrW")
	procCallWindowProc = user32.NewProc("CallWindowProcW")
	procShowWindow     = user32.NewProc("ShowWindow")
	procSetForeground  = user32.NewProc("SetForegroundWindow")
	procGetWindowRect  = user32.NewProc("GetWindowRect")
	procSetWindowPos   = user32.NewProc("SetWindowPos")
	procMonitorFromPt  = user32.NewProc("MonitorFromPoint")
	procIsIconic       = user32.NewProc("IsIconic")
	procSystemMetrics  = user32.NewProc("GetSystemMetrics")
)

const (
	gwlpWndProc  = ^uintptr(3) // GWLP_WNDPROC, -4
	wmClose      = 0x0010
	swHide       = 0
	swShow       = 5
	swRestore    = 9
	swpNoZOrder  = 0x0004
	monitorNull  = 0
	windowsFirst = 1 // the icon resource the window uses
)

func canShowWindow() bool { return true }

func (a *app) main(first request) {
	a.win = &edgeWindow{a: a}
	if d := startDesk(); d != nil {
		a.clip, a.binder = d, d
	}
	systray.Run(func() { a.ready(first) }, nil)
}

type edgeWindow struct {
	a *app

	mu     sync.Mutex
	view   webview2.WebView
	hwnd   uintptr
	failed bool // WebView2 is missing on this computer
}

type rect struct{ left, top, right, bottom int32 }

// edge is the window whose WM_CLOSE hides it; there is only one.
var (
	edge     *edgeWindow
	edgeProc uintptr
	oldProc  uintptr
)

func (e *edgeWindow) show(link, origin string) bool {
	e.mu.Lock()
	if e.failed {
		e.mu.Unlock()
		return false
	}
	if e.view == nil {
		created := make(chan bool)
		go e.run(created)
		if !<-created {
			e.failed = true
			e.mu.Unlock()
			return false
		}
	}
	view, hwnd := e.view, e.hwnd
	e.mu.Unlock()
	view.Dispatch(func() {
		if link != "" {
			view.Navigate(link)
		}
		if r, _, _ := procIsIconic.Call(hwnd); r != 0 {
			procShowWindow.Call(hwnd, swRestore)
		} else {
			procShowWindow.Call(hwnd, swShow)
		}
		procSetForeground.Call(hwnd)
	})
	return true
}

// run makes the window on a thread of its own and runs its messages until the app quits.
func (e *edgeWindow) run(created chan<- bool) {
	runtime.LockOSThread()
	g := loadGeometry(e.a.stateDir)
	// The window fits the screen, with room to spare for the taskbar.
	if w, _, _ := procSystemMetrics.Call(0); w > 0 && g.Width > int(w)*9/10 {
		g.Width = int(w) * 9 / 10
	}
	if h, _, _ := procSystemMetrics.Call(1); h > 0 && g.Height > int(h)*8/10 {
		g.Height = int(h) * 8 / 10
	}
	dir := webviewDir(e.a.stateDir)
	_ = os.MkdirAll(dir, 0o700)
	view := webview2.NewWithOptions(webview2.WebViewOptions{
		DataPath:  dir,
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title: "incentru", Width: uint(g.Width), Height: uint(g.Height), IconId: windowsFirst, Center: g.X == 0 && g.Y == 0,
		},
	})
	if view == nil {
		log.Printf("the window cannot open: WebView2 is missing")
		created <- false
		return
	}
	if err := view.Bind("incentruPost", func(msg string) { go e.a.fromPage(msg) }); err != nil {
		log.Printf("the window cannot talk to the app: %v", err)
	}
	view.Init(fmt.Sprintf(pageScript, "window.incentruPost"))
	hwnd := uintptr(view.Window())
	if g.X != 0 || g.Y != 0 {
		// Only where a screen still is.
		if m, _, _ := procMonitorFromPt.Call(uintptr(uint32(int32(g.X)))|uintptr(uint32(int32(g.Y)))<<32, monitorNull); m != 0 {
			procSetWindowPos.Call(hwnd, 0, uintptr(g.X), uintptr(g.Y), uintptr(g.Width), uintptr(g.Height), swpNoZOrder)
		}
	}
	edge = e
	edgeProc = syscall.NewCallback(wndProc)
	oldProc, _, _ = procSetWindowLong.Call(hwnd, gwlpWndProc, edgeProc)
	e.view, e.hwnd = view, hwnd
	created <- true
	view.Run()
}

// wndProc hides the window when it is closed, keeping its size and place for the next start.
func wndProc(hwnd, msg, wp, lp uintptr) uintptr {
	if msg == wmClose {
		var r rect
		if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok != 0 && edge != nil {
			go saveGeometry(edge.a.stateDir, geometry{Width: int(r.right - r.left), Height: int(r.bottom - r.top), X: int(r.left), Y: int(r.top)})
		}
		procShowWindow.Call(hwnd, swHide)
		return 0
	}
	ret, _, _ := procCallWindowProc.Call(oldProc, hwnd, msg, wp, lp)
	return ret
}

func (e *edgeWindow) eval(js string) {
	e.mu.Lock()
	view := e.view
	e.mu.Unlock()
	if view != nil {
		view.Dispatch(func() { view.Eval(js) })
	}
}

func (e *edgeWindow) quit() {
	e.mu.Lock()
	view := e.view
	e.mu.Unlock()
	if view != nil {
		view.Dispatch(view.Terminate)
	}
}
