// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"errors"
	"net/smtp"
	"net/textproto"
	"strings"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// MailRefusal is why a mail server let nobody in.
type MailRefusal string

const (
	// MailPassword is a wrong user name or password, or an app password missing where the server
	// does not say so.
	MailPassword MailRefusal = "password"
	// MailAppPassword is a server that takes an app password only.
	MailAppPassword MailRefusal = "app_password"
	// MailNoPasswords is a provider that lets no program sign in with a password.
	MailNoPasswords MailRefusal = "no_passwords"
	// MailSwitchedOff is an account that has mail programs switched off.
	MailSwitchedOff MailRefusal = "switched_off"
	// MailTooMany is a server that wants a pause after too many tries.
	MailTooMany MailRefusal = "too_many"
	// MailOwner is a server the owner of this computer does not let incentru reach.
	MailOwner MailRefusal = "owner"
)

// refusalWords end the message of a refused sign-in. The server's own words can hold the address
// or the login, so they are never passed on.
var refusalWords = []struct {
	why   MailRefusal
	words string
}{
	{MailAppPassword, ": it takes an app password only, not the account's own password"},
	{MailNoPasswords, ": it does not let programs sign in with a password"},
	{MailSwitchedOff, ": mail programs are switched off in the account's settings"},
	{MailTooMany, ": there were too many tries, so it wants a pause"},
}

const ownerRefuses = "this node's owner allows actions to reach listed hosts only"

// MailRefusalOf reads why the sign-in failed from the message of an error of the smtp or mailbox
// connector; empty when the failure was something else.
func MailRefusalOf(message string) MailRefusal {
	if strings.Contains(message, ownerRefuses) {
		return MailOwner
	}
	if !strings.Contains(message, smtpRefused) && !strings.Contains(message, imapRefused) {
		return ""
	}
	for _, r := range refusalWords {
		if strings.Contains(message, r.words) {
			return r.why
		}
	}
	return MailPassword
}

const (
	smtpRefused = "the SMTP relay refused the login"
	imapRefused = "the mail server refused the user name or password"
)

// smtpRefusal is the error of a sign-in the relay refused with err.
func smtpRefusal(err error) error {
	code, text := 0, err.Error()
	var said *textproto.Error
	if errors.As(err, &said) {
		code, text = said.Code, said.Msg
	}
	return &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED, NoSideEffects: true,
		Message: smtpRefused + wordsFor(refusalIn(code, text))}
}

// imapRefusal is the error of a sign-in the mail server refused with err.
func imapRefusal(err error) error {
	words := wordsFor(refusalIn(0, err.Error()))
	if words == "" {
		words = ". Many mail services need an app password for programs like incentru"
	}
	return &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED, NoSideEffects: true, Message: imapRefused + words}
}

func wordsFor(why MailRefusal) string {
	for _, r := range refusalWords {
		if r.why == why {
			return r.words
		}
	}
	return ""
}

// refusalIn reads a server's answer to a sign-in: its reply code (0 when it has none), its
// enhanced status codes and a few words large providers use.
func refusalIn(code int, text string) MailRefusal {
	text = strings.ToLower(text)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(text, w) {
				return true
			}
		}
		return false
	}
	switch {
	case has("application-specific password", "app password", "app-specific password", "application password"),
		code == 534 && has("5.7.9"):
		return MailAppPassword
	case has("not enabled for imap", "enable imap", "imap access is disabled", "imap is disabled", "smtp access is disabled"):
		return MailSwitchedOff
	// Microsoft gives a wrong password the same status code as a sign-in that is not allowed.
	case has("credentials were incorrect"):
		return MailPassword
	case has("5.7.139", "5.7.30", "5.7.14", "basicauthblocked", "basic authentication is disabled"):
		return MailNoPasswords
	case code == 454, code == 421, has("#auth005", "too many", "[limit]"):
		return MailTooMany
	}
	return MailPassword
}

// ownerRefusal is the error of a server the owner's egress list leaves out, nil for another err.
func ownerRefusal(err error) error {
	var refused *EgressRefused
	if !errors.As(err, &refused) {
		return nil
	}
	return &Error{Code: agentv2.ErrorCode_ERROR_CODE_LOCAL_POLICY, NoSideEffects: true, Message: refused.Error()}
}

// smtpAuth signs in with AUTH PLAIN, or with AUTH LOGIN on a server that offers only that. Both
// send the password as it is, so neither runs without encryption.
type smtpAuth struct {
	user, password, host string
	login                bool
	asked                int
}

func (a *smtpAuth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	offers := func(name string) bool {
		for _, m := range server.Auth {
			if strings.EqualFold(m, name) {
				return true
			}
		}
		return false
	}
	if offers("PLAIN") || !offers("LOGIN") {
		return smtp.PlainAuth("", a.user, a.password, a.host).Start(server)
	}
	if !server.TLS {
		return "", nil, errors.New("unencrypted connection")
	}
	if server.Name != a.host {
		return "", nil, errors.New("wrong host name")
	}
	a.login = true
	return "LOGIN", nil, nil
}

// Next answers AUTH LOGIN's two questions, which come in this order: the user name, the password.
func (a *smtpAuth) Next(_ []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	a.asked++
	if a.login && a.asked == 1 {
		return []byte(a.user), nil
	}
	if a.login && a.asked == 2 {
		return []byte(a.password), nil
	}
	return nil, errors.New("unexpected question from the server")
}
