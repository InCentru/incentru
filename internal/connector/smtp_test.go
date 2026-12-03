// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

func TestSMTPRefusesALineBreakInAHeader(t *testing.T) {
	_, err := NewSMTP().Invoke(context.Background(), Call{Action: "send",
		Input:      map[string]any{"to": "a@example.org", "subject": "hi\r\nBcc: x@evil.test"},
		Connection: map[string]any{"host": "127.0.0.1", "port": 1, "from_address": "it@example.org"}})
	if e, ok := err.(*Error); !ok || e.Code != agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT {
		t.Fatalf("%v", err)
	}
}

// Against a relay that keeps what it receives: INCENTRU_TEST_SMTP=host:smtp-port:api-port, for
// `docker run -p 127.0.0.1:11025:1025 -p 127.0.0.1:18025:8025 axllent/mailpit`.
func TestSMTPSendsThroughARelay(t *testing.T) {
	spec := os.Getenv("INCENTRU_TEST_SMTP")
	if spec == "" {
		t.Skip("INCENTRU_TEST_SMTP is not set")
	}
	parts := strings.Split(spec, ":")
	port, _ := strconv.Atoi(parts[1])
	conn := map[string]any{"host": parts[0], "port": float64(port), "security": "none",
		"from_address": "InCentru <it@example.org>"}
	subject := "Welcome, Ann " + strconv.Itoa(os.Getpid())
	out, err := NewSMTP().Invoke(context.Background(), Call{Action: "send", Connection: conn, Input: map[string]any{
		"to": []any{"ann@example.org"}, "cc": "boss@example.org", "subject": subject,
		"body": "Your account is ready.", "body_html": "<p>Your account is <b>ready</b>.</p>"}})
	if err != nil || out["sent"] != true {
		t.Fatalf("send: %v %v", out, err)
	}
	found := mailpitMessages(t, parts[0]+":"+parts[2], subject)
	if len(found) != 1 || found[0].Subject != subject || len(found[0].Cc) != 1 || found[0].Cc[0].Address != "boss@example.org" {
		t.Fatalf("the relay holds %+v", found)
	}
	if _, err := NewSMTP().Test(context.Background(), conn); err != nil {
		t.Fatal(err)
	}
}

type mailpitMessage struct {
	Subject string
	Cc      []struct{ Address string }
}

// mailpitMessages returns the messages a Mailpit relay holds with this subject; api is its
// host:port.
func mailpitMessages(t *testing.T, api, subject string) []mailpitMessage {
	t.Helper()
	resp, err := http.Get("http://" + api + "/api/v1/search?query=" + url.QueryEscape("subject:\""+subject+"\""))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var found struct {
		Messages []mailpitMessage `json:"messages"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&found); err != nil {
		t.Fatal(err)
	}
	return found.Messages
}

func TestSecretGeneratesASealedPasswordOnly(t *testing.T) {
	var sealed string
	out, err := Secret{}.Invoke(context.Background(), Call{Action: "generate",
		Input: map[string]any{"length": float64(24), "symbols": false},
		Seal: func(name, value string) (string, error) {
			if name != GeneratedSecretName {
				t.Fatalf("sealed under %q", name)
			}
			sealed = value
			return "incentru-env:v1:ref", nil
		}})
	if err != nil || out["secret_ref"] != "incentru-env:v1:ref" || len(sealed) != 24 {
		t.Fatalf("%v %v %q", out, err, sealed)
	}
	if strings.ContainsAny(sealed, symbols+ambiguous) {
		t.Fatalf("unwanted characters in %q", sealed)
	}
	raw, _ := json.Marshal(out)
	if strings.Contains(string(raw), sealed) {
		t.Fatal("the password is in the output")
	}
}

func TestSMTPTestReportsTheRelayAndTheLogin(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = c.Write([]byte("220 relay.example.org ready\r\n"))
		r := bufio.NewReader(c)
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			if strings.HasPrefix(strings.ToUpper(line), "QUIT") {
				_, _ = c.Write([]byte("221 bye\r\n"))
				return
			}
			_, _ = c.Write([]byte("250 ok\r\n"))
		}
	}()
	_, portText, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portText)
	conn := map[string]any{"host": "127.0.0.1", "port": float64(port), "security": "none"}
	out, err := NewSMTP().Test(context.Background(), conn)
	if err != nil {
		t.Fatal(err)
	}
	checks := out["checks"].([]any)
	reach := checks[0].(map[string]any)
	if len(checks) != 1 || reach["title"] != "Reached the mail server" ||
		reach["detail"] != "127.0.0.1:"+portText+", without encryption" {
		t.Fatalf("checks: %v", checks)
	}
	conn["security"], conn["username"] = "tls", "mailer"
	checks = smtpChecks(conn)
	if len(checks) != 2 || checks[0].(map[string]any)["detail"] != "127.0.0.1:"+portText+", over an encrypted connection" ||
		checks[1].(map[string]any)["title"] != "Signed in as mailer" {
		t.Fatalf("checks: %v", checks)
	}
}
