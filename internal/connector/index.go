// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
)

// IndexList is one list of an index section, in the form ListIndex runs: a read action, its
// input, where the rows are, how to page, and the CEL value of each mapped field.
type IndexList struct {
	Action string
	Input  map[string]string
	Rows   string
	Next   *contract.IndexNext
	Since  *contract.IndexSince
	Fields map[string]string
}

// IndexPeople, IndexGroups, IndexMembers and IndexRecords return a section's lists in the form
// ListIndex runs. A members list maps one field, "member".
func IndexPeople(x *contract.Index) *IndexList {
	if x == nil || x.People == nil {
		return nil
	}
	p := x.People
	return &IndexList{p.Action, p.Input, p.Rows, p.Next, p.Since, p.Fields}
}

func IndexGroups(x *contract.Index) *IndexList {
	if x == nil || x.Groups == nil {
		return nil
	}
	g := x.Groups
	return &IndexList{g.Action, g.Input, g.Rows, g.Next, nil, g.Fields}
}

func IndexMembers(x *contract.Index) *IndexList {
	if x == nil || x.Groups == nil || x.Groups.Members == nil {
		return nil
	}
	m := x.Groups.Members
	return &IndexList{m.Action, m.Input, m.Rows, m.Next, nil, map[string]string{"member": m.Member}}
}

func IndexRecords(r contract.IndexRecords) *IndexList {
	return &IndexList{r.Action, r.Input, r.Rows, r.Next, r.Since, r.Fields}
}

// CheckIndex compiles every expression of an index section, and returns the first that does
// not compile.
func CheckIndex(x *contract.Index) error {
	if x == nil {
		return nil
	}
	lists := []*IndexList{IndexPeople(x), IndexGroups(x), IndexMembers(x)}
	for _, r := range x.Records {
		lists = append(lists, IndexRecords(r))
	}
	for _, l := range lists {
		if l == nil {
			continue
		}
		exprs := []string{l.Rows}
		if l.Next != nil {
			exprs = append(exprs, l.Next.Value)
		}
		for _, k := range slices.Sorted(maps.Keys(l.Input)) {
			exprs = append(exprs, l.Input[k])
		}
		for _, k := range slices.Sorted(maps.Keys(l.Fields)) {
			exprs = append(exprs, l.Fields[k])
		}
		for _, e := range exprs {
			if strings.TrimSpace(e) == "" {
				continue
			}
			if _, err := program(e); err != nil {
				return fmt.Errorf("index: action %s: %q does not compile: %w", l.Action, e, err)
			}
		}
	}
	return nil
}

// IndexRead runs a read action of the connection and returns its output.
type IndexRead func(ctx context.Context, action string, input map[string]any) (map[string]any, error)

// MaxIndexPages bounds how many pages one list reads, so a target that always answers with a
// next page cannot keep a refresh going.
const MaxIndexPages = 10_000

// ListIndex reads every page of l and hands the mapped rows of each page to page, which returns
// false to stop. conn is the connection's settings, without secrets; group is bound for a
// members list; since, when not zero and l can list changes only, asks for entries changed
// after it.
func ListIndex(ctx context.Context, l *IndexList, conn, group map[string]any, since time.Time, read IndexRead,
	page func(rows []map[string]any) bool) error {
	if conn == nil {
		conn = map[string]any{}
	}
	act := map[string]any{"conn": conn}
	if group != nil {
		act["group"] = group
	}
	input := map[string]any{}
	for k, e := range l.Input {
		v, err := evaluate(e, act)
		if err != nil {
			return fmt.Errorf("index: input %s: %w", k, err)
		}
		input[k] = v
	}
	if !since.IsZero() && l.Since != nil {
		input[l.Since.Input] = sinceValue(since, l.Since.Format)
	}
	seen := map[string]bool{}
	for n := 0; n < MaxIndexPages; n++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		out, err := read(ctx, l.Action, input)
		if err != nil {
			return err
		}
		rowsV, err := evaluate(l.Rows, map[string]any{"conn": conn, "out": out})
		if err != nil {
			return fmt.Errorf("index: rows: %w", err)
		}
		list, _ := rowsV.([]any)
		if rowsV != nil && list == nil {
			return errors.New("index: rows is not a list")
		}
		mapped := make([]map[string]any, 0, len(list))
		for _, row := range list {
			e, err := MapIndexRow(l.Fields, conn, row)
			if err != nil {
				return err
			}
			mapped = append(mapped, e)
		}
		if !page(mapped) || l.Next == nil {
			return nil
		}
		next, err := evaluate(l.Next.Value, map[string]any{"conn": conn, "out": out})
		if err != nil {
			return fmt.Errorf("index: next: %w", err)
		}
		token := indexText(next)
		if token == "" || seen[token] || len(list) == 0 {
			return nil
		}
		seen[token] = true
		input[l.Next.Input] = next
	}
	return nil
}

// MapIndexRow evaluates each field of fields with row bound. A field whose value is null or
// fails to evaluate on this row is left out, so one odd row does not stop the list.
func MapIndexRow(fields map[string]string, conn map[string]any, row any) (map[string]any, error) {
	act := map[string]any{"conn": conn, "row": row}
	out := make(map[string]any, len(fields))
	for k, e := range fields {
		v, err := evaluate(e, act)
		if err != nil {
			if _, cerr := program(e); cerr != nil {
				return nil, fmt.Errorf("index: field %s: %w", k, cerr)
			}
			continue
		}
		if v != nil {
			out[k] = v
		}
	}
	return out, nil
}

func sinceValue(t time.Time, format string) any {
	switch format {
	case "unix":
		return strconv.FormatInt(t.Unix(), 10)
	case "unix_ms":
		return strconv.FormatInt(t.UnixMilli(), 10)
	}
	return t.UTC().Format(time.RFC3339)
}

func indexText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}
