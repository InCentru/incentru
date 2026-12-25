// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"fmt"
	"log"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/combridge"
	"github.com/wailsapp/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
)

// webView is the WebView2 that fills a window. Every method runs on that window's thread. The
// loader finds the WebView2 Runtime installed on the computer; no part of it is in the app.
type webView struct {
	hwnd uintptr
	env  *comObject
	ctrl *comObject // the web view's place in the window
	page *comObject // the web view itself

	onMessage func(string) // gets each text the page posts
	created   bool         // creating it ended, with err when it failed
	err       error

	// WebView2 calls these for as long as it lives.
	onCtrl *combridge.ComObject[ctrlHandler]
	onPost *combridge.ComObject[postHandler]
}

// comObject is an object of WebView2, whose methods are called by their place in its table.
type comObject struct{ vtbl *[64]uintptr }

// The places of the methods used here, in the order WebView2.idl declares them.
const (
	comAddRef = 1

	envCreateController = 3

	ctrlPutBounds    = 6
	ctrlMoveFocus    = 12
	ctrlParentMoved  = 23
	ctrlClose        = 24
	ctrlCoreWebView2 = 25

	pageSettings   = 3
	pageNavigate   = 5
	pageAddScript  = 27
	pageRunScript  = 29
	pageAddMessage = 34

	settingsDevTools     = 12
	settingsContextMenus = 14

	messageText = 5
)

// call runs the method at slot and gives an error when it fails.
//
//go:uintptrescapes
func (o *comObject) call(slot int, args ...uintptr) error {
	hr, _, _ := syscall.SyscallN(o.vtbl[slot], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	if int32(hr) < 0 {
		return syscall.Errno(uint32(hr))
	}
	return nil
}

// ctrlHandler and postHandler are the two interfaces WebView2 calls the app through.
type (
	ctrlHandler interface {
		combridge.IUnknown
		controllerCreated(code uintptr, ctrl *comObject)
	}
	postHandler interface {
		combridge.IUnknown
		messageReceived(args *comObject)
	}
)

func init() {
	// ICoreWebView2CreateCoreWebView2ControllerCompletedHandler
	combridge.RegisterVTable[combridge.IUnknown, ctrlHandler]("{6c4819f3-c9b7-4260-8127-c9f5bde7f68c}",
		func(this, code uintptr, ctrl *comObject) uintptr {
			combridge.Resolve[ctrlHandler](this).controllerCreated(code, ctrl)
			return 0
		})
	// ICoreWebView2WebMessageReceivedEventHandler
	combridge.RegisterVTable[combridge.IUnknown, postHandler]("{57213f19-00e6-49fa-8e07-898ea01ecbd2}",
		func(this uintptr, _, args *comObject) uintptr {
			combridge.Resolve[postHandler](this).messageReceived(args)
			return 0
		})
}

// hasWebView2 says the WebView2 Runtime is installed on this computer.
func hasWebView2() bool {
	v, err := webviewloader.GetAvailableCoreWebView2BrowserVersionString("")
	if err != nil {
		log.Printf("looking for WebView2: %v", err)
	}
	return v != ""
}

// newWebView fills the window hwnd with a web view that keeps its data in dir and runs script
// in every page before the page's own. It handles the thread's messages until the view is there.
func newWebView(hwnd uintptr, dir, script string, onMessage func(string)) (*webView, error) {
	w := &webView{hwnd: hwnd, onMessage: onMessage}
	w.onCtrl = combridge.New[ctrlHandler](w)
	w.onPost = combridge.New[postHandler](w)
	if err := webviewloader.CreateCoreWebView2EnvironmentWithOptions(w, webviewloader.WithUserDataFolder(dir)); err != nil {
		return nil, err
	}
	for !w.created {
		if !nextMessage() {
			return nil, errors.New("the app is quitting")
		}
	}
	if w.err != nil {
		return nil, w.err
	}
	return w, w.setUp(script)
}

// EnvironmentCompleted gets the environment the loader made and asks it for the web view.
func (w *webView) EnvironmentCompleted(code webviewloader.HRESULT, env *webviewloader.ICoreWebView2Environment) webviewloader.HRESULT {
	if env == nil {
		w.created, w.err = true, fmt.Errorf("starting WebView2: %w", syscall.Errno(uint32(code)))
		return 0
	}
	env.AddRef()
	w.env = (*comObject)(unsafe.Pointer(env))
	if err := w.env.call(envCreateController, w.hwnd, w.onCtrl.Ref()); err != nil {
		w.created, w.err = true, fmt.Errorf("making the web view: %w", err)
	}
	return 0
}

func (w *webView) controllerCreated(code uintptr, ctrl *comObject) {
	w.created = true
	if int32(code) < 0 || ctrl == nil {
		w.err = fmt.Errorf("making the web view: %w", syscall.Errno(uint32(code)))
		return
	}
	// A count, not a result: it is never an error.
	_ = ctrl.call(comAddRef)
	w.ctrl = ctrl
}

func (w *webView) setUp(script string) error {
	if err := w.ctrl.call(ctrlCoreWebView2, uintptr(unsafe.Pointer(&w.page))); err != nil {
		return fmt.Errorf("the web view: %w", err)
	}
	var settings *comObject
	if err := w.page.call(pageSettings, uintptr(unsafe.Pointer(&settings))); err != nil {
		return fmt.Errorf("the web view's settings: %w", err)
	}
	var token int64
	js, err := windows.UTF16PtrFromString(script)
	if err != nil {
		return err
	}
	if err := errors.Join(
		settings.call(settingsDevTools, 0),
		settings.call(settingsContextMenus, 0),
		w.page.call(pageAddMessage, w.onPost.Ref(), uintptr(unsafe.Pointer(&token))),
		w.page.call(pageAddScript, uintptr(unsafe.Pointer(js)), 0),
	); err != nil {
		return fmt.Errorf("setting up the web view: %w", err)
	}
	w.resize()
	return nil
}

func (w *webView) messageReceived(args *comObject) {
	var text *uint16
	// It fails when the page posts something other than text, which the app's script never does.
	if err := args.call(messageText, uintptr(unsafe.Pointer(&text))); err != nil || text == nil {
		return
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(text))
	w.onMessage(windows.UTF16PtrToString(text))
}

func (w *webView) navigate(link string) { w.withText(pageNavigate, link) }

func (w *webView) eval(js string) { w.withText(pageRunScript, js) }

// withText calls the page's method at slot, which takes text and, for a script, no handler.
func (w *webView) withText(slot int, text string) {
	p, err := windows.UTF16PtrFromString(text)
	if err == nil {
		err = w.page.call(slot, uintptr(unsafe.Pointer(p)), 0)
	}
	if err != nil {
		log.Printf("the window's page: %v", err) // not the text: a link signs in
	}
}

// resize fits the web view to its window.
func (w *webView) resize() {
	r := new(rect)
	if ok, _, _ := procGetClientRect.Call(w.hwnd, uintptr(unsafe.Pointer(r))); ok == 0 {
		return
	}
	// The rectangle goes by value: in two registers on arm64, and as a pointer to it on amd64.
	if runtime.GOARCH == "arm64" {
		words := (*[2]uintptr)(unsafe.Pointer(r))
		_ = w.ctrl.call(ctrlPutBounds, words[0], words[1])
		return
	}
	_ = w.ctrl.call(ctrlPutBounds, uintptr(unsafe.Pointer(r)))
}

// focus gives the page the keyboard.
func (w *webView) focus() { _ = w.ctrl.call(ctrlMoveFocus, 0) }

// moved tells the web view its window moved, so what it shows above the page follows.
func (w *webView) moved() { _ = w.ctrl.call(ctrlParentMoved) }

// close ends the web view and its processes.
func (w *webView) close() { _ = w.ctrl.call(ctrlClose) }
