// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
)

// printCompare prints where the one person or thing that query fits differs between systems. Away from
// a terminal, what the systems say is replaced as it is for an AI tool.
func (o *nodeOps) printCompare(ctx context.Context, query string, asJSON bool, stdout, stderr io.Writer) int {
	c, err := o.comparer(ctx)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	var hits []index.Hit
	for _, g := range c.Searcher.Search(query, index.Options{WholeWords: true, Exact: true, Words: index.WordsIn(i18n.Supported()...)}) {
		hits = append(hits, g.Hits...)
	}
	if len(hits) == 0 {
		return complain(stderr, 1, "nobody and nothing in the lists fits that name. 'incentru index status' says which systems are listed")
	}
	if c.Comparison = c.One(hits); c.Comparison == nil {
		return complain(stderr, 1, "more than one person or thing fits. Give the email address, or the whole name")
	}
	v := c.view(ctx)
	if !stdoutIsTerminal(stdout) {
		if err := o.hideCompared(c.store, &v); err != nil {
			return complain(stderr, 1, "%v", err)
		}
	}
	if asJSON {
		e := json.NewEncoder(stdout)
		e.SetIndent("", "  ")
		if err := e.Encode(v); err != nil {
			return complain(stderr, 1, "%v", err)
		}
		return 0
	}
	printCompared(v, stdout)
	return 0
}

// hideCompared replaces what the systems say, and leaves out what would tell more of it: ids, links,
// saved answers, and whether two values that are replaced differently are the same.
func (o *nodeOps) hideCompared(st *index.Store, v *client.CompareView) error {
	v.Alone, v.Said = []client.ComparedValue{}, []client.SaidPair{}
	var texts []*string
	for i := range v.Systems {
		s := &v.Systems[i]
		s.Side, s.URL = "", ""
		texts = append(texts, &s.Title, &s.SyncedFrom)
	}
	for i := range v.Lines {
		for j := range v.Lines[i].Values {
			x := &v.Lines[i].Values[j]
			x.Side = ""
			texts = append(texts, &x.Text)
		}
	}
	values := make([]any, len(texts))
	for i, t := range texts {
		values[i] = *t
	}
	masked, err := o.standIns(st, values)
	if err != nil {
		return err
	}
	for i, t := range texts {
		if *t != "" {
			*t = fmt.Sprint(masked[i])
		}
	}
	lines := v.Lines[:0]
	for _, l := range v.Lines {
		said := map[string]bool{}
		for _, x := range l.Values {
			if x.Text != "" {
				said[x.Text] = true
			}
		}
		if l.Group {
			if len(said) > 1 {
				continue // the line itself would say that they are the same group
			}
			l.Detail = "group"
			for text := range said {
				l.Label = text
			}
		} else if len(said) > 1 && l.State != index.LineDifferent {
			l.State = "not_told"
		}
		lines = append(lines, l)
	}
	v.Lines = lines
	return nil
}

func printCompared(v client.CompareView, w io.Writer) {
	title := ""
	for _, s := range v.Systems {
		title = cmp.Or(title, s.Title)
	}
	fmt.Fprintln(w, title)
	if !v.Several {
		fmt.Fprintln(w, "Only one system has this, so there is nothing to compare.")
	}
	words := func(l client.ComparedLine) string {
		var out []string
		for _, x := range l.Values {
			switch x.State {
			case index.ValueNoGroup:
			case index.ValueKnown:
				out = append(out, x.Text+" in "+x.System)
			case index.ValueOut:
				out = append(out, "not in "+x.System)
			default:
				out = append(out, strings.ReplaceAll(x.State, "_", " ")+map[bool]string{true: " ", false: " in "}[x.State == index.ValueIn]+x.System)
			}
		}
		label := l.Label
		if l.Group {
			label = "Group " + label
		}
		return label + ": " + strings.Join(out, ", ")
	}
	same := 0
	differ := false
	for _, state := range []string{index.LineDifferent, index.LineOnlyIn, index.LineNotKnown, "not_told"} {
		for _, l := range v.Lines {
			if l.State != state {
				continue
			}
			differ = differ || state != index.LineNotKnown
			note := map[string]string{index.LineNotKnown: " (not known whether it differs)", "not_told": " (whether these mean the same shows only in a terminal)"}[state]
			fmt.Fprintf(w, "  %s%s\n", words(l), note)
		}
	}
	for _, l := range v.Lines {
		if l.State == index.LineSame {
			same++
		}
	}
	if v.Several && !differ {
		fmt.Fprintln(w, "  Nothing differs in what incentru could compare.")
	}
	if same > 0 {
		fmt.Fprintf(w, "  The same: %d\n", same)
	}
	fmt.Fprintln(w)
	t := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(t, "SYSTEM\tFOUND\tSTATUS\tCHANGED\tREAD")
	for _, s := range v.Systems {
		status := "-"
		if s.On != nil {
			status = map[bool]string{true: "on", false: "off"}[*s.On]
		}
		changed := "not known"
		if !s.Updated.IsZero() {
			changed = s.Updated.Local().Format("2006-01-02 15:04")
		}
		fmt.Fprintf(t, "%s\t%s\t%s\t%s\t%s\n", s.System, strings.ReplaceAll(s.Found, "_", " "), status, changed, s.ReadAt.Local().Format("2006-01-02 15:04"))
	}
	t.Flush()
	if i := slices.IndexFunc(v.Systems, func(s client.ComparedSystem) bool { return s.SyncedFrom != "" }); i >= 0 {
		for _, s := range v.Systems[i:] {
			if s.SyncedFrom != "" {
				fmt.Fprintf(w, "%s gets its details from %s by its own sync.\n", s.System, s.SyncedFrom)
			}
		}
	}
}
