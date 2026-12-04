// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const openAPI3 = `{
  "openapi": "3.0.3",
  "info": {"title": "Example Helpdesk", "description": "Tickets raised by people.\nMore text."},
  "paths": {
    "/tickets": {
      "get": {"summary": "List tickets", "parameters": [{"name": "status", "in": "query"}, {"$ref": "#/components/parameters/requester"}]},
      "post": {"summary": "Open a ticket", "requestBody": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/Ticket"}}}}}
    },
    "/tickets/{id}": {"patch": {"description": "Change a ticket", "requestBody": {"content": {"application/json": {"schema": {"type": "object", "properties": {"note": {}, "status": {}}}}}}}}
  },
  "components": {
    "parameters": {"requester": {"name": "requester_email", "in": "query"}},
    "schemas": {"Ticket": {"type": "object", "properties": {"subject": {"type": "string"}, "requester_email": {"type": "string"}}}}
  }
}`

const swagger2 = `swagger: "2.0"
info:
  title: Example Inventory
paths:
  /items:
    get:
      summary: List items
      parameters:
        - {name: owner, in: query}
    post:
      parameters:
        - name: item
          in: body
          schema: {$ref: "#/definitions/Item"}
definitions:
  Item:
    properties: {name: {}, owner: {}}
`

func TestOpenAPIDocumentsAreSummarised(t *testing.T) {
	got, err := describeOpenAPI([]byte(openAPI3))
	want := "Example Helpdesk\nTickets raised by people.\n" +
		"GET /tickets?status&requester_email: List tickets\n" +
		"POST /tickets {requester_email, subject}: Open a ticket\n" +
		"PATCH /tickets/{id} {note, status}: Change a ticket"
	if err != nil || got != want {
		t.Fatalf("OpenAPI 3: %v\n%s", err, got)
	}
	got, err = describeOpenAPI([]byte(swagger2))
	if err != nil || got != "Example Inventory\nGET /items?owner: List items\nPOST /items {name, owner}" {
		t.Fatalf("Swagger 2: %v\n%s", err, got)
	}
	for _, bad := range []string{`{"info": {}}`, `openapi: 3.1.0`, `[`} {
		if _, err := describeOpenAPI([]byte(bad)); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestConnectionsCarryADescription(t *testing.T) {
	env := standaloneEnv(t)
	if code, _, errOut := invoke(t, env, "connection", "add", "echo", "--name", "api", "--description", "Echoes a message."); code != 0 {
		t.Fatalf("add: %s", errOut)
	}
	spec := filepath.Join(t.TempDir(), "openapi.json")
	if err := os.WriteFile(spec, []byte(openAPI3), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := invoke(t, env, "connection", "set", "api", "--openapi", spec); code != 0 {
		t.Fatalf("set: %s", errOut)
	}
	if _, out, _ := invoke(t, env, "connection", "show", "api"); !strings.Contains(out, `PATCH /tickets/{id} {note, status}: Change a ticket`) {
		t.Fatalf("show %s", out)
	}
	if code, _, errOut := invoke(t, env, "connection", "set", "api", "--description", "x", "--openapi", spec); code != 2 {
		t.Fatalf("two descriptions: %d %s", code, errOut)
	}
	if code, _, errOut := invoke(t, env, "connection", "set", "api", "--description", ""); code != 0 {
		t.Fatalf("clear: %s", errOut)
	}
	if _, out, _ := invoke(t, env, "connection", "show", "api"); strings.Contains(out, `"description"`) {
		t.Fatalf("not cleared: %s", out)
	}
}

func TestConnectionOutsideContentFlag(t *testing.T) {
	env := standaloneEnv(t)
	if code, _, errOut := invoke(t, env, "connection", "add", "echo", "--name", "api", "--outside-content"); code != 0 {
		t.Fatalf("add: %s", errOut)
	}
	show := func() map[string]any {
		t.Helper()
		code, out, errOut := invoke(t, env, "connection", "show", "api")
		var v map[string]any
		if code != 0 || json.Unmarshal([]byte(out), &v) != nil {
			t.Fatalf("show: %s%s", out, errOut)
		}
		return v
	}
	if v := show(); v["outside_content"] != true || v["outside_content_default"] != false {
		t.Fatalf("after add %v", v)
	}
	if code, _, errOut := invoke(t, env, "connection", "set", "api", "--outside-content=false"); code != 0 {
		t.Fatalf("set false: %s", errOut)
	}
	if v := show(); v["outside_content"] != false || v["outside_content_default"] != false {
		t.Fatalf("after false %v", v)
	}
	if code, _, errOut := invoke(t, env, "connection", "set", "api", "--outside-content=default"); code != 0 {
		t.Fatalf("set default: %s", errOut)
	}
	if v := show(); v["outside_content"] != false || v["outside_content_default"] != true {
		t.Fatalf("after default %v", v)
	}
	if code, _, _ := invoke(t, env, "connection", "set", "api", "--outside-content=maybe"); code != 2 {
		t.Fatalf("a wrong value gave code %d", code)
	}
}
