// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"log"
	"net"
	"os"

	"golang.org/x/sys/windows"
)

// The names one app finds another by in this user's session, beside tray.sock: the installer,
// and builds of the tray without tray.sock, open, start or quit the running app with them.
const (
	mutexName = `Local\InCentruTray`
	openName  = `Local\InCentruTrayOpen`  // open the window
	startName = `Local\InCentruTrayStart` // only make sure the Client runs
	quitName  = `Local\InCentruTrayQuit`  // quit
)

// instance is this app holding the mutex, the one app for this user.
type instance struct {
	mutex windows.Handle
	ln    net.Listener
	dir   string
}

func acquire(stateDir string) (*instance, error) {
	m, err := windows.CreateMutex(nil, false, windows.StringToUTF16Ptr(mutexName))
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		windows.CloseHandle(m)
		return nil, errRunning
	}
	if err != nil {
		return nil, err
	}
	return &instance{mutex: m, dir: stateDir}, nil
}

func (i *instance) serve(do func(request)) {
	if ln, err := listen(i.dir, do); err == nil {
		i.ln = ln
	} else {
		log.Printf("other starts of the app reach this one only to open or quit it: %v", err)
	}
	for name, r := range map[string]request{openName: {Cmd: "open"}, startName: {Cmd: "start"}, quitName: {Cmd: "quit"}} {
		listenEvent(name, func() { do(r) })
	}
}

func (i *instance) release() {
	if i.ln != nil {
		i.ln.Close()
		_ = os.Remove(socketPath(i.dir))
	}
	windows.CloseHandle(i.mutex)
}

// send hands r to the running app over tray.sock, or, for an app that has no tray.sock, by the
// event that asks the same.
func send(stateDir string, r request) error {
	err := sendSocket(stateDir, r)
	if err == nil {
		return nil
	}
	switch r.Cmd {
	case "quit":
		return signal(quitName)
	case "start":
		return signal(startName)
	case "copy":
		return err // an app without tray.sock has no way to do it
	default:
		return signal(openName)
	}
}

// listenEvent calls do each time another start of the app sets the event name.
func listenEvent(name string, do func()) {
	ev, err := windows.CreateEvent(nil, 0, 0, windows.StringToUTF16Ptr(name))
	if err != nil {
		log.Printf("the app cannot listen for %s: %v", name, err)
		return
	}
	go func() {
		for {
			if s, err := windows.WaitForSingleObject(ev, windows.INFINITE); err != nil || s != windows.WAIT_OBJECT_0 {
				return
			}
			do()
		}
	}()
}

// signal sets the event name of the running app.
func signal(name string) error {
	ev, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, windows.StringToUTF16Ptr(name))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(ev)
	return windows.SetEvent(ev)
}

// processRuns says the process pid still runs.
func processRuns(pid int) bool {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	s, err := windows.WaitForSingleObject(h, 0)
	return err == nil && s == uint32(windows.WAIT_TIMEOUT)
}
