// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"slices"
	"testing"

	"github.com/InCentru/incentru/internal/client"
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
