// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"cmp"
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

// CheckIndex compiles every expression of an index section, and returns the first that does
// not compile.
func CheckIndex(x *contract.Index) error {
	if x == nil {
		return nil
	}
	for _, k := range x.Kinds {
		exprs := []string{k.Rows}
		if k.Next != nil {
			exprs = append(exprs, k.Next.Value)
		}
		if f := k.Find; f != nil {
			exprs = append(exprs, f.Rows)
			for _, key := range slices.Sorted(maps.Keys(f.Input)) {
				exprs = append(exprs, f.Input[key])
			}
		}
		if k.Partial != "" {
			exprs = append(exprs, k.Partial)
		}
		for _, key := range slices.Sorted(maps.Keys(k.Input)) {
			exprs = append(exprs, k.Input[key])
		}
		for _, key := range slices.Sorted(maps.Keys(k.Fields)) {
			exprs = append(exprs, k.Fields[key])
		}
		sets := slices.Collect(maps.Values(k.Set))
		for _, f := range k.Facts {
			exprs = append(exprs, f.Value)
			if f.Set != nil {
				sets = append(sets, *f.Set)
			}
		}
		for _, s := range sets {
			exprs = slices.AppendSeq(exprs, maps.Values(s.Input))
		}
		for _, l := range k.Links {
			exprs = append(exprs, l.Value)
		}
		if m := k.Members; m != nil {
			exprs = append(exprs, m.Rows, m.Member)
			if m.Next != nil {
				exprs = append(exprs, m.Next.Value)
			}
			for _, key := range slices.Sorted(maps.Keys(m.Input)) {
				exprs = append(exprs, m.Input[key])
			}
		}
		for _, e := range exprs {
			if strings.TrimSpace(e) == "" {
				continue
			}
			if _, err := program(e); err != nil {
				return fmt.Errorf("index: %s: %q does not compile: %w", k.Kind, e, err)
			}
		}
	}
	return nil
}

// IndexRead runs a read action of the connection and returns its output.
type IndexRead func(ctx context.Context, action string, input map[string]any) (map[string]any, error)

// IndexRow is one listed thing: its standard fields, and its facts and links in the kind's
// order. A fact's value is text; a link's is the list of ids, emails or logins it points at.
type IndexRow struct {
	Fields map[string]any
	Facts  []IndexValue
	Links  []IndexValue
	// Empty are the labels of the facts the row says are empty; one that is in neither Facts nor
	// Empty is not known.
	Empty []string
	// Raw is the row as the action gave it. ListIndex sets it.
	Raw any
}

// IndexValue is a fact or a link of a row.
type IndexValue struct {
	Label  string
	Kind   string
	Text   string
	Values []string
}

// MaxIndexPages bounds how many pages one list reads, so a target that always answers with a
// next page cannot keep a refresh going.
const MaxIndexPages = 10_000

// Listed says how much of a list was read.
type Listed struct {
	// Whole says that everything the list was asked for was read: page never stopped it, and no
	// page was partial or the last one while the system had more.
	Whole bool
	// Short says that the list ended while the system had more, though nothing here stopped it and
	// the list is not one that holds only a part by design.
	Short bool
}

// ListIndex reads every page of the kind's list and hands the rows of each page to page, which
// returns false to stop. conn is the connection's settings, without secrets. since, when not
// zero and the kind can list changes only, asks for things changed after it.
func ListIndex(ctx context.Context, k *contract.IndexKind, conn map[string]any, since time.Time, read IndexRead,
	page func(rows []IndexRow) bool) (Listed, error) {
	var s *contract.IndexSince
	if !since.IsZero() {
		s = k.Since
	}
	return list(ctx, k.Action, k.Input, k.Rows, k.Partial, k.Next, s, since, conn, nil, read, func(rows []any) (bool, error) {
		out, err := mapRows(k, conn, rows)
		return err == nil && page(out), err
	})
}

func mapRows(k *contract.IndexKind, conn map[string]any, rows []any) ([]IndexRow, error) {
	out := make([]IndexRow, 0, len(rows))
	for _, row := range rows {
		r, err := MapIndexRow(k, conn, row)
		if err != nil {
			return nil, err
		}
		r.Raw = row
		out = append(out, r)
	}
	return out, nil
}

// FindIndex asks the system once for the things of the kind that q names, as its find says, and
// returns the rows of the answer. conn is the connection's settings, without secrets.
func FindIndex(ctx context.Context, k *contract.IndexKind, conn map[string]any, q string, read IndexRead) ([]IndexRow, error) {
	if k.Find == nil {
		return nil, errors.New("index: the entry has no find")
	}
	if conn == nil {
		conn = map[string]any{}
	}
	input := map[string]any{}
	for key, e := range k.Find.Input {
		v, err := evaluate(e, map[string]any{"conn": conn, "q": q})
		if err != nil {
			return nil, fmt.Errorf("index: find input %s: %w", key, err)
		}
		input[key] = v
	}
	out, err := read(ctx, k.FindAction(), input)
	if err != nil {
		return nil, err
	}
	v, err := evaluate(cmp.Or(k.Find.Rows, k.Rows), map[string]any{"conn": conn, "out": out})
	if err != nil {
		return nil, fmt.Errorf("index: find rows: %w", err)
	}
	rows, _ := v.([]any)
	if v != nil && rows == nil {
		return nil, errors.New("index: find rows is not a list")
	}
	return mapRows(k, conn, rows)
}

// ListMembers reads the members of one group, with group bound to the group's fields, and
// returns their emails, logins or ids.
func ListMembers(ctx context.Context, m *contract.IndexMembers, conn, group map[string]any, read IndexRead) ([]string, error) {
	var out []string
	_, err := list(ctx, m.Action, m.Input, m.Rows, "", m.Next, nil, time.Time{}, conn, group, read, func(rows []any) (bool, error) {
		for _, row := range rows {
			if v, err := evaluate(m.Member, map[string]any{"conn": conn, "row": row}); err == nil {
				if t := indexText(v); t != "" {
					out = append(out, t)
				}
			}
		}
		return true, nil
	})
	return out, err
}

func list(ctx context.Context, action string, inputs map[string]string, rows, partial string, next *contract.IndexNext,
	since *contract.IndexSince, at time.Time, conn, group map[string]any, read IndexRead, page func([]any) (bool, error)) (Listed, error) {
	if conn == nil {
		conn = map[string]any{}
	}
	act := map[string]any{"conn": conn}
	if group != nil {
		act["group"] = group
	}
	input := map[string]any{}
	for k, e := range inputs {
		v, err := evaluate(e, act)
		if err != nil {
			return Listed{}, fmt.Errorf("index: input %s: %w", k, err)
		}
		input[k] = v
	}
	if since != nil {
		input[since.Input] = sinceValue(at, since.Format)
	}
	seen, whole := map[string]bool{}, true
	for n := 0; n < MaxIndexPages; n++ {
		if err := ctx.Err(); err != nil {
			return Listed{}, err
		}
		out, err := read(ctx, action, input)
		if err != nil {
			return Listed{}, err
		}
		v, err := evaluate(rows, map[string]any{"conn": conn, "out": out})
		if err != nil {
			return Listed{}, fmt.Errorf("index: rows: %w", err)
		}
		items, _ := v.([]any)
		if v != nil && items == nil {
			return Listed{}, errors.New("index: rows is not a list")
		}
		all := true // unless the page is only a part of the list by design
		if partial != "" {
			p, err := evaluate(partial, map[string]any{"conn": conn, "out": out})
			if err != nil {
				return Listed{}, fmt.Errorf("index: partial: %w", err)
			}
			all = p != true
			whole = whole && all
		}
		more, err := page(items)
		// A page may hold no rows while the list goes on, as when an action filters each page: only
		// an empty or repeated token ends the list.
		if err != nil || !more {
			return Listed{}, err
		}
		more = out["more"] == true
		if next == nil {
			return Listed{Whole: whole && !more, Short: all && more}, nil
		}
		nv, err := evaluate(next.Value, map[string]any{"conn": conn, "out": out})
		if err != nil {
			return Listed{}, fmt.Errorf("index: next: %w", err)
		}
		token := indexText(nv)
		if token == "" || seen[token] {
			return Listed{Whole: whole && !more, Short: all && more}, nil
		}
		seen[token] = true
		input[next.Input] = nv
	}
	return Listed{Short: whole}, nil
}

// MapIndexRow evaluates the kind's fields, facts and links with row bound. One that is null
// or fails to evaluate on this row is left out, so one odd row does not stop the list.
func MapIndexRow(k *contract.IndexKind, conn map[string]any, row any) (IndexRow, error) {
	act := map[string]any{"conn": conn, "row": row}
	val := func(e string) (any, bool, error) {
		v, err := evaluate(e, act)
		if err != nil {
			if _, cerr := program(e); cerr != nil {
				return nil, false, cerr
			}
			return nil, false, nil
		}
		return v, v != nil, nil
	}
	r := IndexRow{Fields: make(map[string]any, len(k.Fields))}
	for f, e := range k.Fields {
		v, ok, err := val(e)
		if err != nil {
			return r, fmt.Errorf("index: %s field %s: %w", k.Kind, f, err)
		}
		if ok {
			r.Fields[f] = v
		}
	}
	for _, f := range k.Facts {
		v, ok, err := val(f.Value)
		if err != nil {
			return r, fmt.Errorf("index: %s fact %s: %w", k.Kind, f.Label, err)
		}
		switch t := indexText(v); {
		case ok && t != "":
			r.Facts = append(r.Facts, IndexValue{Label: f.Label, Text: t})
		case ok:
			r.Empty = append(r.Empty, f.Label)
		}
	}
	for _, l := range k.Links {
		v, ok, err := val(l.Value)
		if err != nil {
			return r, fmt.Errorf("index: %s link %s: %w", k.Kind, l.Label, err)
		}
		if !ok {
			continue
		}
		var vals []string
		if list, isList := v.([]any); isList {
			for _, x := range list {
				if t := indexText(x); t != "" {
					vals = append(vals, t)
				}
			}
		} else if t := indexText(v); t != "" {
			vals = []string{t}
		}
		if len(vals) > 0 {
			r.Links = append(r.Links, IndexValue{Label: l.Label, Kind: l.Kind, Values: vals})
		}
	}
	return r, nil
}

// SetInput is the input of the action that changes a detail of the thing id to value, as s says;
// value is "" to leave the detail empty. conn is the connection's settings, without secrets.
func SetInput(s *contract.IndexSet, conn map[string]any, id, value string) (map[string]any, error) {
	if conn == nil {
		conn = map[string]any{}
	}
	out := make(map[string]any, len(s.Input))
	for key, e := range s.Input {
		v, err := evaluate(e, map[string]any{"conn": conn, "id": id, "value": value})
		if err != nil {
			return nil, fmt.Errorf("index: set input %s: %w", key, err)
		}
		if v != nil {
			out[key] = v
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
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}
