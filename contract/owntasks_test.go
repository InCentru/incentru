// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"strings"
	"testing"
)

const ownTaskFile = `{"name":"Friday clean-up","description":"Orders on hold",
 "systems":{"shop":{"integration":"woocommerce","name":"Shop"}},
 "inputs":[{"key":"text","label":"What to write?","type":"long_text","required":true}],
 "steps":[
  {"key":"find","system":"shop","action":"order_list","input":{"status":{"always":"on-hold"}}},
  {"key":"note","system":"shop","action":"order_note","optional":true,
   "input":{"id":{"from":{"step":"find","value":"orders.id","take":"first"}},"text":{"ask":"text"},"customer":{"always":false}}},
  {"key":"leave","recipe":"someone_leaving","systems":["shop"],"choices":{"shop/groups":false}}]}`

func TestParseOwnTask(t *testing.T) {
	got, err := ParseOwnTask([]byte(ownTaskFile))
	if err != nil {
		t.Fatal(err)
	}
	if got.Steps[1].Input["id"].From.Value != "orders.id" || got.Steps[1].Input["customer"].Always != false {
		t.Fatalf("read as %+v", got)
	}
	for _, name := range []string{"Merci ❤️", "👨‍👩‍👧 joining", "क्‍ष"} {
		if _, err := ParseOwnTask([]byte(strings.Replace(ownTaskFile, "Friday clean-up", name, 1))); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}
}

func TestParseOwnTaskRefuses(t *testing.T) {
	for _, c := range []struct{ name, old, new, want string }{
		{"an unknown field", `"optional":true`, `"title":"List orders"`, "unknown field"},
		{"two sources", `{"ask":"text"}`, `{"ask":"text","always":"x"}`, "exactly one of always"},
		{"no source", `{"always":"on-hold"}`, `{"always":null}`, "exactly one of always"},
		{"an expression as a path", `"orders.id"`, `"orders[0].id"`, "not a place"},
		{"a later step", `"step":"find"`, `"step":"leave"`, "not an earlier step"},
		{"itself", `"step":"find"`, `"step":"note"`, "not an earlier step"},
		{"two targets", `"action":"order_note"`, `"action":"order_note","task":"x"`, "exactly one of action"},
		{"a system that is not there", `"system":"shop","action":"order_list"`, `"system":"other","action":"order_list"`, "no system"},
		{"a question nobody uses", `{"ask":"text"}`, `{"always":"x"}`, "no step uses the answer"},
		{"a question that is not there", `{"ask":"text"}`, `{"ask":"other"}`, "does not ask"},
		{"a made password", `"type":"long_text"`, `"type":"new_password"`, "unknown type"},
		{"a kept password", `"type":"long_text"`, `"type":"password","default":"x"`, "never kept"},
		{"text in another order", "clean-up", "clean\u202eup", "cannot be seen"},
		{"hidden text in a value", "on-hold", "on-hold\U000E0041", "cannot be seen"},
		{"a joiner between letters", "clean-up", "cle\u200dan", "cannot be seen"},
		{"a name of two lines", "clean-up", `clean\nup`, "more than one line"},
		{"a choice elsewhere", `"shop/groups"`, `"other/groups"`, "one of its systems"},
	} {
		s := strings.Replace(ownTaskFile, c.old, c.new, 1)
		if s == ownTaskFile {
			t.Fatalf("%s: nothing replaced", c.name)
		}
		if _, err := ParseOwnTask([]byte(s)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if _, err := ParseOwnTask([]byte(ownTaskFile + `{}`)); err == nil {
		t.Error("something after the task was taken")
	}
	if _, err := ParseOwnTask([]byte(strings.Replace(ownTaskFile, "on-hold", strings.Repeat("x", MaxOwnTask), 1))); err == nil {
		t.Error("a file that is too large was taken")
	}
}
