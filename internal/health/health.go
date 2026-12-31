// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package health turns what incentru knows about itself into a short status in plain words:
// whether it runs, which AI tools reach it, whether each system answers and whether an update
// is waiting. Problems it can solve itself carry a Fix the Client shows as a button.
package health

import (
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/advice"
	"github.com/InCentru/incentru/internal/i18n"
)

// ClockLimit is how far the computer's clock may be off before Health calls it a problem.
const ClockLimit = 5 * time.Minute

// Fix actions the Client carries out for POST /api/health/fix.
const (
	ActionSetUpAI      = "set-up-ai"
	ActionUpdateAITool = "update-ai-tool"
	ActionTestSystem   = "test-system"
	ActionResume       = "resume"
	ActionRetryPhone   = "retry-phone"
	ActionClock        = "clock-settings"
	ActionUpdate       = "install-update"
)

// Entry states of an AI tool's incentru settings.
const (
	EntryNone       = "none"
	EntryCurrent    = "current"
	EntryStale      = "stale"
	EntryUnreadable = "unreadable"
)

// State is what Evaluate reads.
type State struct {
	// Address is the check of the server's address for AI tools, or nil when it has none.
	Address *Item
	Version string
	// NodeRunning says incentru's service answers AI tools.
	NodeRunning bool
	Paused      bool
	// Port is the port the Client opened on when another program held the usual one, or 0.
	Port, UsualPort int
	// PhoneProblem says a phone access address is saved but the Client couldn't listen on it.
	PhoneProblem bool
	// Clock is the computer's clock minus the real time, when ClockKnown.
	Clock      time.Duration
	ClockKnown bool
	Tools      []Tool
	Systems    []System
	Withdrawn  []Withdrawn
	Update     Update
	Checked    time.Time
	// Lang is the language the texts are written in; English when empty.
	Lang string
}

// Tool is one AI tool incentru knows how to set up.
type Tool struct {
	ID, Name string
	// Found says the tool looks installed on this computer.
	Found bool
	// Writable says incentru writes the tool's settings itself; otherwise the tool adds
	// incentru with its own command.
	Writable bool
	// Entry is one of the Entry states.
	Entry string
	// Used says the tool has made requests through incentru.
	Used bool
}

// System is one connection.
type System struct {
	Name string
	// Tested says a check ran; Works and Problem are its outcome, Problem one of
	// contract.ProblemKinds.
	Tested  bool
	Works   bool
	Problem string
	// Watched says a routine that tells when a website is down speaks for it: it told that the
	// website is down, or saw it answer after the check ran.
	Watched bool
}

// Withdrawn is an integration in use here whose version was withdrawn.
type Withdrawn struct {
	Name, Version string
	// Reason is why, as its publisher wrote it.
	Reason string
}

// Update is what incentru knows about newer releases.
type Update struct {
	// Managed says the organisation incentru is enrolled in installs updates.
	Managed bool
	// Off says the owner turned the automatic check off.
	Off    bool
	Known  bool
	Newer  bool
	Latest string
	// CanApply says incentru can replace itself with the newer release.
	CanApply bool
}

// ReportURL is where a person reports a problem with incentru.
const ReportURL = "https://github.com/InCentru/incentru/issues/new"

// View is Health as the Client shows it.
type View struct {
	Checked time.Time `json:"checked"`
	// Report is where to report a problem, with the diagnostics file attached.
	Report string `json:"report"`
	// Message says in one sentence what a fix did, after one.
	Message string `json:"message,omitempty"`
	// Areas are always client, ai, systems and update, in that order.
	Areas []Area `json:"areas"`
}

// Area is one row of the status card.
type Area struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	OK      bool   `json:"ok"`
	Summary string `json:"summary"`
	Items   []Item `json:"items"`
}

// Item is a problem or a note under an area, most important first.
type Item struct {
	ID      string `json:"id"`
	Subject string `json:"subject,omitempty"`
	// Problem is false for a note: something to know, with nothing wrong.
	Problem bool   `json:"problem"`
	Text    string `json:"text"`
	Fix     *Fix   `json:"fix,omitempty"`
	More    *Fix   `json:"more,omitempty"`
	// Watched says a routine tells of this problem, so the app and the tray leave the item out.
	Watched bool `json:"watched,omitempty"`
}

// Fix is a button: an action the Client carries out, or a link to a Client screen.
type Fix struct {
	Label  string `json:"label"`
	Action string `json:"action,omitempty"`
	Link   string `json:"link,omitempty"`
}

// Problems counts the items that are problems.
func (v View) Problems() int {
	n := 0
	for _, a := range v.Areas {
		for _, it := range a.Items {
			if it.Problem {
				n++
			}
		}
	}
	return n
}

// Evaluate turns the state into the four areas.
func Evaluate(s State) View {
	return View{Checked: s.Checked, Report: ReportURL, Areas: []Area{client(s), ai(s), systems(s), update(s)}}
}

func area(id, title, summary string, items []Item) Area {
	ok := true
	for _, it := range items {
		ok = ok && !it.Problem
	}
	if items == nil {
		items = []Item{}
	}
	return Area{ID: id, Title: title, OK: ok, Summary: summary, Items: items}
}

func client(s State) Area {
	l := s.Lang
	summary := i18n.T(l, "Running.")
	if s.Version != "" {
		summary = i18n.T(l, "Running, version %s.", s.Version)
	}
	var items []Item
	if s.Paused {
		items = append(items, Item{ID: "paused", Problem: true,
			Text: i18n.T(l, "AI access is paused, so your AI tools can't reach your systems."),
			Fix:  &Fix{Label: i18n.T(l, "Turn AI access back on"), Action: ActionResume}})
	}
	if s.ClockKnown && (s.Clock > ClockLimit || s.Clock < -ClockLimit) {
		off := s.Clock
		text := i18n.T(l, "This computer's clock is %s fast. Sign-ins and secure connections fail when the clock is wrong.", duration(l, off))
		if off < 0 {
			text = i18n.T(l, "This computer's clock is %s slow. Sign-ins and secure connections fail when the clock is wrong.", duration(l, -off))
		}
		items = append(items, Item{ID: "clock", Problem: true, Text: text,
			Fix: &Fix{Label: i18n.T(l, "Open clock settings"), Action: ActionClock}})
	}
	if s.PhoneProblem {
		items = append(items, Item{ID: "phone", Problem: true,
			Text: i18n.T(l, "Phone access is off: another program on this computer is using the address it needs."),
			Fix:  &Fix{Label: i18n.T(l, "Try again"), Action: ActionRetryPhone}})
	}
	if s.Port != 0 {
		items = append(items, Item{ID: "port",
			Text: i18n.T(l, "Another program uses incentru's usual port (%d), so incentru opened on port %d. Everything still works.", s.UsualPort, s.Port)})
	}
	return area("client", "incentru", summary, items)
}

func ai(s State) Area {
	if s.Address != nil {
		// AI tools reach a server over the network, so none has to be set up on it.
		return area("ai", i18n.T(s.Lang, "AI tools"), s.Address.Subject, []Item{*s.Address})
	}
	l := s.Lang
	var items []Item
	var connected, used []string
	var found []Tool
	for _, t := range s.Tools {
		switch t.Entry {
		case EntryCurrent:
			connected = append(connected, t.Name)
			if t.Used {
				used = append(used, t.Name)
			}
		case EntryStale:
			it := Item{ID: "ai-stale", Subject: t.ID, Problem: true,
				Text: i18n.T(l, "%s's settings point to another copy of incentru, so it can't reach your systems.", t.Name)}
			if t.Writable {
				it.Fix = &Fix{Label: i18n.T(l, "Fix it"), Action: ActionUpdateAITool}
			} else {
				it.Fix = &Fix{Label: i18n.T(l, "Set up again"), Link: "#ai-tools"}
			}
			items = append(items, it)
		case EntryUnreadable:
			items = append(items, Item{ID: "ai-unreadable", Subject: t.ID, Problem: true,
				Text: i18n.T(l, "incentru can't read %[1]s's settings file, so it can't tell whether %[1]s is connected.", t.Name),
				Fix:  &Fix{Label: i18n.T(l, "See how to set it up"), Link: "#ai-tools"}})
		default:
			if t.Found && t.Writable {
				found = append(found, t)
			}
		}
	}
	summary := i18n.T(l, "No AI tool is connected yet.")
	isConnected := func() string {
		return i18n.N(l, len(connected), "%s is connected.", "%s are connected.", list(l, connected))
	}
	switch {
	case len(connected) > 0 && len(used) > 0:
		summary = isConnected() + " " + i18n.N(l, len(used), "%s has used incentru.", "%s have used incentru.", list(l, used))
	case len(connected) > 0:
		summary = isConnected()
	case len(items) > 0:
		summary = i18n.T(l, "No AI tool can reach incentru right now.")
	}
	if len(connected) == 0 && len(items) == 0 {
		if len(found) == 0 {
			items = append(items, Item{ID: "ai-none", Problem: true,
				Text: i18n.T(l, "Your AI tool is not connected to incentru yet."),
				Fix:  &Fix{Label: i18n.T(l, "Choose your AI tool"), Link: "#ai-tools"}})
		}
		for _, t := range found {
			items = append(items, Item{ID: "ai-none", Subject: t.ID, Problem: true,
				Text: i18n.T(l, "%s is on this computer but not connected to incentru yet.", t.Name),
				Fix:  &Fix{Label: i18n.T(l, "Connect %s", t.Name), Action: ActionSetUpAI}})
		}
	}
	return area("ai", i18n.T(l, "AI tools"), summary, items)
}

func systems(s State) Area {
	l := s.Lang
	title := i18n.T(l, "Your systems")
	if len(s.Systems) == 0 {
		return area("systems", title, i18n.T(l, "No system is connected yet."), []Item{{ID: "system-none", Problem: true,
			Text: i18n.T(l, "Connect a system so your AI tools have something to work with."),
			Fix:  &Fix{Label: i18n.T(l, "Connect a system"), Link: "#connect"}}})
	}
	var items, notes []Item
	works := 0
	for _, c := range s.Systems {
		link := advice.ConnectionLink(c.Name)
		switch {
		case !c.Tested:
			notes = append(notes, Item{ID: "system-unchecked", Subject: c.Name, Text: i18n.T(l, "%s: not checked yet.", c.Name)})
		case c.Works:
			works++
		case c.Problem == "address_unknown" || c.Problem == "refused" || c.Problem == "timeout" || c.Problem == "unreachable":
			items = append(items, Item{ID: "system-unreachable", Subject: c.Name, Problem: true, Watched: c.Watched,
				Text: i18n.T(l, "incentru can't reach %s. Check that it's switched on and that this computer is on the right network.", c.Name),
				Fix:  &Fix{Label: i18n.T(l, "Try again"), Action: ActionTestSystem},
				More: &Fix{Label: i18n.T(l, "Change the address"), Link: link}})
		case c.Problem == "denied" || c.Problem == "not_allowed":
			items = append(items, Item{ID: "system-signin", Subject: c.Name, Problem: true,
				Text: i18n.T(l, "%s doesn't accept incentru's sign-in. Sign in again and everything that waited carries on.", c.Name),
				Fix:  &Fix{Label: i18n.T(l, "Sign in to %s", c.Name), Link: link}})
		case c.Problem == "certificate":
			items = append(items, Item{ID: "system-certificate", Subject: c.Name, Problem: true,
				Text: i18n.T(l, "%s's security certificate isn't trusted by this computer, so incentru won't connect to it.", c.Name),
				Fix:  &Fix{Label: i18n.T(l, "Open the connection"), Link: link}})
		default:
			items = append(items, Item{ID: "system-other", Subject: c.Name, Problem: true,
				Text: i18n.T(l, "%s didn't answer as expected.", c.Name),
				Fix:  &Fix{Label: i18n.T(l, "Try again"), Action: ActionTestSystem},
				More: &Fix{Label: i18n.T(l, "See what happened"), Link: link}})
		}
	}
	total := len(s.Systems)
	var summary string
	switch {
	case works == total && total == 1:
		summary = i18n.T(l, "%s answers.", s.Systems[0].Name)
	case works == total:
		summary = i18n.T(l, "All %d systems answer.", total)
	case len(items) == 0:
		summary = i18n.N(l, total, "%d of %d system answers so far.", "%d of %d systems answer so far.", works, total)
	default:
		summary = i18n.N(l, len(items), "%d of %d systems has a problem.", "%d of %d systems have a problem.", len(items), total)
	}
	for _, w := range s.Withdrawn {
		items = append(items, Item{ID: "integration-withdrawn", Subject: w.Name, Problem: true,
			Text: i18n.T(l, "%s %s was withdrawn: %s", w.Name, w.Version, w.Reason),
			Fix:  &Fix{Label: i18n.T(l, "Open Systems"), Link: "#systems"}})
	}
	return area("systems", title, summary, append(items, notes...))
}

func update(s State) Area {
	l := s.Lang
	title := i18n.T(l, "Updates")
	u := s.Update
	switch {
	case u.Managed:
		return area("update", title, i18n.T(l, "Your organisation installs updates."), nil)
	case u.Off:
		return area("update", title, i18n.T(l, "The automatic check is off. To look for a newer version, open Updates in Settings."), nil)
	case !u.Known:
		return area("update", title, i18n.T(l, "Couldn't check for updates. incentru tries again later."), nil)
	case !u.Newer:
		return area("update", title, i18n.T(l, "You have the latest version."), nil)
	}
	it := Item{ID: "update", Subject: u.Latest, Text: i18n.T(l, "Version %s is ready to install.", u.Latest)}
	if u.CanApply {
		it.Fix = &Fix{Label: i18n.T(l, "Update now"), Action: ActionUpdate}
	} else {
		it.Fix = &Fix{Label: i18n.T(l, "How to update"), Link: "#settings/update"}
	}
	return area("update", title, i18n.T(l, "A newer version is out."), []Item{it})
}

func duration(l string, d time.Duration) string {
	if d >= 2*time.Hour {
		h := int(d.Round(time.Hour) / time.Hour)
		return i18n.N(l, h, "%d hour", "%d hours", h)
	}
	m := int(d.Round(time.Minute) / time.Minute)
	return i18n.N(l, m, "%d minute", "%d minutes", m)
}

// list joins names as "A", "A and B" or "A, B and C".
func list(l string, names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return i18n.T(l, "%s and %s", strings.Join(names[:len(names)-1], ", "), names[len(names)-1])
}
