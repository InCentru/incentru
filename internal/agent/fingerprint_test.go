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

func TestHelloDeclaresFingerprint(t *testing.T) {
	a, _ := keyHolder(t, "agt_1", Config{})
	if !slices.Contains(a.hello().GetCapabilities(), "fingerprint") {
		t.Fatalf("capabilities %v", a.hello().GetCapabilities())
	}
	n, _ := newAgent(t, "agt_2", Config{Locks: locks.Locks{OrgKey: locks.OrgKeyNever}})
	if slices.Contains(n.hello().GetCapabilities(), "fingerprint") {
		t.Fatalf("org_key never declares fingerprint: %v", n.hello().GetCapabilities())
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
