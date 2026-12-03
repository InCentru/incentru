// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// The realm in testdata/keycloak/example-realm.json: a service-account client allowed to manage
// users, one allowed only to view them, one without the kc-admin-api client scope (whose tokens the
// admin API refuses), and a public client that signs people in with a password. Its user profile
// keeps attributes it does not declare, so update_user can set any attribute.
const (
	kcRealm          = "example"
	kcClient         = "incentru"
	kcSecret         = "test-kc-secret"
	kcReadonlyClient = "incentru-readonly"
	kcReadonlySecret = "test-kc-readonly"
	kcNoAPIClient    = "incentru-no-admin-api"
	kcNoAPISecret    = "test-kc-no-admin-api"
	kcAppClient      = "example-app"
)

// It runs against the Keycloak server named by INCENTRU_TEST_KEYCLOAK, with the example realm
// imported, and skips without it. To start one and run the test:
//
//	docker run -p 127.0.0.1:18080:8080 -e KC_BOOTSTRAP_ADMIN_USERNAME=admin -e KC_BOOTSTRAP_ADMIN_PASSWORD=admin \
//	  -v "$PWD/internal/connector/testdata/keycloak:/opt/keycloak/data/import:ro" \
//	  quay.io/keycloak/keycloak:26.8.2 start-dev --import-realm
//	INCENTRU_TEST_KEYCLOAK=http://127.0.0.1:18080 go test -run KeycloakAgainst ./internal/connector/
//
// Every user it creates carries a name unique to the run, and is deleted afterwards, so the suite
// can run again against the same server.
func TestKeycloakAgainstAServer(t *testing.T) {
	server := os.Getenv("INCENTRU_TEST_KEYCLOAK")
	if server == "" {
		t.Skip("INCENTRU_TEST_KEYCLOAK is not set")
	}
	k := &kcLive{t: t, server: strings.TrimRight(server, "/"), c: declarative(t, "keycloak"),
		suffix: strconv.Itoa(os.Getpid()) + "-" + strconv.FormatInt(time.Now().UnixNano()%1e6, 10)}
	conn := k.conn(kcClient, kcSecret)

	t.Run("sign_in", func(t *testing.T) {
		k := k.at(t)
		out, checks := testChecks(t, k.c, conn)
		if out["realm"] != kcRealm {
			t.Fatalf("realm: %v", out)
		}
		if c := checkByKey(t, checks, "sign_in"); c["title"] != "Signed in as "+kcClient {
			t.Fatalf("sign_in: %v", c)
		}
		for _, key := range []string{"allow.accounts", "allow.password", "allow.groups"} {
			if c := checkByKey(t, checks, key); c["ok"] != true {
				t.Fatalf("%s: %v", key, c)
			}
		}
		counts, _ := out["counts"].(map[string]any)
		if _, ok := counts["people"].(float64); !ok {
			t.Fatalf("counts: %v", out["counts"])
		}
		if _, ok := counts["groups"].(float64); !ok {
			t.Fatalf("counts: %v", out["counts"])
		}
		if strings.Contains(asJSON(out), kcSecret) {
			t.Fatal("the test result holds the client secret")
		}
	})

	t.Run("admin_sign_in", func(t *testing.T) {
		k := k.at(t)
		admin := map[string]any{"server_url": k.server, "realm": kcRealm, "auth_realm": "master",
			"username": "admin", "password": "admin"}
		// The master admin's token carries no roles: the test reads what it may do from a user.
		k.createUser(conn, map[string]any{"username": "ada-" + k.suffix})
		_, checks := testChecks(t, k.c, admin)
		for _, key := range []string{"allow.accounts", "allow.password", "allow.groups"} {
			if c := checkByKey(t, checks, key); c["ok"] != true {
				t.Fatalf("%s: %v", key, c)
			}
		}
		if out := k.do(admin, "list_users", map[string]any{"max": 1}); out["count"] == nil {
			t.Fatalf("list_users: %v", out)
		}
	})

	t.Run("users", func(t *testing.T) {
		k := k.at(t)
		name := "ann-" + k.suffix
		id := k.createUser(conn, map[string]any{"username": name, "email": name + "@example.org",
			"first_name": "Ann", "last_name": "Example"})
		user := k.do(conn, "get_user", map[string]any{"user_id": id})["user"].(map[string]any)
		if user["username"] != name || user["email"] != name+"@example.org" || user["firstName"] != "Ann" ||
			user["lastName"] != "Example" || user["enabled"] != true {
			t.Fatalf("get_user: %v", user)
		}

		k.do(conn, "update_user", map[string]any{"user_id": id, "changes": map[string]any{
			"firstName": "Anna", "attributes": map[string]any{"dept": []any{"IT"}}}})
		k.do(conn, "update_user", map[string]any{"user_id": id, "changes": map[string]any{
			"attributes": map[string]any{"site": []any{"A"}}}})
		user = k.do(conn, "get_user", map[string]any{"user_id": id})["user"].(map[string]any)
		attrs, _ := user["attributes"].(map[string]any)
		if user["firstName"] != "Anna" || user["email"] != name+"@example.org" ||
			asJSON(attrs["dept"]) != `["IT"]` || asJSON(attrs["site"]) != `["A"]` {
			t.Fatalf("after update_user: %v", user)
		}

		k.do(conn, "disable_user", map[string]any{"user_id": id})
		if u := k.do(conn, "get_user", map[string]any{"user_id": id})["user"].(map[string]any); u["enabled"] != false {
			t.Fatalf("after disable_user: %v", u)
		}
		k.do(conn, "enable_user", map[string]any{"user_id": id})
		if u := k.do(conn, "get_user", map[string]any{"user_id": id})["user"].(map[string]any); u["enabled"] != true {
			t.Fatalf("after enable_user: %v", u)
		}

		found := k.do(conn, "list_users", map[string]any{"search": name})
		if rows, _ := found["rows"].([]any); len(rows) != 1 || rows[0].(map[string]any)["id"] != id {
			t.Fatalf("list_users: %v", found)
		}

		k.do(conn, "delete_user", map[string]any{"user_id": id})
		k.fails(conn, "get_user", map[string]any{"user_id": id}, agentv2.ErrorCode_ERROR_CODE_NOT_FOUND)
	})

	t.Run("password", func(t *testing.T) {
		k := k.at(t)
		name := "pat-" + k.suffix
		id := k.createUser(conn, map[string]any{"username": name, "email": name + "@example.org",
			"first_name": "Pat", "last_name": "Example", "email_verified": true})
		k.do(conn, "set_password", map[string]any{"user_id": id, "password": "Example-pass-1", "temporary": false})
		if status := k.passwordSignIn(name, "Example-pass-1"); status != http.StatusOK {
			t.Fatalf("signing in with the new password: %d", status)
		}
		k.do(conn, "set_password", map[string]any{"user_id": id, "password": "Example-pass-2", "temporary": true})
		if status := k.passwordSignIn(name, "Example-pass-2"); status == http.StatusOK {
			t.Fatal("a temporary password signs in without being changed")
		}
		k.fails(conn, "set_password", map[string]any{"user_id": id, "password": ""}, agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT)
	})

	t.Run("groups", func(t *testing.T) {
		k := k.at(t)
		groups := k.do(conn, "list_groups", map[string]any{"search": "Example"})
		ids := map[string]string{}
		for _, g := range groups["rows"].([]any) {
			g := g.(map[string]any)
			ids[g["name"].(string)], _ = g["id"].(string)
		}
		if ids["Example Staff"] == "" || ids["Example Sales"] == "" {
			t.Fatalf("list_groups: %v", groups)
		}
		staff := k.do(conn, "get_group", map[string]any{"group_id": ids["Example Staff"]})["group"].(map[string]any)
		if staff["path"] != "/Example Staff" {
			t.Fatalf("get_group: %v", staff)
		}
		ops := k.subGroup(conn, ids["Example Staff"], "Example Ops")

		id := k.createUser(conn, map[string]any{"username": "gus-" + k.suffix})
		for _, gid := range []string{ids["Example Sales"], ops} {
			in := map[string]any{"user_id": id, "group_id": gid}
			if out := k.do(conn, "group_add_member", in); out["changed"] != true {
				t.Fatalf("group_add_member: %v", out)
			}
			if out := k.do(conn, "group_remove_member", in); out["changed"] != true {
				t.Fatalf("group_remove_member: %v", out)
			}
			if out := k.do(conn, "group_remove_member", in); out["changed"] != false {
				t.Fatalf("group_remove_member of someone not in the group: %v", out)
			}
		}
	})

	t.Run("realm_roles", func(t *testing.T) {
		k := k.at(t)
		roles := k.do(conn, "list_realm_roles", nil)
		if !strings.Contains(asJSON(roles["rows"]), `"name":"example-approver"`) {
			t.Fatalf("list_realm_roles: %v", roles)
		}
		id := k.createUser(conn, map[string]any{"username": "rae-" + k.suffix})
		in := map[string]any{"user_id": id, "role_name": "example-approver"}
		k.do(conn, "assign_realm_role", in)
		k.do(conn, "remove_realm_role", in)
		k.fails(conn, "assign_realm_role", map[string]any{"user_id": id, "role_name": "no-such-role"},
			agentv2.ErrorCode_ERROR_CODE_NOT_FOUND)
	})

	t.Run("permissions", func(t *testing.T) {
		k := k.at(t)
		e := k.fails(k.conn(kcClient, "wrong-secret"), "list_users", nil, agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED)
		if !e.NoSideEffects {
			t.Fatalf("a refused sign-in reached the target: %+v", e)
		}

		readonly := k.conn(kcReadonlyClient, kcReadonlySecret)
		k.do(readonly, "list_users", map[string]any{"max": 1})
		k.fails(readonly, "create_user", map[string]any{"username": "rob-" + k.suffix}, agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED)
		_, err := k.c.Test(context.Background(), k.conn(kcNoAPIClient, kcNoAPISecret))
		if e, ok := err.(*Error); !ok || e.Code != agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED ||
			!strings.Contains(e.Detail, "kc-admin-api") {
			t.Fatalf("a client without the kc-admin-api scope: %v", err)
		}

		_, checks := testChecks(t, k.c, readonly)
		if c := checkByKey(t, checks, "allow.accounts"); c["ok"] != false || !strings.Contains(asJSON(c), "manage-users") {
			t.Fatalf("allow.accounts for a client that can only view: %v", c)
		}
	})

	t.Run("pagination", func(t *testing.T) {
		k := k.at(t)
		prefix := "pg-" + k.suffix
		want := map[string]bool{}
		for i := 0; i < 5; i++ {
			want[k.createUser(conn, map[string]any{"username": prefix + "-" + strconv.Itoa(i)})] = true
		}
		got := map[string]bool{}
		for i, size := range []int{2, 2, 1} {
			page := k.do(conn, "list_users", map[string]any{"search": prefix, "first": i * 2, "max": 2})
			rows, _ := page["rows"].([]any)
			if len(rows) != size {
				t.Fatalf("page %d: %v", i, page)
			}
			for _, r := range rows {
				id := r.(map[string]any)["id"].(string)
				if got[id] {
					t.Fatalf("%s is on two pages", id)
				}
				got[id] = true
			}
		}
		if asJSON(idList(got)) != asJSON(idList(want)) {
			t.Fatalf("the pages hold %v, want %v", got, want)
		}
	})

	t.Run("api_errors", func(t *testing.T) {
		k := k.at(t)
		name := "dup-" + k.suffix
		k.createUser(conn, map[string]any{"username": name})
		e := k.fails(conn, "create_user", map[string]any{"username": name}, agentv2.ErrorCode_ERROR_CODE_CONFLICT)
		if !strings.Contains(e.Message+e.Detail, "same username") {
			t.Fatalf("a duplicate user: %+v", e)
		}
		missing := "00000000-0000-4000-8000-000000000000"
		k.fails(conn, "get_user", map[string]any{"user_id": missing}, agentv2.ErrorCode_ERROR_CODE_NOT_FOUND)
		k.fails(conn, "update_user", map[string]any{"user_id": missing, "changes": map[string]any{"firstName": "X"}},
			agentv2.ErrorCode_ERROR_CODE_NOT_FOUND)
		k.fails(conn, "delete_user", map[string]any{"user_id": missing}, agentv2.ErrorCode_ERROR_CODE_NOT_FOUND)
	})

	t.Run("discover_and_search", func(t *testing.T) {
		k := k.at(t)
		name := "sam-" + k.suffix
		id := k.createUser(conn, map[string]any{"username": name, "email": name + "@example.org"})
		found, err := k.c.Search(context.Background(), conn, Query{Text: name, Limit: 10})
		if err != nil || !strings.Contains(asJSON(found), `"dn":"`+id+`"`) {
			t.Fatalf("search: %v %v", found, err)
		}
		tree, err := k.c.Discover(context.Background(), conn)
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{"/Example Staff", "/Example Staff/Example Ops", "/Example Sales"} {
			if !strings.Contains(asJSON(tree["containers"]), `"path":"`+path+`"`) {
				t.Fatalf("discover has no %s: %v", path, tree["containers"])
			}
		}
	})

	t.Run("federations", func(t *testing.T) {
		k := k.at(t)
		if out := k.do(conn, "list_user_federations", nil); out["count"] != float64(0) && out["count"] != 0 {
			t.Fatalf("list_user_federations: %v", out)
		}
	})
}

type kcLive struct {
	t      *testing.T
	server string
	c      *Declarative
	suffix string
}

// at returns k reporting to t, a subtest's.
func (k *kcLive) at(t *testing.T) *kcLive {
	c := *k
	c.t = t
	return &c
}

func (k *kcLive) conn(client, secret string) map[string]any {
	return map[string]any{"server_url": k.server, "realm": kcRealm, "client_id": client, "client_secret": secret}
}

func (k *kcLive) do(conn map[string]any, action string, in map[string]any) map[string]any {
	k.t.Helper()
	if in == nil {
		in = map[string]any{}
	}
	out, err := k.c.Invoke(context.Background(), Call{Action: action, Input: in, Connection: conn})
	if err != nil {
		k.t.Fatalf("%s: %v", action, err)
	}
	if strings.Contains(asJSON(out), kcSecret) {
		k.t.Fatalf("%s returned the client secret", action)
	}
	return out
}

func (k *kcLive) fails(conn map[string]any, action string, in map[string]any, code agentv2.ErrorCode) *Error {
	k.t.Helper()
	if in == nil {
		in = map[string]any{}
	}
	out, err := k.c.Invoke(context.Background(), Call{Action: action, Input: in, Connection: conn})
	e, ok := err.(*Error)
	if !ok || e.Code != code {
		k.t.Fatalf("%s: want %v, got %v %v", action, code, out, err)
	}
	return e
}

// createUser creates a user, deleted again when the test ends, and returns its id.
func (k *kcLive) createUser(conn map[string]any, in map[string]any) string {
	k.t.Helper()
	id, _ := k.do(conn, "create_user", in)["user_id"].(string)
	if id == "" {
		k.t.Fatalf("create_user %v returned no id", in)
	}
	k.t.Cleanup(func() {
		_, _ = k.c.Invoke(context.Background(), Call{Action: "delete_user", Input: map[string]any{"user_id": id}, Connection: conn})
	})
	return id
}

// subGroup returns the id of the child called name of the group parent.
func (k *kcLive) subGroup(conn map[string]any, parent, name string) string {
	k.t.Helper()
	out := k.do(conn, "list_groups", map[string]any{"search": name})
	for _, g := range out["groups"].([]any) {
		if g.(map[string]any)["id"] != parent {
			continue
		}
		for _, s := range asList(g.(map[string]any)["subGroups"]) {
			if s := s.(map[string]any); s["name"] == name {
				return s["id"].(string)
			}
		}
	}
	k.t.Fatalf("no subgroup %s under %s: %v", name, parent, out)
	return ""
}

// passwordSignIn signs a person in through the realm's public client and returns the status.
func (k *kcLive) passwordSignIn(username, password string) int {
	k.t.Helper()
	resp, err := http.PostForm(k.server+"/realms/"+kcRealm+"/protocol/openid-connect/token", url.Values{
		"grant_type": {"password"}, "client_id": {kcAppClient}, "username": {username}, "password": {password}})
	if err != nil {
		k.t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}

func idList(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
