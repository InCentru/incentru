// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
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

// testKits are the kit texts and derived kits of the recovery kit vectors.
func testKits(t *testing.T) ([]string, []*secrets.RecoveryKit) {
	t.Helper()
	raw, err := os.ReadFile("../secrets/testdata/recovery-kit.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Vectors []struct {
			SeedHex string `json:"seed_hex"`
			KitText string `json:"kit_text"`
		}
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	var texts []string
	var kits []*secrets.RecoveryKit
	for _, v := range f.Vectors {
		seed, _ := hex.DecodeString(v.SeedHex)
		k, err := secrets.DeriveRecoveryKit(seed)
		if err != nil {
			t.Fatal(err)
		}
		texts, kits = append(texts, v.KitText), append(kits, k)
	}
	return texts, kits
}

// recoveryCopy is the kit's copy of maker's org key, as the control plane forwards it.
func recoveryCopy(t *testing.T, maker *Agent, makerOut chan *agentv2.AgentMessage, kit *secrets.RecoveryKit) *agentv2.OrgKey {
	t.Helper()
	maker.onShareOrgKey(&agentv2.ShareOrgKey{AgentId: kit.ID(), EncryptionPublicKey: kit.EncryptionSPKI})
	w := wrapped(t, makerOut)
	return &agentv2.OrgKey{AgentId: w.GetAgentId(), KeyId: w.GetKeyId(), Wrapped: w.GetWrapped()}
}

func TestTheOrgKeyIsRestoredFromARecoveryKit(t *testing.T) {
	texts, kits := testKits(t)
	maker, makerOut := keyHolder(t, "agt_1", Config{})
	maker.onCreateOrgKey()
	made := wrapped(t, makerOut)
	copyForKit := recoveryCopy(t, maker, makerOut, kits[0])

	a, out := keyHolder(t, "agt_2", Config{})
	if !slices.Contains(a.hello().GetCapabilities(), "org-key-recovery") {
		t.Fatalf("does not declare org-key-recovery: %v", a.hello().GetCapabilities())
	}
	if _, err := a.RestoreOrgKey([]byte(texts[0])); err == nil || !strings.Contains(err.Error(), "no recovery copy received") {
		t.Fatalf("restored with no copy: %v", err)
	}
	a.onOrgKey(copyForKit)
	if a.orgKey() != nil || len(out) != 0 {
		t.Fatal("took the recovery copy without the kit")
	}
	if _, err := a.RestoreOrgKey([]byte(texts[1])); err == nil || !strings.Contains(err.Error(), "not your organisation's current kit") {
		t.Fatalf("another kit: %v", err)
	}
	keyID, err := a.RestoreOrgKey([]byte(strings.ToLower(texts[0])))
	if err != nil {
		t.Fatal(err)
	}
	own := wrapped(t, out)
	if a.orgKey() == nil || keyID != made.GetKeyId() || own.GetAgentId() != "agt_2" || own.GetKeyId() != made.GetKeyId() {
		t.Fatalf("restored %s, sent %s for %s; made %s", keyID, own.GetKeyId(), own.GetAgentId(), made.GetKeyId())
	}

	// A recovery copy while holding the key means the control plane lost this node's copy.
	a.onOrgKey(copyForKit)
	if again := wrapped(t, out); again.GetAgentId() != "agt_2" {
		t.Fatalf("sent %s", again.GetAgentId())
	}
}

func TestARecoveryKitIsRefusedUnderOrgKeyNever(t *testing.T) {
	texts, _ := testKits(t)
	a, _ := keyHolder(t, "agt_2", Config{Locks: locks.Locks{OrgKey: locks.OrgKeyNever}})
	if slices.Contains(a.hello().GetCapabilities(), "org-key-recovery") {
		t.Fatal("declares org-key-recovery under org_key: never")
	}
	if _, err := a.RestoreOrgKey([]byte(texts[0])); err == nil || !strings.Contains(err.Error(), "org_key: never") {
		t.Fatalf("restored under org_key: never: %v", err)
	}
}
