// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/identity"
	"github.com/InCentru/incentru/internal/masking"
)

func testOps(t *testing.T, extra map[string]string) *nodeOps {
	env := standaloneEnv(t)
	for k, v := range extra {
		env[k] = v
	}
	getenv := func(k string) string { return env[k] }
	return &nodeOps{directory: stateDir("", getenv), explicitDir: true, getenv: getenv, log: quietLog()}
}

func wantProblem(t *testing.T, err error, status int) {
	t.Helper()
	var p *client.Problem
	if !errors.As(err, &p) || p.Status != status {
		t.Fatalf("want a %d problem, got %v", status, err)
	}
}

func TestClientKeepsAConnectionWithASealedSecret(t *testing.T) {
	ops, ctx := testOps(t, nil), context.Background()
	_, err := ops.SaveConnection(ctx, client.ConnectionEdit{New: true, Name: "demo", Connector: "echo",
		Set: map[string]any{"note": "kept"}, Secrets: map[string]string{"prefix": "s3cret-value:"}})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(ops.directory, "local.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "s3cret-value") {
		t.Fatal("local.json holds the secret in plain")
	}
	list, err := ops.Connections(ctx)
	if err != nil || len(list) != 1 || list[0].Config["prefix"] != "(secret)" || list[0].Config["note"] != "kept" ||
		list[0].Logo != "/api/connectors/echo/logo.svg" {
		t.Fatalf("connections: %+v %v", list, err)
	}
	if r, err := ops.TestConnection(ctx, "demo"); err != nil || !r.Works {
		t.Fatalf("test: %+v %v", r, err)
	}
	_, err = ops.SaveConnection(ctx, client.ConnectionEdit{New: true, Name: "demo", Connector: "echo"})
	wantProblem(t, err, http.StatusConflict)
	_, err = ops.SaveConnection(ctx, client.ConnectionEdit{Name: "demo", Set: map[string]any{"password": "x"}})
	wantProblem(t, err, http.StatusBadRequest)
	if err := ops.RemoveConnection(ctx, "demo"); err != nil {
		t.Fatal(err)
	}
	wantProblem(t, ops.RemoveConnection(ctx, "demo"), http.StatusNotFound)
}

func TestClientShowsAWebsitesHost(t *testing.T) {
	ops, ctx := testOps(t, nil), context.Background()
	for name, edit := range map[string]client.ConnectionEdit{
		"website": {Connector: "website", Set: map[string]any{"addresses": "https://www.example.org/en/\nshop.example.org"}},
		"demo":    {Connector: "echo", Set: map[string]any{"note": "kept"}},
	} {
		edit.New, edit.Name = true, name
		if _, err := ops.SaveConnection(ctx, edit); err != nil {
			t.Fatal(err)
		}
	}
	list, err := ops.Connections(ctx)
	if err != nil {
		t.Fatal(err)
	}
	hosts := map[string]string{}
	for _, v := range list {
		hosts[v.Name] = v.Host
	}
	if len(hosts) != 2 || hosts["website"] != "www.example.org" || hosts["demo"] != "" {
		t.Fatalf("hosts: %v", hosts)
	}
}

func TestClientMaskingKeepsTheFloor(t *testing.T) {
	ops, ctx := testOps(t, map[string]string{"INCENTRU_MASKING_FLOOR": "masked"}), context.Background()
	_, err := ops.SetMasking(ctx, client.MaskingEdit{Level: "real"})
	wantProblem(t, err, http.StatusForbidden)
	v, err := ops.SetMasking(ctx, client.MaskingEdit{Level: "layout", Plain: []string{" Country "},
		Exceptions: []client.Exception{{Field: "email", Rule: "standin"}}})
	if err != nil || v.Level != "layout" || v.Floor != "masked" || v.Plain[0] != "country" || len(v.Exceptions) != 1 {
		t.Fatalf("masking: %+v %v", v, err)
	}
}

func TestClientMCPConfig(t *testing.T) {
	ops := testOps(t, nil)
	c, err := ops.MCPConfig(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	bin, _ := os.Executable()
	bin, _ = filepath.EvalSymlinks(bin)
	if len(c.Tools) < 7 || c.Instructions == "" || !filepath.IsAbs(bin) {
		t.Fatalf("config: %+v", c)
	}
	for _, x := range c.Tools {
		if !strings.Contains(x.Snippet, bin) || !strings.Contains(x.Snippet, "--state-dir") {
			t.Errorf("%s snippet: %s", x.ID, x.Snippet)
		}
	}
}

func TestClientMCPConfigFindsInstalledTools(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	look := lookCommand
	lookCommand = func(string) (string, error) { return "", os.ErrNotExist }
	t.Cleanup(func() { lookCommand = look })
	if err := os.MkdirAll(filepath.Join(home, ".cursor"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".cursor", "mcp.json"), []byte(`{"mcpServers":{"incentru":{}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := testOps(t, nil).MCPConfig(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range c.Tools {
		if x.ID == "cursor" && (!x.Installed || !x.Configured || x.Restart == "") {
			t.Errorf("cursor: %+v", x)
		}
		if x.ID == "gemini" && (x.Installed || x.Configured) {
			t.Errorf("gemini: %+v", x)
		}
	}
}

func TestClientJoinRefusesAnEnrolledNode(t *testing.T) {
	ops := testOps(t, nil)
	store, err := identity.Open(ops.directory)
	if err != nil {
		t.Fatal(err)
	}
	state, err := identity.New("https://server.example", "node")
	if err != nil {
		t.Fatal(err)
	}
	state.Current.Chain = [][]byte{{1}}
	if err := store.Save(state); err != nil {
		t.Fatal(err)
	}
	_, err = ops.Join(context.Background(), "a-setup-key", "", false)
	wantProblem(t, err, http.StatusConflict)
	if v, err := ops.Overview(context.Background()); err != nil || !v.Enrolled {
		t.Fatalf("overview: %+v %v", v, err)
	}
}

func TestClientConnectionDetailTestCountsAndDraft(t *testing.T) {
	ops, ctx := testOps(t, nil), context.Background()
	if _, err := ops.SaveConnection(ctx, client.ConnectionEdit{New: true, Name: "demo", Connector: "echo",
		Secrets: map[string]string{"prefix": "s3cret-value:"}}); err != nil {
		t.Fatal(err)
	}
	d, err := ops.Connection(ctx, "demo")
	if err != nil || len(d.Actions) != 1 || d.Actions[0] != (client.ActionView{Key: "echo", Kind: "read"}) || d.LastTest != nil {
		t.Fatalf("detail: %+v %v", d, err)
	}
	if len(d.Fields) != 1 || !d.Fields[0].Set || !d.Fields[0].Secret {
		t.Fatalf("fields: %+v", d.Fields)
	}
	r, err := ops.TestConnection(ctx, "demo")
	if err != nil || !r.Works || len(r.Counts) != 0 || len(r.Found) != 1 {
		t.Fatalf("test: %+v %v", r, err)
	}
	if d, _ := ops.Connection(ctx, "demo"); d.LastTest == nil || !d.LastTest.Works {
		t.Fatalf("last test: %+v", d.LastTest)
	}

	path := filepath.Join(ops.directory, "local.json")
	before, _ := os.ReadFile(path)
	r, err = ops.TestDraft(ctx, client.ConnectionEdit{Name: "draft", Connector: "echo", Secrets: map[string]string{"prefix": "other:"}})
	if err != nil || !r.Works {
		t.Fatalf("draft: %+v %v", r, err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatal("testing a draft changed local.json")
	}
}

func TestClientMaskingPreview(t *testing.T) {
	ops, ctx := testOps(t, nil), context.Background()
	for _, level := range []string{"layout", "masked", "real"} {
		p, err := ops.MaskingPreview(ctx, client.MaskingEdit{Level: level, Plain: []string{"department"}})
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(p.Masked)
		if strings.Contains(string(raw), "example-password") {
			t.Fatalf("%s: the password reached the preview: %s", level, raw)
		}
		if level == "masked" && (strings.Contains(string(raw), "Ada Example") || strings.Contains(string(raw), "ada@example.org") ||
			p.Masked["department"] != "Finance") {
			t.Fatalf("masked: %s", raw)
		}
	}
	if _, err := os.Stat(filepath.Join(ops.directory, "local.json")); err == nil {
		raw, _ := os.ReadFile(filepath.Join(ops.directory, "local.json"))
		if strings.Contains(string(raw), "masking") {
			t.Fatal("the preview saved masking settings")
		}
	}
}

func TestClientMaskingPreviewShowsTheTextChoices(t *testing.T) {
	ops, ctx := testOps(t, nil), context.Background()
	p, err := ops.MaskingPreview(ctx, client.MaskingEdit{Level: "masked"})
	if err != nil || len(p.Texts) != 1 || p.Texts[0].Field != "notes" || p.Texts[0].InForce != "standin" {
		t.Fatalf("texts: %+v %v", p.Texts, err)
	}
	c := p.Texts[0].Choices
	held, _ := c["standin"].(map[string]any)
	if held["text"] != "[text 1]" || p.Masked["notes"] == p.Example["notes"] {
		t.Fatalf("standin: %#v", c["standin"])
	}
	if c["record"].(map[string]any)[masking.UntrustedKey] != "[name 1] asked for access to the Finance reports. Call [name 1 part 1] on [phone 1]. Sam Doe approved it." {
		t.Fatalf("record: %#v", c["record"])
	}
	// Sent as it is, the text still keeps the values the record hides behind their placeholders.
	if c["real"].(map[string]any)[masking.UntrustedKey] != "[name 1] asked for access to the Finance reports. Call Ada on [phone 1]. Sam Doe approved it." {
		t.Fatalf("real: %#v", c["real"])
	}

	floored := testOps(t, map[string]string{"INCENTRU_MASKING_FLOOR": "masked"})
	p, err = floored.MaskingPreview(ctx, client.MaskingEdit{Level: "masked",
		Exceptions: []client.Exception{{Field: "notes", Rule: masking.Record}}})
	if err != nil || p.Texts[0].Choices["record"] != nil || p.Texts[0].Choices["real"] != nil || p.Texts[0].InForce != "standin" {
		t.Fatalf("under the floor: %+v %v", p.Texts, err)
	}
	if _, err := ops.SetMasking(ctx, client.MaskingEdit{Level: "masked",
		Exceptions: []client.Exception{{Field: "notes", Rule: masking.Record}}}); err != nil {
		t.Fatalf("record is refused: %v", err)
	}
}

func TestClientMaskingFlowsRoundTripAndAreKept(t *testing.T) {
	ops, ctx := testOps(t, nil), context.Background()
	for _, name := range []string{"a", "b"} {
		if _, err := ops.SaveConnection(ctx, client.ConnectionEdit{New: true, Name: name, Connector: "echo"}); err != nil {
			t.Fatal(err)
		}
	}
	flows := []client.Flow{{From: "a", To: "b", Kinds: []string{"email", "phone"}}}
	v, err := ops.SetMasking(ctx, client.MaskingEdit{Level: "masked", Flows: &flows})
	if err != nil || len(v.Flows) != 1 || v.Flows[0].From != "a" || v.Flows[0].To != "b" ||
		strings.Join(v.Flows[0].Kinds, ",") != "email,phone" || len(v.Kinds) != len(masking.Kinds) {
		t.Fatalf("set flows: %+v %v", v, err)
	}
	got, err := ops.Masking(ctx)
	if err != nil || len(got.Flows) != 1 || got.Flows[0].To != "b" || strings.Join(got.Flows[0].Kinds, ",") != "email,phone" {
		t.Fatalf("read flows: %+v %v", got, err)
	}
	if !slices.Contains(got.Text, "note") || slices.Contains(got.Text, "article_text") {
		t.Fatalf("free-text fields: %v", got.Text)
	}
	if v, err = ops.SetMasking(ctx, client.MaskingEdit{Level: "masked"}); err != nil || len(v.Flows) != 1 {
		t.Fatalf("an edit without flows dropped them: %+v %v", v, err)
	}
	none := []client.Flow{}
	if v, err = ops.SetMasking(ctx, client.MaskingEdit{Level: "masked", Flows: &none}); err != nil || len(v.Flows) != 0 {
		t.Fatalf("empty flows keep some: %+v %v", v, err)
	}
}

func TestClientMaskingFlowsRejectBadInput(t *testing.T) {
	ops, ctx := testOps(t, nil), context.Background()
	for _, name := range []string{"a", "b"} {
		if _, err := ops.SaveConnection(ctx, client.ConnectionEdit{New: true, Name: name, Connector: "echo"}); err != nil {
			t.Fatal(err)
		}
	}
	for name, f := range map[string]client.Flow{
		"bad kind":  {From: "a", To: "b", Kinds: []string{"shoe-size"}},
		"unknown":   {From: "a", To: "nope"},
		"same ends": {From: "a", To: "a"},
	} {
		flows := []client.Flow{f}
		_, err := ops.SetMasking(ctx, client.MaskingEdit{Level: "masked", Flows: &flows})
		if err == nil {
			t.Fatalf("%s: accepted", name)
		}
		wantProblem(t, err, http.StatusBadRequest)
	}
	if v, err := ops.Masking(ctx); err != nil || len(v.Flows) != 0 {
		t.Fatalf("a rejected edit saved flows: %+v %v", v, err)
	}
}

func TestClientShowsHTTPReadsAndChangesApart(t *testing.T) {
	ops, ctx := testOps(t, nil), context.Background()
	if _, err := ops.SaveConnection(ctx, client.ConnectionEdit{New: true, Name: "api", Connector: "http",
		Set: map[string]any{"base_url": "https://api.example.com"}}); err != nil {
		t.Fatal(err)
	}
	d, err := ops.Connection(ctx, "api")
	if err != nil || len(d.Actions) != 2 || d.Actions[0].Kind != "read" || d.Actions[1].Kind != "change" {
		t.Fatalf("detail: %+v %v", d.Actions, err)
	}
}

func TestClientConnectionDescription(t *testing.T) {
	ops, ctx := testOps(t, nil), context.Background()
	about := "  GET /tickets: List tickets  "
	if _, err := ops.SaveConnection(ctx, client.ConnectionEdit{New: true, Name: "api", Connector: "http",
		Set: map[string]any{"base_url": "https://api.example.com"}, Description: &about}); err != nil {
		t.Fatal(err)
	}
	if d, err := ops.Connection(ctx, "api"); err != nil || d.Description != "GET /tickets: List tickets" {
		t.Fatalf("description %q %v", d.Description, err)
	}
	none := ""
	if _, err := ops.SaveConnection(ctx, client.ConnectionEdit{Name: "api", Description: &none}); err != nil {
		t.Fatal(err)
	}
	if d, _ := ops.Connection(ctx, "api"); d.Description != "" {
		t.Fatalf("not removed: %q", d.Description)
	}
	text, _, err := ops.OpenAPISummary(ctx, []byte(`{"openapi":"3.0.0","info":{"title":"Helpdesk"},
		"paths":{"/tickets":{"get":{"summary":"List tickets"}}}}`))
	if err != nil || !strings.Contains(text, "GET /tickets") {
		t.Fatalf("summary %q %v", text, err)
	}
	_, _, err = ops.OpenAPISummary(ctx, []byte("{"))
	wantProblem(t, err, http.StatusBadRequest)
}

func TestClientConnectionOutsideContent(t *testing.T) {
	ops, ctx := testOps(t, nil), context.Background()
	if _, err := ops.SaveConnection(ctx, client.ConnectionEdit{New: true, Name: "desk", Connector: "zendesk",
		Set: map[string]any{"base_url": "https://example.zendesk.example"}}); err != nil {
		t.Fatal(err)
	}
	if d, err := ops.Connection(ctx, "desk"); err != nil || !d.OutsideContent || !d.OutsideContentDefault {
		t.Fatalf("detail %+v %v", d, err)
	}
	if _, err := ops.SaveConnection(ctx, client.ConnectionEdit{Name: "desk", OutsideContent: new(false)}); err != nil {
		t.Fatal(err)
	}
	if d, _ := ops.Connection(ctx, "desk"); d.OutsideContent || !d.OutsideContentDefault {
		t.Fatalf("after turning it off %+v", d)
	}
}

func TestClientDraftTestExplainsAClosedAddress(t *testing.T) {
	ops, ctx := testOps(t, nil), context.Background()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	r, err := ops.TestDraft(ctx, client.ConnectionEdit{Name: "draft", Connector: "http",
		Set: map[string]any{"base_url": "http://" + addr}})
	if err != nil || r.Works {
		t.Fatalf("draft: %+v %v", r, err)
	}
	if r.Problem != "refused" || r.Title != "Nothing answers at this address." || r.Hint == "" || r.Message == "" {
		t.Fatalf("result: %+v", r)
	}
}

// installChanged installs the example module under key, changed by change.
func installChanged(t *testing.T, env map[string]string, key string, change func(m map[string]any)) {
	t.Helper()
	from := filepath.Join("..", "..", "internal", "connector", "testdata", "modules", "example_helpdesk")
	raw, err := os.ReadFile(filepath.Join(from, "connector.json"))
	if err != nil {
		t.Fatal(err)
	}
	logo, err := os.ReadFile(filepath.Join(from, "logo.svg"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	m["key"] = key
	change(m)
	if raw, err = json.Marshal(m); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), key)
	if err := errors.Join(os.Mkdir(dir, 0o700), os.WriteFile(filepath.Join(dir, "connector.json"), raw, 0o600),
		os.WriteFile(filepath.Join(dir, "logo.svg"), logo, 0o600)); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := invoke(t, env, "integrations", "install", "--dev", dir); code != 0 {
		t.Fatalf("install %s: %d %s%s", key, code, out, errOut)
	}
}

func TestClientSignInSetupOfASiteThatMakesAPassword(t *testing.T) {
	env := standaloneEnv(t)
	signIn := func(typ, address string) func(m map[string]any) {
		return func(m map[string]any) {
			m["language"] = 13
			m["connection"].(map[string]any)["sign_in"] = map[string]any{"type": typ, "address": address, "note": "It only reads.",
				"store": map[string]any{"username": "base_url", "password": "api_token"}}
		}
	}
	installChanged(t, env, "example_site", signIn("wordpress", "{base_url}"))
	installChanged(t, env, "example_shop", signIn("wordpress", "{base_url}"))
	installChanged(t, env, "example_part", signIn("wordpress", "{base_url}/part"))
	installChanged(t, env, "example_files", signIn("nextcloud", "{base_url}"))
	getenv := func(k string) string { return env[k] }
	ops := &nodeOps{directory: stateDir("", getenv), explicitDir: true, getenv: getenv, log: quietLog()}
	infos, err := ops.Connectors(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range infos {
		if want := c.Key == "example_files"; strings.HasPrefix(c.Key, "example_") && (c.SignInAnywhere != want || c.SignInNote != "It only reads." || c.SignInType == "") {
			t.Errorf("%s: %+v", c.Key, c)
		}
	}
	set := map[string]any{"base_url": "https://example.org/"}
	s, err := ops.SignInSetup(t.Context(), client.SignInStart{Connector: "example_site", Set: set, With: []string{"example_shop"}})
	if err != nil {
		t.Fatal(err)
	}
	if s.Type != "wordpress" || s.Address != "https://example.org" || len(s.Fills) != 2 || s.HTTP == nil ||
		s.Fills["example_shop"].AddressField != "base_url" || !s.Fills["example_shop"].Secret["api_token"] || s.Fills["example_shop"].Secret["base_url"] {
		t.Fatalf("setup: %+v", s)
	}
	for _, other := range []string{"example_files", "example_part", "not_here", "http"} {
		_, err := ops.SignInSetup(t.Context(), client.SignInStart{Connector: "example_site", Set: set, With: []string{other}})
		if err == nil {
			t.Errorf("one approval serves %s too", other)
		}
	}
}

func TestClientSignInSetupTakesTheAddressTyped(t *testing.T) {
	env := standaloneEnv(t)
	dir := filepath.Join("..", "..", "internal", "connector", "testdata", "modules", "example_helpdesk")
	if code, out, errOut := invoke(t, env, "integrations", "install", "--dev", dir); code != 0 {
		t.Fatalf("install: %d %s%s", code, out, errOut)
	}
	getenv := func(k string) string { return env[k] }
	ops := &nodeOps{directory: stateDir("", getenv), explicitDir: true, getenv: getenv, log: quietLog()}
	ctx := context.Background()
	infos, err := ops.Connectors(ctx)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(infos, func(c client.ConnectorInfo) bool { return c.Key == "example_helpdesk" })
	if i < 0 || infos[i].SignIn != "Sign in with Example Helpdesk" || !slices.Equal(infos[i].SignInFields, []string{"api_token"}) {
		t.Fatalf("connector: %+v", infos[i:])
	}
	if f := infos[i].Fields[1]; f.Where == "" || f.Link == nil {
		t.Fatalf("field: %+v", f)
	}
	_, err = ops.SignInSetup(ctx, client.SignInStart{Connector: "example_helpdesk"})
	wantProblem(t, err, http.StatusBadRequest)
	s, err := ops.SignInSetup(ctx, client.SignInStart{Connector: "example_helpdesk",
		Set: map[string]any{"base_url": "https://helpdesk.example.org/"}})
	if err != nil {
		t.Fatal(err)
	}
	if s.AuthorizeURL != "https://helpdesk.example.org/oauth/authorize" || s.TokenURL != "https://helpdesk.example.org/oauth/token" ||
		s.ClientID != "incentru" || !s.Fills["example_helpdesk"].Secret["api_token"] || s.HTTP == nil {
		t.Fatalf("setup: %+v", s)
	}
}

func TestTheTestFillsInOnlyWhatNobodyChose(t *testing.T) {
	ops, ctx := testOps(t, nil), context.Background()
	for name, set := range map[string]map[string]any{"empty": {}, "chosen": {"directory_type": "other"}} {
		set["uri"] = "ldap://ldap.example.org"
		set["bind_dn"] = "cn=reader,dc=example,dc=org"
		if _, err := ops.SaveConnection(ctx, client.ConnectionEdit{New: true, Name: name, Connector: "ldap", Set: set,
			Secrets: map[string]string{"bind_password": "a-secret-password"}}); err != nil {
			t.Fatal(err)
		}
	}
	store, data, err := ops.open()
	if err != nil {
		t.Fatal(err)
	}
	id := func(name string) string { return data.Connections[data.Find(name)].ID }
	// Someone changes the system while its test runs.
	if _, err := ops.SaveConnection(ctx, client.ConnectionEdit{Name: "empty", Set: map[string]any{"base_dn": "dc=example,dc=org"}}); err != nil {
		t.Fatal(err)
	}
	keep := func(name, out string) map[string]any {
		t.Helper()
		if err := keepTested(store, ops.moduleOf("ldap"), id(name), []byte(out)); err != nil {
			t.Fatal(err)
		}
		_, now, err := ops.open()
		if err != nil {
			t.Fatal(err)
		}
		return now.Connections[now.Find(name)].Config
	}
	for _, out := range []string{`{"ok":true}`, `{"settings":{"directory_type":"unheard of"}}`, `{"settings":{"nothing":"x","uri":"ldap://other.example.org","bind_password":"x"}}`} {
		if c := keep("empty", out); c["directory_type"] != nil && c["directory_type"] != "" || c["uri"] != "ldap://ldap.example.org" {
			t.Errorf("%s: %v", out, c)
		}
	}
	const ad = `{"ok":true,"settings":{"directory_type":"active_directory"}}`
	if c := keep("empty", ad); c["directory_type"] != "active_directory" || c["base_dn"] != "dc=example,dc=org" {
		t.Errorf("a type nobody chose: %v", c)
	}
	if c := keep("chosen", ad); c["directory_type"] != "other" {
		t.Errorf("a chosen type became %v", c["directory_type"])
	}
}
