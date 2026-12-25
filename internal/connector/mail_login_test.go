// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"strings"
	"testing"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

func TestWhyTheRelayRefusedTheLogin(t *testing.T) {
	ca := newTestCA(t)
	cert := ca.issue(t, "relay.example.org")
	for reply, want := range map[string]MailRefusal{
		"535 5.7.8 Username and Password not accepted for ada@example.org":             MailPassword,
		"534 5.7.9 Application-specific password required":                             MailAppPassword,
		"535 5.7.139 Authentication unsuccessful, basic auth is off":                   MailNoPasswords,
		"535 5.7.139 Authentication unsuccessful, the user credentials were incorrect": MailPassword,
		"550 5.7.30 Basic authentication is not supported":                             MailNoPasswords,
		"454 4.7.0 Try again later":                                                    MailTooMany,
		"535 5.7.0 (#AUTH005) Too many bad auth attempts.":                             MailTooMany,
	} {
		relay := &scriptedRelay{cert: &cert, implicit: true, authReply: reply}
		_, err := SMTP{Dial: dialTo(fakeRelay(t, relay.serve)), RootCAs: ca.pool}.Test(context.Background(),
			map[string]any{"host": "relay.example.org", "security": "tls", "username": "ada@example.org", "password": "x"})
		wantSMTPError(t, err, agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED, "the SMTP relay refused the login")
		if got := MailRefusalOf(err.Error()); got != want {
			t.Errorf("%s: %s, want %s", reply, got, want)
		}
		if strings.Contains(err.Error(), "ada@") {
			t.Errorf("the relay's own words are passed on: %v", err)
		}
	}
}

func TestWhyTheMailboxRefusedTheLogin(t *testing.T) {
	for said, want := range map[string]MailRefusal{
		"[AUTHENTICATIONFAILED] Invalid credentials (Failure)":              MailPassword,
		"[ALERT] Application-specific password required: https://x.example": MailAppPassword,
		"[ALERT] Your account is not enabled for IMAP use.":                 MailSwitchedOff,
		"[LIMIT] Too many login attempts":                                   MailTooMany,
	} {
		if got := MailRefusalOf(imapRefusal(errors.New(said)).Error()); got != want {
			t.Errorf("%s: %s, want %s", said, got, want)
		}
	}
	if got := MailRefusalOf("can't reach the mail server imap.example.org:993"); got != "" {
		t.Errorf("a server that does not answer: %s", got)
	}
	refused := ownerRefusal(&EgressRefused{Host: "imap.example.org"})
	if refused == nil || MailRefusalOf(refused.Error()) != MailOwner {
		t.Errorf("the owner's list: %v", refused)
	}
}

func TestSMTPSignsInWithAuthLogin(t *testing.T) {
	ca := newTestCA(t)
	cert := ca.issue(t, "relay.example.org")
	got := make(chan string, 2)
	port := fakeRelay(t, func(c net.Conn) {
		tc := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{cert}})
		br := bufio.NewReader(tc)
		say := func(s string) { _, _ = io.WriteString(tc, s+"\r\n") }
		read := func() string { s, _ := br.ReadString('\n'); return strings.TrimSpace(s) }
		say("220 ready")
		read()
		say("250-relay.example.org\r\n250 AUTH LOGIN XOAUTH2")
		if read() != "AUTH LOGIN" {
			say("504 no")
			return
		}
		for _, ask := range []string{"Username:", "Password:"} {
			say("334 " + base64.StdEncoding.EncodeToString([]byte(ask)))
			b, _ := base64.StdEncoding.DecodeString(read())
			got <- string(b)
		}
		say("235 ok")
		read()
		say("221 bye")
	})
	if _, err := (SMTP{Dial: dialTo(port), RootCAs: ca.pool}).Test(context.Background(), map[string]any{
		"host": "relay.example.org", "security": "tls", "username": "ada@example.org", "password": "app-pass"}); err != nil {
		t.Fatal(err)
	}
	if u, p := <-got, <-got; u != "ada@example.org" || p != "app-pass" {
		t.Errorf("signed in as %q with %q", u, p)
	}
}
