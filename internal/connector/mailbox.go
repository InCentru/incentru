// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	_ "github.com/emersion/go-message/charset" // mail in charsets other than UTF-8
	"github.com/emersion/go-message/mail"
	"golang.org/x/net/html"

	"github.com/InCentru/incentru/internal/i18n"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// Mailbox reads a mailbox over IMAP: folders, counts, messages, the fields of form mail and the
// rows of spreadsheets sent as attachments. Every read opens the folder read-only and leaves
// messages unread. Marking messages read and moving them work only when the connection allows
// changes; nothing is ever deleted. Sending mail is the SMTP connector's work.
type Mailbox struct {
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
	// RootCAs are the authorities the server's certificate must chain to; nil means the system's.
	RootCAs *x509.CertPool
	// Dir is the state directory; empty means the one incentru finds from its environment.
	Dir string
	// Now is the clock; nil means time.Now.
	Now func() time.Time
}

// NewMailbox returns the mailbox connector with the guarded dialer.
func NewMailbox() Mailbox { return Mailbox{Dial: GuardedDial} }

func (Mailbox) Manifest() Manifest { return ManifestOf(builtinModule("mailbox")) }

// Module is the mailbox module.
func (Mailbox) Module() *Module { return builtinModule("mailbox") }

// Reaches returns the mail server's host.
func (Mailbox) Reaches(conn map[string]any) []string { return hosts(str(conn["host"])) }

func (m Mailbox) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

const (
	mailTimeout     = 30 * time.Second
	mailMaxMessage  = 25 << 20
	mailMaxText     = 20_000
	mailMaxRecords  = 200
	mailMaxFormBody = 2 << 20
)

// session is a signed-in connection to the mail server.
type session struct {
	c   *imapclient.Client
	raw net.Conn
}

func (s *session) close() {
	_ = s.c.Logout().Wait()
	_ = s.c.Close()
}

func (m Mailbox) connect(ctx context.Context, conn map[string]any) (*session, error) {
	host := strings.TrimSpace(str(conn["host"]))
	if host == "" {
		return nil, invalidf("the connection needs the incoming mail server, such as imap.example.org")
	}
	security := strings.ToLower(strings.TrimSpace(str(conn["security"])))
	if security == "" {
		security = "tls"
	}
	if security != "tls" && security != "starttls" {
		return nil, invalidf("security must be tls or starttls: incentru doesn't read mail over an unencrypted connection")
	}
	port := num(conn["port"], 0)
	if port <= 0 {
		port = map[string]int{"tls": 993, "starttls": 143}[security]
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	dial := m.Dial
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	dctx, cancel := context.WithTimeout(ctx, mailTimeout)
	defer cancel()
	raw, err := dial(dctx, "tcp", addr)
	if err != nil {
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, NoSideEffects: true,
			Message: fmt.Sprintf("can't reach the mail server %s", addr)}
	}
	deadline := time.Now().Add(5 * time.Minute)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = raw.SetDeadline(deadline)
	tc := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12, RootCAs: m.RootCAs}
	var c *imapclient.Client
	if security == "tls" {
		t := tls.Client(raw, tc)
		if err := t.HandshakeContext(dctx); err != nil {
			raw.Close()
			return nil, mailTLSFailure(host, err)
		}
		c = imapclient.New(t, &imapclient.Options{})
	} else {
		c, err = imapclient.NewStartTLS(raw, &imapclient.Options{TLSConfig: tc})
		if err != nil {
			raw.Close()
			return nil, mailTLSFailure(host, err)
		}
	}
	if err := c.WaitGreeting(); err != nil {
		c.Close()
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, NoSideEffects: true,
			Message: fmt.Sprintf("the mail server %s didn't answer as an IMAP server", addr)}
	}
	if err := c.Login(str(conn["username"]), str(conn["password"])).Wait(); err != nil {
		c.Close()
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED, NoSideEffects: true,
			Message: "the mail server refused the user name or password. Many mail services need an app password for programs like incentru"}
	}
	return &session{c: c, raw: raw}, nil
}

func mailTLSFailure(host string, err error) error {
	var cv *tls.CertificateVerificationError
	if errors.As(err, &cv) {
		return &Error{Code: agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, NoSideEffects: true,
			Message: fmt.Sprintf("the mail server's certificate is not trusted for %s", host)}
	}
	return &Error{Code: agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, NoSideEffects: true,
		Message: fmt.Sprintf("can't make an encrypted connection to %s: check the port and the security setting", host)}
}

// folderOf is the input's folder, or the connection's, or INBOX.
func folderOf(conn, in map[string]any) string {
	if f := strings.TrimSpace(str(in["folder"])); f != "" {
		return f
	}
	if f := strings.TrimSpace(str(conn["folder"])); f != "" {
		return f
	}
	return "INBOX"
}

// examine opens a folder read-only.
func (s *session) examine(folder string) (*imap.SelectData, error) {
	d, err := s.c.Select(folder, &imap.SelectOptions{ReadOnly: true}).Wait()
	if err != nil {
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_NOT_FOUND, NoSideEffects: true,
			Message: fmt.Sprintf("there is no folder called %s in the mailbox", folder)}
	}
	return d, nil
}

// msgID is a message's id: the folder's UID validity and the message's UID.
func msgID(validity uint32, uid imap.UID) string { return fmt.Sprintf("%d.%d", validity, uid) }

// parseIDs reads message ids, checking each belongs to the folder as it is now.
func parseIDs(v any, validity uint32) ([]imap.UID, error) {
	var out []imap.UID
	for _, raw := range addressList(v) {
		a, b, ok := strings.Cut(raw, ".")
		va, err1 := strconv.ParseUint(a, 10, 32)
		u, err2 := strconv.ParseUint(b, 10, 32)
		if !ok || err1 != nil || err2 != nil || u == 0 {
			return nil, invalidf("%q is not a message id from this mailbox", raw)
		}
		if uint32(va) != validity {
			return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_CONFLICT, NoSideEffects: true,
				Message: "the folder changed since the messages were found: find the messages again"}
		}
		out = append(out, imap.UID(u))
	}
	if len(out) == 0 {
		return nil, invalidf("say which messages, by their id")
	}
	return out, nil
}

// criteria is the search an input's filter asks for.
func (m Mailbox) criteria(in map[string]any) (*imap.SearchCriteria, error) {
	c := &imap.SearchCriteria{}
	for key, header := range map[string]string{"from": "From", "to": "To", "subject": "Subject"} {
		if v := strings.TrimSpace(str(in[key])); v != "" {
			c.Header = append(c.Header, imap.SearchCriteriaHeaderField{Key: header, Value: v})
		}
	}
	day := func(key string) (time.Time, error) {
		v := strings.TrimSpace(str(in[key]))
		if v == "" {
			return time.Time{}, nil
		}
		t, err := time.Parse("2006-01-02", v[:min(len(v), 10)])
		if err != nil {
			return time.Time{}, invalidf("%s must be a date like 2026-03-31", key)
		}
		return t, nil
	}
	var err error
	if c.Since, err = day("since"); err != nil {
		return nil, err
	}
	if c.Before, err = day("before"); err != nil {
		return nil, err
	}
	if d := num(in["days"], 0); d > 0 {
		since := m.now().AddDate(0, 0, -d)
		if c.Since.IsZero() || since.After(c.Since) {
			c.Since = since
		}
	}
	if yes(in["unread"]) {
		c.NotFlag = []imap.Flag{imap.FlagSeen}
	}
	return c, nil
}

// search finds the UIDs of the messages the input asks for in the examined folder, lowest first.
func (s *session) search(c *imap.SearchCriteria) ([]imap.UID, error) {
	d, err := s.c.UIDSearch(c, nil).Wait()
	if err != nil {
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMANENT, NoSideEffects: true,
			Message: fmt.Sprintf("the mail server couldn't search: %v", err)}
	}
	uids := d.AllUIDs()
	sort.Slice(uids, func(i, j int) bool { return uids[i] < uids[j] })
	return uids, nil
}

// fetchHeads reads what the message list shows of each message: never a body.
func (s *session) fetchHeads(uids []imap.UID) ([]*imapclient.FetchMessageBuffer, error) {
	if len(uids) == 0 {
		return nil, nil
	}
	msgs, err := s.c.Fetch(imap.UIDSetNum(uids...), &imap.FetchOptions{UID: true, Envelope: true, Flags: true,
		RFC822Size: true, InternalDate: true, BodyStructure: &imap.FetchItemBodyStructure{Extended: true}}).Collect()
	if err != nil {
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMANENT, NoSideEffects: true,
			Message: fmt.Sprintf("the mail server couldn't give the messages: %v", err)}
	}
	sort.Slice(msgs, func(i, j int) bool { return msgs[i].UID > msgs[j].UID })
	return msgs, nil
}

func addrEmail(a imap.Address) string {
	if a.Host == "" {
		return strings.ToLower(a.Mailbox)
	}
	return strings.ToLower(a.Mailbox + "@" + a.Host)
}

func addrList(as []imap.Address) string {
	var out []string
	for _, a := range as {
		out = append(out, addrEmail(a))
	}
	return strings.Join(out, ", ")
}

func unread(flags []imap.Flag) bool {
	for _, f := range flags {
		if f == imap.FlagSeen {
			return false
		}
	}
	return true
}

// attachmentsOf lists the parts of a message that are attachments.
func attachmentsOf(bs imap.BodyStructure) []map[string]any {
	var out []map[string]any
	if bs == nil {
		return out
	}
	bs.Walk(func(_ []int, part imap.BodyStructure) bool {
		single, ok := part.(*imap.BodyStructureSinglePart)
		if !ok {
			return true
		}
		name := single.Filename()
		disp := single.Disposition()
		if name == "" && (disp == nil || !strings.EqualFold(disp.Value, "attachment")) {
			return true
		}
		out = append(out, map[string]any{"name": name, "type": strings.ToLower(single.MediaType()), "size": int64(single.Size)})
		return true
	})
	return out
}

func (m Mailbox) messageRow(validity uint32, msg *imapclient.FetchMessageBuffer) map[string]any {
	r := map[string]any{"id": msgID(validity, msg.UID), "size": msg.RFC822Size, "unread": unread(msg.Flags),
		"attachments": len(attachmentsOf(msg.BodyStructure))}
	date := msg.InternalDate
	if e := msg.Envelope; e != nil {
		if !e.Date.IsZero() {
			date = e.Date
		}
		r["subject"] = e.Subject
		if len(e.From) > 0 {
			r["from"], r["from_email"] = e.From[0].Name, addrEmail(e.From[0])
		}
		r["to"] = addrList(e.To)
	}
	r["date"] = date.UTC().Format(time.RFC3339)
	return r
}

func (m Mailbox) Invoke(ctx context.Context, call Call) (map[string]any, error) {
	in := call.Input
	if in == nil {
		in = map[string]any{}
	}
	conn := call.Connection
	switch call.Action {
	case "folders", "count", "find", "read", "records", "attachment_rows", "watch_new":
	case "mark_read", "move":
		if !yes(conn["allow_changes"]) {
			return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_LOCAL_POLICY, NoSideEffects: true,
				Message: "this connection only reads mail: to let incentru mark messages read or move them, turn on Allow changes in the connection's settings"}
		}
	default:
		return nil, invalidf("unknown action %q", call.Action)
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	s, err := m.connect(ctx, conn)
	if err != nil {
		return nil, err
	}
	defer s.close()
	if call.Action == "folders" {
		return m.folders(s)
	}
	folder := folderOf(conn, in)
	sel, err := s.examine(folder)
	if err != nil {
		return nil, err
	}
	switch call.Action {
	case "count":
		return m.count(s, folder, in)
	case "find":
		return m.find(s, sel, folder, in)
	case "read":
		return m.read(s, sel, in)
	case "records":
		return m.records(s, sel, folder, in)
	case "attachment_rows":
		return m.attachmentRows(s, sel, in)
	case "watch_new":
		return m.watchNew(s, sel, conn, folder)
	}
	return m.change(s, sel, call.Action, folder, in)
}

func (m Mailbox) folders(s *session) (map[string]any, error) {
	list, err := s.c.List("", "*", nil).Collect()
	if err != nil {
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMANENT, NoSideEffects: true,
			Message: fmt.Sprintf("the mail server couldn't list its folders: %v", err)}
	}
	var rows []any
	total, unseen := 0, 0
	for _, l := range list {
		if len(rows) >= 200 {
			break
		}
		noSelect := false
		for _, a := range l.Attrs {
			noSelect = noSelect || a == imap.MailboxAttrNoSelect || a == imap.MailboxAttrNonExistent
		}
		if noSelect {
			continue
		}
		row := map[string]any{"folder": l.Mailbox}
		if st, err := s.c.Status(l.Mailbox, &imap.StatusOptions{NumMessages: true, NumUnseen: true}).Wait(); err == nil {
			if st.NumMessages != nil {
				row["messages"] = int(*st.NumMessages)
				total += int(*st.NumMessages)
			}
			if st.NumUnseen != nil {
				row["unread"] = int(*st.NumUnseen)
				unseen += int(*st.NumUnseen)
			}
		}
		rows = append(rows, row)
	}
	return map[string]any{"folders": orEmpty(rows), "count": len(rows), "says": []any{
		fmt.Sprintf("%s, %s, %d unread.", plural(len(rows), "folder", "folders"), plural(total, "message", "messages"), unseen)}}, nil
}

func (m Mailbox) count(s *session, folder string, in map[string]any) (map[string]any, error) {
	c, err := m.criteria(in)
	if err != nil {
		return nil, err
	}
	uids, err := s.search(c)
	if err != nil {
		return nil, err
	}
	return map[string]any{"folder": folder, "count": len(uids),
		"says": []any{fmt.Sprintf("%s match in %s.", plural(len(uids), "message", "messages"), folder)}}, nil
}

// newest keeps the last limit UIDs, the newest messages, and says whether there were more.
func newest(uids []imap.UID, limit int) ([]imap.UID, bool) {
	if len(uids) <= limit {
		return uids, false
	}
	return uids[len(uids)-limit:], true
}

func (m Mailbox) find(s *session, sel *imap.SelectData, folder string, in map[string]any) (map[string]any, error) {
	c, err := m.criteria(in)
	if err != nil {
		return nil, err
	}
	uids, err := s.search(c)
	if err != nil {
		return nil, err
	}
	limit := min(max(num(in["limit"], 25), 1), 1000)
	picked, more := newest(uids, limit)
	msgs, err := s.fetchHeads(picked)
	if err != nil {
		return nil, err
	}
	rows := make([]any, len(msgs))
	for i, msg := range msgs {
		rows[i] = m.messageRow(sel.UIDValidity, msg)
	}
	return map[string]any{"folder": folder, "messages": rows, "count": len(uids), "more": more,
		"says": []any{fmt.Sprintf("%s match in %s.", plural(len(uids), "message", "messages"), folder)}}, nil
}

// fetchWhole reads a whole message without marking it read.
func (s *session) fetchWhole(uid imap.UID) (*imapclient.FetchMessageBuffer, []byte, error) {
	section := &imap.FetchItemBodySection{Peek: true}
	msgs, err := s.c.Fetch(imap.UIDSetNum(uid), &imap.FetchOptions{UID: true, Envelope: true, Flags: true,
		RFC822Size: true, InternalDate: true, BodyStructure: &imap.FetchItemBodyStructure{Extended: true},
		BodySection: []*imap.FetchItemBodySection{section}}).Collect()
	if err != nil || len(msgs) == 0 {
		return nil, nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_NOT_FOUND, NoSideEffects: true,
			Message: "there is no such message in the folder"}
	}
	return msgs[0], msgs[0].FindBodySection(section), nil
}

// oneID reads the input's message id.
func oneID(in map[string]any, sel *imap.SelectData) (imap.UID, error) {
	ids, err := parseIDs(in["id"], sel.UIDValidity)
	if err != nil {
		return 0, err
	}
	return ids[0], nil
}

// mailParts reads a message's text, as plain text, and its attachments with their content.
type mailAttachment struct {
	Name, Type string
	Body       []byte
}

func mailParts(raw []byte) (string, []mailAttachment) {
	r, err := mail.CreateReader(bytes.NewReader(raw))
	if err != nil {
		return "", nil
	}
	var plainText, htmlText string
	var atts []mailAttachment
	for {
		p, err := r.NextPart()
		if err != nil {
			break
		}
		switch h := p.Header.(type) {
		case *mail.InlineHeader:
			ct, _, _ := h.ContentType()
			b, _ := io.ReadAll(io.LimitReader(p.Body, mailMaxMessage))
			switch {
			case ct == "text/plain" && plainText == "":
				plainText = string(b)
			case ct == "text/html" && htmlText == "":
				htmlText = htmlMailText(b)
			}
		case *mail.AttachmentHeader:
			name, _ := h.Filename()
			ct, _, _ := h.ContentType()
			b, _ := io.ReadAll(io.LimitReader(p.Body, mailMaxMessage))
			atts = append(atts, mailAttachment{Name: name, Type: ct, Body: b})
		}
	}
	text := plainText
	if strings.TrimSpace(text) == "" {
		text = htmlText
	}
	return strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n")), atts
}

// htmlMailText is the text of an HTML message, a line for each paragraph, row or line break.
func htmlMailText(body []byte) string {
	var b strings.Builder
	skip := 0
	z := html.NewTokenizer(bytes.NewReader(body))
	for {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			var lines []string
			for _, l := range strings.Split(b.String(), "\n") {
				if l = strings.Join(strings.Fields(l), " "); l != "" {
					lines = append(lines, l)
				}
			}
			return strings.Join(lines, "\n")
		case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken:
			n, _ := z.TagName()
			name := string(n)
			if hiddenTag(name) {
				if tt == html.StartTagToken {
					skip++
				} else if tt == html.EndTagToken && skip > 0 {
					skip--
				}
			}
			switch name {
			case "br", "p", "div", "tr", "li", "h1", "h2", "h3", "h4", "table":
				b.WriteByte('\n')
			case "td", "th":
				b.WriteByte(' ')
			}
		case html.TextToken:
			if skip == 0 {
				b.Write(z.Text())
			}
		}
	}
}

func cutText(s string, n int) (string, bool) {
	if utf8.RuneCountInString(s) <= n {
		return s, false
	}
	r := []rune(s)
	return string(r[:n]) + "…", true
}

func (m Mailbox) read(s *session, sel *imap.SelectData, in map[string]any) (map[string]any, error) {
	uid, err := oneID(in, sel)
	if err != nil {
		return nil, err
	}
	msg, raw, err := s.fetchWhole(uid)
	if err != nil {
		return nil, err
	}
	out := m.messageRow(sel.UIDValidity, msg)
	if msg.Envelope != nil {
		out["cc"] = addrList(msg.Envelope.Cc)
	}
	text, atts := mailParts(raw)
	text, cut := cutText(text, mailMaxText)
	out["text"], out["text_cut"] = text, cut
	list := make([]any, len(atts))
	for i, a := range atts {
		list[i] = map[string]any{"name": a.Name, "type": a.Type, "size": len(a.Body)}
	}
	out["attachments"] = list
	return out, nil
}

// formLine is a "Key: value" line of form mail.
var formLine = regexp.MustCompile(`^\s*([\p{L}][\p{L}\p{N} ._'/()-]{0,48}?)\s*[:=]\s*(.+?)\s*$`)

// formFields reads the "Key: value" lines of a message's text.
func formFields(text string) map[string]any {
	out := map[string]any{}
	for _, l := range strings.Split(text, "\n") {
		mm := formLine.FindStringSubmatch(l)
		if mm == nil || len(strings.Fields(mm[1])) > 5 || strings.HasPrefix(strings.ToLower(mm[2]), "//") {
			continue
		}
		if _, seen := out[mm[1]]; !seen {
			out[mm[1]] = mm[2]
		}
	}
	return out
}

func (m Mailbox) records(s *session, sel *imap.SelectData, folder string, in map[string]any) (map[string]any, error) {
	c, err := m.criteria(in)
	if err != nil {
		return nil, err
	}
	uids, err := s.search(c)
	if err != nil {
		return nil, err
	}
	picked, more := newest(uids, min(max(num(in["limit"], 50), 1), mailMaxRecords))
	heads, err := s.fetchHeads(picked)
	if err != nil {
		return nil, err
	}
	var rows []any
	for _, h := range heads {
		row := m.messageRow(sel.UIDValidity, h)
		fields := map[string]any{}
		if h.RFC822Size <= mailMaxFormBody {
			if _, raw, err := s.fetchWhole(h.UID); err == nil {
				text, _ := mailParts(raw)
				fields = formFields(text)
			}
		}
		row["fields"] = fields
		rows = append(rows, row)
	}
	return map[string]any{"folder": folder, "messages": orEmpty(rows), "count": len(rows), "more": more,
		"says": []any{fmt.Sprintf("%s read in %s.", plural(len(rows), "message", "messages"), folder)}}, nil
}

func (m Mailbox) attachmentRows(s *session, sel *imap.SelectData, in map[string]any) (map[string]any, error) {
	uid, err := oneID(in, sel)
	if err != nil {
		return nil, err
	}
	msg, raw, err := s.fetchWhole(uid)
	if err != nil {
		return nil, err
	}
	if msg.RFC822Size > mailMaxMessage {
		return nil, invalidf("the message is larger than %s, which is more than incentru reads", sizeText(mailMaxMessage))
	}
	_, atts := mailParts(raw)
	want := strings.TrimSpace(str(in["attachment"]))
	for _, a := range atts {
		if want != "" && !strings.EqualFold(a.Name, want) {
			continue
		}
		if tableKind(a.Name) == "" {
			if want != "" {
				return nil, errOldSpreadsheet(a.Name)
			}
			continue
		}
		ts, err := readTables(a.Name, a.Body)
		if err != nil {
			return nil, err
		}
		t, err := pickSheet(ts, str(in["sheet"]))
		if err != nil {
			return nil, err
		}
		out := tableRows(t, in)
		out["attachment"] = a.Name
		out["says"] = []any{fmt.Sprintf("%s of %d match.", plural(out["total"].(int), "row", "rows"), len(t.Rows))}
		return out, nil
	}
	return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_NOT_FOUND, NoSideEffects: true,
		Message: "the message has no CSV or Excel attachment"}
}

func (m Mailbox) change(s *session, sel *imap.SelectData, action, folder string, in map[string]any) (map[string]any, error) {
	uids, err := parseIDs(in["ids"], sel.UIDValidity)
	if err != nil {
		return nil, err
	}
	to := strings.TrimSpace(str(in["to"]))
	if action == "move" {
		if to == "" {
			return nil, invalidf("say which folder to move the messages to")
		}
		if !s.c.Caps().Has(imap.CapMove) {
			return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMANENT, NoSideEffects: true,
				Message: "this mail server can't move messages in one step, so incentru doesn't move them"}
		}
	}
	d, err := s.c.Select(folder, nil).Wait()
	if err != nil {
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED, NoSideEffects: true,
			Message: fmt.Sprintf("the mail server doesn't let incentru change %s", folder)}
	}
	if d.UIDValidity != sel.UIDValidity {
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_CONFLICT, NoSideEffects: true,
			Message: "the folder changed since the messages were found: find the messages again"}
	}
	set := imap.UIDSetNum(uids...)
	if action == "mark_read" {
		if err := s.c.Store(set, &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagSeen}}, nil).Close(); err != nil {
			return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMANENT, Message: fmt.Sprintf("the mail server couldn't mark the messages read: %v", err)}
		}
		return map[string]any{"count": len(uids), "says": []any{fmt.Sprintf("Marked %s read.", plural(len(uids), "message", "messages"))}}, nil
	}
	if _, err := s.c.Move(set, to).Wait(); err != nil {
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMANENT, Message: fmt.Sprintf("the mail server couldn't move the messages to %s: %v", to, err)}
	}
	return map[string]any{"count": len(uids), "says": []any{fmt.Sprintf("Moved %s to %s.", plural(len(uids), "message", "messages"), to)}}, nil
}

// mailSeen is what the new-mail watch remembers of a folder: the highest UID it has seen, valid
// while the folder's UID validity is the same.
type mailSeen struct {
	Validity uint32 `json:"validity"`
	High     uint32 `json:"high"`
}

func (m Mailbox) watchNew(s *session, sel *imap.SelectData, conn map[string]any, folder string) (map[string]any, error) {
	key := strings.ToLower(str(conn["host"])) + "\x00" + str(conn["username"]) + "\x00" + folder
	var mem mailSeen
	recallJSON(m.Dir, "mailbox", key, &mem)
	uids, err := s.search(&imap.SearchCriteria{})
	if err != nil {
		return nil, err
	}
	var high uint32
	if len(uids) > 0 {
		high = uint32(uids[len(uids)-1])
	}
	first := mem.Validity == 0 || mem.Validity != sel.UIDValidity
	var fresh []imap.UID
	if !first {
		for _, u := range uids {
			if uint32(u) > mem.High {
				fresh = append(fresh, u)
			}
		}
	}
	if !first && mem.High > high {
		high = mem.High
	}
	if err := rememberJSON(m.Dir, "mailbox", key, mailSeen{Validity: sel.UIDValidity, High: high}); err != nil {
		return nil, err
	}
	out := map[string]any{"folder": folder}
	if first {
		out["first_check"], out["found"], out["count"], out["items"] = true, false, 0, []any{}
		out["says"] = []any{fmt.Sprintf("First check of %s: %s noted.", folder, plural(len(uids), "message", "messages"))}
		return out, nil
	}
	fresh, _ = newest(fresh, 200)
	heads, err := s.fetchHeads(fresh)
	if err != nil {
		return nil, err
	}
	words := columnList(conn["watch_for"])
	var items []any
	for _, h := range heads {
		row := m.messageRow(sel.UIDValidity, h)
		if len(words) > 0 && !mentions(row, words) {
			continue
		}
		items = append(items, row)
	}
	out["found"], out["count"], out["items"] = len(items) > 0, len(items), orEmpty(items)
	out["says"] = []any{fmt.Sprintf("%s in %s since the last check.", plural(len(items), "new message", "new messages"), folder)}
	return out, nil
}

// mentions says whether a message's sender or subject holds one of words.
func mentions(row map[string]any, words []string) bool {
	hay := strings.ToLower(str(row["from"]) + " " + str(row["from_email"]) + " " + str(row["subject"]))
	for _, w := range words {
		if w = strings.ToLower(strings.TrimSpace(w)); w != "" && strings.Contains(hay, w) {
			return true
		}
	}
	return false
}

// Test signs in and opens the folder read-only.
func (m Mailbox) Test(ctx context.Context, conn map[string]any) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	s, err := m.connect(ctx, conn)
	if err != nil {
		return nil, err
	}
	defer s.close()
	folder := folderOf(conn, nil)
	var unseen uint32
	if st, err := s.c.Status(folder, &imap.StatusOptions{NumUnseen: true}).Wait(); err == nil && st.NumUnseen != nil {
		unseen = *st.NumUnseen
	}
	sel, err := s.examine(folder)
	if err != nil {
		return nil, err
	}
	checks := []any{
		check("signed_in", "Signed in", ""),
		check("folder", fmt.Sprintf("%s in %s, %d unread", plural(int(sel.NumMessages), "message", "messages"), folder, unseen), ""),
	}
	if yes(conn["allow_changes"]) {
		checks = append(checks, check("changes", "May mark read and move", "Nothing is ever deleted."))
	} else {
		checks = append(checks, check("changes", "Reads only: incentru changes nothing", ""))
	}
	return withChecks(map[string]any{"ok": true}, checks, map[string]any{"messages": int(sel.NumMessages), "unread": int(unseen)}), nil
}

// PreviewPlan shows how many messages a change touches.
func (Mailbox) PreviewPlan(action string, input map[string]any) *PreviewPlan {
	if action != "mark_read" && action != "move" {
		return nil
	}
	n := len(addressList(input["ids"]))
	plan := &PreviewPlan{Undo: UndoYes}
	rows := []PreviewRow{Row(i18n.F("Messages"), i18n.V(strconv.Itoa(n)))}
	if action == "mark_read" {
		plan.SetUndo(i18n.F("Mark them unread again in your mail program."))
		rows = append(rows, Row(i18n.F("Change"), i18n.F("Marked read")))
	} else {
		plan.SetUndo(i18n.F("Move them back in your mail program."))
		rows = append(rows, Row(i18n.F("Move to"), i18n.V(str(input["to"]))))
	}
	plan.Build = func(map[string]any) (string, []PreviewRow, error) { return "", rows, nil }
	return plan
}
