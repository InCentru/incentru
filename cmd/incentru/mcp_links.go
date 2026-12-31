// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"slices"

	"github.com/InCentru/incentru/internal/applink"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/pairing"
	"github.com/InCentru/incentru/internal/rules"
)

// appLinks makes the links an AI session gives the user. On a person's own computer they open the
// Client there. On the directory of a server they open the app paired with it, on the person's
// computer, where an address of the server's own would lead nowhere.
type appLinks struct {
	dir string
	// person is who the session over the network belongs to, on a server in an organisation.
	person string
	// app is the paired app that signed the AI tool in, on a server on its own.
	app    string
	remote bool
	// startClient starts this computer's Client if it is not running.
	startClient func()
}

// server is the server that runs on the directory.
func (l appLinks) server() (pairing.ServerInfo, bool) {
	info, ok := pairing.ReadServer(l.dir)
	if !ok {
		return pairing.ServerInfo{}, false
	}
	if l.person != "" {
		set := rules.NewSource(l.dir).Current()
		info.Apps = slices.DeleteFunc(info.Apps, func(a pairing.App) bool { return set.App(a.Fingerprint) != l.person })
	}
	if l.app != "" {
		info.Apps = slices.DeleteFunc(info.Apps, func(a pairing.App) bool { return a.Fingerprint != l.app })
	}
	return info, true
}

// to is the link to the page route, such as approvals/abcd2345.
func (l appLinks) to(route string) string {
	if info, ok := l.server(); ok {
		if l.person != "" && len(info.Apps) == 0 {
			return "Connect your InCentru app to this server"
		}
		return applink.ForServer(info.ID, route)
	}
	if l.remote {
		return "Connect your InCentru app to this server"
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
		if l.person != "" {
			return " (ask the administrator to pair your app and name you in the rules)"
		}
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
		where += ", then Waiting for you"
	case "sessions":
		where += ", then Activity"
	}
	return where + ")"
}
