// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !windows && (!darwin || (desktop && cgo))

package main

import (
	"errors"
	"log"
	"net"
	"os"
	"path/filepath"
	"syscall"
)

// instance is this app holding tray.lock, the one app for this user.
type instance struct {
	lock *os.File
	ln   net.Listener
	dir  string
}

func acquire(stateDir string) (*instance, error) {
	f, err := os.OpenFile(filepath.Join(stateDir, "tray.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errRunning
		}
		return nil, err
	}
	return &instance{lock: f, dir: stateDir}, nil
}

func (i *instance) serve(do func(request)) {
	ln, err := listen(i.dir, do)
	if err != nil {
		log.Printf("other starts of the app cannot reach this one: %v", err)
		return
	}
	i.ln = ln
}

func (i *instance) release() {
	if i.ln != nil {
		i.ln.Close()
		_ = os.Remove(socketPath(i.dir))
	}
	i.lock.Close()
}

func send(stateDir string, r request) error { return sendSocket(stateDir, r) }

// processRuns says the process pid still runs.
func processRuns(pid int) bool {
	p, err := os.FindProcess(pid)
	return err == nil && p.Signal(syscall.Signal(0)) == nil
}
