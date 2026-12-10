// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package health turns what incentru knows about itself into a short status in plain words:
// whether it runs, which AI tools reach it, whether each system answers and whether an update
// is waiting. Problems it can solve itself carry a Fix the Client shows as a button.
package health

import (
	"fmt"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/advice"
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
	Update     Update
	Checked    time.Time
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
}

// Update is what incentru knows about newer releases.
type Update struct {
	// Managed says the organisation incentru is enrolled in installs updates.
	Managed bool
	Known   bool
	Newer   bool
	Latest  string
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
	summary := "Running."
	if s.Version != "" {
		summary = "Running, version " + s.Version + "."
	}
	var items []Item
	if s.Paused {
		items = append(items, Item{ID: "paused", Problem: true,
			Text: "AI access is paused, so your AI tools can't reach your systems.",
			Fix:  &Fix{Label: "Turn AI access back on", Action: ActionResume}})
	}
	if s.ClockKnown && (s.Clock > ClockLimit || s.Clock < -ClockLimit) {
		way, off := "fast", s.Clock
		if off < 0 {
			way, off = "slow", -off
		}
		items = append(items, Item{ID: "clock", Problem: true,
			Text: fmt.Sprintf("This computer's clock is %s %s. Sign-ins and secure connections fail when the clock is wrong.", duration(off), way),
			Fix:  &Fix{Label: "Open clock settings", Action: ActionClock}})
	}
	if s.PhoneProblem {
		items = append(items, Item{ID: "phone", Problem: true,
			Text: "Phone access is off: another program on this computer is using the address it needs.",
			Fix:  &Fix{Label: "Try again", Action: ActionRetryPhone}})
	}
	if s.Port != 0 {
		items = append(items, Item{ID: "port",
			Text: fmt.Sprintf("Another program uses incentru's usual port (%d), so incentru opened on port %d. Everything still works.", s.UsualPort, s.Port)})
	}
	return area("client", "incentru", summary, items)
}

func ai(s State) Area {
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
				Text: t.Name + "'s settings point to an older copy of incentru, so it can't reach your systems."}
			if t.Writable {
				it.Fix = &Fix{Label: "Fix it", Action: ActionUpdateAITool}
			} else {
				it.Fix = &Fix{Label: "Set up again", Link: "#ai-tools"}
			}
			items = append(items, it)
		case EntryUnreadable:
			items = append(items, Item{ID: "ai-unreadable", Subject: t.ID, Problem: true,
				Text: "incentru can't read " + t.Name + "'s settings file, so it can't tell whether " + t.Name + " is connected.",
				Fix:  &Fix{Label: "See how to set it up", Link: "#ai-tools"}})
		default:
			if t.Found && t.Writable {
				found = append(found, t)
			}
		}
	}
	summary := "No AI tool is connected yet."
	switch {
	case len(connected) > 0 && len(used) > 0:
		summary = list(connected) + " " + verb(connected, "is", "are") + " connected. " + list(used) + " " + verb(used, "has", "have") + " used incentru."
	case len(connected) > 0:
		summary = list(connected) + " " + verb(connected, "is", "are") + " connected."
	case len(items) > 0:
		summary = "No AI tool can reach incentru right now."
	}
	if len(connected) == 0 && len(items) == 0 {
		if len(found) == 0 {
			items = append(items, Item{ID: "ai-none", Problem: true,
				Text: "Your AI tool is not connected to incentru yet.",
				Fix:  &Fix{Label: "Choose your AI tool", Link: "#ai-tools"}})
		}
		for _, t := range found {
			items = append(items, Item{ID: "ai-none", Subject: t.ID, Problem: true,
				Text: t.Name + " is on this computer but not connected to incentru yet.",
				Fix:  &Fix{Label: "Connect " + t.Name, Action: ActionSetUpAI}})
		}
	}
	return area("ai", "AI tools", summary, items)
}

func systems(s State) Area {
	if len(s.Systems) == 0 {
		return area("systems", "Your systems", "No system is connected yet.", []Item{{ID: "system-none", Problem: true,
			Text: "Connect a system so your AI tools have something to work with.",
			Fix:  &Fix{Label: "Connect a system", Link: "#connect"}}})
	}
	var items, notes []Item
	works := 0
	for _, c := range s.Systems {
		link := advice.ConnectionLink(c.Name)
		switch {
		case !c.Tested:
			notes = append(notes, Item{ID: "system-unchecked", Subject: c.Name, Text: c.Name + ": not checked yet."})
		case c.Works:
			works++
		case c.Problem == "address_unknown" || c.Problem == "refused" || c.Problem == "timeout" || c.Problem == "unreachable":
			items = append(items, Item{ID: "system-unreachable", Subject: c.Name, Problem: true,
				Text: "incentru can't reach " + c.Name + ". Check that it's switched on and that this computer is on the right network.",
				Fix:  &Fix{Label: "Try again", Action: ActionTestSystem},
				More: &Fix{Label: "Change the address", Link: link}})
		case c.Problem == "denied":
			items = append(items, Item{ID: "system-signin", Subject: c.Name, Problem: true,
				Text: c.Name + " no longer accepts incentru's sign-in. The password or token may have expired or been changed.",
				Fix:  &Fix{Label: "Sign in again", Link: link}})
		case c.Problem == "certificate":
			items = append(items, Item{ID: "system-certificate", Subject: c.Name, Problem: true,
				Text: c.Name + "'s security certificate isn't trusted by this computer, so incentru won't connect to it.",
				Fix:  &Fix{Label: "Open the connection", Link: link}})
		default:
			items = append(items, Item{ID: "system-other", Subject: c.Name, Problem: true,
				Text: c.Name + " didn't answer as expected.",
				Fix:  &Fix{Label: "Try again", Action: ActionTestSystem},
				More: &Fix{Label: "See what happened", Link: link}})
		}
	}
	total := len(s.Systems)
	var summary string
	switch {
	case works == total && total == 1:
		summary = s.Systems[0].Name + " answers."
	case works == total:
		summary = fmt.Sprintf("All %d systems answer.", total)
	case len(items) == 0:
		summary = fmt.Sprintf("%d of %d %s answer so far.", works, total, plural(total, "system", "systems"))
	default:
		summary = fmt.Sprintf("%d of %d %s %s a problem.", len(items), total, plural(total, "system", "systems"), verb(items, "has", "have"))
	}
	return area("systems", "Your systems", summary, append(items, notes...))
}

func update(s State) Area {
	u := s.Update
	switch {
	case u.Managed:
		return area("update", "Updates", "Your organisation installs updates.", nil)
	case !u.Known:
		return area("update", "Updates", "Couldn't check for updates. incentru tries again later.", nil)
	case !u.Newer:
		return area("update", "Updates", "You have the latest version.", nil)
	}
	it := Item{ID: "update", Subject: u.Latest, Text: "Version " + u.Latest + " is ready to install."}
	if u.CanApply {
		it.Fix = &Fix{Label: "Update now", Action: ActionUpdate}
	} else {
		it.Fix = &Fix{Label: "How to update", Link: "#settings/update"}
	}
	return area("update", "Updates", "A newer version is out.", []Item{it})
}

func duration(d time.Duration) string {
	if d >= 2*time.Hour {
		h := int(d.Round(time.Hour) / time.Hour)
		return fmt.Sprintf("%d %s", h, plural(h, "hour", "hours"))
	}
	m := int(d.Round(time.Minute) / time.Minute)
	return fmt.Sprintf("%d %s", m, plural(m, "minute", "minutes"))
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func verb[T any](xs []T, one, many string) string { return plural(len(xs), one, many) }

// list joins names as "A", "A and B" or "A, B and C".
func list(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}
