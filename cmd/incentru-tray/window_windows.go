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
	"golang.org/x/sys/windows"

	"github.com/InCentru/incentru/internal/client"
)

// The window on Windows is WebView2 in a window of its own thread, beside the taskbar icon's
// thread, which is the main one.

var (
	user32            = windows.NewLazySystemDLL("user32.dll")
	procRegisterClass = user32.NewProc("RegisterClassExW")
	procDestroyWindow = user32.NewProc("DestroyWindow")
	procDefWindowProc = user32.NewProc("DefWindowProcW")
	procLoadImage     = user32.NewProc("LoadImageW")
	procTranslate     = user32.NewProc("TranslateMessage")
	procPostQuit      = user32.NewProc("PostQuitMessage")
	procSetFocus      = user32.NewProc("SetFocus")
	procShowWindow    = user32.NewProc("ShowWindow")
	procSetForeground = user32.NewProc("SetForegroundWindow")
	procGetWindowRect = user32.NewProc("GetWindowRect")
	procGetClientRect = user32.NewProc("GetClientRect")
	procMonitorFromPt = user32.NewProc("MonitorFromPoint")
	procIsIconic      = user32.NewProc("IsIconic")
	procSystemMetrics = user32.NewProc("GetSystemMetrics")
)

const (
	wmDestroy       = 0x0002
	wmMove          = 0x0003
	wmSize          = 0x0005
	wmActivate      = 0x0006
	wmClose         = 0x0010
	wmNCLButtonDown = 0x00A1
	wmMoving        = 0x0216
	wmTasks         = 0x8000 // WM_APP: tasks wait for the window's thread
	swHide          = 0
	swShow          = 5
	swRestore       = 9
	overlapped      = 0x00CF0000 // WS_OVERLAPPEDWINDOW
	imageIcon       = 1
	sharedIcon      = 0x8040 // LR_SHARED | LR_DEFAULTSIZE
	monitorNull     = 0
)

func canShowWindow() bool { return true }

func (a *app) main(first request) {
	a.win = &edgeWindow{a: a}
	if d := startDesk(); d != nil {
		a.clip, a.binder = d, d
	}
	systray.Run(func() { a.ready(first) }, nil)
}

// runAlone runs show, which shows a window or ends the process, with no icon in the taskbar.
func (a *app) runAlone(show func()) {
	a.win = &edgeWindow{a: a, told: true} // what is missing is said another way
	show()
	select {}
}

type edgeWindow struct {
	a *app

	mu     sync.Mutex
	view   *webView // set once the window is there
	hwnd   uintptr
	failed bool // WebView2 is on this computer but did not start
	told   bool // the owner knows that WebView2 is missing

	tasksMu sync.Mutex
	tasks   []func() // for the window's thread
}

type rect struct{ left, top, right, bottom int32 }

// windowClass is WNDCLASSEXW.
type windowClass struct {
	size, style          uint32
	proc                 uintptr
	classExtra, winExtra int32
	instance             windows.Handle
	icon, cursor, brush  uintptr
	menuName, className  *uint16
	smallIcon            uintptr
}

// edge is the window wndProc works for; there is only one.
var edge *edgeWindow

func (e *edgeWindow) show(link, origin string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.view == nil && !e.open() {
		return false
	}
	view, hwnd := e.view, e.hwnd
	e.dispatch(func() {
		if link != "" {
			view.navigate(link)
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

// open makes the window. It is false where the browser has to do, and says why once when the
// owner can change that by installing WebView2, which the next open then finds.
func (e *edgeWindow) open() bool {
	if e.failed {
		return false
	}
	if !hasWebView2() {
		if !e.told {
			e.told = true
			log.Printf("the window cannot open: WebView2 is missing")
			go e.a.notify(client.Notice{ID: "webview2", Title: "incentru", Body: e.a.text("no_webview2")})
		}
		return false
	}
	created := make(chan error)
	go e.run(created)
	if err := <-created; err != nil {
		log.Printf("the window cannot open: %v", err)
		e.failed = true
		return false
	}
	return true
}

// run makes the window on a thread of its own and runs its messages until the app quits. It
// runs once. The thread ends with it, as it is never unlocked.
func (e *edgeWindow) run(created chan<- error) {
	runtime.LockOSThread()
	// S_FALSE says the thread had COM already.
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil && err != syscall.Errno(windows.S_FALSE) {
		created <- fmt.Errorf("starting COM: %w", err)
		return
	}
	edge = e
	hwnd, err := createWindow(loadGeometry(e.a.stateDir))
	if err != nil {
		created <- err
		return
	}
	dir := webviewDir(e.a.stateDir)
	_ = os.MkdirAll(dir, 0o700)
	view, err := newWebView(hwnd, dir, fmt.Sprintf(pageScript, "window.chrome.webview.postMessage"),
		func(msg string) { go e.a.fromPage(msg) })
	if err != nil {
		procDestroyWindow.Call(hwnd)
		created <- err
		return
	}
	e.view, e.hwnd = view, hwnd // show holds the lock until created answers
	created <- nil
	view.focus()
	for nextMessage() {
	}
}

// createWindow shows an empty window of size and place g, in the middle of the screen when g
// has no place or that screen is gone.
func createWindow(g geometry) (uintptr, error) {
	// The window fits the screen, with room to spare for the taskbar.
	sw, _, _ := procSystemMetrics.Call(0)
	sh, _, _ := procSystemMetrics.Call(1)
	if w := int(sw); w > 0 && g.Width > w*9/10 {
		g.Width = w * 9 / 10
	}
	if h := int(sh); h > 0 && g.Height > h*8/10 {
		g.Height = h * 8 / 10
	}
	onScreen := false
	if g.X != 0 || g.Y != 0 {
		m, _, _ := procMonitorFromPt.Call(uintptr(uint32(int32(g.X)))|uintptr(uint32(int32(g.Y)))<<32, monitorNull)
		onScreen = m != 0
	}
	if !onScreen {
		g.X, g.Y = (int(sw)-g.Width)/2, (int(sh)-g.Height)/2
	}

	var instance windows.Handle
	if err := windows.GetModuleHandleEx(0, nil, &instance); err != nil {
		return 0, err
	}
	name, title := windows.StringToUTF16Ptr("incentru-window"), windows.StringToUTF16Ptr("incentru")
	// APP is the name winres.json gives the app's icon.
	icon, _, _ := procLoadImage.Call(uintptr(instance), uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("APP"))), imageIcon, 0, 0, sharedIcon)
	class := &windowClass{proc: windows.NewCallback(wndProc), instance: instance, icon: icon, smallIcon: icon, className: name}
	class.size = uint32(unsafe.Sizeof(*class))
	if r, _, err := procRegisterClass.Call(uintptr(unsafe.Pointer(class))); r == 0 {
		return 0, fmt.Errorf("the window's class: %w", err)
	}
	hwnd, _, err := procCreateWindowEx.Call(0, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(title)), overlapped,
		uintptr(g.X), uintptr(g.Y), uintptr(g.Width), uintptr(g.Height), 0, 0, uintptr(instance), 0)
	if hwnd == 0 {
		return 0, fmt.Errorf("the window: %w", err)
	}
	procShowWindow.Call(hwnd, swShow)
	return hwnd, nil
}

// nextMessage waits for the thread's next message and handles it. It is false once the thread
// is to end.
func nextMessage() bool {
	m := new(winMessage)
	if r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(m)), 0, 0, 0); int32(r) <= 0 {
		return false
	}
	procTranslate.Call(uintptr(unsafe.Pointer(m)))
	procDispatchMessage.Call(uintptr(unsafe.Pointer(m)))
	return true
}

// wndProc handles the window's messages. Closing the window hides it, keeping its size and
// place for the next start.
func wndProc(hwnd, msg, wp, lp uintptr) uintptr {
	view := edge.view // nil until the window is there
	switch msg {
	case wmTasks:
		edge.runTasks()
		return 0
	case wmClose:
		var r rect
		if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok != 0 {
			go saveGeometry(edge.a.stateDir, geometry{Width: int(r.right - r.left), Height: int(r.bottom - r.top), X: int(r.left), Y: int(r.top)})
		}
		procShowWindow.Call(hwnd, swHide)
		go edge.a.windowClosed()
		return 0
	case wmDestroy:
		procPostQuit.Call(0)
		return 0
	case wmNCLButtonDown:
		procSetFocus.Call(hwnd) // which closes a list the page has open
	}
	if view != nil {
		switch msg {
		case wmSize:
			view.resize()
			return 0
		case wmMove, wmMoving:
			view.moved()
		case wmActivate:
			if wp&0xffff != 0 {
				view.focus()
				return 0
			}
		}
	}
	ret, _, _ := procDefWindowProc.Call(hwnd, msg, wp, lp)
	return ret
}

// dispatch runs f on the window's thread.
func (e *edgeWindow) dispatch(f func()) {
	e.tasksMu.Lock()
	e.tasks = append(e.tasks, f)
	e.tasksMu.Unlock()
	procPostMessage.Call(e.hwnd, wmTasks, 0, 0)
}

func (e *edgeWindow) runTasks() {
	e.tasksMu.Lock()
	tasks := e.tasks
	e.tasks = nil
	e.tasksMu.Unlock()
	for _, f := range tasks {
		f()
	}
}

func (e *edgeWindow) eval(js string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if view := e.view; view != nil {
		e.dispatch(func() { view.eval(js) })
	}
}

func (e *edgeWindow) quit() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if view := e.view; view != nil {
		e.dispatch(func() {
			view.close()
			procPostQuit.Call(0)
		})
	}
}
