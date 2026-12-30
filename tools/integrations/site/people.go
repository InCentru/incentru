// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package site

import (
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/ready"
)

// Job is something a person can get done: its name and a line about it.
type Job struct{ Title, Description string }

// Report is a section an integration adds to reports.
type Report struct {
	Title string
	// Shows are the figures and lists in it.
	Shows []string
	// In are the names of the reports that have it.
	In []string
}

// The ways a system is connected (Connect.Kind).
const (
	connectButton = "button"
	connectKey    = "key"
	connectNone   = "none"
	connectSteps  = "steps"
)

// shortSetup is the most setup steps that still read as a short setup.
const shortSetup = 5

// Connect is how a system is connected, and how many setup steps that takes.
type Connect struct {
	Kind  string
	Steps int
}

// Long says the setup has more steps than a short one.
func (c Connect) Long() bool { return c.Steps > shortSetup }

// Area is something a person looks after, and the integrations for it.
type Area struct {
	Key, Title   string
	Integrations []*Integration
}

// areaMore is the area of every category that belongs to no other.
const areaMore = "more"

// areas are the areas in the order the front page has them.
var areas = []Area{
	{Key: "website", Title: "A website"},
	{Key: "shop", Title: "A shop"},
	{Key: "office", Title: "An office"},
	{Key: "helpdesk", Title: "A helpdesk"},
	{Key: areaMore, Title: "Something else"},
}

// categoryAreas are the area of each of contract.Categories.
var categoryAreas = map[string]string{
	"website":    "website",
	"shop":       "shop",
	"payments":   "shop",
	"directory":  "office",
	"identity":   "office",
	"mail":       "office",
	"documents":  "office",
	"hr":         "office",
	"chat":       "office",
	"assets":     "office",
	"crm":        "office",
	"accounting": "office",
	"helpdesk":   "helpdesk",
	"database":   areaMore,
	"issues":     areaMore,
	"code":       areaMore,
	"http":       areaMore,
	"alerts":     areaMore,
	"monitoring": areaMore,
	"ai":         areaMore,
	"utility":    areaMore,
}

func areaOf(category string) string {
	if a, ok := categoryAreas[category]; ok {
		return a
	}
	return areaMore
}

// common are the integrations most people start with, in order.
var common = []string{"wordpress", "woocommerce", "google_workspace", "microsoft_365"}

// commonOf are the common integrations among all, in the order of common.
func commonOf(all []*Integration) []*Integration {
	var out []*Integration
	for _, k := range common {
		if i := slices.IndexFunc(all, func(in *Integration) bool { return in.Key == k }); i >= 0 {
			out = append(out, all[i])
		}
	}
	return out
}

// byArea groups the integrations by area, the common ones first in each, without empty areas.
func byArea(all []*Integration) []Area {
	var out []Area
	for _, a := range areas {
		in := func(i *Integration) bool { return areaOf(i.Category) == a.Key }
		for _, i := range commonOf(all) {
			if in(i) {
				a.Integrations = append(a.Integrations, i)
			}
		}
		for _, i := range all {
			if in(i) && !slices.Contains(common, i.Key) {
				a.Integrations = append(a.Integrations, i)
			}
		}
		if len(a.Integrations) > 0 {
			out = append(out, a)
		}
	}
	return out
}

// jobs are the tasks incentru runs in this system alone, in the module's order.
func jobs(m *contract.Module) []Job {
	var out []Job
	for _, t := range m.Tasks {
		if len(t.Steps) > 0 && whole(t) == nil {
			out = append(out, Job{t.Title, t.Description})
		}
	}
	return out
}

// whole is the ready-made task for several systems the module's task is a part of, or nil.
func whole(t contract.Task) *contract.Task {
	for _, w := range contract.WordsOf(t) {
		if r := contract.Recipe(w); r != nil {
			return r
		}
	}
	return nil
}

// shared are the tasks that work across several systems and have a part in this one: the name
// of the whole task, and the part.
func shared(m *contract.Module) []Job {
	var out []Job
	for _, t := range m.Tasks {
		if r := whole(t); len(t.Steps) > 0 && r != nil && r.Key != contract.RecipeReport {
			out = append(out, Job{r.Title, t.Title})
		}
	}
	return out
}

// reports are the sections the module adds to reports.
func reports(m *contract.Module) []Report {
	var out []Report
	for _, t := range m.Tasks {
		if len(t.Steps) == 0 || !slices.Contains(contract.WordsOf(t), contract.RecipeReport) {
			continue
		}
		r := Report{Title: t.Title}
		show := func(label string) {
			if label != "" && !slices.Contains(r.Shows, label) {
				r.Shows = append(r.Shows, label)
			}
		}
		for _, s := range t.Steps {
			if s.Show == nil {
				continue
			}
			// A table written out as one row holds figures, each named by its column. The columns
			// of a longer list say little without its name.
			if !strings.HasPrefix(s.Show.Rows, "[") || len(s.Show.Columns) == 0 {
				show(s.Show.Label)
				continue
			}
			for _, c := range s.Show.Columns {
				show(c.Label)
			}
		}
		set := ready.Bundled()
		for _, k := range set.Keys() {
			if _, work, _ := set.Task(k).Word(); set.IsReport(k) && (len(work) == 0 || slices.Contains(work, contract.SectionFamily(t, m))) {
				r.In = append(r.In, set.Title(k))
			}
		}
		out = append(out, r)
	}
	return out
}

// asks are examples of what to ask an AI tool: the tasks only an AI tool can do, or else the
// first sentences of what the other tasks would ask for.
func asks(m *contract.Module, name string) []Job {
	request := func(t contract.Task) string { return strings.ReplaceAll(t.Request, "{system}", name) }
	var only, also []Job
	for _, t := range m.Tasks {
		switch {
		case t.Request == "":
		case len(t.Steps) == 0 && len(only) < 3:
			only = append(only, Job{t.Title, request(t)})
		case len(t.Steps) > 0 && whole(t) == nil && len(also) < 2:
			first, _, cut := strings.Cut(request(t), ". ")
			if cut {
				first += "."
			}
			also = append(also, Job{t.Title, first})
		}
	}
	if len(only) > 0 {
		return only
	}
	return also
}

// connect says how the module's system is connected.
func connect(m *contract.Module) Connect {
	c := m.Connection
	out := Connect{Kind: connectSteps, Steps: len(c.Setup)}
	if s := c.SignIn; s != nil {
		// A client id with a placeholder is of an app each customer registers first.
		if s.TheType() != contract.SignInOAuth || !strings.Contains(s.ClientID, "{") {
			out.Kind = connectButton
		}
		return out
	}
	secret, linked := false, false
	for _, f := range c.Fields {
		if f.Secret {
			secret = true
			linked = linked || (f.Group != "advanced" && f.Link != nil)
		}
	}
	switch {
	case linked && !out.Long():
		out.Kind = connectKey
	case !secret && out.Steps == 0:
		out.Kind = connectNone
	}
	return out
}
