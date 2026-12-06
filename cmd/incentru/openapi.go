// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/InCentru/incentru/internal/local"
)

// maxOpenAPISummary is how long the summary of an OpenAPI document may be.
const maxOpenAPISummary = 8000

// describeOpenAPI summarises an OpenAPI 3 or Swagger 2 document (JSON or YAML) for an AI tool:
// the API's title, then one line per operation with its query parameters and the top-level
// fields of its JSON body, such as
//
//	GET /tickets?status&requester_email: List tickets
//	PATCH /tickets/{id} {note, status}: Change a ticket
func describeOpenAPI(raw []byte) (string, error) {
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return "", fmt.Errorf("not JSON or YAML: %w", err)
	}
	// An unquoted version reads as a number in YAML: 3.0 as 3, 2.0 as 2.
	v3 := fmt.Sprint(doc["openapi"])
	v2 := fmt.Sprint(doc["swagger"])
	if v3 != "3" && !strings.HasPrefix(v3, "3.") && v2 != "2" && v2 != "2.0" {
		return "", errors.New("not an OpenAPI 3 or Swagger 2 document")
	}
	var lines []string
	info, _ := doc["info"].(map[string]any)
	if title := strings.TrimSpace(fmt.Sprint(info["title"])); info["title"] != nil && title != "" {
		lines = append(lines, title)
	}
	if d := oneLine(info["description"]); d != "" {
		lines = append(lines, d)
	}
	paths, _ := doc["paths"].(map[string]any)
	keys := make([]string, 0, len(paths))
	for p := range paths {
		keys = append(keys, p)
	}
	sort.Strings(keys)
	n := 0
	for _, p := range keys {
		item, _ := paths[p].(map[string]any)
		shared, _ := item["parameters"].([]any)
		for _, method := range []string{"get", "head", "post", "put", "patch", "delete"} {
			op, ok := item[method].(map[string]any)
			if !ok {
				continue
			}
			n++
			params, _ := op["parameters"].([]any)
			var query, body []string
			for _, raw := range append(append([]any{}, shared...), params...) {
				prm, _ := resolve(doc, raw).(map[string]any)
				switch prm["in"] {
				case "query":
					query = append(query, fmt.Sprint(prm["name"]))
				case "body": // Swagger 2
					body = fields(doc, prm["schema"])
				}
			}
			if rb, ok := resolve(doc, op["requestBody"]).(map[string]any); ok {
				content, _ := rb["content"].(map[string]any)
				for ct, media := range content {
					if strings.Contains(ct, "json") {
						m, _ := media.(map[string]any)
						body = fields(doc, m["schema"])
						break
					}
				}
			}
			line := strings.ToUpper(method) + " " + p
			if len(query) > 0 {
				line += "?" + strings.Join(query, "&")
			}
			if len(body) > 0 {
				line += " {" + strings.Join(body, ", ") + "}"
			}
			if s := oneLine(op["summary"]); s != "" {
				line += ": " + s
			} else if d := oneLine(op["description"]); d != "" {
				line += ": " + d
			}
			lines = append(lines, line)
		}
	}
	if n == 0 {
		return "", errors.New("the document has no operations")
	}
	out := strings.Join(lines, "\n")
	if len(out) > maxOpenAPISummary {
		out = out[:strings.LastIndex(out[:maxOpenAPISummary], "\n")] + "\n..."
	}
	return out, nil
}

// resolve follows v's $ref, when it has one that points into the same document.
func resolve(doc map[string]any, v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	ref, ok := m["$ref"].(string)
	if !ok || !strings.HasPrefix(ref, "#/") {
		return v
	}
	var cur any = doc
	for _, part := range strings.Split(ref[2:], "/") {
		part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
		next, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = next[part]
	}
	return cur
}

// fields are the top-level properties of a body schema, sorted.
func fields(doc map[string]any, schema any) []string {
	s, _ := resolve(doc, schema).(map[string]any)
	if items, ok := s["items"]; ok && s["type"] == "array" {
		s, _ = resolve(doc, items).(map[string]any)
	}
	props, _ := s["properties"].(map[string]any)
	out := make([]string, 0, len(props))
	for k := range props {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// oneLine is the first line of a text value, or "".
func oneLine(v any) string {
	s, ok := v.(string)
	if !ok {
		return ""
	}
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(s)
}

// openAPIFields returns every property an OpenAPI 3 or Swagger 2 document describes, by
// lower-case name, with its type and description. Those with format password and those that are
// write-only are credentials, and those with format email are personal; the others carry no
// class. It reads the document's shared schemas and the schemas of every operation's parameters,
// bodies and responses. Of two properties with one name, the first described keeps its
// description and the stricter class wins.
func openAPIFields(raw []byte) map[string]local.FieldClass {
	var doc map[string]any
	if yaml.Unmarshal(raw, &doc) != nil {
		return nil
	}
	out := map[string]local.FieldClass{}
	seen := map[any]bool{}
	var walk func(v any, depth int)
	walk = func(v any, depth int) {
		if depth > 64 {
			return
		}
		switch x := resolve(doc, v).(type) {
		case map[string]any:
			if ref, ok := x["$ref"].(string); ok {
				if seen[ref] {
					return
				}
				seen[ref] = true
			}
			if props, ok := x["properties"].(map[string]any); ok {
				for name, p := range props {
					ps, _ := resolve(doc, p).(map[string]any)
					key := strings.ToLower(name)
					fc := out[key]
					if fc.Type == "" {
						fc.Type, _ = ps["type"].(string)
						if f, ok := ps["format"].(string); ok && fc.Type != "" {
							fc.Type += " (" + f + ")"
						}
					}
					if fc.Description == "" {
						fc.Description = oneLine(ps["description"])
					}
					switch {
					case ps["format"] == "password":
						fc.Class, fc.Source, fc.Why = "credential", "schema", "the API document marks it format: password"
					case ps["writeOnly"] == true:
						fc.Class, fc.Source, fc.Why = "credential", "schema", "the API document marks it writeOnly"
					case ps["format"] == "email" && fc.Class != "credential":
						fc.Class, fc.Source, fc.Why, fc.Kind = "personal", "schema", "the API document marks it format: email", "email"
					}
					out[key] = fc
				}
			}
			for _, item := range x {
				walk(item, depth+1)
			}
		case []any:
			for _, item := range x {
				walk(item, depth+1)
			}
		}
	}
	walk(doc["components"], 0)
	walk(doc["definitions"], 0)
	walk(doc["paths"], 0)
	return out
}
