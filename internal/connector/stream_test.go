// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/webdav"
)

// streamed reads a whole list in parts: its rows, the columns, and how many parts there were.
func streamed(t *testing.T, s Streamer, call Call) (rows []map[string]any, columns []any, parts int) {
	t.Helper()
	ok, err := s.Stream(context.Background(), call, func(part map[string]any) error {
		parts++
		columns, _ = part["columns"].([]any)
		for _, r := range part["rows"].([]any) {
			rows = append(rows, r.(map[string]any))
		}
		return nil
	})
	if !ok || err != nil {
		t.Fatalf("streamed %v: %v", ok, err)
	}
	return rows, columns, parts
}

func peopleCSV(n int) string {
	var b strings.Builder
	b.WriteString("Login,Name\n")
	for i := range n {
		fmt.Fprintf(&b, "p%d,Person %d\n", i, i)
	}
	return b.String()
}

func TestStreamReadsAWholeSpreadsheet(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("people.csv", peopleCSV(1234))
	write("old.csv", "Name;City\nJos\xe9;Plain\n\nAna;\u0218") // the second one is UTF-8 inside Windows-1252
	write("empty.csv", "Name,City\n")
	s, conn := Spreadsheet{}, map[string]any{"path": dir}
	rows, cols, parts := streamed(t, s, Call{Action: "rows", Connection: conn, Input: map[string]any{"file": "people.csv", "limit": 5}})
	if len(rows) != 1234 || parts != 3 || !reflect.DeepEqual(cols, []any{"Login", "Name"}) {
		t.Errorf("%d rows in %d parts, columns %v", len(rows), parts, cols)
	}
	if last := rows[1233]; last["row"] != 1235 || last["values"].(map[string]any)["Login"] != "p1233" {
		t.Errorf("last: %v", last)
	}
	rows, _, _ = streamed(t, s, Call{Action: "rows", Connection: conn, Input: map[string]any{"file": "old.csv"}})
	if len(rows) != 2 || rows[0]["values"].(map[string]any)["Name"] != "José" || rows[1]["row"] != 4 {
		t.Errorf("Windows-1252: %v", rows)
	}
	rows, cols, parts = streamed(t, s, Call{Action: "rows", Connection: conn, Input: map[string]any{"file": "empty.csv"}})
	if len(rows) != 0 || parts != 1 || len(cols) != 2 {
		t.Errorf("empty: %v %v in %d parts", rows, cols, parts)
	}
	rows, cols, _ = streamed(t, s, Call{Action: "rows", Connection: conn,
		Input: map[string]any{"file": "people.csv", "match": map[string]any{"login": "P7"}, "columns": []any{"name"}}})
	if len(rows) != 1 || !reflect.DeepEqual(rows[0]["values"], map[string]any{"Name": "Person 7"}) || len(cols) != 1 {
		t.Errorf("picked: %v %v", rows, cols)
	}
	mine := errors.New("enough")
	n := 0
	_, err := s.Stream(context.Background(), Call{Action: "rows", Connection: conn, Input: map[string]any{"file": "people.csv"}},
		func(map[string]any) error { n++; return mine })
	if !errors.Is(err, mine) || n != 1 {
		t.Errorf("stopped after %d: %v", n, err)
	}
	if ok, _ := s.Stream(context.Background(), Call{Action: "files", Connection: conn}, nil); ok {
		t.Error("another action is said to be given in parts")
	}
}

func TestStreamGivesStoredNumbersOfAWorkbook(t *testing.T) {
	b, err := WriteTable("xlsx", []Table{{Name: "People", Columns: []string{"Login", "Points"}, Rows: [][]string{{"ana", "12.5"}, {"0012", "7"}}}})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "p.xlsx"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	rows, _, _ := streamed(t, Spreadsheet{}, Call{Action: "rows", Connection: map[string]any{"path": dir}, Input: map[string]any{"sheet": "people"}})
	if len(rows) != 2 || !reflect.DeepEqual(rows[0]["values"], map[string]any{"Login": "ana", "Points": "12.5"}) ||
		rows[0][StoredKey].(map[string]any)["Points"] != "12.5" {
		t.Errorf("rows: %v", rows)
	}
	if _, err := (Spreadsheet{}).Stream(context.Background(), Call{Action: "rows", Connection: map[string]any{"path": dir},
		Input: map[string]any{"sheet": "Nobody"}}, nil); err == nil || !strings.Contains(err.Error(), "no sheet called Nobody") {
		t.Errorf("another sheet: %v", err)
	}
}

// Every kind of file store gives the same rows, whole and in parts.
func TestReadTableFromEveryFileStore(t *testing.T) {
	dir, text := t.TempDir(), peopleCSV(700)
	if err := os.MkdirAll(filepath.Join(dir, "exports"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "exports", "people.csv"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	dav := httptest.NewServer(&webdav.Handler{Prefix: "/dav", FileSystem: webdav.Dir(dir), LockSystem: webdav.NewMemLS()})
	defer dav.Close()
	s3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/files/site/exports/people.csv" {
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`<Error><Code>NoSuchKey</Code><Message>no such key</Message></Error>`))
			return
		}
		w.Header().Set("ETag", `"x"`)
		http.ServeContent(w, r, "people.csv", time.Now(), strings.NewReader(text))
	}))
	defer s3.Close()
	addr, _ := sftpServer(t, dir)
	for name, conn := range map[string]map[string]any{
		"folder": {"address": dir},
		"webdav": {"address": dav.URL + "/dav/", "username": "alex", "password": "app-pass"},
		"sftp":   {"address": "sftp://" + addr + dir, "username": "files", "password": "secret"},
		"s3":     {"address": "s3://files/site", "endpoint": s3.URL, "region": "eu-central-1", "username": "AKEXAMPLE", "password": "secret"},
	} {
		t.Run(name, func(t *testing.T) {
			f := Files{Dir: t.TempDir()}
			call := Call{Action: "read_table", Connection: conn, Input: map[string]any{"path": "exports/people.csv"}}
			rows, _, parts := streamed(t, f, call)
			if len(rows) != 700 || parts != 2 || rows[699]["values"].(map[string]any)["Name"] != "Person 699" {
				t.Errorf("%d rows in %d parts", len(rows), parts)
			}
			out, err := f.Invoke(context.Background(), call)
			if err != nil || out["total"] != 700 || len(out["rows"].([]any)) != 100 || out["more"] != true {
				t.Errorf("read: %v %v", out["total"], err)
			}
			call.Input = map[string]any{"path": "exports/nobody.csv"}
			if _, err := f.Invoke(context.Background(), call); err == nil || !strings.Contains(err.Error(), "there is no file at exports/nobody.csv") {
				t.Errorf("a file that is not there: %v", err)
			}
		})
	}
	if _, err := (Files{}).Invoke(context.Background(), Call{Action: "read_table", Connection: map[string]any{"address": dir},
		Input: map[string]any{"path": "../secret.csv"}}); err == nil || !strings.Contains(err.Error(), "leaves the connection's folder") {
		t.Errorf("a file outside: %v", err)
	}
}

func TestStreamAgainstDatabases(t *testing.T) {
	raw := os.Getenv("INCENTRU_TEST_SQL")
	if raw == "" {
		t.Skip("INCENTRU_TEST_SQL is not set")
	}
	var conns []map[string]any
	if err := json.Unmarshal([]byte(raw), &conns); err != nil {
		t.Fatal(err)
	}
	for _, conn := range conns {
		t.Run(str(conn["dialect"]), func(t *testing.T) {
			// 1,331 rows from eleven values, without a table.
			eleven := "(SELECT 0 AS n UNION ALL SELECT 1 UNION ALL SELECT 2 UNION ALL SELECT 3 UNION ALL SELECT 4 UNION ALL SELECT 5" +
				" UNION ALL SELECT 6 UNION ALL SELECT 7 UNION ALL SELECT 8 UNION ALL SELECT 9 UNION ALL SELECT 10)"
			query := "SELECT a.n * 121 + b.n * 11 + c.n AS id FROM " + eleven + " a, " + eleven + " b, " + eleven + " c"
			rows, cols, parts := streamed(t, NewSQL(), Call{Action: "query", Connection: conn, Input: map[string]any{"statement": query, "max_rows": 10}})
			if len(rows) != 1331 || parts != 3 || !reflect.DeepEqual(cols, []any{"id"}) {
				t.Errorf("%d rows in %d parts, columns %v", len(rows), parts, cols)
			}
			rows, cols, parts = streamed(t, NewSQL(), Call{Action: "query", Connection: conn, Input: map[string]any{"statement": "SELECT 1 AS id WHERE 1 = 0"}})
			if len(rows) != 0 || parts != 1 || len(cols) != 1 {
				t.Errorf("no rows: %v %v in %d parts", rows, cols, parts)
			}
		})
	}
}
