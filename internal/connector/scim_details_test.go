// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

const scimEnterprise = "urn:ietf:params:scim:schemas:extension:enterprise:2.0:User"

// scimPerson is one SCIM user that takes PATCH requests for its title and department.
func scimPerson(t *testing.T, title, department string) (*fakeService, map[string]any, map[string]string) {
	t.Helper()
	has := map[string]string{"title": title, scimEnterprise + ":department": department}
	f := newFakeService(t, func(w http.ResponseWriter, r *http.Request, body string) {
		if r.Method == "PATCH" {
			var patch struct {
				Operations []struct{ Op, Path, Value string }
			}
			if err := json.Unmarshal([]byte(body), &patch); err != nil {
				t.Error(err)
			}
			for _, o := range patch.Operations {
				has[o.Path] = o.Value
			}
			w.WriteHeader(204)
			return
		}
		u := map[string]any{"id": "u1", "userName": "ada@example.org", "displayName": "Ada Example"}
		if v := has["title"]; v != "" {
			u["title"] = v
		}
		if v := has[scimEnterprise+":department"]; v != "" {
			u[scimEnterprise] = map[string]any{"department": v}
		}
		_ = json.NewEncoder(w).Encode(u)
	})
	return f, map[string]any{"base_url": f.srv.URL + "/scim/v2", "token": "s1"}, has
}

func TestSCIMChangesOfficeDetailsAndPutsThemBack(t *testing.T) {
	d := declarative(t, "scim")
	for name, c := range map[string]struct {
		title, department string
		input             map[string]any
		wantTitle, want   string
		fields            []any
		rows              int
	}{
		"set both":   {"Clerk", "Sales", map[string]any{"job_title": "Lead", "department": "Finance"}, "Lead", "Finance", []any{"job_title", "department"}, 2},
		"set empty":  {"", "", map[string]any{"job_title": "Lead", "department": "Finance"}, "Lead", "Finance", []any{"job_title", "department"}, 2},
		"clear one":  {"Clerk", "Sales", map[string]any{"empty": []any{"department"}}, "Clerk", "", []any{"department"}, 1},
		"same value": {"Clerk", "Sales", map[string]any{"job_title": "Clerk"}, "Clerk", "Sales", []any{}, 0},
		"clear none": {"", "Sales", map[string]any{"empty": []any{"job_title"}}, "", "Sales", []any{}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			f, conn, has := scimPerson(t, c.title, c.department)
			input := map[string]any{"user_id": "u1"}
			for k, v := range c.input {
				input[k] = v
			}
			plan := d.PreviewPlan("update_details", input)
			if plan.Read != "get_user" || plan.Undo != UndoYes {
				t.Fatalf("plan: %+v", plan)
			}
			before := f.must(t, "scim", plan.Read, conn, plan.ReadInput)
			target, rows, err := plan.Build(before)
			if err != nil || target != "Ada Example (ada@example.org)" || len(rows) != c.rows {
				t.Fatalf("preview: %v %q %+v", err, target, rows)
			}

			out := f.must(t, "scim", "update_details", conn, input)
			sent := len(c.fields) > 0
			if out["changed"] != sent || !reflect.DeepEqual(out["fields"], c.fields) {
				t.Fatalf("out: %+v", out)
			}
			if patched := strings.HasPrefix(f.seen[len(f.seen)-1], "PATCH /scim/v2/Users/u1"); patched != sent {
				t.Fatalf("requests: %v", f.seen)
			}
			if has["title"] != c.wantTitle || has[scimEnterprise+":department"] != c.want {
				t.Fatalf("after: %v", has)
			}

			undo := d.m.Actions["update_details"].Undo
			back := map[string]any{}
			for k, e := range undo.Input {
				v, err := evaluate(e, map[string]any{"input": input, "out": out, "before": before, "conn": conn})
				if err != nil {
					t.Fatal(err)
				}
				if v != nil {
					back[k] = v
				}
			}
			f.must(t, "scim", undo.Action, conn, back)
			if has["title"] != c.title || has[scimEnterprise+":department"] != c.department {
				t.Fatalf("after the undo with %v: %v", back, has)
			}
		})
	}
}

func TestSCIMOfficeDetailsNeedSomethingToChange(t *testing.T) {
	f, conn, _ := scimPerson(t, "Clerk", "Sales")
	for _, in := range []map[string]any{
		{"user_id": "u1"},
		{"user_id": "u1", "job_title": "", "empty": []any{}},
		{"user_id": "u1", "empty": []any{"email"}},
	} {
		if _, err := f.run(t, "scim", "update_details", conn, in); err == nil {
			t.Errorf("%v was not refused", in)
		}
	}
	if len(f.seen) != 0 {
		t.Errorf("requests: %v", f.seen)
	}
}

func TestSCIMSetsOfficeDetailsOfTheIndex(t *testing.T) {
	facts := Builtin().Module("scim").Index.Kinds[0].Facts
	for i, c := range []struct{ input, name string }{{"job_title", "title"}, {"department", scimEnterprise + ":department"}} {
		for _, value := range []string{"Finance", ""} {
			in, err := SetInput(facts[i].Set, nil, "u1", value)
			if err != nil {
				t.Fatal(err)
			}
			f, conn, has := scimPerson(t, "Clerk", "Sales")
			f.must(t, "scim", facts[i].Set.Action, conn, in)
			if has[c.name] != value || in["user_id"] != "u1" {
				t.Errorf("%s to %q: input %v, after %v", c.input, value, in, has)
			}
		}
	}
}
