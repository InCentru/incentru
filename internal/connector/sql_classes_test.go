// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"database/sql"
	"maps"
	"testing"

	_ "modernc.org/sqlite"
)

func TestSQLColumnFields(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT * FROM (
		SELECT 'information_schema' AS s, 'columns' AS t, 'table_name' AS c, 'text' AS k, '' AS d
		UNION ALL SELECT 'public', 'people', 'Email', 'character varying', ''
		UNION ALL SELECT 'public', 'people', 'badge', 'integer', 'Badge number'
		UNION ALL SELECT 'sales', 'orders', 'email', 'text', 'Contact address'
		UNION ALL SELECT 'sales', 'orders', 'badge', 'bigint', 'Other')`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got, err := sqlColumnFields(rows)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]FieldClass{
		"email": {Type: "character varying", Description: "Contact address"},
		"badge": {Type: "integer", Description: "Badge number"},
	}
	if !maps.Equal(got, want) {
		t.Fatalf("got %v", got)
	}
}

func TestSQLColumnQueriesCoverEveryDialect(t *testing.T) {
	for name := range dialects {
		if sqlColumnQueries[name] == "" {
			t.Errorf("no column query for %s", name)
		}
	}
	var _ Classifier = SQL{}
}
