// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package locks

import (
	"bufio"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

func list(keys ...string) *[]string { return &keys }

func TestParseIsStrict(t *testing.T) {
	l, err := Parse([]byte(`{"masking_floor":"Masked","egress":{"public_only":true,"allow":["API.example.org","*.example.org","10.20.0.0/16","192.0.2.1"]},
		"org_key":"never","connectors":["ldap","http","http"],"read_only":true,"no_secret_exposure":true,
		"approve_updates":true,"approve_changes":true,"pinned_version":"v1.4.2","run_data":"Sealed_Only"}`))
	if err != nil {
		t.Fatal(err)
	}
	if l.MaskingFloor != "masked" || l.OrgKey != OrgKeyNever || !slices.Equal(*l.Connectors, []string{"http", "ldap"}) ||
		l.Egress.Allow[0] != "api.example.org" || l.PinnedVersion != "1.4.2" || !l.SealedOnly() || !l.ApproveChanges {
		t.Errorf("parsed %+v", l)
	}
	for name, bad := range map[string]string{
		"unknown key":    `{"loosen":true}`,
		"nested unknown": `{"egress":{"everywhere":true}}`,
		"bad level":      `{"masking_floor":"loose"}`,
		"bad org key":    `{"org_key":"sometimes"}`,
		"bad run data":   `{"run_data":"encrypted"}`,
		"empty allow":    `{"egress":{"allow":[]}}`,
		"bad entry":      `{"egress":{"allow":["10.0.0.0/99"]}}`,
		"wildcard":       `{"egress":{"allow":["*"]}}`,
		"empty key":      `{"connectors":[""]}`,
		"two objects":    `{} {}`,
	} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestMergeKeepsTheStricter(t *testing.T) {
	for _, c := range []struct {
		name string
		a, b Locks
		want Locks
	}{
		{"floor", Locks{MaskingFloor: "real"}, Locks{MaskingFloor: "masked"}, Locks{MaskingFloor: "masked"}},
		{"floor kept", Locks{MaskingFloor: "layout"}, Locks{MaskingFloor: "real"}, Locks{MaskingFloor: "layout"}},
		{"floor added", Locks{}, Locks{MaskingFloor: "real"}, Locks{MaskingFloor: "real"}},
		{"org key", Locks{OrgKey: OrgKeyHold}, Locks{OrgKey: OrgKeyNever}, Locks{OrgKey: OrgKeyNever}},
		{"org key kept", Locks{OrgKey: OrgKeyHold}, Locks{}, Locks{OrgKey: OrgKeyHold}},
		{"run data", Locks{}, Locks{RunData: RunDataSealedOnly}, Locks{RunData: RunDataSealedOnly}},
		{"connectors", Locks{Connectors: list("http", "ldap")}, Locks{Connectors: list("ldap", "sql")}, Locks{Connectors: list("ldap")}},
		{"connectors nil", Locks{Connectors: list("http")}, Locks{}, Locks{Connectors: list("http")}},
		{"connectors empty", Locks{}, Locks{Connectors: list()}, Locks{Connectors: list()}},
		{"ors", Locks{ReadOnly: true, Egress: Egress{PublicOnly: true}}, Locks{NoSecretExposure: true, ApproveUpdates: true, ApproveChanges: true},
			Locks{ReadOnly: true, NoSecretExposure: true, ApproveUpdates: true, ApproveChanges: true, Egress: Egress{PublicOnly: true}}},
	} {
		for _, got := range []Locks{c.a.Merge(c.b), c.b.Merge(c.a)} {
			if got.Summary() != c.want.Summary() || (got.Connectors == nil) != (c.want.Connectors == nil) {
				t.Errorf("%s: %s, want %s", c.name, got.Summary(), c.want.Summary())
			}
		}
	}
}

func TestFromEnv(t *testing.T) {
	env := map[string]string{"INCENTRU_PUBLIC_EGRESS_ONLY": "true", "INCENTRU_ALLOW_SURFACE": "false",
		"INCENTRU_SHARE_ORG_KEY": "false", "INCENTRU_MASKING_FLOOR": "layout", "INCENTRU_APPROVE_CHANGES": "true"}
	l, err := FromEnv(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	if !l.Egress.PublicOnly || !l.NoSecretExposure || l.OrgKey != OrgKeyHold || l.MaskingFloor != "layout" || !l.ApproveChanges {
		t.Errorf("from env %+v", l)
	}
	if l, _ := FromEnv(func(string) string { return "" }); !l.Empty() {
		t.Errorf("no env locks %+v", l)
	}
	env["INCENTRU_MASKING_FLOOR"] = "bogus"
	if _, err := FromEnv(func(k string) string { return env[k] }); err == nil {
		t.Error("a bad floor was accepted")
	}
}

func TestSetupKeyLocks(t *testing.T) {
	if err := (Locks{ReadOnly: true, OrgKey: OrgKeyNever}).ForSetupKey(); err != nil {
		t.Error(err)
	}
	if (Locks{Egress: Egress{Allow: []string{"example.org"}}}).ForSetupKey() == nil {
		t.Error("allow accepted")
	}
	if (Locks{PinnedVersion: "1.0.0"}).ForSetupKey() == nil {
		t.Error("pin accepted")
	}
	dir := t.TempDir()
	if err := SaveAdded(dir, Locks{OrgKey: OrgKeyNever}); err != nil {
		t.Fatal(err)
	}
	if err := SaveAdded(dir, Locks{ReadOnly: true}); err != nil { // a later key never removes one
		t.Fatal(err)
	}
	l, err := LoadAdded(dir)
	if err != nil || l.OrgKey != OrgKeyNever || !l.ReadOnly {
		t.Errorf("added %+v, %v", l, err)
	}
}

func TestLoad(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "locks.json")
	if l, err := Load(missing, false); err != nil || !l.Empty() {
		t.Errorf("missing default: %+v, %v", l, err)
	}
	if _, err := Load(missing, true); err == nil {
		t.Error("a missing named file was accepted")
	}
}

func TestRecorder(t *testing.T) {
	dir := t.TempDir()
	r := NewRecorder(dir, nil)
	now := time.Unix(1_800_000_000, 0)
	r.now = func() time.Time { return now }
	var sent []*agentv2.LockRefused
	stream := false
	r.SetSend(func(m *agentv2.LockRefused) bool {
		if stream {
			sent = append(sent, m)
		}
		return stream
	})

	r.Record(Refusal{Lock: MaskingFloor, What: "level real"})
	r.Record(Refusal{Lock: MaskingFloor, What: "level real"}) // the same config again: dropped
	r.Record(Refusal{Lock: Connectors, What: "the connector sql", TaskID: "t1", Attempt: 1})
	r.Record(Refusal{Lock: Connectors, What: "the connector sql", TaskID: "t1", Attempt: 1})
	stream = true
	r.Flush()
	if len(sent) != 3 || sent[0].GetLock() != MaskingFloor || sent[1].GetTaskId() != "t1" ||
		sent[0].GetAtUnixMs() != uint64(now.UnixMilli()) {
		t.Fatalf("sent %v", sent)
	}
	now = now.Add(2 * time.Hour)
	r.Record(Refusal{Lock: MaskingFloor, What: "level real"}) // an hour on: recorded again
	if len(sent) != 4 {
		t.Fatalf("sent %d", len(sent))
	}

	f, err := os.Open(filepath.Join(dir, RefusalsFile))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	lines := 0
	for s := bufio.NewScanner(f); s.Scan(); {
		lines++
		if want := fmt.Sprintf(`{"seq":%d,`, lines); !strings.HasPrefix(s.Text(), want) {
			t.Errorf("line %d = %s", lines, s.Text())
		}
	}
	if lines != 4 {
		t.Errorf("%d lines recorded", lines)
	}
}

func TestFromNames(t *testing.T) {
	l, unknown := FromNames([]string{NameNoKeys, NameReadOnly, NameNoSecretExposure, NameApprovedUpdates, NameApproveChanges, NameSealedOnly, "bogus"})
	if !l.OrgKeyAtLeast(OrgKeyNever) || !l.ReadOnly || !l.NoSecretExposure || !l.ApproveUpdates || !l.ApproveChanges || !l.SealedOnly() {
		t.Fatalf("locks = %+v", l)
	}
	if len(unknown) != 1 || unknown[0] != "bogus" {
		t.Fatalf("unknown = %v", unknown)
	}
}

// Refusals can name what the control plane sent (a recipient's id), so neither their text nor
// the refusals remembered for the quiet window grow without bound.
func TestRecorderStaysBounded(t *testing.T) {
	r := NewRecorder("", slog.New(slog.DiscardHandler))
	for i := range 3 * maxSeen {
		r.Record(Refusal{Lock: OrgKey, What: fmt.Sprintf("sharing the org key with agent-%d", i)})
	}
	if len(r.seen) > maxSeen {
		t.Errorf("%d refusals remembered", len(r.seen))
	}
	r.Record(Refusal{Lock: OrgKey, What: strings.Repeat("é", maxWhat)})
	for f := range r.seen {
		if len(f.What) > maxWhat || !utf8.ValidString(f.What) {
			t.Fatalf("What kept as %d bytes", len(f.What))
		}
	}
}

func TestNoReveal(t *testing.T) {
	l, err := Parse([]byte(`{"no_reveal":true}`))
	if err != nil || !l.NoReveal {
		t.Fatalf("%+v %v", l, err)
	}
	if !l.Merge(Locks{}).NoReveal || !(Locks{}).Merge(l).NoReveal {
		t.Error("merge dropped no_reveal")
	}
	if !strings.Contains(l.Summary(), "no_reveal") {
		t.Errorf("summary %q", l.Summary())
	}
	if p := l.Proto(); p == nil || !p.NoReveal {
		t.Errorf("proto %+v", p)
	}
}

func TestTrialFile(t *testing.T) {
	dir := t.TempDir()
	if tr, err := LoadTrial(dir); tr != nil || err != nil {
		t.Fatalf("no trial: %v, %v", tr, err)
	}
	since := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	if err := SaveTrial(dir, Trial{Locks: Locks{ReadOnly: true}, Since: since}); err != nil {
		t.Fatal(err)
	}
	if err := SaveTrial(dir, Trial{Locks: Locks{NoReveal: true}}); err == nil {
		t.Fatal("an administrator's lock was tried")
	}
	tr, err := LoadTrial(dir)
	if err != nil || !tr.Locks.ReadOnly || !tr.Since.Equal(since) {
		t.Fatalf("LoadTrial = %+v, %v", tr, err)
	}
	if err := DropTrial(dir); err != nil {
		t.Fatal(err)
	}
	if tr, _ := LoadTrial(dir); tr != nil {
		t.Fatal("the trial is still there")
	}
}

func TestApproveChangesLock(t *testing.T) {
	l := Locks{ApproveChanges: true}
	if l.Empty() || l.Summary() != "approve_changes" || !l.Proto().GetApproveChanges() {
		t.Errorf("approve_changes: empty=%v summary=%q", l.Empty(), l.Summary())
	}
	if err := l.ForUser(); err != nil {
		t.Errorf("a user may turn approve_changes on: %v", err)
	}
}

func TestUserDefaultsHoldChangesUntilTheUserChooses(t *testing.T) {
	dir := t.TempDir()
	l, err := LoadUser(dir)
	if err != nil || !l.ApproveChanges {
		t.Fatalf("a new machine: %+v, %v; want approve_changes on", l, err)
	}
	if err := SaveUser(dir, Locks{}); err != nil {
		t.Fatal(err)
	}
	if l, err = LoadUser(dir); err != nil || l.ApproveChanges {
		t.Fatalf("after turning it off: %+v, %v; want it kept off", l, err)
	}
}
