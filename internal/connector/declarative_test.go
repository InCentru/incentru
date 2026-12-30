// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

func TestListSortsFitTheExpressionBudget(t *testing.T) {
	const count = 10_000
	rows := make([]any, count)
	want := make([]any, count)
	for i := range rows {
		name := fmt.Sprintf("name-%04d", i)
		want[i] = name
		rows[count-1-i] = map[string]any{"name": name}
	}
	for _, expr := range []string{
		"input.rows.sortBy(row, text(row.name)).map(row, row.name)",
		"input.rows.map(row, text(row.name)).sort()",
	} {
		t.Run(expr, func(t *testing.T) {
			out, err := evaluate(expr, map[string]any{"input": map[string]any{"rows": rows}})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(out, want) {
				t.Errorf("expected all %d names in ascending order", count)
			}
		})
	}
}

func TestEveryDeclarativeManifestLoads(t *testing.T) {
	cs, err := LoadDeclarative()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cs {
		if len(c.Manifest().Actions) == 0 {
			t.Errorf("%s has no actions", c.Manifest().Key)
		}
	}
}

func declarative(t *testing.T, key string) *Declarative {
	t.Helper()
	cs, err := LoadDeclarative()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cs {
		if c.Manifest().Key == key {
			return c.(*Declarative)
		}
	}
	t.Fatalf("no %s manifest", key)
	return nil
}

// A fake Okta org: the requests it saw, and canned answers.
type fakeOkta struct {
	srv    *httptest.Server
	seen   []string
	tokens atomic.Int32
}

func newFakeOkta(t *testing.T) *fakeOkta {
	f := &fakeOkta{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.seen = append(f.seen, r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("Authorization")+" "+string(body))
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/oauth2/v1/token":
			form, _ := url.ParseQuery(string(body))
			if form.Get("client_secret") != "s3cret" || form.Get("grant_type") != "client_credentials" {
				w.WriteHeader(401)
				_, _ = w.Write([]byte(`{"error":"invalid_client"}`))
				return
			}
			f.tokens.Add(1)
			_, _ = w.Write([]byte(`{"access_token":"tok-1","expires_in":3600}`))
		case r.Method == "GET" && r.URL.Path == "/api/v1/users":
			w.Header().Set("Link", `<`+f.srv.URL+`/api/v1/users?limit=2>; rel="self", <`+f.srv.URL+`/api/v1/users?after=00u2&limit=2>; rel="next"`)
			_, _ = w.Write([]byte(`[{"id":"00u1","status":"ACTIVE","profile":{"login":"ann@example.org","email":"ann@example.org","firstName":"Ann","lastName":"Lee"}},
				{"id":"00u2","status":"STAGED","profile":{"login":"bob"}}]`))
		case r.Method == "POST" && r.URL.Path == "/api/v1/users":
			if strings.Contains(string(body), `"login":"taken@example.org"`) {
				w.WriteHeader(400)
				_, _ = w.Write([]byte(`{"errorSummary":"Api validation failed: login","errorCauses":[{"errorSummary":"login: An object with this field already exists"}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"id":"00u9","status":"PROVISIONED"}`))
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/lifecycle/deactivate"):
			w.WriteHeader(400) // already deactivated
			_, _ = w.Write([]byte(`{"errorSummary":"already deactivated"}`))
		case r.Method == "DELETE" && strings.HasPrefix(r.URL.Path, "/api/v1/groups/"):
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"errorSummary":"Not found"}`))
		case r.Method == "GET" && r.URL.Path == "/api/v1/groups":
			_, _ = w.Write([]byte(`[{"id":"00g2","profile":{"name":"Sales"}},{"id":"00g1","profile":{"name":"Eng"}},{"profile":{"name":"no id"}}]`))
		case r.Method == "GET" && r.URL.Path == "/api/v1/limited":
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(429)
		case r.URL.Path == "/elsewhere":
			http.Redirect(w, r, "https://elsewhere.example/", http.StatusFound)
		default:
			w.WriteHeader(204)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func TestOktaManifestMatchesTheConnectorsOutputs(t *testing.T) {
	f := newFakeOkta(t)
	okta, ctx := declarative(t, "okta"), context.Background()
	conn := map[string]any{"org_url": f.srv.URL + "/", "api_token": "ssws-token"}
	do := func(action string, in map[string]any) map[string]any {
		t.Helper()
		out, err := okta.Invoke(ctx, Call{Action: action, Input: in, Connection: conn})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		return out
	}
	asJSON := func(v any) string {
		var b strings.Builder
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(v)
		return strings.TrimSpace(b.String())
	}

	out := do("list_users", map[string]any{"limit": float64(2), "search": "a"})
	if f.seen[0] != "GET /api/v1/users?limit=2&q=a SSWS ssws-token " {
		t.Fatalf("list_users sent %q", f.seen[0])
	}
	if out["count"] != float64(2) || out["next_after"] != "00u2" ||
		asJSON(out["rows"].([]any)[0]) != `{"admin":null,"created":"","email":"ann@example.org","firstName":"Ann","id":"00u1","lastLogin":"","lastName":"Lee","login":"ann@example.org","status":"ACTIVE"}` {
		t.Fatalf("list_users: %v", out)
	}

	out = do("create_user", map[string]any{"first_name": " Cy ", "last_name": "Ng", "email": "cy@example.org",
		"password": "pw", "activate": false, "profile": map[string]any{"department": "IT"}})
	if last := f.seen[len(f.seen)-1]; last != `POST /api/v1/users?activate=false SSWS ssws-token {"credentials":{"password":{"value":"pw"}},"profile":{"department":"IT","email":"cy@example.org","firstName":"Cy","lastName":"Ng","login":"cy@example.org"}}` {
		t.Fatalf("create_user sent %q", last)
	}
	if out["user_id"] != "00u9" || out["created"] != true {
		t.Fatalf("create_user: %v", out)
	}

	_, err := okta.Invoke(ctx, Call{Action: "create_user", Connection: conn,
		Input: map[string]any{"first_name": "A", "last_name": "B", "email": "x@example.org", "login": "taken@example.org"}})
	if e, ok := err.(*Error); !ok || e.Code != agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT ||
		e.Text() != "Okta POST /users failed: Api validation failed: login: login: An object with this field already exists" {
		t.Fatalf("a refused create: %v", err)
	}

	// The deactivation before a delete is best-effort; a member already gone is no change.
	if out := do("delete_user", map[string]any{"user_id": "00u1"}); out["deleted"] != true {
		t.Fatalf("delete_user: %v", out)
	}
	if out := do("group_remove_member", map[string]any{"group_id": "00g1", "user_id": "00u1"}); out["changed"] != false {
		t.Fatalf("group_remove_member: %v", out)
	}

	disc, err := okta.Discover(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	if asJSON(disc["containers"]) != `[{"dn":"00g1","path":"Eng"},{"dn":"00g2","path":"Sales"}]` ||
		len(disc["attributes"].([]any)) != 11 || !strings.HasPrefix(disc["naming_contexts"].([]any)[0].(string), "127.0.0.1:") {
		t.Fatalf("discover: %v", disc)
	}
	found, err := okta.Search(ctx, conn, Query{Text: " ann ", Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if asJSON(found) != `{"has_more":true,"items":[{"dn":"00u1","label":"Ann Lee <ann@example.org>"},{"dn":"00u2","label":"bob <bob>"}]}` {
		t.Fatalf("search: %s", asJSON(found))
	}
	if out, err := okta.Test(ctx, conn); err != nil || out["org"] != f.srv.URL {
		t.Fatalf("test: %v %v", out, err)
	}

	// OAuth client credentials: one token, reused.
	oauth := map[string]any{"org_url": f.srv.URL, "client_id": "app", "client_secret": "s3cret"}
	for range 2 {
		if _, err := okta.Invoke(ctx, Call{Action: "get_group", Input: map[string]any{"group_id": "00g1"}, Connection: oauth}); err != nil {
			t.Fatal(err)
		}
	}
	if f.tokens.Load() != 1 || !strings.Contains(f.seen[len(f.seen)-1], " Bearer tok-1 ") {
		t.Fatalf("tokens minted %d, last request %q", f.tokens.Load(), f.seen[len(f.seen)-1])
	}
	oauth["client_secret"] = "wrong"
	_, err = okta.Invoke(ctx, Call{Action: "get_group", Input: map[string]any{"group_id": "00g1"}, Connection: oauth})
	if e, ok := err.(*Error); !ok || e.Code != agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED || !e.NoSideEffects {
		t.Fatalf("a refused grant: %v", err)
	}
}

// A request never leaves the connection's API: path input is a segment, `..` is refused, and a
// redirect is not followed.
func TestDeclarativeRequestsStayOnTheAPI(t *testing.T) {
	f := newFakeOkta(t)
	okta, ctx := declarative(t, "okta"), context.Background()
	conn := map[string]any{"org_url": f.srv.URL, "api_token": "ssws-token"}

	if _, err := okta.Invoke(ctx, Call{Action: "get_user", Input: map[string]any{"user_id": "../../../admin?x=1#y"}, Connection: conn}); err != nil {
		t.Fatal(err)
	}
	if last := f.seen[len(f.seen)-1]; !strings.HasPrefix(last, "GET /api/v1/users/..%2F..%2F..%2Fadmin%3Fx=1%23y ") {
		t.Fatalf("the id was not one segment: %q", last)
	}
	n := len(f.seen)
	_, err := okta.Invoke(ctx, Call{Action: "get_user", Input: map[string]any{"user_id": ".."}, Connection: conn})
	if e, ok := err.(*Error); !ok || e.Code != agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT || len(f.seen) != n {
		t.Fatalf("a dot segment: %v", err)
	}

	d := &Declarative{m: &Module{Key: "t", Name: "T", BaseURL: "conn.base", Actions: map[string]*DeclOp{
		"go": {Requests: []DeclReq{{Name: "x", Method: "GET", Path: "input.path"}}, Output: "{'status': r.x.status}"},
	}}, client: guardedClient, sleep: sleepCtx}
	for path, code := range map[string]agentv2.ErrorCode{
		"//elsewhere.example/x":     agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT,
		"https://elsewhere.example": agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT,
		"/limited":                  agentv2.ErrorCode_ERROR_CODE_RATE_LIMITED,
	} {
		_, err := d.Invoke(ctx, Call{Action: "go", Input: map[string]any{"path": path}, Connection: map[string]any{"base": f.srv.URL + "/api/v1"}})
		if e, ok := err.(*Error); !ok || e.Code != code {
			t.Errorf("%s: %v", path, err)
		}
	}
	out, err := d.Invoke(ctx, Call{Action: "go", Input: map[string]any{"path": "/elsewhere"}, Connection: map[string]any{"base": f.srv.URL}})
	if err == nil || out != nil {
		t.Fatalf("a redirect: %v %v", out, err)
	}
	if !reflect.DeepEqual(okta.Supports("search"), true) || d.Supports("search") {
		t.Fatal("Supports")
	}
}

func TestEntraIDManifestEscapesFiltersAndTreatsAnExistingMemberAsNoChange(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		seen = append(seen, r.Method+" "+r.URL.RequestURI()+" "+string(body))
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/oauth2/v2.0/token"):
			_, _ = w.Write([]byte(`{"access_token":"graph-tok","expires_in":3600}`))
		case r.URL.Path == "/v1.0/users":
			_, _ = w.Write([]byte(`{"value":[{"id":"u1","displayName":"O'Neil","userPrincipalName":"oneil@example.org"}],"@odata.nextLink":"next-page"}`))
		case strings.HasSuffix(r.URL.Path, "/members/$ref"):
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":{"code":"Request_BadRequest","message":"One or more added object references already exist for the following modified properties: 'members'."}}`))
		}
	}))
	defer srv.Close()
	entra, ctx := declarative(t, "entra_id"), context.Background()
	conn := map[string]any{"tenant_id": "contoso.example", "client_id": "app", "client_secret": "s",
		"authority_host": srv.URL, "graph_base": srv.URL + "/v1.0/"}

	out, err := entra.Invoke(ctx, Call{Action: "list_users", Input: map[string]any{"search": "o'n"}, Connection: conn})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(seen[0], "POST /contoso.example/oauth2/v2.0/token ") || !strings.Contains(seen[0], "scope="+url.QueryEscape(srv.URL+"/.default")) {
		t.Fatalf("token request %q", seen[0])
	}
	want := "GET /v1.0/users?$filter=" + url.QueryEscape("startswith(displayName,'o''n') or startswith(userPrincipalName,'o''n') or startswith(mail,'o''n')") +
		"&$select=" + url.QueryEscape("id,displayName,userPrincipalName,mail,accountEnabled,jobTitle,createdDateTime") + "&$top=100 "
	if seen[1] != want {
		t.Fatalf("list_users sent\n%q\nwant\n%q", seen[1], want)
	}
	if out["next_link"] != "next-page" || out["count"] != float64(1) || out["rows"].([]any)[0].(map[string]any)["displayName"] != "O'Neil" {
		t.Fatalf("list_users: %v", out)
	}

	out, err = entra.Invoke(ctx, Call{Action: "group_add_member", Input: map[string]any{"group_id": "g1", "user_id": "u1"}, Connection: conn})
	if err != nil || out["changed"] != false {
		t.Fatalf("group_add_member: %v %v", out, err)
	}
	if last := seen[len(seen)-1]; last != `POST /v1.0/groups/g1/members/$ref {"@odata.id":"`+srv.URL+`/v1.0/directoryObjects/u1"}` {
		t.Fatalf("group_add_member sent %q", last)
	}
}

func TestKeycloakManifestMergesUpdatesAndWalksTheGroupTree(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		seen = append(seen, r.Method+" "+r.URL.RequestURI()+" "+string(body))
		w.Header().Set("Content-Type", "application/json")
		base := "/admin/realms/a%2Fb"
		switch {
		case r.URL.Path == "/realms/master/protocol/openid-connect/token":
			_, _ = w.Write([]byte(`{"access_token":"kc-tok","expires_in":60}`))
		case r.URL.RawPath == base || r.URL.EscapedPath() == base:
			_, _ = w.Write([]byte(`{"realm":"a/b"}`))
		case r.Method == "POST" && r.URL.EscapedPath() == base+"/users":
			w.Header().Set("Location", "http://kc"+base+"/users/new-id")
			w.WriteHeader(201)
		case r.Method == "GET" && r.URL.EscapedPath() == base+"/users/u1":
			_, _ = w.Write([]byte(`{"id":"u1","username":"ann","enabled":true,"attributes":{"dept":["IT"],"site":["A"]}}`))
		case r.Method == "GET" && r.URL.EscapedPath() == base+"/roles/nope":
			w.WriteHeader(200)
			_, _ = w.Write([]byte(`{}`))
		case r.Method == "GET" && r.URL.EscapedPath() == base+"/groups":
			_, _ = w.Write([]byte(`[{"id":"g2","name":"Sales","path":"/Sales"},{"id":"g1","name":"Eng","path":"/Eng","subGroups":[{"id":"g3","name":"Ops","path":"/Eng/Ops"}]}]`))
		default:
			w.WriteHeader(204)
		}
	}))
	defer srv.Close()
	kc, ctx := declarative(t, "keycloak"), context.Background()
	conn := map[string]any{"server_url": srv.URL, "realm": "a/b", "auth_realm": "master", "username": "admin", "password": "pw"}
	do := func(action string, in map[string]any) map[string]any {
		t.Helper()
		out, err := kc.Invoke(ctx, Call{Action: action, Input: in, Connection: conn})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		return out
	}

	if out := do("create_user", map[string]any{"username": "cy", "email": "cy@example.org", "enabled": false}); out["user_id"] != "new-id" {
		t.Fatalf("create_user: %v", out)
	}
	if !strings.Contains(seen[0], "grant_type=password") || !strings.Contains(seen[0], "client_id=admin-cli") ||
		seen[1] != `POST /admin/realms/a%2Fb/users {"email":"cy@example.org","enabled":false,"username":"cy"}` {
		t.Fatalf("create_user sent %q", seen[:2])
	}

	do("update_user", map[string]any{"user_id": "u1", "changes": map[string]any{"firstName": "Ann", "attributes": map[string]any{"site": []any{"B"}}}})
	if last := seen[len(seen)-1]; last != `PUT /admin/realms/a%2Fb/users/u1 {"attributes":{"dept":["IT"],"site":["B"]},"enabled":true,"firstName":"Ann","id":"u1","username":"ann"}` {
		t.Fatalf("update_user sent %q", last)
	}

	n := len(seen)
	_, err := kc.Invoke(ctx, Call{Action: "assign_realm_role", Input: map[string]any{"user_id": "u1", "role_name": "nope"}, Connection: conn})
	if e, ok := err.(*Error); !ok || e.Code != agentv2.ErrorCode_ERROR_CODE_NOT_FOUND || len(seen) != n+1 {
		t.Fatalf("an unknown role: %v, %d requests", err, len(seen)-n)
	}

	if out, err := kc.Test(ctx, conn); err != nil || out["realm"] != "a/b" {
		t.Fatalf("test: %v %v", out, err)
	}
	disc, err := kc.Discover(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(disc["containers"])
	if string(raw) != `[{"dn":"g1","path":"/Eng"},{"dn":"g3","path":"/Eng/Ops"},{"dn":"g2","path":"/Sales"}]` {
		t.Fatalf("discover: %s", raw)
	}
}

func TestGoogleWorkspaceManifestSignsAsTheServiceAccountAndSanitizesSearch(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	var seen []string
	var claims map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		seen = append(seen, r.Method+" "+r.URL.RequestURI())
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/token":
			form, _ := url.ParseQuery(string(body))
			parts := strings.Split(form.Get("assertion"), ".")
			digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
			sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
			if rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, digest[:], sig) != nil {
				w.WriteHeader(400)
				return
			}
			raw, _ := base64.RawURLEncoding.DecodeString(parts[1])
			_ = json.Unmarshal(raw, &claims)
			_, _ = w.Write([]byte(`{"access_token":"g-tok","expires_in":3600}`))
		case r.URL.Path == "/users" && strings.Contains(r.URL.Query().Get("query"), "email:"):
			_, _ = w.Write([]byte(`{"users":[{"primaryEmail":"ann@example.org","name":{"fullName":"Ann Lee"}}]}`))
		case r.URL.Path == "/users" && strings.Contains(r.URL.Query().Get("query"), "givenName:"):
			_, _ = w.Write([]byte(`{"users":[{"primaryEmail":"ann@example.org"},{"primaryEmail":"anna@example.org","name":{"fullName":"anna@example.org"}}]}`))
		case r.URL.Path == "/customer/my_customer/orgunits":
			_, _ = w.Write([]byte(`{"organizationUnits":[{"orgUnitPath":"/Sales/Team"},{"orgUnitPath":"/Eng"}]}`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()
	gw, ctx := *declarative(t, "google_workspace"), context.Background()
	m := *gw.m
	m.BaseURL = "'" + srv.URL + "'"
	gw.m = &m
	conn := map[string]any{"subject": "admin@example.org", "service_account_json": map[string]any{
		"client_email": "sa@project.iam.gserviceaccount.com", "token_uri": srv.URL + "/token",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))}}

	found, err := gw.Search(ctx, conn, Query{Text: `an'n" OR x`, Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if claims["sub"] != "admin@example.org" || claims["iss"] != "sa@project.iam.gserviceaccount.com" ||
		!strings.Contains(claims["scope"].(string), "admin.directory.orgunit") {
		t.Fatalf("assertion claims %v", claims)
	}
	if want := "GET /users?customer=my_customer&maxResults=2&orderBy=email&query=" + url.QueryEscape("email:ann OR x*"); seen[1] != want {
		t.Fatalf("search sent %q, want %q", seen[1], want)
	}
	raw, _ := json.Marshal(found)
	if len(seen) != 3 || !strings.Contains(string(raw), `"dn":"anna@example.org","label":"anna@example.org"`) || found["has_more"] != true {
		t.Fatalf("search: %s after %d requests", raw, len(seen))
	}

	disc, err := gw.Discover(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(disc["containers"])
	if string(raw) != `[{"dn":"/","path":"/ (top)"},{"dn":"/Eng","path":"Eng"},{"dn":"/Sales/Team","path":"Sales / Team"}]` {
		t.Fatalf("discover: %s", raw)
	}
}

func TestLLMManifestSendsAChatAndReturnsTheModelsToolCalls(t *testing.T) {
	var auth string
	var sent map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"small"},{"id":"large"}]}`))
		case "POST /v1/chat/completions":
			_ = json.NewDecoder(r.Body).Decode(&sent)
			_, _ = w.Write([]byte(`{"model":"small","choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":null,
				"tool_calls":[{"id":"c1","type":"function","function":{"name":"find_page","arguments":"{\"q\":\"accounts\"}"}}]}}],
				"usage":{"prompt_tokens":12,"completion_tokens":5}}`))
		default:
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"no such route"}}`))
		}
	}))
	defer srv.Close()
	llm, ctx := declarative(t, "llm"), context.Background()
	llm.client = func(clientTLS, time.Duration) (*http.Client, error) { return srv.Client(), nil }
	conn := map[string]any{"base_url": srv.URL + "/v1/", "api_key": "k-test", "model": "small"}

	out, err := llm.Invoke(ctx, Call{Action: "chat", Connection: conn, Input: map[string]any{
		"messages": []any{map[string]any{"role": "user", "content": "open accounts"}},
		"tools":    []any{map[string]any{"type": "function", "function": map[string]any{"name": "find_page"}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer k-test" || sent["model"] != "small" || sent["stream"] != false {
		t.Fatalf("request: auth=%q body=%v", auth, sent)
	}
	if _, has := sent["temperature"]; has {
		t.Fatalf("an unset option was sent: %v", sent)
	}
	calls, _ := out["tool_calls"].([]any)
	if len(calls) != 1 || out["finish_reason"] != "tool_calls" || out["content"] != nil {
		t.Fatalf("output: %v", out)
	}

	// A model with no key: nothing is sent as one. No model named anywhere: refused before a call.
	auth = "unset"
	if _, err := llm.Invoke(ctx, Call{Action: "list_models", Connection: map[string]any{"base_url": srv.URL + "/v1"}}); err != nil || auth != "" {
		t.Fatalf("no key: %v auth=%q", err, auth)
	}
	_, err = llm.Invoke(ctx, Call{Action: "chat", Connection: map[string]any{"base_url": srv.URL + "/v1"},
		Input: map[string]any{"messages": []any{map[string]any{"role": "user", "content": "hi"}}}})
	if e, ok := err.(*Error); !ok || e.Code != agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT {
		t.Fatalf("no model: %v", err)
	}
}

// A fake service for the connectors below: every request it receives is kept as
// "METHOD request-URI | Authorization | body", and reply answers it.
type fakeService struct {
	srv  *httptest.Server
	mu   sync.Mutex
	seen []string
	hdr  []http.Header
}

func newFakeService(t *testing.T, reply func(w http.ResponseWriter, r *http.Request, body string)) *fakeService {
	f := &fakeService{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.seen = append(f.seen, r.Method+" "+r.URL.RequestURI()+" | "+r.Header.Get("Authorization")+" | "+string(raw))
		f.hdr = append(f.hdr, r.Header.Clone())
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		reply(w, r, string(raw))
	}))
	t.Cleanup(f.srv.Close)
	return f
}

// run invokes one action of the manifest key against the fake service.
func (f *fakeService) run(t *testing.T, key, action string, conn, in map[string]any) (map[string]any, error) {
	t.Helper()
	d := declarative(t, key)
	d.client = func(clientTLS, time.Duration) (*http.Client, error) { return f.srv.Client(), nil }
	return d.Invoke(context.Background(), Call{Action: action, Input: in, Connection: conn})
}

func (f *fakeService) must(t *testing.T, key, action string, conn, in map[string]any) map[string]any {
	t.Helper()
	out, err := f.run(t, key, action, conn, in)
	if err != nil {
		t.Fatalf("%s %s: %v", key, action, err)
	}
	return out
}

func (f *fakeService) last(t *testing.T, want string) {
	t.Helper()
	if len(f.seen) == 0 || f.seen[len(f.seen)-1] != want {
		t.Fatalf("last request %v, want %q", f.seen, want)
	}
}

func asJSON(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

func TestSlackManifestPostsAndTreatsOkFalseAsAFailure(t *testing.T) {
	f := newFakeService(t, func(w http.ResponseWriter, r *http.Request, body string) {
		switch r.URL.Path {
		case "/api/chat.postMessage":
			_, _ = w.Write([]byte(`{"ok":true,"channel":"C1","ts":"1700000000.000100"}`))
		case "/api/users.lookupByEmail":
			if r.URL.Query().Get("email") == "ada@example.org" {
				_, _ = w.Write([]byte(`{"ok":true,"user":{"id":"U1","name":"ada","real_name":"Ada Example","profile":{"email":"ada@example.org"}}}`))
				return
			}
			_, _ = w.Write([]byte(`{"ok":false,"error":"users_not_found"}`))
		case "/api/conversations.invite":
			_, _ = w.Write([]byte(`{"ok":false,"error":"already_in_channel"}`))
		case "/api/conversations.kick":
			_, _ = w.Write([]byte(`{"ok":false,"error":"cant_kick_self"}`))
		case "/api/conversations.list":
			_, _ = w.Write([]byte(`{"ok":true,"channels":[{"id":"C1","name":"general","is_private":false,"num_members":4}],"response_metadata":{"next_cursor":"dGVhbQ=="}}`))
		case "/api/auth.test":
			_, _ = w.Write([]byte(`{"ok":true,"team":"Example","user":"bot"}`))
		default:
			w.WriteHeader(404)
		}
	})
	conn := map[string]any{"bot_token": "xoxb-1", "base_url": f.srv.URL + "/api/"}

	out := f.must(t, "slack", "send_message", conn, map[string]any{"channel": "C1", "text": "Hello", "thread_ts": "1.2"})
	f.last(t, `POST /api/chat.postMessage | Bearer xoxb-1 | {"channel":"C1","text":"Hello","thread_ts":"1.2"}`)
	if out["ts"] != "1700000000.000100" || out["sent"] != true {
		t.Fatalf("send: %v", out)
	}

	out = f.must(t, "slack", "find_user_by_email", conn, map[string]any{"email": "ada@example.org"})
	f.last(t, "GET /api/users.lookupByEmail?email=ada%40example.org | Bearer xoxb-1 | ")
	if out["found"] != true || out["user_id"] != "U1" || out["real_name"] != "Ada Example" {
		t.Fatalf("find: %v", out)
	}
	if out = f.must(t, "slack", "find_user_by_email", conn, map[string]any{"email": "nobody@example.org"}); out["found"] != false {
		t.Fatalf("unknown email: %v", out)
	}

	// Slack answers 200 with ok:false: an unknown channel is not a success, but "already in" is no change.
	out = f.must(t, "slack", "invite_to_channel", conn, map[string]any{"channel": "C1", "user_id": "U1"})
	f.last(t, `POST /api/conversations.invite | Bearer xoxb-1 | {"channel":"C1","users":"U1"}`)
	if out["changed"] != false {
		t.Fatalf("invite: %v", out)
	}
	if _, err := f.run(t, "slack", "remove_from_channel", conn, map[string]any{"channel": "C1", "user_id": "U1"}); err == nil ||
		!strings.Contains(err.Error(), "cant_kick_self") {
		t.Fatalf("kick should fail with Slack's reason: %v", err)
	}

	out = f.must(t, "slack", "list_channels", conn, map[string]any{})
	f.last(t, "GET /api/conversations.list?exclude_archived=true&limit=200&types=public_channel | Bearer xoxb-1 | ")
	if out["next_cursor"] != "dGVhbQ==" || out["count"] != int64(1) && out["count"] != float64(1) {
		t.Fatalf("list: %v", out)
	}

	d := declarative(t, "slack")
	d.client = func(clientTLS, time.Duration) (*http.Client, error) { return f.srv.Client(), nil }
	if tested, err := d.Test(context.Background(), conn); err != nil || tested["team"] != "Example" {
		t.Fatalf("test: %v %v", tested, err)
	}
	f.last(t, "POST /api/auth.test | Bearer xoxb-1 | ")
}

func TestMattermostManifestPostsFindsAndDeactivates(t *testing.T) {
	f := newFakeService(t, func(w http.ResponseWriter, r *http.Request, body string) {
		switch r.Method + " " + r.URL.Path {
		case "POST /api/v4/posts":
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"id":"p1","channel_id":"ch1"}`))
		case "GET /api/v4/users/email/ada@example.org":
			_, _ = w.Write([]byte(`{"id":"u1","username":"ada","email":"ada@example.org","first_name":"Ada","last_name":"Example","delete_at":0}`))
		case "GET /api/v4/users/email/gone@example.org":
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"message":"Unable to find the user."}`))
		case "GET /api/v4/teams/t1/channels":
			_, _ = w.Write([]byte(`[{"id":"c1","name":"town-square","display_name":"Town Square","type":"O"}]`))
		case "GET /api/v4/users/u1":
			_, _ = w.Write([]byte(`{"id":"u1","username":"ada","delete_at":0}`))
		case "DELETE /api/v4/users/u1":
			_, _ = w.Write([]byte(`{"status":"OK"}`))
		case "POST /api/v4/channels/c1/members":
			w.WriteHeader(403)
			_, _ = w.Write([]byte(`{"id":"api.context.permissions.app_error","message":"You do not have the appropriate permissions."}`))
		default:
			w.WriteHeader(404)
		}
	})
	conn := map[string]any{"base_url": f.srv.URL + "/", "access_token": "pat-1"}

	out := f.must(t, "mattermost", "post_message", conn, map[string]any{"channel_id": "ch1", "message": "Hi", "root_id": "p0"})
	f.last(t, `POST /api/v4/posts | Bearer pat-1 | {"channel_id":"ch1","message":"Hi","root_id":"p0"}`)
	if out["post_id"] != "p1" || out["posted"] != true {
		t.Fatalf("post: %v", out)
	}
	out = f.must(t, "mattermost", "find_user_by_email", conn, map[string]any{"email": "ada@example.org"})
	if out["found"] != true || out["user_id"] != "u1" || out["deactivated"] != false {
		t.Fatalf("find: %v", out)
	}
	if out = f.must(t, "mattermost", "find_user_by_email", conn, map[string]any{"email": "gone@example.org"}); out["found"] != false {
		t.Fatalf("missing user: %v", out)
	}
	out = f.must(t, "mattermost", "list_channels", conn, map[string]any{"team_id": "t1", "per_page": 1})
	f.last(t, "GET /api/v4/teams/t1/channels?page=0&per_page=1 | Bearer pat-1 | ")
	if asJSON(out["channels"]) != `[{"display_name":"Town Square","id":"c1","name":"town-square","purpose":null,"type":"O"}]` || out["next_page"] == nil {
		t.Fatalf("list: %v", out)
	}
	f.must(t, "mattermost", "deactivate_user", conn, map[string]any{"user_id": "u1"})
	f.last(t, "DELETE /api/v4/users/u1 | Bearer pat-1 | ")
	_, err := f.run(t, "mattermost", "add_to_channel", conn, map[string]any{"channel_id": "c1", "user_id": "u1"})
	if e, ok := err.(*Error); !ok || e.Code != agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED || !strings.Contains(e.Text(), "appropriate permissions") {
		t.Fatalf("403: %v", err)
	}
}

func TestGitHubManifestSendsItsHeadersAndEscapesPathValues(t *testing.T) {
	f := newFakeService(t, func(w http.ResponseWriter, r *http.Request, body string) {
		switch r.Method + " " + r.URL.Path {
		case "GET /orgs/example-org/members":
			if r.URL.Query().Get("role") == "admin" {
				_, _ = w.Write([]byte(`[{"login":"grace","id":2,"type":"User"}]`))
				return
			}
			w.Header().Set("Link", `<`+"http://"+r.Host+`/orgs/example-org/members?per_page=1&page=2>; rel="next"`)
			_, _ = w.Write([]byte(`[{"login":"ada","id":1,"type":"User"}]`))
		case "POST /orgs/example-org/invitations":
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"id":9,"email":"ada@example.org"}`))
		case "POST /repos/example-org/tools/issues":
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"id":77,"number":12,"html_url":"https://github.example/example-org/tools/issues/12"}`))
		case "GET /orgs/example-org/teams/core/memberships/ada":
			_, _ = w.Write([]byte(`{"role":"member","state":"active"}`))
		case "DELETE /orgs/example-org/teams/core/memberships/ada":
			w.WriteHeader(204)
		case "PUT /orgs/example-org/teams/core/memberships/ada":
			_, _ = w.Write([]byte(`{"role":"member","state":"pending"}`))
		default:
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"message":"Not Found"}`))
		}
	})
	conn := map[string]any{"base_url": f.srv.URL, "organisation": "example-org", "token": "ghp_1"}

	out := f.must(t, "github", "list_members", conn, map[string]any{"per_page": 1})
	if want := "GET /orgs/example-org/members?page=1&per_page=1&role=all | Bearer ghp_1 | "; f.seen[0] != want {
		t.Fatalf("sent %q, want %q", f.seen[0], want)
	}
	// Who is an owner is asked for apart.
	f.last(t, "GET /orgs/example-org/members?page=1&per_page=100&role=admin | Bearer ghp_1 | ")
	h := f.hdr[len(f.hdr)-1]
	if h.Get("Accept") != "application/vnd.github+json" || h.Get("X-GitHub-Api-Version") != "2022-11-28" {
		t.Fatalf("headers: %v", h)
	}
	if out["next_page"] != "2" || asJSON(out["members"]) != `[{"admin":false,"id":1,"login":"ada","two_step":null}]` {
		t.Fatalf("members: %v", out)
	}
	f.must(t, "github", "invite_member", conn, map[string]any{"email": "ada@example.org"})
	f.last(t, `POST /orgs/example-org/invitations | Bearer ghp_1 | {"email":"ada@example.org","role":"direct_member"}`)
	if _, err := f.run(t, "github", "invite_member", conn, map[string]any{}); err == nil {
		t.Fatal("an invitation with neither username nor email was sent")
	}

	out = f.must(t, "github", "create_issue", conn, map[string]any{"repository": "tools", "title": "Add a logo", "labels": []any{"design"}})
	f.last(t, `POST /repos/example-org/tools/issues | Bearer ghp_1 | {"labels":["design"],"title":"Add a logo"}`)
	if out["number"] != float64(12) || !strings.HasSuffix(out["url"].(string), "/issues/12") {
		t.Fatalf("issue: %v", out)
	}
	if out = f.must(t, "github", "add_to_team", conn, map[string]any{"team_slug": "core", "username": "ada"}); out["state"] != "pending" {
		t.Fatalf("team: %v", out)
	}
	f.must(t, "github", "remove_from_team", conn, map[string]any{"team_slug": "core", "username": "ada"})
	f.last(t, "DELETE /orgs/example-org/teams/core/memberships/ada | Bearer ghp_1 | ")
	// A value stays one path segment: it cannot climb out of it.
	_, err := f.run(t, "github", "remove_member", conn, map[string]any{"username": "../../admin"})
	if err == nil || f.seen[len(f.seen)-1] != "DELETE /orgs/example-org/members/..%2F..%2Fadmin | Bearer ghp_1 | " {
		t.Fatalf("dot segments: %v %v", err, f.seen[len(f.seen)-1])
	}
	if _, err = f.run(t, "github", "remove_member", conn, map[string]any{"username": "no/one"}); err == nil || !strings.Contains(err.Error(), "Not Found") ||
		f.seen[len(f.seen)-1] != "DELETE /orgs/example-org/members/no%2Fone | Bearer ghp_1 | " {
		t.Fatalf("slash in a value: %v %v", err, f.seen[len(f.seen)-1])
	}
}

func TestGitLabManifestUsesAPrivateTokenAndEncodedGroupPaths(t *testing.T) {
	f := newFakeService(t, func(w http.ResponseWriter, r *http.Request, body string) {
		switch r.Method + " " + r.URL.EscapedPath() {
		case "GET /api/v4/users":
			_, _ = w.Write([]byte(`[{"id":5,"username":"ada","name":"Ada Example","state":"active","web_url":"x"}]`))
		case "POST /api/v4/groups/my-group%2Fsub/members":
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"id":5,"access_level":30}`))
		case "GET /api/v4/users/5", "GET /api/v4/users/6":
			_, _ = w.Write([]byte(`{"id":5,"state":"active"}`))
		case "POST /api/v4/users/5/block":
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`true`))
		case "POST /api/v4/users/6/block":
			w.WriteHeader(403)
			_, _ = w.Write([]byte(`{"message":"403 Forbidden - Cannot block a user blocked through LDAP"}`))
		case "POST /api/v4/projects/my-group%2Ftools/issues":
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"id":84,"iid":14,"web_url":"https://gitlab.example/my-group/tools/-/issues/14"}`))
		default:
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"message":"404 Not found"}`))
		}
	})
	conn := map[string]any{"base_url": f.srv.URL + "/", "access_token": "glpat-1"}
	token := func() string { return f.hdr[len(f.hdr)-1].Get("PRIVATE-TOKEN") }

	out := f.must(t, "gitlab", "find_user", conn, map[string]any{"username": "ada"})
	f.last(t, "GET /api/v4/users?per_page=20&username=ada |  | ")
	if token() != "glpat-1" || f.hdr[len(f.hdr)-1].Get("Authorization") != "" || out["found"] != true {
		t.Fatalf("find: %v %v", out, f.hdr[len(f.hdr)-1])
	}
	// A group's path goes in as one segment, and the access level is named, not numbered.
	f.must(t, "gitlab", "add_to_group", conn, map[string]any{"group_id": "my-group/sub", "user_id": "5"})
	f.last(t, `POST /api/v4/groups/my-group%2Fsub/members |  | {"access_level":30,"expires_at":null,"user_id":"5"}`)
	if _, err := f.run(t, "gitlab", "add_to_group", conn, map[string]any{"group_id": "g", "user_id": "5", "access_level": "god"}); err == nil {
		t.Fatal("an unknown access level was sent")
	}
	out = f.must(t, "gitlab", "create_issue", conn, map[string]any{"project_id": "my-group/tools", "title": "Fix it", "labels": []any{"a", "b"}})
	f.last(t, `POST /api/v4/projects/my-group%2Ftools/issues |  | {"confidential":false,"labels":"a,b","title":"Fix it"}`)
	if out["issue_iid"] != float64(14) {
		t.Fatalf("issue: %v", out)
	}
	if out = f.must(t, "gitlab", "block_user", conn, map[string]any{"user_id": "5"}); out["blocked"] != true {
		t.Fatalf("block: %v", out)
	}
	_, err := f.run(t, "gitlab", "block_user", conn, map[string]any{"user_id": "6"})
	if e, ok := err.(*Error); !ok || e.Code != agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED || !strings.Contains(e.Text(), "LDAP") {
		t.Fatalf("403: %v", err)
	}
}

func TestJiraManifestSignsInWithBasicAuthAndTransitionsByName(t *testing.T) {
	f := newFakeService(t, func(w http.ResponseWriter, r *http.Request, body string) {
		switch r.Method + " " + r.URL.Path {
		case "POST /rest/api/2/issue":
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"id":"10001","key":"EX-7","self":"x"}`))
		case "GET /rest/api/2/issue/EX-7/transitions":
			_, _ = w.Write([]byte(`{"transitions":[{"id":"11","name":"Start work","to":{"name":"In Progress"}},{"id":"31","name":"Done","to":{"name":"Done"}}]}`))
		case "POST /rest/api/2/issue/EX-7/transitions":
			w.WriteHeader(204)
		case "GET /rest/api/2/search/jql":
			_, _ = w.Write([]byte(`{"issues":[{"id":"10001","key":"EX-7","fields":{"summary":"Fix it","status":{"name":"Done"},"assignee":{"displayName":"Ada Example"}}}],"nextPageToken":"tok2"}`))
		case "PUT /rest/api/2/issue/EX-7/assignee":
			w.WriteHeader(204)
		case "POST /rest/api/2/issue/EX-8/comment":
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"errorMessages":["Comment body can not be empty!"],"errors":{}}`))
		default:
			w.WriteHeader(404)
		}
	})
	conn := map[string]any{"base_url": f.srv.URL, "email": "ada@example.org", "api_token": "tok"}
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte("ada@example.org:tok"))

	out := f.must(t, "jira", "create_issue", conn, map[string]any{"project_key": "EX", "summary": "Fix it", "description": "Details"})
	f.last(t, `POST /rest/api/2/issue | `+basic+` | {"fields":{"description":"Details","issuetype":{"name":"Task"},"project":{"key":"EX"},"summary":"Fix it"}}`)
	if out["key"] != "EX-7" || out["url"] != f.srv.URL+"/browse/EX-7" {
		t.Fatalf("create: %v", out)
	}
	// The transition is named (any case); its id is looked up, then sent.
	f.must(t, "jira", "transition_issue", conn, map[string]any{"issue_key": "EX-7", "transition": "done"})
	f.last(t, `POST /rest/api/2/issue/EX-7/transitions | `+basic+` | {"transition":{"id":"31"}}`)
	if _, err := f.run(t, "jira", "transition_issue", conn, map[string]any{"issue_key": "EX-7", "transition": "Reopen"}); err == nil ||
		!strings.Contains(err.Error(), "Start work, Done") {
		t.Fatalf("unknown transition: %v", err)
	}
	out = f.must(t, "jira", "search_issues", conn, map[string]any{"jql": "project = EX AND status = Done"})
	if out["next_page_token"] != "tok2" || asJSON(out["issues"]) != `[{"assignee":"Ada Example","assignee_account_id":null,"assignee_email":null,"created":null,"due_date":null,"fix_versions":[],`+
		`"id":"10001","issue_type":null,"key":"EX-7","priority":null,"project":null,"reporter":null,"reporter_account_id":null,"reporter_email":null,`+
		`"status":"Done","status_category":null,"summary":"Fix it","updated":null}]` {
		t.Fatalf("search: %v", out)
	}
	if !strings.Contains(f.seen[len(f.seen)-1], "jql=project+%3D+EX+AND+status+%3D+Done") {
		t.Fatalf("jql not encoded: %q", f.seen[len(f.seen)-1])
	}
	f.must(t, "jira", "assign_issue", conn, map[string]any{"issue_key": "EX-7", "account_id": "acc-1"})
	f.last(t, `PUT /rest/api/2/issue/EX-7/assignee | `+basic+` | {"accountId":"acc-1"}`)
	if _, err := f.run(t, "jira", "add_comment", conn, map[string]any{"issue_key": "EX-8", "body": "x"}); err == nil ||
		!strings.Contains(err.Error(), "can not be empty") {
		t.Fatalf("error message: %v", err)
	}
}

func TestZendeskManifestUsesTheTokenFormOfBasicAuth(t *testing.T) {
	f := newFakeService(t, func(w http.ResponseWriter, r *http.Request, body string) {
		switch r.Method + " " + r.URL.Path {
		case "POST /api/v2/tickets":
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"ticket":{"id":35436,"status":"new"}}`))
		case "GET /api/v2/users/42":
			_, _ = w.Write([]byte(`{"user":{"id":42,"suspended":false}}`))
		case "PUT /api/v2/users/42":
			_, _ = w.Write([]byte(`{"user":{"id":42,"suspended":true}}`))
		case "GET /api/v2/users/search":
			_, _ = w.Write([]byte(`{"users":[{"id":42,"name":"Ada Example","email":"ada@example.org","role":"end-user","suspended":false}],"count":1}`))
		case "GET /api/v2/tickets/7":
			_, _ = w.Write([]byte(`{"ticket":{"id":7,"subject":"Printer","description":"Ada says it jams","requester_id":42,"assignee_id":43},` +
				`"users":[{"id":43,"name":"Sam Doe","email":"sam@example.org"},{"id":42,"name":"Ada Example","email":"ada@example.org"}]}`))
		case "PUT /api/v2/tickets/9":
			w.WriteHeader(422)
			_, _ = w.Write([]byte(`{"error":"RecordInvalid","description":"Record validation errors"}`))
		default:
			w.WriteHeader(404)
		}
	})
	conn := map[string]any{"base_url": f.srv.URL, "email": "ada@example.org", "api_token": "tok"}
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte("ada@example.org/token:tok"))

	out := f.must(t, "zendesk", "create_ticket", conn, map[string]any{"subject": "Laptop", "description": "It will not start",
		"requester_email": "grace@example.org", "requester_name": "Grace Example", "priority": "high"})
	f.last(t, `POST /api/v2/tickets | `+basic+` | {"ticket":{"comment":{"body":"It will not start"},"priority":"high","requester":{"email":"grace@example.org","name":"Grace Example"},"subject":"Laptop"}}`)
	if out["ticket_id"] != "35436" {
		t.Fatalf("ticket: %v", out)
	}
	f.must(t, "zendesk", "suspend_user", conn, map[string]any{"user_id": "42"})
	f.last(t, `PUT /api/v2/users/42 | `+basic+` | {"user":{"suspended":true}}`)
	out = f.must(t, "zendesk", "find_user", conn, map[string]any{"query": "ada@example.org"})
	if out["found"] != true || asJSON(out["users"]) != `[{"email":"ada@example.org","id":"42","name":"Ada Example","role":"end-user","suspended":false}]` {
		t.Fatalf("find: %v", out)
	}
	out = f.must(t, "zendesk", "get_ticket", conn, map[string]any{"ticket_id": "7"})
	f.last(t, `GET /api/v2/tickets/7?include=users | `+basic+` | `)
	if out["requester_name"] != "Ada Example" || out["requester_email"] != "ada@example.org" ||
		out["assignee_name"] != "Sam Doe" || out["assignee_email"] != "sam@example.org" {
		t.Fatalf("ticket people: %v", out)
	}
	_, err := f.run(t, "zendesk", "update_ticket", conn, map[string]any{"ticket_id": "9", "status": "closed"})
	if e, ok := err.(*Error); !ok || e.Code != agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT || !strings.Contains(e.Text(), "RecordInvalid: Record validation errors") {
		t.Fatalf("422: %v", err)
	}
}

func TestManifestTextFieldsAreLowerCaseAndUnique(t *testing.T) {
	r := Builtin()
	for _, c := range r.set.Load().byKey {
		m := c.Manifest()
		seen := map[string]bool{}
		for _, f := range m.Text {
			if f == "" || f != strings.ToLower(f) || seen[f] {
				t.Errorf("%s: text field %q must be lower case, not empty and listed once", m.Key, f)
			}
			seen[f] = true
		}
	}
	text := r.TextFields()
	for _, f := range []string{"description", "info", "note", "short_description"} {
		if !text[f] {
			t.Errorf("TextFields has no %q", f)
		}
	}
}
