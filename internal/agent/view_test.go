// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"crypto/ecdh"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/locks"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
	"github.com/InCentru/incentru/internal/secrets"
)

type wireStatement struct {
	Statement  string
	Signatures []struct{ Signer, Signature string }
}

func (w wireStatement) proto() *agentv2.SignedStatement {
	st, _ := base64.StdEncoding.DecodeString(w.Statement)
	ss := &agentv2.SignedStatement{Statement: st}
	for _, sig := range w.Signatures {
		b, _ := base64.StdEncoding.DecodeString(sig.Signature)
		ss.Signatures = append(ss.Signatures, &agentv2.StatementSignature{Signer: sig.Signer, Signature: b})
	}
	return ss
}

// wireApproval is an approval as the vectors carry it: one signer and its signature.
type wireApproval struct{ Statement, Signer, Signature string }

func (w wireApproval) proto() *agentv2.SignedStatement {
	st, _ := base64.StdEncoding.DecodeString(w.Statement)
	sig, _ := base64.StdEncoding.DecodeString(w.Signature)
	return &agentv2.SignedStatement{Statement: st,
		Signatures: []*agentv2.StatementSignature{{Signer: w.Signer, Signature: sig}}}
}

type approvalCase struct {
	Name     string
	Chain    []wireStatement
	Approval wireApproval
}

type viewVectors struct {
	Holders []struct {
		Name, ID, User   string
		EncryptionScalar string `json:"encryption_scalar_hex"`
	}
	Valid   []approvalCase `json:"valid_approvals"`
	Invalid []approvalCase `json:"invalid_approvals"`
}

func loadViewVectors(t *testing.T) viewVectors {
	t.Helper()
	raw, err := os.ReadFile("../roster/testdata/member-trust.json")
	if err != nil {
		t.Fatal(err)
	}
	var v viewVectors
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func (v viewVectors) holder(t *testing.T, name string) (id string, key *ecdh.PrivateKey) {
	t.Helper()
	for _, h := range v.Holders {
		if h.Name == name {
			b, _ := hex.DecodeString(h.EncryptionScalar)
			k, err := ecdh.P256().NewPrivateKey(b)
			if err != nil {
				t.Fatal(err)
			}
			return h.ID, k
		}
	}
	t.Fatalf("no holder %s", name)
	return "", nil
}

// viewNode is a node holding the org key with the case's chain received and, when pin, pinned.
func viewNode(t *testing.T, c approvalCase, pin bool, cfg Config) *Agent {
	t.Helper()
	a, _ := keyHolder(t, "agt_1", cfg)
	if err := a.setOrgKey("test-org-key-material"); err != nil {
		t.Fatal(err)
	}
	a.state.OrgID = "7"
	m := &agentv2.AdminKeys{}
	for _, s := range c.Chain {
		m.Versions = append(m.Versions, s.proto())
	}
	a.onAdminKeys(m)
	if pin {
		if _, err := a.Trust(fp(m.Versions[0].Statement)); err != nil {
			t.Fatal(err)
		}
	}
	return a
}

func viewTask(id string, v *agentv2.View) *agentv2.Assign {
	return &agentv2.Assign{Attempt: 1, LeaseTtlMs: 60000,
		Task: &agentv2.Task{TaskId: id, Kind: &agentv2.Task_View{View: v}}}
}

func viewOutput(t *testing.T, a *Agent, id string) map[string]string {
	t.Helper()
	ok := result(t, a, id).GetSucceeded()
	var got struct {
		Device string
		Sealed map[string]string
	}
	if err := json.Unmarshal(ok.GetOutputJson(), &got); err != nil {
		t.Fatalf("output %s: %v", ok.GetOutputJson(), err)
	}
	return got.Sealed
}

func TestViewSealsForTheApprovedDevice(t *testing.T) {
	v := loadViewVectors(t)
	c := v.Valid[0] // A approves member C
	a := viewNode(t, c, true, Config{})
	k := a.runDataKey()
	device, priv := v.holder(t, "C")
	plain := map[string]string{"a": `{"name":"Ada Example"}`, "err": "the row for Ada Example was refused"}

	a.onAssign(viewTask("t_ok", &agentv2.View{User: "3", Device: device, Approval: c.Approval.proto(),
		Sealed: map[string]*agentv2.SealedData{"a": sealed(t, k, plain["a"]), "err": sealed(t, k, plain["err"])}}))
	got := viewOutput(t, a, "t_ok")
	for id, want := range plain {
		s, err := secrets.Unseal(priv, got[id], secrets.ViewInfo(device, id))
		if err != nil || s != want {
			t.Fatalf("%s: %q, %v", id, s, err)
		}
	}
	if _, err := secrets.Unseal(priv, got["a"], secrets.ViewInfo(device, "err")); err == nil {
		t.Fatal("a blob unsealed under another id's info")
	}

	// An administrator's own device needs no approval.
	admin, adminKey := v.holder(t, "A")
	a.onAssign(viewTask("t_admin", &agentv2.View{User: "1", Device: admin,
		Sealed: map[string]*agentv2.SealedData{"a": sealed(t, k, plain["a"])}}))
	if s, err := secrets.Unseal(adminKey, viewOutput(t, a, "t_admin")["a"], secrets.ViewInfo(admin, "a")); err != nil || s != plain["a"] {
		t.Fatalf("administrator device: %q, %v", s, err)
	}
}

func TestViewRefusals(t *testing.T) {
	v := loadViewVectors(t)
	c := v.Valid[0]
	device, _ := v.holder(t, "C")
	var removed approvalCase
	for _, x := range v.Invalid {
		if x.Name == "removed administrator" {
			removed = x
		}
	}
	other, err := rundata.NewKey("another-org-key-material")
	if err != nil {
		t.Fatal(err)
	}
	permanent := agentv2.ErrorCode_ERROR_CODE_PERMANENT
	type want struct {
		code   agentv2.ErrorCode
		reason agentv2.ReleaseReason
	}
	cases := []struct {
		name string
		node func() *Agent
		view func(k *rundata.Key) *agentv2.View
		want want
	}{
		{"another user", func() *Agent { return viewNode(t, c, true, Config{}) },
			func(k *rundata.Key) *agentv2.View {
				return &agentv2.View{User: "2", Device: device, Approval: c.Approval.proto(), Sealed: blobs(t, k, 1)}
			}, want{code: permanent}},
		{"no approval for a member device", func() *Agent { return viewNode(t, c, true, Config{}) },
			func(k *rundata.Key) *agentv2.View {
				return &agentv2.View{User: "3", Device: device, Sealed: blobs(t, k, 1)}
			}, want{code: permanent}},
		{"unpinned node", func() *Agent { return viewNode(t, c, false, Config{}) },
			func(k *rundata.Key) *agentv2.View {
				return &agentv2.View{User: "3", Device: device, Approval: c.Approval.proto(), Sealed: blobs(t, k, 1)}
			}, want{code: permanent}},
		{"removed administrator", func() *Agent { return viewNode(t, removed, true, Config{}) },
			func(k *rundata.Key) *agentv2.View {
				return &agentv2.View{User: "3", Device: device, Approval: removed.Approval.proto(), Sealed: blobs(t, k, 1)}
			}, want{code: permanent}},
		{"blob under another key", func() *Agent { return viewNode(t, c, true, Config{}) },
			func(*rundata.Key) *agentv2.View {
				return &agentv2.View{User: "3", Device: device, Approval: c.Approval.proto(), Sealed: blobs(t, other, 1)}
			}, want{reason: agentv2.ReleaseReason_RELEASE_REASON_ORG_KEY_UNAVAILABLE}},
		{"no org key", func() *Agent { a, _ := newAgent(t, "agt_2", Config{}); return a },
			func(*rundata.Key) *agentv2.View {
				return &agentv2.View{User: "3", Device: device, Approval: c.Approval.proto(), Sealed: blobs(t, other, 1)}
			}, want{reason: agentv2.ReleaseReason_RELEASE_REASON_ORG_KEY_UNAVAILABLE}},
		{"org_key never", func() *Agent {
			return viewNode(t, c, true, Config{Locks: locks.Locks{OrgKey: locks.OrgKeyNever}})
		}, func(k *rundata.Key) *agentv2.View {
			return &agentv2.View{User: "3", Device: device, Approval: c.Approval.proto(), Sealed: blobs(t, k, 1)}
		}, want{code: agentv2.ErrorCode_ERROR_CODE_LOCAL_POLICY}},
		{"too many blobs", func() *Agent { return viewNode(t, c, true, Config{}) },
			func(k *rundata.Key) *agentv2.View {
				return &agentv2.View{User: "3", Device: device, Approval: c.Approval.proto(), Sealed: blobs(t, k, maxViewBlobs+1)}
			}, want{code: agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := tc.node()
			k := a.runDataKey()
			if k == nil {
				k = other
			}
			a.onAssign(viewTask("t", tc.view(k)))
			r := result(t, a, "t")
			if tc.want.reason != 0 {
				if got := r.GetReleased().GetReason(); got != tc.want.reason {
					t.Fatalf("got %v, want released %v", r, tc.want.reason)
				}
				return
			}
			f := r.GetFailed()
			if f.GetError().GetCode() != tc.want.code || !f.GetNoSideEffects() || strings.Contains(f.GetError().GetMessage(), "Ada") {
				t.Fatalf("got %v, want %v", r, tc.want.code)
			}
		})
	}
}

// blobs seals n values that name a person under k: b0, b1, ...
func blobs(t *testing.T, k *rundata.Key, n int) map[string]*agentv2.SealedData {
	t.Helper()
	out := make(map[string]*agentv2.SealedData, n)
	for i := range n {
		out[fmt.Sprintf("b%d", i)] = sealed(t, k, `"Ada Example"`)
	}
	return out
}

func TestHelloDeclaresView(t *testing.T) {
	a, _ := keyHolder(t, "agt_1", Config{})
	if c := a.hello().GetCapabilities(); !slices.Contains(c, "view") || !slices.Contains(c, "view-query") {
		t.Fatalf("capabilities %v", a.hello().GetCapabilities())
	}
	n, _ := newAgent(t, "agt_2", Config{Locks: locks.Locks{OrgKey: locks.OrgKeyNever}})
	if c := n.hello().GetCapabilities(); slices.Contains(c, "view") || slices.Contains(c, "view-query") {
		t.Fatalf("org_key never declares view: %v", n.hello().GetCapabilities())
	}
}
