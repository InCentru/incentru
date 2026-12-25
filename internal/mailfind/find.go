// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package mailfind finds the servers that send and read the mail of an address, from the address
// alone. It looks in a built-in list of large providers, then in the domain's own DNS, then at the
// configuration the domain publishes for mail programs. It asks no other service.
package mailfind

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/idna"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/recognise"
)

const (
	// lookTime bounds the whole look, and pageTime one published configuration.
	lookTime = 12 * time.Second
	pageTime = 5 * time.Second
	// maxPage is the most read of a published configuration, and maxRedirects the redirects followed.
	maxPage      = 256 << 10
	maxRedirects = 3
)

// The ways a program can use an address.
const (
	// WayPassword is the address's own password, WayAppPassword one made for programs.
	WayPassword    = "password"
	WayAppPassword = "app_password"
	// WayConnection is a connection to the provider instead of a password.
	WayConnection = "connection"
	// WayNone is a provider that lets no program in with a password.
	WayNone = "none"
	// WayUnknown is an address whose servers were not found.
	WayUnknown = "unknown"
)

// Server is a mail server and how to sign in to it.
type Server struct {
	Host string `json:"host"`
	Port int    `json:"port"`
	// Security is "tls" or "starttls": servers without encryption are never found.
	Security string `json:"security"`
	User     string `json:"user"`
}

// Found is what is known of an address.
type Found struct {
	// Address is the address with its domain in ASCII.
	Address string
	Domain  string
	Way     string
	// Provider is who runs the mail, as people know it: a name from the list, or the servers' domain.
	Provider string
	// Send and Read are nil when that is not offered.
	Send, Read *Server
	// Elsewhere says that a server is on another domain than the address and is not one from the
	// list. DNS can be forged, so the person confirms it before a password goes there.
	Elsewhere bool
	// Page is the provider's page for making an app password or letting programs in, Steps what to
	// do there and Note what else to know.
	Page  string
	Steps []i18n.Msg
	Note  i18n.Msg
	// Connection is the connector to use when Way is WayConnection.
	Connection string
}

// Error is why the address cannot be used, in words for the person.
type Error struct {
	Format string
	Args   []any
}

func (e *Error) Error() string { return fmt.Sprintf(e.Format, e.Args...) }

func bad(format string, a ...any) error { return &Error{Format: format, Args: a} }

// Resolver is the part of net.Resolver a look uses.
type Resolver interface {
	LookupMX(ctx context.Context, name string) ([]*net.MX, error)
	LookupSRV(ctx context.Context, service, proto, name string) (string, []*net.SRV, error)
}

// Finder finds the servers of an address.
type Finder struct {
	Resolver Resolver
	// HTTP reads the published configurations, within the owner's locks.
	HTTP *http.Client
}

// Find says how to send and read the mail of address.
func (f Finder) Find(ctx context.Context, address string) (Found, error) {
	local, domain, err := split(address)
	if err != nil {
		return Found{}, err
	}
	out := Found{Address: local + "@" + domain, Domain: domain}
	if p := byDomain(domain); p != nil {
		return p.found(out, local, false), nil
	}
	ctx, cancel := context.WithTimeout(ctx, lookTime)
	defer cancel()

	mxs, mxErr := f.Resolver.LookupMX(ctx, domain+".")
	slices.SortStableFunc(mxs, func(a, b *net.MX) int { return int(a.Pref) - int(b.Pref) })
	var mxHosts []string
	for _, m := range mxs {
		if h := hostName(m.Host); h != "" {
			mxHosts = append(mxHosts, h)
		}
	}
	for _, h := range mxHosts {
		if p := byMX(h); p != nil {
			return p.found(out, local, true), nil
		}
	}

	// Of what follows, the first that says how to send wins; one that says only how to read is
	// kept in case nothing does.
	var second *Found
	keep := func(g *Found) *Found {
		if g == nil {
			return nil
		}
		if g.Send != nil {
			return g
		}
		if second == nil || (second.Way == WayNone && g.Way != WayNone) {
			second = g
		}
		return nil
	}
	if g := keep(f.srv(ctx, out)); g != nil {
		return *g, nil
	}
	client := f.client(domain)
	defer client.CloseIdleConnections()
	if g := keep(autoconfig(ctx, client, out, local, domain)); g != nil {
		return *g, nil
	}
	if len(mxHosts) > 0 {
		if d := connector.Registrable(mxHosts[0]); d != "" && d != domain {
			if g := keep(autoconfig(ctx, client, out, local, d)); g != nil {
				return *g, nil
			}
		}
	}
	if second != nil {
		return *second, nil
	}
	if len(mxHosts) == 0 {
		var dns *net.DNSError
		if mxErr == nil || errors.As(mxErr, &dns) && dns.IsNotFound {
			return Found{}, bad("%s receives no email. Check what is after the @.", domain)
		}
		return Found{}, bad("The mail servers of %s could not be looked up. Check that this computer is online and try again.", domain)
	}
	out.Way = WayUnknown
	return out, nil
}

// split reads an address into what is before the @ and its domain, in ASCII and lower case.
func split(address string) (local, domain string, err error) {
	address = strings.TrimSpace(address)
	not := bad("%q is not an email address.", address)
	p, err := mail.ParseAddress(address)
	if err != nil || p.Address != address {
		return "", "", not
	}
	at := strings.LastIndexByte(address, '@')
	domain, err = idna.Lookup.ToASCII(address[at+1:])
	if err != nil || !strings.Contains(domain, ".") || net.ParseIP(domain) != nil {
		return "", "", not
	}
	return address[:at], domain, nil
}

// hostName is a host name from DNS or a file, without its last dot; empty when it is not one.
func hostName(s string) string {
	s = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), "."))
	if h, err := idna.Lookup.ToASCII(s); err == nil && strings.Contains(h, ".") && net.ParseIP(h) == nil {
		return h
	}
	return ""
}

// named fills in who runs the mail and whether a server is elsewhere, once the servers are known.
func (f Found) named() *Found {
	home := connector.Registrable(f.Domain)
	for _, s := range []*Server{f.Read, f.Send} {
		if s == nil {
			continue
		}
		at := connector.Registrable(s.Host)
		if at == "" {
			at = s.Host
		}
		f.Provider = at
		f.Elsewhere = f.Elsewhere || at != home
	}
	return &f
}

// srv reads the servers from the domain's SRV records (RFC 6186 and RFC 8314 §5.1). nil when it
// has none.
func (f Finder) srv(ctx context.Context, out Found) *Found {
	server := func(tls uint16, services ...string) *Server {
		for _, service := range services {
			_, recs, _ := f.Resolver.LookupSRV(ctx, service, "tcp", out.Domain+".")
			for _, r := range recs {
				// A target of "." says that the service is not offered.
				h := hostName(r.Target)
				if h == "" || r.Port == 0 {
					continue
				}
				// Some domains list the port for TLS from the start under the name for STARTTLS, so
				// the port decides.
				security := "starttls"
				if r.Port == tls || strings.HasSuffix(service, "s") {
					security = "tls"
				}
				return &Server{Host: h, Port: int(r.Port), Security: security, User: out.Address}
			}
		}
		return nil
	}
	out.Send = server(465, "submissions", "submission")
	out.Read = server(993, "imaps", "imap")
	if out.Send == nil && out.Read == nil {
		return nil
	}
	out.Way = WayPassword
	return out.named()
}

// client is the finder's HTTP client for domain's configurations: https only, a few redirects,
// and never an address inside the network once one on the internet answered.
func (f Finder) client(domain string) *http.Client {
	c := *f.HTTP
	c.Jar = nil
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || len(via) > maxRedirects {
			return errors.New("not followed")
		}
		// The page before has the address in its own URL, which is for the domain alone.
		req.Header.Del("Referer")
		return nil
	}
	if tr, ok := c.Transport.(*http.Transport); ok && tr.DialContext != nil {
		tr = tr.Clone()
		tr.DialContext = recognise.KeepOut(tr.DialContext, domain)
		c.Transport = tr
	}
	return &c
}

// clientConfig is the published configuration for mail programs:
// https://www.bucksch.org/1/projects/thunderbird/autoconfiguration/config-file-format.html
type clientConfig struct {
	Provider struct {
		Incoming []configServer `xml:"incomingServer"`
		Outgoing []configServer `xml:"outgoingServer"`
	} `xml:"emailProvider"`
}

type configServer struct {
	Type     string   `xml:"type,attr"`
	Host     string   `xml:"hostname"`
	Port     int      `xml:"port"`
	Socket   string   `xml:"socketType"`
	Auth     []string `xml:"authentication"`
	Username string   `xml:"username"`
}

// autoconfig reads the configuration domain at publishes for mail programs. nil when it has none.
func autoconfig(ctx context.Context, client *http.Client, out Found, local, at string) *Found {
	places := []string{
		"https://autoconfig." + at + "/.well-known/client-autoconfig.xml",
		"https://autoconfig." + at + "/mail/config-v1.1.xml",
		"https://" + at + "/.well-known/autoconfig/mail/config-v1.1.xml",
	}
	ctx, cancel := context.WithTimeout(ctx, pageTime)
	defer cancel()
	got := make([]chan *clientConfig, len(places))
	for i, u := range places {
		got[i] = make(chan *clientConfig, 1)
		// Some domains answer differently for each address. Only the address's own domain is told it.
		if at == out.Domain {
			u += "?" + url.Values{"emailaddress": {out.Address}}.Encode()
		}
		go func() { got[i] <- readConfig(ctx, client, u) }()
	}
	for _, c := range got {
		if cfg := <-c; cfg != nil {
			if g := cfg.found(out, local); g != nil {
				return g
			}
		}
	}
	return nil
}

func readConfig(ctx context.Context, client *http.Client, at string) *clientConfig {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, at, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "incentru")
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var cfg clientConfig
	if xml.NewDecoder(io.LimitReader(resp.Body, maxPage)).Decode(&cfg) != nil {
		return nil
	}
	return &cfg
}

// found is what the configuration says of out's address: nil when it names no server that can be
// used, and WayNone when every server it names wants another sign-in than a password.
func (c *clientConfig) found(out Found, local string) *Found {
	other := false
	pick := func(list []configServer, kind string) *Server {
		for _, s := range list {
			if !strings.EqualFold(s.Type, kind) {
				continue
			}
			security := map[string]string{"SSL": "tls", "TLS": "tls", "STARTTLS": "starttls"}[strings.ToUpper(strings.TrimSpace(s.Socket))]
			host := hostName(s.Host)
			if security == "" || host == "" || s.Port < 1 || s.Port > 65535 {
				continue
			}
			if !slices.ContainsFunc(s.Auth, func(a string) bool {
				a = strings.TrimSpace(a)
				return a == "password-cleartext" || a == "plain"
			}) {
				other = other || slices.ContainsFunc(s.Auth, func(a string) bool { return strings.TrimSpace(a) == "OAuth2" })
				continue
			}
			user := strings.NewReplacer("%EMAILADDRESS%", out.Address, "%EMAILLOCALPART%", local, "%EMAILDOMAIN%", out.Domain).
				Replace(strings.TrimSpace(s.Username))
			if user == "" || strings.ContainsAny(user, "\r\n") || strings.Contains(user, "%") && !strings.Contains(out.Address, "%") {
				user = out.Address
			}
			return &Server{Host: host, Port: s.Port, Security: security, User: user}
		}
		return nil
	}
	out.Send, out.Read = pick(c.Provider.Outgoing, "smtp"), pick(c.Provider.Incoming, "imap")
	if out.Send == nil && out.Read == nil {
		if !other {
			return nil
		}
		out.Way, out.Provider = WayNone, out.Domain
		return &out
	}
	out.Way = WayPassword
	return out.named()
}
