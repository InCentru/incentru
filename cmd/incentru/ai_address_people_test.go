// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/agent"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/demo"
	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rules"
)

// orgServer is a server in an organisation with an address for AI tools and one directory, which
// is connected twice: people for Priya and office for Tomas.
type orgServer struct {
	ops       *nodeOps
	locksFile string
	address   local.AIAddress
	key       *ecdsa.PrivateKey
	log       *lockedBuffer
	running   *aiListener
	tokens    []string
}

func newOrgServer(t *testing.T) *orgServer {
	t.Helper()
	d := demo.NewDirectory("example-password")
	addr, err := d.ListenAndServe(t.Context(), "127.0.0.1:0", make(chan error, 1))
	if err != nil {
		t.Fatal(err)
	}
	ops, env := enrolledOps(t)
	log := &lockedBuffer{}
	ops.server, ops.log = true, slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	for _, name := range []string{"people", "office"} {
		if _, err := ops.SaveConnection(t.Context(), client.ConnectionEdit{New: true, Name: name, Connector: "ldap",
			Set:     map[string]any{"uri": "ldap://" + addr, "bind_dn": d.BindDN, "base_dn": demo.BaseDN},
			Secrets: map[string]string{"bind_password": d.Password}}); err != nil {
			t.Fatal(err)
		}
	}
	s := &orgServer{ops: ops, locksFile: env["INCENTRU_LOCKS_FILE"], log: log}
	if s.key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader); err != nil {
		t.Fatal(err)
	}
	pub, err := x509.MarshalPKIXPublicKey(&s.key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	keys, _ := json.Marshal(map[string]any{"Org": "org_1", "SignIn": &agentv2.SignIn{Issuer: "https://cloud.example.org",
		Keys: []*agentv2.SignInKey{{Id: "one", PublicKey: pub}}}})
	if err := os.WriteFile(filepath.Join(ops.directory, agent.SignInFile), keys, 0o600); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listen := ln.Addr().String()
	ln.Close()
	s.address = local.AIAddress{URL: "http://" + listen + "/mcp", Listen: listen}
	s.start(t)
	t.Cleanup(func() { s.running.close() })
	return s
}

func (s *orgServer) start(t *testing.T) {
	t.Helper()
	// A connection kept from before a restart is closed at the other end, and a POST on it would fail.
	http.DefaultClient.CloseIdleConnections()
	var err error
	if s.running, err = s.ops.startAI(t.Context(), s.address, "org_1", nil); err != nil {
		t.Fatal(err)
	}
}

// token signs a token for person, with some claims changed.
func (s *orgServer) token(t *testing.T, person string, change map[string]any) string {
	t.Helper()
	now := time.Now().Unix()
	claims := map[string]any{"iss": "https://cloud.example.org", "org": "org_1", "aud": s.address.URL, "sub": person,
		"client_id": "example", "grant": "grant-" + person, "iat": now, "exp": now + 600}
	maps.Copy(claims, change)
	part := func(v any) string { b, _ := json.Marshal(v); return base64.RawURLEncoding.EncodeToString(b) }
	msg := part(map[string]any{"typ": "at+jwt", "alg": "ES256", "kid": "one"}) + "." + part(claims)
	sum := sha256.Sum256([]byte(msg))
	r, sg, err := ecdsa.Sign(rand.Reader, s.key, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	sg.FillBytes(sig[32:])
	token := msg + "." + base64.RawURLEncoding.EncodeToString(sig)
	s.tokens = append(s.tokens, token)
	return token
}

func (s *orgServer) request(ctx context.Context, t *testing.T, method, token, session, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, method, s.address.URL, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	if session != "" {
		req.Header.Set("Mcp-Session-Id", session)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func (s *orgServer) post(t *testing.T, token, session, body string, status int) (string, string) {
	t.Helper()
	res := s.request(t.Context(), t, "POST", token, session, body)
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != status {
		t.Fatalf("status %d, want %d: %s", res.StatusCode, status, b)
	}
	return string(b), res.Header.Get("Mcp-Session-Id")
}

const (
	aiInitialize = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"example","version":"1"}}}`
	aiList       = `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`
)

func (s *orgServer) search(t *testing.T, token, session, system, filter string) string {
	t.Helper()
	args, _ := json.Marshal(map[string]any{"input": map[string]any{"filter": filter, "attributes": "mail"}})
	out, _ := s.post(t, token, session, fmt.Sprintf(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"read_%s__search","arguments":%s}}`, system, args), 200)
	return out
}

func (s *orgServer) rules(t *testing.T, number int64, rs ...contract.Rule) {
	t.Helper()
	signRules(t, s.ops.directory, number, rs...)
}

var (
	priyaMayChange = contract.Rule{System: "people", Who: contract.RuleWho{Person: "priya"}, Level: contract.LevelChange}
	tomasMayLook   = contract.Rule{System: "office", Who: contract.RuleWho{Person: "tomas"}, Level: contract.LevelLook}
	aPlaceholder   = regexp.MustCompile(`\[email ([0-9]+)\]`)
)

// Two people use one server at once. Each has the tools their rules allow, and a placeholder of
// one means nothing to the other, nor after a restart.
func TestTwoPeopleOnOneAIAddress(t *testing.T) {
	s := newOrgServer(t)
	s.rules(t, 1, priyaMayChange, tomasMayLook)
	priya, tomas := s.token(t, "priya", nil), s.token(t, "tomas", nil)
	_, ofPriya := s.post(t, priya, "", aiInitialize, 200)
	_, ofTomas := s.post(t, tomas, "", aiInitialize, 200)
	s.post(t, tomas, ofPriya, aiList, 404)

	list, _ := s.post(t, priya, ofPriya, aiList, 200)
	// The directory has more actions than are listed one by one, so she reads through read_action.
	if !strings.Contains(list, `"read_action"`) || !strings.Contains(list, `"people__modify"`) || strings.Contains(list, "office__") {
		t.Fatalf("Priya's tools: %s", list)
	}
	list, _ = s.post(t, tomas, ofTomas, aiList, 200)
	if !strings.Contains(list, `"read_office__search"`) || strings.Contains(list, `"office__`) || strings.Contains(list, "people__") {
		t.Fatalf("Tomas's tools: %s", list)
	}

	email := demo.Email("hana.sato")
	found := s.search(t, priya, ofPriya, "people", "(uid=hana.sato)")
	placeholder := aPlaceholder.FindString(found)
	if placeholder == "" || strings.Contains(found, email) {
		t.Fatalf("the value was not replaced: %s", found)
	}
	if back := s.search(t, priya, ofPriya, "people", "(mail="+placeholder+")"); !strings.Contains(back, placeholder) {
		t.Fatalf("Priya's own placeholder: %s", back)
	}
	for who, out := range map[string]string{
		"Tomas":                  s.search(t, tomas, ofTomas, "office", "(mail="+placeholder+")"),
		"Tomas in Priya's place": s.search(t, tomas, ofTomas, "people", "(uid=hana.sato)"),
	} {
		if strings.Contains(out, email) || aPlaceholder.MatchString(strings.ReplaceAll(out, placeholder, "")) {
			t.Fatalf("%s got an answer about it: %s", who, out)
		}
	}

	s.running.close()
	s.start(t)
	s.post(t, priya, ofPriya, aiList, 404) // the session ended with the server
	_, ofPriya = s.post(t, priya, "", aiInitialize, 200)
	if out := s.search(t, priya, ofPriya, "people", "(mail="+placeholder+")"); aPlaceholder.MatchString(strings.ReplaceAll(out, placeholder, "")) {
		t.Fatalf("a placeholder from before the restart was used: %s", out)
	}
	if again := aPlaceholder.FindString(s.search(t, priya, ofPriya, "people", "(uid=hana.sato)")); again == "" || again == placeholder {
		t.Fatalf("the number of %s came back as %q", placeholder, again)
	}
	s.running.close()

	// A token is written nowhere, whole or by its signature.
	for _, token := range s.tokens {
		secret := token[strings.LastIndexByte(token, '.')+1:]
		if strings.Contains(s.log.String(), secret) {
			t.Fatal("a token is in the log")
		}
		if err := filepath.WalkDir(s.ops.directory, func(path string, e fs.DirEntry, err error) error {
			if err != nil || !e.Type().IsRegular() {
				return err
			}
			b, err := os.ReadFile(path)
			if bytes.Contains(b, []byte(secret)) {
				t.Errorf("a token is in %s", path)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
}

// Nobody comes in with a token meant for something else, or without rules that name them.
func TestAIAddressRefusesWhoItShould(t *testing.T) {
	s := newOrgServer(t)
	good := s.token(t, "priya", nil)
	s.post(t, good, "", aiInitialize, 403) // no rules yet
	s.rules(t, 1, priyaMayChange, tomasMayLook)
	s.post(t, good, "", aiInitialize, 200)
	now := time.Now().Unix()
	for name, tc := range map[string]struct {
		person string
		change map[string]any
		status int
	}{
		"another address":       {"priya", map[string]any{"aud": "https://other.example.org/mcp"}, 401},
		"two addresses":         {"priya", map[string]any{"aud": []string{s.address.URL, "https://other.example.org/mcp"}}, 401},
		"expired":               {"priya", map[string]any{"iat": now - 700, "exp": now - 100}, 401},
		"too long a life":       {"priya", map[string]any{"exp": now + 7200}, 401},
		"another organisation":  {"priya", map[string]any{"org": "org_2"}, 401},
		"another issuer":        {"priya", map[string]any{"iss": "https://other.example.org"}, 401},
		"nobody the rules name": {"mallory", nil, 403},
	} {
		t.Run(name, func(t *testing.T) { s.post(t, s.token(t, tc.person, tc.change), "", aiInitialize, tc.status) })
	}
	path := filepath.Join(s.ops.directory, rules.FileName)
	if err := os.WriteFile(path, []byte(`{"damaged":`), 0o600); err != nil {
		t.Fatal(err)
	}
	s.post(t, good, "", aiInitialize, 403)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	s.post(t, good, "", aiInitialize, 403)
}

// A lock the owner sets and a rule that goes reach an open session: its AI tool is told, and the
// next call is refused.
func TestOpenSessionFollowsLocksAndRules(t *testing.T) {
	s := newOrgServer(t)
	s.rules(t, 1, priyaMayChange, tomasMayLook)
	priya := s.token(t, "priya", nil)
	_, session := s.post(t, priya, "", aiInitialize, 200)
	s.post(t, priya, session, aiList, 200)

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	res := s.request(ctx, t, "GET", priya, session, "")
	defer res.Body.Close()
	lines := bufio.NewScanner(res.Body)
	told := func(what string) {
		t.Helper()
		start := time.Now()
		for lines.Scan() {
			if strings.Contains(lines.Text(), "notifications/tools/list_changed") {
				t.Logf("told of %s after %s", what, time.Since(start).Round(time.Millisecond))
				return
			}
		}
		t.Fatalf("not told of %s: %v", what, lines.Err())
	}
	if err := os.WriteFile(s.locksFile, []byte(`{"read_only":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	told("the lock")
	if list, _ := s.post(t, priya, session, aiList, 200); strings.Contains(list, `"people__`) || !strings.Contains(list, "read_people__") {
		t.Fatalf("tools under read_only: %s", list)
	}
	s.rules(t, 2, contract.Rule{System: "office", Who: contract.RuleWho{Person: "priya"}, Level: contract.LevelLook})
	told("the rules")
	if out := s.search(t, priya, session, "people", "(uid=hana.sato)"); aPlaceholder.MatchString(out) {
		t.Fatalf("a call the rules no longer allow ran: %s", out)
	}
}
