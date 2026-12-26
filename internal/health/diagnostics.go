// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package health

import (
	"fmt"
	"strings"
	"time"
)

// DiagState is everything a diagnostics file may say. It holds yes/no answers, versions,
// counts and codes only: no names, addresses, paths, accounts or messages, so nothing personal
// can reach the file.
type DiagState struct {
	Version, OS, Arch string
	Created           time.Time
	Background, Tray  bool
	// Service is "none", "installed" or "running".
	Service     string
	NodeRunning bool
	Enrolled    bool
	Paused      bool
	UsualPort   bool
	PhoneSet    bool
	PhoneOn     bool
	ClockKnown  bool
	Clock       time.Duration
	LocalModel  bool
	// Locks are the names of the locks that are on, such as "approve-changes".
	Locks   []string
	Tools   []DiagTool
	Systems []DiagSystem
	Update  Update
	View    View
}

// DiagTool is an AI tool by its fixed id.
type DiagTool struct {
	ID    string
	Found bool
	Entry string
}

// DiagSystem is a connection, known only by the connector it uses.
type DiagSystem struct {
	Connector string
	// Integration and IntegrationVersion name the installed integration, when there is one.
	Integration, IntegrationVersion string
	Tested, Works                   bool
	Problem                         string
	// Fields says the connector's last check described the system's fields.
	Fields bool
}

// DiagnosticsIntro opens every diagnostics file.
const DiagnosticsIntro = "This file helps the people who make incentru see what's wrong. It has no passwords, " +
	"tokens, addresses, names, or data from your systems. Read it before you attach it."

// Diagnostics writes the state as a plain text file for a bug report.
func Diagnostics(d DiagState) []byte {
	var b strings.Builder
	line := func(k string, v any) { fmt.Fprintf(&b, "%-22s %v\n", k+":", v) }
	b.WriteString("incentru diagnostics\n\n" + DiagnosticsIntro + "\n\n")
	line("created", d.Created.UTC().Format(time.RFC3339))
	line("version", d.Version)
	line("system", d.OS+"/"+d.Arch)
	line("background client", yes(d.Background))
	line("tray", yes(d.Tray))
	line("service", d.Service)
	line("node running", yes(d.NodeRunning))
	line("enrolled", yes(d.Enrolled))
	line("paused", yes(d.Paused))
	line("usual port", yes(d.UsualPort))
	line("phone access set", yes(d.PhoneSet))
	line("phone access on", yes(d.PhoneOn))
	if d.ClockKnown {
		line("clock offset", fmt.Sprintf("%ds", int(d.Clock.Round(time.Second)/time.Second)))
	} else {
		line("clock offset", "unknown")
	}
	line("local model", yes(d.LocalModel))
	locks := "none"
	if len(d.Locks) > 0 {
		locks = strings.Join(d.Locks, ", ")
	}
	line("locks on", locks)
	b.WriteString("\nupdate\n")
	switch {
	case d.Update.Managed:
		line("  updates", "installed by the organisation")
	case d.Update.Off:
		line("  automatic check", "off")
	case !d.Update.Known:
		line("  latest", "unknown")
	default:
		line("  latest", d.Update.Latest)
		line("  newer", yes(d.Update.Newer))
		line("  can apply", yes(d.Update.CanApply))
	}
	b.WriteString("\nAI tools\n")
	for _, t := range d.Tools {
		line("  "+t.ID, fmt.Sprintf("installed %s, settings %s", yes(t.Found), t.Entry))
	}
	b.WriteString("\nsystems\n")
	if len(d.Systems) == 0 {
		b.WriteString("  none\n")
	}
	for i, s := range d.Systems {
		what := s.Connector
		if s.Integration != "" {
			what += ", integration " + s.Integration + " " + s.IntegrationVersion
		}
		check := "not checked"
		switch {
		case s.Tested && s.Works:
			check = "works"
		case s.Tested:
			check = "problem " + s.Problem
		}
		line(fmt.Sprintf("  system %d", i+1), fmt.Sprintf("%s; %s; fields known %s", what, check, yes(s.Fields)))
	}
	b.WriteString("\nhealth\n")
	for _, a := range d.View.Areas {
		line("  "+a.ID, okWord(a.OK))
		for _, it := range a.Items {
			kind := "note"
			if it.Problem {
				kind = "problem"
			}
			b.WriteString("    " + it.ID + " (" + kind + ")\n")
		}
	}
	return []byte(b.String())
}

func yes(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

func okWord(v bool) string {
	if v {
		return "ok"
	}
	return "needs attention"
}
