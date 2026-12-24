// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package demo

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// SiteUser is the WordPress account the demo connection signs in as.
const SiteUser = "example-admin"

// FormerUser is someone who left Example Org: not in the directory any more, with an account on
// the website that still works.
const (
	FormerUser = "viktor.olsen"
	formerName = "Viktor Olsen"
)

// SiteDescription says what the website offers, for the demo connections' descriptions.
const SiteDescription = `Example Org's website, a WordPress site with a WooCommerce shop, all invented and served on
this computer. It has pages, blog posts, comments waiting for moderation (some of them spam),
plugins, a certificate that runs out soon, and a shop with orders waiting to ship, a customer
asking for a refund and products running low.`

// Site is Example Org's website: a WordPress site with a WooCommerce shop, served over HTTPS with
// a certificate made when it starts. Everything is invented and held in memory, with dates
// relative to the moment it was made, so there is always something recent to find.
type Site struct {
	// Log is told about each change, with the values the site received.
	Log func(format string, a ...any)

	user, appPassword string
	key, secret       string

	mu      sync.Mutex
	now     time.Time
	cert    tls.Certificate
	certPEM string
	wp      wpData
	shop    shopData
}

// NewSite returns Example Org's website. WordPress requests sign in as SiteUser with appPassword;
// shop requests sign in with the consumer key and secret.
func NewSite(appPassword, consumerKey, consumerSecret string) *Site {
	s := &Site{user: SiteUser, appPassword: appPassword, key: consumerKey, secret: consumerSecret,
		now: time.Now().UTC().Truncate(time.Second)}
	s.wp = seedWordPress(s.now)
	s.shop = seedShop(s.now)
	return s
}

// CertPEM is the site's certificate, PEM-encoded, once it listens.
func (s *Site) CertPEM() string { return s.certPEM }

func (s *Site) log(format string, v ...any) {
	if s.Log != nil {
		s.Log(format, v...)
	}
}

// ListenAndServe listens on address and serves HTTPS until ctx ends; it returns the address it
// listens on, and reports a serving error on errs. The certificate names the address's host.
func (s *Site) ListenAndServe(ctx context.Context, address string, errs chan<- error) (string, error) {
	l, err := net.Listen("tcp", address)
	if err != nil {
		return "", fmt.Errorf("the demo website cannot listen on %s: %w", address, err)
	}
	host, _, _ := net.SplitHostPort(l.Addr().String())
	if err := s.makeCertificate(host); err != nil {
		l.Close()
		return "", err
	}
	// A visitor that refuses the certificate is expected (it is self-signed), so handshake errors
	// are not printed.
	srv := &http.Server{Handler: s, ReadHeaderTimeout: 10 * time.Second, ErrorLog: log.New(io.Discard, "", 0),
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{s.cert}, MinVersion: tls.VersionTLS12}}
	go func() { <-ctx.Done(); srv.Close() }()
	go func() {
		if err := srv.ServeTLS(l, "", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errs <- err
		}
	}()
	return l.Addr().String(), nil
}

// makeCertificate makes a self-signed certificate for host that was issued 78 days ago and runs
// out in 12, so the certificate checks have something to say.
func (s *Site) makeCertificate(host string) error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 62))
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "Example Org", Organization: []string{"Example Org"}},
		Issuer:       pkix.Name{CommonName: "Example Org", Organization: []string{"Example Org test certificates"}},
		NotBefore:    s.now.Add(-78 * 24 * time.Hour),
		NotAfter:     s.now.Add(12 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback},
	}
	if ip := net.ParseIP(host); ip != nil && !ip.IsUnspecified() && !ip.IsLoopback() {
		tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
	} else if ip == nil && host != "" && host != "localhost" {
		tmpl.DNSNames = append(tmpl.DNSNames, host)
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return err
	}
	s.certPEM = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	s.cert = tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	return nil
}

// ServeHTTP serves the public pages, the WordPress REST API and the WooCommerce REST API.
func (s *Site) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	switch {
	case strings.HasPrefix(p, "/wp-json/wc/v3/"):
		if !s.signedIn(r, s.key, s.secret) {
			wpError(w, http.StatusUnauthorized, "woocommerce_rest_cannot_view", "Sorry, you cannot list resources.")
			return
		}
		withFields(w, r, func(w http.ResponseWriter) { s.serveShop(w, r, strings.TrimPrefix(p, "/wp-json/wc/v3")) })
	case strings.HasPrefix(p, "/wp-json/wp/v2/"), strings.HasPrefix(p, "/wp-json/wp-site-health/v1/"):
		if !s.signedIn(r, s.user, s.appPassword) {
			wpError(w, http.StatusUnauthorized, "rest_not_logged_in", "You are not currently logged in.")
			return
		}
		withFields(w, r, func(w http.ResponseWriter) { s.serveWordPress(w, r, strings.TrimPrefix(p, "/wp-json")) })
	case strings.HasPrefix(p, "/wp-json"):
		wpError(w, http.StatusNotFound, "rest_no_route", "No route was found matching the URL and request method.")
	default:
		s.servePublic(w, r)
	}
}

func (s *Site) signedIn(r *http.Request, user, password string) bool {
	u, p, ok := r.BasicAuth()
	return ok && subtle.ConstantTimeCompare([]byte(u), []byte(user)) == 1 &&
		subtle.ConstantTimeCompare([]byte(p), []byte(password)) == 1
}

// wpDate is how WordPress and WooCommerce write a time: UTC, with no zone.
func wpDate(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05") }

func wpDateOrNil(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return wpDate(t)
}

// parseWPDate reads a date as the APIs accept it: a full RFC 3339 time, a time with no zone, or
// a day.
func parseWPDate(v string) (time.Time, bool) {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, v); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

func wpError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"code": code, "message": msg, "data": map[string]any{"status": status}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=UTF-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// writePage writes one page of items, as the per_page and page parameters ask, with the
// X-WP-Total and X-WP-TotalPages headers.
func writePage[T any](w http.ResponseWriter, r *http.Request, items []T, show func(T) any) {
	per := 10
	if n, err := strconv.Atoi(r.URL.Query().Get("per_page")); err == nil && n > 0 {
		per = min(n, 100)
	}
	page := 1
	if n, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil && n > 0 {
		page = n
	}
	pages := (len(items) + per - 1) / per
	if page > 1 && page > pages {
		wpError(w, http.StatusBadRequest, "rest_post_invalid_page_number",
			"The page number requested is larger than the number of pages available.")
		return
	}
	w.Header().Set("X-WP-Total", strconv.Itoa(len(items)))
	w.Header().Set("X-WP-TotalPages", strconv.Itoa(pages))
	out := []any{}
	for _, it := range items[min((page-1)*per, len(items)):min(page*per, len(items))] {
		out = append(out, show(it))
	}
	writeJSON(w, http.StatusOK, out)
}

// readBody decodes a JSON request body into a map; an empty body is an empty map.
func readBody(r *http.Request) (map[string]any, error) {
	body := map[string]any{}
	if r.Body == nil {
		return body, nil
	}
	err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(&body)
	if err != nil && err.Error() != "EOF" {
		return nil, err
	}
	return body, nil
}

func str(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(t)
	}
	return ""
}

func boolOf(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		return t == "true" || t == "1"
	}
	return false
}

func intOf(v any) (int, bool) {
	switch t := v.(type) {
	case float64:
		return int(t), true
	case string:
		n, err := strconv.Atoi(t)
		return n, err == nil
	}
	return 0, false
}

// idList reads a comma-separated list of numbers.
func idList(v string) []int {
	var out []int
	for _, f := range strings.Split(v, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(f)); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// statusList reads a comma-separated list of statuses; empty or "any" is every status.
func statusList(v string) []string {
	if v == "" || v == "any" {
		return nil
	}
	return strings.Split(v, ",")
}

func allowed(list []string, v string) bool { return list == nil || slices.Contains(list, v) }

func contains(haystack, needle string) bool {
	return strings.Contains(strings.ToLower(haystack), strings.ToLower(needle))
}

// siteURL is the address the request reached the site on.
func siteURL(r *http.Request) string { return "https://" + r.Host }

// servePublic serves the pages a visitor sees: the home page, each published page and post, the
// shop, robots.txt and the RSS feed.
func (s *Site) servePublic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	base := siteURL(r)
	if r.URL.Path == "/robots.txt" {
		w.Header().Set("Content-Type", "text/plain; charset=UTF-8")
		fmt.Fprint(w, "User-agent: *\nDisallow: /wp-admin/\nAllow: /wp-admin/admin-ajax.php\n")
		return
	}
	if r.URL.Path == "/" && r.URL.Query().Get("feed") != "" {
		s.writeFeed(w, base)
		return
	}
	if r.URL.Path == "/" {
		var b strings.Builder
		b.WriteString("<p>Notebooks, mugs and bags, made in small batches and sent from our workshop.</p>\n<ul>\n")
		for _, p := range s.wp.posts {
			if p.Status == "publish" && p.Type == "page" && p.Slug != "home" {
				fmt.Fprintf(&b, "<li><a href=\"/%s/\">%s</a></li>\n", p.Slug, html.EscapeString(p.Title))
			}
		}
		b.WriteString("<li><a href=\"/old-price-list/\">Price list</a></li>\n</ul>\n<h2>From the blog</h2>\n<ul>\n")
		for _, p := range s.wp.posts {
			if p.Status == "publish" && p.Type == "post" {
				fmt.Fprintf(&b, "<li><a href=\"/%s/\">%s</a></li>\n", p.Slug, html.EscapeString(p.Title))
			}
		}
		b.WriteString("</ul>\n")
		writeHTML(w, http.StatusOK, "Example Org", pageHead("Notebooks, mugs and bags, made in small batches and sent from our workshop."), b.String())
		return
	}
	slug := strings.Trim(r.URL.Path, "/")
	for _, p := range s.wp.posts {
		if p.Status == "publish" && p.Slug == slug {
			body := p.Content
			if p.Slug == "shop" {
				body += s.shopList()
			}
			writeHTML(w, http.StatusOK, p.Title+" – Example Org", postHead(p), "<h1>"+html.EscapeString(p.Title)+"</h1>\n"+body)
			return
		}
	}
	writeHTML(w, http.StatusNotFound, "Page not found – Example Org", "",
		"<h1>Page not found</h1>\n<p>It looks like nothing was found at this location.</p>")
}

func (s *Site) shopList() string {
	var b strings.Builder
	b.WriteString("\n<ul>\n")
	for _, p := range s.shop.products {
		if p.Status != "publish" {
			continue
		}
		state := "In stock"
		if p.stockStatus() == "outofstock" {
			state = "Out of stock"
		}
		fmt.Fprintf(&b, "<li>%s, €%s (%s)</li>\n", html.EscapeString(p.Name), money(p.price()), state)
	}
	b.WriteString("</ul>\n")
	return b.String()
}

// pageHead is the description a page has for search engines.
func pageHead(description string) string {
	return `<meta name="description" content="` + html.EscapeString(description) + `">`
}

// postHead is what a post's or a page's head says. Two pages are left with something to do, for
// the check-up to find: contact has no description, and delivery is hidden from search engines.
func postHead(p *wpPost) string {
	switch p.Slug {
	case "contact":
		return ""
	case "delivery":
		return `<meta name="robots" content="noindex">`
	}
	return pageHead(p.Title + ", from Example Org's workshop.")
}

func writeHTML(w http.ResponseWriter, status int, title, head, body string) {
	w.Header().Set("Content-Type", "text/html; charset=UTF-8")
	w.WriteHeader(status)
	fmt.Fprintf(w, `<!DOCTYPE html>
<html lang="en">
<head><meta charset="utf-8"><title>%s</title><meta name="generator" content="WordPress 6.8.1">%s</head>
<body>
<header><a href="/">Example Org</a> · <a href="/shop/">Shop</a> · <a href="/contact/">Contact</a></header>
<main>
%s
</main>
<footer>© Example Org · <a href="/delivery/">Delivery and returns</a></footer>
</body>
</html>
`, html.EscapeString(title), head, body)
}

func (s *Site) writeFeed(w http.ResponseWriter, base string) {
	w.Header().Set("Content-Type", "application/rss+xml; charset=UTF-8")
	var b strings.Builder
	for _, p := range s.wp.posts {
		if p.Status == "publish" && p.Type == "post" {
			fmt.Fprintf(&b, "<item><title>%s</title><link>%s/%s/</link><pubDate>%s</pubDate></item>\n",
				html.EscapeString(p.Title), base, p.Slug, p.Date.Format(time.RFC1123Z))
		}
	}
	fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0">
<channel>
<title>Example Org</title>
<link>%s</link>
<description>Notebooks, mugs and bags</description>
<generator>https://wordpress.org/?v=6.8.1</generator>
%s</channel>
</rss>
`, base, b.String())
}
