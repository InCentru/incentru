// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSCIMClassifyListsTheSchema(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/scim/v2/Schemas" {
			w.WriteHeader(404)
			return
		}
		w.Header().Set("Content-Type", "application/scim+json")
		_, _ = w.Write([]byte(`{"Resources":[{"id":"urn:ietf:params:scim:schemas:core:2.0:User","attributes":[
			{"name":"userName","type":"string","description":"Unique identifier for the User","returned":"default"},
			{"name":"password","type":"string","mutability":"writeOnly","returned":"never"},
			{"name":"badgeCode","type":"string","mutability":"writeOnly"},
			{"name":"emails","type":"complex","subAttributes":[{"name":"value","type":"string"},{"name":"type","type":"string"}]}]}]}`))
	}))
	defer srv.Close()
	d := declarative(t, "scim")
	if !d.Supports("classify") || !strings.Contains(strings.Join(Capabilities(d), ","), "classify") {
		t.Fatal("scim does not offer classify")
	}
	got, err := d.FieldClasses(context.Background(), map[string]any{"base_url": srv.URL + "/scim/v2", "token": "t"})
	if err != nil {
		t.Fatal(err)
	}
	if fc := got["password"]; fc.Class != "credential" || fc.Why != "the SCIM schema says it is never returned" {
		t.Fatalf("password: %+v", fc)
	}
	if fc := got["badgecode"]; fc.Class != "credential" || !strings.Contains(fc.Why, "only be written") {
		t.Fatalf("badgecode: %+v", fc)
	}
	if fc := got["username"]; fc.Class != "" || fc.Description != "Unique identifier for the User" || fc.Type != "string" {
		t.Fatalf("username: %+v", fc)
	}
	if fc, ok := got["value"]; !ok || got["emails"].Kind != "email" || fc.Class != "" {
		t.Fatalf("emails: %+v", got)
	}
}

func TestKeycloakClassifyReadsTheUserProfile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/protocol/openid-connect/token"):
			_, _ = w.Write([]byte(`{"access_token":"kc-tok","expires_in":60}`))
		case r.URL.Path == "/admin/realms/example/users/profile":
			_, _ = w.Write([]byte(`{"attributes":[{"name":"username","displayName":"${username}"},
				{"name":"email","displayName":"${email}","validations":{"email":{},"length":{"max":255}}},
				{"name":"costCentre","displayName":"Cost centre"}]}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	got, err := declarative(t, "keycloak").FieldClasses(context.Background(),
		map[string]any{"server_url": srv.URL, "realm": "example", "username": "admin", "password": "pw"})
	if err != nil {
		t.Fatal(err)
	}
	if fc := got["email"]; fc.Class != "personal" || fc.Kind != "email" {
		t.Fatalf("email: %+v", fc)
	}
	if fc := got["costcentre"]; fc.Class != "" || fc.Description != "Cost centre" {
		t.Fatalf("costcentre: %+v", fc)
	}
}

func TestEntraClassifyListsExtensions(t *testing.T) {
	for _, allowed := range []bool{true, false} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case strings.HasSuffix(r.URL.Path, "/oauth2/v2.0/token"):
				_, _ = w.Write([]byte(`{"access_token":"tok","expires_in":3600}`))
			case r.URL.Path == "/v1.0/directoryObjects/getAvailableExtensionProperties" && allowed:
				_, _ = w.Write([]byte(`{"value":[{"name":"extension_0a1b_badgeCode","dataType":"String","targetObjects":["User"]}]}`))
			default:
				w.WriteHeader(403)
				_, _ = w.Write([]byte(`{"error":{"code":"Authorization_RequestDenied","message":"Insufficient privileges"}}`))
			}
		}))
		got, err := declarative(t, "entra_id").FieldClasses(context.Background(), map[string]any{"tenant_id": "example.org",
			"client_id": "app", "client_secret": "s", "authority_host": srv.URL, "graph_base": srv.URL + "/v1.0/"})
		srv.Close()
		if err != nil {
			t.Fatal(err)
		}
		if got["mail"].Kind != "email" || got["mobilephone"].Kind != "phone" {
			t.Fatalf("declared: %+v", got)
		}
		if _, ok := got["extension_0a1b_badgecode"]; ok != allowed {
			t.Fatalf("allowed %v: %+v", allowed, got)
		}
	}
}
