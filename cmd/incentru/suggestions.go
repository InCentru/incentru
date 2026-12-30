// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/InCentru/incentru/internal/agent"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/suggest"
)

func (o *nodeOps) Suggestions(ctx context.Context, connection string) ([]suggest.Entry, error) {
	out := []suggest.Entry{}
	if enrolled(o.directory) {
		return out, nil
	}
	store, data, err := o.open()
	if err != nil {
		return nil, err
	}
	locks, reg, err := nodeLocks(o.directory, o.locksFile, o.getenv)
	if err != nil {
		return nil, err
	}
	db := suggest.Store{Dir: o.directory}
	if !locks.NoReveal && store.HasKey() {
		if db.Key, err = store.Key(); err != nil {
			return nil, err
		}
	}
	settings, types := map[string]masking.Settings{}, map[string]map[string]string{}
	ms := localSettings(data.Settings.Masking)
	ms.Floor = locks.MaskingFloor
	preview := agent.Previews(o.directory, reg)
	for _, c := range data.Connections {
		ms.Schemas, types[c.ID] = preview(c.ID, c.Connector, connectionSchema(c))
		settings[c.ID] = ms
	}
	dismissed := func(conn, field string) bool {
		return slices.Contains(data.Settings.Dismissed, suggest.Key(conn, field))
	}
	open, err := db.Open(func(conn, field string) bool {
		ms, ok := settings[conn]
		return ok && !dismissed(conn, field) && ms.Suggestible(field, conn)
	})
	if err != nil {
		return nil, err
	}
	cache, err := o.index()
	if err != nil {
		return nil, err
	}
	people := sync.OnceValue(func() map[string]bool {
		s, err := cache.Searcher(nil)
		if err != nil {
			return nil
		}
		return index.PeopleNames(s.Snaps)
	})
	own := ownTasks(o.directory, o.locksFile).List()
	for _, c := range data.Connections {
		if connection != "" && c.Name != connection {
			continue
		}
		f := fieldEvidence{uses: connector.FieldUses(reg.Module(c.Connector)), own: ownConditions(own, c)}
		if cache != nil {
			if f.values, err = cache.Store.Values(c.ID); err != nil {
				o.log.Warn("the counts of field values cannot be read", "connection", c.Name, "error", err)
			}
		}
		if locks.NoReveal || !o.readsAll(ctx, c, reg) {
			for name, v := range f.values {
				v.People = v.People || len(v.Top) > 0 && v.NamePeople(people())
				v.Top = nil
				f.values[name] = v
			}
		}
		named := func(v index.FieldValues) bool { return v.People || len(v.Top) > 0 && v.NamePeople(people()) }
		ms := settings[c.ID]
		entries := slices.DeleteFunc(open[c.ID], func(e suggest.Entry) bool { return named(f.values[strings.ToLower(e.Field)]) })
		for _, name := range firstFields(c, reg, ms, types[c.ID], f, named) {
			check := !ms.Suggestible(name, c.ID)
			if len(entries) == 2 || dismissed(c.ID, name) || check && !ms.SuggestibleByValues(name, c.ID) ||
				slices.ContainsFunc(entries, func(e suggest.Entry) bool { return strings.EqualFold(e.Field, name) }) {
				continue
			}
			entries = append(entries, suggest.Entry{Field: name, Moment: "added", Shown: suggest.Shown{Check: check}})
		}
		for _, e := range entries {
			e.Connection = c.Name
			name := strings.ToLower(e.Field)
			e.Label = reg.Module(c.Connector).T(i18n.From(ctx), f.uses[name].Label)
			if v := f.values[name]; v.Plain() && len(v.Top) > 0 {
				e.Total = v.Distinct
				for _, x := range v.Top[:min(shownValues, len(v.Top))] {
					e.Values = append(e.Values, x.Value)
				}
			}
			out = append(out, e)
		}
	}
	slices.SortStableFunc(out, func(a, b suggest.Entry) int { return cmp.Or(cmp.Compare(b.Times, a.Times), b.Last.Compare(a.Last)) })
	return out, nil
}

func (o *nodeOps) AnswerSuggestion(ctx context.Context, answer client.SuggestionAnswer) error {
	entries, err := o.Suggestions(ctx, answer.Connection)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(entries, func(e suggest.Entry) bool { return e.Connection == answer.Connection && e.Field == answer.Field }) {
		return client.Problemf(http.StatusConflict, "This suggestion is no longer available.")
	}
	switch answer.Answer {
	case "show":
		_, err = o.CorrectField(ctx, client.FieldCorrection{Field: answer.Field, Connection: answer.Connection, Do: "share"})
	case "no":
		store, data, e := o.open()
		if e != nil {
			return e
		}
		i := data.Find(answer.Connection)
		if i < 0 {
			return client.Problemf(http.StatusNotFound, "There is no system called %q.", answer.Connection)
		}
		data.Settings.Dismissed = append(data.Settings.Dismissed, suggest.Key(data.Connections[i].ID, answer.Field))
		err = store.Save(data)
	default:
		return client.Problemf(http.StatusBadRequest, "Choose Show or No thanks.")
	}
	if err == nil {
		_, err = o.Suggestions(ctx, answer.Connection)
	}
	return err
}

func printSuggestions(w io.Writer, entries []suggest.Entry) {
	for _, e := range entries {
		field, judge := e.Field, "It says nothing about a person."
		if e.Label != "" {
			field = fmt.Sprintf("%s (%s)", e.Label, e.Field)
		}
		if e.Check {
			judge = "Check that its values say nothing about a person."
		}
		fmt.Fprintf(w, "%s: your AI works better if it sees %s. %s\n", e.Connection, field, judge)
		if len(e.Values) > 0 {
			fmt.Fprintf(w, "  It would get: %s (%d in all)\n", strings.Join(e.Values, ", "), e.Total)
		}
		if e.Moment != "added" {
			tried := map[string]string{
				"count":     "tried to count by this field",
				"pick":      "tried to pick records by this field",
				"job":       "wrote a job only you can start while this field is hidden",
				"not_found": "tried a value and found nothing",
				"asked":     "asked to see this field",
			}
			fmt.Fprintf(w, "  Your AI %s (%s)", tried[e.Moment], e.Action)
			if len(e.Examples) > 0 {
				fmt.Fprintf(w, "; example: %q", e.Examples[0])
			}
			if e.Why != "" {
				fmt.Fprintf(w, "; your AI said %q", e.Why)
			}
			fmt.Fprintln(w)
		}
		fmt.Fprintf(w, "  incentru settings suggestions --show %s@%s  (or --no %s@%s)\n", e.Field, e.Connection, e.Field, e.Connection)
	}
}

func settingsSuggestions(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	l := newLocalFlags("settings suggestions", stderr)
	show := l.flags.String("show", "", "field@system to show")
	no := l.flags.String("no", "", "field@system to keep hidden")
	asJSON := l.flags.Bool("json", false, "print the suggestions as JSON")
	rest, code, ok := l.parse(args)
	if !ok {
		return code
	}
	if len(rest) > 0 || *show != "" && *no != "" {
		return complain(stderr, 2, "give --show field@system or --no field@system")
	}
	o := &nodeOps{directory: stateDir(*l.dir, getenv), locksFile: *l.locksFile, getenv: getenv, log: quietLog()}
	ctx := context.Background()
	if *show != "" || *no != "" {
		answer, value := "show", *show
		if *no != "" {
			answer, value = "no", *no
		}
		field, conn, _ := strings.Cut(value, "@")
		if field == "" || conn == "" {
			return complain(stderr, 2, "give field@system")
		}
		if err := o.AnswerSuggestion(ctx, client.SuggestionAnswer{Connection: conn, Field: field, Answer: answer}); err != nil {
			return complain(stderr, 1, "%v", err)
		}
	}
	entries, err := o.Suggestions(ctx, "")
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if *asJSON {
		if err := json.NewEncoder(stdout).Encode(entries); err != nil {
			return complain(stderr, 1, "%v", err)
		}
	} else {
		printSuggestions(stdout, entries)
	}
	return 0
}
