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
