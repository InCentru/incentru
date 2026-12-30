// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/sessions"
	"github.com/InCentru/incentru/internal/tasks"
)

// beforeVersion matches the part of a path that the version of the API follows, as in /api/3/users.
var beforeVersion = regexp.MustCompile(`(?i)^(api.*|rest|version)$`)

// idKinds are the kinds of placeholder whose number may be sent for an id. A text is never one. The
// headers of each answer to a plain API request become values, and its paths take no email address or
// phone number, so there the numbers of those say nothing.
var (
	idKinds      = []string{"id", "name", "group", "email", "phone", "value"}
	requestKinds = []string{"id", "name", "group"}
)

// plainID is an id that reached the client in plain from a connection.
type plainID struct {
	conn, number string
}

// idName matches the name of a field that holds the id of a thing, or a list of them.
var idName = regexp.MustCompile(`^(?i:ids?|iids?)$|_(?i:ids?|iids?)$|[a-z](Ids?|IDs?)$`)

// shownName matches, besides idName, the name of a field in an answer that a thing is known by,
// such as the number of an issue.
var shownName = regexp.MustCompile(`(?i)(^|_)(number|ref|key|tag)$`)

// idNumbers visits the whole numbers in v that stand for a thing: those in a field, or a list in a
// field, whose name isID matches or whose property in schema has a kind of thing to pick. schema is
// that of v, or nil.
func idNumbers(v any, schema map[string]any, isID func(string) bool, visit func(field, number string)) {
	var walk func(v any, schema map[string]any, field string)
	walk = func(v any, schema map[string]any, field string) {
		switch x := v.(type) {
		case []any:
			items, _ := schema["items"].(map[string]any)
			for _, row := range x {
				walk(row, items, field)
			}
		case map[string]any:
			props, _ := schema["properties"].(map[string]any)
			for _, k := range slices.Sorted(maps.Keys(x)) {
				p, _ := props[k].(map[string]any)
				items, _ := p["items"].(map[string]any)
				named := ""
				if isID(k) || len(contract.PropertyKinds(p)) > 0 || len(contract.PropertyKinds(items)) > 0 {
					named = k
				}
				walk(x[k], p, named)
			}
		default:
			if n := wholeNumber(v); n != "" && field != "" {
				visit(field, n)
			}
		}
	}
	walk(v, schema, "")
}

// wholeNumber is the positive whole number v is, as a number or as text, or "".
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

// rememberIDs notes the ids in the part of a masked answer that is sent to the client. Counts,
// approval previews and echoes of the caller's inputs cannot establish an id.
func (s *server) rememberIDs(conn string, answer any) {
	shown := func(name string) bool { return idName.MatchString(name) || shownName.MatchString(name) }
	idNumbers(answer, nil, shown, func(_, n string) {
		if s.plainIDs == nil {
			s.plainIDs = make(map[plainID]bool)
		}
		s.plainIDs[plainID{conn, n}] = true
	})
	s.rememberLinks(conn, answer)
}

// rememberLinks notes the numbered places in the links of an answer, such as articles/7: a request
// may go to them.
func (s *server) rememberLinks(conn string, v any) {
	switch x := v.(type) {
	case []any:
		for _, row := range x {
			s.rememberLinks(conn, row)
		}
	case map[string]any:
		for _, val := range x {
			s.rememberLinks(conn, val)
		}
	case string:
		if !strings.HasPrefix(x, "http://") && !strings.HasPrefix(x, "https://") {
			return
		}
		u, err := url.Parse(x)
		if err != nil {
			return
		}
		numbered(u.Path, func(place, _ string) {
			if s.plainLinks == nil {
				s.plainLinks = make(map[plainID]bool)
			}
			s.plainLinks[plainID{conn, place}] = true
		})
	}
}

// numbered visits the whole numbers in a path, each with the part before it (articles/7). The
// version of the API is not one.
func numbered(path string, visit func(place, number string)) {
	before := ""
	for _, part := range strings.Split(path, "/") {
		if n := wholeNumber(part); n != "" && !beforeVersion.MatchString(before) {
			visit(before+"/"+n, n)
		}
		before = part
	}
}

// idWarning says which number in input is only the number of a placeholder from conn, or "".
// schema is the input's, or nil.
func (s *server) idWarning(conn string, kinds []string, input any, schema map[string]any) string {
	var warning string
	idNumbers(input, schema, idName.MatchString, func(field, n string) {
		if warning == "" {
			warning = s.numberWarning(conn, kinds, field, n)
		}
	})
	return warning
}

func (s *server) numberWarning(conn string, kinds []string, field, n string) string {
	if s.plainIDs[plainID{conn, n}] {
		return ""
	}
	var found []string
	for _, kind := range kinds {
		if token := "[" + kind + " " + n + "]"; slices.Contains(s.table.From(token), conn) {
			found = append(found, token)
		}
	}
	switch len(found) {
	case 0:
		return ""
	case 1:
		return fmt.Sprintf("%s %s is the number in the placeholder %s, not an id. Send the placeholder whole, with its brackets: %q.",
			field, n, found[0], found[0])
	}
	return fmt.Sprintf("%s %s is the number in the placeholders %s, not an id. Send the one that stands for what you mean whole, with its brackets.",
		field, n, strings.Join(found, " and "))
}

// refuseID refuses a call with the warning. A read goes through when it is sent again exactly the
// same, with every selected system and input.
func (s *server) refuseID(warning string, read bool, conn, action string, args map[string]any) map[string]any {
	if read {
		key := s.callHash("read", conn, action, []byte(compactJSON(args)))
		if s.warnedReads[key] {
			return nil
		}
		if s.warnedReads == nil {
			s.warnedReads = make(map[string]bool)
		}
		s.warnedReads[key] = true
		warning += " If you mean the numeric id, repeat this read exactly and use the placeholder it returns."
	}
	return refuse(sessions.WhyInput, warning)
}

// checkTaskIDs is checkActionIDs for a task. The fixed values of a job are checked while it is
// still as submitted: once saved, a fixed number may be the real id filled in for a placeholder.
func (s *server) checkTaskIDs(d tasks.Def, only []string, args map[string]any) map[string]any {
	given, _ := args["inputs"].(map[string]any)
	writing := args["job"] != nil
	check := func(parts []tasks.Part, input any, schema map[string]any) map[string]any {
		for _, p := range parts {
			if only != nil && !slices.Contains(only, p.Conn.ID) {
				continue
			}
			if warning := s.idWarning(p.Conn.ID, idKinds, input, schema); warning != "" {
				return s.refuseID(warning, !d.Changes(), p.Conn.ID, d.ID, args)
			}
		}
		return nil
	}
	if d.Own == nil {
		return check(d.Parts, given, pickSchema(d.Inputs))
	}
	for _, st := range d.AllStages() {
		fields, asked := map[string]any{}, map[string]any{}
		for k, v := range st.Input {
			if v.Ask != "" {
				val, ok := given[v.Ask]
				if !ok && writing {
					for _, in := range d.Own.Inputs {
						if in.Key == v.Ask {
							val = in.Default
						}
					}
				}
				fields[k], asked[v.Ask] = val, val
			} else if writing {
				fields[k] = v.Always
			}
		}
		if refusal := check(st.Def.Parts, []any{fields, asked}, map[string]any{"items": pickSchema(st.Def.Inputs)}); refusal != nil {
			return refusal
		}
		if st.Each == nil || !writing {
			continue
		}
		// The things a step runs for can be chosen by their id.
		for _, w := range st.Each.Where {
			field := w.Field
			if t, ok := d.Own.Table(st.Each.Table); ok {
				for _, c := range t.Columns {
					if c.Key == w.Field {
						field = c.SourceName()
					}
				}
			}
			for _, from := range d.AllStages() {
				if from.Key != cmp.Or(st.Each.Step, st.Each.Table) {
					continue
				}
				if refusal := check(from.Def.Parts, map[string]any{lastKey(field): w.Value}, nil); refusal != nil {
					return refusal
				}
			}
		}
	}
	return nil
}

// pickSchema is a schema of the inputs that says which of them pick a thing.
func pickSchema(inputs []contract.TaskInput) map[string]any {
	props := map[string]any{}
	for _, in := range inputs {
		if len(in.Kinds) > 0 {
			props[in.Key] = map[string]any{contract.WordKind: in.Kinds[0]}
		} else if contract.IsIndexKind(in.Type) {
			props[in.Key] = map[string]any{contract.WordKind: in.Type}
		}
	}
	return map[string]any{"properties": props}
}

// checkActionIDs refuses a call whose input has the number of a placeholder where an id belongs, or
// returns nil.
func (s *server) checkActionIDs(t tool, args map[string]any) map[string]any {
	var schema map[string]any
	if m := connector.ModuleOf(t.c); m != nil {
		schema = m.InputSchema(t.action.Key)
	}
	inputs, _ := args["inputs"].([]any)
	inputs = append([]any{args["input"]}, inputs...)
	kinds, request := idKinds, t.conn.Connector == "http"
	if request {
		kinds = requestKinds
	}
	warning := s.idWarning(t.conn.ID, kinds, inputs, map[string]any{"items": schema})
	if warning == "" && request {
		warning = s.requestWarning(t.conn.ID, inputs)
	}
	if warning == "" {
		return nil
	}
	return s.refuseID(warning, t.readOnly, t.conn.ID, t.action.Key, args)
}

// requestWarning is idWarning for the parts of plain API requests that are text: the path with its
// query, and a JSON body.
func (s *server) requestWarning(conn string, inputs []any) string {
	for _, in := range inputs {
		input, _ := in.(map[string]any)
		path, _ := input["path"].(string)
		path, query, _ := strings.Cut(path, "?")
		warning := ""
		numbered(path, func(place, n string) {
			if warning == "" && !s.plainLinks[plainID{conn, place}] {
				// In /teams/5 the 5 can be of a team, held back as a group, but in /tickets/5 it cannot.
				kinds := []string{"id"}
				if k := masking.FieldKind(strings.TrimSuffix(place, "/"+n)); slices.Contains(requestKinds, k) && k != "id" {
					kinds = append(kinds, k)
				}
				warning = s.numberWarning(conn, kinds, "In `path`,", n)
			}
		})
		if warning != "" {
			return warning
		}
		sent := map[string]any{}
		values, _ := url.ParseQuery(query)
		for k, vs := range values {
			list := make([]any, len(vs))
			for i, v := range vs {
				list[i] = v
			}
			sent[k] = list
		}
		var body any
		if text, _ := input["body"].(string); text != "" {
			body, _ = decode([]byte(text))
		}
		if warning := s.idWarning(conn, requestKinds, []any{sent, body}, nil); warning != "" {
			return warning
		}
	}
	return ""
}
