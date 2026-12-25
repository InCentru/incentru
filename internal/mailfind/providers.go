// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mailfind

import (
	"slices"
	"strings"

	"github.com/InCentru/incentru/internal/i18n"
)

// Provider is a large mail provider and what its own help pages say of mail programs.
type Provider struct {
	Name string
	// Domains are those it gives addresses on, and MX the ends of the mail server names it has
	// people put in the DNS of their own domains.
	Domains, MX []string
	Way         string
	// Send and Read are its servers, without a user name; OwnSend and OwnRead those for people's
	// own domains, where they differ.
	Send, Read, OwnSend, OwnRead *Server
	// ReadLocal says that reading signs in with what is before the @ of the address.
	ReadLocal bool
	Page      string
	Steps     []i18n.Msg
	Note      i18n.Msg
	// OwnNote is the note for people's own domains, where it differs.
	OwnNote i18n.Msg
	// Connection is the connector to use when Way is WayConnection.
	Connection string
}

func overTLS(host string, port int) *Server { return &Server{Host: host, Port: port, Security: "tls"} }

func overSTARTTLS(host string) *Server { return &Server{Host: host, Port: 587, Security: "starttls"} }

// providers are matched in this order.
var providers = []Provider{
	{Name: "Gmail", Domains: []string{"gmail.com", "googlemail.com"}, MX: []string{"google.com", "googlemail.com"},
		Way: WayAppPassword, Send: overTLS("smtp.gmail.com", 465), Read: overTLS("imap.gmail.com", 993),
		Page: "https://myaccount.google.com/apppasswords",
		Steps: []i18n.Msg{
			i18n.F("Turn on 2-Step Verification for your Google account, if it is off."),
			i18n.F("Open Google's page for app passwords and make one called incentru."),
			i18n.F("Copy the 16 letters and paste them here."),
		},
		Note: i18n.F("With a work or school account, the person who manages it may have switched app passwords off.")},
	// AOL's mail runs on Yahoo's servers, under names of its own.
	{Name: "AOL", Domains: []string{"aol.com"}, Way: WayAppPassword,
		Send: overTLS("smtp.aol.com", 465), Read: overTLS("imap.aol.com", 993),
		Page: "https://login.aol.com/myaccount/security",
		Steps: []i18n.Msg{
			i18n.F("Open your account's security page and sign in."),
			i18n.F("Choose to make an app password and call it incentru."),
			i18n.F("Copy it and paste it here."),
		}},
	{Name: "Yahoo Mail", Domains: []string{"yahoo.com", "myyahoo.com", "yahoo.co.uk", "yahoo.fr"},
		MX:  []string{"mail.yahoo.com", "am0.yahoodns.net"},
		Way: WayAppPassword, Send: overTLS("smtp.mail.yahoo.com", 465), Read: overTLS("imap.mail.yahoo.com", 993),
		Page: "https://login.yahoo.com/account/security",
		Steps: []i18n.Msg{
			i18n.F("Open your account's security page and sign in."),
			i18n.F("Choose to make an app password and call it incentru."),
			i18n.F("Copy it and paste it here."),
		}},
	{Name: "iCloud Mail", Domains: []string{"icloud.com", "me.com", "mac.com"}, MX: []string{"mail.icloud.com"},
		Way: WayAppPassword, Send: overSTARTTLS("smtp.mail.me.com"), Read: overTLS("imap.mail.me.com", 993), ReadLocal: true,
		Page: "https://account.apple.com",
		Steps: []i18n.Msg{
			i18n.F("Open your Apple Account page and sign in."),
			i18n.F("Under Sign-In and Security, choose App-Specific Passwords and make one called incentru."),
			i18n.F("Copy it and paste it here."),
		},
		OwnNote: i18n.F("With an address on your own domain, Apple may want your iCloud address to sign in. If the password is refused, set it up by hand with your iCloud address as the user name.")},
	{Name: "Fastmail", Domains: []string{"fastmail.com", "fastmail.fm"}, MX: []string{"messagingengine.com"},
		Way: WayAppPassword, Send: overTLS("smtp.fastmail.com", 465), Read: overTLS("imap.fastmail.com", 993),
		Page: "https://www.fastmail.com/help/articles/360058752854/",
		Steps: []i18n.Msg{
			i18n.F("In Fastmail, open Settings, then Privacy & Security."),
			i18n.F("Choose Manage app passwords and access, then New app password."),
			i18n.F("Copy it and paste it here."),
		},
		Note: i18n.F("The Basic plan does not let mail programs in.")},
	{Name: "Zoho Mail", Domains: []string{"zohomail.com"}, MX: []string{"zoho.com"}, Way: WayPassword,
		Send: overTLS("smtp.zoho.com", 465), Read: overTLS("imap.zoho.com", 993),
		OwnSend: overTLS("smtppro.zoho.com", 465), OwnRead: overTLS("imappro.zoho.com", 993),
		Page: "https://www.zoho.com/mail/help/imap-access.html",
		Note: i18n.F("Reading needs IMAP Access switched on in Zoho Mail's settings. If you sign in with a second step, use an app password.")},
	{Name: "mail.com", Domains: []string{"mail.com"}, Way: WayPassword,
		Send: overSTARTTLS("smtp.mail.com"), Read: overTLS("imap.mail.com", 993),
		Note: i18n.F("mail.com lets programs in on its Premium plan, once you switch on POP3 and IMAP in its settings.")},
	{Name: "GMX", Domains: []string{"gmx.com"}, Way: WayPassword,
		Send: overTLS("mail.gmx.com", 465), Read: overTLS("imap.gmx.com", 993),
		Page: "https://support.gmx.com/pop-imap/toggle.html",
		Note: i18n.F("First switch on access through POP3 and IMAP in the email settings. If you sign in with a second step, use an app password.")},
	{Name: "GMX", Domains: []string{"gmx.net"}, MX: []string{"gmx.net"}, Way: WayPassword,
		Send: overTLS("mail.gmx.net", 465), Read: overTLS("imap.gmx.net", 993),
		Page: "https://hilfe.gmx.net/pop-imap/einschalten.html",
		Note: i18n.F("First switch on access through POP3 and IMAP in the email settings. If you sign in with a second step, use an app password.")},
	{Name: "WEB.DE", Domains: []string{"web.de"}, Way: WayPassword,
		Send: overTLS("smtp.web.de", 465), Read: overTLS("imap.web.de", 993),
		Page: "https://hilfe.web.de/email/einstellungen/pop3-imap-einschalten.html",
		Note: i18n.F("First switch on access through POP3 and IMAP in the email settings. If you sign in with a second step, use an app password.")},
	{Name: "Orange", Domains: []string{"orange.fr", "wanadoo.fr"}, Way: WayPassword,
		Send: overTLS("smtp.orange.fr", 465), Read: overTLS("imap.orange.fr", 993),
		Note: i18n.F("First switch on access for mail programs in the email settings.")},
	{Name: "Free", Domains: []string{"free.fr"}, Way: WayPassword,
		Send: overTLS("smtp.free.fr", 465), Read: overTLS("imap.free.fr", 993)},
	{Name: "Yandex Mail", Domains: []string{"yandex.ru", "yandex.com", "ya.ru"}, MX: []string{"mx.yandex.net"},
		Way: WayAppPassword, Send: overTLS("smtp.yandex.ru", 465), Read: overTLS("imap.yandex.ru", 993),
		Page: "https://yandex.com/support/id/en/authorization/app-passwords",
		Steps: []i18n.Msg{
			i18n.F("In the mail settings, switch on access for mail programs through IMAP."),
			i18n.F("Make an app password for mail, called incentru."),
			i18n.F("Copy it and paste it here."),
		}},
	{Name: "mailbox.org", Domains: []string{"mailbox.org"}, MX: []string{"mailbox.org"}, Way: WayPassword,
		Send: overTLS("smtp.mailbox.org", 465), Read: overTLS("imap.mailbox.org", 993),
		Note: i18n.F("If you sign in to your email with a second step, use an app password.")},
	{Name: "IONOS", MX: []string{"ionos.com"}, Way: WayPassword,
		Send: overTLS("smtp.ionos.com", 465), Read: overTLS("imap.ionos.com", 993)},
	{Name: "IONOS", MX: []string{"ionos.de"}, Way: WayPassword,
		Send: overTLS("smtp.ionos.de", 465), Read: overTLS("imap.ionos.de", 993)},
	{Name: "OVHcloud", MX: []string{"mail.ovh.net"}, Way: WayPassword,
		Send: overTLS("smtp.mail.ovh.net", 465), Read: overTLS("imap.mail.ovh.net", 993)},
	{Name: "Infomaniak", MX: []string{"infomaniak.com", "infomaniak.ch"}, Way: WayAppPassword,
		Send: overTLS("mail.infomaniak.com", 465), Read: overTLS("mail.infomaniak.com", 993),
		Page: "https://config.infomaniak.com/",
		Steps: []i18n.Msg{
			i18n.F("Open your email address in Infomaniak's page and sign in."),
			i18n.F("Add a device, called incentru."),
			i18n.F("Copy its password and paste it here. It is shown only once."),
		}},
	{Name: "Hostinger", MX: []string{"hostinger.com"}, Way: WayPassword,
		Send: overTLS("smtp.hostinger.com", 465), Read: overTLS("imap.hostinger.com", 993)},
	{Name: "Gandi", MX: []string{"mail.gandi.net"}, Way: WayPassword,
		Send: overTLS("mail.gandi.net", 465), Read: overTLS("mail.gandi.net", 993)},
	{Name: "Namecheap Private Email", MX: []string{"privateemail.com"}, Way: WayPassword,
		Send: overTLS("mail.privateemail.com", 465), Read: overTLS("mail.privateemail.com", 993),
		Page: "https://privateemail.com/",
		Note: i18n.F("First switch on third-party apps in the settings of Private Email. If your password is refused, make an app password there.")},
	{Name: "Migadu", MX: []string{"migadu.com"}, Way: WayPassword,
		Send: overTLS("smtp.migadu.com", 465), Read: overTLS("imap.migadu.com", 993)},
	{Name: "Proton Mail", Domains: []string{"proton.me", "protonmail.com", "pm.me"}, MX: []string{"protonmail.ch"},
		Way: WayNone},
	{Name: "Tuta", Domains: []string{"tuta.com", "tutanota.com"}, MX: []string{"tutanota.de"}, Way: WayNone},
	{Name: "Outlook.com", Domains: []string{"outlook.com", "hotmail.com", "live.com", "msn.com"},
		MX: []string{"olc.protection.outlook.com"}, Way: WayNone},
	{Name: "Microsoft 365", MX: []string{"mail.protection.outlook.com", "mx.microsoft"},
		Way: WayConnection, Connection: "microsoft_365"},
}

// under says whether host is name or under it.
func under(host, name string) bool { return host == name || strings.HasSuffix(host, "."+name) }

func byDomain(domain string) *Provider {
	for i := range providers {
		if slices.Contains(providers[i].Domains, domain) {
			return &providers[i]
		}
	}
	return nil
}

func byMX(host string) *Provider {
	for i := range providers {
		if slices.ContainsFunc(providers[i].MX, func(end string) bool { return under(host, end) }) {
			return &providers[i]
		}
	}
	return nil
}

// ByServer is the provider whose mail server host is, nil for a server not in the list.
func ByServer(host string) *Provider {
	for i := range providers {
		p := &providers[i]
		for _, s := range []*Server{p.Send, p.Read, p.OwnSend, p.OwnRead} {
			if s != nil && strings.EqualFold(s.Host, host) {
				return p
			}
		}
	}
	return nil
}

// found is what the provider says of out's address. own says the address is on the person's own
// domain.
func (p *Provider) found(out Found, local string, own bool) Found {
	out.Provider, out.Way, out.Connection = p.Name, p.Way, p.Connection
	out.Page, out.Steps, out.Note = p.Page, p.Steps, p.Note
	if own && p.OwnNote.Key != "" {
		out.Note = p.OwnNote
	}
	give := func(s, forOwn *Server, user string) *Server {
		if own && forOwn != nil {
			s = forOwn
		}
		if s == nil {
			return nil
		}
		c := *s
		c.User = user
		return &c
	}
	out.Send = give(p.Send, p.OwnSend, out.Address)
	user := out.Address
	if p.ReadLocal && !own {
		user = local
	}
	out.Read = give(p.Read, p.OwnRead, user)
	return out
}

// Address is address with its domain in ASCII, or an Error when it is not one.
func Address(address string) (string, error) {
	local, domain, err := split(address)
	if err != nil {
		return "", err
	}
	return local + "@" + domain, nil
}

// Password is password as the server at host takes it: Google shows its app passwords in groups
// of four letters, which are pasted with their spaces.
func Password(host, password string) string {
	if h := strings.ToLower(host); h != "smtp.gmail.com" && h != "imap.gmail.com" {
		return password
	}
	joined := strings.Join(strings.Fields(password), "")
	if len(joined) == 16 {
		return joined
	}
	return password
}
