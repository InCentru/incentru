// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestReadTablesKeepsStoredNumbersApart(t *testing.T) {
	f := excelize.NewFile()
	long := strings.Repeat("x", 5000)
	for cell, v := range map[string]any{"A1": "Name", "B1": "Price", "C1": "Day", "D1": "Code",
		"A3": long, "B3": 1234.5, "C3": 46000, "D3": "007", "A4": "Mug", "B4": "1.234", "D4": 4071234567890, "B5": 1.234} {
		if err := f.SetCellValue("Sheet1", cell, v); err != nil {
			t.Fatal(err)
		}
	}
	price, _ := f.NewStyle(&excelize.Style{NumFmt: 4})
	day, _ := f.NewStyle(&excelize.Style{NumFmt: 14})
	_ = f.SetCellStyle("Sheet1", "B3", "B3", price)
	_ = f.SetCellStyle("Sheet1", "C3", "C3", day)
	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	ts, err := ReadTables("list.xlsx", buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	x := ts[0]
	if x.Rows[0][0] != long || x.Rows[0][1] != "1,234.50" || x.Raw[0][1] != "1234.5" || x.Raw[0][2] != "46000" {
		t.Errorf("first row: %q %q", x.Rows[0][1:], x.Raw[0][1:])
	}
	// The text 1.234 is not the number 1.234.
	if x.Raw[1][1] != "" || x.Raw[2][1] != "1.234" || x.Raw[1][3] != "4071234567890" {
		t.Errorf("raw: %q", x.Raw)
	}
	if x.Numbers[0] != 3 {
		t.Errorf("numbers: %v", x.Numbers)
	}
}

func TestWriteTableKeepsCodesAsText(t *testing.T) {
	b, err := WriteTable("xlsx", []Table{{Name: "List", Columns: []string{"A", "B", "C", "D"}, Rows: [][]string{{"12.5", "007", "4071234567890", "1.50"}}}})
	if err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(strings.NewReader(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	for cell, want := range map[string]excelize.CellType{"A2": excelize.CellTypeUnset, "B2": excelize.CellTypeSharedString,
		"C2": excelize.CellTypeSharedString, "D2": excelize.CellTypeSharedString} {
		if got, _ := f.GetCellType("List", cell); got != want {
			t.Errorf("%s: type %v, want %v", cell, got, want)
		}
	}
}
