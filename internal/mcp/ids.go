// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/InCentru/incentru/internal/tasks"
)

type plainID struct {
	conn, number string
}

// idNumbers visits whole numbers in id fields, including records in a list.
func idNumbers(v any, visit func(field, number string)) {
	switch x := v.(type) {
	case []any:
		for _, row := range x {
			idNumbers(row, visit)
		}
	case map[string]any:
		for k, val := range x {
			if k == "id" || strings.HasSuffix(k, "_id") {
				if n := wholeNumber(val); n != "" {
					visit(k, n)
				}
			}
			idNumbers(val, visit)
		}
	}
}

func wholeNumber(v any) string {
	switch n := v.(type) {
	case string:
		i, err := strconv.ParseUint(strings.TrimSpace(n), 10, 64)
		if err == nil && i > 0 {
			return strconv.FormatUint(i, 10)
		}
	case json.Number:
		if strings.ContainsAny(string(n), ".eE") {
			f, err := n.Float64()
			if err == nil {
				return wholeNumber(f)
			}
		}
		return wholeNumber(string(n))
	case float64:
		if n > 0 && n == math.Trunc(n) {
			return strconv.FormatFloat(n, 'f', 0, 64)
		}
	}
	return ""
}

// Remember only ids in the part of the masked answer sent to the client.
// Counts, approval previews and echoes of the caller's inputs cannot establish an id.
func (s *server) rememberIDs(conn string, answer any) {
	idNumbers(answer, func(_, n string) {
		if s.plainIDs == nil {
			s.plainIDs = make(map[plainID]bool)
		}
		s.plainIDs[plainID{conn, n}] = true
	})
}

func (s *server) idWarning(conn string, input any) string {
	var warning string
	idNumbers(input, func(field, n string) {
		if warning != "" || s.plainIDs[plainID{conn, n}] {
			return
		}
		for _, kind := range []string{"id", "name", "value"} {
			token := "[" + kind + " " + n + "]"
			if slices.Contains(s.table.From(token), conn) {
				warning = fmt.Sprintf("%s %s is the number in the placeholder %s, not an id. Send the placeholder whole, with its brackets: %q.", field, n, token, token)
				return
			}
		}
	})
	return warning
}

// A retry applies to the entire read, including every selected system and input.
func (s *server) refuseID(warning string, read bool, conn, action string, args map[string]any) map[string]any {
	if read {
		key := s.callHash("read", conn, action, []byte(compactJSON(args)))
		if s.retryRead == key {
			s.retryRead = ""
			return nil
		}
		s.retryRead = key
		warning += " If you mean the numeric id, repeat this read exactly and use the placeholder it returns."
	}
	return refuse(warning)
}

// Check fixed values while a job is still as submitted. Once saved, a fixed
// number may be the real id filled in for a placeholder.
func (s *server) checkTaskIDs(d tasks.Def, only []string, args map[string]any) map[string]any {
	given, _ := args["inputs"].(map[string]any)
	check := func(parts []tasks.Part, input any) map[string]any {
		for _, p := range parts {
			if only != nil && !slices.Contains(only, p.Conn.ID) {
				continue
			}
			if warning := s.idWarning(p.Conn.ID, input); warning != "" {
				return s.refuseID(warning, !d.Changes(), p.Conn.ID, d.ID, args)
			}
		}
		return nil
	}
	if d.Own == nil {
		return check(d.Parts, given)
	}
	for _, st := range d.Stages {
		fields, asked := map[string]any{}, map[string]any{}
		for k, v := range st.Input {
			if v.Ask != "" {
				val, ok := given[v.Ask]
				if !ok && args["job"] != nil {
					for _, in := range d.Own.Inputs {
						if in.Key == v.Ask {
							val = in.Default
						}
					}
				}
				fields[k], asked[v.Ask] = val, val
			} else if args["job"] != nil {
				fields[k] = v.Always
			}
		}
		if refusal := check(st.Def.Parts, []any{fields, asked}); refusal != nil {
			return refusal
		}
	}
	return nil
}

func (s *server) checkActionIDs(t tool, args map[string]any) map[string]any {
	warning := s.idWarning(t.conn.ID, []any{args["input"], args["inputs"]})
	if warning == "" {
		return nil
	}
	return s.refuseID(warning, t.readOnly, t.conn.ID, t.action.Key, args)
}
