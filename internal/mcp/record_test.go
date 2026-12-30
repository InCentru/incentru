// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/sessions"
)

// recorded gives cfg a record and returns how to open it.
func recorded(t *testing.T, cfg *Config) (dir string, open func() sessions.Session) {
	t.Helper()
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	dir = t.TempDir()
	if cfg.Record, err = sessions.New(dir, env, "abcdefgh", nil); err != nil {
		t.Fatal(err)
	}
	return dir, func() sessions.Session {
		s, err := sessions.Open(dir, "abcdefgh", env)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
}

// told is each step in a few words.
func told(s sessions.Session) string {
	var out []string
	for _, st := range s.Steps {
		w := []string{st.What}
		for _, x := range []string{st.System, st.Action, st.Does, st.Why, strings.Join(st.Fields, ","), strings.Join(st.About, ",")} {
			if x != "" {
				w = append(w, x)
			}
		}
		out = append(out, strings.Join(w, " "))
	}
	return strings.Join(out, "\n")
}

func TestARecordTellsTheStepsOfASession(t *testing.T) {
	var ran int
	cfg, st, entries := holding(t, &people{}, &ran)
	dir, open := recorded(t, &cfg)
	stepSession(t, cfg, initialize,
		call(2, toolConnections, `{"purpose":"  Clean up\naccounts "}`),
		call(3, "read_crm__find", find),
		call(4, "crm__remove", removeAnn),
		call(5, "crm__remove", removeAnn),
		decide(t, st, true),
		call(6, "crm__remove", removeAnn),
		call(7, "crm__remove", `{"input":{"email":"[email 77]"}}`),
		call(8, "crm__remove", `{"input":{"email":"ann@example.com","made up by the AI for Ann":1},"dry_run":true}`),
	)
	s := open()
	want := strings.Join([]string{
		"prep",
		"read crm find",
		"asked crm remove removed [email 1]",
		"changed crm remove removed [email 1]",
		"refused crm remove removed placeholder",
		"tried crm remove removed",
	}, "\n")
	if got := told(s); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	if s.Tool != "t" || s.Ended.IsZero() || len(s.Purposes) != 1 || s.Purposes[0].Clean != "Clean up accounts" {
		t.Fatalf("%+v", s)
	}
	if a := s.Steps[2]; a.Approval == "" || a.Until.IsZero() || s.Steps[3].Approval != a.Approval {
		t.Fatalf("%+v", s.Steps)
	}
	if from := s.Steps[2].From["[email 1]"]; !slices.Equal(from, []string{"c1"}) {
		t.Fatalf("a placeholder came from %q", from)
	}
	if f := s.Steps[1].Found; f == nil || *f == 0 {
		t.Fatalf("a read says how many it found: %+v", s.Steps[1])
	}
	for _, e := range *entries {
		if e.Session != "" && e.Session != s.ID {
			t.Fatalf("an activity entry of session %q", e.Session)
		}
	}
	// Neither the file nor what is in it holds a value.
	raw, err := os.ReadFile(filepath.Join(dir, sessions.Dir, s.ID+".log"))
	if err != nil {
		t.Fatal(err)
	}
	all, _ := json.Marshal(s)
	for _, text := range []string{string(raw), string(all)} {
		for _, no := range []string{"example.com", "Ann", "made up", "[email 77]"} {
			if strings.Contains(text, no) {
				t.Fatalf("the record holds %q: %s", no, text)
			}
		}
	}
}

func TestWhatASessionIsForNamesNobody(t *testing.T) {
	const said = "Turn off Ann Example, ann@example.com, and Project Heron; key AKIAIOSFODNN7EXAMPLE"
	for _, noWords := range []bool{false, true} {
		cfg := config(&people{}, locks.Locks{})
		load := cfg.Load
		cfg.Load = func() (local.Data, error) {
			d, err := load()
			d.OwnWords = []string{"Project Heron"}
			return d, err
		}
		cfg.NoWords = noWords
		_, open := recorded(t, &cfg)
		args, _ := json.Marshal(map[string]string{"purpose": said})
		session(t, cfg, initialize, call(2, toolConnections, string(args)))
		p := open().Purposes
		if len(p) != 1 {
			t.Fatalf("%+v", p)
		}
		for _, no := range []string{"ann@example.com", "Heron", "AKIA"} {
			if strings.Contains(p[0].Clean, no) {
				t.Errorf("%q is in %q", no, p[0].Clean)
			}
		}
		if len(p[0].Clean) == 0 || strings.ContainsAny(p[0].Clean, "0123456789") {
			t.Errorf("a stand-in reads like a placeholder of the session: %q", p[0].Clean)
		}
		if (p[0].Own == said) == noWords {
			t.Errorf("noWords %v kept %q", noWords, p[0].Own)
		}
	}
}

// What the AI tool wrote before the session read the name is gone through again.
func TestWhatASessionIsForLearnsNames(t *testing.T) {
	cfg := config(&people{}, locks.Locks{})
	cfg.Run = func(context.Context, *agentv2.Task) (*agentv2.Result, string) {
		return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{
			OutputJson: []byte(`{"full_name":"Zelda Quillfeather"}`)}}}, ""
	}
	_, open := recorded(t, &cfg)
	session(t, cfg, initialize, call(2, toolConnections, `{"purpose":"Look at Zelda Quillfeather"}`), call(3, "read_crm__find", find))
	p := open().Purposes
	if len(p) != 1 || p[0].Clean != "Look at [name 1]" || p[0].Own != "Look at Zelda Quillfeather" {
		t.Fatalf("%+v", p)
	}
}

func TestFoundCountsAList(t *testing.T) {
	for answer, want := range map[string]int{
		`{"users":{"count":14,"fields":["a"],"rows":[1,2]}}`:    14,
		`{"count":3,"of":"x","groups":[{"value":1,"count":2}]}`: 3,
		`{"results":[1,2,3,4]}`:                                 4,
		`{"id":"1","name":"[name 1]"}`:                          -1,
		`not JSON`:                                              -1,
	} {
		got := -1
		if f := found(answer); f != nil {
			got = *f
		}
		if got != want {
			t.Errorf("%s: %d, not %d", answer, got, want)
		}
	}
}

func TestOnlyFieldsTheActionHasAreNamed(t *testing.T) {
	schema := map[string]any{"properties": map[string]any{"input": map[string]any{"properties": map[string]any{"email": 1, "note": 1}}}}
	got := fieldsGiven(schema, []map[string]any{{"email": "x", "Ann Example": "y", "note": nil}})
	if len(got) != 1 || got[0] != "email" {
		t.Fatal(got)
	}
}
