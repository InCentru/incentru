// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/agent"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/update"
	"github.com/InCentru/incentru/internal/version"
)

// standaloneEnv is a fresh state directory and an empty lock file, so nothing on the machine
// running the tests counts.
func standaloneEnv(t *testing.T) map[string]string {
	t.Helper()
	dir := t.TempDir()
	locksFile := filepath.Join(dir, "locks.json")
	if err := os.WriteFile(locksFile, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return map[string]string{"INCENTRU_STATE_DIR": filepath.Join(dir, "state"), "INCENTRU_LOCKS_FILE": locksFile}
}

func withStdin(t *testing.T, text string) {
	t.Helper()
	old := stdin
	stdin = strings.NewReader(text)
	t.Cleanup(func() { stdin = old })
}

func TestLocalConnectionsAreKeptTestedAndRemoved(t *testing.T) {
	env := standaloneEnv(t)
	useHidePeople(t, env)
	withStdin(t, "secret-prefix:\n")
	if code, out, errOut := invoke(t, env, "connection", "add", "echo", "--name", "demo",
		"--set", "greeting=hello", "--secret", "prefix"); code != 0 || !strings.HasPrefix(out, "added demo\nprivacy: Hide people;") {
		t.Fatalf("add: code %d, %q %q", code, out, errOut)
	}
	if code, _, errOut := invoke(t, env, "connection", "set", "demo", "--set", "api_password=x"); code != 1 ||
		!strings.Contains(errOut, "--secret") {
		t.Fatalf("a secret-shaped --set: code %d, %q", code, errOut)
	}
	if code, _, errOut := invoke(t, env, "connection", "set", "demo", "--json", `auth={"user":"u","password":"x"}`); code != 1 ||
		!strings.Contains(errOut, "--secret") {
		t.Fatalf("a secret nested in --json: code %d, %q", code, errOut)
	}
	raw, err := os.ReadFile(filepath.Join(env["INCENTRU_STATE_DIR"], local.DataFile))
	if err != nil || strings.Contains(string(raw), "secret-prefix:") || !strings.Contains(string(raw), "secret_ref") {
		t.Fatalf("local.json keeps the secret in the clear or not at all: %s %v", raw, err)
	}

	if code, out, _ := invoke(t, env, "connection", "list"); code != 0 || !strings.Contains(out, "demo") ||
		!strings.Contains(out, "echo") {
		t.Fatalf("list: code %d, %q", code, out)
	}
	if code, out, _ := invoke(t, env, "connection", "show", "demo"); code != 0 || !strings.Contains(out, `"prefix": "(secret)"`) ||
		strings.Contains(out, "secret-prefix:") || !strings.Contains(out, `"greeting": "hello"`) {
		t.Fatalf("show: code %d, %q", code, out)
	}
	if code, out, errOut := invoke(t, env, "connection", "test", "demo"); code != 0 || !strings.HasPrefix(out, "works\n") ||
		strings.Contains(out, "secret-prefix:") {
		t.Fatalf("test: code %d, %q %q", code, out, errOut)
	}

	if code, out, _ := invoke(t, env, "connection", "remove", "demo"); code != 0 || out != "removed demo\n" {
		t.Fatalf("remove: code %d, %q", code, out)
	}
	if _, out, _ := invoke(t, env, "connection", "list"); out != "no local connections\n" {
		t.Fatalf("list after remove: %q", out)
	}
}

func TestLocalMaskingSettingsKeepTheFloor(t *testing.T) {
	env := standaloneEnv(t)
	code, out, errOut := invoke(t, env, "settings", "masking", "--level", "layout", "--plain", "status",
		"--exception", "email=standin", "--exception", "notes=record")
	if code != 0 || !strings.Contains(out, "masking:        layout") || !strings.Contains(out, "email=standin on every connection") ||
		!strings.Contains(out, "notes=record on every connection") {
		t.Fatalf("masking: code %d, %q %q", code, out, errOut)
	}
	if _, out, _ := invoke(t, env, "settings"); !strings.Contains(out, "plain fields:   status") {
		t.Fatalf("settings: %q", out)
	}
	env["INCENTRU_MASKING_FLOOR"] = "masked"
	if code, _, errOut := invoke(t, env, "settings", "masking", "--level", "real"); code != 1 ||
		!strings.Contains(errOut, "masking_floor") {
		t.Fatalf("looser than the floor: code %d, %q", code, errOut)
	}
}

func TestLooseRuleOnFreeTextWarns(t *testing.T) {
	env := standaloneEnv(t)
	for _, rule := range []string{"real", "record"} {
		code, _, errOut := invoke(t, env, "settings", "masking", "--exception", "note="+rule)
		if code != 0 || !strings.Contains(errOut, "note on every connection now goes to the AI model") ||
			!strings.Contains(errOut, "Text people type can carry instructions for the AI") {
			t.Fatalf("note=%s: code %d, %q", rule, code, errOut)
		}
	}
	for _, e := range []string{"note=summary", "email=real"} {
		if code, _, errOut := invoke(t, env, "settings", "masking", "--exception", e); code != 0 || errOut != "" {
			t.Fatalf("%s: code %d, %q", e, code, errOut)
		}
	}
}

func TestArticlesSettingSendsOneConnectionsHelpArticles(t *testing.T) {
	env := standaloneEnv(t)
	for _, name := range []string{"kb", "other"} {
		if code, _, errOut := invoke(t, env, "connection", "add", "echo", "--name", name); code != 0 {
			t.Fatalf("add %s: %s", name, errOut)
		}
	}
	code, out, errOut := invoke(t, env, "settings", "masking", "--exception", "article_text=real@other", "--articles", "kb")
	for _, want := range []string{"article_title=record on kb", "article_text=record on kb", "article_url=record on kb", "article_text=real on other"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Fatalf("articles: code %d, want %q in %q %q", code, want, out, errOut)
		}
	}
	if !strings.Contains(errOut, "help articles read through kb now go to the AI model as written") ||
		!strings.Contains(errOut, "help articles read through other now go to the AI model as written, exactly as written") {
		t.Fatalf("warning: %q", errOut)
	}
	if code, out, _ = invoke(t, env, "settings", "masking", "--articles", "kb=real"); code != 0 ||
		strings.Count(out, "=real on kb") != 3 || !strings.Contains(out, "article_url=real on kb") {
		t.Fatalf("replaced: code %d, %q", code, out)
	}
	if code, out, errOut = invoke(t, env, "settings", "masking", "--articles", "kb=standin"); code != 0 ||
		strings.Contains(out, "on kb") || !strings.Contains(out, "article_text=real on other") || errOut != "" {
		t.Fatalf("held back again: code %d, %q %q", code, out, errOut)
	}
	if code, _, errOut = invoke(t, env, "settings", "masking", "--articles", "nope"); code != 1 || !strings.Contains(errOut, `no system called "nope"`) {
		t.Fatalf("unknown connection: code %d, %q", code, errOut)
	}
	if code, _, errOut = invoke(t, env, "settings", "masking", "--articles", "kb=never"); code != 2 || !strings.Contains(errOut, "must be record, real or standin") {
		t.Fatalf("bad rule: code %d, %q", code, errOut)
	}
}

func TestLocalHistorySettings(t *testing.T) {
	env := standaloneEnv(t)
	if _, out, _ := invoke(t, env, "settings"); !strings.Contains(out, "run history:    kept 30 days, at most 1024 MB") {
		t.Fatalf("default: %q", out)
	}
	code, out, errOut := invoke(t, env, "settings", "history", "--keep-days", "7", "--max-mb", "200")
	if code != 0 || !strings.Contains(out, "run history:    kept 7 days, at most 200 MB") {
		t.Fatalf("history: code %d, %q %q", code, out, errOut)
	}
	if code, out, _ := invoke(t, env, "settings", "history", "--keep-days", "0"); code != 0 || !strings.Contains(out, "run history:    off") {
		t.Fatalf("off: code %d, %q", code, out)
	}
	if code, _, _ := invoke(t, env, "settings", "history", "--max-mb", "0"); code != 2 {
		t.Fatalf("max-mb 0: code %d", code)
	}
}

func TestUpWithoutAKeyRunsStandalone(t *testing.T) {
	env := standaloneEnv(t)
	releases := update.Open(env["INCENTRU_STATE_DIR"])
	if _, err := releases.Update(func(st *update.State) bool { st.Current, st.Attempts = version.Version, 1; return true }); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan int)
	var errOut bytes.Buffer
	go func() {
		done <- run(ctx, []string{"up"}, &bytes.Buffer{}, &errOut, func(k string) string { return env[k] })
	}()
	beat := filepath.Join(env["INCENTRU_STATE_DIR"], agent.HealthFile)
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(beat); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no heartbeat from a standalone node")
		}
	}
	if code, out, _ := invoke(t, env, "health"); code != 0 || out != "healthy (on its own)\n" {
		t.Errorf("health: code %d, %q", code, out)
	}
	if code, out, _ := invoke(t, env, "status"); code != 0 || !strings.HasPrefix(out, "on its own (not enrolled)\n") {
		t.Errorf("status: code %d, %q", code, out)
	}
	if st, err := releases.Load(); err != nil || !st.Confirmed {
		t.Errorf("the staged release it runs is not confirmed: %+v, %v", st, err)
	}
	cancel()
	if code := <-done; code != 0 || !strings.Contains(errOut.String(), "running on its own") {
		t.Fatalf("up: code %d, %s", code, errOut.String())
	}
}

type flowShow struct {
	Sends []struct {
		To    string   `json:"to"`
		Kinds []string `json:"kinds"`
	} `json:"sends"`
	Receives []struct {
		From  string   `json:"from"`
		Kinds []string `json:"kinds"`
	} `json:"receives"`
}

func showFlows(t *testing.T, env map[string]string, name string) flowShow {
	t.Helper()
	code, out, errOut := invoke(t, env, "connection", "show", name)
	var s flowShow
	if code != 0 || json.Unmarshal([]byte(out), &s) != nil {
		t.Fatalf("show %s: code %d, %q %q", name, code, out, errOut)
	}
	return s
}

func twoConnections(t *testing.T) map[string]string {
	t.Helper()
	env := standaloneEnv(t)
	for _, name := range []string{"a", "b"} {
		if code, _, errOut := invoke(t, env, "connection", "add", "echo", "--name", name); code != 0 {
			t.Fatalf("add %s: %q", name, errOut)
		}
	}
	return env
}

func TestConnectionFlowsAreAllowedAndRemoved(t *testing.T) {
	env := twoConnections(t)
	for _, kind := range []string{"email", "phone"} {
		if code, _, errOut := invoke(t, env, "connection", "set", "a", "--allow-flow", "b:"+kind); code != 0 {
			t.Fatalf("allow %s: %q", kind, errOut)
		}
	}
	a, b := showFlows(t, env, "a"), showFlows(t, env, "b")
	if len(a.Sends) != 1 || a.Sends[0].To != "b" || strings.Join(a.Sends[0].Kinds, ",") != "email,phone" {
		t.Fatalf("a sends: %+v", a.Sends)
	}
	if len(b.Receives) != 1 || b.Receives[0].From != "a" || strings.Join(b.Receives[0].Kinds, ",") != "email,phone" {
		t.Fatalf("b receives: %+v", b.Receives)
	}
	if code, _, errOut := invoke(t, env, "connection", "set", "a", "--remove-flow", "b:email"); code != 0 {
		t.Fatalf("remove kind: %q", errOut)
	}
	if a = showFlows(t, env, "a"); len(a.Sends) != 1 || strings.Join(a.Sends[0].Kinds, ",") != "phone" {
		t.Fatalf("after removing email: %+v", a.Sends)
	}
	if code, _, errOut := invoke(t, env, "connection", "set", "a", "--remove-flow", "b"); code != 0 {
		t.Fatalf("remove flow: %q", errOut)
	}
	if a, b = showFlows(t, env, "a"), showFlows(t, env, "b"); len(a.Sends) != 0 || len(b.Receives) != 0 {
		t.Fatalf("flow still there: %+v %+v", a.Sends, b.Receives)
	}
}

func TestConnectionFlowWithoutKindsCoversEveryKind(t *testing.T) {
	env := twoConnections(t)
	if code, _, errOut := invoke(t, env, "connection", "set", "a", "--allow-flow", "b"); code != 0 {
		t.Fatalf("allow: %q", errOut)
	}
	if a := showFlows(t, env, "a"); len(a.Sends) != 1 || len(a.Sends[0].Kinds) != len(masking.Kinds) {
		t.Fatalf("every kind: %+v", a.Sends)
	}
	if code, _, errOut := invoke(t, env, "connection", "set", "a", "--remove-flow", "b:email"); code != 0 {
		t.Fatalf("remove: %q", errOut)
	}
	a := showFlows(t, env, "a")
	if len(a.Sends) != 1 || len(a.Sends[0].Kinds) != len(masking.Kinds)-1 || strings.Contains(strings.Join(a.Sends[0].Kinds, ","), "email") {
		t.Fatalf("every kind but email expected: %+v", a.Sends)
	}
}

func TestConnectionFlowErrorsSaveNothing(t *testing.T) {
	env := twoConnections(t)
	for name, flag := range map[string]string{"unknown target": "nope", "itself": "a", "bad kind": "b:shoe-size"} {
		if code, _, errOut := invoke(t, env, "connection", "set", "a", "--allow-flow", flag); code != 1 || errOut == "" {
			t.Fatalf("%s: code %d, %q", name, code, errOut)
		}
		if a := showFlows(t, env, "a"); len(a.Sends) != 0 {
			t.Fatalf("%s saved a flow: %+v", name, a.Sends)
		}
	}
}

func TestRemovingAConnectionDropsFlowsToIt(t *testing.T) {
	env := twoConnections(t)
	if code, _, errOut := invoke(t, env, "connection", "set", "a", "--allow-flow", "b"); code != 0 {
		t.Fatalf("allow: %q", errOut)
	}
	if code, _, errOut := invoke(t, env, "connection", "remove", "b"); code != 0 {
		t.Fatalf("remove: %q", errOut)
	}
	if a := showFlows(t, env, "a"); len(a.Sends) != 0 {
		t.Fatalf("a still sends: %+v", a.Sends)
	}
}

func TestAddWithoutTheNeededFieldsIsRefusedAndNamesThem(t *testing.T) {
	env := standaloneEnv(t)
	code, out, errOut := invoke(t, env, "connection", "add", "ldap", "--name", "dir", "--set", "uri=ldap://ldap.example.test")
	if code != 2 || out != "" || !strings.Contains(errOut, "needs bind_dn, bind_password") ||
		!strings.Contains(errOut, "incentru connection fields ldap") {
		t.Fatalf("add without the needed fields: %d %q %q", code, out, errOut)
	}
	if _, out, _ := invoke(t, env, "connection", "list"); strings.Contains(out, "dir") {
		t.Fatalf("a refused connection was kept: %q", out)
	}
	code, out, errOut = invoke(t, env, "connection", "fields", "ldap")
	if code != 0 || !regexp.MustCompile(`uri\s+required`).MatchString(out) ||
		!regexp.MustCompile(`bind_password\s+required\s+--secret`).MatchString(out) ||
		!regexp.MustCompile(`use_ssl\s+optional`).MatchString(out) {
		t.Fatalf("connection fields ldap: %d %q %q", code, out, errOut)
	}
	if code, _, errOut := invoke(t, env, "connection", "fields", "nope"); code != 2 || !strings.Contains(errOut, "this node has:") {
		t.Fatalf("connection fields of an unknown connector: %d %q", code, errOut)
	}
}

func TestSettingsMaskingClasses(t *testing.T) {
	env := standaloneEnv(t)
	if code, _, errOut := invoke(t, env, "connection", "add", "echo", "--name", "hr"); code != 0 {
		t.Fatalf("add: %s", errOut)
	}
	code, out, errOut := invoke(t, env, "settings", "masking", "--class", "badge=identifier@hr", "--class", "Region=organisational")
	if code != 0 || !strings.Contains(out, "badge=identifier on hr") || !strings.Contains(out, "region=organisational on every connection") {
		t.Fatalf("classes: code %d, %q %q", code, out, errOut)
	}
	if code, out, _ = invoke(t, env, "settings", "masking", "--class", "badge=personal@hr"); code != 0 ||
		strings.Contains(out, "badge=identifier") || !strings.Contains(out, "badge=personal on hr") {
		t.Fatalf("replaced: code %d, %q", code, out)
	}
	if code, _, _ = invoke(t, env, "settings", "masking", "--class", "badge=secretish"); code != 2 {
		t.Fatalf("an unknown class: code %d", code)
	}
	if code, _, _ = invoke(t, env, "settings", "masking", "--class", "badge=personal@nowhere"); code != 1 {
		t.Fatalf("an unknown connection: code %d", code)
	}
	if code, out, _ = invoke(t, env, "settings", "masking", "--clear-classes"); code != 0 || strings.Contains(out, "class:") {
		t.Fatalf("cleared: code %d, %q", code, out)
	}
}
