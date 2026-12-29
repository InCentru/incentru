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
	"time"

	"github.com/InCentru/incentru/internal/agent"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/suggest"
)

// firstFields chooses a fixed pair before checking answers. Declining one
// should not immediately bring up a different field.
func firstFields(dir string, c local.Connection, reg *connector.Registry, ms masking.Settings) []string {
	if time.Since(c.Created) > 7*24*time.Hour {
		return nil
	}
	rules, ex, _ := recommendedPrivacy(reg.Module(c.Connector), c.ID)
	rec := localSettings(&local.Masking{Level: masking.Masked, ClassRules: rules, Exceptions: ex})
	rec.Schemas = ms.Schemas
	rows := agent.Catalogue(i18n.English, dir, reg, c.ID, c.Connector, connectionSchema(c), ms)
	var fields []string
	for _, f := range masking.NeededMost {
		if slices.ContainsFunc(rows, func(row agent.CatalogueRow) bool {
			return strings.EqualFold(row.Field, f) && len(row.From) > 0 && row.Type != "boolean" && row.Type != "bool"
		}) && rec.Rule(f, c.ID) == masking.Real {
			fields = append(fields, f)
			if len(fields) == 2 {
				break
			}
		}
	}
	return fields
}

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
	settings := map[string]masking.Settings{}
	ms := localSettings(data.Settings.Masking)
	ms.Floor = locks.MaskingFloor
	for _, c := range data.Connections {
		ms.Schemas = agent.PreviewSchemas(o.directory, reg, c.ID, c.Connector, connectionSchema(c))
		settings[c.ID] = ms
	}
	keep := func(conn, field string) bool {
		ms, ok := settings[conn]
		return ok && !slices.Contains(data.Settings.Dismissed, suggest.Key(conn, field)) && ms.Suggestible(field, conn)
	}
	open, err := db.Open(keep)
	if err != nil {
		return nil, err
	}
	for _, c := range data.Connections {
		if connection != "" && c.Name != connection {
			continue
		}
		entries := open[c.ID]
		for _, f := range firstFields(o.directory, c, reg, settings[c.ID]) {
			if len(entries) < 2 && keep(c.ID, f) && !slices.ContainsFunc(entries, func(e suggest.Entry) bool { return e.Field == f }) {
				entries = append(entries, suggest.Entry{Field: f, Moment: "added"})
			}
		}
		for _, e := range entries {
			e.Connection = c.Name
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
		fmt.Fprintf(w, "%s: your AI works better if it sees %s. It says nothing about a person.\n", e.Connection, e.Field)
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
