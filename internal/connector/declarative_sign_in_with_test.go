// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// scopeModule is a module whose test has the given requests and output, and signs in with v.scope.
func scopeModule(auth, requests, output string) string {
	out, _ := json.Marshal(output)
	return `{"key":"t","name":"T","kind":"declarative","language":16,"base_url":"conn.base + '/api'","auth":[` + auth + `],
		"connection":{"fields":[{"key":"base","label":"Address"},{"key":"account","label":"Key","secret":true}]},
		"test":{"requests":[` + requests + `],"output":` + string(out) + `}}`
}

const clientAuth = `{"type":"oauth2_client_credentials","token_url":"conn.base + '/token'","client_id":"'c'","client_secret":"'s'",
	"scope":"text(get(v, 'scope', 'base'))"}`

// scopeTarget gives a token named after its scope, unless the scope is refused or busy, and
// answers each API path with the token it was sent.
type scopeTarget struct {
	mu    sync.Mutex
	asked []string
}

func (st *scopeTarget) serve(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/token" {
			if r.URL.Path == "/api/expired" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			writeJSON(w, map[string]any{"as": strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")})
			return
		}
		scope := r.FormValue("scope")
		st.mu.Lock()
		st.asked = append(st.asked, scope)
		again := strings.Count(strings.Join(st.asked, " "), "once") > 1
		st.mu.Unlock()
		switch {
		case scope == "refused" || scope == "once" && again:
			w.WriteHeader(http.StatusBadRequest)
			writeJSON(w, map[string]any{"error": "unauthorized_client"})
		case scope == "busy":
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			writeJSON(w, map[string]any{"access_token": scope, "expires_in": 3600})
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func testScopes(t *testing.T, srv *httptest.Server, requests, output string) (map[string]any, error) {
	t.Helper()
	d, err := NewDeclarative([]byte(scopeModule(clientAuth, requests, output)))
	if err != nil {
		t.Fatal(err)
	}
	d.client = func(clientTLS, time.Duration) (*http.Client, error) { return srv.Client(), nil }
	return d.Test(context.Background(), map[string]any{"base": srv.URL})
}

func TestARequestOfTheTestSignsInWithItsOwnScope(t *testing.T) {
	st := &scopeTarget{}
	srv := st.serve(t)
	out, err := testScopes(t, srv, `
		{"name":"a","path":"'/a'"},
		{"name":"b","path":"'/b'","sign_in_with":{"scope":"'other'"}},
		{"name":"c","path":"'/c'","sign_in_with":{"scope":"'refused'"},"optional":true},
		{"name":"d","path":"'/d'","sign_in_with":{"scope":"'busy'"},"optional":true},
		{"name":"e","path":"'/expired'","sign_in_with":{"scope":"'once'"},"optional":true},
		{"name":"f","path":"'/f'"}`,
		`{'a': r.a.body.as, 'b': r.b.body.as, 'b_refused': r.b.sign_in_refused, 'c': r.c, 'd': has(r.d), 'e': r.e.sign_in_refused, 'f': r.f.body.as}`)
	if err != nil {
		t.Fatal(err)
	}
	if out["a"] != "base" || out["b"] != "other" || out["f"] != "base" || out["b_refused"] != false {
		t.Fatalf("signed in with the wrong scope: %v", out)
	}
	c := out["c"].(map[string]any)
	if c["sign_in_refused"] != true || c["status"] != 401.0 || c["body"].(map[string]any)["error"] != "unauthorized_client" {
		t.Fatalf("the refused sign-in: %v", c)
	}
	if out["d"] != false || out["e"] != true {
		t.Fatalf("busy %v, refused after a 401 %v", out["d"], out["e"])
	}
}

func TestEachScopeOfALoopIsNamed(t *testing.T) {
	st := &scopeTarget{}
	srv := st.serve(t)
	out, err := testScopes(t, srv, `{"name":"scopes","for_each":"['one', 'refused', 'busy', 'two']","path":"'/' + item",
		"sign_in_with":{"scope":"item"},"optional":true}`,
		`{'refused': r.scopes.filter(s, s.sign_in_refused).map(s, s.item), 'reached': r.scopes.map(s, s.item)}`)
	if err != nil {
		t.Fatal(err)
	}
	if got := asJSON(out); got != `{"reached":["one","refused","two"],"refused":["refused"]}` {
		t.Fatalf("out: %s", got)
	}
	for _, s := range st.asked {
		if s == "base" {
			t.Fatal("the test signed in for no request")
		}
	}
}

func TestARefusedSignInFailsARequestThatIsNotOptional(t *testing.T) {
	srv := (&scopeTarget{}).serve(t)
	_, err := testScopes(t, srv, `{"name":"a","path":"'/a'","sign_in_with":{"scope":"'refused'"}}`, `{'a': 1}`)
	if e, ok := err.(*Error); !ok || e.Code != agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED {
		t.Fatalf("err: %v", err)
	}
}

func TestAKeyThatCannotBeReadFailsATestOfScopes(t *testing.T) {
	d, err := NewDeclarative([]byte(scopeModule(`{"type":"jwt_bearer","token_url":"conn.base + '/token'","service_account":"text(conn.account)","scope":"v.scope"}`,
		`{"name":"a","path":"'/a'","sign_in_with":{"scope":"'one'"},"optional":true}`, `{'a': has(r.a)}`)))
	if err != nil {
		t.Fatal(err)
	}
	_, err = d.Test(context.Background(), map[string]any{"base": "https://api.example.org", "account": "not a key"})
	if err == nil || !strings.Contains(err.Error(), "service account key") {
		t.Fatalf("err: %v", err)
	}
}

func TestAFixtureShowsTheRefusedSignInOfOneRequest(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	account := asJSON(map[string]any{"client_email": "sa@example.org",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))})
	fixture := func(responses string) string {
		return `{"op":"test","connection":{"base_url":"{{target}}"},"secrets":{"api_token":` + asJSON(account) + `},
			"responses":[` + responses + `,{"path":"/api/users","body":{}}],"expect":{"output":{"refused":["files"]}}}`
	}
	for name, auth := range map[string]string{
		"jwt_bearer": `{"type":"jwt_bearer","token_url":"conn.base_url + '/token'","service_account":"text(conn.api_token)","scope":"v.scope"}`,
		"form": `{"type":"oauth2_client_credentials","token_url":"conn.base_url + '/token'","client_id":"'c'","client_secret":"conn.api_token",
			"scope":"v.scope"}`,
	} {
		fsys := helpdeskModule(t, map[string]string{
			"tests/scopes.json": fixture(`{"method":"POST","path":"/token","sign_in":{"scope":"files"},"status":401,"body":{"error":"unauthorized_client"}},
				{"method":"POST","path":"/token","sign_in":{"scope":"users"},"body":{"access_token":"t"}}`),
			"tests/unmatched.json": fixture(`{"method":"POST","path":"/token","sign_in":{"scope":"users"},"body":{"access_token":"t"}}`),
		})
		var m, test map[string]any
		_ = json.Unmarshal(fsys["connector.json"].Data, &m)
		_ = json.Unmarshal([]byte(`{"requests":[{"name":"scopes","for_each":"['users', 'files']","method":"GET","path":"'/' + item",
			"sign_in_with":{"scope":"item"},"optional":true}],
			"output":"{'refused': r.scopes.filter(s, s.sign_in_refused).map(s, s.item)}"}`), &test)
		m["language"], m["base_url"], m["test"], m["auth"] = 16, "conn.base_url + '/api'", test, []any{json.RawMessage(auth)}
		fsys["connector.json"].Data, _ = json.Marshal(m)
		problems, ran := CheckModuleFixtures(fsys)
		if len(ran) != 2 || !ran[0].OK || ran[1].OK || !strings.Contains(ran[1].Error, "no response for: POST /token") {
			t.Errorf("%s: %+v %v", name, ran, problems)
		}
	}
}

func TestCheckRefusesASignInValueNoRuleReads(t *testing.T) {
	problems := CheckModule(fstest.MapFS{"connector.json": &fstest.MapFile{Data: []byte(scopeModule(clientAuth,
		`{"path":"'/a'","sign_in_with":{"scopes":"'one'"}}`, `{}`))}})
	for _, p := range problems {
		if strings.Contains(p.String(), "no auth rule reads v.scopes") {
			return
		}
	}
	t.Fatalf("problems: %v", problems)
}
