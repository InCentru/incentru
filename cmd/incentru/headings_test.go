// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/connector"
)

// The first row of a spreadsheet without headings reaches the AI tool as a masked row, never as the
// names of the columns.
func TestTheFirstRowWithoutHeadingsStaysHidden(t *testing.T) {
	book, err := connector.WriteTable("xlsx", []connector.Table{
		{Name: "Staff", Columns: []string{"Email", "Name"}, Rows: [][]string{{"cy@example.org", "Cy Poe"}}},
		{Name: "Guests", Columns: []string{"ann@example.org", "Ann Lee"}, Rows: [][]string{{"bob@example.org", "Bob Ray"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	people := map[string]string{"ann@example.org": "the address in the first row", "ann lee": "the name in the first row",
		"bob@example.org": "an address", "bob ray": "a name"}
	for _, tc := range []struct {
		name, file, text, level string
		set                     []string
		input                   map[string]any
		forbidden               map[string]string
	}{
		{name: "csv", file: "list.csv", text: "ann@example.org;Ann Lee\nbob@example.org;Bob Ray\n", level: "layout", forbidden: people},
		{name: "csv, people hidden", file: "list.csv", text: "ann@example.org;Ann Lee\nbob@example.org;Bob Ray\n", level: "masked", forbidden: people},
		{name: "tsv", file: "list.tsv", text: "ann@example.org\tAnn Lee\nbob@example.org\tBob Ray\n", level: "layout", forbidden: people},
		{name: "workbook", file: "list.xlsx", text: string(book), level: "layout", input: map[string]any{"sheet": "Guests"}, forbidden: people},
		{name: "workbook, people hidden", file: "list.xlsx", text: string(book), level: "masked", input: map[string]any{"sheet": "Guests"}, forbidden: people},
		{name: "names only", file: "names.csv", text: "Ann Lee;Oslo\nBob Ray;Rome\n", level: "layout",
			set: []string{"--set", "no_headings=names.csv"}, forbidden: map[string]string{"ann lee": "the name in the first row", "oslo": "a city"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, dir := standaloneEnv(t), t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, tc.file), []byte(tc.text), 0o600); err != nil {
				t.Fatal(err)
			}
			if code, out, errOut := invoke(t, env, "settings", "masking", "--level", tc.level); code != 0 {
				t.Fatal(out, errOut)
			}
			args := append([]string{"connection", "add", "spreadsheet", "--name", "lists", "--set", "path=" + dir}, tc.set...)
			if code, out, errOut := invoke(t, env, args...); code != 0 {
				t.Fatal(out, errOut)
			}
			ai := startAISide(t, env, tc.forbidden)
			// rows reads the sheet and gives how many rows the AI tool got, each under the columns' letters.
			rows := func(more map[string]any) int {
				t.Helper()
				input := map[string]any{}
				for _, m := range []map[string]any{tc.input, more} {
					for k, v := range m {
						input[k] = v
					}
				}
				text, ok := ai.action("read_lists__rows", input)
				var out struct {
					Rows []struct {
						Values map[string]any `json:"values"`
					} `json:"rows"`
				}
				if err := json.Unmarshal([]byte(text), &out); !ok || err != nil {
					t.Fatalf("rows %v: %v: %s", more, err, text)
				}
				for _, r := range out.Rows {
					if r.Values["Column A"] == nil || r.Values["Column B"] == nil || len(r.Values) != 2 {
						t.Errorf("rows %v: %s", more, text)
					}
				}
				return len(out.Rows)
			}
			ai.request("tools/list", map[string]any{})
			for _, tool := range []string{"files", "records"} {
				if text, ok := ai.action("read_lists__"+tool, map[string]any{}); !ok {
					t.Errorf("%s: %s", tool, text)
				}
			}
			if n := rows(nil); n != 2 {
				t.Errorf("%d rows, want the first one and the second", n)
			}
			first, _, _ := strings.Cut(strings.NewReplacer(";", "\n", "\t", "\n").Replace(tc.text), "\n")
			if tc.input != nil {
				first = "ann@example.org"
			}
			for _, one := range []map[string]any{{"search": first}, {"match": map[string]any{"Column A": first}}} {
				if n := rows(one); n != 1 {
					t.Errorf("%v finds %d rows, want the first one", one, n)
				}
			}
			ai.finish()
		})
	}
}
