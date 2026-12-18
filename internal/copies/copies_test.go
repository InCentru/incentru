// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package copies

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/secrets"
)

var people = []Word{
	{Text: "Ana Popescu", Person: 1, Kind: "name"},
	{Text: "ana.popescu@example.org", Person: 1, Kind: "email"},
	{Text: "apopescu", Person: 1, Kind: "name"},
	{Text: "Ion Marin", Person: 2, Kind: "name"},
}

func testStore(t *testing.T) *Store {
	t.Helper()
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	return NewStore(t.TempDir(), env)
}

func TestScanAndPutBack(t *testing.T) {
	text := "Ana Popescu (apopescu, ana.popescu@example.org) asked Ion Marin to call +40 721 234 567 " +
		"about IBAN RO49 AAAA 1B31 0075 9384 0000 and CNP 1960308123457 on 2026-12-18 from 192.168.0.12; " +
		"also write to guest@example.net."
	tab := masking.NewTable()
	got := NewScanner(people).Scan(text, tab)
	for _, real := range []string{"Ana", "apopescu", "Ion", "721", "RO49", "1960308", "guest@"} {
		if strings.Contains(got, real) {
			t.Fatalf("%q still in %q", real, got)
		}
	}
	if !strings.Contains(got, "2026-12-18") || !strings.Contains(got, "192.168.0.12") {
		t.Fatalf("date or address replaced: %q", got)
	}
	back, filled, unknown := NamesBack(got, tab.Map())
	if back != text || filled == 0 || len(unknown) != 0 {
		t.Fatalf("back %q, filled %d, unknown %v", back, filled, unknown)
	}
}

func TestNamesBackIsTolerant(t *testing.T) {
	table := map[string]any{"[name 1]": "Ana Popescu", "[email 2]": "ana@example.org"}
	got, filled, unknown := NamesBack(`Hi [Name 1], [name1] and \[ name 1 \] wrote to [EMAIL 2] and [name 7], not name 1.`, table)
	want := `Hi Ana Popescu, Ana Popescu and Ana Popescu wrote to ana@example.org and [name 7], not name 1.`
	if got != want || filled != 4 || len(unknown) != 1 || unknown[0] != "[name 7]" {
		t.Fatalf("got %q, filled %d, unknown %v", got, filled, unknown)
	}
}

func personSheet(t *testing.T) (*Sheet, *Masker) {
	t.Helper()
	s := masking.Default("")
	s.Level = masking.Real
	m := NewMasker(s, NewScanner(people))
	cells := m.Record(map[string]any{"name": "Ana Popescu", "email": "ana.popescu@example.org",
		"status": "active", "password": "x"}, "c1")
	return &Sheet{Title: "Person " + m.Text("Ana Popescu"), Sections: []Section{{
		Title:   "Accounts",
		Columns: []string{"Name", "Email", "Status", "Password"},
		Rows:    [][]string{{cells["name"], cells["email"], cells["status"], cells["password"]}},
	}, {
		Title:   "Lately",
		Columns: []string{"What"},
		Rows:    [][]string{{m.Text("Ion Marin added Ana Popescu to Finance")}},
	}}}, m
}

func TestStoreKeepsNoNameInTheClear(t *testing.T) {
	st := testStore(t)
	sheet, m := personSheet(t)
	c := &Copy{Title: "Ana Popescu", Kind: KindPage, Table: m.Map(), Sheet: sheet, Replaced: sheet.Replaced()}
	if err := st.Save(c); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(st.State, Dir, c.ID))
	if err != nil || strings.Contains(string(raw), "Popescu") {
		t.Fatalf("file %q, %v", raw, err)
	}
	list, err := st.List()
	if err != nil || len(list) != 1 || list[0].Title != "Ana Popescu" || list[0].Table["[name 1]"] != "Ana Popescu" {
		t.Fatalf("list %+v, %v", list, err)
	}
	if err := st.Delete(c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Load(c.ID); err != ErrNotFound {
		t.Fatalf("after delete: %v", err)
	}
}

func TestFilesOpenBack(t *testing.T) {
	for _, format := range []string{CSV, XLSX} {
		t.Run(format, func(t *testing.T) {
			sheet, m := personSheet(t)
			if sheet.Sections[0].Rows[0][3] != LeftOut || sheet.Sections[0].Rows[0][2] != "active" {
				t.Fatalf("row %v", sheet.Sections[0].Rows[0])
			}
			c := &Copy{ID: NewID(), Table: m.Map(), Sheet: sheet}
			b, err := File(format, sheet, c.ID, Labels{})
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(b), "Popescu") {
				t.Fatal("a real name is in the file")
			}
			// No hash recorded: found by its id, or by its stand-ins.
			o, err := Open(b, []*Copy{c})
			if err != nil {
				t.Fatal(err)
			}
			if o.Copy != c || o.Back.Sections[0].Rows[0][0] != "Ana Popescu" || len(o.Unknown) != 0 {
				t.Fatalf("opened %+v", o.Back)
			}
			if got := o.Back.Sections[1].Rows[0][0]; got != "Ion Marin added Ana Popescu to Finance" {
				t.Fatalf("lately %q", got)
			}
		})
	}
}

func TestPDFHoldsItsID(t *testing.T) {
	sheet, m := personSheet(t)
	c := &Copy{ID: NewID(), Table: m.Map(), Sheet: sheet}
	b, err := File(PDF, sheet, c.ID, Labels{Footer: "Some details in this copy are replaced.", Page: "Page %d of %d"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "Popescu") || pdfID(b) != c.ID {
		t.Fatalf("id %q", pdfID(b))
	}
	o, err := Open(b, []*Copy{c})
	if err != nil || o.Back.Sections[0].Rows[0][0] != "Ana Popescu" {
		t.Fatalf("open: %v", err)
	}
}

func TestOlderCopyIsFound(t *testing.T) {
	older := &Copy{ID: NewID(), Table: map[string]any{"[name 1]": "Ana Popescu", "[name 2]": "Ion Marin"}}
	newer := &Copy{ID: NewID(), Table: map[string]any{"[name 1]": "Maria Ilie"}}
	b := []byte("Name,Note\n[name 1],ok\n[name 2],called back\n")
	o, err := Open(b, []*Copy{newer, older})
	if err != nil || o.Copy != older || o.Back.Sections[0].Rows[1][0] != "Ion Marin" {
		t.Fatalf("open %+v, %v", o, err)
	}
	if _, err := Open([]byte("Name\n[name 9]\n"), []*Copy{newer, older}); err != ErrNoCopy {
		t.Fatalf("unknown file: %v", err)
	}
}
