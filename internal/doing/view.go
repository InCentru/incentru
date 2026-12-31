// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package doing

import (
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
)

// View is for people on this machine. Only live records have stop ids.
type View struct {
	Problems map[string]contract.ProblemText `json:"problems"`
	Revision string                          `json:"revision"`
	Now      []Entry                         `json:"now"`
	Just     []Ended                         `json:"just"`
	Next     []Due                           `json:"next"`
	// Read is when the list read longest ago was read, so every other one is newer. It is zero
	// while one waits for its first reading.
	Read time.Time `json:"read,omitzero"`
}

type Entry struct {
	ID      string    `json:"id"`
	Kind    string    `json:"kind"`
	System  string    `json:"system,omitempty"`
	What    string    `json:"what"`
	Step    string    `json:"step,omitempty"`
	Who     string    `json:"who"`
	AskedBy string    `json:"asked_by"`
	Since   time.Time `json:"since"`
	Count   int       `json:"count"`
	Total   int       `json:"total,omitempty"`
	// Of is what Count counts: "person", "group", "thing", "row" or "step", or "" when it has no name.
	Of        string `json:"of,omitempty"`
	Stoppable bool   `json:"stoppable"`
}

// The states of work that ended.
const (
	Finished = "finished"
	Refused  = "refused"
	Waiting  = "waiting"
	Failed   = "failed"
)

type Ended struct {
	What string    `json:"what"`
	When time.Time `json:"when"`
	// State is one of the states above, and Outcome says it in words.
	State   string `json:"state"`
	Outcome string `json:"outcome"`
	TookMS  *int64 `json:"took_ms,omitempty"`
}

type Due struct {
	What string    `json:"what"`
	When time.Time `json:"when,omitzero"`
}

// of names what the count of the work is of.
func (r record) of() string {
	switch {
	case r.Kind == List && (r.Step == "person" || r.Step == "group"):
		return r.Step
	case r.Kind == List:
		return "thing"
	case r.Rows:
		return "row"
	case r.Kind == Task || r.Kind == Plan || r.Kind == Undo:
		return "step"
	}
	return ""
}

func (r record) entry(id, lang string) Entry {
	title := func(text string) string {
		if tr := r.Titles[lang+"\x00"+text]; tr != "" {
			return tr
		}
		return i18n.T(lang, text)
	}

	e := Entry{ID: id, Kind: r.Kind, System: r.System, Since: r.Since, Count: r.Count, Total: r.Total, Stoppable: r.stoppable(), Step: title(r.Step), Of: r.of()}
	switch {
	case r.Tool != "":
		e.AskedBy, e.Who = "tool", r.Tool
	case r.Task != "":
		e.AskedBy, e.Who = "task", title(r.Task)
	case r.Automatic:
		e.AskedBy, e.Who = "incentru", "incentru"
	default:
		e.AskedBy, e.Who = "you", i18n.T(lang, "You")
	}
	switch r.Kind {
	case List:
		e.What = i18n.T(lang, "Reading the list from %s", r.System)
		switch r.Step {
		case "person":
			e.What = i18n.T(lang, "Reading the people of %s", r.System)
		case "group":
			e.What = i18n.T(lang, "Reading the groups of %s", r.System)
		}
		e.Step = ""
	case Test:
		e.What = i18n.T(lang, "Testing %s", r.System)
	case Search:
		switch {
		case r.System == "" && r.Query != "":
			e.What = i18n.T(lang, "Looking for “%s”", r.Query)
		case r.System == "":
			e.What = i18n.T(lang, "Searching the lists")
		case r.Query != "":
			e.What = i18n.T(lang, "Looking for “%s” in %s", r.Query, r.System)
		default:
			e.What = i18n.T(lang, "Searching %s", r.System)
		}
	case Ask:
		e.What = i18n.T(lang, "Asking %s for “%s”", r.System, r.Query)
	case File:
		e.What = i18n.T(lang, "Reading a file")
	case Sample:
		e.What = i18n.T(lang, "Reading an example from %s", r.System)
	case Plan:
		e.What = i18n.T(lang, "Preparing “%s”", title(r.Name))
	case Task:
		e.What = i18n.T(lang, "Running “%s”", title(r.Name))
	case Undo:
		e.What = i18n.T(lang, "Undoing “%s”", title(r.Name))
	case Call:
		if r.System != "" {
			e.What = i18n.T(lang, "Asking %s", r.System)
		} else {
			e.What = i18n.T(lang, "Answering %s", r.Tool)
		}
	case Check:
		e.What = i18n.T(lang, "Checking for updates")
	case Install:
		e.What = i18n.T(lang, "Installing %s", r.System)
	case Integrations:
		e.What = i18n.T(lang, "Updating integrations")
		if r.Total > 0 {
			e.What = i18n.T(lang, "Updating %s, %d of %d", r.System, r.Count, r.Total)
		}
	case Update:
		e.What = i18n.T(lang, "Updating incentru")
	}
	return e
}
