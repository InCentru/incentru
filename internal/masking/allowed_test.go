// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import "testing"

func TestOnlyTheAllowedFieldsShow(t *testing.T) {
	s := Default("")
	s.Level = Real
	s.Exceptions = []Exception{{Field: "phone", Rule: Never}, {Field: "city", Conn: "dir", Rule: Standin},
		{Field: "title", Rule: Real}, {Field: "manager", Rule: Hints}}
	s.ClassRules = []ClassRule{{Class: Organisational, Rule: Real}}
	s.Allowed = func(conn string) ([]string, bool) {
		if conn == "own" {
			return nil, true
		}
		return []string{"Department", "mail", "phone", "city", "password"}, false
	}
	for field, want := range map[string]string{
		"department": Real, "mail": Real, // what the rules name
		"phone": Never, "city": Standin, // unless an exception is stricter
		"title": Standin, "manager": Standin, "company": Standin, "surname": Standin, // what other settings would show
		"password": Never,
	} {
		if got := s.Rule(field, "dir"); got != want {
			t.Errorf("%s: %s, want %s", field, got, want)
		}
	}
	if s.Rule("title", "own") != Real || s.Rule("surname", "own") != Real {
		t.Error("a connection the rules leave alone is masked by them")
	}
	if s.Clear() {
		t.Error("everything is taken to go out as it is")
	}
	s.Floor = Layout
	if got := s.Rule("mail", "dir"); got != Standin {
		t.Errorf("over the floor: %s", got)
	}
}
