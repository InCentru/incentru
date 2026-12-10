// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"slices"
	"testing"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
)

// The Client gets each connector's form, actions and capabilities from its module.
func TestClientConnectorsDescribeTheirModules(t *testing.T) {
	list, err := testOps(t, nil).Connectors(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(list, func(c client.ConnectorInfo) bool { return c.Key == "ldap" })
	if i < 0 {
		t.Fatal("no ldap connector")
	}
	ldap := list[i]
	if ldap.Name == "" || ldap.Description == "" || ldap.Category == "" || ldap.Kind != "builtin" ||
		ldap.Logo != "/api/connectors/ldap/logo.svg" || len(ldap.LogoSVG) == 0 || len(ldap.Setup) == 0 {
		t.Fatalf("ldap: %+v", ldap)
	}
	if !slices.Equal(ldap.Capabilities, []string{"test", "discover", "classify", "search"}) {
		t.Fatalf("capabilities: %v", ldap.Capabilities)
	}
	f := ldap.Fields[slices.IndexFunc(ldap.Fields, func(f client.Field) bool { return f.Name == "bind_password" })]
	if !f.Secret || !f.Required || f.Label == "" || f.Help == "" || f.Group != "simple" {
		t.Fatalf("bind_password: %+v", f)
	}
	a := ldap.Actions[slices.IndexFunc(ldap.Actions, func(a client.ConnectorAction) bool { return a.Key == "search" })]
	if !a.ReadOnly || a.Title == "" {
		t.Fatalf("search: %+v", a)
	}
	tasks := map[string]client.Task{}
	for _, t := range ldap.Tasks {
		tasks[t.Key] = t
	}
	if u := tasks["unlock"]; u.Title != "Unlock an account" || !u.Changes || tasks["inactive"].Changes {
		t.Fatalf("tasks: %+v", ldap.Tasks)
	}
	for _, c := range list {
		if c.Logo == "" || c.Name == "" || c.Capabilities == nil {
			t.Errorf("%s: logo %q, name %q, capabilities %v", c.Key, c.Logo, c.Name, c.Capabilities)
		}
	}
}

// A module's translation reaches the Client in the request's language, and English otherwise.
func TestConnectorInfoUsesTheModulesTranslations(t *testing.T) {
	c, err := connector.NewDeclarative([]byte(`{"key":"example_people","name":"Example People","kind":"declarative",
		"language":4,"version":"1.0.0","base_url":"conn.base","description":"Manage people.",
		"connection":{"fields":[{"key":"token","label":"Access token","secret":true,
			"link":{"label":"Create one","url":"https://example.org/tokens"}}],"setup":["Open the admin page."]},
		"actions":{"list":{"title":"List people","read_only":true,"requests":[{"path":"'/people'"}]}},
		"tasks":[{"key":"list","title":"List people","request":"In {system}, list the people.","actions":["list"]}],
		"translations":{"ro":{"Manage people.":"Gestionează oameni.","Access token":"Token de acces",
			"Create one":"Creează unul","Open the admin page.":"Deschide pagina de administrare.","List people":"Listează oamenii",
			"In {system}, list the people.":"În {system}, listează oamenii."}}}`))
	if err != nil {
		t.Fatal(err)
	}
	ro := connectorInfo(c, "ro")
	if ro.Name != "Example People" || ro.Description != "Gestionează oameni." || ro.Setup[0] != "Deschide pagina de administrare." ||
		ro.Fields[0].Label != "Token de acces" || ro.Fields[0].Link.Label != "Creează unul" || ro.Actions[0].Title != "Listează oamenii" ||
		ro.Tasks[0].Title != "Listează oamenii" || ro.Tasks[0].Request != "În {system}, listează oamenii." {
		t.Fatalf("ro: %+v", ro)
	}
	for _, lang := range []string{"en", "de"} {
		info := connectorInfo(c, lang)
		if info.Description != "Manage people." || info.Fields[0].Label != "Access token" || info.Fields[0].Link.Label != "Create one" ||
			info.Tasks[0].Request != "In {system}, list the people." {
			t.Fatalf("%s: %+v", lang, info)
		}
	}
}
