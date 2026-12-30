// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/identity"
	"github.com/InCentru/incentru/internal/oversight"
	"github.com/InCentru/incentru/internal/roster"
	"github.com/InCentru/incentru/internal/sessions"
)

const collects = `{"v":1,"org":"o","org_name":"Example Org","number":1,"created_at":"2026-12-29T09:00:00Z","on":true,` +
	`"reason":"We check how AI tools are used with customer data.","keep_days":30,"covers":["g"],` +
	`"groups":[{"id":"g","name":"Support"}],"people":[{"id":"p","name":"Priya Nair","groups":["g"],"nodes":["n"]},{"id":"q","name":"Tom Ellis"}],` +
	`"look":[{"person":"q"}]}`

// setting puts a document in force in ops' state directory, which belongs to node n.
func setting(t *testing.T, ops *nodeOps, text string, at time.Time) {
	t.Helper()
	doc, err := contract.ParseOversight([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(roster.OversightContext + "\n" + text))
	r, s, err := ecdsa.Sign(rand.Reader, key, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	if _, err := oversight.Take(ops.directory, doc, oversight.Signed{Statement: []byte(text), Signature: sig, Key: pub}, at); err != nil {
		t.Fatal(err)
	}
}

func TestThePersonSeesWhatTheOrganisationCollects(t *testing.T) {
	ops, ctx := testOps(t, nil), context.Background()
	if v, err := ops.Oversight(ctx); err != nil || v.On {
		t.Fatalf("%+v, %v", v, err)
	}
	asNode(t, ops, "n")
	setting(t, ops, collects, time.Now().Add(-time.Hour))
	v, err := ops.Oversight(ctx)
	if err != nil || !v.On || v.Org != "Example Org" || v.KeepDays != 30 || len(v.Look) != 1 || v.Look[0] != "Tom Ellis" || !v.Shown.IsZero() || v.Since.IsZero() {
		t.Fatalf("%+v, %v", v, err)
	}
	if err := ops.OversightShown(ctx, "other terms"); err != nil {
		t.Fatal(err)
	}
	if v, _ := ops.Oversight(ctx); !v.Shown.IsZero() {
		t.Fatal("terms nobody saw count as shown")
	}
	if err := ops.OversightShown(ctx, v.Terms); err != nil {
		t.Fatal(err)
	}
	if v, _ := ops.Oversight(ctx); v.Shown.IsZero() {
		t.Fatal("the terms were shown")
	}
}

func TestACollectedSessionShowsWhatWasSentAndStaysUntilThen(t *testing.T) {
	ops, ctx := testOps(t, nil), context.Background()
	asNode(t, ops, "n")
	setting(t, ops, collects, time.Now().Add(-time.Hour))
	terms, err := ops.Oversight(ctx)
	if err != nil {
		t.Fatal(err)
	}
	before, collected := approval.NewID(), approval.NewID()
	w, env := recordFor(t, ops, before)
	step(t, w, sessions.Step{What: sessions.Read, System: "directory", Action: "search"})
	if w, err = sessions.New(ops.directory, env, collected, nil); err != nil {
		t.Fatal(err)
	}
	w.Begin(sessions.Start{Tool: "Example AI", Told: &sessions.Told{Person: "p", Terms: terms.Terms, At: time.Now()}})
	if err := w.Purpose("Look at Ada", "Look at [name 1]"); err != nil {
		t.Fatal(err)
	}
	step(t, w, sessions.Step{What: sessions.Read, System: "directory", Action: "search", About: []string{"[id 1]"}})

	org := func(id string) *client.SessionOrg {
		t.Helper()
		d, err := ops.Session(ctx, id)
		if err != nil || d.Org == nil {
			t.Fatalf("%+v, %v", d, err)
		}
		return d.Org
	}
	if o := org(before); o.State != client.OrgNot {
		t.Fatalf("%+v", o)
	}
	if o := org(collected); o.State != client.OrgWaits || o.Name != "Example Org" {
		t.Fatalf("%+v", o)
	}

	// Deleted before it was sent: only what tells names goes.
	done, err := ops.ClearSessions(ctx, "")
	if err != nil || done.Stay != 1 || done.Org != "Example Org" || sessions.Has(ops.directory, before) || !sessions.Has(ops.directory, collected) {
		t.Fatalf("%+v, %v", done, err)
	}
	d, err := ops.Session(ctx, collected)
	if err != nil || d.Purposes[0].Text != "Look at [name 1]" || len(d.Steps) != 1 {
		t.Fatalf("%+v, %v", d, err)
	}

	rec, err := sessions.Open(ops.directory, collected, env)
	if err != nil {
		t.Fatal(err)
	}
	sent := &sessions.Sent{Revision: 1, Acked: 1, Person: "p", OrgName: "Example Org", Setting: 1, At: time.Now(),
		Out: rec.Out(sessions.Known{System: func(string, string) bool { return false }})}
	if err := sessions.SaveSent(ops.directory, env, collected, sent); err != nil {
		t.Fatal(err)
	}
	o := org(collected)
	if o.State != client.OrgHas || o.Purposes[0].Text != "Look at [name 1]" || len(o.Steps) != 1 || !o.Steps[0].Untold ||
		o.Steps[0].System != "" || len(o.Steps[0].About) != 0 || o.Looks == nil {
		t.Fatalf("%+v", o)
	}
	// With the setting off, what the organisation has still shows.
	setting(t, ops, `{"v":1,"org":"o","org_name":"Example Org","number":2,"created_at":"2026-12-30T09:00:00Z","on":false}`, time.Now())
	if o := org(collected); o.State != client.OrgHas || o.Name != "Example Org" {
		t.Fatalf("%+v", o)
	}
	if done, err = ops.ClearSessions(ctx, collected); err != nil || done.Stay != 0 || sessions.Has(ops.directory, collected) {
		t.Fatalf("%+v, %v", done, err)
	}
}

func TestNothingIsCollectedWithTheOrganisationKeyLocked(t *testing.T) {
	ops := testOps(t, nil)
	asNode(t, ops, "n")
	setting(t, ops, collects, time.Now())
	lockFile := filepath.Join(t.TempDir(), "locks.json")
	if err := os.WriteFile(lockFile, []byte(`{"org_key":"never"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ops.getenv = func(name string) string { return map[string]string{"INCENTRU_LOCKS_FILE": lockFile}[name] }
	if v, err := ops.Oversight(context.Background()); err != nil || v.On {
		t.Fatalf("%+v, %v", v, err)
	}
}

// asNode makes ops' computer the enrolled node id of the organisation "o".
func asNode(t *testing.T, ops *nodeOps, id string) {
	t.Helper()
	st, err := identity.New("https://cloud.example.org", "laptop")
	if err != nil {
		t.Fatal(err)
	}
	st.AgentID, st.OrgID = id, "o"
	st.Current.Chain = [][]byte{{1}}
	store, err := identity.Open(ops.directory)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(st); err != nil {
		t.Fatal(err)
	}
}
