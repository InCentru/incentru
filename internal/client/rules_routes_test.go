// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestEveryRouteSaysWhatItNeeds(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`mux\.Handle(?:Func)?\("([A-Z]+ /api/[^"]*)"`)
	routes := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			routes[m[1]] = true
		}
	}
	if len(routes) < 150 {
		t.Fatalf("found only %d routes", len(routes))
	}
	for r := range routes {
		if routeNeeds[r] == "" {
			t.Errorf("%s doesn't say what it needs under rules", r)
		}
	}
	for r := range routeNeeds {
		if !routes[r] {
			t.Errorf("%s is not a route", r)
		}
	}
}

func TestWhoMayUseARoute(t *testing.T) {
	nobody, priya := Rights{Rules: true}, Rights{Rules: true, Person: "priya"}
	here, manager := Rights{Rules: true, Person: "priya", Here: true}, Rights{Rules: true, Person: "ana", Manages: true}
	for _, c := range []struct {
		method, path                          string
		nobody, person, here, manager, noRule bool
	}{
		{"GET", "/api/me", true, true, true, true, true},
		{"GET", "/api/connections", false, true, true, true, true},
		{"POST", "/api/connections", false, false, false, true, true},
		{"POST", "/api/connections/test", false, false, false, true, true},
		{"POST", "/api/connections/shop/test", false, true, true, true, true},
		{"GET", "/api/routines/ready", false, true, true, true, true},
		{"GET", "/api/copies", false, false, true, true, true},
		{"GET", "/api/sessions/abc", false, false, true, false, true},
		{"GET", "/api/servers/s1/api/connections", true, true, true, true, true},
		{"GET", "/api/servers/my-setup", false, false, false, true, true},
		{"GET", "/api/something-new", false, false, false, false, true},
		{"PATCH", "/api/connections", false, false, false, false, true},
	} {
		n := needs(c.method, c.path)
		for name, x := range map[string]struct {
			r    Rights
			want bool
		}{"nobody": {nobody, c.nobody}, "a person": {priya, c.person}, "at their computer": {here, c.here},
			"a manager": {manager, c.manager}, "without rules": {Rights{}, c.noRule}} {
			if got := x.r.may(n); got != x.want {
				t.Errorf("%s %s, %s: %v (%q)", c.method, c.path, name, got, n)
			}
		}
	}
}
