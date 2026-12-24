// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
)

func loadSchema(t *testing.T) map[string]any {
	t.Helper()
	var s map[string]any
	if err := json.Unmarshal(Schema, &s); err != nil {
		t.Fatalf("the schema is not JSON: %v", err)
	}
	return s
}

func jsonName(f reflect.StructField) string {
	if !f.IsExported() {
		return ""
	}
	name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
	if name == "-" {
		return ""
	}
	return name
}

// structTypes collects t and every struct type reachable from it through fields.
func structTypes(t reflect.Type, seen map[reflect.Type]bool) {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Map {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct || seen[t] {
		return
	}
	seen[t] = true
	for f := range t.Fields() {
		if jsonName(f) != "" {
			structTypes(f.Type, seen)
		}
	}
}

func TestSchemaMatchesTypes(t *testing.T) {
	s := loadSchema(t)
	seen := map[reflect.Type]bool{}
	structTypes(reflect.TypeOf(Module{}), seen)
	for typ := range seen {
		node := s
		if typ.Name() != "Module" {
			defs, _ := s["$defs"].(map[string]any)
			n, ok := defs[typ.Name()].(map[string]any)
			if !ok {
				t.Errorf("the schema has no $defs.%s", typ.Name())
				continue
			}
			node = n
		}
		props, _ := node["properties"].(map[string]any)
		want := map[string]bool{}
		for f := range typ.Fields() {
			if n := jsonName(f); n != "" {
				want[n] = true
				if _, ok := props[n]; !ok {
					t.Errorf("%s: the schema lacks property %q", typ.Name(), n)
				}
			}
		}
		for n := range props {
			if !want[n] {
				t.Errorf("%s: the schema has property %q, which the type does not", typ.Name(), n)
			}
		}
	}
}

func TestSchemaObjectsAreClosed(t *testing.T) {
	var walk func(path string, v any)
	walk = func(path string, v any) {
		switch v := v.(type) {
		case map[string]any:
			// A condition says something more about the object around it, which is the closed one.
			last := path[strings.LastIndex(path, "/")+1:]
			condition := (last == "if" || last == "then" || last == "else") && !strings.HasSuffix(path, "/properties/"+last)
			if _, ok := v["properties"]; ok && v["additionalProperties"] != false && !condition {
				t.Errorf("%s: an object with properties must set additionalProperties to false", path)
			}
			for k, c := range v {
				walk(path+"/"+k, c)
			}
		case []any:
			for i, c := range v {
				walk(fmt.Sprintf("%s/%d", path, i), c)
			}
		}
	}
	walk("#", loadSchema(t))
}

func TestBundledModulesMatchSchema(t *testing.T) {
	s := loadSchema(t)
	files, _ := filepath.Glob("../internal/connector/modules/*/connector.json")
	more, _ := filepath.Glob("../internal/connector/testdata/modules/example_helpdesk/connector.json")
	files = append(files, more...)
	if len(files) == 0 {
		t.Fatal("no bundled modules found")
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var doc any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		for _, e := range validate(s, s, doc, "$") {
			t.Errorf("%s: %s", f, e)
		}
	}
}

func TestSchemaKnowsTheWaysToSignIn(t *testing.T) {
	s := loadSchema(t)
	def := s["$defs"].(map[string]any)["SignIn"].(map[string]any)
	for raw, good := range map[string]bool{
		`{"type":"wordpress","address":"{base_url}","store":{"username":"username","password":"app_password"}}`:                                     true,
		`{"type":"nextcloud","address":"{base_url}","note":"It only reads.","store":{"username":"username","password":"password"}}`:                 true,
		`{"authorize_url":"https://example.org/a","token_url":"https://example.org/t","client_id":"x","store":{"refresh_token":"t"}}`:               true,
		`{"type":"oauth","authorize_url":"https://example.org/a","token_url":"https://example.org/t","client_id":"x","store":{"access_token":"t"}}`: true,
		`{"type":"wordpress","store":{"username":"username","password":"app_password"}}`:                                                            false,
		`{"type":"wordpress","address":"{base_url}","client_id":"x","store":{"username":"username","password":"app_password"}}`:                     false,
		`{"address":"{base_url}","store":{"refresh_token":"t"}}`:                                                                                    false,
		`{"type":"saml","address":"{base_url}","store":{"username":"username","password":"app_password"}}`:                                          false,
	} {
		var doc any
		if err := json.Unmarshal([]byte(raw), &doc); err != nil {
			t.Fatal(err)
		}
		if errs := validate(s, def, doc, "$"); (len(errs) == 0) != good {
			t.Errorf("%s: %v", raw, errs)
		}
	}
}

// validate is a small structural check of v against schema: type, properties,
// additionalProperties, required, enum, items, $ref, minimum, maximum and if, then, else.
func validate(root, schema map[string]any, v any, path string) []string {
	if r, ok := schema["$ref"].(string); ok {
		def, _ := root["$defs"].(map[string]any)[strings.TrimPrefix(r, "#/$defs/")].(map[string]any)
		if def == nil {
			return []string{path + ": unknown reference " + r}
		}
		return validate(root, def, v, path)
	}
	var errs []string
	if want, ok := schema["type"].(string); ok && !isType(v, want) {
		return []string{fmt.Sprintf("%s: want %s, got %v", path, want, v)}
	}
	if enum, ok := schema["enum"].([]any); ok && !slices.ContainsFunc(enum, func(e any) bool { return e == v }) {
		errs = append(errs, fmt.Sprintf("%s: %v is not one of %v", path, v, enum))
	}
	switch v := v.(type) {
	case float64:
		if m, ok := schema["minimum"].(float64); ok && v < m {
			errs = append(errs, fmt.Sprintf("%s: %v is below %v", path, v, m))
		}
		if m, ok := schema["maximum"].(float64); ok && v > m {
			errs = append(errs, fmt.Sprintf("%s: %v is above %v", path, v, m))
		}
	case []any:
		if items, ok := schema["items"].(map[string]any); ok {
			for i, e := range v {
				errs = append(errs, validate(root, items, e, fmt.Sprintf("%s[%d]", path, i))...)
			}
		}
	case map[string]any:
		props, _ := schema["properties"].(map[string]any)
		extra, hasExtra := schema["additionalProperties"].(map[string]any)
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			switch p, ok := props[k].(map[string]any); {
			case props[k] == false:
				errs = append(errs, fmt.Sprintf("%s: key %q is not allowed here", path, k))
			case ok:
				errs = append(errs, validate(root, p, v[k], path+"."+k)...)
			case hasExtra:
				errs = append(errs, validate(root, extra, v[k], path+"."+k)...)
			case schema["additionalProperties"] == false:
				errs = append(errs, fmt.Sprintf("%s: unknown key %q", path, k))
			}
		}
		req, _ := schema["required"].([]any)
		for _, k := range req {
			if _, ok := v[k.(string)]; !ok {
				errs = append(errs, fmt.Sprintf("%s: missing required key %q", path, k))
			}
		}
		if cond, ok := schema["if"].(map[string]any); ok {
			branch := "else"
			if len(validate(root, cond, v, path)) == 0 {
				branch = "then"
			}
			if b, ok := schema[branch].(map[string]any); ok {
				errs = append(errs, validate(root, b, v, path)...)
			}
		}
	}
	return errs
}

func isType(v any, want string) bool {
	switch want {
	case "string":
		_, ok := v.(string)
		return ok
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "number":
		_, ok := v.(float64)
		return ok
	case "integer":
		f, ok := v.(float64)
		return ok && f == float64(int64(f))
	case "array":
		_, ok := v.([]any)
		return ok
	case "object":
		_, ok := v.(map[string]any)
		return ok
	}
	return false
}
