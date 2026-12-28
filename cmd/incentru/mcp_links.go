// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"slices"

	"github.com/InCentru/incentru/internal/applink"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/pairing"
)

// appLinks makes the links an AI session gives the user. On a person's own computer they open the
// Client there. On the directory of a server they open the app paired with it, on the person's
// computer, where an address of the server's own would lead nowhere.
type appLinks struct {
	dir string
	// startClient starts this computer's Client if it is not running.
	startClient func()
}

// server is the server that runs on the directory. A node enrolled in an organisation counts as
// none, since no app can pair with it.
func (l appLinks) server() (pairing.ServerInfo, bool) {
	info, ok := pairing.ReadServer(l.dir)
	if !ok || enrolled(l.dir) {
		return pairing.ServerInfo{}, false
	}
	return info, true
}

// to is the link to the page route, such as approvals/abcd2345.
func (l appLinks) to(route string) string {
	if info, ok := l.server(); ok {
		return applink.ForServer(info.ID, route)
	}
	l.startClient()
	return client.AppLink(l.dir, client.ReadPort(l.dir), route)
}

// place is mcp.Config.Place. The paired apps are read each time, since one can be paired while the
// session runs.
func (l appLinks) place(page string) string {
	info, ok := l.server()
	if !ok {
		return ""
	}
	if len(info.Apps) == 0 {
		return fmt.Sprintf(" (no app is paired with this server yet: \"%s\" on it shows how to connect the InCentru app)",
			serverCommand("incentru server pair"))
	}
	full := slices.ContainsFunc(info.Apps, func(a pairing.App) bool { return !a.ApprovesOnly() })
	if page != "approvals" && !full {
		return fmt.Sprintf(" (the apps paired with this server may only approve changes: \"%s\" on it lets one open this)",
			serverCommand("incentru server rights NAME full"))
	}
	where := " (in the InCentru app: switch to the server " + info.Name
	switch page {
	case "approvals":
		where += ", then Activity, Waiting for you"
	case "sessions":
		where += ", then Activity"
	}
	return where + ")"
}
