// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// The manifests added with the homelab demo services. The seven with a self-hosted
// demo were also run against it; these tests pin the requests they send.

func TestGiteaManifestFindsTeamsByNameAndUsesTheTokenScheme(t *testing.T) {
	f := newFakeService(t, func(w http.ResponseWriter, r *http.Request, body string) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/orgs/corp/teams/search":
			_, _ = w.Write([]byte(`{"ok":true,"data":[{"id":7,"name":"engineering-leads"},{"id":2,"name":"engineering"}]}`))
		case "PUT /api/v1/teams/2/members/ada":
			w.WriteHeader(204)
		case "GET /api/v1/users/ghost":
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"message":"user does not exist"}`))
		case "PATCH /api/v1/admin/users/ada":
			_, _ = w.Write([]byte(`{"login":"ada","prohibit_login":true}`))
		default:
			w.WriteHeader(404)
		}
	})
	conn := map[string]any{"base_url": f.srv.URL, "token": "t1", "organisation": "corp"}
	f.must(t, "gitea", "add_to_team", conn, map[string]any{"team": "engineering", "username": "ada"})
	f.last(t, "PUT /api/v1/teams/2/members/ada | token t1 | ")
	if out := f.must(t, "gitea", "find_user", conn, map[string]any{"username": "ghost"}); out["found"] != false {
		t.Fatalf("missing user: %v", out)
	}
	f.must(t, "gitea", "suspend_user", conn, map[string]any{"username": "ada"})
	f.last(t, `PATCH /api/v1/admin/users/ada | token t1 | {"prohibit_login":true}`)
	if _, err := f.run(t, "gitea", "add_to_team", conn, map[string]any{"team": "sales", "username": "ada"}); err == nil || !strings.Contains(err.Error(), "no team sales") {
		t.Fatalf("unknown team: %v", err)
	}
}

func TestNextcloudManifestSendsTheOCSHeaderAndReadsItsMessages(t *testing.T) {
	f := newFakeService(t, func(w http.ResponseWriter, r *http.Request, body string) {
		if r.Header.Get("OCS-APIRequest") != "true" {
			w.WriteHeader(412)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "POST /ocs/v2.php/cloud/users":
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"ocs":{"meta":{"status":"failure","statuscode":102,"message":"User already exists"},"data":[]}}`))
		case "DELETE /ocs/v2.php/cloud/users/ada/groups":
			_, _ = w.Write([]byte(`{"ocs":{"meta":{"status":"ok","statuscode":200},"data":[]}}`))
		case "GET /ocs/v2.php/cloud/users/details":
			_, _ = w.Write([]byte(`{"ocs":{"meta":{"statuscode":200},"data":{"users":{"ada":{"id":"ada","displayname":"Ada","email":"ada@example.org","enabled":true,"groups":["staff"]}}}}}`))
		default:
			w.WriteHeader(404)
		}
	})
	conn := map[string]any{"base_url": f.srv.URL, "username": "svc", "password": "pw"}
	_, err := f.run(t, "nextcloud", "create_user", conn, map[string]any{"user_id": "ada", "password": "x"})
	if e, ok := err.(*Error); !ok || e.Code != agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT || !strings.Contains(e.Message, "User already exists") {
		t.Fatalf("exists: %v", err)
	}
	f.must(t, "nextcloud", "remove_from_group", conn, map[string]any{"user_id": "ada", "group_id": "staff"})
	f.last(t, `DELETE /ocs/v2.php/cloud/users/ada/groups | Basic c3ZjOnB3 | {"groupid":"staff"}`)
	out := f.must(t, "nextcloud", "find_users", conn, map[string]any{"query": "ad"})
	if asJSON(out["users"]) != `[{"display_name":"Ada","email":"ada@example.org","enabled":true,"groups":["staff"],"user_id":"ada"}]` {
		t.Fatalf("find: %v", out)
	}
}

func TestGrafanaManifestPrefersTheTokenAndTreatsAnExistingMemberAsNoChange(t *testing.T) {
	f := newFakeService(t, func(w http.ResponseWriter, r *http.Request, body string) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/teams/search":
			_, _ = w.Write([]byte(`{"teams":[{"id":4,"name":"Engineering"}]}`))
		case "POST /api/teams/4/members":
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"message":"User is already added to this team"}`))
		case "GET /api/org/users/search":
			_, _ = w.Write([]byte(`{"orgUsers":[{"userId":9,"login":"adam","email":"adam@example.org"},{"userId":3,"login":"ada","email":"Ada@Example.org","role":"Viewer"}]}`))
		default:
			w.WriteHeader(404)
		}
	})
	conn := map[string]any{"base_url": f.srv.URL, "token": "glsa_1", "username": "admin", "password": "pw"}
	f.must(t, "grafana", "add_to_team", conn, map[string]any{"team": "Engineering", "user_id": "3"})
	f.last(t, `POST /api/teams/4/members | Bearer glsa_1 | {"userId":3}`)
	out := f.must(t, "grafana", "find_user", conn, map[string]any{"login_or_email": "ada@example.org"})
	if out["user_id"] != "3" || out["role"] != "Viewer" {
		t.Fatalf("find: %v", out)
	}
}

func TestMatrixManifestResolvesAliasesAndUsesTheStepsKeyAsTheTransaction(t *testing.T) {
	f := newFakeService(t, func(w http.ResponseWriter, r *http.Request, body string) {
		switch {
		case r.URL.Path == "/_matrix/client/v3/directory/room/#it:example.org":
			_, _ = w.Write([]byte(`{"room_id":"!abc:example.org"}`))
		case r.Method == "PUT" && strings.HasPrefix(r.URL.Path, "/_matrix/client/v3/rooms/!abc:example.org/send/m.room.message/"):
			_, _ = w.Write([]byte(`{"event_id":"$e1"}`))
		case r.Method == "POST" && r.URL.Path == "/_synapse/admin/v1/deactivate/@ada:example.org":
			_, _ = w.Write([]byte(`{"id_server_unbind_result":"success"}`))
		default:
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"errcode":"M_NOT_FOUND","error":"Not found"}`))
		}
	})
	conn := map[string]any{"base_url": f.srv.URL, "access_token": "syt_1", "server_name": "example.org"}
	d := declarative(t, "matrix")
	d.client = func(bool, string, time.Duration) (*http.Client, error) { return f.srv.Client(), nil }
	out, err := d.Invoke(context.Background(), Call{Action: "send_message", Connection: conn, IdempotencyKey: "step-9/2",
		Input: map[string]any{"room": "#it:example.org", "message": "Hi"}})
	if err != nil || out["event_id"] != "$e1" || out["room_id"] != "!abc:example.org" {
		t.Fatalf("send: %v %v", out, err)
	}
	f.last(t, `PUT /_matrix/client/v3/rooms/%21abc:example.org/send/m.room.message/step-9%2F2 | Bearer syt_1 | {"body":"Hi","msgtype":"m.text"}`)
	// Without a key each call gets a fresh transaction, so two identical messages both arrive.
	f.must(t, "matrix", "send_message", conn, map[string]any{"room": "#it:example.org", "message": "Hi"})
	first := f.seen[len(f.seen)-1]
	f.must(t, "matrix", "send_message", conn, map[string]any{"room": "#it:example.org", "message": "Hi"})
	if f.seen[len(f.seen)-1] == first {
		t.Fatalf("the same transaction id twice: %s", first)
	}
	f.must(t, "matrix", "deactivate_user", conn, map[string]any{"user": "ada"})
	f.last(t, `POST /_synapse/admin/v1/deactivate/@ada:example.org | Bearer syt_1 | {"erase":false}`)
	if _, err := f.run(t, "matrix", "get_user", map[string]any{"base_url": f.srv.URL, "access_token": "x"}, map[string]any{"user": "ada"}); err == nil {
		t.Fatal("a bare username without a server name was accepted")
	}
}

func TestNtfyManifestPublishesJSONToTheRoot(t *testing.T) {
	f := newFakeService(t, func(w http.ResponseWriter, r *http.Request, body string) {
		_, _ = w.Write([]byte(`{"id":"m1","topic":"alerts"}`))
	})
	out := f.must(t, "ntfy", "send_notification", map[string]any{"base_url": f.srv.URL, "token": "tk_1"},
		map[string]any{"topic": "alerts", "message": "Disk full", "priority": 5, "tags": []any{"warning"}})
	f.last(t, `POST / | Bearer tk_1 | {"message":"Disk full","priority":5,"tags":["warning"],"topic":"alerts"}`)
	if out["message_id"] != "m1" {
		t.Fatalf("publish: %v", out)
	}
}

func TestRedmineManifestLooksUpStatusesByName(t *testing.T) {
	f := newFakeService(t, func(w http.ResponseWriter, r *http.Request, body string) {
		switch r.Method + " " + r.URL.Path {
		case "GET /enumerations/issue_priorities.json":
			_, _ = w.Write([]byte(`{"issue_priorities":[{"id":3,"name":"Normal"},{"id":5,"name":"Urgent"}]}`))
		case "GET /issue_statuses.json":
			_, _ = w.Write([]byte(`{"issue_statuses":[{"id":1,"name":"New"},{"id":5,"name":"Closed"}]}`))
		case "PUT /issues/12.json":
			w.WriteHeader(204)
		case "POST /users.json":
			w.WriteHeader(422)
			_, _ = w.Write([]byte(`{"errors":["Login has already been taken"]}`))
		default:
			w.WriteHeader(404)
		}
	})
	conn := map[string]any{"base_url": f.srv.URL, "api_key": "k1"}
	f.must(t, "redmine", "update_issue", conn, map[string]any{"issue_id": "12", "status": "closed", "notes": "Done"})
	f.last(t, `PUT /issues/12.json |  | {"issue":{"notes":"Done","status_id":5}}`)
	f.must(t, "redmine", "update_issue", conn, map[string]any{"issue_id": "12", "priority": "urgent"})
	f.last(t, `PUT /issues/12.json |  | {"issue":{"priority_id":5}}`)
	f.must(t, "redmine", "update_issue", conn, map[string]any{"issue_id": "12", "status": "closed", "notes": "Done"})
	if got := f.hdr[len(f.hdr)-1].Get("X-Redmine-API-Key"); got != "k1" {
		t.Fatalf("key header %q", got)
	}
	_, err := f.run(t, "redmine", "create_user", conn, map[string]any{"login": "ada", "first_name": "Ada", "last_name": "L", "email": "ada@example.org"})
	if err == nil || !strings.Contains(err.Error(), "Login has already been taken") {
		t.Fatalf("taken: %v", err)
	}
}

func TestSnipeITManifestFailsOnAnErrorInsideA200(t *testing.T) {
	f := newFakeService(t, func(w http.ResponseWriter, r *http.Request, body string) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/hardware/bytag/LAP-1":
			_, _ = w.Write([]byte(`{"id":31,"asset_tag":"LAP-1","assigned_to":null}`))
		case "POST /api/v1/hardware/31/checkout":
			_, _ = w.Write([]byte(`{"status":"error","messages":"That asset is not available for checkout!","payload":null}`))
		case "GET /api/v1/hardware/bytag/GONE":
			_, _ = w.Write([]byte(`{"status":"error","messages":"Asset does not exist.","payload":null}`))
		default:
			w.WriteHeader(404)
		}
	})
	conn := map[string]any{"base_url": f.srv.URL, "api_key": "k1"}
	_, err := f.run(t, "snipe_it", "check_out_asset", conn, map[string]any{"asset_tag": "LAP-1", "user_id": "4", "note": "New starter"})
	if err == nil || !strings.Contains(err.Error(), "not available for checkout") {
		t.Fatalf("checkout: %v", err)
	}
	f.last(t, `POST /api/v1/hardware/31/checkout | Bearer k1 | {"assigned_user":4,"checkout_to_type":"user","note":"New starter"}`)
	if out := f.must(t, "snipe_it", "find_asset", conn, map[string]any{"asset_tag": "GONE"}); out["found"] != false {
		t.Fatalf("missing asset: %v", out)
	}
	// Checking in an asset nobody has is no change, not a request.
	before := len(f.seen)
	if out := f.must(t, "snipe_it", "check_in_asset", conn, map[string]any{"asset_tag": "LAP-1"}); out["was_checked_out"] != false || len(f.seen) != before+1 {
		t.Fatalf("checkin: %v %v", out, f.seen[before:])
	}
}

func TestServiceNowManifestFindsIncidentsByNumberAndStripsQueryOperators(t *testing.T) {
	f := newFakeService(t, func(w http.ResponseWriter, r *http.Request, body string) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/now/table/incident":
			_, _ = w.Write([]byte(`{"result":[{"sys_id":"9d385017c611228701d22104cc95c371","number":"INC0010001"}]}`))
		case "PATCH /api/now/table/incident/9d385017c611228701d22104cc95c371":
			_, _ = w.Write([]byte(`{"result":{"sys_id":"9d385017c611228701d22104cc95c371","number":"INC0010001","state":"Resolved"}}`))
		case "GET /api/now/table/sys_user":
			_, _ = w.Write([]byte(`{"result":[]}`))
		default:
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"error":{"message":"No Record found","detail":"Record doesn't exist"},"status":"failure"}`))
		}
	})
	conn := map[string]any{"base_url": f.srv.URL, "username": "int", "password": "pw"}
	out := f.must(t, "servicenow", "update_incident", conn, map[string]any{"incident": "INC0010001", "state": "Resolved", "work_notes": "Fixed"})
	if out["state"] != "Resolved" || !strings.HasPrefix(f.seen[0], "GET /api/now/table/incident?sysparm_fields=sys_id%2Cnumber&sysparm_limit=1&sysparm_query=number%3DINC0010001 ") {
		t.Fatalf("update: %v %v", out, f.seen)
	}
	f.must(t, "servicenow", "find_user", conn, map[string]any{"user_name_or_email": "ada^ORactive=true"})
	if !strings.Contains(f.seen[len(f.seen)-1], "sysparm_query=user_name%3DadaORactivetrue%5EORemail%3DadaORactivetrue") {
		t.Fatalf("query operators kept: %s", f.seen[len(f.seen)-1])
	}
	_, err := f.run(t, "servicenow", "get_record", conn, map[string]any{"table": "incident", "sys_id": "nope"})
	if err == nil || !strings.Contains(err.Error(), "No Record found: Record doesn't exist") {
		t.Fatalf("missing: %v", err)
	}
	if _, err := f.run(t, "servicenow", "query_table", conn, map[string]any{"table": "../x"}); err == nil {
		t.Fatal("a table name with a path in it was accepted")
	}
}

func TestBambooHRManifestSignsInWithTheKeyAndListsChanges(t *testing.T) {
	f := newFakeService(t, func(w http.ResponseWriter, r *http.Request, body string) {
		switch r.URL.Path {
		case "/api/gateway.php/example/v1/employees/changed":
			_, _ = w.Write([]byte(`{"latest":"2026-11-16T10:00:00+00:00","employees":{"42":{"id":"42","action":"Updated","lastChanged":"2026-11-16T09:00:00+00:00"}}}`))
		case "/api/gateway.php/example/v1/employees/directory":
			_, _ = w.Write([]byte(`{"employees":[{"id":"42","displayName":"Ada Lovelace","workEmail":"Ada@example.org","department":"R&D"}]}`))
		default:
			w.WriteHeader(404)
		}
	})
	conn := map[string]any{"base_url": f.srv.URL, "company_domain": "example.bamboohr.com", "api_key": "key1"}
	out := f.must(t, "bamboohr", "changed_employees", conn, map[string]any{"since": "2026-11-15T00:00:00Z"})
	f.last(t, "GET /api/gateway.php/example/v1/employees/changed?since=2026-11-15T00%3A00%3A00Z | Basic a2V5MTp4 | ")
	if asJSON(out["changes"]) != `[{"action":"Updated","employee_id":"42","last_changed":"2026-11-16T09:00:00+00:00"}]` {
		t.Fatalf("changes: %v", out)
	}
	if out = f.must(t, "bamboohr", "find_employee_by_email", conn, map[string]any{"email": "ada@example.org"}); out["employee_id"] != "42" {
		t.Fatalf("find: %v", out)
	}
}

func TestPagerDutyManifestPutsTheKeyInTheEventAndDedupsByStep(t *testing.T) {
	f := newFakeService(t, func(w http.ResponseWriter, r *http.Request, body string) {
		w.WriteHeader(202)
		_, _ = w.Write([]byte(`{"status":"success","message":"Event processed","dedup_key":"step-3"}`))
	})
	d := declarative(t, "pagerduty")
	d.client = func(bool, string, time.Duration) (*http.Client, error) { return f.srv.Client(), nil }
	conn := map[string]any{"base_url": f.srv.URL, "routing_key": "R0UT1NG"}
	out, err := d.Invoke(context.Background(), Call{Action: "trigger_alert", Connection: conn, IdempotencyKey: "step-3",
		Input: map[string]any{"summary": "Sync failed", "severity": "critical"}})
	if err != nil || out["dedup_key"] != "step-3" {
		t.Fatalf("trigger: %v %v", out, err)
	}
	f.last(t, `POST /v2/enqueue |  | {"client":"InCentru","dedup_key":"step-3","event_action":"trigger","payload":{"severity":"critical","source":"InCentru","summary":"Sync failed"},"routing_key":"R0UT1NG"}`)
	f.must(t, "pagerduty", "resolve_alert", conn, map[string]any{"dedup_key": "step-3"})
	f.last(t, `POST /v2/enqueue |  | {"dedup_key":"step-3","event_action":"resolve","routing_key":"R0UT1NG"}`)
}

func TestWebhookManifestsKeepTheWebhooksOwnQuery(t *testing.T) {
	f := newFakeService(t, func(w http.ResponseWriter, r *http.Request, body string) {
		if strings.HasPrefix(r.URL.Path, "/api/webhooks/") {
			_, _ = w.Write([]byte(`{"id":"m1","channel_id":"c1"}`))
			return
		}
		w.WriteHeader(202)
	})
	cl := func(key string) *Declarative {
		d := declarative(t, key)
		d.client = func(bool, string, time.Duration) (*http.Client, error) { return f.srv.Client(), nil }
		return d
	}
	teams := cl("microsoft_teams")
	if _, err := teams.Invoke(context.Background(), Call{Action: "send_message", Connection: map[string]any{"webhook_url": "http://x"},
		Input: map[string]any{"message": "Hi"}}); err == nil || !strings.Contains(err.Error(), "https://") {
		t.Fatalf("plain http accepted: %v", err)
	}
	// The fake is plain HTTP, so swap the check away for the request shape.
	teams.m.Checks = nil
	_, err := teams.Invoke(context.Background(), Call{Action: "send_message",
		Connection: map[string]any{"webhook_url": f.srv.URL + "/workflows/abc/triggers/manual/paths/invoke?api-version=1&sig=a%2Fb"},
		Input:      map[string]any{"title": "New starter", "message": "Ada starts Monday"}})
	if err != nil {
		t.Fatal(err)
	}
	got := f.seen[len(f.seen)-1]
	if !strings.HasPrefix(got, "POST /workflows/abc/triggers/manual/paths/invoke?api-version=1&sig=a%2Fb | ") ||
		!strings.Contains(got, `"text":"New starter"`) || !strings.Contains(got, `"text":"Ada starts Monday"`) {
		t.Fatalf("teams: %s", got)
	}
	discord := cl("discord")
	discord.m.Checks = nil
	out, err := discord.Invoke(context.Background(), Call{Action: "send_message",
		Connection: map[string]any{"webhook_url": f.srv.URL + "/api/webhooks/1/tok?thread_id=77"}, Input: map[string]any{"message": "@everyone hi"}})
	if err != nil || out["message_id"] != "m1" {
		t.Fatalf("discord: %v %v", out, err)
	}
	f.last(t, `POST /api/webhooks/1/tok?thread_id=77&wait=true |  | {"allowed_mentions":{"parse":[]},"content":"@everyone hi"}`)
}

func TestSCIMManifestQuotesFiltersAndPatchesActive(t *testing.T) {
	f := newFakeService(t, func(w http.ResponseWriter, r *http.Request, body string) {
		switch r.Method + " " + r.URL.Path {
		case "GET /scim/v2/Users":
			_, _ = w.Write([]byte(`{"totalResults":1,"Resources":[{"id":"u1","userName":"ada@example.org","active":true,"emails":[{"value":"other@example.org"},{"value":"ada@example.org","primary":true}]}]}`))
		case "PATCH /scim/v2/Users/u1":
			_, _ = w.Write([]byte(`{"id":"u1","active":false}`))
		default:
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"schemas":["urn:ietf:params:scim:api:messages:2.0:Error"],"detail":"Resource not found","status":"404"}`))
		}
	})
	conn := map[string]any{"base_url": f.srv.URL + "/scim/v2/", "token": "s1"}
	out := f.must(t, "scim", "find_user", conn, map[string]any{"user_name": "ada@example.org"})
	f.last(t, "GET /scim/v2/Users?count=1&filter=userName+eq+%22ada%40example.org%22 | Bearer s1 | ")
	if out["user_id"] != "u1" || out["email"] != "ada@example.org" {
		t.Fatalf("find: %v", out)
	}
	if _, err := f.run(t, "scim", "find_user", conn, map[string]any{"user_name": `x" or userName pr or "`}); err == nil {
		t.Fatal("a quote in a filter value was accepted")
	}
	f.must(t, "scim", "deactivate_user", conn, map[string]any{"user_id": "u1"})
	f.last(t, `PATCH /scim/v2/Users/u1 | Bearer s1 | {"Operations":[{"op":"replace","path":"active","value":false}],"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"]}`)
	if ct := f.hdr[len(f.hdr)-1].Get("Content-Type"); ct != "application/scim+json" {
		t.Fatalf("content type %q", ct)
	}
	if _, err := f.run(t, "scim", "add_to_group", conn, map[string]any{"group_id": "g9", "user_id": "u1"}); err == nil || !strings.Contains(err.Error(), "Resource not found") {
		t.Fatalf("missing group: %v", err)
	}
}
