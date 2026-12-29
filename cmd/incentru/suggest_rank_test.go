// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/suggest"
)

func offeredFields(entries []suggest.Entry) []string {
	var names []string
	for _, e := range entries {
		names = append(names, e.Field)
	}
	return names
}

func TestExampleOrgOffers(t *testing.T) {
	r := startDemoRig(t, standaloneEnv(t), nil)
	before, err := r.ops.Suggestions(t.Context(), "helpdesk")
	if err != nil || !slices.Equal(offeredFields(before), []string{"status", "priority"}) || len(before[0].Values) != 0 {
		t.Fatalf("before the first listing: %+v %v", before, err)
	}
	r = exampleOrg(t)
	start := time.Now()
	all, err := r.ops.Suggestions(t.Context(), "")
	if took := time.Since(start); err != nil || took > 200*time.Millisecond {
		t.Errorf("the offers took %s: %v", took, err)
	}
	of := map[string][]suggest.Entry{}
	for _, e := range all {
		of[e.Connection] = append(of[e.Connection], e)
	}
	if e := of["helpdesk"]; !slices.Equal(offeredFields(e), []string{"status", "priority"}) || e[0].Label != "Status" || len(e[0].Values) != 4 || e[0].Total != 5 {
		t.Errorf("helpdesk: %+v", e)
	}
	i := slices.IndexFunc(of["shop"], func(e suggest.Entry) bool { return e.Field == "status" })
	if i < 0 || !slices.Contains(of["shop"][i].Values, "processing") {
		t.Errorf("shop: %+v", of["shop"])
	}
	code, out, errOut := invoke(t, r.env, "settings", "suggestions")
	if code != 0 || !strings.Contains(out, "helpdesk: your AI works better if it sees Status (status). It says nothing about a person.\n  It would get: ") ||
		!strings.Contains(out, "(5 in all)") {
		t.Errorf("%d %s%s", code, out, errOut)
	}
}

// tableRig is a system with two lists: a table with Romanian column names and one whose columns
// are c1 to c9. log is what reading them wrote.
func tableRig(t *testing.T) (o *nodeOps, env map[string]string, refresh func(), log *bytes.Buffer) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var rows []map[string]any
		for i := range 500 {
			row := map[string]any{"id": fmt.Sprint(i), "name": fmt.Sprintf("Item %d", i)}
			if r.URL.Path == "/reparatii" {
				row["stare_cont"] = []string{"În lucru zqa", "Suspendat zqb", "Gata zqc"}[i%3]
				row["owner"] = []string{"zqada", "zqben", "zqcora"}[i%3]
				row["closedBy"] = []string{"zqada", "zqben"}[i%2]
				row["tara"] = "Utopia"
				row["cod"] = fmt.Sprintf("zq%d", i)
			} else {
				row["c1"], row["c2"], row["c3"] = fmt.Sprintf("x%d", i), "same", []string{"zqnord", "zqsud"}[i%2]
				row["c4"], row["c5"] = []string{"Ada Example", "Ben Sample", "Cora Test"}[i%3], i%4
				row["c6"], row["c7"] = fmt.Sprintf("%s@example.org", []string{"ada", "ben"}[i%2]), fmt.Sprintf("2026-03-0%d", i%5+1)
				row["c8"], row["c9"] = i%2 == 0, nil
			}
			rows = append(rows, row)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(rows)
	}))
	t.Cleanup(srv.Close)
	env = standaloneEnv(t)
	getenv := func(name string) string { return env[name] }
	directory := stateDir("", getenv)
	for _, name := range []string{"reparatii", "coloane"} {
		if code, out, errOut := invoke(t, env, "connection", "add", "http", "--name", name, "--set", "base_url="+srv.URL); code != 0 {
			t.Fatalf("add: %s%s", out, errOut)
		}
	}
	store, err := local.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	data, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range data.Connections {
		data.Connections[i].Index = &local.IndexSettings{Spec: &contract.Index{Kinds: []contract.IndexKind{{Kind: "other", Label: "Rows", Action: "request",
			Input: map[string]string{"method": "'GET'", "path": "'/" + c.Name + "'"}, Rows: "out.json", Fields: map[string]string{"id": "row.id", "title": "row.name"}}}}}
	}
	if err := store.Save(data); err != nil {
		t.Fatal(err)
	}
	log = &bytes.Buffer{}
	logger := slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	o = &nodeOps{directory: directory, explicitDir: true, getenv: getenv, log: logger}
	return o, env, func() {
		t.Helper()
		r, err := newRefresher(directory, o.locksFile, getenv, logger)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Refresh(t.Context(), ""); err != nil {
			t.Fatal(err)
		}
	}, log
}

func TestOffersInAnyLanguage(t *testing.T) {
	o, env, refresh, log := tableRig(t)
	if got, err := o.Suggestions(t.Context(), ""); err != nil || len(got) != 0 {
		t.Fatalf("before the first listing: %+v %v", got, err)
	}
	refresh()
	got, err := o.Suggestions(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	offered := map[string][]string{}
	for _, e := range got {
		offered[e.Connection] = append(offered[e.Connection], e.Field)
		if !e.Check || len(e.Values) == 0 || e.Total != len(e.Values) {
			t.Errorf("%+v", e)
		}
	}
	if fmt.Sprint(offered) != "map[coloane:[c3] reparatii:[stare_cont]]" {
		t.Errorf("offered: %v", offered)
	}

	answers := mcpCalls(t, env, `"method":"tools/list"`,
		`"method":"tools/call","params":{"name":"ask_to_see","arguments":{"connection":"reparatii","field":"stare_cont","why":"to count them"}}`,
		`"method":"tools/call","params":{"name":"ask_to_see","arguments":{"connection":"coloane","field":"c3","why":"to count them"}}`,
		`"method":"tools/call","params":{"name":"read_reparatii__request","arguments":{"input":{"method":"GET","path":"/reparatii"}}}`,
		`"method":"tools/call","params":{"name":"read_coloane__request","arguments":{"input":{"method":"GET","path":"/coloane"}}}`)
	for _, id := range []float64{5, 6} {
		if text := callText(t, answers[id]); !strings.Contains(text, "[value ") {
			t.Errorf("the reading action gave no stand-ins: %.300s", text)
		}
	}
	said, _ := json.Marshal(answers)
	secret := func(where string, text []byte) {
		for _, value := range []string{"zqa", "zqb", "zqc", "zqnord", "zqsud"} {
			if bytes.Contains(text, []byte(value)) {
				t.Errorf("%s has the value %s", where, value)
			}
		}
	}
	secret("an answer to the AI", said)
	secret("the log", log.Bytes())
	if err := filepath.WalkDir(o.directory, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		secret(path, b)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	if err := o.AnswerSuggestion(t.Context(), client.SuggestionAnswer{Connection: "reparatii", Field: "stare_cont", Answer: "no"}); err != nil {
		t.Fatal(err)
	}
	if got, err := o.Suggestions(t.Context(), "reparatii"); err != nil || len(got) != 0 {
		t.Errorf("after No thanks: %+v %v", got, err)
	}

	if err := o.AnswerSuggestion(t.Context(), client.SuggestionAnswer{Connection: "coloane", Field: "c3", Answer: "show"}); err != nil {
		t.Fatal(err)
	}
	if got, err := o.Suggestions(t.Context(), "coloane"); err != nil || len(got) != 0 {
		t.Errorf("after Show: %+v %v", got, err)
	}
	if _, data, err := o.open(); err != nil || data.Settings.Masking == nil || !slices.ContainsFunc(data.Settings.Masking.Exceptions, func(e local.Exception) bool {
		return e.Field == "c3" && e.Rule == masking.Real
	}) {
		t.Errorf("Show left no exception: %v", err)
	}

	o.locksFile = filepath.Join(t.TempDir(), "locks.json")
	if err := os.WriteFile(o.locksFile, []byte(`{"no_reveal":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := o.Suggestions(t.Context(), ""); err != nil || slices.ContainsFunc(got, func(e suggest.Entry) bool { return len(e.Values) > 0 || e.Check }) {
		t.Errorf("under the lock: %+v %v", got, err)
	}
}
