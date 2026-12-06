// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestKeycloakListUsersFetchesEveryPageAndTheirGroups(t *testing.T) {
	f := newFakeService(t, func(w http.ResponseWriter, r *http.Request, _ string) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/token"):
			writeJSON(w, map[string]any{"access_token": "kc-tok", "expires_in": 60})
		case strings.HasSuffix(r.URL.Path, "/groups"):
			id := strings.Split(r.URL.Path, "/")[5]
			writeJSON(w, []any{map[string]any{"id": "g", "name": "team-" + id}})
		case strings.HasSuffix(r.URL.Path, "/users"):
			first, max := atoi(r.URL.Query().Get("first"), 0), atoi(r.URL.Query().Get("max"), 0)
			var users []any
			for i := first; i < min(first+max, 250); i++ {
				users = append(users, map[string]any{"id": fmt.Sprint("u", i), "username": fmt.Sprint("user", i)})
			}
			writeJSON(w, users)
		}
	})
	conn := map[string]any{"server_url": f.srv.URL, "realm": "r", "auth_realm": "master", "username": "admin", "password": "pw"}
	out := f.must(t, "keycloak", "list_users", conn, map[string]any{"first": 10.0, "max": 230.0})
	if out["count"] != 230.0 || f.seen[len(f.seen)-1] != "GET /admin/realms/r/users?briefRepresentation=false&first=210&max=30 | Bearer kc-tok | " {
		t.Fatalf("count %v, last %q", out["count"], f.seen[len(f.seen)-1])
	}
	if _, ok := out["rows"].([]any)[0].(map[string]any)["groups"]; ok {
		t.Fatal("rows have groups that were not asked for")
	}
	f.seen = nil
	out = f.must(t, "keycloak", "list_users", conn, map[string]any{"max": 3.0, "with_groups": true})
	rows := out["rows"].([]any)
	if len(rows) != 3 || asJSON(rows[2].(map[string]any)["groups"]) != `["team-u2"]` || len(f.seen) != 4 {
		t.Fatalf("rows %v after %d requests", rows, len(f.seen))
	}
}

func TestOktaListUsersFollowsTheCursorAndListsGroups(t *testing.T) {
	var f *fakeService
	f = newFakeService(t, func(w http.ResponseWriter, r *http.Request, _ string) {
		if strings.HasSuffix(r.URL.Path, "/groups") {
			writeJSON(w, []any{map[string]any{"profile": map[string]any{"name": "Eng"}}})
			return
		}
		after, limit := atoi(r.URL.Query().Get("after"), 0), atoi(r.URL.Query().Get("limit"), 0)
		var users []any
		for i := after; i < min(after+limit, 450); i++ {
			users = append(users, map[string]any{"id": fmt.Sprint(i), "profile": map[string]any{"login": fmt.Sprint("u", i)}})
		}
		if after+limit < 450 {
			w.Header().Set("Link", fmt.Sprintf(`<%s/api/v1/users?after=%d&limit=%d>; rel="next"`, f.srv.URL, after+limit, limit))
		}
		writeJSON(w, users)
	})
	conn := map[string]any{"org_url": f.srv.URL, "api_token": "t"}
	out := f.must(t, "okta", "list_users", conn, map[string]any{"limit": 300.0, "after": "50"})
	if out["count"] != 300.0 || out["next_after"] != "350" || len(f.seen) != 2 || !strings.HasPrefix(f.seen[1], "GET /api/v1/users?after=250&limit=100 ") {
		t.Fatalf("count %v, next %v, requests %q", out["count"], out["next_after"], f.seen)
	}
	out = f.must(t, "okta", "list_users", conn, map[string]any{"limit": 1000.0, "after": "400"})
	if out["count"] != 50.0 || out["next_after"] != nil {
		t.Fatalf("the last users: %v %v", out["count"], out["next_after"])
	}
	out = f.must(t, "okta", "list_users", conn, map[string]any{"limit": 2.0, "with_groups": true})
	if rows := out["rows"].([]any); len(rows) != 2 || asJSON(rows[1].(map[string]any)["groups"]) != `["Eng"]` {
		t.Fatalf("rows: %v", rows)
	}
}
