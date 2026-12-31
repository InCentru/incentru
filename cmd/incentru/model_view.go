// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"

	"github.com/InCentru/incentru/internal/copies"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/tasks"
)

// modelRunsHere says a model runs on this computer or its own network.
var modelRunsHere = tasks.RunsHere

// taskModelView is what a model that runs elsewhere may see of what a task gives it to look at: the
// same as an AI tool, and what a flow to its connection allows.
func taskModelView(store *local.Store, directory, locksFile string, getenv func(string) string, cache *index.Cache) tasks.ModelView {
	return func(to tasks.Conn) (func([]tasks.ModelLook) ([]any, func(any) any), error) {
		data, err := store.Load()
		if err != nil {
			return nil, err
		}
		settings, err := maskingHere(directory, locksFile, getenv, data)
		if err != nil {
			return nil, err
		}
		settings.Summarizer, settings.MarkText = nil, false
		words := copies.OwnWords(data)
		if cache != nil {
			words = append(words, copies.KnownPeople(cache.Store)...)
		}
		v := modelView{to: to.ID, data: data, settings: settings, scanner: copies.NewScanner(words)}
		return v.of, nil
	}
}

type modelView struct {
	to       string
	data     local.Data
	settings masking.Settings
	scanner  *copies.Scanner
}

// of hides what the model may not see of looks. back fills in the stand-ins it was given, and no other:
// a text it read could ask it to write one it never saw.
func (v modelView) of(looks []tasks.ModelLook) (seen []any, back func(any) any) {
	table := masking.NewTable()
	// Something a system says that reads like a stand-in must never become one.
	written, _ := json.Marshal(looks)
	table.Reserve(masking.Tokens(string(written)))
	for _, l := range looks {
		seen = append(seen, v.look(l, table))
	}
	raw, _ := json.Marshal(seen)
	given := masking.Tokens(string(raw))
	return seen, func(answer any) any {
		text, ok := answer.(string)
		if !ok {
			return answer
		}
		for _, token := range masking.Tokens(text) {
			if !slices.Contains(given, token) {
				text = strings.ReplaceAll(text, token, tasks.HiddenWord)
			}
		}
		return table.Reveal(text)
	}
}

func (v modelView) look(l tasks.ModelLook, table *masking.Table) any {
	if !l.Made {
		if len(l.Reads) != 1 {
			return tasks.HiddenWord
		}
		return v.read(l.Reads[0], table)
	}
	// What a text or a formula made of a hidden value could give it away, whatever it is called.
	for _, r := range l.Reads {
		if !reflect.DeepEqual(v.read(r, table), r.Value) {
			return tasks.HiddenWord
		}
	}
	return v.scan(l.Value, table, func(string) {})
}

func (v modelView) read(r tasks.ModelRead, table *masking.Table) any {
	switch {
	case r.Plain || r.Value == nil:
		return r.Value
	case r.Conn == "" || len(r.Path) == 0:
		return tasks.HiddenWord
	}
	settings := v.settings
	if v.data.FlowAllowed(r.Conn, v.to, "text") {
		settings.Exceptions = v.textExceptions(r.Record, r.Conn)
	}
	at := masking.Mask(r.Record, table, settings, r.Conn, "", 0)
	for _, k := range r.Path {
		m, ok := at.(map[string]any)
		if at, ok = m[k]; !ok {
			return tasks.HiddenWord
		}
	}
	// A text goes with the names in it replaced, never whole because its stand-in may be filled in.
	allowed := func(from, to, kind string) bool { return kind != "text" && v.data.FlowAllowed(from, to, kind) }
	at, _ = table.RevealFor(at, v.to, allowed)
	at = v.scan(at, table, func(token string) { table.AddOrigins(token, []string{r.Conn}) })
	at, _ = table.RevealFor(at, v.to, allowed)
	return at
}

// textExceptions are the settings' exceptions with the free text of the record sent as it is written,
// but for what the record hides. A field that is never sent stays so.
func (v modelView) textExceptions(record any, conn string) []masking.Exception {
	out := slices.Clone(v.settings.Exceptions)
	done := map[string]bool{}
	var walk func(x any)
	walk = func(x any) {
		switch x := x.(type) {
		case []any:
			for _, y := range x {
				walk(y)
			}
		case map[string]any:
			for k, y := range x {
				walk(y)
				field := strings.ToLower(k)
				if done[field] || v.settings.Class(field, conn).Class != masking.FreeText || v.settings.Rule(field, conn) == masking.Never {
					continue
				}
				done[field] = true
				// The strictest exception that names a field decides, so the others go. They are used for
				// this record alone.
				out = slices.DeleteFunc(out, func(e masking.Exception) bool { return e.Field == field })
				out = append(out, masking.Exception{Field: field, Conn: conn, Rule: masking.Record})
			}
		}
	}
	walk(record)
	return out
}

// scan replaces the names and addresses in every text of x. found is told of each stand-in that is new.
func (v modelView) scan(x any, table *masking.Table, found func(token string)) any {
	switch x := x.(type) {
	case string:
		before := masking.Tokens(x)
		out := v.scanner.Scan(x, table)
		for _, token := range masking.Tokens(out) {
			if !slices.Contains(before, token) {
				found(token)
			}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, y := range x {
			out[i] = v.scan(y, table, found)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, y := range x {
			out[k] = v.scan(y, table, found)
		}
		return out
	}
	return x
}
