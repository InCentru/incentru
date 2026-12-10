// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"errors"
	"strings"
	"testing"
	"testing/fstest"
)

func TestParseReadsEveryLanguageVersion(t *testing.T) {
	for _, raw := range []string{
		`{"key":"x","kind":"declarative","language":1,"base_url":"conn.base"}`,
		`{"$schema":"https://example.org/connector.schema.json","key":"x","kind":"declarative","language":2,"base_url":"conn.base",
			"retry":{},"actions":{"a":{"requests":[{"path":"'/x'","paginate":{"type":"page","items":"resp.body"}}]}}}`,
	} {
		if _, err := Parse([]byte(raw)); err != nil {
			t.Errorf("%s: %v", raw, err)
		}
	}
}

func TestParseRefusesANewerLanguageWithAVersionError(t *testing.T) {
	_, err := Parse([]byte(`{"key":"x","kind":"declarative","language":3,"base_url":"conn.base","stream":{"a":1}}`))
	var ve *VersionError
	if !errors.As(err, &ve) || ve.Version != 3 || ve.Min != MinLanguage || ve.Max != LanguageVersion {
		t.Fatalf("err: %v", err)
	}
	if want := "the module is written in declarative language 3, and this incentru reads declarative languages 1 to 2: update incentru to run it"; err.Error() != want {
		t.Fatalf("message: %q", err.Error())
	}
	if _, err := Parse([]byte(`{"contract":2,"key":"x","new":true}`)); !errors.As(err, &ve) {
		t.Fatalf("contract: %v", err)
	}
}

func TestParseRefusesLanguage2KeysInALanguage1Module(t *testing.T) {
	for feature, raw := range map[string]string{
		"paginate":         `"actions":{"a":{"requests":[{"path":"'/x'","paginate":{"type":"page","items":"resp.body"}}]}}`,
		"for_each":         `"actions":{"a":{"requests":[{"path":"'/x'","for_each":"[1]"}]}}`,
		"retry":            `"retry":{}`,
		"client_cert":      `"client_cert":"conn.cert"`,
		`auth type "hmac"`: `"auth":[{"type":"hmac"}]`,
		"form":             `"test":{"requests":[{"path":"'/x'","form":{}}]}`,
	} {
		_, err := Parse([]byte(`{"key":"x","kind":"declarative","language":1,"base_url":"conn.base",` + raw + `}`))
		if err == nil || err.Error() != feature+` needs "language": 2` {
			t.Errorf("%s: %v", feature, err)
		}
	}
}

func TestParseRefusesValuesOverTheLanguagesLimits(t *testing.T) {
	for want, req := range map[string]string{
		"give one":         `{"json":"{}","body":"'x'","content_type":"text/plain"}`,
		"content_type":     `{"body":"'x'"}`,
		"max_items":        `{"for_each":"[1]","max_items":5000}`,
		"concurrency":      `{"for_each":"[1]","concurrency":64}`,
		"go with for_each": `{"concurrency":2}`,
		"paginate type":    `{"paginate":{"type":"scroll","items":"resp.body"}}`,
		"needs next":       `{"paginate":{"type":"cursor","items":"resp.body"}}`,
		"max_pages":        `{"paginate":{"type":"page","items":"resp.body","max_pages":2000}}`,
		"unknown response": `{"response":"yaml"}`,
	} {
		_, err := Parse([]byte(`{"key":"x","kind":"declarative","language":2,"base_url":"conn.base","actions":{"a":{"requests":[` + req + `]}}}`))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
	if _, err := Parse([]byte(`{"key":"x","language":2,"retry":{"max_retries":9}}`)); err == nil {
		t.Error("max_retries 9 parsed")
	}
}

func TestLoadReadsAWasmModulesCode(t *testing.T) {
	manifest := `{"contract":1,"kind":"wasm","host":1,"key":"example","name":"Example","version":"1.0.0","connection":{"fields":[]},"privacy":{},"actions":{}}`
	fsys := fstest.MapFS{"m/connector.json": {Data: []byte(manifest)}}
	if _, err := Load(fsys, "m"); err == nil || !strings.Contains(err.Error(), WasmFile) {
		t.Fatalf("without %s: %v", WasmFile, err)
	}
	fsys["m/connector.wasm"] = &fstest.MapFile{Data: []byte("\x00asm\x01\x00\x00\x00")}
	m, err := Load(fsys, "m")
	if err != nil || len(m.Wasm()) != 8 {
		t.Fatalf("with it: %v %d", err, len(m.Wasm()))
	}
	fsys["m/connector.wasm"] = &fstest.MapFile{Data: make([]byte, MaxWasm+1)}
	if _, err := Load(fsys, "m"); err == nil {
		t.Fatal("an oversized module loaded")
	}
}

func TestParseChecksRecommendations(t *testing.T) {
	const conn = `"connection":{"fields":[{"key":"region"},{"key":"token","secret":true}]}`
	ok := `{"key":"x",` + conn + `,"recommendations":[{"key":"region","message":"Choose the region.","field":"region","when":"empty"},
		{"key":"legacy","message":"Move off the legacy region.","field":"region","when":"equals","value":"old"},
		{"key":"token","message":"Add a token.","field":"token","when":"empty"}]}`
	if _, err := Parse([]byte(ok)); err != nil {
		t.Fatal(err)
	}
	for want, rec := range map[string]string{
		"has no key":       `{"message":"m","field":"region","when":"empty"}`,
		"lower case":       `{"key":"Region","message":"m","field":"region","when":"empty"}`,
		"has no message":   `{"key":"r","field":"region","when":"empty"}`,
		"names no setting": `{"key":"r","message":"m","when":"empty"}`,
		"when is":          `{"key":"r","message":"m","field":"region","when":"later"}`,
		"needs a value":    `{"key":"r","message":"m","field":"region","when":"equals"}`,
		"has no setting":   `{"key":"r","message":"m","field":"zone","when":"empty"}`,
		"is a secret":      `{"key":"r","message":"m","field":"token","when":"equals","value":"x"}`,
		"is there twice":   `{"key":"r","message":"m","field":"region","when":"set"},{"key":"r","message":"m","field":"region","when":"empty"}`,
	} {
		_, err := Parse([]byte(`{"key":"x",` + conn + `,"recommendations":[` + rec + `]}`))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestParseChecksTasks(t *testing.T) {
	const acts = `"actions":{"search":{},"unlock":{}}`
	ok := `{"key":"x",` + acts + `,"tasks":[{"key":"unlock","title":"Unlock an account","request":"In {system}, unlock the account of Jane Doe.","actions":["search","unlock"]}]}`
	m, err := Parse([]byte(ok))
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Tasks) != 1 || m.Tasks[0].Title != "Unlock an account" {
		t.Fatalf("tasks: %+v", m.Tasks)
	}
	for want, task := range map[string]string{
		"is there twice":     `{"key":"a","title":"t","request":"r"},{"key":"a","title":"t","request":"r"}`,
		"has no action":      `{"key":"a","title":"t","request":"r","actions":["delete"]}`,
		"only placeholder":   `{"key":"a","title":"t","request":"In {system}, find {user}."}`,
		"longer than 60":     `{"key":"a","title":"` + strings.Repeat("x", 61) + `","request":"r"}`,
		"lower-case letters": `{"key":"Unlock","title":"t","request":"r"}`,
		"has no request":     `{"key":"a","title":"t"}`,
	} {
		_, err := Parse([]byte(`{"key":"x",` + acts + `,"tasks":[` + task + `]}`))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestParseRefusesAnUnknownCheckCode(t *testing.T) {
	ok := `{"key":"x","kind":"declarative","language":1,"base_url":"conn.base","checks":[{"if":"false","code":"transient"}],` +
		`"actions":{"a":{"requests":[{"path":"'/x'","after":[{"if":"false","code":"conflict"}]}]}}}`
	if _, err := Parse([]byte(ok)); err != nil {
		t.Fatalf("known codes: %v", err)
	}
	_, err := Parse([]byte(`{"key":"x","kind":"declarative","language":1,"base_url":"conn.base","actions":{"a":{"checks":[{"if":"false","code":"gone"}]}}}`))
	if err == nil || !strings.Contains(err.Error(), `unknown check code "gone"`) {
		t.Fatalf("err: %v", err)
	}
}

func TestParseChecksRecommendedPrivacy(t *testing.T) {
	ok := `{"key":"x","kind":"declarative","language":2,"base_url":"conn.base","privacy":{"preset":"hide-personal",
		"defaults":{"text":{"rule":"real","why":"Posts are public."}},
		"controls":[{"key":"pages","title":"Pages","fields":["body"],"rules":["standin","real"],"default":"real"}]}}`
	m, err := Parse([]byte(ok))
	if err != nil {
		t.Fatal(err)
	}
	if m.Privacy.Preset != "hide-personal" || m.Privacy.Defaults["text"].Rule != "real" || m.Privacy.Controls[0].Default != "real" {
		t.Fatalf("privacy: %+v", m.Privacy)
	}
	for name, privacy := range map[string]string{
		"show everything":     `{"preset":"show-everything"}`,
		"personal default":    `{"defaults":{"personal":{"rule":"real","why":"x"}}}`,
		"summary on ids":      `{"defaults":{"identifier":{"rule":"summary","why":"x"}}}`,
		"no why":              `{"defaults":{"text":{"rule":"real"}}}`,
		"default not offered": `{"controls":[{"key":"p","title":"P","fields":["body"],"rules":["standin"],"default":"real"}]}`,
	} {
		raw := `{"key":"x","kind":"declarative","language":2,"base_url":"conn.base","privacy":` + privacy + `}`
		if _, err := Parse([]byte(raw)); err == nil {
			t.Errorf("%s: parsed", name)
		}
	}
}

func TestParseReadsConnectionGuidance(t *testing.T) {
	raw := `{"key":"x","kind":"declarative","language":2,"base_url":"conn.site_url","connection":{
		"fields":[{"key":"site_url","label":"Site address","help":"h","type":"url"},
			{"key":"token","label":"Token","help":"h","secret":true,"where":"Profile → Tokens",
			 "link":{"label":"Create one","url":"{site_url}/profile/tokens"}}],
		"problems":{"denied":{"title":"Example refused the token.","fix":"Create a new one."}},
		"sign_in":{"authorize_url":"{site_url}/oauth/authorize","token_url":"{site_url}/oauth/token",
			"client_id":"incentru","scopes":["read"],"store":{"refresh_token":"token"}}}}`
	m, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	f, _ := m.Field("token")
	if f.Where != "Profile → Tokens" || f.Link == nil || f.Link.URL != "{site_url}/profile/tokens" {
		t.Fatalf("field: %+v", f)
	}
	if m.Connection.Problems["denied"].Fix != "Create a new one." {
		t.Fatalf("problems: %+v", m.Connection.Problems)
	}
	if s := m.Connection.SignIn; s == nil || s.Store["refresh_token"] != "token" || s.Scopes[0] != "read" {
		t.Fatalf("sign_in: %+v", s)
	}
}
