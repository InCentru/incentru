// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package enroll exchanges a setup key for the agent's identity: one HTTPS request, repeated
// unchanged until it is answered, as the protocol's enrolment section describes.
package enroll

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"time"

	"google.golang.org/protobuf/encoding/protojson"

	"github.com/InCentru/incentru/internal/identity"
	"github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/setupkey"
)

const (
	path = "/agent/v2/enroll"
	// maxAnswer bounds what is read of an answer. An enrolment answer is a few kilobytes.
	maxAnswer = 1 << 20

	minBackoff = time.Second
	maxBackoff = time.Minute
)

// Refused means the control plane answered and will not enrol this agent: the setup key, the
// request or the agent's version was not accepted. Sending the request again cannot help.
type Refused struct {
	Status  int
	Message string
}

func (r *Refused) Error() string {
	what := "the request"
	switch r.Status {
	case http.StatusForbidden:
		what = "the setup key"
	case http.StatusUpgradeRequired:
		what = "this agent's version"
	}
	return fmt.Sprintf("the control plane did not accept %s: %s", what, r.Message)
}

// Options adjusts how Do runs. The zero value is what the agent uses.
type Options struct {
	// Client replaces the HTTP client built from the setup key.
	Client *http.Client
	// Now is the clock used to check the certificate's validity.
	Now func() time.Time
	// Wait pauses between attempts; it returns early with the context's error.
	Wait func(ctx context.Context, d time.Duration) error
	// Report is told why an attempt will be repeated.
	Report func(attempt int, problem error, retryIn time.Duration)
}

// Do enrols. The state must come from identity.New and must already be saved: the request it
// sends is the same every time, including across restarts. Do returns the enrolled state and the
// lock names the setup key adds. Its error is a *Refused when the control plane will not enrol the
// agent, or the context's error wrapped with the last problem seen.
func Do(ctx context.Context, key setupkey.Key, state identity.State, agent *agentv2.AgentInfo,
	opts Options) (identity.State, []string, error) {
	if state.Enrolled() {
		return state, nil, errors.New("already enrolled")
	}
	body, err := request(key, state, agent)
	if err != nil {
		return state, nil, err
	}
	client := opts.Client
	if client == nil {
		client = NewClient(key)
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	wait := opts.Wait
	if wait == nil {
		wait = sleep
	}

	backoff := minBackoff
	for attempt := 1; ; attempt++ {
		enrolment, problem := once(ctx, client, key.URL+path, body)
		if problem == nil {
			enrolled, err := state.AcceptEnrolment(enrolment, now())
			if err == nil {
				return enrolled, enrolment.Locks, nil
			}
			problem = fmt.Errorf("the answer was not accepted: %w", err)
		}
		var refused *Refused
		if errors.As(problem, &refused) {
			return state, nil, refused
		}
		if ctx.Err() != nil {
			return state, nil, fmt.Errorf("enrolment did not complete: %w (last problem: %v)",
				ctx.Err(), problem)
		}
		// Jittered, between half and one and a half times the backoff: agents that start
		// together do not retry together.
		pause := time.Duration(rand.Int64N(int64(backoff))) + backoff/2
		if opts.Report != nil {
			opts.Report(attempt, problem, pause)
		}
		if err := wait(ctx, pause); err != nil {
			return state, nil, fmt.Errorf("enrolment did not complete: %w (last problem: %v)",
				err, problem)
		}
		backoff = min(backoff*2, maxBackoff)
	}
}

// request builds the body. It is deterministic for a given key and state, so every attempt, in
// this process or a later one, sends the same bytes.
func request(key setupkey.Key, state identity.State, agent *agentv2.AgentInfo) ([]byte, error) {
	encryption, err := state.EncryptionPublicKey()
	if err != nil {
		return nil, err
	}
	if len(state.Current.CSR) == 0 {
		return nil, errors.New("the identity holds no signing request")
	}
	return protojson.Marshal(&agentv2.EnrollRequest{
		KeyId:               key.ID,
		KeyProof:            key.Proof(state.Current.CSR, encryption, state.Name),
		Csr:                 state.Current.CSR,
		Name:                state.Name,
		Agent:               agent,
		EncryptionPublicKey: encryption,
	})
}

// once sends the request one time. A *Refused is final; any other error means "send it again".
func once(ctx context.Context, client *http.Client, url string, body []byte) (identity.Enrolment, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return identity.Enrolment{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return identity.Enrolment{}, err
	}
	defer resp.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	if err != nil {
		return identity.Enrolment{}, fmt.Errorf("reading the answer: %w", err)
	}
	if len(answer) > maxAnswer {
		return identity.Enrolment{}, fmt.Errorf("HTTP %d with an oversized answer", resp.StatusCode)
	}
	lenient := protojson.UnmarshalOptions{DiscardUnknown: true}

	switch resp.StatusCode {
	case http.StatusOK:
		var parsed agentv2.EnrollResponse
		if err := lenient.Unmarshal(answer, &parsed); err != nil {
			return identity.Enrolment{}, fmt.Errorf("HTTP 200 with an answer that cannot be read: %w", err)
		}
		return identity.Enrolment{
			AgentID:        parsed.GetAgentId(),
			OrgID:          parsed.GetOrgId(),
			Chain:          parsed.GetCertificateChain(),
			ServerRoots:    parsed.GetServerRoots(),
			StreamEndpoint: parsed.GetStreamEndpoint(),
			Tags:           parsed.GetTags(),
			ImportDefault:  parsed.GetImportDefault(),
			Locks:          parsed.GetLocks(),
		}, nil
	case http.StatusBadRequest, http.StatusForbidden, http.StatusUpgradeRequired:
		// Only a well-formed refusal from the control plane ends enrolment. A proxy's block
		// page carries one of these codes too and must not.
		var refusal agentv2.EnrollError
		if err := lenient.Unmarshal(answer, &refusal); err == nil && refusal.GetMessage() != "" {
			return identity.Enrolment{}, &Refused{Status: resp.StatusCode, Message: refusal.GetMessage()}
		}
	}
	return identity.Enrolment{}, fmt.Errorf(
		"HTTP %d that is not an enrolment answer (a proxy or another server may have replied)",
		resp.StatusCode)
}

// NewClient returns the HTTP client for enrolling with key: it honours the proxy environment,
// never follows a redirect, and trusts the system roots unless the key pins an authority.
func NewClient(key setupkey.Key) *http.Client {
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
	}
	if key.CAPin != nil {
		transport.TLSClientConfig = pinned(key.CAPin, time.Now)
	}
	return &http.Client{
		Transport: transport,
		Timeout:   60 * time.Second,
		// A redirect is not an enrolment answer: it is left as the response and retried.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// pinned returns a TLS configuration that accepts a server only if its chain leads to a
// certificate whose SubjectPublicKeyInfo hashes to pin. The system roots play no part.
func pinned(pin []byte, now func() time.Time) *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS12,
		// Verification is done below, against the pinned authority instead of the system roots.
		InsecureSkipVerify: true, //nolint:gosec // replaced by VerifyConnection
		VerifyConnection: func(cs tls.ConnectionState) error {
			return VerifyPinned(cs.PeerCertificates, cs.ServerName, pin, now())
		},
	}
}

// VerifyPinned checks that chain, as a server presented it for serverName, leads to a
// certificate whose SubjectPublicKeyInfo hashes (SHA-256) to pin.
func VerifyPinned(chain []*x509.Certificate, serverName string, pin []byte, now time.Time) error {
	if len(chain) == 0 {
		return errors.New("the server presented no certificate")
	}
	roots, intermediates := x509.NewCertPool(), x509.NewCertPool()
	anchored := false
	for _, cert := range chain {
		sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
		if subtle.ConstantTimeCompare(sum[:], pin) == 1 {
			roots.AddCert(cert)
			anchored = true
		} else {
			intermediates.AddCert(cert)
		}
	}
	if !anchored {
		return errors.New("the server's certificate does not lead to the authority " +
			"named in the setup key")
	}
	_, err := chain[0].Verify(x509.VerifyOptions{
		Roots:         roots,
		Intermediates: intermediates,
		DNSName:       serverName,
		CurrentTime:   now,
		KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	})
	return err
}

func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
