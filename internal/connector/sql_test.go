// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// What is refused before anything reaches a database.
func TestSQLRefusesAChainedStatementAndHiddenParameters(t *testing.T) {
	pg := dialects["postgresql"]
	for _, c := range []struct {
		stmt     string
		params   map[string]any
		readOnly bool
	}{
		{"SELECT 1; DROP TABLE t", nil, false},
		{"SELECT 1; /* c */ DELETE FROM t", nil, false},
		{"SELECT ':name'", map[string]any{"name": "x"}, false},
		{"SELECT 1 -- :name", map[string]any{"name": "x"}, false},
		{"SELECT $$ :name $$", map[string]any{"name": "x"}, false},
		{"DELETE FROM t", nil, true},
		{"SELECT :a", map[string]any{}, false},
		{"SELECT :a", map[string]any{"a": 1, "b": 2}, false},
		{"SELECT :a", map[string]any{"a": map[string]any{"x": 1}}, false},
		{"SELECT 'open", nil, false},
	} {
		if _, _, err := checkStatement(pg, c.stmt, toAny(c.params), c.readOnly); err == nil {
			t.Errorf("accepted %q %v", c.stmt, c.params)
		} else if e, ok := err.(*Error); !ok || e.Code != agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT {
			t.Errorf("%q: %v", c.stmt, err)
		}
	}
}

func toAny(m map[string]any) any {
	if m == nil {
		return nil
	}
	return m
}

func TestSQLRewritesPlaceholdersForEachDialect(t *testing.T) {
	stmt := "SELECT x::text FROM t WHERE a = :a AND b IN :ids AND c = '\\:x'; -- done"
	params := map[string]any{"a": float64(7), "ids": []any{"p", "q"}}
	for name, want := range map[string]string{
		"postgresql": "SELECT x::text FROM t WHERE a = $1 AND b IN ($2, $3) AND c = ':x'; -- done",
		"mysql":      "SELECT x::text FROM t WHERE a = ? AND b IN (?, ?) AND c = ':x'; -- done",
		"sqlserver":  "SELECT x::text FROM t WHERE a = @p1 AND b IN (@p2, @p3) AND c = ':x'; -- done",
	} {
		got, args, err := checkStatement(dialects[name], stmt, params, true)
		if err != nil || got != want || !reflect.DeepEqual(args, []any{int64(7), "p", "q"}) {
			t.Errorf("%s: %q %v %v", name, got, args, err)
		}
	}
}

// Against real databases: INCENTRU_TEST_SQL holds a JSON list of connections, one per dialect.
func TestSQLAgainstDatabases(t *testing.T) {
	raw := os.Getenv("INCENTRU_TEST_SQL")
	if raw == "" {
		t.Skip("INCENTRU_TEST_SQL is not set")
	}
	var conns []map[string]any
	if err := json.Unmarshal([]byte(raw), &conns); err != nil {
		t.Fatal(err)
	}
	for _, conn := range conns {
		t.Run(str(conn["dialect"]), func(t *testing.T) { sqlRoundTrip(t, conn) })
	}
}

func sqlRoundTrip(t *testing.T, conn map[string]any) {
	s, ctx := NewSQL(), context.Background()
	do := func(action string, in map[string]any) map[string]any {
		t.Helper()
		out, err := s.Invoke(ctx, Call{Action: action, Input: in, Connection: conn})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		return out
	}
	refused := func(action string, in map[string]any) *Error {
		t.Helper()
		_, err := s.Invoke(ctx, Call{Action: action, Input: in, Connection: conn})
		e, ok := err.(*Error)
		if !ok {
			t.Fatalf("%s was not refused: %v", action, err)
		}
		return e
	}
	do("execute", map[string]any{"statement": "DROP TABLE IF EXISTS people"})
	do("execute", map[string]any{"statement": "CREATE TABLE people (id INT PRIMARY KEY, " +
		"email VARCHAR(100) UNIQUE, name VARCHAR(100), salary DECIMAL(10,2))"})

	insert := map[string]any{"table": "people", "values": map[string]any{"id": 1, "email": "ann@example.org",
		"name": "Ann", "salary": 1200.5}}
	if str(conn["dialect"]) == "postgresql" {
		insert["returning"] = []any{"id"}
	}
	if out := do("insert_rows", insert); out["affected_rows"] != int64(1) && out["affected_rows"] != 1 {
		t.Fatalf("insert: %v", out)
	}
	do("insert_rows", map[string]any{"table": "people", "values": map[string]any{"id": 2, "email": "bob@example.org", "name": "Bob"}})

	got := do("query", map[string]any{"statement": "SELECT id, name, salary FROM people WHERE email IN :emails ORDER BY id",
		"params": map[string]any{"emails": []any{"ann@example.org", "bob@example.org"}}})
	rows := got["rows"].([]any)
	if len(rows) != 2 || rows[0].(map[string]any)["salary"] != 1200.5 || rows[1].(map[string]any)["salary"] != nil {
		t.Fatalf("query: %v", got)
	}
	if out := do("query", map[string]any{"statement": "SELECT id FROM people", "max_rows": 1}); out["truncated"] != true {
		t.Fatalf("not truncated: %v", out)
	}

	do("update_rows", map[string]any{"table": "people", "values": map[string]any{"name": "Robert"}, "where": map[string]any{"id": 2}})
	do("upsert_rows", map[string]any{"table": "people", "values": map[string]any{"id": 1, "email": "ann@example.org", "name": "Ann Lee"},
		"conflict_on": []any{"id"}})
	do("upsert_rows", map[string]any{"table": "people", "values": map[string]any{"id": 3, "email": "cy@example.org", "name": "Cy"},
		"conflict_on": []any{"id"}})
	got = do("query", map[string]any{"statement": "SELECT name FROM people ORDER BY id"})
	var names []any
	for _, r := range got["rows"].([]any) {
		names = append(names, r.(map[string]any)["name"])
	}
	if !reflect.DeepEqual(names, []any{"Ann Lee", "Robert", "Cy"}) {
		t.Fatalf("after update and upserts: %v", names)
	}

	if e := refused("delete_rows", map[string]any{"table": "people"}); e.Code != agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT {
		t.Fatalf("a delete without where: %v", e)
	}
	if e := refused("insert_rows", map[string]any{"table": "people", "values": map[string]any{"id; DROP TABLE people": 1}}); e.Code != agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT {
		t.Fatalf("a hostile column name: %v", e)
	}
	if e := refused("insert_rows", map[string]any{"table": "people", "values": map[string]any{"id": 1, "email": "x@example.org"}}); e.Code != agentv2.ErrorCode_ERROR_CODE_CONFLICT {
		t.Fatalf("a duplicate key: %v", e)
	}
	if str(conn["dialect"]) == "postgresql" {
		// A data-modifying CTE starts with WITH: the read-only transaction refuses it.
		refused("query", map[string]any{"statement": "WITH x AS (DELETE FROM people RETURNING *) SELECT * FROM x"})
	}
	do("delete_rows", map[string]any{"table": "people", "where": map[string]any{"id": 3}})
	if out := do("query", map[string]any{"statement": "SELECT COUNT(*) AS n FROM people"}); out["rows"].([]any)[0].(map[string]any)["n"] != int64(2) {
		t.Fatalf("count: %v", out)
	}

	if out, err := s.Test(ctx, conn); err != nil || out["ok"] != true {
		t.Fatalf("test: %v %v", out, err)
	}
	disc, err := s.Discover(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, tb := range disc["tables"].([]any) {
		m := tb.(map[string]any)
		if m["name"] == "people" && reflect.DeepEqual(m["primary_key"], []string{"id"}) && len(m["columns"].([]any)) == 4 {
			found = true
		}
	}
	if !found {
		t.Fatalf("discovery lacks people: %v", disc["tables"])
	}
	do("execute", map[string]any{"statement": "DROP TABLE people"})
}

func TestSQLChecksNameTheDatabaseAndTheAccount(t *testing.T) {
	checks := sqlChecks(map[string]any{"user": "reporting", "database": "sales"}, "postgresql", "16.2")
	reach, in := checks[0].(map[string]any), checks[1].(map[string]any)
	if len(checks) != 2 || reach["title"] != "Reached the database" || reach["detail"] != "postgresql 16.2" ||
		in["title"] != "Signed in as reporting" || in["detail"] != "sales" {
		t.Fatalf("checks: %v", checks)
	}
	if got := sqlChecks(map[string]any{}, "mysql", "8.0"); len(got) != 1 {
		t.Fatalf("checks: %v", got)
	}
}
