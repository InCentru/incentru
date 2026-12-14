// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"strings"
	"testing"
)

func TestIndexNeedsLanguage5AndAReadAction(t *testing.T) {
	const head = `{"key":"x","kind":"declarative","base_url":"conn.base","actions":{"list":{"read_only":true},"add":{}},`
	for raw, want := range map[string]string{
		head + `"language":4,"index":{"people":{"action":"list","rows":"out","fields":{"id":"row.id","email":"row.mail"}}}}`: `index needs "language": 5`,
		head + `"language":5,"index":{"people":{"action":"add","rows":"out","fields":{"id":"row.id","email":"row.mail"}}}}`:  "changes things",
		head + `"language":5,"index":{"people":{"action":"gone","rows":"out","fields":{"id":"row.id","email":"row.mail"}}}}`: "no action",
		head + `"language":5,"index":{"people":{"action":"list","rows":"out","fields":{"id":"row.id","colour":"row.c"}}}}`: "unknown field",
		head + `"language":5,"index":{"records":[{"type":"car","label":"Cars","action":"list","rows":"out","fields":{"id":"row.id","title":"row.t"}}]}}`: "unknown type",
	} {
		_, err := Parse([]byte(raw))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err %v, want %q", raw, err, want)
		}
	}
}
