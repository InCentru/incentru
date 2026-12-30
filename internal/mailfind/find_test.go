// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mailfind

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

// fakeDNS answers from maps: MX by domain, SRV by "service domain". What is absent is not found.
type fakeDNS struct {
	mx  map[string]string
	srv map[string]net.SRV
	err error
}

func (f fakeDNS) LookupMX(_ context.Context, name string) ([]*net.MX, error) {
	if f.err != nil {
		return nil, f.err
	}
	if h := f.mx[strings.TrimSuffix(name, ".")]; h != "" {
		return []*net.MX{{Host: h + ".", Pref: 10}}, nil
	}
	return nil, &net.DNSError{IsNotFound: true}
}

func (f fakeDNS) LookupSRV(_ context.Context, service, _, name string) (string, []*net.SRV, error) {
	if r, ok := f.srv[service+" "+strings.TrimSuffix(name, ".")]; ok {
		return "", []*net.SRV{&r}, nil
	}
	return "", nil, &net.DNSError{IsNotFound: true}
}

// fakeWeb serves pages by "host/path" over TLS, whatever the host, and records what was asked.
type fakeWeb struct {
	pages map[string]string
	mu    sync.Mutex
	asked []string
	refs  []string
}

func (f *fakeWeb) client(t *testing.T) *http.Client {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.asked = append(f.asked, r.Host+r.URL.String())
		f.refs = append(f.refs, r.Referer())
		f.mu.Unlock()
		page, ok := f.pages[r.Host+r.URL.Path]
		if to, sends := strings.CutPrefix(page, "-> "); sends {
			http.Redirect(w, r, to, http.StatusFound)
			return
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(page))
	}))
	t.Cleanup(srv.Close)
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	return &http.Client{Transport: &http.Transport{
		// The test's certificate is for example.com, whatever host is asked.
		TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: "example.com"},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
		}}}
}

// seen returns the addresses asked for so far and their referers. A request that find no longer
// waits for may still be arriving.
func (f *fakeWeb) seen() (asked, refs []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.asked), slices.Clone(f.refs)
}

func find(t *testing.T, dns fakeDNS, web *fakeWeb, address string) Found {
	t.Helper()
	f, err := Finder{Resolver: dns, HTTP: web.client(t)}.Find(context.Background(), address)
	if err != nil {
		t.Fatalf("%s: %v", address, err)
	}
	return f
}

func config(servers string) string {
	return `<?xml version="1.0"?><clientConfig version="1.1"><emailProvider id="x">` + servers + `</emailProvider></clientConfig>`
}

const hosted = `<incomingServer type="pop3"><hostname>pop.mail.example.net</hostname><port>995</port><socketType>SSL</socketType><authentication>password-cleartext</authentication></incomingServer>
<incomingServer type="imap"><hostname>plain.example.net</hostname><port>143</port><socketType>plain</socketType><authentication>password-cleartext</authentication></incomingServer>
<incomingServer type="imap"><hostname>imap.example.net</hostname><port>993</port><socketType>SSL</socketType><username>%EMAILLOCALPART%</username><authentication>password-cleartext</authentication></incomingServer>
<outgoingServer type="smtp"><hostname>smtp.example.net</hostname><port>587</port><socketType>STARTTLS</socketType><username>%EMAILADDRESS%</username><authentication>password-cleartext</authentication></outgoingServer>`

func TestAnAddressOfALargeProvider(t *testing.T) {
	none := &fakeWeb{}
	g := find(t, fakeDNS{}, none, "ada@gmail.com")
	if g.Way != WayAppPassword || g.Send.Host != "smtp.gmail.com" || g.Send.User != "ada@gmail.com" || g.Page == "" || len(g.Steps) == 0 || g.Elsewhere {
		t.Errorf("gmail: %+v", g)
	}
	if g := find(t, fakeDNS{}, none, "ada@icloud.com"); g.Read.User != "ada" || g.Send.User != "ada@icloud.com" || g.Send.Security != "starttls" {
		t.Errorf("icloud: %+v", g)
	}
	if g := find(t, fakeDNS{mx: map[string]string{"example.org": "mx01.mail.icloud.com"}}, none, "ada@example.org"); g.Provider != "iCloud Mail" || g.Read.User != "ada@example.org" || g.Note.Key == "" {
		t.Errorf("own domain at iCloud: %+v", g)
	}
	if g := find(t, fakeDNS{mx: map[string]string{"example.org": "aspmx.l.google.com"}}, none, "ada@Example.org"); g.Provider != "Gmail" || g.Send.User != "ada@example.org" {
		t.Errorf("own domain at Google: %+v", g)
	}
	if g := find(t, fakeDNS{mx: map[string]string{"example.org": "example-org.mail.protection.outlook.com"}}, none, "ada@example.org"); g.Way != WayConnection || g.Connection != "microsoft_365" || g.Send != nil {
		t.Errorf("Microsoft 365: %+v", g)
	}
	if g := find(t, fakeDNS{mx: map[string]string{"hotmail.example": "x.olc.protection.outlook.com"}}, none, "ada@hotmail.example"); g.Way != WayNone {
		t.Errorf("Outlook.com: %+v", g)
	}
	if asked, _ := none.seen(); len(asked) != 0 {
		t.Errorf("asked %v", asked)
	}
}

func TestServersFromSRVRecords(t *testing.T) {
	mx := map[string]string{"example.org": "mx.example.org"}
	g := find(t, fakeDNS{mx: mx, srv: map[string]net.SRV{
		"submissions example.org": {Target: "."},
		// TLS from the start, listed under the name for STARTTLS.
		"submission example.org": {Target: "smtp.example.org.", Port: 465},
		"imap example.org":       {Target: "imap.example.org.", Port: 143}}}, &fakeWeb{}, "ada@example.org")
	if g.Way != WayPassword || g.Send.Host != "smtp.example.org" || g.Send.Security != "tls" || g.Read.Security != "starttls" || g.Elsewhere {
		t.Errorf("%+v %+v %+v", g, g.Send, g.Read)
	}
	g = find(t, fakeDNS{mx: mx, srv: map[string]net.SRV{"submissions example.org": {Target: "smtp.example.net.", Port: 465}}}, &fakeWeb{}, "ada@example.org")
	if !g.Elsewhere || g.Provider != "example.net" || g.Read != nil {
		t.Errorf("elsewhere: %+v", g)
	}
}

func TestServersFromThePublishedConfiguration(t *testing.T) {
	mx := fakeDNS{mx: map[string]string{"example.org": "mx1.example.net"}}
	web := &fakeWeb{pages: map[string]string{"autoconfig.example.org/mail/config-v1.1.xml": config(hosted)}}
	g := find(t, mx, web, "ada@example.org")
	if g.Read.Host != "imap.example.net" || g.Read.User != "ada" || g.Send.Security != "starttls" || g.Send.User != "ada@example.org" || !g.Elsewhere {
		t.Errorf("%+v %+v %+v", g, g.Send, g.Read)
	}

	// The configuration of the mail provider's domain, which is not told the address.
	web = &fakeWeb{pages: map[string]string{"example.net/.well-known/autoconfig/mail/config-v1.1.xml": config(hosted)}}
	if g := find(t, mx, web, "ada@example.org"); g.Send == nil || g.Provider != "example.net" {
		t.Errorf("%+v", g)
	}
	asked, _ := web.seen()
	for _, u := range asked {
		if strings.Contains(u, "example.net") && strings.Contains(u, "ada") {
			t.Errorf("the provider's domain was told the address: %s", u)
		}
	}

	// A redirect does not carry the address along, and one without encryption is not followed.
	web = &fakeWeb{pages: map[string]string{
		"autoconfig.example.org/mail/config-v1.1.xml": "-> https://config.example.net/x.xml", "config.example.net/x.xml": config(hosted)}}
	if g := find(t, mx, web, "ada@example.org"); g.Send == nil {
		t.Errorf("redirect: %+v", g)
	}
	if _, refs := web.seen(); strings.Join(refs, "") != "" {
		t.Errorf("referers: %v", refs)
	}
	web = &fakeWeb{pages: map[string]string{
		"autoconfig.example.org/mail/config-v1.1.xml": "-> http://config.example.net/x.xml", "config.example.net/x.xml": config(hosted)}}
	if g := find(t, mx, web, "ada@example.org"); g.Way != WayUnknown {
		t.Errorf("redirect without encryption: %+v", g)
	}

	oauth := strings.ReplaceAll(hosted, "password-cleartext", "OAuth2")
	web = &fakeWeb{pages: map[string]string{"autoconfig.example.org/mail/config-v1.1.xml": config(oauth)}}
	if g := find(t, mx, web, "ada@example.org"); g.Way != WayNone {
		t.Errorf("OAuth2 only: %+v", g)
	}
}

func TestAddressesThatCannotBeUsed(t *testing.T) {
	for address, words := range map[string]string{
		"ada": "is not an email address", "Ada <ada@example.org>": "is not an email address",
		"ada@localhost": "is not an email address", "ada@nowhere.example": "receives no email"} {
		_, err := Finder{Resolver: fakeDNS{}, HTTP: (&fakeWeb{}).client(t)}.Find(context.Background(), address)
		var e *Error
		if !errors.As(err, &e) || !strings.Contains(err.Error(), words) {
			t.Errorf("%s: %v", address, err)
		}
	}
	_, err := Finder{Resolver: fakeDNS{err: errors.New("offline")}, HTTP: (&fakeWeb{}).client(t)}.Find(context.Background(), "ada@example.org")
	if err == nil || !strings.Contains(err.Error(), "could not be looked up") {
		t.Errorf("offline: %v", err)
	}
}

func TestEveryProviderIsComplete(t *testing.T) {
	for _, p := range providers {
		signsIn := p.Way == WayPassword || p.Way == WayAppPassword
		if signsIn != (p.Send != nil && p.Read != nil) {
			t.Errorf("%s: way %s, servers %v %v", p.Name, p.Way, p.Send, p.Read)
		}
		if p.Way == WayAppPassword && (p.Page == "" || len(p.Steps) < 2) {
			t.Errorf("%s: no page or steps for its app password", p.Name)
		}
	}
	if Password("smtp.gmail.com", "abcd efgh ijkl mnop") != "abcdefghijklmnop" || Password("smtp.example.org", "a b") != "a b" {
		t.Error("only Google's app passwords lose their spaces")
	}
}
