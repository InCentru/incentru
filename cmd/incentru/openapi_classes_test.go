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
        recovery_code: {type: string, writeOnly: true}
        owner: {$ref: "#/components/schemas/Account"}
`
	got := openAPICredentials([]byte(v3))
	if len(got) != 2 || got["pin"].Class != "credential" || got["recovery_code"].Why != "the API document marks it writeOnly" {
		t.Fatalf("OpenAPI 3: %v", got)
	}
	v2 := `{"swagger":"2.0","definitions":{"User":{"properties":{"Secret_Answer":{"type":"string","format":"password"},"name":{"type":"string"}}}}}`
	if got := openAPICredentials([]byte(v2)); len(got) != 1 || got["secret_answer"].Source != "schema" {
		t.Fatalf("Swagger 2: %v", got)
	}
}
