// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package applink reads and writes incentru:// links, which open a screen of the incentru app
// from a notification, an AI tool's answer or an email. A link only ever moves the app to a
// screen; the one link that does something, approving a change from a notification button,
// carries a single-use code that only the running app hands out.
package applink

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

// Scheme is the URL scheme the app is registered for.
const Scheme = "incentru"

// maxLen is the longest link accepted.
const maxLen = 512

// Screens are the app's screens a link may open, as the Client's pages name them.
var Screens = map[string]bool{
	"home": true, "copy": true, "find": true, "tasks": true, "systems": true, "approvals": true, "connections": true, "connect": true, "sessions": true,
	"activity": true, "settings": true, "privacy": true, "health": true, "data": true,
	"ai-tools": true, "cloud": true, "start": true, "server": true, "task": true,
}

var (
	argRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_:-]{0,63}$`)
	// serverRE is a paired server's id in the app (pairing.ServerID).
	serverRE = regexp.MustCompile(`^[a-z2-7]{16}$`)
	idRE     = regexp.MustCompile(`^[a-z2-7]{8}$`)
	nonceRE  = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)
)

// onServer is the host of a link to a page of a paired server.
const onServer = "on"

// ErrRefused is returned for anything that is not an incentru link this package accepts.
var ErrRefused = errors.New("this is not an incentru link")

// Link is an accepted link: a screen with its arguments, or the approval of one change.
type Link struct {
	Screen string   // "" opens the app where it is
	Args   []string // under the screen, such as the change id under approvals
	// Server is the id of the paired server whose screen it is; "" is this computer's own.
	Server string
	// Approve is the change a notification button approves, with Nonce, the code the running
	// app handed out for it.
	Approve, Nonce string
}

// Parse accepts incentru://open, incentru://<screen>[/<arg>...],
// incentru://on/<server id>/<screen>[/<arg>...] and incentru://approve/<id>?n=<code>, and refuses
// anything else.
func Parse(raw string) (Link, error) {
	if len(raw) > maxLen || strings.ContainsAny(raw, "\\%\x00\r\n\t ") {
		return Link{}, ErrRefused
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != Scheme || u.Opaque != "" || u.User != nil || u.Port() != "" || u.Fragment != "" {
		return Link{}, ErrRefused
	}
	host := u.Hostname()
	var parts []string
	if p := strings.TrimSuffix(u.Path, "/"); p != "" {
		parts = strings.Split(strings.TrimPrefix(p, "/"), "/")
	}
	switch {
	case host == "approve":
		q, err := url.ParseQuery(u.RawQuery)
		if err != nil || len(q) != 1 || len(q["n"]) != 1 || len(parts) != 1 || !idRE.MatchString(parts[0]) || !nonceRE.MatchString(q.Get("n")) {
			return Link{}, ErrRefused
		}
		return Link{Approve: parts[0], Nonce: q.Get("n")}, nil
	case u.RawQuery != "" || u.ForceQuery:
		return Link{}, ErrRefused
	case host == "open" && len(parts) == 0:
		return Link{}, nil
	}
	server := ""
	if host == onServer {
		if len(parts) < 2 || !serverRE.MatchString(parts[0]) {
			return Link{}, ErrRefused
		}
		server, host, parts = parts[0], parts[1], parts[2:]
	}
	if !Screens[host] || len(parts) > 3 {
		return Link{}, ErrRefused
	}
	for _, a := range parts {
		if !argRE.MatchString(a) {
			return Link{}, ErrRefused
		}
	}
	return Link{Screen: host, Args: parts, Server: server}, nil
}

// Route is the Client page the link opens, such as approvals/abcd2345 or, on a paired server,
// on/<server id>/approvals/abcd2345; "" for the app as it is.
func (l Link) Route() string {
	if l.Approve != "" {
		return "approvals/" + l.Approve
	}
	page := strings.Join(append([]string{l.Screen}, l.Args...), "/")
	if l.Server != "" {
		return onServer + "/" + l.Server + "/" + page
	}
	return page
}

// ParseRoute accepts a Client page as a link would name it, such as approvals/abcd2345.
func ParseRoute(route string) (Link, error) {
	if route == "" {
		return Link{}, nil
	}
	return Parse(Scheme + "://" + route)
}

// ForRoute is the link that opens a Client page, or incentru://open for "" or a page no link
// can name.
func ForRoute(route string) string {
	l, err := ParseRoute(route)
	if err != nil || l.Screen == "" {
		return Scheme + "://open"
	}
	return Scheme + "://" + l.Route()
}

// ForServer is the link that opens page route of the paired server with that id, in an app paired
// with it. It opens the app where it is when no link can name the page.
func ForServer(id, route string) string { return ForRoute(onServer + "/" + id + "/" + route) }

// ForApproval is the link a notification's Approve button opens for change id with code nonce.
func ForApproval(id, nonce string) string {
	return Scheme + "://approve/" + id + "?n=" + nonce
}
