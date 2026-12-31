// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/mailfind"
)

const (
	smtpConnector    = "smtp"
	mailboxConnector = "mailbox"
	// emailName is what the connection that sends the person's mail is called.
	emailName = "email"
)

// FindEmail says which servers the address uses. It asks the DNS and the address's own domain,
// and no other service.
func (o *nodeOps) FindEmail(ctx context.Context, address string) (client.EmailFound, error) {
	none := client.EmailFound{}
	web, err := connector.SignInClient(&connector.Module{}, nil, 15*time.Second)
	if err != nil {
		return none, err
	}
	f, err := mailfind.Finder{Resolver: net.DefaultResolver, HTTP: web}.Find(ctx, address)
	if err != nil {
		var e *mailfind.Error
		if errors.As(err, &e) {
			return none, client.Problemf(http.StatusBadRequest, e.Format, e.Args...)
		}
		return none, err
	}
	_, data, err := o.open()
	if err != nil {
		return none, err
	}
	lang := i18n.From(ctx)
	out := client.EmailFound{Address: f.Address, Way: f.Way, Provider: f.Provider, Send: f.Send, Read: f.Read,
		Elsewhere: f.Elsewhere, Page: f.Page, Note: f.Note.In(lang, nil)}
	for _, s := range f.Steps {
		out.Steps = append(out.Steps, s.In(lang, nil))
	}
	for _, c := range data.Connections {
		switch {
		case c.Connector == smtpConnector && out.Have == "" && sendsAs(c, f.Address):
			out.Have = c.Name
		case c.Connector == mailboxConnector && out.HaveRead == "" && f.Read != nil &&
			same(c.Config["host"], f.Read.Host) && same(c.Config["username"], f.Read.User):
			out.HaveRead = c.Name
		}
	}
	for _, w := range data.Settings.Reaching().Ways {
		out.Told = out.Told || w.Kind == local.ReachEmail && (w.Urgent || w.Rest)
	}
	if f.Way == mailfind.WayConnection {
		if err := o.mailThrough(ctx, data, f.Connection, lang, &out); err != nil {
			return none, err
		}
	}
	return out, nil
}

func same(v any, s string) bool {
	got, _ := v.(string)
	return strings.EqualFold(strings.TrimSpace(got), s)
}

// sendsAs says whether the smtp connection c sends from address.
func sendsAs(c local.Connection, address string) bool {
	from, _ := c.Config["from_address"].(string)
	return same(from, address) || strings.HasSuffix(strings.ToLower(from), "<"+strings.ToLower(address)+">")
}

// mailThrough says how the connector key sends the address's mail: through a connection there is,
// or through one to add. It says nothing when that connector sends no mail.
func (o *nodeOps) mailThrough(ctx context.Context, data local.Data, key, lang string, out *client.EmailFound) error {
	inForce, registry, err := nodeLocks(o.directory, o.locksFile, o.getenv)
	if err != nil {
		return err
	}
	filled := map[string]any{contract.MailFrom: out.Address}
	if m := registry.Module(key); m != nil {
		if !m.SendsMail(filled) {
			return nil
		}
		for _, c := range o.reachCandidates(ctx, lang) {
			for _, have := range data.Connections {
				if have.ID == c.Connection && have.Connector == key && c.Kind == local.ReachEmail {
					out.Through = &c
					return nil
				}
			}
		}
		out.Connect = &client.EmailConnect{Key: key, Name: m.Name, Here: true}
		return nil
	}
	if ix, _ := marketSource(o.directory, o.getenv).Cached(); ix != nil {
		for _, e := range ix.Integrations {
			if e.Key == key && e.SendsMail && e.Latest != "" && (inForce.Connectors == nil || slices.Contains(*inForce.Connectors, key)) {
				out.Connect = &client.EmailConnect{Key: key, Name: e.Name}
			}
		}
	}
	return nil
}

// emailEdits are the connections in asks for: the one that sends and the one that reads, nil for
// what is left out.
func emailEdits(in client.EmailEdit) (send, read *client.ConnectionEdit, err error) {
	if in.Send == nil && in.Read == nil {
		return nil, nil, client.Problemf(http.StatusBadRequest, "Choose sending, reading or both.")
	}
	if in.Password == "" {
		return nil, nil, client.Problemf(http.StatusBadRequest, "Type the password.")
	}
	address, err := mailfind.Address(in.Address)
	if err != nil {
		var e *mailfind.Error
		if errors.As(err, &e) {
			return nil, nil, client.Problemf(http.StatusBadRequest, e.Format, e.Args...)
		}
		return nil, nil, err
	}
	edit := func(key, name string, s *mailfind.Server) *client.ConnectionEdit {
		return &client.ConnectionEdit{Name: name, Connector: key, New: true,
			Set:     map[string]any{"host": s.Host, "port": s.Port, "security": s.Security, "username": s.User},
			Secrets: map[string]string{"password": mailfind.Password(s.Host, in.Password)}}
	}
	for _, s := range []*mailfind.Server{in.Send, in.Read} {
		if s != nil && (s.Host == "" || s.User == "" || s.Security != "tls" && s.Security != "starttls") {
			return nil, nil, client.Problemf(http.StatusBadRequest, "Look the address up again.")
		}
	}
	if in.Send != nil {
		send = edit(smtpConnector, emailName, in.Send)
		send.Set["from_address"] = address
	}
	if in.Read != nil {
		read = edit(mailboxConnector, mailboxConnector, in.Read)
	}
	return send, read, nil
}

// CheckEmail signs in to the servers in names, sending first.
func (o *nodeOps) CheckEmail(ctx context.Context, in client.EmailEdit) (client.EmailChecked, error) {
	none := client.EmailChecked{}
	send, read, err := emailEdits(in)
	if err != nil {
		return none, err
	}
	try := func(e *client.ConnectionEdit) (*client.EmailProblem, error) {
		draft := *e
		draft.Name = "" // the draft's own name, which no system has
		r, err := o.TestDraft(ctx, draft)
		if err != nil || r.Works {
			return nil, err
		}
		host, _ := e.Set["host"].(string)
		return emailProblem(ctx, host, r), nil
	}
	if send != nil {
		if p, err := try(send); p != nil || err != nil {
			return client.EmailChecked{Problem: p}, err
		}
	}
	if read != nil {
		p, err := try(read)
		if send == nil {
			return client.EmailChecked{Problem: p}, err
		}
		if err != nil {
			// Reading may be locked here while sending is not.
			p = &client.EmailProblem{Title: problemWords(ctx, err), Detail: problemDetail(err)}
		}
		return client.EmailChecked{ReadProblem: p}, nil
	}
	return none, nil
}

// problemWords is err in the person's language, when it has words for them.
func problemWords(ctx context.Context, err error) string {
	var p *client.Problem
	if errors.As(err, &p) {
		return p.In(i18n.From(ctx))
	}
	return err.Error()
}

// problemDetail is the technical text behind err, or "".
func problemDetail(err error) string {
	var p *client.Problem
	if errors.As(err, &p) {
		return p.Detail
	}
	return ""
}

// AddEmail saves the connections and sends the test email through the first.
func (o *nodeOps) AddEmail(ctx context.Context, in client.EmailEdit) (client.EmailAdded, error) {
	none := client.EmailAdded{}
	send, read, err := emailEdits(in)
	if err != nil {
		return none, err
	}
	var saved []string
	undo := func() {
		for _, name := range saved {
			if err := o.RemoveConnection(context.WithoutCancel(ctx), name); err != nil {
				o.log.Warn("a connection whose test email failed could not be removed", "error", err)
			}
		}
	}
	save := func(e *client.ConnectionEdit) (client.ConnectionView, error) {
		_, data, err := o.open()
		if err != nil {
			return client.ConnectionView{}, err
		}
		e.Name = freeConnectionName(data, e.Name)
		v, err := o.SaveConnection(ctx, *e)
		if err == nil {
			saved = append(saved, v.Name)
		}
		return v, err
	}
	out := client.EmailAdded{}
	way := client.ReachWay{Kind: local.ReachEmail}
	if send != nil {
		v, err := save(send)
		if err != nil {
			return none, err
		}
		address, _ := send.Set["from_address"].(string)
		way.Connection, way.To, out.Send = v.ID, []string{address}, v.Name
		if err := o.TestReach(ctx, way); err != nil {
			undo()
			return client.EmailAdded{Problem: &client.EmailProblem{
				Title: i18n.Tc(ctx, "The sign-in worked, but the test email could not be sent. Nothing was added."),
				Fix:   problemWords(ctx, err), Detail: problemDetail(err)}}, nil
		}
		out.SentTo = address
	}
	if read != nil {
		v, err := save(read)
		switch {
		case err == nil:
			out.Read = v.Name
		case send == nil:
			return none, err
		default:
			out.ReadProblem = &client.EmailProblem{Title: problemWords(ctx, err), Detail: problemDetail(err)}
		}
	}
	if in.Tell && send != nil {
		_, data, err := o.open()
		if err != nil {
			return out, err
		}
		r := data.Settings.Reaching()
		w := localWay(way)
		w.ReachWhen = local.ReachWhen{Urgent: true, Rest: true}
		r.Ways = append(r.Ways, w)
		// The email works whatever comes of this, and Settings has the same choice.
		if err := o.saveReach(ctx, r); err != nil {
			o.log.Warn("messages could not be turned on for the new email", "error", err)
		} else {
			out.Told = true
		}
	}
	return out, nil
}

// freeConnectionName is name, or name with the first number that makes it free.
func freeConnectionName(data local.Data, name string) string {
	free := name
	for n := 2; data.Find(free) >= 0; n++ {
		free = fmt.Sprintf("%s-%d", name, n)
	}
	return free
}

// emailProblem says in plain words why the sign-in to host failed, and what to do.
func emailProblem(ctx context.Context, host string, r client.TestResult) *client.EmailProblem {
	lang := i18n.From(ctx)
	p := mailfind.ByServer(host)
	who, page, app := host, "", false
	if p != nil {
		who, page, app = p.Name, p.Page, p.Way == mailfind.WayAppPassword
	}
	say := func(page string, title, fix i18n.Msg) *client.EmailProblem {
		return &client.EmailProblem{Title: title.In(lang, nil), Fix: fix.In(lang, nil), Page: page}
	}
	switch connector.MailRefusalOf(r.Message) {
	case connector.MailAppPassword:
		return say(page, i18n.F("%s takes an app password here, not your usual one.", i18n.V(who)),
			i18n.F("Make an app password in your account's security settings and paste it here."))
	case connector.MailNoPasswords:
		return say("", i18n.F("%s does not let programs sign in to this address with a password.", i18n.V(who)),
			i18n.F("Use another address, a chat or your phone. For a work address, the person who manages your email may be able to allow it."))
	case connector.MailSwitchedOff:
		return say(page, i18n.F("Mail programs are switched off for this address."),
			i18n.F("Switch on access for mail programs (IMAP and SMTP) in your email account's settings, then try again."))
	case connector.MailTooMany:
		return say("", i18n.F("%s wants a pause after too many tries.", i18n.V(who)), i18n.F("Wait a few minutes, then try again."))
	case connector.MailOwner:
		return say("", i18n.F("The owner of this computer does not let incentru reach %s.", i18n.V(host)), i18n.Msg{})
	case connector.MailPassword:
		if app {
			return say(page, i18n.F("%s did not accept this password.", i18n.V(who)),
				i18n.F("Your usual password does not work here. Paste the whole app password, or make a new one."))
		}
		return say(page, i18n.F("%s did not accept this password.", i18n.V(who)),
			i18n.F("Check the password. If you sign in to your email with a second step, look for “app password” in its security settings and use one here."))
	}
	fix, detail := explainFailure(ctx, r.Message)
	return &client.EmailProblem{Title: i18n.T(lang, "The mail server %s could not be used.", host), Fix: fix, Detail: detail}
}
