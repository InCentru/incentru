// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

// writeSheet writes rows to a file of the format its name says.
func writeSheet(t *testing.T, dir, name string, rows [][]string) {
	t.Helper()
	var b bytes.Buffer
	switch filepath.Ext(name) {
	case ".csv", ".tsv":
		sep := map[string]string{".csv": ";", ".tsv": "\t"}[filepath.Ext(name)]
		for _, r := range rows {
			b.WriteString(strings.Join(r, sep) + "\n")
		}
	default:
		f := excelize.NewFile()
		defer f.Close()
		for i, r := range rows {
			at, _ := excelize.CoordinatesToCellName(1, i+1)
			if err := f.SetSheetRow("Sheet1", at, &r); err != nil {
				t.Fatal(err)
			}
		}
		f.Path = name // the format of the workbook
		if err := f.Write(&b); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, name), b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Every format gives a first row with data as a row, read whole and in parts.
func TestAFirstRowWithDataIsARow(t *testing.T) {
	ann, bob := []string{"ann@example.org", "Ann Lee"}, []string{"bob@example.org", "Bob Ray", "Oslo"}
	for _, name := range []string{"list.csv", "list.tsv", "list.xlsx", "list.xlsm"} {
		for _, tc := range []struct {
			what    string
			rows    [][]string
			set     string
			columns []any
			numbers []any
		}{
			{"data", [][]string{ann, bob}, "", []any{"Column A", "Column B", "Column C"}, []any{1, 2}},
			{"blank rows first", [][]string{{"", ""}, {"", ""}, ann, bob}, "", []any{"Column A", "Column B", "Column C"}, []any{3, 4}},
			{"headings", [][]string{{"Email", "Name", "City"}, ann, bob}, "", []any{"Email", "Name", "City"}, []any{2, 3}},
			{"years", [][]string{{"Product", "2024", "2023-2024"}, {"Lamp", "1", "2"}}, "", []any{"Product", "2024", "2023-2024"}, []any{2}},
			{"names only", [][]string{{"Ann Lee"}, {"Bob Ray"}}, "LIST.*", []any{"Column A"}, []any{1, 2}},
		} {
			t.Run(name+"/"+tc.what, func(t *testing.T) {
				dir := t.TempDir()
				writeSheet(t, dir, name, tc.rows)
				for _, from := range []struct {
					s interface {
						Streamer
						Invoke(context.Context, Call) (map[string]any, error)
					}
					call Call
				}{
					{Spreadsheet{}, Call{Action: "rows", Connection: map[string]any{"path": dir, "no_headings": tc.set}}},
					{Files{Dir: t.TempDir()}, Call{Action: "read_table", Connection: map[string]any{"address": dir, "no_headings": tc.set},
						Input: map[string]any{"path": name}}},
				} {
					out, err := from.s.Invoke(context.Background(), from.call)
					if err != nil {
						t.Fatal(err)
					}
					var whole, parts []any
					for _, r := range out["rows"].([]any) {
						whole = append(whole, r.(map[string]any)["row"])
					}
					rows, columns, _ := streamed(t, from.s, from.call)
					for i, r := range rows {
						parts = append(parts, r["row"])
						if want := out["rows"].([]any)[i].(map[string]any)["values"]; i == len(rows)-1 && !reflect.DeepEqual(r["values"], want) {
							t.Errorf("%s in parts: %v, whole: %v", from.call.Action, r["values"], want)
						}
					}
					if !reflect.DeepEqual(out["columns"], tc.columns) || !reflect.DeepEqual(columns, tc.columns) {
						t.Errorf("%s: columns %v, in parts %v", from.call.Action, out["columns"], columns)
					}
					if !reflect.DeepEqual(whole, tc.numbers) || !reflect.DeepEqual(parts, tc.numbers) || out["total"] != len(tc.numbers) {
						t.Errorf("%s: rows %v, in parts %v, total %v", from.call.Action, whole, parts, out["total"])
					}
				}
			})
		}
	}
}

func TestNoHeadingsNamesFilesAndSheets(t *testing.T) {
	names := []string{"Ann Lee"}
	for set, want := range map[string]bool{
		"":                         false,
		"other.csv":                false,
		"names":                    false,
		"clubs.xlsx":               true,
		"other.csv\nCLUBS.xlsx\n":  true,
		"other.csv, clubs.xlsx":    true,
		"lists/Clubs.xlsx":         true,
		"/lists/Clubs.xlsx":        true,
		"old/Clubs.xlsx":           false,
		"members":                  true,
		"clubs.xlsx/Members":       true,
		"clubs.xlsx/Other":         false,
		"lists/clubs.xlsx/members": true,
		"*":                        true,
		"*.csv":                    false,
		"clubs*":                   true,
	} {
		if got := headless(map[string]any{"no_headings": set}, "lists/Clubs.xlsx")("Members", names); got != want {
			t.Errorf("%q: %v", set, got)
		}
	}
	if !headless(map[string]any{"no_headings": "Lee, Ann [1].csv"}, "Lee, Ann [1].csv")("Lee, Ann [1]", names) {
		t.Error("a file with a comma and brackets in its name is not found")
	}
}

func TestPeopleOfASheetWithoutHeadings(t *testing.T) {
	dir := t.TempDir()
	writeSheet(t, dir, "list.csv", [][]string{{"17", "Ann Lee", "ann@example.org"}, {"18", "Bob Ray", "Bob@example.org"}})
	writeSheet(t, dir, "names.csv", [][]string{{"Cy Poe"}, {"Di Fox"}})
	out, err := Spreadsheet{}.Invoke(context.Background(), Call{Action: "records",
		Connection: map[string]any{"path": dir, "no_headings": "names.csv"}})
	if err != nil {
		t.Fatal(err)
	}
	people := out["people"].([]any)
	if len(people) != 2 || len(out["things"].([]any)) != 2 {
		t.Fatalf("records: %v", out)
	}
	if p := people[1].(map[string]any); p["email"] != "bob@example.org" || p["name"] != "Bob Ray" || p["row"] != 2 {
		t.Errorf("person: %v", p)
	}
	out, err = Spreadsheet{}.Invoke(context.Background(), Call{Action: "records",
		Connection: map[string]any{"path": dir, "no_headings": "names.csv", "people": "names.csv"}})
	if err != nil {
		t.Fatal(err)
	}
	if p := out["people"].([]any); len(p) != 2 || p[0].(map[string]any)["name"] != "Cy Poe" {
		t.Errorf("a list of names: %v", p)
	}
}

// A file a person gives a task keeps its first row as the names of the columns.
func TestAGivenTableKeepsItsFirstRow(t *testing.T) {
	const text = "ann@example.org,Ann Lee\nbob@example.org,Bob Ray\n"
	ts, err := ReadTables("list.csv", []byte(text))
	if err != nil || ts[0].Name != "list" || ts[0].Columns[0] != "ann@example.org" || len(ts[0].Rows) != 1 {
		t.Errorf("read: %+v, %v", ts, err)
	}
	err = StreamTable(context.Background(), "list.csv", strings.NewReader(text), nil, func(part map[string]any) error {
		if !reflect.DeepEqual(part["columns"], []any{"ann@example.org", "Ann Lee"}) || part["total"] != 1 {
			t.Errorf("part: %v", part)
		}
		return nil
	})
	if err != nil {
		t.Error(err)
	}
}
