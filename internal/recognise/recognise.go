// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package recognise says which systems answer at an address a person typed, by the rules their
// integrations declare. It reads a few pages of that one site, without a cookie or a sign-in, and
// asks nobody else.
package recognise

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/connector"
)

const (
	// maxPages is the most pages read of a site, and atOnce how many at a time.
	maxPages = 16
	atOnce   = 4
	// maxPage is the most read of one page.
	maxPage = 1 << 20
	// pageTime bounds one page, and lookTime the whole look.
	pageTime = 5 * time.Second
	lookTime = 12 * time.Second
	// maxRedirects is how many redirects of one page are followed.
	maxRedirects = 5
)

// Error is why nothing could be read, in words for the person.
type Error struct {
	Format string
	Args   []any
}

func (e *Error) Error() string { return fmt.Sprintf(e.Format, e.Args...) }

func failf(format string, a ...any) error { return &Error{Format: format, Args: a} }

// Rule is how the system of the connector Key shows itself.
type Rule struct {
	Key string
	*connector.Recogniser
}

// System is a system that answers at the address, and the fields of its form the address fills.
type System struct {
	Key string
	// Address is where the system is, without a slash at the end.
	Address string
	Set     map[string]any
}

// Found is what answers at an address.
type Found struct {
	// Address is the site's address as it answers, without a slash at the end. Moved says it is
	// on another host than the one typed.
	Address string
	Moved   bool
	// Systems are the ones recognised, a system before the parts of it.
	Systems []System
	// Client asks the site more. Like Look, it makes no connection to this computer or the local
	// network when the site typed is on the internet.
	Client *http.Client
}

// Look reads the site at typed and says which of rules hold there.
func Look(ctx context.Context, client *http.Client, typed string, rules []Rule) (Found, error) {
	u, bare, err := address(typed)
	if err != nil {
		return Found{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, lookTime)
	defer cancel()
	r := &reader{client: *client, pages: map[string]*read{}}
	r.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	r.client.Jar = nil
	if tr, ok := client.Transport.(*http.Transport); ok && tr.DialContext != nil {
		tr = tr.Clone()
		tr.DialContext = KeepOut(tr.DialContext, u.Host)
		defer tr.CloseIdleConnections()
		r.client.Transport = tr
	}

	home, at, err := r.home(ctx, u)
	if err != nil && bare && !answered(err) {
		plain := *u
		plain.Scheme = "http"
		if p, a, err2 := r.home(ctx, &plain); err2 == nil {
			home, at, err = p, a, nil
		}
	}
	if err != nil {
		return Found{}, unreachable(u, err)
	}
	base := strings.TrimRight(u.Path, "/")
	origin := at.Scheme + "://" + at.Host
	if at.Host != u.Host && !strings.HasPrefix(at.Path+"/", base+"/") {
		base = "" // it moved from a folder to a place of its own
	}
	l := &look{r: r, origin: origin, host: at.Hostname(), homes: map[string]connector.SitePage{}, found: map[string]System{}, base: map[string]string{}}
	l.homes[base] = l.at(home, base)
	l.systems(ctx, base, rules)
	return Found{Address: origin + base, Moved: !strings.EqualFold(at.Hostname(), u.Hostname()), Systems: l.list(rules), Client: &r.client}, nil
}

// address reads what the person typed. bare is true when it names no scheme.
func address(typed string) (u *url.URL, bare bool, err error) {
	typed = strings.TrimSpace(typed)
	if bare = !strings.Contains(typed, "://"); bare {
		typed = "https://" + typed
	}
	u, err = url.Parse(typed)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || strings.ContainsAny(u.Host, " %") {
		return nil, false, failf("Type the address of a website or a system, such as example.org.")
	}
	p := u.Path
	// A page such as /index.php is in the folder the system is in.
	if last := path.Base(p); strings.Contains(last, ".") {
		p = strings.TrimSuffix(p, last)
	}
	p = strings.TrimRight(path.Clean("/"+p), "/")
	return &url.URL{Scheme: u.Scheme, Host: u.Host, Path: p + "/"}, bare, nil
}

// look is one address being looked at. A system may sit in the folder typed or at the top of the
// site.
type look struct {
	r      *reader
	origin string
	host   string
	homes  map[string]connector.SitePage // by folder
	found  map[string]System
	base   map[string]string // the folder each found system is in
}

func (l *look) at(p connector.SitePage, base string) connector.SitePage {
	p.Host, p.Address = l.host, l.origin+base
	return p
}

func (l *look) keep(rule Rule, base string, page connector.SitePage) {
	l.found[rule.Key] = System{Key: rule.Key, Address: l.origin + base, Set: rule.Settings(l.at(page, base))}
	l.base[rule.Key] = base
}

// systems finds what answers, asking the page at the address first. Other pages are read only when
// that one says nothing, so a site that watches for strangers sees one or two questions.
func (l *look) systems(ctx context.Context, typed string, rules []Rule) {
	bases := []string{typed}
	if typed != "" {
		bases = append(bases, "")
	}
	for _, base := range bases {
		home, ok := l.homes[base]
		if !ok {
			p, err := l.r.page(ctx, l.origin+base+"/")
			if err != nil {
				continue
			}
			home = l.at(p, base)
			l.homes[base] = home
		}
		for _, rule := range rules {
			if rule.On == "" && rule.AtHome(home) {
				l.keep(rule, l.folder(ctx, rule, base), home)
			}
		}
		if len(l.found) > 0 {
			break
		}
	}
	for _, base := range bases {
		if len(l.found) > 0 {
			break
		}
		l.byPath(ctx, base, rules, func(rule Rule) bool { return rule.On == "" })
	}
	// The parts of what was found, then the parts of those.
	for before := 0; before < len(l.found); {
		before = len(l.found)
		for _, rule := range rules {
			if l.partToFind(rule) {
				base := l.base[rule.On]
				if home, ok := l.homes[base]; ok && rule.AtHome(home) {
					l.keep(rule, base, home)
				}
			}
		}
		for _, base := range bases {
			l.byPath(ctx, base, rules, func(rule Rule) bool { return l.partToFind(rule) && l.base[rule.On] == base })
		}
	}
}

func (l *look) partToFind(rule Rule) bool {
	_, whole := l.found[rule.On]
	_, done := l.found[rule.Key]
	return rule.On != "" && whole && !done
}

// folder is the folder a system is in whose page at base showed it. A page further down a site
// shows it too, so where base is one, the rule's other page says whether the system is there or
// at the top.
func (l *look) folder(ctx context.Context, rule Rule, base string) string {
	if base == "" || rule.Path == "" {
		return base
	}
	for _, b := range []string{base, ""} {
		if p, err := l.r.page(ctx, l.origin+b+rule.Path); err == nil && rule.AtPath(l.at(p, b)) {
			return b
		}
	}
	return base
}

// byPath reads the pages of the rules that fit in the folder base, a few at a time, and keeps the
// systems they show.
func (l *look) byPath(ctx context.Context, base string, rules []Rule, fits func(Rule) bool) {
	var ask []Rule
	for _, rule := range rules {
		if rule.Path != "" && fits(rule) {
			ask = append(ask, rule)
		}
	}
	pages := make([]*connector.SitePage, len(ask))
	slots := make(chan struct{}, atOnce)
	var wg sync.WaitGroup
	for i, rule := range ask {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			if p, err := l.r.page(ctx, l.origin+base+rule.Path); err == nil {
				pages[i] = &p
			}
		})
	}
	wg.Wait()
	for i, rule := range ask {
		if pages[i] != nil && rule.AtPath(l.at(*pages[i], base)) {
			l.keep(rule, base, *pages[i])
		}
	}
}

// list is what was found, in the rules' order, a system before its parts.
func (l *look) list(rules []Rule) []System {
	var out []System
	for _, parts := range []bool{false, true} {
		for _, rule := range rules {
			if s, ok := l.found[rule.Key]; ok && (rule.On != "") == parts && !slices.ContainsFunc(out, func(x System) bool { return x.Key == s.Key }) {
				out = append(out, s)
			}
		}
	}
	return out
}

// reader reads pages of one site, each address once.
type reader struct {
	client http.Client
	mu     sync.Mutex
	asked  int
	pages  map[string]*read
}

type read struct {
	once sync.Once
	page connector.SitePage
	err  error
}

var errEnough = errors.New("enough pages were read")

// home reads the page at u, wherever it sends, and returns the address that answered.
func (r *reader) home(ctx context.Context, u *url.URL) (connector.SitePage, *url.URL, error) {
	at := u
	for range maxRedirects + 1 {
		p, to, err := r.get(ctx, at)
		if err != nil {
			return p, nil, err
		}
		if to == nil {
			return p, at, nil
		}
		if inward(at, to) {
			return p, nil, sendsInside(u.Host)
		}
		at = to
	}
	return connector.SitePage{}, nil, failf("%s sends from one address to the next without end.", u.Host)
}

// page reads one more page. It follows redirects only on the same host.
func (r *reader) page(ctx context.Context, raw string) (connector.SitePage, error) {
	r.mu.Lock()
	x := r.pages[raw]
	if x == nil {
		x = &read{}
		r.pages[raw] = x
	}
	r.mu.Unlock()
	x.once.Do(func() {
		at, err := url.Parse(raw)
		if err != nil {
			x.err = err
			return
		}
		for range maxRedirects + 1 {
			p, to, err := r.get(ctx, at)
			if err != nil || to == nil || to.Host != at.Host || to.Scheme != at.Scheme {
				x.page, x.err = p, err
				return
			}
			at = to
		}
		x.err = errEnough
	})
	return x.page, x.err
}

// get asks for one page. to is where it sends, when it does.
func (r *reader) get(ctx context.Context, at *url.URL) (p connector.SitePage, to *url.URL, err error) {
	r.mu.Lock()
	r.asked++
	enough := r.asked > maxPages
	r.mu.Unlock()
	if enough {
		return p, nil, errEnough
	}
	ctx, cancel := context.WithTimeout(ctx, pageTime)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, at.String(), nil)
	if err != nil {
		return p, nil, err
	}
	req.Header.Set("User-Agent", "incentru")
	req.Header.Set("Accept", "text/html, application/json;q=0.9, */*;q=0.8")
	resp, err := r.client.Do(req)
	if err != nil {
		return p, nil, err
	}
	defer resp.Body.Close()
	if where := resp.Header.Get("Location"); where != "" && resp.StatusCode >= 300 && resp.StatusCode <= 399 {
		if to, err = at.Parse(where); err == nil && (to.Scheme == "https" || to.Scheme == "http") && to.Hostname() != "" && to.User == nil {
			to.Fragment = ""
			return p, to, nil
		}
	}
	// What was read before a page broke off or took too long still says something.
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxPage))
	p = connector.SitePage{Status: resp.StatusCode, Headers: map[string]string{}, Text: strings.ToValidUTF8(string(body), "")}
	for k, v := range resp.Header {
		p.Headers[strings.ToLower(k)] = strings.Join(v, ", ")
	}
	if t := strings.TrimSpace(p.Text); strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[") {
		_ = json.Unmarshal([]byte(t), &p.Body)
	}
	return p, nil, nil
}

func sendsInside(host string) error {
	return failf("%s sends to an address on your own network, which incentru doesn't follow. Type that address itself.", host)
}

// Dialer opens a connection, as net.Dialer.DialContext does.
type Dialer = func(ctx context.Context, network, address string) (net.Conn, error)

// KeepOut is dial, except that once the site typed answered from the internet, no connection to
// this computer or the local network is made, whatever name leads there. typed is that site.
func KeepOut(dial Dialer, typed string) Dialer {
	var mu sync.Mutex
	var known, outside bool
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		c, err := dial(ctx, network, address)
		if err != nil {
			return nil, err
		}
		at, err := netip.ParseAddrPort(c.RemoteAddr().String())
		public := err == nil && connector.PublicAddr(at.Addr().Unmap())
		mu.Lock()
		defer mu.Unlock()
		if !known {
			known, outside = true, public
		}
		if outside && !public {
			c.Close()
			return nil, sendsInside(typed)
		}
		return c, nil
	}
}

// inward says whether to is an address of this computer or the local network while from is not: a
// site on the internet does not choose what incentru reads there.
func inward(from, to *url.URL) bool {
	near := func(u *url.URL) bool {
		h := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
		if ip, err := netip.ParseAddr(h); err == nil {
			return !connector.PublicAddr(ip) || ip.IsLinkLocalUnicast() || ip.IsUnspecified()
		}
		return !strings.Contains(h, ".") || strings.HasSuffix(h, ".localhost")
	}
	return near(to) && !near(from)
}

// answered says whether err came from something that did answer, or that must not be asked, so
// asking again without encryption is of no use.
func answered(err error) bool {
	var own *Error
	var cert *tls.CertificateVerificationError
	var refused *connector.EgressRefused
	return errors.As(err, &own) || errors.As(err, &cert) || errors.As(err, &refused)
}

func unreachable(u *url.URL, err error) error {
	var own *Error
	if errors.As(err, &own) {
		return own
	}
	var cert *tls.CertificateVerificationError
	if errors.As(err, &cert) {
		return failf("The certificate of %s is not trusted, so incentru did not read it. Add the system by hand from the list.", u.Host)
	}
	var refused *connector.EgressRefused
	if errors.As(err, &refused) {
		return failf("The owner of this computer does not let incentru reach %s.", refused.Host)
	}
	var dns *net.DNSError
	if errors.As(err, &dns) && dns.IsNotFound {
		return failf("There is no %s. Check the address.", u.Hostname())
	}
	return failf("%s does not answer. Check the address.", u.Host)
}
