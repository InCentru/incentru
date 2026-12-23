// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/i18n"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// SMTP sends mail through the connection's relay. Recipients, subject and body come from the run
// and may not contain line breaks where a header is built from them. Failures are reported without
// the relay's own words, which can repeat the login.
type SMTP struct {
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
	// RootCAs are the authorities a relay's certificate must chain to; nil means the system's.
	RootCAs *x509.CertPool
}

// NewSMTP returns the SMTP connector with the guarded dialer.
func NewSMTP() SMTP {
	return SMTP{Dial: GuardedDial}
}

func (SMTP) Manifest() Manifest { return ManifestOf(builtinModule("smtp")) }

// Module is the smtp module.
func (SMTP) Module() *Module { return builtinModule("smtp") }

const smtpTimeout = 30 * time.Second

func recipients(v any, field string) ([]string, error) {
	list, ok := strings_(v)
	if !ok {
		return nil, invalidf("'%s' must be a string or a list of strings", field)
	}
	var out []string
	for _, a := range list {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		if strings.ContainsAny(a, "\r\n") {
			return nil, invalidf("a '%s' address contains a line break", field)
		}
		if _, err := mail.ParseAddress(a); err != nil {
			return nil, invalidf("'%s' holds an address that is not one: %q", field, a)
		}
		out = append(out, a)
	}
	return out, nil
}

func headerValue(v any, field string) (string, error) {
	s := fmt.Sprint(v)
	if v == nil {
		s = ""
	}
	if strings.ContainsAny(s, "\r\n") {
		return "", invalidf("'%s' contains a line break", field)
	}
	return s, nil
}

func qp(s string) string {
	var b bytes.Buffer
	w := quotedprintable.NewWriter(&b)
	_, _ = w.Write([]byte(s))
	_ = w.Close()
	return b.String()
}

func boundaryString() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return "incentru-" + hex.EncodeToString(b)
}

// message builds the mail and its envelope recipients.
func message(conn, in map[string]any) ([]byte, string, []string, error) {
	to, err := recipients(in["to"], "to")
	if err != nil {
		return nil, "", nil, err
	}
	if len(to) == 0 {
		return nil, "", nil, invalidf("'to' is required (at least one recipient)")
	}
	cc, err := recipients(in["cc"], "cc")
	if err != nil {
		return nil, "", nil, err
	}
	from, err := headerValue(conn["from_address"], "from_address")
	if err != nil || from == "" {
		return nil, "", nil, invalidf("the connection needs a from_address")
	}
	sender, err := mail.ParseAddress(from)
	if err != nil {
		return nil, "", nil, invalidf("the connection's from_address is not an address")
	}
	subject, err := headerValue(in["subject"], "subject")
	if err != nil {
		return nil, "", nil, err
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\n", from, strings.Join(to, ", "))
	if len(cc) > 0 {
		fmt.Fprintf(&b, "Cc: %s\r\n", strings.Join(cc, ", "))
	}
	fmt.Fprintf(&b, "Subject: %s\r\nDate: %s\r\nMIME-Version: 1.0\r\n",
		mime.QEncoding.Encode("utf-8", subject), time.Now().Format(time.RFC1123Z))
	files, err := attachments(in["attachments"])
	if err != nil {
		return nil, "", nil, err
	}
	if len(files) > 0 {
		mixed := boundaryString()
		fmt.Fprintf(&b, "Content-Type: multipart/mixed; boundary=%q\r\n\r\n--%s\r\n", mixed, mixed)
		body(&b, in)
		for _, f := range files {
			fmt.Fprintf(&b, "\r\n--%s\r\nContent-Type: %s\r\nContent-Transfer-Encoding: base64\r\n"+
				"Content-Disposition: attachment; filename=%q\r\n\r\n", mixed, f.kind, mime.QEncoding.Encode("utf-8", f.name))
			enc := base64.StdEncoding.EncodeToString(f.data)
			for len(enc) > 76 {
				b.WriteString(enc[:76] + "\r\n")
				enc = enc[76:]
			}
			b.WriteString(enc + "\r\n")
		}
		fmt.Fprintf(&b, "--%s--\r\n", mixed)
	} else {
		body(&b, in)
	}
	return b.Bytes(), sender.Address, append(to, cc...), nil
}

// body writes the message's text, and its HTML beside it when given, with their headers.
func body(b *bytes.Buffer, in map[string]any) {
	text := str(in["body"])
	if html := str(in["body_html"]); html != "" {
		bound := boundaryString()
		fmt.Fprintf(b, "Content-Type: multipart/alternative; boundary=%q\r\n\r\n", bound)
		for _, part := range []struct{ kind, body string }{{"plain", text}, {"html", html}} {
			fmt.Fprintf(b, "--%s\r\nContent-Type: text/%s; charset=utf-8\r\n"+
				"Content-Transfer-Encoding: quoted-printable\r\n\r\n%s\r\n", bound, part.kind, qp(part.body))
		}
		fmt.Fprintf(b, "--%s--\r\n", bound)
		return
	}
	fmt.Fprintf(b, "Content-Type: text/plain; charset=utf-8\r\n"+
		"Content-Transfer-Encoding: quoted-printable\r\n\r\n%s\r\n", qp(text))
}

// The most files a message may carry, and their size in all.
const (
	maxAttachments     = 5
	maxAttachmentBytes = 10 << 20
)

type attachment struct {
	name, kind string
	data       []byte
}

// attachments reads the files to attach: each {name, content_type, data} with data in base64.
func attachments(v any) ([]attachment, error) {
	list, _ := v.([]any)
	if v != nil && list == nil {
		return nil, invalidf("'attachments' is a list of files")
	}
	if len(list) > maxAttachments {
		return nil, invalidf("a message carries at most %d files", maxAttachments)
	}
	var out []attachment
	total := 0
	for _, x := range list {
		m, _ := x.(map[string]any)
		name, err := headerValue(m["name"], "name")
		if err != nil || name == "" {
			return nil, invalidf("every file to attach needs a name")
		}
		kind, err := headerValue(m["content_type"], "content_type")
		if err != nil {
			return nil, err
		}
		if kind == "" {
			kind = "application/octet-stream"
		}
		if _, _, err := mime.ParseMediaType(kind); err != nil {
			return nil, invalidf("the file %s has a content_type that is not a media type", name)
		}
		data, err := base64.StdEncoding.DecodeString(str(m["data"]))
		if err != nil {
			return nil, invalidf("the file %s: data is not base64", name)
		}
		if total += len(data); total > maxAttachmentBytes {
			return nil, invalidf("the files to attach are larger than %d MB in all", maxAttachmentBytes>>20)
		}
		out = append(out, attachment{name, kind, data})
	}
	return out, nil
}

func envelopeAddress(a string) string {
	if p, err := mail.ParseAddress(a); err == nil {
		return p.Address
	}
	return a
}

// client connects to the relay, secures the connection and logs in.
func (s SMTP) client(ctx context.Context, conn map[string]any) (*smtp.Client, error) {
	host := str(conn["host"])
	if host == "" {
		return nil, invalidf("the connection needs a host")
	}
	port := num(conn["port"], 587)
	security := str(conn["security"])
	switch security {
	case "":
		security = "starttls"
	case "starttls", "tls", "none":
	default:
		return nil, invalidf("security must be starttls, tls or none")
	}
	user := str(conn["username"])
	if user != "" && security == "none" {
		return nil, invalidf("a login needs an encrypted connection: set security to starttls or tls")
	}
	address := net.JoinHostPort(host, strconv.Itoa(port))
	unreachable := &Error{Code: agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, NoSideEffects: true,
		Message: fmt.Sprintf("cannot reach the SMTP relay %s", address)}
	dctx, cancel := context.WithTimeout(ctx, smtpTimeout)
	defer cancel()
	dial := s.Dial
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	raw, err := dial(dctx, "tcp", address)
	if err != nil {
		return nil, unreachable
	}
	// Every read and write stops at the run's deadline, or after smtpTimeout at the latest.
	deadline, _ := dctx.Deadline()
	_ = raw.SetDeadline(deadline)
	tlsConfig := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12, RootCAs: s.RootCAs}
	untrusted := func(err error) bool {
		var cv *tls.CertificateVerificationError
		return errors.As(err, &cv)
	}
	untrustedErr := &Error{Code: agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, NoSideEffects: true,
		Message: fmt.Sprintf("the SMTP relay's certificate is not trusted for %s", host)}
	if security == "tls" {
		tc := tls.Client(raw, tlsConfig)
		if err := tc.HandshakeContext(dctx); err != nil {
			_ = raw.Close()
			if untrusted(err) {
				return nil, untrustedErr
			}
			return nil, unreachable
		}
		raw = tc
	}
	c, err := smtp.NewClient(raw, host)
	if err != nil {
		_ = raw.Close()
		return nil, unreachable
	}
	if security == "starttls" {
		if err := c.StartTLS(tlsConfig); err != nil {
			_ = c.Close()
			if untrusted(err) {
				return nil, untrustedErr
			}
			return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, NoSideEffects: true,
				Message: "the SMTP relay did not complete STARTTLS"}
		}
	}
	if user != "" {
		if err := c.Auth(smtp.PlainAuth("", user, str(conn["password"]), host)); err != nil {
			_ = c.Close()
			return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED, NoSideEffects: true,
				Message: "the SMTP relay refused the login"}
		}
	}
	return c, nil
}

func (s SMTP) Invoke(ctx context.Context, call Call) (map[string]any, error) {
	if call.Action != "send" {
		return nil, invalidf("unknown action %q", call.Action)
	}
	body, from, rcpts, err := message(call.Connection, call.Input)
	if err != nil {
		return nil, err
	}
	c, err := s.client(ctx, call.Connection)
	if err != nil {
		return nil, err
	}
	defer func() { _ = c.Quit() }()
	failed := func(step string) error {
		return Errorf(agentv2.ErrorCode_ERROR_CODE_PERMANENT, "the SMTP relay refused the message (%s)", step)
	}
	if err := c.Mail(from); err != nil {
		return nil, failed("sender")
	}
	for _, r := range rcpts {
		if err := c.Rcpt(envelopeAddress(r)); err != nil {
			return nil, failed("recipient")
		}
	}
	w, err := c.Data()
	if err != nil {
		return nil, failed("data")
	}
	if _, err := w.Write(body); err != nil {
		return nil, failed("data")
	}
	if err := w.Close(); err != nil {
		return nil, failed("data")
	}
	out := make([]any, len(rcpts))
	for i, r := range rcpts {
		out[i] = r
	}
	return map[string]any{"sent": true, "recipients": out}, nil
}

// Test connects, secures the connection and logs in.
func (s SMTP) Test(ctx context.Context, conn map[string]any) (map[string]any, error) {
	c, err := s.client(ctx, conn)
	if err != nil {
		return nil, err
	}
	_ = c.Quit()
	out := map[string]any{"ok": true, "host": str(conn["host"]), "port": num(conn["port"], 587)}
	return withChecks(out, smtpChecks(conn), nil), nil
}

// smtpChecks reports the relay reached and, when a user name is set, the login.
func smtpChecks(conn map[string]any) []any {
	host := i18n.V(net.JoinHostPort(str(conn["host"]), strconv.Itoa(num(conn["port"], 587))))
	var where i18n.Msg
	switch str(conn["security"]) {
	case "", "tls", "starttls":
		where = i18n.F("%s, over an encrypted connection", host)
	default:
		where = i18n.F("%s, without encryption", host)
	}
	checks := []any{checkMsg("reach", i18n.F("Reached the mail server"), where)}
	if user := str(conn["username"]); user != "" {
		checks = append(checks, checkMsg("sign_in", i18n.F("Signed in as %s", i18n.V(user)), i18n.Msg{}))
	}
	return checks
}
