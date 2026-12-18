// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

// sheetFolder makes a folder holding a semicolon CSV with a byte order mark and an Excel workbook
// with a sheet of people and a hidden sheet.
func sheetFolder(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	csv := "\ufeffProduct;Price;SKU\nDesk lamp;24,90;L-1\n\nChair;89,00;C-7\n"
	if err := os.WriteFile(filepath.Join(dir, "Prices.csv"), []byte(csv), 0o600); err != nil {
		t.Fatal(err)
	}
	f := excelize.NewFile()
	_ = f.SetSheetName("Sheet1", "Staff")
	_ = f.SetSheetRow("Staff", "A1", &[]any{"Name", "E-mail", "Team"})
	_ = f.SetSheetRow("Staff", "A2", &[]any{"Ada Example", "Ada@example.org", "Sales"})
	_ = f.SetSheetRow("Staff", "A3", &[]any{"Ben Example", "ben@example.org", "Support"})
	_, _ = f.NewSheet("Hidden")
	_ = f.SetSheetRow("Hidden", "A1", &[]any{"Secret"})
	_ = f.SetSheetVisible("Hidden", false)
	if err := f.SaveAs(filepath.Join(dir, "Team.xlsx")); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "~$Team.xlsx"), []byte("lock"), 0o600)
	return dir
}

func TestSpreadsheetReadsAndSaves(t *testing.T) {
	dir := sheetFolder(t)
	s := Spreadsheet{Dir: t.TempDir()}
	conn := map[string]any{"path": dir}
	ctx := context.Background()
	run := func(action string, in map[string]any) map[string]any {
		t.Helper()
		out, err := s.Invoke(ctx, Call{Action: action, Connection: conn, Input: in})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		return out
	}

	files := run("files", nil)
	if files["count"] != 2 {
		t.Fatalf("files: %v", files)
	}
	team := files["files"].([]any)[1].(map[string]any)
	if sheets := team["sheets"].([]any); len(sheets) != 1 || sheets[0].(map[string]any)["rows"] != 2 {
		t.Errorf("the hidden sheet is read, or rows are missing: %v", team)
	}

	rows := run("rows", map[string]any{"file": "Prices.csv", "match": map[string]any{"sku": "c-7"}})
	got := rows["rows"].([]any)
	if len(got) != 1 || got[0].(map[string]any)["row"] != 4 ||
		got[0].(map[string]any)["values"].(map[string]any)["Price"] != "89,00" {
		t.Errorf("rows by match: %v", rows)
	}
	rows = run("rows", map[string]any{"file": "team.xlsx", "search": "support", "columns": []any{"Name"}})
	if got := rows["rows"].([]any); len(got) != 1 || len(got[0].(map[string]any)["values"].(map[string]any)) != 1 {
		t.Errorf("rows by search: %v", rows)
	}

	recs := run("records", nil)
	people := recs["people"].([]any)
	if len(people) != 2 || people[0].(map[string]any)["email"] != "ada@example.org" ||
		people[0].(map[string]any)["name"] != "Ada Example" {
		t.Errorf("people: %v", people)
	}
	if things := recs["things"].([]any); len(things) != 2 || things[1].(map[string]any)["id"] != "Prices.csv/Prices/C-7" {
		t.Errorf("things: %v", things)
	}

	for _, name := range []string{"Out.csv", "Out.xlsx"} {
		saved := run("save", map[string]any{"name": name, "columns": []any{"Name", "Price"},
			"rows": []any{[]any{"Desk lamp", "24,90"}, map[string]any{"Name": "Chair", "Price": "89"}}})
		if saved["rows"] != 2 {
			t.Errorf("save %s: %v", name, saved)
		}
		back := run("rows", map[string]any{"file": name})
		if back["total"] != 2 || back["rows"].([]any)[1].(map[string]any)["values"].(map[string]any)["Name"] != "Chair" {
			t.Errorf("%s read back: %v", name, back)
		}
	}
	if _, err := s.Invoke(ctx, Call{Action: "save", Connection: conn, Input: map[string]any{
		"name": "Out.csv", "columns": []any{"A"}, "rows": []any{}}}); err == nil {
		t.Error("an existing file is replaced without being asked")
	}
	if _, err := s.Invoke(ctx, Call{Action: "rows", Connection: conn, Input: map[string]any{"file": "../x"}}); err == nil {
		t.Error("a file outside the folder is read")
	}
}

func TestSpreadsheetWatchesChanges(t *testing.T) {
	dir := sheetFolder(t)
	s := Spreadsheet{Dir: t.TempDir()}
	conn := map[string]any{"path": dir}
	first, err := s.Invoke(context.Background(), Call{Action: "watch_changed", Connection: conn})
	if err != nil || first["found"] != false || first["first_check"] != true {
		t.Fatalf("first check: %v %v", first, err)
	}
	later := time.Now().Add(time.Hour)
	_ = os.WriteFile(filepath.Join(dir, "Prices.csv"), []byte("Product;Price\nLamp;20\n"), 0o600)
	_ = os.Chtimes(filepath.Join(dir, "Prices.csv"), later, later)
	next, err := s.Invoke(context.Background(), Call{Action: "watch_changed", Connection: conn})
	if err != nil || next["found"] != true || next["count"] != 1 {
		t.Fatalf("after a change: %v %v", next, err)
	}
}

func TestSpreadsheetTestAndColumns(t *testing.T) {
	dir := sheetFolder(t)
	s := Spreadsheet{}
	out, err := s.Test(context.Background(), map[string]any{"path": filepath.Join(dir, "Team.xlsx")})
	if err != nil {
		t.Fatal(err)
	}
	if c := out["counts"].(map[string]any); c["files"] != 1 || c["rows"] != 2 {
		t.Errorf("counts: %v", c)
	}
	for _, c := range out["checks"].([]any) {
		if ok := c.(map[string]any)["ok"]; ok != true {
			t.Errorf("check: %v", c)
		}
	}
	classes, err := s.FieldClasses(context.Background(), map[string]any{"path": dir})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"product", "price", "e-mail", "team"} {
		if _, ok := classes[k]; !ok {
			t.Errorf("column %s is not listed: %v", k, classes)
		}
	}
}
