// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package desktop

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestCommandKeepsTextOutOfShellStrings(t *testing.T) {
	title, body := `A "quoted" title`, "Tool's $(rm -rf /) `x`\x1b[31m\nline"
	for _, goos := range []string{"linux", "darwin", "windows"} {
		name, args, env := command(goos, title, body, "http://127.0.0.1:1/#approvals/abc")
		if name == "" {
			t.Fatalf("%s: no program", goos)
		}
		all := strings.Join(append(slices.Clone(args), env...), "\n")
		if strings.Contains(all, "\x1b") {
			t.Errorf("%s: control characters kept", goos)
		}
		if !strings.Contains(all, "$(rm -rf /)") {
			t.Errorf("%s: text not passed whole", goos)
		}
	}
	_, args, _ := command("linux", "T", "B", "x")
	if !slices.Contains(args, "--action=open=Open") || args[len(args)-2] != "T" || args[len(args)-1] != "B" {
		t.Errorf("linux args = %v", args)
	}
	_, args, _ = command("darwin", "T", "B", "x")
	if args[len(args)-2] != "T" || args[len(args)-1] != "B" {
		t.Errorf("darwin args = %v", args)
	}
	_, _, env := command("windows", "T", "B", "http://l")
	if !slices.Contains(env, "INCENTRU_LINK=http://l") {
		t.Errorf("windows env = %v", env)
	}
	if name, _, _ := command("plan9", "T", "B", "x"); name != "" {
		t.Error("unknown system has a program")
	}
}

func TestClean(t *testing.T) {
	if got := Clean("Ab\x00c‮ d\n"); got != "Abc d" {
		t.Errorf("Clean = %q", got)
	}
	if got := []rune(Clean(strings.Repeat("é", 500))); len(got) != MaxText {
		t.Errorf("length = %d", len(got))
	}
}

func TestAvailable(t *testing.T) {
	found := func(string) (string, error) { return "/bin/x", nil }
	missing := func(string) (string, error) { return "", errors.New("no") }
	session := func(string) string { return "unix:path=/run/bus" }
	none := func(string) string { return "" }
	if !available("linux", found, session) || available("linux", found, none) || available("linux", missing, session) {
		t.Error("linux needs notify-send and a session bus")
	}
	if !available("darwin", found, none) || available("darwin", missing, none) || available("plan9", found, session) {
		t.Error("darwin/other availability wrong")
	}
}
