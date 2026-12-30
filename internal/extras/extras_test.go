// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package extras

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/secrets"
)

func reading(path string) []byte {
	return []byte(`{"title":"List articles","description":"List the articles.","read_only":true,
		"input_schema":{"type":"object","properties":{}},"output_schema":{"type":"object","properties":{"count":{"type":"number"}}},
		"classes":{"count":"organisational"},"requests":[{"name":"q","path":"` + path + `"}],"output":"{'count': 1}"}`)
}

func changing(undo string) []byte {
	return []byte(`{"title":"Close","description":"Close a ticket.",
		"input_schema":{"type":"object","properties":{}},"output_schema":{"type":"object","properties":{}},
		"requests":[{"name":"q","method":"POST","path":"'/close'"}],"output":"{'ok': true}","undo":` + undo + `}`)
}

func save(t *testing.T, s Store, integration, key string, raw []byte) {
	t.Helper()
	if err := s.Save(integration, key, raw); err != nil {
		t.Fatal(err)
	}
}

func ownKeys(reg *connector.Registry, integration string) string {
	var out []string
	c, _ := reg.Get(integration)
	for _, a := range c.Manifest().Actions {
		if a.Own {
			out = append(out, a.Key)
		}
	}
	return strings.Join(out, " ")
}

func TestStore(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	if s.Signature() != "" {
		t.Error("an empty store has a signature")
	}
	save(t, s, "http", "list_articles", reading("'/articles'"))
	one := s.Signature()
	info, err := os.Stat(filepath.Join(s.Dir, Dir, "http", "list_articles.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("%v, %v", info, err)
	}
	save(t, s, "http", "list_articles", reading("'/articles/all'"))
	if e, err := s.Get("http", "list_articles"); err != nil || e.Name() != "own_list_articles" || e.Action.Requests[0].Path != "'/articles/all'" {
		t.Fatalf("%+v, %v", e, err)
	}
	if s.Signature() == one {
		t.Error("a change keeps the signature")
	}
	for _, names := range [][2]string{{"../x", "a"}, {"http", "../a"}, {"http", "a/b"}, {"http", ""}, {"", "a"}, {"http", "own_a"}} {
		if s.Save(names[0], names[1], reading("'/x'")) == nil {
			t.Errorf("%q was saved", names)
		}
	}
	if s.Save("http", "big", append(reading("'/x'"), []byte(strings.Repeat(" ", 10)+"x")...)) == nil {
		t.Error("text after the action was saved")
	}
	if err := s.Remove("http", "list_articles"); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove("http", "list_articles"); !errors.Is(err, ErrNone) {
		t.Errorf("removing it again: %v", err)
	}
	if list, bad := s.List(); len(list)+len(bad) != 0 {
		t.Errorf("left: %v %v", list, bad)
	}
	for i := range MaxActions {
		save(t, s, "http", fmt.Sprintf("a%d", i), reading("'/x'"))
	}
	if s.Save("http", "more", reading("'/x'")) == nil {
		t.Errorf("more than %d were saved", MaxActions)
	}
	save(t, s, "http", "a1", reading("'/y'")) // changing one is still fine
}

func TestApply(t *testing.T) {
	base := connector.Builtin()
	s := Store{Dir: t.TempDir()}
	if reg, bad := Apply(base, s.Dir); reg != base || bad != nil {
		t.Fatal("an empty store changes the registry")
	}
	save(t, s, "http", "list_articles", reading("'/articles'"))
	save(t, s, "http", "climbs", reading("'/../x'"))
	save(t, s, "http", "close", changing(`{"action":"own_gone"}`))
	save(t, s, "http", "again", changing(`{"action":"own_close"}`))
	save(t, s, "ldap", "list", reading("'/x'"))
	save(t, s, "nowhere", "list", reading("'/x'"))
	if err := os.WriteFile(filepath.Join(s.Dir, Dir, "http", "broken.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 2 { // worked out, then kept
		reg, bad := Apply(base, s.Dir)
		if got := ownKeys(reg, "http"); got != "own_again own_close own_list_articles" {
			t.Errorf("added: %s", got)
		}
		if ownKeys(base, "http")+ownKeys(reg, "ldap") != "" {
			t.Error("actions were added elsewhere")
		}
		var keys []string
		for _, p := range bad {
			keys = append(keys, p.Integration+"/"+p.Key)
		}
		if got := strings.Join(keys, " "); len(keys) != 4 || !strings.Contains(got, "http/broken") || !strings.Contains(got, "http/climbs") ||
			!strings.Contains(got, "ldap/list") || !strings.Contains(got, "nowhere/list") {
			t.Errorf("left out: %v", bad)
		}
		c, _ := reg.Get("http")
		if m := connector.ModuleOf(c); !m.Actions["own_close"].Undo.Never || m.Actions["own_again"].Undo.Action != "own_close" {
			t.Errorf("undo: %+v, %+v", m.Actions["own_close"].Undo, m.Actions["own_again"].Undo)
		}
	}
	if err := s.Remove("http", "list_articles"); err != nil {
		t.Fatal(err)
	}
	if reg, _ := Apply(base, s.Dir); ownKeys(reg, "http") != "own_again own_close" {
		t.Errorf("after removing one: %s", ownKeys(reg, "http"))
	}
}

func TestMissing(t *testing.T) {
	dir := t.TempDir()
	if err := (MissingStore{Dir: dir}).Record("desk", "", Said{Need: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, MissingFile)); err == nil {
		t.Error("a note was written without a key")
	}
	key, err := secrets.NewEnvelope(strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	s := MissingStore{Dir: dir, Key: key}
	for _, need := range []string{"List the articles", "Reopen a ticket", "list  the articles"} {
		if err := s.Record("desk", "Some tool", Said{Need: need, Why: "Asked for it"}); err != nil {
			t.Fatal(err)
		}
	}
	raw, _ := os.ReadFile(filepath.Join(dir, MissingFile))
	if strings.Contains(string(raw), "rticles") || strings.Contains(string(raw), "Asked") {
		t.Errorf("written readable: %s", raw)
	}
	list, err := s.List("desk")
	if err != nil || len(list) != 2 || list[0].Times != 2 || list[0].Need != "list the articles" || list[0].Why != "Asked for it" {
		t.Fatalf("%+v, %v", list, err)
	}
	if other, _ := s.List("other"); len(other) != 0 {
		t.Errorf("another connection has %v", other)
	}
	if err := s.Remove(func(_, id string) bool { return id == list[0].ID }); err != nil {
		t.Fatal(err)
	}
	for i := range maxMissing + 5 {
		if err := s.Record("desk", "", Said{Need: fmt.Sprint("need ", i)}); err != nil {
			t.Fatal(err)
		}
	}
	if list, _ := s.List("desk"); len(list) != maxMissing {
		t.Errorf("%d notes are kept", len(list))
	}
}
