// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !darwin || (desktop && cgo)

package main

import (
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
)

// The menu has fixed places, filled from what the Client says: a menu cannot be rebuilt
// cleanly on every system, but each place can be shown, hidden and given new text.
const (
	slotHeader  = iota // "incentru", or that the app is starting or stopped
	slotStatus         // how many things need the owner, or that nothing does
	slotAsk            // who asks for the newest change
	slotSummary        // what the newest change does
	slotApprove        // approve the newest change
	slotDetails        // see the newest change
	slotMore1          // other things that need the owner, each opening its page
	slotMore2
	slotMore3
	slotRoutines // when the next routine runs, opening the tasks
	slotSafe     // make what the person copied safe
	slotBack     // put the names back in what the person copied
	slotOpen
	slotPause
	slotQuit
	slotCount
)

// item is what one place of the menu shows.
type item struct {
	text    string
	shown   bool
	enabled bool
	checked bool
	route   string // the page a click opens
	approve string // the change a click approves
}

// english are the menu's texts in English, for label to translate until the Client answers.
var english = map[string]string{
	"open": "Open incentru", "pause": "Pause AI access", "quit": "Quit incentru", "approve": "Approve",
	"details": "See details", "nothing": "Nothing needs you right now.", "starting": "incentru is starting…",
	"stopped": "incentru stopped. Choose Open incentru to try again.", "open_n": "Open",
	"approved": "Approved. Your AI tool can go ahead once.", "paused": "AI access is paused",
	"approved_routine": "Approved. The routine goes ahead now.",
	"safe":             "Make what I copied safe", "back": "Put the names back in what I copied",
	"clip_holding": "incentru is making this safe…",
	"clip_reading": "incentru is reading what you copied…",
	"safe_failed":  "Not made safe. What you copied still has the names.",
	"safe_lost":    "Not made safe. Copy the text again.",
	"back_failed":  "The names were not put back. What you copied is as it was.",
	"clip_changed": "You copied something else meanwhile, so nothing was replaced.",
	"clip_no_text": "What you copied has no text, so nothing was replaced.",
	"clip_unread":  "incentru could not read what you copied.",
	"no_webview2":  "To open incentru in its own window, install Microsoft Edge WebView2 from microsoft.com, then choose Open incentru.",
	"hide":         "Hide incentru", "edit": "Edit", "undo": "Undo", "redo": "Redo", "cut": "Cut", "copy": "Copy",
	"paste": "Paste", "select_all": "Select all", "window": "Window", "close": "Close window",
}

// label is the text key in st, or in the computer's language while the Client has not answered.
func label(st *client.AppState, key string) string {
	if st != nil {
		if v := st.Labels[key]; v != "" {
			return v
		}
	}
	return i18n.T(i18n.System(), english[key])
}

// menuItems is the menu for the Client's last answer st; nil while it has not answered.
// stopped says the Client stopped and the app gave up starting it again; clip says the app can
// reach the clipboard.
func menuItems(st *client.AppState, stopped, clip bool) [slotCount]item {
	var m [slotCount]item
	m[slotHeader] = item{text: "incentru", shown: true}
	m[slotOpen] = item{text: label(st, "open"), shown: true, enabled: true}
	m[slotPause] = item{text: label(st, "pause"), shown: true, enabled: st != nil, checked: st != nil && st.Paused}
	m[slotSafe] = item{text: label(st, "safe"), shown: clip, enabled: st != nil}
	m[slotBack] = item{text: label(st, "back"), shown: clip, enabled: st != nil}
	m[slotQuit] = item{text: label(st, "quit"), shown: true, enabled: true}
	switch {
	case stopped:
		m[slotStatus] = item{text: label(st, "stopped"), shown: true}
		return m
	case st == nil:
		m[slotStatus] = item{text: label(st, "starting"), shown: true}
		return m
	}
	m[slotStatus] = item{text: st.Labels["needs"], shown: true}
	if st.Needs.Count == 0 || m[slotStatus].text == "" {
		m[slotStatus].text = label(st, "nothing")
	}
	if c := st.Needs.Newest; c != nil {
		m[slotAsk] = item{text: c.Ask, shown: true}
		m[slotSummary] = item{text: c.Summary, shown: c.Summary != ""}
		m[slotApprove] = item{text: label(st, "approve"), shown: true, enabled: true, approve: c.ID}
		m[slotDetails] = item{text: label(st, "details"), shown: true, enabled: true, route: "approvals/" + c.ID}
	}
	if r := st.NextRoutine; r != nil {
		m[slotRoutines] = item{text: r.Text, shown: true, enabled: true, route: r.Route}
	}
	for i, more := range st.Needs.More {
		if i == 3 {
			break
		}
		m[slotMore1+i] = item{text: more.Text, shown: true, enabled: true, route: more.Route}
	}
	return m
}
