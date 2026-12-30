// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package scripts

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/masking"
)

// ErrFormulaNames says a formula of the task holds a value AI tools do not get. A stand-in cannot
// take its place there: a formula works with what it reads.
var ErrFormulaNames = errors.New("a formula holds a value AI tools do not get")

// scanned are the texts of a task's file that a person writes. The rest are names of actions, of
// fields and of the task's own steps.
var scanned = []string{"name", "label", "description", "always", "value", "text", "default", "formula"}

// HandOver is the copy of a task that an AI tool is given to change it as words say: its file, with
// stand-ins for what scan finds. scan returns a text with placeholders of the table.
func HandOver(t contract.OwnTask, words string, scan func(string, *masking.Table) string) (Script, error) {
	x := Script{Name: t.Name, Language: "json"}
	table, tokens, counts := masking.NewTable(), map[string]string{}, map[string]int{}
	clean := func(s string) string {
		out := scan(s, table)
		if out == s {
			return s
		}
		for _, tok := range masking.Tokens(out) {
			real, ok := table.Reveal(tok).(string)
			if !ok || real == tok {
				continue
			}
			if tokens[real] == "" {
				kind := standInKind(masking.KindOf(tok))
				counts[kind]++
				tokens[real] = fmt.Sprintf("[%s %d]", kind, counts[kind])
				x.Marks = append(x.Marks, Mark{Token: tokens[real], Kind: kind, Value: real, Sure: true})
			}
			out = strings.ReplaceAll(out, tok, "\x00"+tokens[real][1:])
		}
		return strings.ReplaceAll(out, "\x00", "[")
	}
	var problem error
	var walk func(v any, key string, own bool) any
	walk = func(v any, key string, own bool) any {
		switch v := v.(type) {
		case string:
			if !own {
				return v
			}
			out := clean(v)
			if key == "formula" && out != v {
				problem = ErrFormulaNames
			}
			return out
		case float64:
			if s := strconv.FormatFloat(v, 'f', -1, 64); own {
				if out := clean(s); out != s {
					return out
				}
			}
		case []any:
			for i, y := range v {
				v[i] = walk(y, key, own)
			}
		case map[string]any:
			for k, y := range v {
				if k == "from" || k == "systems" {
					continue
				}
				// Whatever stands in a fixed value is the person's.
				v[k] = walk(y, k, own && (key == "always" || key == "value") || slices.Contains(scanned, k))
			}
		}
		return v
	}
	t.Script, t.LeftOut = nil, nil
	raw, err := json.Marshal(t)
	if err != nil {
		return x, err
	}
	var file any
	if err := json.Unmarshal(raw, &file); err != nil {
		return x, err
	}
	// A table is read with an action of its own, whose details are the person's too.
	if m, ok := file.(map[string]any); ok {
		tables, _ := m["tables"].([]any)
		for _, tb := range tables {
			if tb, ok := tb.(map[string]any); ok && tb["from"] != nil {
				tb["from"] = walk(tb["from"], "", false)
			}
		}
	}
	file = walk(file, "", false)
	x.Name, x.Words = clean(x.Name), clean(strings.TrimSpace(words))
	if problem != nil {
		return x, problem
	}
	raw, err = json.MarshalIndent(file, "", " ")
	x.Text = string(raw)
	for _, k := range slices.Sorted(keysOf(t.Systems)) {
		s := t.Systems[k]
		x.Systems = append(x.Systems, System{Is: s.Integration, Connection: s.ID})
	}
	return x, err
}

func keysOf(m map[string]contract.OwnSystem) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// standInKind is the kind of stand-in for a placeholder's kind.
func standInKind(kind string) string {
	switch kind {
	case "name", "person":
		return "person"
	case "email":
		return "mail"
	case "login", "username":
		return "login"
	}
	return "number"
}

// changeGuide is what an AI tool reads with a task it is asked to change.
const changeGuide = "This is a task the user has in incentru, as `task`, in the format of a job, and what it should do " +
	"otherwise, as `change`. Make only that change and keep the rest as it is, with the same keys. `tasks` with `write` " +
	"explains the format and the actions. Values such as [mail 1] are stand-ins: use them as they are, never in a formula. " +
	"Send the whole changed task as `job` to run_task with dry_run true, and in the job \"script\":\"the id\". The user then " +
	"sees in incentru what changed and keeps it or not. If incentru cannot do it, say so and send nothing."

// Guide is what an AI tool reads with the copy.
func (x Script) Guide() string {
	if x.Words != "" {
		return changeGuide
	}
	return Guide
}
