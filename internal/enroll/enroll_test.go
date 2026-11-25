// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package enroll

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protojson"

	"github.com/InCentru/incentru/internal/identity"
	"github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/setupkey"
)

var secret = func() []byte {
	out := make([]byte, 32)
	for i := range out {
		out[i] = byte(i)
	}
	return out
}()

// controlPlane is a stand-in for the enrolment endpoint: a TLS server whose answers a test
// scripts one request at a time. It keeps every request body it received.
type controlPlane struct {
	t      *testing.T
	server *httptest.Server
	caKey  *ecdsa.PrivateKey
	caCert *x509.Certificate

	mu      sync.Mutex
	bodies  [][]byte
	answers []func(w http.ResponseWriter, body []byte)
}

func newControlPlane(t *testing.T) *controlPlane {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "agent issuer"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	cp := &controlPlane{t: t, caKey: caKey, caCert: caCert}
	cp.server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		cp.mu.Lock()
		cp.bodies = append(cp.bodies, body)
		var answer func(http.ResponseWriter, []byte)
		if len(cp.answers) > 0 {
			answer, cp.answers = cp.answers[0], cp.answers[1:]
		}
		cp.mu.Unlock()
		if r.Method != http.MethodPost || r.URL.Path != "/agent/v2/enroll" {
			http.Error(w, "not the enrolment endpoint: "+r.Method+" "+r.URL.Path, http.StatusNotFound)
			return
		}
		if answer == nil {
			http.Error(w, "no answer scripted", http.StatusTeapot)
			return
		}
		answer(w, body)
	}))
	t.Cleanup(cp.server.Close)
	return cp
}

func (cp *controlPlane) script(answers ...func(http.ResponseWriter, []byte)) {
	cp.mu.Lock()
	defer cp.mu.Unlock()
	cp.answers = answers
}

func (cp *controlPlane) received() [][]byte {
	cp.mu.Lock()
	defer cp.mu.Unlock()
	return append([][]byte(nil), cp.bodies...)
}

// pin is the SHA-256 of the server certificate's SubjectPublicKeyInfo.
func (cp *controlPlane) pin() []byte {
	sum := sha256.Sum256(cp.server.Certificate().RawSubjectPublicKeyInfo)
	return sum[:]
}

// key builds a setup key for this server. pin may be nil.
func (cp *controlPlane) key(pin []byte) setupkey.Key {
	cp.t.Helper()
	fields := map[string]any{
		"v":      1,
		"url":    cp.server.URL,
		"id":     "k_test",
		"secret": base64.RawURLEncoding.EncodeToString(secret),
	}
	if pin != nil {
		fields["ca"] = base64.RawURLEncoding.EncodeToString(pin)
	}
	body, err := json.Marshal(fields)
	if err != nil {
		cp.t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	key, err := setupkey.Parse("inc_" + base64.RawURLEncoding.EncodeToString(append(body, sum[:4]...)))
	if err != nil {
		cp.t.Fatal(err)
	}
	return key
}

// enrol answers as a control plane does: it checks the proof against the key it holds for the
// setup key, signs the request's key, and names the agent.
func (cp *controlPlane) enrol(agentID string) func(http.ResponseWriter, []byte) {
	return func(w http.ResponseWriter, body []byte) {
		var req agentv2.EnrollRequest
		if err := protojson.Unmarshal(body, &req); err != nil {
			cp.refuse(http.StatusBadRequest, "unreadable request")(w, body)
			return
		}
		var signed []byte
		signed = append(signed, "incentru-agent-enroll-v2"...)
		for _, field := range [][]byte{[]byte(req.KeyId), req.Csr, req.EncryptionPublicKey, []byte(req.Name)} {
			signed = binary.BigEndian.AppendUint32(signed, uint32(len(field)))
			signed = append(signed, field...)
		}
		public := ed25519.NewKeyFromSeed(secret).Public().(ed25519.PublicKey)
		if req.KeyId != "k_test" || !ed25519.Verify(public, signed, req.KeyProof) {
			cp.refuse(http.StatusForbidden, "this setup key is not valid")(w, body)
			return
		}
		cp.respond(w, &agentv2.EnrollResponse{
			AgentId:          agentID,
			OrgId:            "7",
			CertificateChain: [][]byte{cp.sign(req.Csr, agentID)},
			StreamEndpoint:   "agents.example.test:443",
			Tags:             []string{"office"},
			Locks:            []string{"read-only"},
			ImportDefault:    true,
		})
	}
}

func (cp *controlPlane) sign(csr []byte, commonName string) []byte {
	request, err := x509.ParseCertificateRequest(csr)
	if err != nil {
		cp.t.Error(err)
		return nil
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: commonName},
		NotBefore:    time.Now().Add(-time.Minute),
		NotAfter:     time.Now().Add(time.Hour),
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, cp.caCert, request.PublicKey, cp.caKey)
	if err != nil {
		cp.t.Error(err)
	}
	return der
}

func (cp *controlPlane) respond(w http.ResponseWriter, message *agentv2.EnrollResponse) {
	raw, err := protojson.Marshal(message)
	if err != nil {
		cp.t.Error(err)
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(raw)
}

func (cp *controlPlane) refuse(status int, message string) func(http.ResponseWriter, []byte) {
	return func(w http.ResponseWriter, _ []byte) {
		raw, _ := protojson.Marshal(&agentv2.EnrollError{Message: message})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write(raw)
	}
}

func plain(status int, body string) func(http.ResponseWriter, []byte) {
	return func(w http.ResponseWriter, _ []byte) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func fresh(t *testing.T, url string) identity.State {
	t.Helper()
	state, err := identity.New(url, "host-1")
	if err != nil {
		t.Fatal(err)
	}
	return state
}

var info = &agentv2.AgentInfo{Version: "0.0.0-test", Os: "linux", Arch: "amd64", Hostname: "host-1"}

// quick makes the retry loop instant and records why each attempt was repeated.
func quick(problems *[]string) Options {
	return Options{
		Wait: func(ctx context.Context, _ time.Duration) error { return ctx.Err() },
		Report: func(_ int, problem error, _ time.Duration) {
			if problems != nil {
				*problems = append(*problems, problem.Error())
			}
		},
	}
}

func TestEnrolsWithAPinnedServer(t *testing.T) {
	cp := newControlPlane(t)
	cp.script(cp.enrol("agt_1"))
	key := cp.key(cp.pin())
	state := fresh(t, key.URL)

	enrolled, lockNames, err := Do(context.Background(), key, state, info, quick(nil))
	if err != nil {
		t.Fatal(err)
	}
	if !enrolled.Enrolled() || enrolled.AgentID != "agt_1" || enrolled.OrgID != "7" ||
		enrolled.StreamEndpoint != "agents.example.test:443" {
		t.Errorf("enrolled as %+v", enrolled)
	}
	if !slices.Equal(enrolled.Tags, []string{"office"}) || !enrolled.ImportDefault ||
		!slices.Equal(lockNames, []string{"read-only"}) {
		t.Errorf("tags %v, import default %v, locks %v", enrolled.Tags, enrolled.ImportDefault, lockNames)
	}
	if _, err := enrolled.ClientCertificate(); err != nil {
		t.Errorf("the enrolled identity cannot connect: %v", err)
	}

	// The request carries the proof, never the secret.
	bodies := cp.received()
	if len(bodies) != 1 {
		t.Fatalf("%d requests sent, want 1", len(bodies))
	}
	for _, leak := range []string{
		base64.RawURLEncoding.EncodeToString(secret),
		base64.StdEncoding.EncodeToString(secret),
	} {
		if strings.Contains(string(bodies[0]), leak) {
			t.Error("the request contains the setup key's secret")
		}
	}
	var sent agentv2.EnrollRequest
	if err := protojson.Unmarshal(bodies[0], &sent); err != nil {
		t.Fatal(err)
	}
	if sent.Name != "host-1" || sent.Agent.GetVersion() != "0.0.0-test" || len(sent.EncryptionPublicKey) == 0 {
		t.Errorf("request fields: %+v", &sent)
	}
}

func TestARefusalEndsEnrolmentAtOnce(t *testing.T) {
	for _, c := range []struct {
		status int
		says   string
	}{
		{http.StatusForbidden, "the setup key"},
		{http.StatusBadRequest, "the request"},
		{http.StatusUpgradeRequired, "this agent's version"},
	} {
		cp := newControlPlane(t)
		cp.script(cp.refuse(c.status, "no, because of X"), cp.enrol("agt_1"))
		key := cp.key(cp.pin())

		state, _, err := Do(context.Background(), key, fresh(t, key.URL), info, quick(nil))
		var refused *Refused
		if !errors.As(err, &refused) {
			t.Fatalf("HTTP %d: got %v, want a refusal", c.status, err)
		}
		if refused.Status != c.status || !strings.Contains(err.Error(), c.says) ||
			!strings.Contains(err.Error(), "no, because of X") {
			t.Errorf("HTTP %d: refusal reads %q", c.status, err)
		}
		if state.Enrolled() {
			t.Errorf("HTTP %d: enrolled anyway", c.status)
		}
		if n := len(cp.received()); n != 1 {
			t.Errorf("HTTP %d: %d requests sent, want 1 (a refusal is not retried)", c.status, n)
		}
	}
}

func TestAnythingElseIsRetriedWithTheSameRequest(t *testing.T) {
	cp := newControlPlane(t)
	other, _ := identity.New("https://cp.example.test", "someone-else")
	cp.script(
		plain(http.StatusInternalServerError, "boom"),
		plain(http.StatusTooManyRequests, "slow down"),
		// What a filtering proxy sends: one of the refusal codes, without a refusal in it.
		plain(http.StatusForbidden, "<html>Blocked by policy</html>"),
		plain(http.StatusForbidden, `{"reason": "blocked"}`),
		plain(http.StatusForbidden, `{"message": ""}`),
		// A redirect is not followed.
		func(w http.ResponseWriter, _ []byte) {
			w.Header().Set("Location", cp.server.URL+"/elsewhere")
			w.WriteHeader(http.StatusTemporaryRedirect)
		},
		plain(http.StatusOK, "not json"),
		// A 200 the agent cannot accept: a certificate for another key, then another agent's name.
		func(w http.ResponseWriter, _ []byte) {
			cp.respond(w, &agentv2.EnrollResponse{AgentId: "agt_1", OrgId: "7",
				CertificateChain: [][]byte{cp.sign(other.Current.CSR, "agt_1")}})
		},
		func(w http.ResponseWriter, body []byte) {
			var req agentv2.EnrollRequest
			_ = protojson.Unmarshal(body, &req)
			cp.respond(w, &agentv2.EnrollResponse{AgentId: "agt_1", OrgId: "7",
				CertificateChain: [][]byte{cp.sign(req.Csr, "agt_2")}})
		},
		cp.enrol("agt_1"),
	)
	key := cp.key(cp.pin())
	var problems []string

	enrolled, _, err := Do(context.Background(), key, fresh(t, key.URL), info, quick(&problems))
	if err != nil {
		t.Fatalf("%v\nproblems: %v", err, problems)
	}
	if !enrolled.Enrolled() || enrolled.AgentID != "agt_1" {
		t.Errorf("enrolled as %+v", enrolled)
	}
	bodies := cp.received()
	if len(bodies) != 10 {
		t.Fatalf("%d requests sent, want 10 (nine retried answers and the good one): %v",
			len(bodies), problems)
	}
	for i, body := range bodies {
		if string(body) != string(bodies[0]) {
			t.Errorf("request %d differs from the first", i+1)
		}
	}
	for i, want := range []string{
		"HTTP 500", "HTTP 429", "HTTP 403", "HTTP 403", "HTTP 403", "HTTP 307",
		"cannot be read", "not for the key", `names "agt_2"`,
	} {
		if i >= len(problems) || !strings.Contains(problems[i], want) {
			t.Errorf("problem %d = %q, want it to mention %q", i+1, problems, want)
		}
	}
}

func TestTheSameRequestIsSentByALaterProcess(t *testing.T) {
	cp := newControlPlane(t)
	key := cp.key(cp.pin())
	state := fresh(t, key.URL) // saved before the first attempt, then loaded again after a restart

	cp.script(plain(http.StatusBadGateway, "down"))
	ctx, cancel := context.WithCancel(context.Background())
	opts := quick(nil)
	opts.Report = func(int, error, time.Duration) { cancel() } // the operator interrupts the first run
	if _, _, err := Do(ctx, key, state, info, opts); !errors.Is(err, context.Canceled) {
		t.Fatalf("interrupted run: got %v", err)
	}

	cp.script(cp.enrol("agt_1"))
	if _, _, err := Do(context.Background(), key, state, info, quick(nil)); err != nil {
		t.Fatal(err)
	}
	bodies := cp.received()
	if len(bodies) != 2 || string(bodies[0]) != string(bodies[1]) {
		t.Errorf("the second process sent a different request (%d requests)", len(bodies))
	}
}

func TestGivingUpReportsTheLastProblem(t *testing.T) {
	cp := newControlPlane(t)
	cp.script(plain(http.StatusServiceUnavailable, "maintenance"))
	key := cp.key(cp.pin())
	ctx, cancel := context.WithCancel(context.Background())
	opts := quick(nil)
	opts.Report = func(int, error, time.Duration) { cancel() }

	_, _, err := Do(ctx, key, fresh(t, key.URL), info, opts)
	if !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), "HTTP 503") {
		t.Errorf("got %v, want the cancellation and the last problem", err)
	}
}

func TestTheServerMustLeadToThePinnedAuthority(t *testing.T) {
	cp := newControlPlane(t)
	cp.script(cp.enrol("agt_1"))
	wrong := sha256.Sum256([]byte("some other authority"))
	key := cp.key(wrong[:])
	var problems []string
	ctx, cancel := context.WithCancel(context.Background())
	opts := quick(&problems)
	report := opts.Report
	opts.Report = func(n int, problem error, d time.Duration) { report(n, problem, d); cancel() }

	if _, _, err := Do(ctx, key, fresh(t, key.URL), info, opts); err == nil {
		t.Fatal("enrolled with a server that does not match the pin")
	}
	if len(problems) != 1 || !strings.Contains(problems[0], "authority named in the setup key") {
		t.Errorf("problems = %q", problems)
	}
	if n := len(cp.received()); n != 0 {
		t.Errorf("%d requests reached a server the agent must not trust", n)
	}
}

func TestWithoutAPinTheSystemRootsDecide(t *testing.T) {
	cp := newControlPlane(t) // its certificate is signed by nobody the system trusts
	cp.script(cp.enrol("agt_1"))
	key := cp.key(nil)
	var problems []string
	ctx, cancel := context.WithCancel(context.Background())
	opts := quick(&problems)
	report := opts.Report
	opts.Report = func(n int, problem error, d time.Duration) { report(n, problem, d); cancel() }

	if _, _, err := Do(ctx, key, fresh(t, key.URL), info, opts); err == nil {
		t.Fatal("enrolled with a server no root vouches for")
	}
	if len(problems) != 1 || !strings.Contains(problems[0], "certificate") {
		t.Errorf("problems = %q", problems)
	}
	if n := len(cp.received()); n != 0 {
		t.Errorf("%d requests reached an unverified server", n)
	}
}

func TestAnEnrolledIdentityDoesNotEnrolAgain(t *testing.T) {
	cp := newControlPlane(t)
	cp.script(cp.enrol("agt_1"), cp.enrol("agt_2"))
	key := cp.key(cp.pin())
	enrolled, _, err := Do(context.Background(), key, fresh(t, key.URL), info, quick(nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Do(context.Background(), key, enrolled, info, quick(nil)); err == nil {
		t.Error("an enrolled identity was enrolled again")
	}
	if n := len(cp.received()); n != 1 {
		t.Errorf("%d requests sent, want 1", n)
	}
}

func TestBackoffGrowsAndIsCapped(t *testing.T) {
	cp := newControlPlane(t)
	answers := make([]func(http.ResponseWriter, []byte), 0, 12)
	for range 11 {
		answers = append(answers, plain(http.StatusBadGateway, "down"))
	}
	cp.script(append(answers, cp.enrol("agt_1"))...)
	key := cp.key(cp.pin())
	var pauses []time.Duration
	opts := quick(nil)
	opts.Report = func(_ int, _ error, pause time.Duration) { pauses = append(pauses, pause) }

	if _, _, err := Do(context.Background(), key, fresh(t, key.URL), info, opts); err != nil {
		t.Fatal(err)
	}
	if len(pauses) != 11 {
		t.Fatalf("%d pauses, want 11", len(pauses))
	}
	for i, pause := range pauses {
		ceiling := min(minBackoff<<i, maxBackoff)
		if pause < ceiling/2 || pause > ceiling+ceiling/2 {
			t.Errorf("pause %d = %v, want between %v and %v", i+1, pause, ceiling/2, ceiling+ceiling/2)
		}
	}
	if last := pauses[len(pauses)-1]; last > maxBackoff+maxBackoff/2 {
		t.Errorf("the last pause %v exceeds the cap", last)
	}
}
