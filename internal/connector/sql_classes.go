// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"database/sql"
	"strings"
)

// sqlClassesMaxColumns caps how many columns FieldClasses reads.
const sqlClassesMaxColumns = 5000

// sqlColumnQueries list, per dialect, the schema, table, column name, data type and column comment
// of every column. They read the catalogue only, never rows.
var sqlColumnQueries = map[string]string{
	"postgresql": "SELECT table_schema, table_name, column_name, data_type, " +
		"COALESCE(pg_catalog.col_description((quote_ident(table_schema) || '.' || quote_ident(table_name))::regclass::oid, ordinal_position), '') " +
		"FROM information_schema.columns ORDER BY table_schema, table_name, ordinal_position",
	"mysql": "SELECT table_schema, table_name, column_name, data_type, column_comment " +
		"FROM information_schema.columns ORDER BY table_schema, table_name, ordinal_position",
	"sqlserver": "SELECT c.table_schema, c.table_name, c.column_name, c.data_type, " +
		"CAST(COALESCE(ep.value, '') AS nvarchar(4000)) FROM information_schema.columns c " +
		"LEFT JOIN sys.schemas s ON s.name = c.table_schema " +
		"LEFT JOIN sys.tables t ON t.name = c.table_name AND t.schema_id = s.schema_id " +
		"LEFT JOIN sys.columns sc ON sc.object_id = t.object_id AND sc.name = c.column_name " +
		"LEFT JOIN sys.extended_properties ep ON ep.major_id = sc.object_id AND ep.minor_id = sc.column_id " +
		"AND ep.class = 1 AND ep.name = 'MS_Description' " +
		"ORDER BY c.table_schema, c.table_name, c.ordinal_position",
}

// FieldClasses lists the columns the database's catalogue describes, with their data type and
// comment. SQL types say nothing about sensitivity, so no column has a class.
func (s SQL) FieldClasses(ctx context.Context, conn map[string]any) (map[string]FieldClass, error) {
	t, err := s.open(conn)
	if err != nil {
		return nil, err
	}
	defer t.Close()
	query, ok := sqlColumnQueries[t.d.name]
	if !ok {
		return map[string]FieldClass{}, nil
	}
	c, err := t.session(ctx)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	rows, err := c.QueryContext(ctx, query)
	if err != nil {
		return nil, sqlFailure("listing the columns", err)
	}
	defer rows.Close()
	out, err := sqlColumnFields(rows)
	if err != nil {
		return nil, sqlFailure("listing the columns", err)
	}
	return out, nil
}

// sqlColumnFields folds catalogue rows (schema, table, column, type, comment) into one entry per
// lower-case column name. When tables share a column name, the first type and the first
// non-empty comment are kept. System schemas are skipped.
func sqlColumnFields(rows *sql.Rows) (map[string]FieldClass, error) {
	out := map[string]FieldClass{}
	n := 0
	for rows.Next() {
		var schema, table, column, kind string
		var comment sql.NullString
		if err := rows.Scan(&schema, &table, &column, &kind, &comment); err != nil {
			return nil, err
		}
		low := strings.ToLower(schema)
		if systemSchema[low] || strings.HasPrefix(low, "pg_") {
			continue
		}
		if n++; n > sqlClassesMaxColumns {
			break
		}
		name := strings.ToLower(strings.TrimSpace(column))
		if name == "" {
			continue
		}
		f := out[name]
		if f.Type == "" {
			f.Type = kind
		}
		if f.Description == "" {
			f.Description = strings.TrimSpace(comment.String)
		}
		out[name] = f
	}
	return out, rows.Err()
}
