// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeJWT is an unsigned token carrying claims, as an identity provider would issue it.
func fakeJWT(claims map[string]any) string {
	raw, _ := json.Marshal(claims)
	return "eyJhbGciOiJub25lIn0." + base64.RawURLEncoding.EncodeToString(raw) + ".sig"
}

// fakeAPI answers by path; a path ending in "/token" returns token as the access token.
func fakeAPI(t *testing.T, token string, replies map[string]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/token") {
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": token, "expires_in": 3600})
			return
		}
		body, ok := replies[r.URL.EscapedPath()]
		if !ok {
			w.WriteHeader(404)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func testChecks(t *testing.T, c *Declarative, conn map[string]any) (map[string]any, []any) {
	t.Helper()
	out, err := c.Test(context.Background(), conn)
	if err != nil {
		t.Fatal(err)
	}
	checks, _ := out["checks"].([]any)
	return out, checks
}

func TestKeycloakTestReportsRolesAndCounts(t *testing.T) {
	token := fakeJWT(map[string]any{"resource_access": map[string]any{
		"realm-management": map[string]any{"roles": []any{"view-users", "manage-users"}}}})
	srv := fakeAPI(t, token, map[string]string{
		"/admin/realms/staff":              `{"realm":"staff"}`,
		"/admin/realms/staff/users/count":  `214`,
		"/admin/realms/staff/groups/count": `{"count":38}`,
	})
	out, checks := testChecks(t, declarative(t, "keycloak"), map[string]any{
		"server_url": srv.URL, "realm": "staff", "client_id": "incentru", "client_secret": "s3cret"})
	if checkByKey(t, checks, "sign_in")["detail"] != "incentru" {
		t.Fatalf("sign_in: %v", checks)
	}
	for _, key := range []string{"allow.accounts", "allow.password", "allow.groups"} {
		if c := checkByKey(t, checks, key); c["ok"] != true {
			t.Fatalf("%s: %v", key, c)
		}
	}
	counts := out["counts"].(map[string]any)
	if counts["people"] != 214.0 || counts["groups"] != 38.0 {
		t.Fatalf("counts: %v", counts)
	}
	if strings.Contains(asJSON(out), "s3cret") {
		t.Fatal("the client secret is in the output")
	}
}

func TestKeycloakTestWithoutTheRoleSaysHowToFixIt(t *testing.T) {
	token := fakeJWT(map[string]any{"resource_access": map[string]any{
		"realm-management": map[string]any{"roles": []any{"view-users"}}}})
	srv := fakeAPI(t, token, map[string]string{"/admin/realms/staff": `{"realm":"staff"}`})
	out, checks := testChecks(t, declarative(t, "keycloak"), map[string]any{
		"server_url": srv.URL, "realm": "staff", "client_id": "incentru", "client_secret": "s3cret"})
	pw := checkByKey(t, checks, "allow.password")
	if pw["ok"] != false || pw["fix"] != `Give the account the "manage-users" role of realm-management in the realm.` {
		t.Fatalf("password: %v", pw)
	}
	if counts, ok := out["counts"].(map[string]any); ok && len(counts) > 0 {
		t.Fatalf("counts that could not be read were reported: %v", counts)
	}
}

func TestEntraIDTestReportsAppPermissionsAndCounts(t *testing.T) {
	token := fakeJWT(map[string]any{"app_displayname": "Example Org sync", "roles": []any{"User.ReadWrite.All"}})
	srv := fakeAPI(t, token, map[string]string{
		"/v1.0/users":         `{"value":[]}`,
		"/v1.0/users/$count":  "\ufeff214",
		"/v1.0/groups/$count": `38`,
	})
	out, checks := testChecks(t, declarative(t, "entra_id"), map[string]any{"tenant_id": "example.org",
		"client_id": "app", "client_secret": "s", "authority_host": srv.URL, "graph_base": srv.URL + "/v1.0"})
	if checkByKey(t, checks, "sign_in")["detail"] != "Example Org sync · example.org" {
		t.Fatalf("sign_in: %v", checks)
	}
	if c := checkByKey(t, checks, "allow.accounts"); c["ok"] != true {
		t.Fatalf("accounts: %v", c)
	}
	if c := checkByKey(t, checks, "allow.licenses"); c["ok"] != true {
		t.Fatalf("licenses: %v", c)
	}
	if c := checkByKey(t, checks, "allow.groups"); c["ok"] != false || !strings.Contains(c["fix"].(string), "GroupMember.ReadWrite.All") {
		t.Fatalf("groups: %v", c)
	}
	if c := checkByKey(t, checks, "allow.password"); c["ok"] != false {
		t.Fatalf("password: %v", c)
	}
	if counts := out["counts"].(map[string]any); counts["people"] != 214.0 || counts["groups"] != 38.0 {
		t.Fatalf("counts: %v", counts)
	}
}

func TestOktaTestReportsScopes(t *testing.T) {
	token := fakeJWT(map[string]any{"scp": []any{"okta.users.read", "okta.users.manage"}})
	srv := fakeAPI(t, token, map[string]string{"/api/v1/users": `[]`})
	_, checks := testChecks(t, declarative(t, "okta"), map[string]any{"org_url": srv.URL, "client_id": "app", "client_secret": "s"})
	if c := checkByKey(t, checks, "allow.accounts"); c["ok"] != true {
		t.Fatalf("accounts: %v", c)
	}
	if c := checkByKey(t, checks, "allow.groups"); c["ok"] != false || c["fix"] != `Grant the "okta.groups.manage" scope to the app in Okta.` {
		t.Fatalf("groups: %v", c)
	}
}

// A token that is not a JWT, like an Okta API token, says nothing about permissions: the test
// reports only what it reached and how it signed in.
func TestATokenWithoutClaimsReportsNoPermissions(t *testing.T) {
	srv := fakeAPI(t, "opaque-token", map[string]string{"/api/v1/users": `[]`})
	_, checks := testChecks(t, declarative(t, "okta"), map[string]any{"org_url": srv.URL, "client_id": "app", "client_secret": "s"})
	if len(checks) != 2 || checks[0].(map[string]any)["key"] != "reach" || checks[1].(map[string]any)["key"] != "sign_in" {
		t.Fatalf("checks: %v", checks)
	}
	_, checks = testChecks(t, declarative(t, "okta"), map[string]any{"org_url": srv.URL, "api_token": "tok"})
	if len(checks) != 2 || checks[1].(map[string]any)["title"] != "Signed in with an API token" {
		t.Fatalf("api token checks: %v", checks)
	}
}

func TestGoogleWorkspaceTestReportsASuperAdministrator(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	srv := fakeAPI(t, "g-tok", map[string]string{
		"/users":                         `{"users":[]}`,
		"/users/admin@example.org":       `{"isAdmin":true,"isDelegatedAdmin":false}`,
		"/customer/my_customer/orgunits": `{"organizationUnits":[{"orgUnitPath":"/Sales"},{"orgUnitPath":"/Eng"}]}`,
	})
	gw := *declarative(t, "google_workspace")
	m := *gw.m
	m.BaseURL = "'" + srv.URL + "'"
	gw.m = &m
	out, checks := testChecks(t, &gw, map[string]any{"subject": "admin@example.org", "service_account_json": map[string]any{
		"client_email": "sa@project.iam.gserviceaccount.com", "token_uri": srv.URL + "/token",
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))}})
	if c := checkByKey(t, checks, "sign_in"); c["title"] != "Signed in as a super administrator" || c["detail"] != "admin@example.org" {
		t.Fatalf("sign_in: %v", c)
	}
	for _, key := range []string{"allow.accounts", "allow.password", "allow.groups"} {
		if c := checkByKey(t, checks, key); c["ok"] != true {
			t.Fatalf("%s: %v", key, c)
		}
	}
	if counts := out["counts"].(map[string]any); counts["folders"] != 2.0 {
		t.Fatalf("counts: %v", counts)
	}
	if strings.Contains(asJSON(out), "PRIVATE KEY") {
		t.Fatal("the service account key is in the output")
	}
}
