// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/locks"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/setupkey"
)

// admitTimeout is how long Admit waits for the control plane's AdmitResult.
var admitTimeout = 30 * time.Second

var errAdmitNotConnected = errors.New("not connected to InCentru Cloud; try again once it is")

// Admit admits this enrolled node to the org key with a setup key an administrator made for it in
// the console (text, as the node's operator gave it). The node signs the enrolment proof over a
// new signing request made with the key it enrolled with and over its encryption key, so key
// holders check it as they check an enrolment. The setup key's secret never leaves the node. Admit
// waits for the control plane's answer and allows one admission at a time.
func (a *Agent) Admit(text []byte) error {
	if a.refuseOrgKey(locks.OrgKeyNever, "an administrator's admission to the org key") {
		return errors.New("this node's owner locked the org key out (org_key: never)")
	}
	key, err := setupkey.Parse(string(text))
	if err != nil {
		return err
	}
	defer key.Wipe()

	result := make(chan *agentv2.AdmitResult, 1)
	a.mu.Lock()
	if a.admitWait != nil {
		a.mu.Unlock()
		return errors.New("another admission is in progress")
	}
	state, connected := a.state, a.out != nil
	a.admitWait, a.admitKeyID = result, key.ID
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		if a.admitWait == result {
			a.admitWait, a.admitKeyID = nil, ""
		}
		a.mu.Unlock()
	}()

	switch {
	case !state.Enrolled():
		return errors.New("this node is not enrolled with InCentru Cloud")
	case len(state.AdmissionKey) == 0:
		return errors.New("this node enrolled before nodes kept their admission key: enrol it again")
	case !sameHost(key.URL, state.URL):
		return errors.New("this key is for another InCentru Cloud installation")
	case !connected:
		return errAdmitNotConnected
	}

	signer, err := state.AdmissionSigner()
	if err != nil {
		return err
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader,
		&x509.CertificateRequest{Subject: pkix.Name{CommonName: state.AgentID}}, signer)
	if err != nil {
		return fmt.Errorf("signing request: %w", err)
	}
	enc, err := state.EncryptionPublicKey()
	if err != nil {
		return err
	}
	msg := &agentv2.AgentMessage{Kind: &agentv2.AgentMessage_AdmitNode{AdmitNode: &agentv2.AdmitNode{
		KeyId:    key.ID,
		Csr:      csr,
		Name:     state.Name,
		KeyProof: key.Proof(csr, enc, state.Name),
	}}}
	if !a.send(msg) {
		return errAdmitNotConnected
	}

	timer := time.NewTimer(admitTimeout)
	defer timer.Stop()
	select {
	case r := <-result:
		if r.GetError() != "" {
			a.log.Warn("InCentru Cloud refused the admission", "key_id", key.ID, "error", r.GetError())
			return errors.New(r.GetError())
		}
		a.log.Info("an administrator admitted this node to the org key", "key_id", key.ID)
		return nil
	case <-timer.C:
		return errors.New("InCentru Cloud did not answer: it may run a version that does not admit enrolled nodes")
	}
}

// onAdmitResult hands the control plane's answer to the Admit waiting for it, if any. An answer
// for another setup key (a late answer to an admission that timed out) is dropped.
func (a *Agent) onAdmitResult(r *agentv2.AdmitResult) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.admitWait == nil || r.GetKeyId() != a.admitKeyID {
		return
	}
	select {
	case a.admitWait <- r:
	default:
	}
}

// sameHost reports whether two URLs name the same host and port, ignoring case.
func sameHost(a, b string) bool {
	ua, errA := url.Parse(a)
	ub, errB := url.Parse(b)
	return errA == nil && errB == nil && ua.Host != "" && strings.EqualFold(ua.Host, ub.Host)
}
