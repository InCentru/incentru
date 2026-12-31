// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package main

import (
	"context"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"

	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/service"
)

// isAdmin reports whether this process may install and change the machine's service.
func isAdmin() bool { return windows.GetCurrentProcessToken().IsElevated() }

// adminHow says how to run a command as an administrator.
const adminHow = "in a terminal opened as administrator"

// seeAsAdmin says what `server status` shows only to an administrator.
var seeAsAdmin = i18n.T(i18n.English, "Run it in a terminal opened as administrator to see which version the service runs, what waits and when routines run.")

// asAdmin is a command line as an administrator types it.
func asAdmin(command string) string { return command }

func serviceBinary(string) bool            { return true }
func remoteAdmin(command string) string    { return command }
func machineCommand(command string) string { return command }

// runWindowsService runs serve under the Windows service manager when this process was started
// by it, writing its messages to logFile, and reports true; otherwise it reports false.
func runWindowsService(serve func(ctx context.Context, stdout, stderr io.Writer) int, logFile string) (int, bool) {
	if is, err := svc.IsWindowsService(); err != nil || !is {
		return 0, false
	}
	var out io.Writer = io.Discard
	if err := os.MkdirAll(filepath.Dir(logFile), 0o700); err == nil {
		if f, err := os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
			defer f.Close()
			out = f
		}
	}
	h := &windowsHandler{serve: serve, out: out}
	if err := svc.Run(service.WindowsName, h); err != nil {
		return 1, true
	}
	return h.code, true
}

type windowsHandler struct {
	serve func(ctx context.Context, stdout, stderr io.Writer) int
	out   io.Writer
	code  int
}

func (h *windowsHandler) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan int, 1)
	go func() { done <- h.serve(ctx, h.out, h.out) }()
	status <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case h.code = <-done:
			status <- svc.Status{State: svc.StopPending}
			return false, uint32(h.code)
		case r := <-requests:
			switch r.Cmd {
			case svc.Interrogate:
				status <- r.CurrentStatus
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending}
				cancel()
				h.code = <-done
				return false, 0
			}
		}
	}
}
