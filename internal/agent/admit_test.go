// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/locks"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/setupkey"
)

// enrolledAt makes a's identity enrolled with the control plane at url, and renews its
// certificate key, so that the admission key differs from the current one.
func enrolledAt(t *testing.T, a *Agent, url string) {
	t.Helper()
	renewed, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(renewed)
	if err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	a.state.URL = url
	a.state.Current.Chain = [][]byte{{1}}
	a.state.Current.Key, a.state.Current.CSR = der, nil
	a.mu.Unlock()
}

// admitNode runs Admit(text) on a, enrolled at https://cp.example, and returns the AdmitNode it
// sent, and a function that answers it and returns what Admit returned.
func admitNode(t *testing.T, a *Agent, out chan *agentv2.AgentMessage, text string) (*agentv2.AdmitNode, func(*agentv2.AdmitResult) error) {
	t.Helper()
	enrolledAt(t, a, "https://cp.example")
	done := make(chan error, 1)
	go func() { done <- a.Admit([]byte(text)) }()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case m := <-out:
			if n := m.GetAdmitNode(); n != nil {
				return n, func(r *agentv2.AdmitResult) error {
					if r.KeyId == "" {
						r.KeyId = n.KeyId
					}
					if err := a.handle(&agentv2.ControlMessage{Kind: &agentv2.ControlMessage_AdmitResult{AdmitResult: r}}); err != nil {
						t.Fatal(err)
					}
					select {
					case err := <-done:
						return err
					case <-time.After(5 * time.Second):
						t.Fatal("Admit did not return after the answer")
						return nil
					}
				}
			}
		case err := <-done:
			t.Fatalf("Admit returned before sending AdmitNode: %v", err)
		case <-deadline:
			t.Fatal("sent no AdmitNode")
		}
	}
}

// sentAdmitNode empties out and returns the AdmitNode it held, if any.
func sentAdmitNode(out chan *agentv2.AgentMessage) (sent *agentv2.AdmitNode) {
	for {
		select {
		case m := <-out:
			if n := m.GetAdmitNode(); n != nil {
				sent = n
			}
		default:
			return sent
		}
	}
}

func TestAdmitSignsTheEnrolmentProofWithTheAdmissionKey(t *testing.T) {
	a, out := keyHolder(t, "agt_1", Config{})
	text := consoleSetupKeyText(t, "sk_9", "https://CP.example/")
	key, err := setupkey.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	m, answer := admitNode(t, a, out, text)
	if m.GetKeyId() != "sk_9" || m.GetName() != a.state.Name {
		t.Fatalf("key id %q, name %q", m.GetKeyId(), m.GetName())
	}
	csr, err := x509.ParseCertificateRequest(m.GetCsr())
	if err != nil || csr.CheckSignature() != nil {
		t.Fatalf("the signing request is not well formed: %v", err)
	}
	signer, err := a.state.AdmissionSigner()
	if err != nil {
		t.Fatal(err)
	}
	if !signer.Public().(*ecdsa.PublicKey).Equal(csr.PublicKey) {
		t.Fatal("the signing request is not made with the admission key")
	}
	current, _ := x509.ParsePKCS8PrivateKey(a.state.Current.Key)
	if current.(*ecdsa.PrivateKey).Public().(*ecdsa.PublicKey).Equal(csr.PublicKey) {
		t.Fatal("the signing request is made with the current certificate key")
	}
	enc, _ := a.state.EncryptionPublicKey()
	if !setupkey.VerifyProof(key.PublicKey(), key.ID, m.GetCsr(), enc, m.GetName(), m.GetKeyProof()) {
		t.Fatal("the proof does not verify with the setup key's public key")
	}
	if bytes.Contains(m.GetCsr(), []byte(text)) || bytes.Contains(m.GetKeyProof(), []byte(text)) {
		t.Fatal("the setup key's text left the node")
	}
	if err := answer(&agentv2.AdmitResult{}); err != nil {
		t.Fatalf("an admission the control plane accepted failed: %v", err)
	}
}

func TestAdmitRefuses(t *testing.T) {
	text := consoleSetupKeyText(t, "sk_1", "https://cp.example")

	t.Run("an error from the control plane", func(t *testing.T) {
		a, out := keyHolder(t, "agt_1", Config{})
		_, answer := admitNode(t, a, out, text)
		if err := answer(&agentv2.AdmitResult{Error: "this setup key was used already"}); err == nil || err.Error() != "this setup key was used already" {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("a second admission while one waits", func(t *testing.T) {
		a, out := keyHolder(t, "agt_1", Config{})
		_, answer := admitNode(t, a, out, text)
		if err := a.Admit([]byte(text)); err == nil || err.Error() != "another admission is in progress" {
			t.Fatalf("got %v", err)
		}
		if err := answer(&agentv2.AdmitResult{}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("an answer for another setup key", func(t *testing.T) {
		a, out := keyHolder(t, "agt_1", Config{})
		_, answer := admitNode(t, a, out, text)
		a.onAdmitResult(&agentv2.AdmitResult{KeyId: "sk_other", Error: "a late answer"})
		if err := answer(&agentv2.AdmitResult{}); err != nil {
			t.Fatalf("Admit took the answer for another key: %v", err)
		}
	})
	t.Run("no answer", func(t *testing.T) {
		old := admitTimeout
		admitTimeout = 50 * time.Millisecond
		t.Cleanup(func() { admitTimeout = old })
		a, out := keyHolder(t, "agt_1", Config{})
		enrolledAt(t, a, "https://cp.example")
		err := a.Admit([]byte(text))
		if err == nil || !strings.HasPrefix(err.Error(), "InCentru Cloud did not answer") {
			t.Fatalf("got %v", err)
		}
		if sentAdmitNode(out) == nil || a.admitWait != nil {
			t.Fatal("sent no AdmitNode, or still waiting after the timeout")
		}
		a.onAdmitResult(&agentv2.AdmitResult{}) // a late answer finds nobody waiting
	})

	cases := map[string]struct {
		prepare func(a *Agent)
		cfg     Config
		key     string
		want    string
	}{
		"not enrolled": {
			prepare: func(a *Agent) { a.state.Current.Chain = nil },
			want:    "this node is not enrolled with InCentru Cloud",
		},
		"no admission key": {
			prepare: func(a *Agent) { a.state.AdmissionKey = nil },
			want:    "this node enrolled before nodes kept their admission key: enrol it again",
		},
		"another control plane": {
			key:  consoleSetupKeyText(t, "sk_1", "https://cp.example:8443"),
			want: "this key is for another InCentru Cloud installation",
		},
		"not connected": {
			prepare: func(a *Agent) { a.out = nil },
			want:    "not connected to InCentru Cloud; try again once it is",
		},
		"the org key is locked out": {
			cfg:  Config{Locks: locks.Locks{OrgKey: locks.OrgKeyNever}},
			want: "this node's owner locked the org key out (org_key: never)",
		},
		"not a setup key": {
			key:  "AAAA-BBBB",
			want: setupkey.ErrNotSetupKey.Error(),
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			a, out := newAgent(t, "agt_1", c.cfg)
			enrolledAt(t, a, "https://cp.example")
			if c.prepare != nil {
				c.prepare(a)
			}
			k := c.key
			if k == "" {
				k = text
			}
			if err := a.Admit([]byte(k)); err == nil || err.Error() != c.want {
				t.Fatalf("got %v, want %q", err, c.want)
			}
			if sentAdmitNode(out) != nil {
				t.Fatal("sent an AdmitNode")
			}
			if a.admitWait != nil {
				t.Fatal("left an admission waiting")
			}
		})
	}
}
