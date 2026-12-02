// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/locks"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/secrets"
)

// fingerprintVectors returns the conformance org key as material and two bulk-row vectors in
// one scope.
func fingerprintVectors(t *testing.T) (material, scope string, values [][]byte, hashes []string) {
	t.Helper()
	raw, err := os.ReadFile("../fingerprint/testdata/fingerprints.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		OrgKey       string `json:"org_key"`
		Fingerprints []struct{ Purpose, Scope, Value, Fingerprint string }
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	org, err := hex.DecodeString(v.OrgKey)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range v.Fingerprints {
		if f.Purpose == "bulk-row" && f.Scope == "workflow:42" && len(values) < 2 {
			values, hashes = append(values, []byte(f.Value)), append(hashes, f.Fingerprint)
		}
	}
	if len(values) != 2 {
		t.Fatal("want two bulk-row vectors in workflow:42")
	}
	return base64.RawURLEncoding.EncodeToString(org), "workflow:42", values, hashes
}

func fingerprintTask(id, purpose, scope string, values [][]byte) *agentv2.Assign {
	return &agentv2.Assign{Attempt: 1, LeaseTtlMs: 30_000, Task: &agentv2.Task{
		TaskId: id, SlotClass: "default", Kind: &agentv2.Task_Fingerprint{Fingerprint: &agentv2.Fingerprint{
			Purpose: purpose, Scope: scope, Values: values}}}}
}

func TestFingerprintTask(t *testing.T) {
	material, scope, values, hashes := fingerprintVectors(t)

	a, _ := keyHolder(t, "agt_1", Config{})
	if err := a.setOrgKey(material); err != nil {
		t.Fatal(err)
	}
	a.onAssign(fingerprintTask("t_ok", "bulk-row", scope, values))
	var got struct {
		KeyID  string   `json:"key_id"`
		Hashes []string `json:"hashes"`
	}
	ok := result(t, a, "t_ok").GetSucceeded()
	if err := json.Unmarshal(ok.GetOutputJson(), &got); err != nil {
		t.Fatalf("output %s: %v", ok.GetOutputJson(), err)
	}
	if got.KeyID != secrets.KeyID(material) || !slices.Equal(got.Hashes, hashes) {
		t.Fatalf("output %s, want key %s and %v", ok.GetOutputJson(), secrets.KeyID(material), hashes)
	}

	a.onAssign(fingerprintTask("t_bad", "secret-purpose", scope, [][]byte{[]byte("hunter2-value")}))
	f := result(t, a, "t_bad").GetFailed()
	if f.GetError().GetCode() != agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT || strings.Contains(f.GetError().GetMessage(), "hunter2") {
		t.Fatalf("unknown purpose: %v", f)
	}

	none, _ := newAgent(t, "agt_2", Config{})
	none.onAssign(fingerprintTask("t_nokey", "bulk-row", scope, values))
	f = result(t, none, "t_nokey").GetFailed()
	if f.GetError().GetCode() != agentv2.ErrorCode_ERROR_CODE_PERMANENT || !f.GetNoSideEffects() ||
		!strings.Contains(f.GetError().GetMessage(), "does not hold the org key") {
		t.Fatalf("no key: %v", f)
	}

	never, _ := newAgent(t, "agt_3", Config{Locks: locks.Locks{OrgKey: locks.OrgKeyNever}})
	if err := never.setOrgKey(material); err != nil {
		t.Fatal(err)
	}
	never.onAssign(fingerprintTask("t_never", "bulk-row", scope, values))
	if f := result(t, never, "t_never").GetFailed(); f.GetError().GetCode() != agentv2.ErrorCode_ERROR_CODE_LOCAL_POLICY {
		t.Fatalf("org_key never: %v", f)
	}
}

// fingerprintOutput is the key id and hashes of a succeeded Fingerprint task.
func fingerprintOutput(t *testing.T, a *Agent, id string) (string, []string) {
	t.Helper()
	var got struct {
		KeyID  string   `json:"key_id"`
		Hashes []string `json:"hashes"`
	}
	ok := result(t, a, id).GetSucceeded()
	if err := json.Unmarshal(ok.GetOutputJson(), &got); err != nil {
		t.Fatalf("output %s: %v", ok.GetOutputJson(), err)
	}
	return got.KeyID, got.Hashes
}

// TestFingerprintUnderAnEarlierKey fingerprints under the key a task names, current or earlier,
// and hands back a task that names a key the node does not hold.
func TestFingerprintUnderAnEarlierKey(t *testing.T) {
	m1, scope, values, hashes := fingerprintVectors(t)
	m2 := secrets.NewOrgKey()

	a, _ := keyHolder(t, "agt_1", Config{})
	if err := a.setOrgKey(m1); err != nil {
		t.Fatal(err)
	}
	if err := a.setOrgKey(m2); err != nil {
		t.Fatal(err)
	}
	named := func(id, keyID string) *agentv2.Assign {
		as := fingerprintTask(id, "bulk-row", scope, values)
		as.Task.GetFingerprint().KeyId = keyID
		return as
	}

	a.onAssign(named("t_earlier", secrets.KeyID(m1)))
	if key, got := fingerprintOutput(t, a, "t_earlier"); key != secrets.KeyID(m1) || !slices.Equal(got, hashes) {
		t.Fatalf("earlier key: %s %v, want %s %v", key, got, secrets.KeyID(m1), hashes)
	}
	a.onAssign(named("t_current", secrets.KeyID(m2)))
	current, _ := fingerprintOutput(t, a, "t_current")
	a.onAssign(named("t_default", ""))
	if def, got := fingerprintOutput(t, a, "t_default"); current != secrets.KeyID(m2) || def != current || slices.Equal(got, hashes) {
		t.Fatalf("current key %s, no key named %s", current, def)
	}

	a.onAssign(named("t_unknown", secrets.KeyID(secrets.NewOrgKey())))
	if r := result(t, a, "t_unknown"); r.GetReleased().GetReason() != agentv2.ReleaseReason_RELEASE_REASON_ORG_KEY_UNAVAILABLE {
		t.Fatalf("unknown key: %v", r)
	}

	only, _ := keyHolder(t, "agt_2", Config{})
	only.mu.Lock()
	only.keys = nil
	only.mu.Unlock()
	only.onOrgKey(copyFor(t, only, m1, true))
	only.onAssign(named("t_only_earlier", secrets.KeyID(m1)))
	if key, got := fingerprintOutput(t, only, "t_only_earlier"); key != secrets.KeyID(m1) || !slices.Equal(got, hashes) {
		t.Fatalf("only an earlier key: %s %v", key, got)
	}
	only.onAssign(named("t_only_default", ""))
	if f := result(t, only, "t_only_default").GetFailed(); !strings.Contains(f.GetError().GetMessage(), "does not hold the org key") {
		t.Fatalf("only an earlier key, none named: %v", f)
	}
}

func TestHelloDeclaresFingerprint(t *testing.T) {
	a, _ := keyHolder(t, "agt_1", Config{})
	if c := a.hello().GetCapabilities(); !slices.Contains(c, "fingerprint") || !slices.Contains(c, "fingerprint-key-id") {
		t.Fatalf("capabilities %v", c)
	}
	n, _ := newAgent(t, "agt_2", Config{Locks: locks.Locks{OrgKey: locks.OrgKeyNever}})
	if c := n.hello().GetCapabilities(); slices.Contains(c, "fingerprint") || slices.Contains(c, "fingerprint-key-id") {
		t.Fatalf("org_key never declares fingerprint: %v", c)
	}
}

// TestSealedSearchTerm opens a term sealed to the node, normalises it and returns its one
// run-search hash; a term that does not open, or is blank, fails without quoting it.
func TestSealedSearchTerm(t *testing.T) {
	raw, err := os.ReadFile("../fingerprint/testdata/fingerprints.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		OrgKey      string                             `json:"org_key"`
		SealedTerms []struct{ Plaintext, Hash string } `json:"sealed_terms"`
	}
	if err := json.Unmarshal(raw, &v); err != nil || len(v.SealedTerms) == 0 {
		t.Fatalf("vectors: %v", err)
	}
	org, _ := hex.DecodeString(v.OrgKey)
	material := base64.RawURLEncoding.EncodeToString(org)

	a, _ := keyHolder(t, "agt_1", Config{})
	if err := a.setOrgKey(material); err != nil {
		t.Fatal(err)
	}
	private, err := a.state.EncryptionPrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	spki, err := x509.MarshalPKIXPublicKey(private.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	seal := func(text, info string) []byte {
		blob, err := secrets.Seal(spki, text, info)
		if err != nil {
			t.Fatal(err)
		}
		return []byte(blob)
	}
	task := func(id string, sealed []byte) *agentv2.Assign {
		as := fingerprintTask(id, "run-search", "runs", nil)
		as.Task.GetFingerprint().SealedTerm = sealed
		return as
	}

	a.onAssign(task("t_ok", seal(v.SealedTerms[0].Plaintext, secrets.RunSearchSealInfo)))
	var got struct {
		KeyID  string   `json:"key_id"`
		Hashes []string `json:"hashes"`
	}
	ok := result(t, a, "t_ok").GetSucceeded()
	if err := json.Unmarshal(ok.GetOutputJson(), &got); err != nil {
		t.Fatalf("output %s: %v", ok.GetOutputJson(), err)
	}
	if got.KeyID != secrets.KeyID(material) || !slices.Equal(got.Hashes, []string{v.SealedTerms[0].Hash}) {
		t.Fatalf("output %s, want hash %s", ok.GetOutputJson(), v.SealedTerms[0].Hash)
	}

	if err := a.setOrgKey(secrets.NewOrgKey()); err != nil {
		t.Fatal(err)
	}
	early := task("t_earlier", seal(v.SealedTerms[0].Plaintext, secrets.RunSearchSealInfo))
	early.Task.GetFingerprint().KeyId = secrets.KeyID(material)
	a.onAssign(early)
	if key, hashes := fingerprintOutput(t, a, "t_earlier"); key != secrets.KeyID(material) || !slices.Equal(hashes, []string{v.SealedTerms[0].Hash}) {
		t.Fatalf("under the earlier key: %s %v", key, hashes)
	}

	for id, sealed := range map[string][]byte{
		"t_secret_info": seal("hunter2-term", secrets.SealInfo),
		"t_blank":       seal(" \u3000\t ", secrets.RunSearchSealInfo),
		"t_long":        seal("hunter2-"+strings.Repeat("x", 300), secrets.RunSearchSealInfo),
		"t_garbage":     []byte("hunter2-term"),
	} {
		a.onAssign(task(id, sealed))
		f := result(t, a, id).GetFailed()
		if f.GetError().GetCode() != agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT || strings.Contains(f.GetError().GetMessage(), "hunter2") {
			t.Fatalf("%s: %v", id, f)
		}
	}

	if !slices.Contains(a.hello().GetCapabilities(), "fingerprint-sealed-term") {
		t.Fatalf("capabilities %v", a.hello().GetCapabilities())
	}
}
