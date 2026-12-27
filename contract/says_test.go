// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func saysModule(language int, says, more string) []byte {
	return []byte(fmt.Sprintf(`{"key":"x","kind":"declarative","language":%d,"base_url":"conn.base","actions":{"off":{"says":%s,
		"input_schema":{"type":"object","properties":{"user_id":{"type":"string"},"on":{"type":"boolean"}}}}}%s}`, language, says, more))
}

func TestSaysIsASentenceOrAList(t *testing.T) {
	m, err := Parse(saysModule(20, `"Turn off {user_id}"`, `,"translations":{"ro":{"Turn off {user_id}":"Oprește {user_id}"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if s := m.Actions["off"].Says; len(s) != 1 || !slices.Equal(s[0].Holes(), []string{"user_id"}) || !slices.Contains(m.Texts(), "Turn off {user_id}") {
		t.Errorf("one sentence: %+v", s)
	}
	m, err = Parse(saysModule(20, `[{"if":"input.on","text":"Let {user_id} in"},{"text":"Keep {user_id} out"}]`, ""))
	if err != nil || len(m.Actions["off"].Says) != 2 {
		t.Errorf("a list: %v", err)
	}
	for want, raw := range map[string][]byte{
		`says needs "language": 20`:     saysModule(19, `"Turn off {user_id}"`, ""),
		"{who} is not an input":         saysModule(20, `"Turn off {who}"`, ""),
		"{target} needs a preview":      saysModule(20, `"Turn off {target}"`, ""),
		"a brace that is not around":    saysModule(20, `"Turn off {user id}"`, ""),
		"only the last sentence":        saysModule(20, `[{"text":"a"},{"text":"b"}]`, ""),
		"at least one sentence":         saysModule(20, `[]`, ""),
		"must keep the placeholders":    saysModule(20, `"Turn off {user_id}"`, `,"translations":{"ro":{"Turn off {user_id}":"Oprește"}}`),
		"says has an empty sentence":    saysModule(20, `" "`, ""),
		"actions that change something": []byte(strings.Replace(string(saysModule(20, `"Look"`, "")), `"off":{`, `"off":{"read_only":true,`, 1)),
	} {
		if _, err := Parse(raw); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
}
