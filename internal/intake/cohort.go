// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"sort"
	"strings"
)

// Cohort applies mode cohort to a finished cohort query's exposed outputs, {name: value}: it
// finds the rows, renames their columns by spec.ColumnMap, and prepares each row on its own. A
// row that does not prepare keeps its place with Err set; it is never a repeat, and no other row
// is a repeat of it. No rows at all is an empty result, not a failure.
//
// The failure messages name outputs, columns and value types, never values.
func Cohort(spec Spec, outputs map[string]any) ([]Prepared, error) {
	found, err := cohortRows(outputs)
	if err != nil {
		return nil, err
	}
	if found, err = applyColumnMap(found, spec.ColumnMap); err != nil {
		return nil, err
	}
	if len(found) > MaxRows {
		return nil, fail("the cohort query returned %d rows, over the %d cap — narrow it, or split the batch", len(found), MaxRows)
	}
	out := make([]Prepared, len(found))
	if len(found) == 0 {
		return out, nil
	}
	first := map[string]int{}
	for i, row := range ShapeRows(spec.Inputs, found, spec.Presets) {
		p, err := prepare(spec, row)
		if err != nil {
			out[i] = Prepared{Err: Message(err), DuplicateOf: -1}
			continue
		}
		if seen, ok := first[string(p.Canonical)]; ok {
			p.DuplicateOf = seen
		} else {
			first[string(p.Canonical)] = i
		}
		out[i] = p
	}
	return out, nil
}

// cohortRows is bulk_runs.extract_cohort_rows: the list under `rows`, or else the one output that
// is a list. Every item must be an object.
func cohortRows(outputs map[string]any) ([]map[string]any, error) {
	name := "rows"
	list, ok := outputs[name].([]any)
	if !ok {
		var lists []string
		for k, v := range outputs {
			if _, isList := v.([]any); isList {
				lists = append(lists, k)
			}
		}
		if len(lists) != 1 {
			exposed := make([]string, 0, len(outputs))
			for k := range outputs {
				exposed = append(exposed, k)
			}
			sort.Strings(exposed)
			what := strings.Join(exposed, ", ")
			if what == "" {
				what = "nothing"
			}
			return nil, fail("the cohort query exposed %s — expose exactly one list of rows (name it `rows` if it exposes more than one list)", what)
		}
		name = lists[0]
		list = outputs[name].([]any)
	}
	rows := make([]map[string]any, len(list))
	for i, item := range list {
		obj, ok := item.(map[string]any)
		if !ok {
			return nil, fail("`%s` item %d is a %s, not an object — a cohort row must be an object whose keys map to the workflow's inputs", name, i, pyType(item))
		}
		rows[i] = obj
	}
	return rows, nil
}

// applyColumnMap is bulk_runs.apply_column_map: with a map, each row becomes {input: row[column]}
// for every entry, after checking that the first row has every mapped column.
func applyColumnMap(rows []map[string]any, columnMap map[string]string) ([]map[string]any, error) {
	if len(columnMap) == 0 {
		return rows, nil
	}
	inputs := make([]string, 0, len(columnMap))
	for input := range columnMap {
		inputs = append(inputs, input)
	}
	sort.Strings(inputs)
	if len(rows) > 0 {
		var missing []string
		for _, input := range inputs {
			if _, ok := rows[0][columnMap[input]]; !ok {
				missing = append(missing, columnMap[input])
			}
		}
		if len(missing) > 0 {
			sort.Strings(missing)
			have := make([]string, 0, len(rows[0]))
			for k := range rows[0] {
				have = append(have, k)
			}
			returns := unknownKeys(have)
			if returns == "" {
				returns = "no columns at all"
			}
			return nil, fail("the cohort query does not return %s — it returns %s", strings.Join(missing, ", "), returns)
		}
	}
	out := make([]map[string]any, len(rows))
	for i, row := range rows {
		renamed := make(map[string]any, len(inputs))
		for _, input := range inputs {
			renamed[input] = row[columnMap[input]]
		}
		out[i] = renamed
	}
	return out, nil
}

// pyType is the Python type name of a decoded JSON value, as the control plane's messages give
// it. An integer too large for int64 decodes as a float and is named "float".
func pyType(v any) string {
	switch v.(type) {
	case nil:
		return "NoneType"
	case bool:
		return "bool"
	case int64:
		return "int"
	case float64:
		return "float"
	case string:
		return "str"
	case []any:
		return "list"
	}
	return "dict"
}
