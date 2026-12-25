// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/i18n"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// Website checks websites from their address alone: whether they answer, their certificate, the
// registration of their domain, their DNS records, broken links and changes to chosen pages. It
// reads sites the way a visitor does and needs no account. What it remembers between checks (DNS
// records, broken links, page fingerprints) is kept in small files under the state directory.
type Website struct {
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
	// RootCAs are the authorities a site's certificate must chain to; nil means the system's.
	RootCAs *x509.CertPool
	// Resolver answers DNS questions; nil means the system's resolver through Dial.
	Resolver DNSResolver
	// Bootstrap is the address of the RDAP bootstrap file that names each top-level domain's
	// registry; empty means IANA's.
	Bootstrap string
	// Dir is the state directory; empty means the one incentru finds from its environment.
	Dir string
	// Now is the clock; nil means time.Now.
	Now func() time.Time
	// Pause is the least time between two requests to the same site while looking for broken links.
	Pause time.Duration
	// Again is how long the "website is down" watch waits before it asks a site that seems down
	// once more, so a short hiccup is not told as an outage.
	Again time.Duration
}

// NewWebsite returns the website connector with the guarded dialer.
func NewWebsite() Website {
	return Website{Dial: GuardedDial, Pause: time.Second, Again: 5 * time.Second}
}

func (Website) Manifest() Manifest { return ManifestOf(builtinModule("website")) }

// Module is the website module.
func (Website) Module() *Module { return builtinModule("website") }

func (w Website) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

// site is one address of a connection.
type site struct {
	// Name is the address as people read it: the host, with the path when there is one, and the
	// scheme only when it is plain http.
	Name string
	URL  *url.URL
}

func (s site) host() string { return s.URL.Hostname() }

// parseAddress reads one address, adding https:// when no scheme is given.
func parseAddress(a string) (site, error) {
	a = strings.TrimSpace(a)
	raw := a
	if !strings.Contains(a, "://") {
		raw = "https://" + a
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return site{}, invalidf("%q is not a website address", a)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return site{}, invalidf("%q is not a website address: it must start with https:// or http://", a)
	}
	u.Fragment = ""
	if u.Path == "" {
		u.Path = "/"
	}
	name := u.Host + strings.TrimSuffix(u.Path, "/")
	if u.Scheme == "http" {
		name = "http://" + name
	}
	return site{Name: name, URL: u}, nil
}

// addressList reads a list, or a string with entries on lines or separated by commas or spaces.
func addressList(v any) []string {
	if list, ok := v.([]any); ok {
		var out []string
		for _, e := range list {
			out = append(out, addressList(e)...)
		}
		return out
	}
	return strings.FieldsFunc(str(v), func(r rune) bool {
		return r == '\n' || r == '\r' || r == ',' || r == ' ' || r == '\t' || r == ';'
	})
}

// WebsiteHost is the host, with its port if it has one, of the first address in a website
// connection's settings, or "" when there is none that can be read.
func WebsiteHost(conn map[string]any) string {
	for _, a := range addressList(conn["addresses"]) {
		if s, err := parseAddress(a); err == nil {
			return s.URL.Host
		}
	}
	return ""
}

// WebsiteAddresses are the addresses in a website connection's settings that can be read, by the
// names people know them by.
func WebsiteAddresses(conn map[string]any) []string {
	var out []string
	for _, a := range addressList(conn["addresses"]) {
		if s, err := parseAddress(a); err == nil {
			out = append(out, s.Name)
		}
	}
	return out
}

// WebsiteAddress reads the one website address in text and returns the name people know it by. It
// must be a name with a dot, an IP address or localhost: anything else is more likely a typing
// mistake.
func WebsiteAddress(text string) (string, error) {
	list := addressList(text)
	if len(list) != 1 {
		return "", invalidf("give one website address, such as example.org")
	}
	s, err := parseAddress(list[0])
	if err != nil {
		return "", err
	}
	if h := s.host(); !strings.Contains(strings.Trim(h, "."), ".") && !strings.Contains(h, ":") && h != "localhost" {
		return "", invalidf("%q is not a website address, such as example.org", text)
	}
	return s.Name, nil
}

// sites are the connection's addresses, or only the one the input names.
func sites(conn, in map[string]any) ([]site, error) {
	var all []site
	for _, a := range addressList(conn["addresses"]) {
		s, err := parseAddress(a)
		if err != nil {
			return nil, err
		}
		all = append(all, s)
	}
	if len(all) == 0 {
		return nil, invalidf("the connection needs at least one website address")
	}
	want := str(in["address"])
	if want == "" {
		return all, nil
	}
	ws, err := parseAddress(want)
	if err != nil {
		return nil, err
	}
	for _, s := range all {
		if s.Name == ws.Name || s.URL.String() == ws.URL.String() {
			return []site{s}, nil
		}
	}
	return nil, invalidf("%s is not one of this connection's websites", want)
}

// plain turns a value into maps, slices and plain values, the shape an action output has.
func plain(v any) any {
	b, _ := json.Marshal(v)
	var out any
	_ = json.Unmarshal(b, &out)
	return out
}

func plainMap(v any) map[string]any {
	m, _ := plain(v).(map[string]any)
	return m
}

// withCA trusts the connection's own certificate authority (ca_cert), when it has one, as well as
// the usual ones.
func (w Website) withCA(conn map[string]any) (Website, error) {
	ca := strings.TrimSpace(str(conn["ca_cert"]))
	if ca == "" {
		return w, nil
	}
	pool := w.RootCAs
	if pool != nil {
		pool = pool.Clone()
	} else if pool, _ = x509.SystemCertPool(); pool == nil {
		pool = x509.NewCertPool()
	}
	if !pool.AppendCertsFromPEM([]byte(ca)) {
		return w, invalidf("the connection's ca_cert holds no PEM certificate")
	}
	w.RootCAs = pool
	return w, nil
}

func (w Website) Invoke(ctx context.Context, call Call) (map[string]any, error) {
	w, err := w.withCA(call.Connection)
	if err != nil {
		return nil, err
	}
	in := call.Input
	if in == nil {
		in = map[string]any{}
	}
	if call.Action == "page_changes" {
		return w.pageChanges(ctx, call.Connection, in)
	}
	ss, err := sites(call.Connection, in)
	if err != nil {
		return nil, err
	}
	switch call.Action {
	case "check_up":
		return w.checkUpAction(ctx, ss)
	case "status":
		return w.statusAction(ctx, ss), nil
	case "certificate":
		return w.certificateAction(ctx, ss), nil
	case "domain":
		return w.domainAction(ctx, ss), nil
	case "dns":
		return w.dnsAction(ctx, ss), nil
	case "broken_links":
		return w.brokenLinksAction(ctx, call.Connection, in, ss), nil
	case "watch_down":
		return w.watchDown(ctx, ss)
	case "uptime":
		return w.uptimeAction(ss, in)
	case "watch_expiring":
		return w.watchExpiring(ctx, in, ss), nil
	case "watch_dns_changed":
		return w.watchDNSChanged(ctx, ss)
	case "watch_new_broken_links":
		return w.watchNewBrokenLinks(ctx, call.Connection, in, ss)
	}
	return nil, invalidf("unknown action %q", call.Action)
}

func (w Website) statusAction(ctx context.Context, ss []site) map[string]any {
	var rows []siteStatus
	var says []string
	for _, s := range ss {
		st := w.status(ctx, s)
		w.noteCheck(s, st)
		rows = append(rows, st)
		says = append(says, st.Says...)
	}
	return map[string]any{"sites": plain(rows), "says": plain(says)}
}

func (w Website) certificateAction(ctx context.Context, ss []site) map[string]any {
	var rows []certInfo
	var says []string
	for _, s := range ss {
		c := w.certificate(ctx, s)
		rows = append(rows, c)
		says = append(says, c.Says...)
	}
	return map[string]any{"certificates": plain(rows), "says": plain(says)}
}

func (w Website) domainAction(ctx context.Context, ss []site) map[string]any {
	var rows []domainInfo
	var says []string
	seen := map[string]bool{}
	for _, s := range ss {
		d := w.domain(ctx, s.host())
		if seen[d.Domain] {
			continue
		}
		seen[d.Domain] = true
		rows = append(rows, d)
		says = append(says, d.Says...)
	}
	return map[string]any{"domains": plain(rows), "says": plain(says)}
}

// testDomainTime is the longest a connection test waits for one domain's registry, and
// testDomainsTime about the longest for all of them.
const (
	testDomainTime  = 5 * time.Second
	testDomainsTime = 15 * time.Second
)

type withoutRegistries struct{}

// WithoutRegistries makes a website's test leave out until when its domain is registered.
func WithoutRegistries(ctx context.Context) context.Context {
	return context.WithValue(ctx, withoutRegistries{}, true)
}

// Test checks that every address answers, and reads its certificate and until when its domain is
// registered.
func (w Website) Test(ctx context.Context, conn map[string]any) (map[string]any, error) {
	w, err := w.withCA(conn)
	if err != nil {
		return nil, err
	}
	ss, err := sites(conn, nil)
	if err != nil {
		return nil, err
	}
	var checks []any
	domains := map[string]bool{}
	brief := ctx.Value(withoutRegistries{}) != nil
	var asking time.Duration
	answered := 0
	for _, s := range ss {
		st := w.status(ctx, s)
		if st.Answered {
			answered++
		}
		ok := st.Up
		checks = append(checks, probeMsg("up:"+s.Name, &ok, st.words[0], st.words[0], i18n.Msg{}, i18n.Msg{}))
		if s.URL.Scheme == "https" || st.Answered {
			c := w.certificate(ctx, s)
			if c.Found {
				good := c.Trusted && c.NameMatches && c.DaysLeft >= 0
				checks = append(checks, probeMsg("certificate:"+s.Name, &good, c.words[0], c.words[0], i18n.Msg{}, i18n.Msg{}))
			}
		}
		// The registry is only asked for a moment: a slow one, or one that gives no date, adds
		// nothing to the test.
		if name := Registrable(s.host()); !brief && st.Answered && name != "" && !domains[name] && asking < testDomainsTime {
			domains[name] = true
			start := time.Now()
			dctx, cancel := context.WithTimeout(ctx, testDomainTime)
			d := w.domain(dctx, s.host())
			cancel()
			asking += time.Since(start)
			if !d.Expires.IsZero() {
				good := d.DaysLeft >= 0
				checks = append(checks, probeMsg("domain:"+name, &good, d.words, d.words, i18n.Msg{}, i18n.Msg{}))
			}
		}
	}
	if answered == 0 {
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, NoSideEffects: true,
			Message: fmt.Sprintf("no website answered: %s", siteNames(ss))}
	}
	out := map[string]any{"ok": true}
	return withChecks(out, checks, map[string]any{"sites": len(ss)}), nil
}

func siteNames(ss []site) string {
	names := make([]string, len(ss))
	for i, s := range ss {
		names[i] = s.Name
	}
	return strings.Join(names, ", ")
}
