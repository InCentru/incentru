// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import "testing"

func TestOpenAPICredentials(t *testing.T) {
	v3 := `openapi: 3.0.0
info: {title: Example}
paths:
  /accounts:
    post:
      requestBody:
        content:
          application/json:
            schema:
              type: object
              properties:
                login: {type: string}
                pin: {type: string, format: password}
      responses:
        "200":
          content:
            application/json:
              schema: {$ref: "#/components/schemas/Account"}
components:
  schemas:
    Account:
      type: object
      properties:
        id: {type: string}
        contact: {type: string, format: email, description: "Where to write"}
        recovery_code: {type: string, writeOnly: true}
        owner: {$ref: "#/components/schemas/Account"}
`
	got := openAPIFields([]byte(v3))
	if got["pin"].Class != "credential" || got["recovery_code"].Why != "the API document marks it writeOnly" {
		t.Fatalf("OpenAPI 3: %v", got)
	}
	if fc := got["contact"]; fc.Class != "personal" || fc.Kind != "email" || fc.Description != "Where to write" {
		t.Fatalf("contact: %+v", fc)
	}
	if fc, ok := got["login"]; !ok || fc.Class != "" || fc.Type != "string" {
		t.Fatalf("login: %+v", fc)
	}
	v2 := `{"swagger":"2.0","definitions":{"User":{"properties":{"Secret_Answer":{"type":"string","format":"password"},"name":{"type":"string"}}}}}`
	if got := openAPIFields([]byte(v2)); len(got) != 2 || got["secret_answer"].Source != "schema" || got["name"].Class != "" {
		t.Fatalf("Swagger 2: %v", got)
	}
}
