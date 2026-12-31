// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package files

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/secrets"
)

func newStore(t testing.TB) *Store {
	t.Helper()
	key, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	return New(t.TempDir(), key)
}

func add(t *testing.T, s *Store, name, content string) File {
	t.Helper()
	f, err := s.Add(t.Context(), name, strings.NewReader(content), Options{})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return f
}

// cells are the rows of the first sheet, each as its cells joined with "|".
func cells(t *testing.T, s *Store, f File) []string {
	t.Helper()
	var out []string
	if err := s.Rows(f, 0, func(part []Row) error {
		for _, r := range part {
			out = append(out, strings.Join(r.Cells, "|"))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func columns(f File) string {
	var out []string
	for _, c := range f.Sheets[0].Columns {
		out = append(out, c.Name)
	}
	return strings.Join(out, "|")
}

func TestReadsEachFormat(t *testing.T) {
	book, err := connector.WriteTable("xlsx", []connector.Table{{Name: "People", Columns: []string{"Email", "City"},
		Rows: [][]string{{"ann@example.org", "Oslo"}, {"bob@example.org", "Rome"}}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, content, columns string }{
		{"list.csv", "Email,City\nann@example.org,Oslo\nbob@example.org,Rome\n", "Email|City"},
		{"list.csv", "\ufeffEmail;City\r\nann@example.org;Oslo\r\n\r\nbob@example.org;Rome\r\n", "Email|City"},
		{"list.tsv", "Email\tCity\nann@example.org\tOslo\nbob@example.org\tRome\n", "Email|City"},
		{"list.txt", "Email,City\nann@example.org,Oslo\nbob@example.org,Rome\n", "Email|City"},
		{"list.xlsx", string(book), "Email|City"},
		{"list.json", `[{"Email":"ann@example.org","City":"Oslo"},{"Email":"bob@example.org","City":"Rome"}]`, "Email|City"},
		{"list.json", `{"total":2,"people":[{"Email":"ann@example.org","City":"Oslo"},{"Email":"bob@example.org","City":"Rome"}]}`, "Email|City"},
		{"list.jsonl", "{\"Email\":\"ann@example.org\",\"City\":\"Oslo\"}\n{\"Email\":\"bob@example.org\",\"City\":\"Rome\"}\n", "Email|City"},
	} {
		s := newStore(t)
		f := add(t, s, c.name, c.content)
		if got := cells(t, s, f); columns(f) != c.columns || !slices.Equal(got, []string{"ann@example.org|Oslo", "bob@example.org|Rome"}) {
			t.Errorf("%s %q: columns %s, rows %q", c.name, c.content[:min(30, len(c.content))], columns(f), got)
		}
	}
}

func TestReadsWindowsText(t *testing.T) {
	s := newStore(t)
	f := add(t, s, "list.csv", "Name,City\nZo\xeb,Malm\xf6\n")
	if got := cells(t, s, f); len(got) != 1 || got[0] != "Zoë|Malmö" {
		t.Fatalf("%q", got)
	}
}

func TestAPlainListOfLinesHasOneColumn(t *testing.T) {
	s := newStore(t)
	f := add(t, s, "list.txt", "ann@example.org\nbob@example.org\n")
	if got := cells(t, s, f); len(f.Sheets[0].Columns) != 1 || len(got) != 2 {
		t.Fatalf("%s: %q", columns(f), got)
	}
}

// A first row that holds a person's address is a person, not the names of the columns, which AI tools read.
func TestAFirstRowWithDataIsNoHeader(t *testing.T) {
	s := newStore(t)
	f := add(t, s, "list.csv", "ann@example.org,Ann Lee\nbob@example.org,Bob Ray\n")
	if strings.Contains(columns(f), "ann") || !f.Sheets[0].NoHeader || f.Sheets[0].Rows != 2 {
		t.Fatalf("columns %s, %+v", columns(f), f.Sheets[0])
	}
	f, err := s.Add(t.Context(), "names.csv", strings.NewReader("Ann Lee,Oslo\nBob Ray,Rome\n"), Options{NoHeader: true})
	if err != nil || strings.Contains(columns(f), "Ann") || f.Sheets[0].Rows != 2 {
		t.Fatalf("%v: columns %s", err, columns(f))
	}
}

// AI tools read the names of files, sheets and columns, so none keeps an address that stands in it.
func TestNoNameHasAnAddressInIt(t *testing.T) {
	s := newStore(t)
	for name, content := range map[string]string{
		"for ann@example.org.csv":  "Made for ann@example.org,\nName,Plan\nAnn Lee,full\n",
		"for ann@example.org.json": `[{"note by ann@example.org": "x", "by ann@example.org": {"plan": "full"}}]`,
	} {
		f := add(t, s, name, content)
		if text := f.Name + f.Sheets[0].Name + columns(f); strings.Contains(text, "ann@") {
			t.Errorf("%s: %s", name, text)
		}
	}
}

// Sheets whose rows fill whole parts end where they end.
func TestSheetsStayApart(t *testing.T) {
	var sheets []connector.Table
	for _, name := range []string{"First", "Second"} {
		sheet := connector.Table{Name: name, Columns: []string{"Id"}}
		for i := range 2 * connector.StreamRows {
			sheet.Rows = append(sheet.Rows, []string{fmt.Sprintf("%s-%d", name, i)})
		}
		sheets = append(sheets, sheet)
	}
	book, err := connector.WriteTable("xlsx", sheets)
	if err != nil {
		t.Fatal(err)
	}
	f := add(t, newStore(t), "book.xlsx", string(book))
	if len(f.Sheets) != 2 {
		t.Fatalf("%d sheets", len(f.Sheets))
	}
	for i, sh := range f.Sheets {
		if sh.Name != sheets[i].Name || sh.Rows != 2*connector.StreamRows || sh.Columns[0].Different != sh.Rows {
			t.Errorf("sheet %d: %s, %d rows, %d different", i, sh.Name, sh.Rows, sh.Columns[0].Different)
		}
	}
}

func TestLimitsRefuseTheWholeFile(t *testing.T) {
	wide := strings.Repeat("a,", MaxColumns+1) + "a\n1\n"
	long := "id\n" + strings.Repeat("1\n", MaxRows+1)
	for name, content := range map[string]string{"wide.csv": wide, "long.csv": long, "big.csv": "id\n" + strings.Repeat("x", MaxBytes+1),
		"a.pdf": "x", "empty.csv": "", "broken.json": `[{"a":`, "broken.xlsx": "not a workbook", "text.json": `"hello"`} {
		s := newStore(t)
		_, err := s.Add(t.Context(), name, strings.NewReader(content), Options{})
		var said *InputError
		if !errors.As(err, &said) {
			t.Errorf("%s: %v", name, err)
		}
		if all, _ := s.List(); len(all) != 0 {
			t.Errorf("%s: %d files kept", name, len(all))
		}
		if left, _ := os.ReadDir(filepath.Join(s.State, Dir)); slices.ContainsFunc(left, func(e fs.DirEntry) bool { return e.IsDir() }) {
			t.Errorf("%s left something behind", name)
		}
	}
}

func TestFilesAreSealedAndGoAfterADay(t *testing.T) {
	s := newStore(t)
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	f := add(t, s, "secretlist.csv", "Email,Room\nann@example.org,Blue\n")
	err := filepath.WalkDir(filepath.Join(s.State, Dir), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		for _, word := range []string{"ann@", "Blue", "secretlist", "Room"} {
			if bytes.Contains(b, []byte(word)) {
				t.Errorf("%s holds %q", path, word)
			}
		}
		if info, _ := d.Info(); info.Mode().Perm() != 0o600 {
			t.Errorf("%s has mode %v", path, info.Mode())
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(Keep - time.Minute)
	if _, err := s.Get(f.Name); err != nil {
		t.Fatalf("gone too early: %v", err)
	}
	now = now.Add(2 * time.Minute)
	if _, err := s.Get(f.Name); !errors.Is(err, ErrNotFound) {
		t.Fatalf("still there: %v", err)
	}
	if _, err := os.Stat(s.dir(f.ID)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("its rows are still on the disk: %v", err)
	}
}

func TestTwoFilesWithOneNameStayApart(t *testing.T) {
	s := newStore(t)
	a, b := add(t, s, "list.csv", "A\n1\n"), add(t, s, "list.csv", "A\n2\n")
	if a.Name == b.Name {
		t.Fatalf("both are called %s", a.Name)
	}
	if err := s.Remove(a.Name); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get(b.Name); err != nil || got.ID != b.ID {
		t.Fatalf("%v %v", got, err)
	}
}

func TestMaskingFollowsWhatAColumnHolds(t *testing.T) {
	s := newStore(t)
	var b strings.Builder
	b.WriteString("Contact,Plan,Note\n")
	for i := range 40 {
		fmt.Fprintf(&b, "person%d@example.org,%s,\n", i, []string{"basic", "full"}[i%2])
	}
	f := add(t, s, "list.csv", b.String())
	rule := func(column string) string {
		all, err := s.List()
		if err != nil {
			t.Fatal(err)
		}
		// Applied twice, as it is when the settings are read again.
		ms := Masking(Masking(masking.Default(""), all), all)
		return ms.Rule(column, f.ConnID())
	}
	if got := rule("Contact"); got == masking.Real {
		t.Fatalf("a column of addresses is shown: %s", got)
	}
	if err := s.Show(f.Name, "contact", true); err != nil {
		t.Fatal(err)
	}
	if got := rule("Contact"); got != masking.Real {
		t.Fatalf("a shown column is hidden: %s", got)
	}
	if err := s.Show(f.Name, "contact", false); err != nil {
		t.Fatal(err)
	}
	if got := rule("Contact"); got == masking.Real {
		t.Fatal("a column hidden again is shown")
	}
	if err := s.Show(f.Name, "nope", true); !errors.Is(err, ErrNoColumn) {
		t.Fatal(err)
	}
}

func TestALargeFileTakesLittleMemory(t *testing.T) {
	if testing.Short() {
		t.Skip("reads a large file")
	}
	var b strings.Builder
	b.WriteString("Email,Name,City,Plan,Amount\n")
	for i := range largeRows {
		fmt.Fprintf(&b, "person%d@example.org,Person %d,City %d,plan %d,%d.50\n", i, i, i%500, i%4, i)
	}
	s := newStore(t)
	var before, now runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	start, top := time.Now(), uint64(0)
	f, err := s.Add(t.Context(), "large.csv", strings.NewReader(b.String()), Options{})
	if err != nil {
		t.Fatal(err)
	}
	took := time.Since(start)
	rows := 0
	if err := s.Rows(f, 0, func(part []Row) error {
		rows += len(part)
		if rows%5_000 == 0 {
			runtime.GC()
			runtime.ReadMemStats(&now)
			top = max(top, now.HeapAlloc)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	grown := int64(top) - int64(before.HeapAlloc)
	t.Logf("%d rows read in %v, %d MB more memory while going through them", rows, took, grown>>20)
	if rows != largeRows || grown > 64<<20 {
		t.Fatalf("%d rows, %d bytes", rows, grown)
	}
	if c := f.Sheets[0].Columns; c[0].Different != largeRows || c[2].Different != 500 {
		t.Fatalf("different: %d, %d", c[0].Different, c[2].Different)
	}
}

func TestStoppingAReplacementKeepsTheOriginalFile(t *testing.T) {
	s := newStore(t)
	f, err := s.Add(t.Context(), "list.csv", strings.NewReader("colour\nblue\n"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.Add(ctx, "list.csv", strings.NewReader("colour\nred\n"), Options{Replace: f.ID}); err == nil {
		t.Fatal("cancelled read succeeded")
	}
	all, err := s.List()
	if err != nil || len(all) != 1 || all[0].ID != f.ID {
		t.Fatalf("files after cancellation: %+v %v", all, err)
	}
}
