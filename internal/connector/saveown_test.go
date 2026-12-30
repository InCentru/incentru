// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
)

const (
	savedState = `{"title":"Read a ticket's state","description":"Reads the state of a ticket.","read_only":true,
"input_schema":{"type":"object","properties":{"zone":{"type":"string","title":"Zone","description":"The zone."},"id":{"type":"integer","title":"Ticket","description":"The ticket's number."}},"required":["id"]},"require":["id"],
"requests":[{"name":"t","method":"GET","path":"'/tickets/' + seg(input.id)"}],
"output":"{'id': r.t.body.id, 'status': r.t.body.status}",
"output_schema":{"type":"object","properties":{"id":{"type":"integer"},"status":{"type":"string"}}},"classes":{"id":"identifier","status":"text"}}`
	savedClose = `{"title":"Close a ticket","description":"Gives a ticket the state closed.",
"input_schema":{"type":"object","properties":{"id":{"type":"integer","title":"Ticket","description":"The ticket's number."}},"required":["id"]},"require":["id"],
"requests":[{"name":"t","method":"PATCH","path":"'/tickets/' + seg(input.id)","json":"{'status': 'closed'}"}],
"output":"{'ok': true}","output_schema":{"type":"object","properties":{"ok":{"type":"boolean"}}},
"preview":{"read":"own_state","input":"{'id': input.id}","rows":"[{'field': 'Status', 'before': before.status, 'after': 'closed'}]"},
"undo":{"action":"own_reopen","input":{"id":"input.id"}}}`
	savedReopen = `{"title":"Reopen a ticket","description":"Gives a ticket the state open.",
"input_schema":{"type":"object","properties":{"id":{"type":"integer","title":"Ticket","description":"The ticket's number."}},"required":["id"]},"require":["id"],
"requests":[{"name":"t","method":"PATCH","path":"'/tickets/' + seg(input.id)","json":"{'status': 'open'}"}],
"output":"{'ok': true}","output_schema":{"type":"object","properties":{"ok":{"type":"boolean"}}},"undo":"own_close"}`
)

var all = []string{"close", "reopen", "state"}

func savedActions() map[string][]byte {
	return map[string][]byte{"state": []byte(savedState), "close": []byte(savedClose), "reopen": []byte(savedReopen)}
}

// TestOwnModuleHoldsNoValue saves a connection whose every value is a marker, and looks for them in
// every file. The name of the API key header is the one that goes in.
func TestOwnModuleHoldsNoValue(t *testing.T) {
	conn := map[string]any{}
	for _, f := range builtinModule("http").Connection.Fields {
		conn[f.Key] = "marker-" + strings.ReplaceAll(f.Key, "_", "-")
	}
	conn["base_url"] = "https://marker-host.example.org/marker-path"
	files, err := OwnModule(conn, SavedAs{Key: "example_desk", Name: "Example Desk"}, savedActions(), all)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	err = fs.WalkDir(files, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		n++
		raw, err := fs.ReadFile(files, path)
		if err != nil {
			return err
		}
		text := strings.ReplaceAll(strings.ToLower(string(raw)), "marker-api-key-header", "")
		if i := strings.Index(text, "marker"); i >= 0 {
			t.Errorf("%s holds a value of the connection: %s", path, text[i:min(len(text), i+40)])
		}
		if strings.Contains(text, contract.OwnPrefix) {
			t.Errorf("%s still names an added action", path)
		}
		return nil
	})
	if err != nil || n != 2 {
		t.Fatalf("%d files: %v", n, err)
	}
	if problems := CheckModule(files); len(problems) > 0 {
		t.Errorf("the checks say: %v", problems)
	}
	raw, _ := fs.ReadFile(files, contract.File)
	m, err := contract.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if m.Actions["request"] != nil || len(m.Actions) != 3 || len(m.Tasks) != 0 || len(m.Translations) != 0 || len(m.ScriptSigns) != 0 {
		t.Errorf("it kept more than the actions: %v", m.Actions)
	}
	if u := m.Actions["close"].Undo; u.Action != "reopen" || u.Input["id"] != "input.id" || m.Actions["close"].Preview.Read != "state" || m.Actions["reopen"].Undo.Action != "close" {
		t.Errorf("undo and preview: %+v", m.Actions["close"])
	}
	if order := m.Actions["state"].InputOrder; len(order) != 2 || order[0] != "zone" {
		t.Errorf("the inputs changed places: %v", order)
	}
}

func TestOwnModuleRefusals(t *testing.T) {
	conn := map[string]any{"base_url": "https://desk.example.org/api", "auth_type": "api_key", "api_key": "s3cret-value"}
	changed := func(key, from, to string) map[string][]byte {
		m := savedActions()
		m[key] = []byte(strings.Replace(string(m[key]), from, to, 1))
		return m
	}
	for name, x := range map[string]struct {
		key    string
		added  map[string][]byte
		chosen []string
		says   string
	}{
		"a bad key":                {"Example Desk", savedActions(), all, "can't be the key"},
		"a key in use":             {"redmine", savedActions(), all, "comes with incentru already"},
		"no actions":               {"desk", savedActions(), nil, "at least one action"},
		"no such action":           {"desk", savedActions(), []string{"gone"}, "no added action gone"},
		"an action left out":       {"desk", savedActions(), []string{"close", "state"}, "“Close a ticket” needs “Reopen a ticket”"},
		"a preview left out":       {"desk", savedActions(), []string{"close", "reopen"}, "“Close a ticket” needs “Read a ticket's state”"},
		"the generic request":      {"desk", changed("reopen", `"own_close"`, `"request"`), []string{"reopen"}, "“Reopen a ticket” needs “request”"},
		"a written secret":         {"desk", changed("state", "The zone.", "Such as s3cret-value."), all, "a value of the connection"},
		"a written address":        {"desk", changed("state", "The zone.", "Of desk.example.org."), all, "a value of the connection"},
		"an action that is broken": {"desk", changed("state", "r.t.body.id,", "r.t.body.id +,"), all, "would not work"},
	} {
		_, err := OwnModule(conn, SavedAs{Key: x.key, Name: "Desk"}, x.added, x.chosen)
		var p *SaveProblem
		if !errors.As(err, &p) || !strings.Contains(err.Error(), x.says) {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil && strings.Contains(err.Error(), "s3cret") {
			t.Errorf("%s: the message holds the secret", name)
		}
	}
}

// TestOwnModuleRuns runs a saved integration against a system, with each way to sign in.
func TestOwnModuleRuns(t *testing.T) {
	status := http.StatusNotFound
	system := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Desk-Key") != "the-key" && r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/api/tickets/7" {
			w.WriteHeader(status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id": 7, "status": "open"}`))
	}))
	defer system.Close()
	files, err := OwnModule(map[string]any{"api_key_header": "x-desk-key"}, SavedAs{Key: "desk", Name: "Desk"}, savedActions(), all)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := fs.ReadFile(files, contract.File)
	m, err := contract.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	d, err := compileDeclarative(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, conn := range []map[string]any{
		{"auth_type": "api_key", "api_key": "the-key"},
		{"auth_type": "bearer", "token": "a-token"},
		{"auth_type": "basic", "username": "ada", "password": "a-password"},
	} {
		conn["base_url"] = system.URL + "/api"
		out, err := d.Invoke(t.Context(), Call{Action: "state", Connection: conn, Input: map[string]any{"id": 7}})
		if err != nil || out["status"] != "open" {
			t.Errorf("%s: %v %v", conn["auth_type"], out, err)
		}
		// Any answer but a refusal or a failure of the server says the system is there.
		for code, works := range map[int]bool{404: true, 200: true, 403: false, 503: false} {
			status = code
			if _, err := d.Test(t.Context(), conn); (err == nil) != works {
				t.Errorf("%s: the test with %d: %v", conn["auth_type"], code, err)
			}
		}
	}
	if _, err := d.Test(t.Context(), map[string]any{"base_url": system.URL + "/api"}); err == nil {
		t.Error("the test passes without a sign-in the system wants")
	}
}

// TestOwnModuleSeesEscapedValues looks for values an action has with escapes in between.
func TestOwnModuleSeesEscapedValues(t *testing.T) {
	conn := map[string]any{"base_url": "https://Desk.example.org:8443/api", "auth_type": "api_key", "api_key": `it's a\b/c&d`}
	for name, written := range map[string]string{
		"in an expression":          `'/tickets/it\\'s a\\\\b/c&d'`,
		"escaped for JSON":          `'/tickets/it\\\u0027s a\\\\b/c\u0026d'`,
		"escaped for an address":    `'/tickets/it%27s%20a%5Cb%2Fc%26d'`,
		"the host without a port":   `'/tickets/of-desk.example.org'`,
		"the host in other letters": `'/tickets/DESK.example.org'`,
	} {
		added := savedActions()
		added["state"] = []byte(strings.Replace(savedState, `'/tickets/'`, written, 1))
		_, err := OwnModule(conn, SavedAs{Key: "desk"}, added, []string{"state"})
		if err == nil || !strings.Contains(err.Error(), "a value of the connection") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestOwnModuleRefusesAKeyAsHeader(t *testing.T) {
	conn := map[string]any{"auth_type": "api_key", "api_key": "s3cret-value", "api_key_header": "S3cret-Value"}
	if _, err := OwnModule(conn, SavedAs{Key: "desk"}, savedActions(), all); err == nil || !strings.Contains(err.Error(), "has a secret") {
		t.Errorf("a key where the header's name belongs: %v", err)
	}
}

func TestKeyFor(t *testing.T) {
	for name, want := range map[string]string{"Example Desk": "example_desk", "3CX  (test)": "cx_test", "a": "", "票": "",
		strings.Repeat("ab ", 20): strings.TrimSuffix(strings.Repeat("ab_", 14), "_")} {
		if got := KeyFor(name); got != want || (got != "" && !moduleKeyRE.MatchString(got)) {
			t.Errorf("%q: %q", name, got)
		}
	}
}
