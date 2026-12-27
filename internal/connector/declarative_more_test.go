// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
	"time"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// Each test pins the requests a manifest sends to its service.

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
		case "GET /ocs/v2.php/cloud/users/ada/groups":
			_, _ = w.Write([]byte(`{"ocs":{"meta":{"statuscode":200},"data":{"groups":["staff"]}}}`))
		case "GET /ocs/v2.php/cloud/users/details":
			_, _ = w.Write([]byte(`{"ocs":{"meta":{"statuscode":200},"data":{"users":{"ada":{"id":"ada","displayname":"Ada","email":"ada@example.org","enabled":true,"groups":["staff"]}}}}}`))
		default:
			w.WriteHeader(404)
		}
	})
	conn := map[string]any{"base_url": f.srv.URL, "username": "svc", "password": "pw"}
	_, err := f.run(t, "nextcloud", "create_user", conn, map[string]any{"user_id": "ada", "password": "x"})
	if e, ok := err.(*Error); !ok || e.Code != agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT || !strings.Contains(e.Text(), "User already exists") {
		t.Fatalf("exists: %v", err)
	}
	f.must(t, "nextcloud", "remove_from_group", conn, map[string]any{"user_id": "ada", "group_id": "staff"})
	f.last(t, `DELETE /ocs/v2.php/cloud/users/ada/groups | Basic c3ZjOnB3 | {"groupid":"staff"}`)
	out := f.must(t, "nextcloud", "find_users", conn, map[string]any{"query": "ad"})
	if asJSON(out["users"]) != `[{"display_name":"Ada","email":"ada@example.org","enabled":true,"groups":["staff"],"last_login":null,"user_id":"ada"}]` {
		t.Fatalf("find: %v", out)
	}
}

func TestGrafanaManifestPrefersTheTokenAndTreatsAnExistingMemberAsNoChange(t *testing.T) {
	members := `[]`
	f := newFakeService(t, func(w http.ResponseWriter, r *http.Request, body string) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/teams/search":
			_, _ = w.Write([]byte(`{"teams":[{"id":4,"name":"Engineering"}]}`))
		case "GET /api/teams/4/members":
			_, _ = w.Write([]byte(members))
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
	// Added by somebody else after the members were read: the answer says so, and it is no change.
	out := f.must(t, "grafana", "add_to_team", conn, map[string]any{"team": "Engineering", "user_id": "3"})
	f.last(t, `POST /api/teams/4/members | Bearer glsa_1 | {"userId":3}`)
	if out["added"] != true || out["changed"] != false {
		t.Fatalf("added meanwhile: %v", out)
	}
	// Already among the members: nothing is sent.
	members = `[{"userId":3,"teamId":4,"login":"ada","permission":0}]`
	out = f.must(t, "grafana", "add_to_team", conn, map[string]any{"team": "Engineering", "user_id": "3"})
	f.last(t, `GET /api/teams/4/members | Bearer glsa_1 | `)
	if out["added"] != true || out["changed"] != false {
		t.Fatalf("already a member: %v", out)
	}
	out = f.must(t, "grafana", "find_user", conn, map[string]any{"login_or_email": "ada@example.org"})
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
	d.client = func(clientTLS, time.Duration) (*http.Client, error) { return f.srv.Client(), nil }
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
	d.client = func(clientTLS, time.Duration) (*http.Client, error) { return f.srv.Client(), nil }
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
		d.client = func(clientTLS, time.Duration) (*http.Client, error) { return f.srv.Client(), nil }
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

func TestFreshdeskManifestNamesCodesAndSendsNotesAsHTML(t *testing.T) {
	f := newFakeService(t, func(w http.ResponseWriter, r *http.Request, body string) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v2/tickets/7":
			_, _ = w.Write([]byte(`{"id":7,"subject":"Cannot get my sign-in code","description":"<div>No code</div>","description_text":"No code arrives",` +
				`"status":2,"priority":3,"source":2,"type":"Question","tags":["2fa"],"requester_id":42,"responder_id":null,"group_id":5,` +
				`"requester":{"id":42,"name":"Ada Example","email":"ada@example.org","phone":null,"mobile":"+1 555 0100"}}`))
		case "GET /api/v2/tickets/7/conversations":
			w.Header().Set("Link", `<`+"http://"+r.Host+`/api/v2/tickets/7/conversations?page=2>;rel="next"`)
			_, _ = w.Write([]byte(`[{"id":90,"body":"<p>Tried twice</p>","body_text":"Tried twice","incoming":true,"private":false,"source":0,"user_id":42,"from_email":"ada@example.org","to_emails":["help@example.org"]},` +
				`{"id":91,"body_text":"Checking the directory","incoming":false,"private":true,"source":2,"user_id":3}]`))
		case "GET /api/v2/search/tickets":
			_, _ = w.Write([]byte(`{"total":31,"results":[{"id":7,"subject":"Cannot get my sign-in code","status":6,"priority":1,"requester_id":42}]}`))
		case "GET /api/v2/contacts":
			_, _ = w.Write([]byte(`[{"id":42,"name":"Ada Example","email":"ada@example.org","active":true}]`))
		case "GET /api/v2/contacts/autocomplete":
			_, _ = w.Write([]byte(`[{"id":42,"name":"Ada Example"}]`))
		case "GET /api/v2/contacts/42":
			_, _ = w.Write([]byte(`{"id":42,"name":"Ada Example","email":"ada@example.org","other_emails":[],"active":true,"custom_fields":{"student_number":"S-1001"}}`))
		case "POST /api/v2/tickets/7/notes":
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"id":92,"private":true}`))
		case "POST /api/v2/tickets/7/reply":
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"id":93}`))
		case "PUT /api/v2/tickets/7":
			_, _ = w.Write([]byte(`{"id":7,"status":3,"priority":4,"responder_id":3}`))
		case "PUT /api/v2/tickets/8":
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"description":"Validation failed","errors":[{"field":"status","message":"It should be one of these values: '2,3,4,5'","code":"invalid_value"}]}`))
		case "GET /api/v2/agents/me":
			_, _ = w.Write([]byte(`{"id":3,"type":"support_agent","contact":{"name":"Sam Doe","email":"sam@example.org"}}`))
		case "GET /api/v2/account":
			w.WriteHeader(403)
			_, _ = w.Write([]byte(`{"code":"access_denied","message":"You are not authorized to perform this action."}`))
		default:
			w.WriteHeader(404)
		}
	})
	conn := map[string]any{"base_url": f.srv.URL + "/", "api_key": "key1"}
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte("key1:X"))

	out := f.must(t, "freshdesk", "get_ticket", conn, map[string]any{"ticket_id": "7"})
	if f.seen[0] != `GET /api/v2/tickets/7?include=requester | `+basic+` | ` {
		t.Fatalf("ticket request: %v", f.seen)
	}
	f.last(t, `GET /api/v2/tickets/7/conversations?page=1&per_page=100 | `+basic+` | `)
	convs := `[{"author_id":"42","body":"Tried twice","conversation_id":"90","created_at":null,"from_email":"ada@example.org","incoming":true,"kind":"reply","private":false,"to_emails":["help@example.org"]},` +
		`{"author_id":"3","body":"Checking the directory","conversation_id":"91","created_at":null,"from_email":null,"incoming":false,"kind":"note","private":true,"to_emails":[]}]`
	if out["description"] != "No code arrives" || out["status"] != "open" || out["priority"] != "high" || out["source"] != "portal" ||
		out["requester_email"] != "ada@example.org" || out["requester_mobile"] != "+1 555 0100" || out["responder_id"] != nil ||
		out["group_id"] != "5" || asJSON(out["conversations"]) != convs || out["more_conversations"] != true {
		t.Fatalf("ticket: %v", out)
	}

	out = f.must(t, "freshdesk", "search_tickets", conn, map[string]any{"query": `"tag:'2fa' AND status:2"`})
	f.last(t, `GET /api/v2/search/tickets?page=1&query=%22tag%3A%272fa%27+AND+status%3A2%22 | `+basic+` | `)
	if asJSON(out["total"]) != "31" || asJSON(out["next_page"]) != "2" || asJSON(out["tickets"]) !=
		`[{"created_at":null,"due_by":null,"group_id":null,"priority":"low","requester_id":"42","responder_id":null,"status":"6","subject":"Cannot get my sign-in code","tags":[],"ticket_id":"7","type":null,"updated_at":null}]` {
		t.Fatalf("search: %v", out)
	}

	out = f.must(t, "freshdesk", "find_contacts", conn, map[string]any{"email": "ada@example.org"})
	f.last(t, `GET /api/v2/contacts?email=ada%40example.org&per_page=30 | `+basic+` | `)
	if asJSON(out["count"]) != "1" || asJSON(out["contacts"]) != `[{"active":true,"contact_id":"42","email":"ada@example.org","mobile":null,"name":"Ada Example","phone":null}]` {
		t.Fatalf("find: %v", out)
	}
	f.must(t, "freshdesk", "find_contacts", conn, map[string]any{"name": "Ada"})
	f.last(t, `GET /api/v2/contacts/autocomplete?term=Ada | `+basic+` | `)
	out = f.must(t, "freshdesk", "get_contact", conn, map[string]any{"contact_id": "42"})
	if asJSON(out["other_emails"]) != `[]` || asJSON(out["custom_fields"]) != `{"student_number":"S-1001"}` {
		t.Fatalf("contact: %v", out)
	}

	// A note is private unless asked; the plain text is escaped and its lines kept.
	out = f.must(t, "freshdesk", "add_note", conn, map[string]any{"ticket_id": "7", "body": "No alternative email <set>.\nAdd one & resend.",
		"notify_emails": "sam@example.org, "})
	f.last(t, `POST /api/v2/tickets/7/notes | `+basic+` | {"body":"No alternative email \u0026lt;set\u0026gt;.\u003cbr\u003eAdd one \u0026amp; resend.","notify_emails":["sam@example.org"],"private":true}`)
	if out["note_id"] != "92" || out["private"] != true {
		t.Fatalf("note: %v", out)
	}
	f.must(t, "freshdesk", "reply_to_ticket", conn, map[string]any{"ticket_id": "7", "body": "Hello"})
	f.last(t, `POST /api/v2/tickets/7/reply | `+basic+` | {"body":"Hello"}`)

	out = f.must(t, "freshdesk", "update_ticket", conn, map[string]any{"ticket_id": "7", "status": "Pending", "priority": "urgent", "responder_id": "3"})
	f.last(t, `PUT /api/v2/tickets/7 | `+basic+` | {"priority":4,"responder_id":3,"status":3}`)
	if out["status"] != "pending" || out["priority"] != "urgent" || out["responder_id"] != "3" {
		t.Fatalf("update: %v", out)
	}
	if _, err := f.run(t, "freshdesk", "update_ticket", conn, map[string]any{"ticket_id": "7", "status": "snoozed"}); err == nil ||
		!strings.Contains(err.Error(), "status is open, pending") {
		t.Fatalf("bad status: %v", err)
	}
	_, err := f.run(t, "freshdesk", "update_ticket", conn, map[string]any{"ticket_id": "8", "status": "6"})
	if e, ok := err.(*Error); !ok || e.Code != agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT ||
		!strings.Contains(e.Text(), "Validation failed: status It should be one of these values") {
		t.Fatalf("400: %v", err)
	}

	// The test signs in as the agent; the account's name needs an administrator, so it is optional.
	d := declarative(t, "freshdesk")
	d.client = func(clientTLS, time.Duration) (*http.Client, error) { return f.srv.Client(), nil }
	out, err = d.Test(context.Background(), conn)
	if err != nil || out["ok"] != true || out["name"] != "Sam Doe" || out["account"] != nil {
		t.Fatalf("test: %v %v", out, err)
	}
}

func TestFreshdeskManifestSearchesAndReadsArticles(t *testing.T) {
	long := strings.Repeat("<p>"+strings.Repeat("Step text. ", 300)+"</p>", 3)
	f := newFakeService(t, func(w http.ResponseWriter, r *http.Request, body string) {
		switch r.URL.Path {
		case "/api/v2/search/solutions":
			_, _ = w.Write([]byte(`[{"id":11,"title":"Set an alternative email for two-factor sign-in","status":2,"folder_id":4,"category_id":3,"updated_at":"2026-11-01T10:00:00Z","description":"<p>x</p>"},` +
				`{"id":12,"title":"Draft: new sign-in page","status":1,"folder_id":4,"category_id":3},` +
				`{"id":13,"title":"Reset your password","status":2,"folder_id":5,"category_id":3}]`))
		case "/api/v2/solutions/articles/11":
			_, _ = w.Write([]byte(`{"id":11,"title":"Set an alternative email for two-factor sign-in","status":2,"tags":["2fa"],"updated_at":"2026-11-01T10:00:00Z",` +
				`"description":"<p>Open <b>Security</b>.</p><ul><li>Add an alternative email</li><li>Confirm it</li></ul>","description_text":"Open Security. Add an alternative email Confirm it"}`))
		case "/api/v2/solutions/articles/12":
			_, _ = w.Write([]byte(`{"id":12,"title":"Plain","status":1,"description_text":"Only text"}`))
		case "/api/v2/solutions/articles/13":
			_, _ = w.Write([]byte(`{"id":13,"title":"Long","status":2,"description":` + asJSON(long) + `}`))
		default:
			w.WriteHeader(404)
		}
	})
	conn := map[string]any{"base_url": f.srv.URL + "/", "api_key": "key1"}
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte("key1:X"))

	out := f.must(t, "freshdesk", "search_articles", conn, map[string]any{"query": "alternative email 2FA", "limit": 1})
	f.last(t, `GET /api/v2/search/solutions?term=alternative+email+2FA | `+basic+` | `)
	if asJSON(out) != `{"articles":[{"article_id":"11","article_title":"Set an alternative email for two-factor sign-in","article_url":"`+f.srv.URL+
		`/support/solutions/articles/11","category_id":"3","folder_id":"4","status":"published","updated_at":"2026-11-01T10:00:00Z"}],"count":1}` {
		t.Fatalf("search: %s", asJSON(out))
	}
	out = f.must(t, "freshdesk", "search_articles", conn, map[string]any{"query": "sign-in"})
	if asJSON(out["count"]) != "2" {
		t.Fatalf("drafts are left out: %s", asJSON(out))
	}
	out = f.must(t, "freshdesk", "search_articles", conn, map[string]any{"query": "sign-in", "include_drafts": true})
	if asJSON(out["count"]) != "3" || asJSON(out["articles"].([]any)[1].(map[string]any)["status"]) != `"draft"` {
		t.Fatalf("drafts on request: %s", asJSON(out))
	}
	if _, err := f.run(t, "freshdesk", "search_articles", conn, map[string]any{"query": "x", "limit": 31}); err == nil {
		t.Fatal("limit over 30 is refused")
	}

	out = f.must(t, "freshdesk", "get_article", conn, map[string]any{"article_id": "11"})
	f.last(t, `GET /api/v2/solutions/articles/11 | `+basic+` | `)
	if out["article_text"] != "Open Security.\n\n- Add an alternative email\n- Confirm it" || out["more_parts"] != false ||
		asJSON(out["part"]) != "1" || out["article_url"] != f.srv.URL+"/support/solutions/articles/11" || asJSON(out["tags"]) != `["2fa"]` {
		t.Fatalf("article: %s", asJSON(out))
	}
	out = f.must(t, "freshdesk", "get_article", conn, map[string]any{"article_id": "12"})
	if out["article_text"] != "Only text" || out["status"] != "draft" {
		t.Fatalf("text only: %s", asJSON(out))
	}
	one := f.must(t, "freshdesk", "get_article", conn, map[string]any{"article_id": "13"})
	two := f.must(t, "freshdesk", "get_article", conn, map[string]any{"article_id": "13", "part": 2})
	if one["more_parts"] != true || len(one["article_text"].(string)) > 6000 || asJSON(two["part"]) != "2" ||
		!strings.HasPrefix(two["article_text"].(string), "Step text.") {
		t.Fatalf("long article: %d %v / %v %v", len(one["article_text"].(string)), one["more_parts"], two["part"], two["more_parts"])
	}
	for _, in := range []map[string]any{{"article_id": "1/2"}, {"article_id": "11", "part": 0}} {
		if _, err := f.run(t, "freshdesk", "get_article", conn, in); err == nil {
			t.Fatalf("%v is refused", in)
		}
	}
}

func TestConfluenceManifestCloudAndDataCenter(t *testing.T) {
	f := newFakeService(t, func(w http.ResponseWriter, r *http.Request, body string) {
		switch r.URL.Path {
		case "/wiki/rest/api/search", "/rest/api/search":
			_, _ = w.Write([]byte(`{"results":[{"content":{"id":"65601","type":"page","title":"Two-factor sign-in","space":{"key":"HELP"},"_links":{"webui":"/spaces/HELP/pages/65601/Two-factor+sign-in"}},` +
				`"title":"@@@hl@@@Two-factor@@@endhl@@@ sign-in","url":"/spaces/HELP/pages/65601","lastModified":"2026-11-02T09:00:00.000Z"}],"size":1}`))
		case "/wiki/api/v2/pages/65601":
			_, _ = w.Write([]byte(`{"id":"65601","title":"Two-factor sign-in","status":"current","version":{"createdAt":"2026-11-02T09:00:00.000Z"},` +
				`"body":{"view":{"value":"<h2>If no code arrives</h2><p>Set an alternative email.</p>"}},"_links":{"webui":"/spaces/HELP/pages/65601/Two-factor+sign-in"}}`))
		case "/rest/api/content/65601":
			_, _ = w.Write([]byte(`{"id":"65601","title":"Two-factor sign-in","status":"current","version":{"when":"2026-11-03T09:00:00.000Z"},` +
				`"body":{"view":{"value":"<p>Data Center text</p>"}},"_links":{"webui":"/display/HELP/Two-factor+sign-in"}}`))
		case "/wiki/api/v2/pages/404":
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"errors":[{"status":404,"code":"NOT_FOUND","title":"Not Found","detail":"Page 404 was not found"}]}`))
		case "/wiki/rest/api/user/current", "/rest/api/user/current":
			_, _ = w.Write([]byte(`{"type":"known","displayName":"Help Desk Bot"}`))
		default:
			w.WriteHeader(404)
		}
	})
	cloud := map[string]any{"base_url": f.srv.URL + "/wiki/", "email": "bot@example.org", "api_token": "tok1"}
	dc := map[string]any{"base_url": f.srv.URL, "token": "pat1"}
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte("bot@example.org:tok1"))

	out := f.must(t, "confluence", "search_articles", cloud, map[string]any{"query": `no "code" \ 2FA`, "space": "HELP"})
	f.last(t, `GET /wiki/rest/api/search?cql=type+%3D+page+AND+text+~+%22no+%5C%22code%5C%22+%5C%5C+2FA%22+AND+space+%3D+%22HELP%22&expand=content.space&limit=10 | `+basic+` | `)
	if asJSON(out) != `{"articles":[{"article_id":"65601","article_title":"Two-factor sign-in","article_url":"`+f.srv.URL+
		`/wiki/spaces/HELP/pages/65601/Two-factor+sign-in","space":"HELP","updated_at":"2026-11-02T09:00:00.000Z"}],"count":1}` {
		t.Fatalf("search: %s", asJSON(out))
	}
	out = f.must(t, "confluence", "get_article", cloud, map[string]any{"article_id": "65601"})
	f.last(t, `GET /wiki/api/v2/pages/65601?body-format=view | `+basic+` | `)
	if out["article_text"] != "If no code arrives\n\nSet an alternative email." || out["more_parts"] != false ||
		out["article_url"] != f.srv.URL+"/wiki/spaces/HELP/pages/65601/Two-factor+sign-in" || out["updated_at"] != "2026-11-02T09:00:00.000Z" {
		t.Fatalf("cloud article: %s", asJSON(out))
	}
	if _, err := f.run(t, "confluence", "get_article", cloud, map[string]any{"article_id": "404"}); err == nil || !strings.Contains(err.Error(), "Page 404 was not found") {
		t.Fatalf("error message: %v", err)
	}

	f.must(t, "confluence", "search_articles", dc, map[string]any{"query": "2FA", "limit": 5})
	f.last(t, `GET /rest/api/search?cql=type+%3D+page+AND+text+~+%222FA%22&expand=content.space&limit=5 | Bearer pat1 | `)
	out = f.must(t, "confluence", "get_article", dc, map[string]any{"article_id": "65601"})
	f.last(t, `GET /rest/api/content/65601?expand=body.view%2Cversion%2Cspace | Bearer pat1 | `)
	if out["article_text"] != "Data Center text" || out["article_url"] != f.srv.URL+"/display/HELP/Two-factor+sign-in" || out["updated_at"] != "2026-11-03T09:00:00.000Z" {
		t.Fatalf("data center article: %s", asJSON(out))
	}

	d := declarative(t, "confluence")
	d.client = func(clientTLS, time.Duration) (*http.Client, error) { return f.srv.Client(), nil }
	out, err := d.Test(context.Background(), dc)
	if err != nil || out["ok"] != true || out["name"] != "Help Desk Bot" {
		t.Fatalf("test: %v", out)
	}
	for _, conn := range []map[string]any{{"base_url": f.srv.URL}, {"base_url": f.srv.URL, "email": "bot@example.org"}, {"token": "pat1"}} {
		if _, err := f.run(t, "confluence", "search_articles", conn, map[string]any{"query": "x"}); err == nil {
			t.Fatalf("%v is refused", conn)
		}
	}
}
