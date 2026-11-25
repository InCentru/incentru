// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/InCentru/incentru/internal/local"
)

func TestDemoAnswersThroughMCPWithPlaceholders(t *testing.T) {
	env := standaloneEnv(t)
	getenv := func(name string) string { return env[name] }
	directory := stateDir("", getenv)
	store, err := local.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var mu sync.Mutex
	var received []string
	if _, err := startDemo(ctx, store, directory, "", getenv, "127.0.0.1:0", "127.0.0.1:0", func(line string) {
		mu.Lock()
		defer mu.Unlock()
		received = append(received, line)
	}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{demoDirectoryName, demoAPIName} {
		if code, out, errOut := invoke(t, env, "connection", "test", name); code != 0 {
			t.Fatalf("test %s: %s%s", name, out, errOut)
		}
	}

	// Who has no manager: Lena, Jonas and Daniel, in the directory's order. The model then sets
	// Jonas's manager to Lena, by placeholder, and opens a ticket for Daniel.
	withStdin(t, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"demo-directory__search","arguments":{"input":{"filter":"(&(objectClass=inetOrgPerson)(!(manager=*)))","attributes":["cn","mail"]}}}}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"demo-directory__modify","arguments":{"input":{"dn":"[id 2]","changes":{"manager":{"op":"replace","values":["[id 1]"]}}}}}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"demo-api__request","arguments":{"input":{"method":"POST","path":"/tickets","json":{"subject":"Access review","requester_email":"[email 3]"}}}}}
`)
	code, out, errOut := invoke(t, env, "mcp")
	if code != 0 {
		t.Fatalf("mcp: code %d, %s", code, errOut)
	}
	if !strings.Contains(out, `\"count\":3`) || !strings.Contains(out, "[name 3]") || strings.Contains(out, "isError\":true") {
		t.Fatalf("mcp output %s", out)
	}
	for _, real := range []string{"Jonas", "jonas", "example.org"} {
		if strings.Contains(out, real) {
			t.Fatalf("the model was sent %q: %s", real, out)
		}
	}
	mu.Lock()
	log := strings.Join(received, "\n")
	mu.Unlock()
	for _, want := range []string{
		"changed uid=jonas.berg,ou=people,dc=example,dc=org: set manager to uid=lena.hartmann,ou=people,dc=example,dc=org",
		"opened ticket 5 for daniel.mensah@example.org",
	} {
		if !strings.Contains(log, want) {
			t.Fatalf("the systems received:\n%s\nwant %q", log, want)
		}
	}
}

func TestConnectionAddAsksForWhatItNeeds(t *testing.T) {
	env := standaloneEnv(t)
	old := stdinIsTerminal
	stdinIsTerminal = func() bool { return true }
	t.Cleanup(func() { stdinIsTerminal = old })
	// The connector, the default name, the uri, the bind DN and the password.
	withStdin(t, "ldap\n\nldap://127.0.0.1:1\ncn=admin,dc=example,dc=org\nan-example-password\n")
	code, out, errOut := invoke(t, env, "connection", "add")
	if code != 0 || !strings.Contains(out, "added ldap") || !strings.Contains(errOut, "uri: ") ||
		!strings.Contains(errOut, "Optional fields, for connection set: base_dn") {
		t.Fatalf("add: code %d, %s, %s", code, out, errOut)
	}
	_, show, _ := invoke(t, env, "connection", "show", "ldap")
	if !strings.Contains(show, `"bind_password": "(secret)"`) || !strings.Contains(show, `"uri": "ldap://127.0.0.1:1"`) {
		t.Fatalf("show %s", show)
	}
}
