// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"slices"
	"testing"
)

func TestRequiredInput(t *testing.T) {
	c, ok := Builtin().Get("jira")
	if !ok {
		t.Fatal("no jira connector")
	}
	if got := RequiredInput(c, "create_issue"); !slices.Equal(got, []string{"project_key", "summary"}) {
		t.Fatalf("create_issue %v", got)
	}
	if got := RequiredInput(Echo{}, "echo"); got != nil {
		t.Fatalf("echo %v", got)
	}
}
