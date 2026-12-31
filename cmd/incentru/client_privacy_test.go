// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/client"
)

func findField(fields []client.FieldClass, conn, field string) (client.FieldClass, bool) {
	for _, f := range fields {
		if f.Connection == conn && f.Field == field {
			return f, true
		}
	}
	return client.FieldClass{}, false
}

func TestClientPrivacyPerConnection(t *testing.T) {
	ops := testOps(t, nil)
	ops.base, ops.demoAddrs = t.Context(), [3]string{"127.0.0.1:0", "127.0.0.1:0", "127.0.0.1:0"}
	ctx := context.Background()
	if _, err := ops.StartDemo(ctx); err != nil {
		t.Fatal(err)
	}
	defer ops.demo.stop()
	if _, err := ops.SaveConnection(ctx, client.ConnectionEdit{New: true, Name: "support", Connector: "freshdesk",
		Set: map[string]any{"base_url": "https://helpdesk.example.org"}, Secrets: map[string]string{"api_key": "k"}}); err != nil {
		t.Fatal(err)
	}
	v, err := ops.Masking(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range v.Fields {
		if f.Rule == "" || len(f.Rules) == 0 || f.RuleBy == "" {
			t.Fatalf("no rule on %+v", f)
		}
	}
	if f, _ := findField(v.Fields, demoAPIName, "body"); f.Rule != "standin" || f.RuleBy != "level" {
		t.Fatalf("a help article's text on %s: %+v", demoAPIName, f)
	}
	names := []string{}
	var helpdesk client.PrivacyConnection
	for _, c := range v.Connections {
		names = append(names, c.Name)
		if c.Name == "support" {
			helpdesk = c
		}
	}
	if !slices.Equal(names, []string{demoDirectoryName, demoAPIName, demoDevicesName, demoChatName, demoFilesName, demoSuiteName, demoSiteName, "support"}) {
		t.Fatalf("connections %v", names)
	}
	if helpdesk.Connector != "freshdesk" || helpdesk.ConnectorName == "" || !strings.HasSuffix(helpdesk.Logo, "/logo.svg") ||
		!slices.ContainsFunc(helpdesk.Controls, func(c client.PrivacyControl) bool { return c.Key == "ticket_text" }) {
		t.Fatalf("helpdesk %+v", helpdesk)
	}

	// A choice for one connection changes that connection alone.
	edit := client.MaskingEdit{Level: v.Level, Plain: v.Plain, Classes: v.Classes,
		Exceptions: append(slices.Clone(v.Exceptions), client.Exception{Field: "subject", Rule: "never", Connection: "support"})}
	v, err = ops.SetMasking(ctx, edit)
	if err != nil {
		t.Fatal(err)
	}
	if f, _ := findField(v.Fields, "support", "subject"); f.Rule != "never" || f.RuleBy != "connection" {
		t.Fatalf("subject on helpdesk: %+v", f)
	}
	if f, ok := findField(v.Fields, demoAPIName, "subject"); ok && f.Rule == "never" {
		t.Fatalf("subject on %s: %+v", demoAPIName, f)
	}

	// The preview masks the example as coming from the chosen connection.
	edit.Exceptions = append(edit.Exceptions, client.Exception{Field: client.ExampleText, Rule: "real", Connection: "support"})
	textRule := func(p client.Preview) string {
		for _, c := range p.Texts {
			if c.Field == client.ExampleText {
				return c.InForce
			}
		}
		return ""
	}
	edit.Connection = "support"
	p, err := ops.MaskingPreview(ctx, edit)
	if err != nil || textRule(p) != "real" {
		t.Fatalf("preview for helpdesk: %s %v", textRule(p), err)
	}
	edit.Connection = demoAPIName
	if p, err = ops.MaskingPreview(ctx, edit); err != nil || textRule(p) == "real" {
		t.Fatalf("preview for %s: %s %v", demoAPIName, textRule(p), err)
	}
	edit.Connection = "nowhere"
	_, err = ops.MaskingPreview(ctx, edit)
	wantProblem(t, err, http.StatusBadRequest)
}

func TestMovingSettingsIntoEachSystemNeverLoosens(t *testing.T) {
	ops, ctx := testOps(t, nil), context.Background()
	personal := []client.FieldClass{{Field: "state", Class: "personal", Why: "the schema says so"}}
	for _, name := range []string{"hr", "crm"} {
		edit := client.ConnectionEdit{New: true, Name: name, Connector: "echo"}
		if name == "hr" {
			edit.Classes = &personal
		}
		if _, err := ops.SaveConnection(ctx, edit); err != nil {
			t.Fatal(err)
		}
	}
	before, err := ops.SetMasking(ctx, client.MaskingEdit{Level: "masked", Plain: []string{"site", "state"},
		Exceptions: []client.Exception{{Field: "note", Rule: "never"}, {Field: "site", Rule: "real"},
			{Field: "room", Rule: "never", Connection: "crm"}},
		Classes: []client.ClassChoice{{Field: "badge", Class: "identifier"}}})
	if err != nil {
		t.Fatal(err)
	}
	after, err := ops.MaskingEachSystem(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Plain) != 0 || slices.ContainsFunc(after.Exceptions, func(e client.Exception) bool { return e.Connection == "" }) ||
		slices.ContainsFunc(after.Classes, func(c client.ClassChoice) bool { return c.Connection == "" }) {
		t.Fatalf("settings for every system are left: %+v %+v %+v", after.Plain, after.Exceptions, after.Classes)
	}
	order := map[string]int{"never": 0, "standin": 1, "summary": 2, "record": 3, "real": 4}
	for _, b := range before.Fields {
		a, ok := findField(after.Fields, b.Connection, b.Field)
		if !ok {
			if b.Rule != "standin" && b.Rule != "never" {
				t.Errorf("%s on %s is gone, and was %s", b.Field, b.Connection, b.Rule)
			}
			continue
		}
		if a.Rule != b.Rule && order[a.Rule] > order[b.Rule] {
			t.Errorf("%s on %s went from %s to %s", b.Field, b.Connection, b.Rule, a.Rule)
		}
		if a.Rule != b.Rule {
			t.Errorf("%s on %s changed from %s to %s", b.Field, b.Connection, b.Rule, a.Rule)
		}
	}
	if f, _ := findField(after.Fields, "hr", "note"); f.Rule != "never" || f.RuleBy != "connection" {
		t.Fatalf("note on hr: %+v", f)
	}
	if f, _ := findField(after.Fields, "hr", "badge"); f.Class != "identifier" || f.Source != "you" {
		t.Fatalf("badge on hr: %+v", f)
	}
	if f, _ := findField(after.Fields, "hr", "state"); f.Class != "personal" {
		t.Fatalf("state on hr: %+v", f)
	}
	if f, _ := findField(after.Fields, "crm", "state"); f.Class != "organisational" || f.Rule != "real" {
		t.Fatalf("state on crm: %+v", f)
	}
}

func TestClientPresets(t *testing.T) {
	ops := testOps(t, nil)
	if _, err := ops.SetMasking(t.Context(), client.MaskingEdit{Level: "masked"}); err != nil {
		t.Fatal(err)
	}
	ops.base, ops.demoAddrs = t.Context(), [3]string{"127.0.0.1:0", "127.0.0.1:0", "127.0.0.1:0"}
	ctx := context.Background()
	if _, err := ops.StartDemo(ctx); err != nil {
		t.Fatal(err)
	}
	defer ops.demo.stop()
	v, err := ops.Masking(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if v.Preset != "hide-people" || len(v.Presets) != 4 || len(v.ClassInfo) != 5 {
		t.Fatalf("view: %q %d presets %d classes", v.Preset, len(v.Presets), len(v.ClassInfo))
	}

	// A sample of the demo directory's records, read as they are.
	sample, err := ops.Sample(ctx, demoDirectoryName)
	if err != nil || sample.Problem != "" || len(sample.Records) == 0 || !sample.People {
		t.Fatalf("sample: %v %q %d records %v", sample.People, sample.Problem, len(sample.Records), err)
	}
	var record map[string]any
	for _, r := range sample.Records {
		if _, ok := r["mail"]; ok {
			record = r
			break
		}
	}
	if record == nil {
		t.Fatalf("no record with an email among %d", len(sample.Records))
	}
	name := fmt.Sprint(record["cn"])

	// The preview masks that record with the unsaved settings for the directory.
	edit := client.MaskingEdit{Level: v.Level, Plain: v.Plain, Classes: v.Classes, Exceptions: v.Exceptions,
		ClassRules: v.ClassRules, Connection: demoDirectoryName, Record: record}
	p, err := ops.MaskingPreview(ctx, edit)
	if err != nil || strings.Contains(fmt.Sprint(p.Masked), name) {
		t.Fatalf("hide people: %v %v", p.Masked, err)
	}
	for _, c := range []string{"personal", "identifier", "text", "organisational"} {
		edit.ClassRules = append(edit.ClassRules, client.ClassRule{Class: c, Rule: "real", Connection: demoDirectoryName})
	}
	if p, err = ops.MaskingPreview(ctx, edit); err != nil || !strings.Contains(fmt.Sprint(p.Masked), name) {
		t.Fatalf("show everything: %v %v", p.Masked, err)
	}

	// Saved, the directory shows everything and the rest still hide people.
	if v, err = ops.SetMasking(ctx, edit); err != nil {
		t.Fatal(err)
	}
	for _, c := range v.Connections {
		if c.Name == demoSiteName || c.Name == demoDevicesName {
			continue // the website's checks read no people; each keeps the setting its integration asks for
		}
		want := "hide-people"
		if c.Name == demoDirectoryName {
			want = "show-everything"
		}
		if c.Preset != want || !c.Exact || c.Own != (c.Name == demoDirectoryName) {
			t.Errorf("%s: %s %v %v", c.Name, c.Preset, c.Exact, c.Own)
		}
	}
	edit.ClassRules = append(edit.ClassRules, client.ClassRule{Class: "credential", Rule: "real"})
	_, err = ops.SetMasking(ctx, edit)
	wantProblem(t, err, http.StatusBadRequest)
}
