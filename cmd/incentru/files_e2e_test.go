// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/demo"
	"github.com/InCentru/incentru/internal/local"
)

// busySession starts Example Org's sample systems in their busy size.
func busySession(t *testing.T) map[string]string {
	t.Helper()
	env := standaloneEnv(t)
	getenv := func(name string) string { return env[name] }
	directory := stateDir("", getenv)
	store, err := local.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if _, err := startDemoSize(ctx, store, directory, "", getenv, demoAddresses{"127.0.0.1:0", "127.0.0.1:0", "127.0.0.1:0"}, true, nil, func(string) {}); err != nil {
		t.Fatal(err)
	}
	return env
}

// An AI tool answers a question about a list of 3,000 people the user gave: which of them are not in
// the directory, how many by plan, and the rest as a new file. It reads a few thousand characters for
// it, and no address or name.
func TestAnAIToolWorksWithAListWithoutReadingIt(t *testing.T) {
	env := busySession(t)
	const rows = 3000
	plans := []string{"basic", "standard", "full"}
	var b strings.Builder
	b.WriteString("Email,Full name,Plan,City\n")
	var missing [][]string
	counts, hidden := map[string]int{}, []string{}
	for i := range rows {
		var mail, name string
		there := i%25 == 0 // 120 of them are in the directory
		if there {
			uid := demo.BusyUID(i / 25)
			mail, name = strings.ToUpper(uid[:1])+uid[1:]+"@example.org", fmt.Sprintf("Listed Person%d", i)
		} else {
			mail, name = fmt.Sprintf("guest%d.reader@example.org", i), fmt.Sprintf("Gwen Reader%d", i)
		}
		switch i {
		case 101, 102, 103, 104: // no address
			mail = ""
		case 201, 202, 203: // the same person twice
			mail = strings.ToUpper(fmt.Sprintf("guest%d.reader@example.org", i-10))
		}
		row := []string{mail, name, plans[i%3], []string{"Oslo", "Rome", "Lima", "Cairo"}[i%4]}
		fmt.Fprintln(&b, strings.Join(row, ","))
		hidden = append(hidden, strings.ToLower(name))
		if mail != "" {
			hidden = append(hidden, strings.ToLower(mail))
		}
		if !there && mail != "" {
			missing = append(missing, row)
			counts[row[2]]++
		}
	}
	list := filepath.Join(t.TempDir(), "subscribers.csv")
	if err := os.WriteFile(list, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := invoke(t, env, "files", "add", list); code != 0 || !strings.Contains(out, "3000 rows") {
		t.Fatalf("files add: %s%s", out, errOut)
	}
	if code, out, errOut := invoke(t, env, "files", "column", "subscribers.csv", "Plan", "--show"); code != 0 {
		t.Fatalf("files column: %s%s", out, errOut)
	}

	ai := startMCP(t, env)
	defer ai.close()
	var read strings.Builder
	ask := func(args map[string]any) map[string]any {
		t.Helper()
		parts, isErr := ai.callParts("files", args)
		read.WriteString(strings.Join(parts, "\n"))
		if isErr {
			t.Fatalf("%v: %q", args, parts)
		}
		var out map[string]any
		if err := json.Unmarshal([]byte(parts[0]), &out); err != nil {
			t.Fatalf("%v: %q", args, parts)
		}
		return out
	}
	ask(map[string]any{})
	about := ask(map[string]any{"file": "subscribers.csv"})
	if about["rows"] != float64(rows) || len(about["first_rows"].([]any)) != 5 {
		t.Fatalf("about the file: %v", about)
	}
	match := ask(map[string]any{"file": "subscribers.csv", "match": map[string]any{"column": "Email", "connection": demoDirectoryName,
		"action": "search", "input": map[string]any{"filter": "(objectClass=inetOrgPerson)", "attributes": []string{"mail"}}, "field": "attributes.mail"}})
	if match["in"] != float64(rows/25) || match["empty"] != 4.0 || match["not_in"] != float64(len(missing)) || match["unsure"] != nil {
		t.Fatalf("compared: %v, want %d not in it", match, len(missing))
	}
	where := []any{map[string]any{"field": match["column"], "is": "is", "value": "no"}}
	by := ask(map[string]any{"file": "subscribers.csv", "where": where, "count_by": "Plan"})
	for _, g := range by["groups"].([]any) {
		g := g.(map[string]any)
		if plan, _ := g["value"].(string); g["rows"] != float64(counts[plan]) {
			t.Errorf("by plan: %v, want %v", g, counts)
		}
	}
	if len(by["groups"].([]any)) != len(plans) {
		t.Errorf("by plan: %v", by)
	}
	saved := ask(map[string]any{"file": "subscribers.csv", "where": where, "save_as": "not in the directory"})
	if saved["rows"] != float64(len(missing)) {
		t.Fatalf("saved: %v", saved)
	}

	// The saved file has exactly the rows, with their real values.
	out := filepath.Join(t.TempDir(), "missing.csv")
	if code, stdout, errOut := invoke(t, env, "files", "save", saved["saved"].(string), "--to", out); code != 0 {
		t.Fatalf("files save: %s%s", stdout, errOut)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	got, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(raw), "\ufeff"))).ReadAll()
	if err != nil || len(got) != len(missing)+1 {
		t.Fatalf("%v: %d lines, want %d", err, len(got), len(missing)+1)
	}
	for i, row := range got[1:] {
		if strings.Join(row, ",") != strings.Join(missing[i], ",") {
			t.Fatalf("row %d is %q, want %q", i+1, row, missing[i])
		}
	}
	if code, _, _ := invoke(t, env, "files", "save", saved["saved"].(string), "--to", out); code == 0 {
		t.Error("it replaced a file that was there")
	}

	answers := strings.ToLower(read.String())
	for _, value := range hidden {
		if strings.Contains(answers, value) {
			t.Fatalf("an answer has %q", value)
		}
	}
	if found := regexp.MustCompile(`[a-z0-9.]+@example\.org`).FindString(answers); found != "" {
		t.Errorf("an answer has the address %s", found)
	}
	t.Logf("the list has %d characters, the answers have %d", b.Len(), read.Len())
	if read.Len() >= 6000 || b.Len() < 20*read.Len() {
		t.Errorf("the answers have %d characters for a list of %d", read.Len(), b.Len())
	}
}
