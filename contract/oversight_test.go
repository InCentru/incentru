// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

const goodOversight = `{"v":1,"org":"o","org_name":"Example Org","number":1,"created_at":"2026-12-29T09:00:00Z","on":true,` +
	`"reason":"We check how AI tools are used with customer data.","keep_days":30,"covers":["g"],` +
	`"groups":[{"id":"g","name":"Support"}],"people":[{"id":"p","name":"Priya Nair","groups":["g"],"nodes":["n"]},{"id":"q","name":"Tom Ellis"}],` +
	`"look":[{"person":"q"}]}`

func TestOversightSchemaAndTypes(t *testing.T) {
	var s map[string]any
	if err := json.Unmarshal(OversightSchema, &s); err != nil {
		t.Fatal(err)
	}
	for typ, node := range map[reflect.Type]any{
		reflect.TypeFor[OversightDocument](): s,
		reflect.TypeFor[RuleGroup]():         s["$defs"].(map[string]any)["RuleGroup"],
		reflect.TypeFor[RulePerson]():        s["$defs"].(map[string]any)["RulePerson"],
		reflect.TypeFor[RuleWho]():           s["$defs"].(map[string]any)["RuleWho"],
	} {
		n := node.(map[string]any)
		props := n["properties"].(map[string]any)
		if n["additionalProperties"] != false || len(props) != typ.NumField() {
			t.Errorf("%s: the schema has %d properties, the type %d", typ.Name(), len(props), typ.NumField())
		}
		for f := range typ.Fields() {
			if _, ok := props[jsonName(f)]; !ok {
				t.Errorf("%s: the schema lacks %q", typ.Name(), jsonName(f))
			}
		}
	}
	for _, text := range []string{goodOversight,
		`{"v":1,"org":"o","org_name":"Example Org","number":2,"created_at":"2026-12-29T09:00:00Z","on":false}`} {
		d, err := ParseOversight([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		var doc, again any
		_ = json.Unmarshal([]byte(text), &doc)
		for _, e := range validate(s, s, doc, "$") {
			t.Error(e)
		}
		out, _ := json.Marshal(d)
		if err := json.Unmarshal(out, &again); err != nil || !reflect.DeepEqual(doc, again) {
			t.Errorf("read as %s", out)
		}
	}
}

func TestOversightRefused(t *testing.T) {
	for name, change := range map[string][2]string{
		"an unknown field":               {`"org":"o"`, `"org":"o","note":"x"`},
		"another version":                {`"v":1`, `"v":2`},
		"no organisation":                {`"org":"o"`, `"org":""`},
		"no name":                        {`"org_name":"Example Org"`, `"org_name":""`},
		"number 0":                       {`"number":1`, `"number":0`},
		"no date":                        {`"created_at":"2026-12-29T09:00:00Z",`, ``},
		"off with more":                  {`"on":true`, `"on":false`},
		"no reason":                      {`"reason":"We check how AI tools are used with customer data."`, `"reason":" "`},
		"a reason that is too long":      {`"reason":"We`, `"reason":"` + strings.Repeat("W", 501)},
		"no days":                        {`"keep_days":30,`, ``},
		"more days without a why":        {`"keep_days":30`, `"keep_days":31`},
		"too many days":                  {`"keep_days":30`, `"keep_days":366,"longer_because":"An audit."`},
		"a why for more days, and fewer": {`"keep_days":30`, `"keep_days":30,"longer_because":"An audit."`},
		"nobody covered":                 {`"covers":["g"],`, ``},
		"an unknown group":               {`"covers":["g"]`, `"covers":["x"]`},
		"a group twice":                  {`"covers":["g"]`, `"covers":["g","g"]`},
		"nobody who may look":            {`,"look":[{"person":"q"}]`, ``},
		"an unknown person who may look": {`"look":[{"person":"q"}]`, `"look":[{"person":"x"}]`},
		"a computer of two people":       {`"name":"Tom Ellis"`, `"name":"Tom Ellis","nodes":["n"]`},
	} {
		bad := strings.Replace(goodOversight, change[0], change[1], 1)
		if bad == goodOversight {
			t.Errorf("%s: the example has no %s", name, change[0])
		}
		if _, err := ParseOversight([]byte(bad)); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
}
