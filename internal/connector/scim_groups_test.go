// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestSCIMGroupChangesSayWhenItWasAlreadySo(t *testing.T) {
	const (
		listed  = `{"id":"g1","displayName":"Engineering","members":[{"value":"u1"}]}`
		unknown = `{"id":"g1","displayName":"Engineering"}`
	)
	for name, c := range map[string]struct {
		action, user, group string
		changed             bool
	}{
		"add":                         {"add_to_group", "u2", listed, true},
		"add a member":                {"add_to_group", "u1", listed, false},
		"add, members not known":      {"add_to_group", "u1", unknown, true},
		"add, group not readable":     {"add_to_group", "u1", "", true},
		"remove":                      {"remove_from_group", "u1", listed, true},
		"remove someone not in it":    {"remove_from_group", "u2", listed, false},
		"remove, members not known":   {"remove_from_group", "u2", unknown, true},
		"remove, group is unreadable": {"remove_from_group", "u2", "", true},
	} {
		t.Run(name, func(t *testing.T) {
			patched := false
			f := newFakeService(t, func(w http.ResponseWriter, r *http.Request, _ string) {
				switch {
				case r.Method == "PATCH":
					patched = true
					w.WriteHeader(204)
				case c.group == "":
					w.WriteHeader(403)
				default:
					_, _ = w.Write([]byte(c.group))
				}
			})
			conn := map[string]any{"base_url": f.srv.URL + "/scim/v2", "token": "s1"}
			out := f.must(t, "scim", c.action, conn, map[string]any{"group_id": "g1", "user_id": c.user})
			if out["changed"] != c.changed || patched != c.changed {
				t.Fatalf("changed %v, sent %v, want %v", out["changed"], patched, c.changed)
			}
		})
	}
}

func TestSCIMGroupChangesArePreviewedByName(t *testing.T) {
	d := declarative(t, "scim")
	plan := d.PreviewPlan("remove_from_group", map[string]any{"group_id": "g1", "user_id": "u1"})
	if plan.Read != "get_group" || plan.ReadInput["group_id"] != "g1" || plan.Undo != UndoYes {
		t.Fatalf("plan: %+v", plan)
	}
	for _, c := range []struct {
		before map[string]any
		target string
		was    string
	}{
		{map[string]any{"name": "Sales", "members": []any{"u1"}}, "Sales", "yes"},
		{map[string]any{"name": "Sales", "members": []any{"u2"}}, "Sales", "no"},
		{map[string]any{"name": "Sales", "members": []any{}}, "Sales", ""},
		{nil, "g1", ""},
	} {
		target, rows, err := plan.Build(c.before)
		if err != nil || target != c.target || len(rows) != 1 || rows[0].Before != c.was || rows[0].After != "no" || strings.Contains(target, "u1") {
			t.Errorf("%v: %v %q %+v", c.before, err, target, rows)
		}
	}
}

func TestSCIMIsAskedForAName(t *testing.T) {
	filter := ""
	f := newFakeService(t, func(w http.ResponseWriter, r *http.Request, _ string) {
		filter = r.URL.Query().Get("filter")
		_, _ = w.Write([]byte(`{"Resources":[],"totalResults":0}`))
	})
	conn := map[string]any{"base_url": f.srv.URL + "/scim/v2", "token": "s1"}
	for action, want := range map[string]string{
		"list_users":  `displayName co "a\"b" or userName co "a\"b" or emails.value co "a\"b"`,
		"list_groups": `displayName co "a\"b"`,
	} {
		if f.must(t, "scim", action, conn, map[string]any{"name": `a"b`}); filter != want {
			t.Errorf("%s: %s", action, filter)
		}
		if f.must(t, "scim", action, conn, map[string]any{}); filter != "" {
			t.Errorf("%s without a name: %s", action, filter)
		}
	}
}

func TestSCIMListsJobTitlesAndDepartments(t *testing.T) {
	f := newFakeService(t, func(w http.ResponseWriter, _ *http.Request, _ string) {
		_, _ = w.Write([]byte(`{"totalResults":2,"Resources":[{"id":"1","userName":"ann","title":"Clerk","meta":{"lastModified":"2026-12-01T08:00:00Z"},
			"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User":{"department":"Sales"}},{"id":"2","userName":"ben"}]}`))
	})
	conn := map[string]any{"base_url": f.srv.URL + "/scim/v2", "token": "s1"}
	k := &Builtin().Module("scim").Index.Kinds[0]
	var rows []IndexRow
	read := func(_ context.Context, action string, in map[string]any) (map[string]any, error) {
		return f.must(t, "scim", action, conn, in), nil
	}
	if _, err := ListIndex(t.Context(), k, conn, time.Time{}, read, func(p []IndexRow) bool { rows = append(rows, p...); return true }); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || len(rows[0].Facts) != 2 || rows[0].Facts[1].Text != "Sales" || rows[0].Fields["updated"] != "2026-12-01T08:00:00Z" {
		t.Fatalf("%+v", rows)
	}
	if len(rows[1].Facts) != 0 || len(rows[1].Empty) != 2 || rows[1].Fields["updated"] != nil {
		t.Errorf("a person without them: %+v", rows[1])
	}
}
