// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
)

type literal struct{ *bytes.Reader }

func (l literal) Size() int64 { return int64(l.Len()) }

func appendMail(t *testing.T, u *imapmemserver.User, raw string) {
	t.Helper()
	raw = strings.ReplaceAll(raw, "\n", "\r\n")
	if _, err := u.Append("INBOX", literal{bytes.NewReader([]byte(raw))}, &imap.AppendOptions{Time: time.Now()}); err != nil {
		t.Fatal(err)
	}
}

const formMail = `From: Website <form@example.org>
To: office@example.org
Subject: Contact form
Date: Mon, 14 Dec 2026 09:00:00 +0000
Content-Type: text/plain; charset=utf-8

Name: Ada Example
Email: ada@example.org
Product: Desk lamp
`

const priceMail = `From: Supplier Example <sales@supplier.example>
To: office@example.org
Subject: Price list
Date: Tue, 15 Dec 2026 09:00:00 +0000
MIME-Version: 1.0
Content-Type: multipart/mixed; boundary=b1

--b1
Content-Type: text/html; charset=utf-8

<p>Hello,</p><p>the new prices are attached.</p>
--b1
Content-Type: text/csv; name=prices.csv
Content-Disposition: attachment; filename=prices.csv

Product,Price
Desk lamp,24.90
Chair,89.00
--b1--
`

// imapServer serves an in-memory mailbox over TLS on 127.0.0.1 to office@example.org with the
// password "app-pass", and gives the connection that reaches it.
func imapServer(t *testing.T) (*imapmemserver.User, map[string]any, Mailbox) {
	t.Helper()
	web := httptest.NewTLSServer(nil)
	t.Cleanup(web.Close)
	mem := imapmemserver.New()
	user := imapmemserver.NewUser("office@example.org", "app-pass")
	if err := user.Create("INBOX", nil); err != nil {
		t.Fatal(err)
	}
	mem.AddUser(user)
	srv := imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return mem.NewSession(), nil, nil
		},
		Caps:      imap.CapSet{imap.CapIMAP4rev1: {}},
		TLSConfig: &tls.Config{Certificates: web.TLS.Certificates},
	})
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: web.TLS.Certificates})
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { srv.Close() })
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	conn := map[string]any{"host": host, "port": port, "username": "office@example.org", "password": "app-pass"}
	pool := x509.NewCertPool()
	pool.AddCert(web.Certificate())
	return user, conn, Mailbox{Dir: t.TempDir(), RootCAs: pool}
}

func TestMailboxReads(t *testing.T) {
	user, conn, m := imapServer(t)
	appendMail(t, user, formMail)
	appendMail(t, user, priceMail)
	ctx := context.Background()
	run := func(action string, in map[string]any) map[string]any {
		t.Helper()
		out, err := m.Invoke(ctx, Call{Action: action, Connection: conn, Input: in})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		return out
	}
	if got := run("folders", nil); got["count"] != 1 {
		t.Errorf("folders: %v", got)
	}
	if got := run("count", map[string]any{"unread": true}); got["count"] != 2 {
		t.Errorf("count: %v", got)
	}
	found := run("find", map[string]any{"from": "supplier"})
	msgs := found["messages"].([]any)
	if len(msgs) != 1 || msgs[0].(map[string]any)["attachments"] != 1 ||
		msgs[0].(map[string]any)["from_email"] != "sales@supplier.example" {
		t.Fatalf("find: %v", found)
	}
	id := msgs[0].(map[string]any)["id"]
	read := run("read", map[string]any{"id": id})
	if !strings.Contains(read["text"].(string), "new prices are attached") || len(read["attachments"].([]any)) != 1 {
		t.Errorf("read: %v", read)
	}
	if got := run("count", map[string]any{"unread": "true"}); got["count"] != 2 {
		t.Errorf("reading marked a message read: %v", got)
	}
	recs := run("records", map[string]any{"subject": "contact"})
	fields := recs["messages"].([]any)[0].(map[string]any)["fields"].(map[string]any)
	if fields["Name"] != "Ada Example" || fields["Product"] != "Desk lamp" {
		t.Errorf("records: %v", fields)
	}
	rows := run("attachment_rows", map[string]any{"id": id, "search": "chair"})
	if rows["total"] != 1 || rows["rows"].([]any)[0].(map[string]any)["values"].(map[string]any)["Price"] != "89.00" {
		t.Errorf("attachment rows: %v", rows)
	}
	conn["no_headings"] = "prices.csv"
	rows = run("attachment_rows", map[string]any{"id": id})
	if rows["total"] != 3 || !reflect.DeepEqual(rows["columns"], []any{"Column A", "Column B"}) {
		t.Errorf("attachment rows without headings: %v", rows)
	}
}

func TestMailboxChangesOnlyWhenAllowed(t *testing.T) {
	user, conn, m := imapServer(t)
	appendMail(t, user, formMail)
	ctx := context.Background()
	found, err := m.Invoke(ctx, Call{Action: "find", Connection: conn})
	if err != nil {
		t.Fatal(err)
	}
	id := found["messages"].([]any)[0].(map[string]any)["id"]
	if _, err := m.Invoke(ctx, Call{Action: "mark_read", Connection: conn, Input: map[string]any{"ids": []any{id}}}); err == nil {
		t.Fatal("a message is marked read on a connection that only reads")
	}
	conn["allow_changes"] = true
	if _, err := m.Invoke(ctx, Call{Action: "mark_read", Connection: conn, Input: map[string]any{"ids": []any{id}}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := m.Invoke(ctx, Call{Action: "count", Connection: conn, Input: map[string]any{"unread": true}}); got["count"] != 0 {
		t.Errorf("after mark read: %v", got)
	}
}

func TestMailboxWatchesNewMail(t *testing.T) {
	user, conn, m := imapServer(t)
	appendMail(t, user, formMail)
	ctx := context.Background()
	first, err := m.Invoke(ctx, Call{Action: "watch_new", Connection: conn})
	if err != nil || first["first_check"] != true || first["found"] != false {
		t.Fatalf("first check: %v %v", first, err)
	}
	appendMail(t, user, priceMail)
	conn["watch_for"] = "supplier"
	next, err := m.Invoke(ctx, Call{Action: "watch_new", Connection: conn})
	if err != nil || next["count"] != 1 {
		t.Fatalf("new mail: %v %v", next, err)
	}
	out, err := m.Test(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	if c := out["counts"].(map[string]any); c["messages"] != 2 {
		t.Errorf("test counts: %v", c)
	}
}
