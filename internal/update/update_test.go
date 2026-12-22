// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package update

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/locks"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

type release struct {
	keys     map[string]ed25519.PublicKey
	priv     ed25519.PrivateKey
	binary   []byte
	manifest []byte
	sig      []byte
}

func newRelease(t *testing.T, v string) *release {
	t.Helper()
	pub, priv, _ := ed25519.GenerateKey(nil)
	bin := []byte("#!/bin/sh\necho incentru " + v + " linux/amd64\n")
	sum := sha256.Sum256(bin)
	m, _ := json.Marshal(Manifest{Schema: Schema, Version: v, Files: []File{{OS: "linux", Arch: "amd64",
		Name: "incentru_linux_amd64", SHA256: hex.EncodeToString(sum[:]), Size: int64(len(bin))}}})
	sig, err := Sign(priv, m)
	if err != nil {
		t.Fatal(err)
	}
	return &release{keys: map[string]ed25519.PublicKey{KeyID(pub): pub}, priv: priv, binary: bin, manifest: m, sig: sig}
}

func (r *release) offer(v string) *agentv2.UpdateOffer {
	return &agentv2.UpdateOffer{Version: v, Manifest: r.manifest, Signature: r.sig}
}

func (r *release) fetch(n *int) Fetch {
	return func(context.Context, *agentv2.FetchReleaseRequest) (io.ReadCloser, error) {
		*n++
		return io.NopCloser(bytes.NewReader(r.binary)), nil
	}
}

func TestVerify(t *testing.T) {
	r := newRelease(t, "0.0.0-main.5")
	if m, err := Verify(r.manifest, r.sig, r.keys); err != nil || m.Version != "0.0.0-main.5" {
		t.Fatalf("Verify = %v, %v", m, err)
	}
	other := newRelease(t, "0.0.0-main.5")
	if _, err := Verify(r.manifest, r.sig, other.keys); err == nil {
		t.Error("an unknown key was accepted")
	}
	tampered := bytes.Replace(r.manifest, []byte("main.5"), []byte("main.6"), 1)
	if _, err := Verify(tampered, r.sig, r.keys); err == nil {
		t.Error("a changed manifest was accepted")
	}
	forged, _ := Sign(other.priv, r.manifest)
	var s Signature
	_ = json.Unmarshal(forged, &s)
	for id := range r.keys {
		s.KeyID = id // claims the trusted key's id
	}
	forged, _ = json.Marshal(s)
	if _, err := Verify(r.manifest, forged, r.keys); err == nil {
		t.Error("a signature by another key was accepted")
	}
}

func manifestJSON(t *testing.T, schema, name string) []byte {
	t.Helper()
	sum := sha256.Sum256([]byte(name))
	m, err := json.Marshal(Manifest{Schema: schema, Version: "1.2.3", Files: []File{{OS: "linux", Arch: "amd64",
		Name: name, SHA256: hex.EncodeToString(sum[:]), Size: 10}}})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestDesktopManifest(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	keys := map[string]ed25519.PublicKey{KeyID(pub): pub}

	dm := manifestJSON(t, DesktopSchema, "incentru-tray_linux_amd64")
	dsig, err := SignDesktop(priv, dm)
	if err != nil {
		t.Fatal(err)
	}
	if m, err := VerifyDesktop(dm, dsig, keys); err != nil || m.Version != "1.2.3" || len(m.Files) != 1 {
		t.Fatalf("VerifyDesktop = %v, %v", m, err)
	}
	if _, err := Verify(dm, dsig, keys); err == nil {
		t.Error("a desktop manifest passed Verify")
	}

	mm := manifestJSON(t, Schema, "incentru_linux_amd64")
	msig, err := Sign(priv, mm)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Verify(mm, msig, keys); err != nil {
		t.Fatalf("Verify = %v", err)
	}
	if _, err := VerifyDesktop(mm, msig, keys); err == nil {
		t.Error("a main manifest passed VerifyDesktop")
	}

	// Changing the schema field to the other schema, and signing it with the other context.
	swapped := bytes.Replace(dm, []byte(DesktopSchema), []byte(Schema), 1)
	if _, err := Verify(swapped, dsig, keys); err == nil {
		t.Error("a desktop signature covered a manifest relabelled as main")
	}
	if s, _ := Sign(priv, swapped); true {
		if _, err := Verify(swapped, s, keys); err == nil {
			t.Error("a relabelled manifest with tray entries passed Verify")
		}
		if _, err := VerifyDesktop(swapped, s, keys); err == nil {
			t.Error("a main-signed relabelled manifest passed VerifyDesktop")
		}
	}
	swapped = bytes.Replace(mm, []byte(Schema), []byte(DesktopSchema), 1)
	if _, err := VerifyDesktop(swapped, msig, keys); err == nil {
		t.Error("a main signature covered a manifest relabelled as desktop")
	}
	if s, _ := SignDesktop(priv, swapped); true {
		if _, err := VerifyDesktop(swapped, s, keys); err == nil {
			t.Error("a relabelled manifest with main entries passed VerifyDesktop")
		}
	}
}

func TestManifestRefusesWrongEntryName(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	keys := map[string]ed25519.PublicKey{KeyID(pub): pub}

	m := manifestJSON(t, DesktopSchema, "incentru_linux_amd64")
	sig, _ := SignDesktop(priv, m)
	if _, err := VerifyDesktop(m, sig, keys); err == nil {
		t.Error("a desktop manifest accepted a main build name")
	}
	m = manifestJSON(t, Schema, "incentru-tray_linux_amd64")
	sig, _ = Sign(priv, m)
	if _, err := Verify(m, sig, keys); err == nil {
		t.Error("a main manifest accepted a tray build name")
	}
}

func TestNewer(t *testing.T) {
	order := []string{"0.0.0-dev", "0.0.0-main.5", "0.0.0-main.12", "0.1.0", "v0.1.1"}
	for i := 1; i < len(order); i++ {
		if !Newer(order[i], order[i-1]) || Newer(order[i-1], order[i]) {
			t.Errorf("%s is not newer than %s", order[i], order[i-1])
		}
	}
	if Newer("0.1.0", "0.1.0") || Newer("1.0.0", "dev") || Newer("junk", "0.0.0-dev") {
		t.Error("an equal or unparsable version counts as newer")
	}
}

func newUpdater(t *testing.T, r *release, l locks.Locks) *Updater {
	return &Updater{Store: Open(t.TempDir()), Keys: r.keys, Version: "0.0.0-dev", Locks: l,
		GOOS: "linux", GOARCH: "amd64",
		RunVersion: func(_ context.Context, path string) (string, error) {
			b, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(b, r.binary) {
				return "", err
			}
			return "incentru 0.0.0-main.7 linux/amd64\n", nil
		}}
}

func TestOfferStagesAndReports(t *testing.T) {
	r := newRelease(t, "0.0.0-main.7")
	u := newUpdater(t, r, locks.Locks{})
	var fetched int
	out := u.Offer(context.Background(), r.offer("0.0.0-main.7"), r.fetch(&fetched))
	if !out.Restart || out.Report.GetOutcome() != agentv2.UpdateReport_OUTCOME_DOWNLOADED || fetched != 1 {
		t.Fatalf("Offer = %+v, fetched %d", out, fetched)
	}
	st, _ := u.Store.Load()
	if st.Current != "0.0.0-main.7" || st.Confirmed {
		t.Fatalf("state = %+v", st)
	}
	if b, _ := os.ReadFile(u.Store.Binary("0.0.0-main.7")); !bytes.Equal(b, r.binary) {
		t.Fatal("the staged build differs")
	}
	if again := u.Offer(context.Background(), r.offer("0.0.0-main.7"), r.fetch(&fetched)); again.Restart || fetched != 1 {
		t.Error("a second offer was handled after staging")
	}

	// After the restart, the staged build reports APPLIED once and confirms itself.
	next := newUpdater(t, r, locks.Locks{})
	next.Store, next.Version = u.Store, "0.0.0-main.7"
	rep := next.Welcomed()
	if rep.GetOutcome() != agentv2.UpdateReport_OUTCOME_APPLIED {
		t.Fatalf("Welcomed = %v", rep)
	}
	next.Sent(rep)
	if next.Welcomed() != nil {
		t.Error("the report was sent twice")
	}
	if st, _ := next.Store.Load(); !st.Confirmed {
		t.Error("the running release was not confirmed")
	}
}

func TestOfferRefused(t *testing.T) {
	r := newRelease(t, "0.0.0-main.7")
	var fetched int
	u := newUpdater(t, r, locks.Locks{ApproveUpdates: true})
	out := u.Offer(context.Background(), r.offer("0.0.0-main.7"), r.fetch(&fetched))
	if out.Refused == nil || out.Refused.Lock != locks.ApproveUpdates || fetched != 0 {
		t.Fatalf("approve_updates: %+v, fetched %d", out, fetched)
	}
	if again := u.Offer(context.Background(), r.offer("0.0.0-main.7"), r.fetch(&fetched)); again.Refused != nil {
		t.Error("the refusal was reported twice")
	}
	u = newUpdater(t, r, locks.Locks{PinnedVersion: "0.0.0-main.6"})
	if out := u.Offer(context.Background(), r.offer("0.0.0-main.7"), r.fetch(&fetched)); out.Refused == nil || out.Refused.Lock != locks.PinnedVersion {
		t.Errorf("pinned_version: %+v", out)
	}

	u = newUpdater(t, r, locks.Locks{})
	u.Version = "0.0.0-main.7"
	if out := u.Offer(context.Background(), r.offer("0.0.0-main.7"), r.fetch(&fetched)); out.Report != nil || fetched != 0 {
		t.Error("an offer of the running version was taken")
	}
	u = newUpdater(t, r, locks.Locks{})
	if out := u.Offer(context.Background(), r.offer("0.0.0-main.8"), r.fetch(&fetched)); out.Report.GetOutcome() != agentv2.UpdateReport_OUTCOME_FAILED || fetched != 0 {
		t.Errorf("an offer naming another version than its manifest: %+v", out)
	}
	u = newUpdater(t, r, locks.Locks{})
	r.binary = append(r.binary, '#')
	if out := u.Offer(context.Background(), r.offer("0.0.0-main.7"), r.fetch(&fetched)); out.Report.GetOutcome() != agentv2.UpdateReport_OUTCOME_FAILED || out.Restart {
		t.Errorf("a build not matching its manifest: %+v", out)
	}
	if st, _ := u.Store.Load(); st.Current != "" {
		t.Error("a bad download was staged")
	}
}

func stage(t *testing.T, s *Store, r *release, v string, confirmed bool) {
	t.Helper()
	tmp, _ := s.TempFile()
	_, _ = tmp.Write(r.binary)
	tmp.Close()
	if err := s.Stage(tmp.Name(), v, "0.0.0-dev", r.manifest, r.sig, time.Now()); err != nil {
		t.Fatal(err)
	}
	if confirmed {
		_, _ = s.Update(func(st *State) bool { st.Confirmed = true; return true })
	}
}

func TestDecide(t *testing.T) {
	r := newRelease(t, "0.0.0-main.7")
	dir := t.TempDir()
	s := Open(dir)
	l := Launch{StateDir: dir, Self: "/usr/bin/incentru", Version: "0.0.0-dev", Enabled: true, GOOS: "linux", GOARCH: "amd64"}
	if p, _ := Decide(l); p != "" {
		t.Fatalf("nothing staged ran %q", p)
	}
	stage(t, s, r, "0.0.0-main.7", true)
	want := s.Binary("0.0.0-main.7")
	if p, _ := Decide(l); p != want {
		t.Fatalf("Decide = %q, want %q", p, want)
	}
	for name, c := range map[string]Launch{
		"disabled":      {Enabled: false},
		"newer base":    {Version: "0.1.0"},
		"pinned":        {Pin: "0.0.0-dev"},
		"staged itself": {Self: want},
	} {
		c.StateDir, c.GOOS, c.GOARCH = dir, "linux", "amd64"
		if c.Version == "" {
			c.Version = l.Version
		}
		if c.Self == "" {
			c.Self = l.Self
		}
		c.Enabled = c.Enabled || name != "disabled"
		if p, _ := Decide(c); p != "" {
			t.Errorf("%s: ran %q", name, p)
		}
	}
}

func TestChosenRunsOnlyAConfirmedReleaseAndChangesNothing(t *testing.T) {
	r := newRelease(t, "0.0.0-main.7")
	dir := t.TempDir()
	s := Open(dir)
	l := Launch{StateDir: dir, Self: "/usr/bin/incentru", Version: "0.0.0-dev", Enabled: true, GOOS: "linux", GOARCH: "amd64"}
	if p := Chosen(l); p != "" {
		t.Fatalf("nothing staged ran %q", p)
	}
	stateFile := filepath.Join(s.Dir, stateFile)
	stage(t, s, r, "0.0.0-main.7", false)
	before, _ := os.ReadFile(stateFile)
	if p := Chosen(l); p != "" {
		t.Fatalf("an unconfirmed release ran %q", p)
	}
	if after, _ := os.ReadFile(stateFile); string(after) != string(before) {
		t.Fatalf("the update state changed: %s", after)
	}
	_, _ = s.Update(func(st *State) bool { st.Confirmed = true; return true })
	before, _ = os.ReadFile(stateFile)
	want := s.Binary("0.0.0-main.7")
	if p := Chosen(l); p != want {
		t.Fatalf("Chosen = %q, want %q", p, want)
	}
	if after, _ := os.ReadFile(stateFile); string(after) != string(before) {
		t.Fatalf("the update state changed: %s", after)
	}
	for name, c := range map[string]Launch{
		"disabled":         {Enabled: false},
		"newer base":       {Version: "0.1.0"},
		"pinned elsewhere": {Pin: "0.0.0-dev"},
		"staged itself":    {Self: want},
	} {
		c.StateDir, c.GOOS, c.GOARCH = dir, "linux", "amd64"
		if c.Version == "" {
			c.Version = l.Version
		}
		if c.Self == "" {
			c.Self = l.Self
		}
		c.Enabled = c.Enabled || name != "disabled"
		if p := Chosen(c); p != "" {
			t.Errorf("%s: ran %q", name, p)
		}
	}
	if err := os.WriteFile(want, append(r.binary, '#'), 0o755); err != nil {
		t.Fatal(err)
	}
	if p := Chosen(l); p != "" {
		t.Fatalf("a damaged release ran %q", p)
	}
}

func TestDecideRollsBack(t *testing.T) {
	r := newRelease(t, "0.0.0-main.7")
	dir := t.TempDir()
	s := Open(dir)
	stage(t, s, r, "0.0.0-main.7", false)
	l := Launch{StateDir: dir, Self: "/usr/bin/incentru", Version: "0.0.0-dev", Enabled: true, GOOS: "linux", GOARCH: "amd64"}
	for i := 0; i < MaxAttempts; i++ {
		if p, _ := Decide(l); p == "" {
			t.Fatalf("start %d ran the base", i+1)
		}
	}
	if p, _ := Decide(l); p != "" {
		t.Fatalf("a release that never confirmed ran a fourth time")
	}
	st, _ := s.Load()
	if !slices.Contains(st.Bad, "0.0.0-main.7") || st.Report.Outcome != agentv2.UpdateReport_OUTCOME_ROLLED_BACK || st.Current != "" {
		t.Fatalf("state = %+v", st)
	}

	// A staged file that no longer matches its manifest is not run.
	r8 := newRelease(t, "0.0.0-main.8")
	stage(t, s, r8, "0.0.0-main.8", true)
	_ = os.WriteFile(s.Binary("0.0.0-main.8"), []byte("changed"), 0o755)
	if p, _ := Decide(l); p != "" {
		t.Fatal("a damaged build ran")
	}
}

func TestPrune(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	for _, v := range []string{"0.0.0-main.1", "0.0.0-main.2", "0.0.0-main.3"} {
		stage(t, s, newRelease(t, v), v, true)
	}
	if err := s.Prune(); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(s.Dir)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if !slices.Equal(names, []string{"0.0.0-main.2", "0.0.0-main.3", "state.json"}) {
		t.Errorf("left %v", names)
	}
}

func TestConfirmRunning(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	stage(t, s, newRelease(t, "0.0.0-main.7"), "0.0.0-main.7", false)
	if err := s.ConfirmRunning("0.0.0-main.6", time.Now()); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.Load(); st.Confirmed || st.Report.Outcome != agentv2.UpdateReport_OUTCOME_DOWNLOADED {
		t.Fatalf("another version changed the state: %+v", st)
	}
	if err := s.ConfirmRunning("0.0.0-main.7", time.Now()); err != nil {
		t.Fatal(err)
	}
	st, _ := s.Load()
	if !st.Confirmed || st.Attempts != 0 || st.Report.Outcome != agentv2.UpdateReport_OUTCOME_APPLIED || st.Report.Sent {
		t.Fatalf("state = %+v, report %+v", st, st.Report)
	}
}
