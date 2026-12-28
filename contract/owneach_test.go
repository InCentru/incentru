// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"strings"
	"testing"
)

const ownEachFile = `{"name":"Remove spam sign-ups",
 "systems":{"site":{"integration":"wordpress"}},
 "steps":[
  {"key":"list","system":"site","action":"list_users","input":{"since":{"days_ago":30}}},
  {"key":"remove","system":"site","action":"remove_user",
   "each":{"step":"list","list":"users","where":[
     {"field":"registered","is":"newer_than_days","value":30},
     {"field":"posts","is":"empty"},
     {"field":"username","is":"looks","value":["random","number","promotional word"]}]},
   "input":{"user_id":{"item":"user_id"},"delete_their_content":{"always":true}}}]}`

func TestParseOwnTaskEach(t *testing.T) {
	got, err := ParseOwnTask([]byte(ownEachFile))
	if err != nil {
		t.Fatal(err)
	}
	if e := got.Steps[1].Each; e == nil || e.List != "users" || len(e.Where) != 3 || len(e.Where[2].Values()) != 3 ||
		*got.Steps[0].Input["since"].DaysAgo != 30 || got.Steps[1].Input["user_id"].Item != "user_id" {
		t.Fatalf("read as %+v", got)
	}
	many := strings.TrimSuffix(strings.Repeat(`{"field":"a","is":"empty"},`, MaxOwnWhere+1), ",")
	for _, c := range []struct{ name, old, new, want string }{
		{"a condition that is not one", `"is":"empty"`, `"is":"matches"`, "not a condition"},
		{"an expression as a field", `"field":"posts"`, `"field":"posts > 1"`, "not a place"},
		{"a value where there is none", `"is":"empty"`, `"is":"empty","value":1`, "has no value"},
		{"no value", `"is":"empty"`, `"is":"contains"`, "needs a value"},
		{"an empty value", `"is":"empty"`, `"is":"contains","value":" "`, "empty value"},
		{"a text as a number", `"is":"empty"`, `"is":"more_than","value":"3"`, "one number"},
		{"part of a day", `"value":30`, `"value":1.5`, "whole days"},
		{"a particular word", `"promotional word"`, `"promo"`, "takes one of"},
		{"a look nobody knows", `"random"`, `"spammy"`, "takes one of"},
		{"an object as a value", `"is":"empty"`, `"is":"is","value":{"a":1}`, "the value is"},
		{"hidden text in a value", `"is":"empty"`, "\"is\":\"is\",\"value\":\"a\u202eb\"", "cannot be seen"},
		{"too many conditions", `{"field":"posts","is":"empty"}`, many, "at most 8"},
		{"too many values", `"is":"empty"`, `"is":"is","value":[` + strings.TrimSuffix(strings.Repeat("1,", MaxOwnWhereValues+1), ",") + `]`, "at most 20"},
		{"a later step", `"step":"list"`, `"step":"remove"`, "not an earlier step"},
		{"no item", `{"item":"user_id"}`, `{"always":"7"}`, "has to take an item"},
		{"an item without a list", `"input":{"since":{"days_ago":30}}`, `"input":{"since":{"item":"x"}}`, "only for a step with each"},
		{"a day still to come", `"days_ago":30`, `"days_ago":-1`, "whole days"},
		{"two sources", `"days_ago":30`, `"days_ago":0,"always":1`, "exactly one of"},
	} {
		s := strings.Replace(ownEachFile, c.old, c.new, 1)
		if s == ownEachFile {
			t.Fatalf("%s: nothing replaced", c.name)
		}
		if _, err := ParseOwnTask([]byte(s)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}
