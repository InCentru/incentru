// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !darwin || (desktop && cgo)

package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/InCentru/incentru/internal/applink"
)

// errRunning says another start of the app runs for this user already.
var errRunning = errors.New("incentru runs already")

// request is what a second start of the app asks the running one, as one JSON line over
// tray.sock: open the window at a page, open a link, only make sure the Client runs, make
// what the person copied safe or put the names back in it, make way for the new build of the app
// in its place, or quit.
type request struct {
	Cmd   string `json:"cmd"` // open, link, start, copy, renew or quit
	Route string `json:"route,omitempty"`
	URL   string `json:"url,omitempty"`
	What  string `json:"what,omitempty"` // copySafe or copyBack
}

// maxRequest is the longest request line read.
const maxRequest = 4 << 10

// valid says r is a request the app carries out; links and pages are checked again here, as
// anything on this computer that runs as this user could have sent them.
func (r request) valid() bool {
	if r.Cmd == "copy" {
		return r.Route == "" && r.URL == "" && (r.What == copySafe || r.What == copyBack)
	}
	if r.What != "" {
		return false
	}
	switch r.Cmd {
	case "start", "renew", "quit":
		return r.Route == "" && r.URL == ""
	case "open":
		_, err := applink.ParseRoute(r.Route)
		return r.URL == "" && err == nil
	case "link":
		_, err := applink.Parse(r.URL)
		return r.Route == "" && err == nil
	}
	return false
}

func socketPath(stateDir string) string { return filepath.Join(stateDir, "tray.sock") }

// listen serves requests on tray.sock, which only this user can reach, and calls do for each
// valid one.
func listen(stateDir string, do func(request)) (net.Listener, error) {
	path := socketPath(stateDir)
	_ = os.Remove(path) // left by an app that stopped without cleaning up; the lock is ours
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	_ = os.Chmod(path, 0o600)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(5 * time.Second))
				line, err := bufio.NewReaderSize(c, maxRequest).ReadSlice('\n')
				if err != nil {
					return
				}
				var r request
				if json.Unmarshal(line, &r) != nil || !r.valid() {
					return
				}
				_, _ = c.Write([]byte("ok\n"))
				do(r)
			}()
		}
	}()
	return ln, nil
}

// sendSocket hands r to the running app over tray.sock.
func sendSocket(stateDir string, r request) error {
	c, err := net.DialTimeout("unix", socketPath(stateDir), 3*time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	raw, _ := json.Marshal(r)
	if _, err := c.Write(append(raw, '\n')); err != nil {
		return err
	}
	ok, err := bufio.NewReader(c).ReadString('\n')
	if err != nil || ok != "ok\n" {
		return errors.New("the running app refused the request")
	}
	return nil
}
