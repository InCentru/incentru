// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/pem"
	"io"
	"net"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/mailfind"
)

func TestFindEmailOfALargeProvider(t *testing.T) {
	ops, ctx := testOps(t, nil), context.Background()
	f, err := ops.FindEmail(ctx, "ada@gmail.com")
	if err != nil || f.Way != mailfind.WayAppPassword || f.Send == nil || len(f.Steps) == 0 || f.Have != "" || f.Told {
		t.Fatalf("%+v %v", f, err)
	}
	if _, err := ops.SaveConnection(ctx, client.ConnectionEdit{New: true, Name: "work", Connector: "smtp",
		Set: map[string]any{"host": "smtp.gmail.com", "from_address": "Ada Example <Ada@gmail.com>"}}); err != nil {
		t.Fatal(err)
	}
	if f, err := ops.FindEmail(ctx, "ada@gmail.com"); err != nil || f.Have != "work" {
		t.Fatalf("already there: %+v %v", f, err)
	}
	_, err = ops.FindEmail(ctx, "ada")
	wantProblem(t, err, 400)
	_, err = ops.CheckEmail(ctx, client.EmailEdit{Address: "ada@example.org", Password: "x",
		Send: &mailfind.Server{Host: "smtp.example.org", Port: 25, Security: "none", User: "ada"}})
	wantProblem(t, err, 400)
}

// trusted is a certificate for mail servers of a test, which a program trusts only when it is told before
// it starts: the test runs in a process started with it, and here trusted is nil.
func trusted(t *testing.T) *tls.Config {
	t.Helper()
	if os.Getenv("INCENTRU_TEST_MAIL_CA") == "" {
		web := httptest.NewTLSServer(nil)
		defer web.Close()
		ca := filepath.Join(t.TempDir(), "ca.pem")
		if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: web.Certificate().Raw}), 0o600); err != nil {
			t.Fatal(err)
		}
		self, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(self, "-test.run=^"+t.Name()+"$", "-test.v")
		cmd.Env = append(os.Environ(), "INCENTRU_TEST_MAIL_CA="+ca, "SSL_CERT_FILE="+ca)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return nil
	}
	web := httptest.NewTLSServer(nil)
	defer web.Close()
	return &tls.Config{Certificates: web.TLS.Certificates}
}

func TestSettingUpEmail(t *testing.T) {
	conf := trusted(t)
	if conf == nil {
		return
	}
	relay := &mailRelay{user: "ada@example.org", password: "app-pass"}
	send := &mailfind.Server{Host: "127.0.0.1", Port: relay.listen(t, conf), Security: "tls", User: "ada@example.org"}
	read := &mailfind.Server{Host: "127.0.0.1", Port: mailbox(t, conf), Security: "tls", User: "ada@example.org"}
	ops, ctx := testOps(t, nil), context.Background()
	names := func() string {
		cs, err := ops.Connections(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, c := range cs {
			out = append(out, c.Name)
		}
		return strings.Join(out, " ")
	}
	setUp := func(in client.EmailEdit) client.EmailAdded {
		t.Helper()
		in.Address = "ada@example.org"
		out, err := client.SetUpEmail(ctx, ops, &sync.Mutex{}, in)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}

	if got := setUp(client.EmailEdit{Password: "wrong", Send: send, Read: read}); got.Problem == nil ||
		!strings.Contains(got.Problem.Title, "did not accept this password") || names() != "" {
		t.Fatalf("a wrong password: %+v, systems %q", got.Problem, names())
	}

	relay.refuse("550 not from here")
	if got := setUp(client.EmailEdit{Password: "app-pass", Send: send, Read: read, Tell: true}); got.Problem == nil || names() != "" {
		t.Fatalf("a test email that is refused: %+v, systems %q", got.Problem, names())
	}
	relay.refuse("")

	got := setUp(client.EmailEdit{Password: "app-pass", Send: send, Read: read, Tell: true})
	if got.Problem != nil || got.ReadProblem != nil || got.Send != "email" || got.Read != "mailbox" || got.SentTo != "ada@example.org" || !got.Told {
		t.Fatalf("%+v %+v", got, got.Problem)
	}
	if mail := relay.last(); !strings.Contains(mail, "To: ada@example.org") || !strings.Contains(mail, "A test from incentru") {
		t.Errorf("the test email: %s", mail)
	}
	if v, err := ops.Reach(ctx); err != nil || len(v.Ways) != 1 || !v.Ways[0].Urgent || !v.Ways[0].Rest || v.Ways[0].To[0] != "ada@example.org" {
		t.Errorf("reach: %+v %v", v, err)
	}

	// Sending stays when only reading fails, and names that are taken get a number.
	got = setUp(client.EmailEdit{Password: "app-pass", Send: send, Read: &mailfind.Server{Host: "127.0.0.1", Port: read.Port, Security: "tls", User: "bob"}})
	if got.Problem != nil || got.ReadProblem == nil || got.Send != "email-2" || got.Read != "" || got.Told {
		t.Fatalf("reading refused: %+v", got)
	}
}

// mailRelay is an SMTP server over TLS that takes one sign-in and keeps the last message.
type mailRelay struct {
	user, password string
	mu             sync.Mutex
	refusal, mail  string
}

func (r *mailRelay) refuse(with string) { r.mu.Lock(); r.refusal = with; r.mu.Unlock() }
func (r *mailRelay) last() string       { r.mu.Lock(); defer r.mu.Unlock(); return r.mail }

func (r *mailRelay) listen(t *testing.T, conf *tls.Config) int {
	ln, err := tls.Listen("tcp", "127.0.0.1:0", conf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go r.serve(c)
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

func (r *mailRelay) serve(c net.Conn) {
	defer c.Close()
	br := bufio.NewReader(c)
	say := func(s string) { _, _ = io.WriteString(c, s+"\r\n") }
	say("220 ready")
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimSpace(line)
		switch verb, rest, _ := strings.Cut(line, " "); verb {
		case "EHLO":
			say("250-relay.example.org\r\n250 AUTH PLAIN")
		case "AUTH":
			raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(rest, "PLAIN "))
			if string(raw) == "\x00"+r.user+"\x00"+r.password {
				say("235 ok")
			} else {
				say("535 5.7.8 not accepted for " + r.user)
			}
		case "MAIL":
			r.mu.Lock()
			refusal := r.refusal
			r.mu.Unlock()
			if refusal != "" {
				say(refusal)
			} else {
				say("250 ok")
			}
		case "DATA":
			say("354 go on")
			var b strings.Builder
			for {
				l, err := br.ReadString('\n')
				if err != nil || l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			r.mu.Lock()
			r.mail = b.String()
			r.mu.Unlock()
			say("250 ok")
		case "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

// mailbox is an IMAP server over TLS with one empty mailbox.
func mailbox(t *testing.T, conf *tls.Config) int {
	mem := imapmemserver.New()
	user := imapmemserver.NewUser("ada@example.org", "app-pass")
	if err := user.Create("INBOX", nil); err != nil {
		t.Fatal(err)
	}
	mem.AddUser(user)
	srv := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return mem.NewSession(), nil, nil
		},
		Caps: imap.CapSet{imap.CapIMAP4rev1: {}}, TLSConfig: conf})
	ln, err := tls.Listen("tcp", "127.0.0.1:0", conf)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { srv.Close() })
	return ln.Addr().(*net.TCPAddr).Port
}
