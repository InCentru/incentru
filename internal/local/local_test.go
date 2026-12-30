// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package local

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/secrets"
)

func TestSaveLoad(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	empty, err := s.Load()
	if err != nil || len(empty.Connections) != 0 {
		t.Fatalf("empty load: %+v %v", empty, err)
	}
	if empty.Settings.Masking == nil || empty.Settings.Masking.Level != "layout" {
		t.Fatal(empty.Settings)
	}
	if err := s.Save(Data{}); err != nil {
		t.Fatal(err)
	}
	if old, err := s.Load(); err != nil || old.Settings.Masking != nil {
		t.Fatal(old, err)
	}
	d := Data{
		Connections: []Connection{{ID: NewID(), Name: "crm", Connector: "http", Config: map[string]any{"base_url": "https://example.test"}}},
		Settings:    Settings{Masking: &Masking{Level: "layout", PlainFields: []string{"status"}}},
	}
	if err := s.Save(d); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.Find("crm") != 0 || got.Connections[0].Config["base_url"] != "https://example.test" ||
		got.Settings.Masking.Level != "layout" {
		t.Fatalf("round trip: %+v", got)
	}
}

func TestKeyCreatedOnceAndSealsBound(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	if s.HasKey() {
		t.Fatal("a key before the first use")
	}
	env, err := s.Key()
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(s.dir, KeyFile))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("key mode %04o", info.Mode().Perm())
	}
	again, err := s.Key()
	if err != nil || again.KeyID() != env.KeyID() {
		t.Fatalf("the key changed: %v", err)
	}

	c := Connection{ID: NewID(), Name: "crm"}
	if err := SetSecret(env, &c, "api_key", "s3cret-value"); err != nil {
		t.Fatal(err)
	}
	if !IsSecret(c.Config["api_key"]) {
		t.Fatalf("not a secret ref: %v", c.Config["api_key"])
	}
	name, value, err := again.Get(c.Config["api_key"].(map[string]any)["secret_ref"].(string))
	if err != nil || value != "s3cret-value" || name != secrets.ConnectionSecretName(c.ID, "api_key") {
		t.Fatalf("opened %q %q %v", name, value, err)
	}
}

func TestReplaceSecretChangesOnlyTheReplacedValue(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	env, err := s.Key()
	if err != nil {
		t.Fatal(err)
	}
	conn := func(id string) Connection {
		c := Connection{ID: id, Name: id, Config: map[string]any{"base": "https://api.example.org"}}
		for field, v := range map[string]string{"refresh_token": "rt0", "client_secret": "cs"} {
			if err := SetSecret(env, &c, field, v); err != nil {
				t.Fatal(err)
			}
		}
		return c
	}
	if err := s.Save(Data{Connections: []Connection{conn("local-a"), conn("local-b")}}); err != nil {
		t.Fatal(err)
	}
	fields, err := s.ReplaceSecret(env, "local-a", []string{"rt0", "rt-earlier"}, "rt1")
	if err != nil || len(fields) != 1 || fields[0] != "refresh_token" {
		t.Fatalf("fields %v, err %v", fields, err)
	}
	// The same value again is no longer there: nothing changes.
	if fields, err := s.ReplaceSecret(env, "local-a", []string{"rt0"}, "rt2"); err != nil || fields != nil {
		t.Fatalf("a second replacement: fields %v, err %v", fields, err)
	}
	d, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	opened := func(c Connection, field string) string {
		name, value, err := env.Get(c.Config[field].(map[string]any)["secret_ref"].(string))
		if err != nil || name != secrets.ConnectionSecretName(c.ID, field) {
			t.Fatalf("%s %s: %q %v", c.ID, field, name, err)
		}
		return value
	}
	a, b := d.Connections[d.FindID("local-a")], d.Connections[d.FindID("local-b")]
	if opened(a, "refresh_token") != "rt1" || opened(a, "client_secret") != "cs" || a.Config["base"] != "https://api.example.org" ||
		opened(b, "refresh_token") != "rt0" {
		t.Fatalf("after the replacement: %v", d.Connections)
	}
}

func TestRevealKeep(t *testing.T) {
	n := func(v int) Settings { return Settings{Reveal: &Reveal{KeepHours: &v}} }
	for _, c := range []struct {
		s     Settings
		hours int
	}{
		{Settings{}, 24}, {Settings{Reveal: &Reveal{}}, 24}, {n(0), 0}, {n(-3), 0}, {n(48), 48}, {n(5000), 720},
	} {
		if got := RevealKeepHours(c.s); got != c.hours || RevealKeep(c.s) != time.Duration(c.hours)*time.Hour {
			t.Errorf("%+v: %d hours", c.s, got)
		}
	}
}
