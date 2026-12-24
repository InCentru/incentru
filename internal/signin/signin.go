// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package signin asks a system that needs no registered app for a password of incentru's own,
// which a person approves on the system's own page: an application password of a WordPress site,
// or an app password of a Nextcloud.
//
// A WordPress site sends the password back in the address of a page on this computer. A
// Nextcloud keeps it until incentru asks for it with a token only incentru has. The package holds
// neither: it finds the page to open, checks that everything a site answers is about that same
// site, and leaves the state and the password to its caller.
package signin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
)

const (
	// timeout bounds one question to a site, with its redirects.
	timeout = 15 * time.Second
	// maxBody is the most read of one answer. A site with many plugins has a long API index.
	maxBody = 4 << 20
	// maxRedirects is how many redirects of one question are followed.
	maxRedirects = 5
	// maxPassword bounds a user name or password a site gives.
	maxPassword = 256
	// appName is what the site shows the person, and the name it gives the password.
	appName = "incentru"
	// appID is the UUID WordPress keeps with every application password made for incentru.
	appID = "49c4f975-b144-4593-8304-cf636b506c0c"
	// minWordPress is the first WordPress that sends the browser back to a page on this computer.
	minWordPress = 7
	// authorizePath ends the address of the page where WordPress makes an application password.
	authorizePath = "/wp-admin/authorize-application.php"
	// loginFlowPath starts Nextcloud's login flow v2.
	loginFlowPath = "/index.php/login/v2"
)

// Error is why a sign-in cannot start or finish, in words for the person.
type Error struct {
	Format string
	Args   []any
	// ByHand says the button cannot work with this system: the person makes the password
	// there and types it.
	ByHand bool
}

func (e *Error) Error() string { return fmt.Sprintf(e.Format, e.Args...) }

func failf(format string, a ...any) error   { return &Error{Format: format, Args: a} }
func byHandf(format string, a ...any) error { return &Error{Format: format, Args: a, ByHand: true} }

// Poll is where a Nextcloud gives the password once the person approved, and the token to ask
// with. The token is a secret.
type Poll struct {
	Endpoint string
	Token    string
}

// Started is a sign-in the person can approve.
type Started struct {
	// URL is the page to open in the browser.
	URL string
	// Address is the address the site answers at, without a slash at the end.
	Address string
	// Site is what a WordPress site calls itself, to compare its answer with.
	Site string
	// Poll is set for a Nextcloud.
	Poll Poll
}

// Answer is what a site gives once the person approved.
type Answer struct {
	Username string
	Password string
}

// Start finds the page where the person approves a password for incentru at address. For
// WordPress, back is the page on this computer the browser comes back to, and state what tells
// that answer from any other. Nextcloud uses neither.
func Start(ctx context.Context, client *http.Client, kind, address, back, state string) (Started, error) {
	at, err := siteAddress(address)
	if err != nil {
		return Started{}, err
	}
	switch kind {
	case contract.SignInWordPress:
		return startWordPress(ctx, client, at, back, state)
	case contract.SignInNextcloud:
		return startNextcloud(ctx, client, at)
	}
	return Started{}, fmt.Errorf("unknown sign-in type %q", kind)
}

// siteAddress reads the address of a site as a person types it.
func siteAddress(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil {
		return nil, failf("The system's address is not complete. Check it.")
	}
	return &url.URL{Scheme: u.Scheme, Host: u.Host, Path: strings.TrimRight(u.Path, "/")}, nil
}

// SameSite says whether to is an address of the site at from: the same host, whatever its case
// and with or without www., on the same port, and never without encryption when from has it.
func SameSite(from, to *url.URL) bool {
	if !sameHost(from.Hostname(), to.Hostname()) {
		return false
	}
	switch {
	case from.Scheme == to.Scheme:
		return port(from) == port(to)
	case from.Scheme == "http" && to.Scheme == "https":
		return port(from) == "80" && port(to) == "443" || from.Port() != "" && from.Port() == to.Port()
	}
	return false
}

func sameHost(a, b string) bool {
	bare := func(h string) string {
		return strings.TrimPrefix(strings.TrimSuffix(strings.ToLower(h), "."), "www.")
	}
	return a != "" && bare(a) == bare(b)
}

func port(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if u.Scheme == "http" {
		return "80"
	}
	return "443"
}

// localSuffixes end the names of machines on a local network.
var localSuffixes = []string{".local", ".lan", ".internal", ".home.arpa", ".localhost"}

// private says whether a password may travel to u: encrypted, or without leaving the local
// network.
func private(u *url.URL) bool {
	if u.Scheme == "https" {
		return true
	}
	h := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if ip, err := netip.ParseAddr(h); err == nil {
		ip = ip.Unmap()
		return ip.IsLoopback() || ip.IsPrivate()
	}
	return !strings.Contains(h, ".") || slices.ContainsFunc(localSuffixes, func(s string) bool { return strings.HasSuffix(h, s) })
}

func notEncrypted() error {
	return byHandf("This address is not encrypted (http), so a password could be read on its way. Use the https address.")
}

// ask sends one question without a body, follows redirects that stay on the site and returns the
// address that answered, its status and its body.
func ask(ctx context.Context, client *http.Client, method string, at *url.URL) (*url.URL, int, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for range maxRedirects + 1 {
		status, header, body, err := send(ctx, client, method, at, nil)
		if err != nil {
			return nil, 0, nil, cannotReach(at, err)
		}
		to := header.Get("Location")
		if status < 300 || status > 399 || to == "" {
			return at, status, body, nil
		}
		next, err := at.Parse(to)
		if err != nil {
			return nil, 0, nil, failf("%s sends to an address that is not one.", at.Host)
		}
		if !SameSite(at, next) {
			return nil, 0, nil, failf("%s sends to another site, %s. Use the address of the site itself.", at.Host, next.Scheme+"://"+next.Host)
		}
		at = next
	}
	return nil, 0, nil, failf("%s sends from one address to the next without end.", at.Host)
}

// send sends one request and follows no redirect: where to go next is for the caller to check.
func send(ctx context.Context, client *http.Client, method string, at *url.URL, form url.Values) (int, http.Header, []byte, error) {
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	var in io.Reader
	if form != nil {
		in = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, at.String(), in)
	if err != nil {
		return 0, nil, nil, err
	}
	// Nextcloud shows this name to the person and gives it to the password it makes.
	req.Header.Set("User-Agent", appName)
	req.Header.Set("Accept", "application/json, text/html;q=0.9, */*;q=0.8")
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := c.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return 0, nil, nil, err
	}
	return resp.StatusCode, resp.Header, body, nil
}

// cannotReach says why at did not answer, without the address asked, which a failed request
// names in full.
func cannotReach(at *url.URL, err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	var ne net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &ne) && ne.Timeout() {
		return failf("%s did not answer in time. Check the address.", at.Host)
	}
	return failf("Can't reach %s: %s", at.Host, err.Error())
}

func startWordPress(ctx context.Context, client *http.Client, at *url.URL, back, state string) (Started, error) {
	const api = "/wp-json/"
	asked := at.JoinPath(api)
	asked.RawQuery = "_fields=namespaces,authentication"
	from, status, body, err := ask(ctx, client, http.MethodGet, asked)
	if err != nil {
		return Started{}, err
	}
	if p, ok := strings.CutSuffix(strings.TrimRight(from.Path, "/")+"/", api); ok {
		at = &url.URL{Scheme: from.Scheme, Host: from.Host, Path: p}
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return Started{}, byHandf("This site keeps its WordPress API closed, often with a security plugin, so the button can't work here.")
	}
	var index struct {
		Namespaces     []string        `json:"namespaces"`
		Authentication json.RawMessage `json:"authentication"`
	}
	if status != http.StatusOK || json.Unmarshal(body, &index) != nil || !slices.Contains(index.Namespaces, "wp/v2") {
		return Started{}, byHandf("No WordPress API answers at %s. Check the address, and in WordPress, under Settings → Permalinks, choose anything but Plain.", at.String())
	}
	// PHP writes an empty array as a list, so "authentication" is not always an object.
	var auth struct {
		Passwords struct {
			Endpoints struct {
				Authorization string `json:"authorization"`
			} `json:"endpoints"`
		} `json:"application-passwords"`
	}
	_ = json.Unmarshal(index.Authentication, &auth)
	page := auth.Passwords.Endpoints.Authorization
	if page == "" {
		if !private(at) {
			return Started{}, notEncrypted()
		}
		return Started{}, byHandf("This site has application passwords turned off, so neither the button nor a password you make can work here. A security plugin or the site's host may have done that: turn them on, then try again.")
	}
	u, err := url.Parse(page)
	if err != nil || !SameSite(at, u) {
		// A site that names another's page would have the person approve there, and the
		// password of that site end up with this one.
		return Started{}, byHandf("This site gives a sign-in page at another address, so the button can't be trusted here. Check the address.")
	}
	if !private(at) || !private(u) {
		return Started{}, notEncrypted()
	}
	if v, ok := wordPressVersion(ctx, client, at); ok && v < minWordPress {
		return Started{}, byHandf("This site runs an older WordPress. The button needs WordPress %d.0 or newer.", minWordPress)
	}
	q := u.Query()
	q.Set("app_name", appName)
	q.Set("app_id", appID)
	q.Set("success_url", back+"?"+url.Values{"state": {state}}.Encode())
	q.Set("reject_url", back+"?"+url.Values{"state": {state}, "error": {"access_denied"}}.Encode())
	u.RawQuery = q.Encode()
	site := &url.URL{Scheme: u.Scheme, Host: u.Host}
	if p, ok := strings.CutSuffix(u.Path, authorizePath); ok {
		site.Path = p
	}
	return Started{URL: u.String(), Address: at.String(), Site: site.String()}, nil
}

var (
	metaTag       = regexp.MustCompile(`(?i)<meta\s[^>]*>`)
	generatorName = regexp.MustCompile(`(?i)\bname\s*=\s*["']?generator\b`)
	generatorSays = regexp.MustCompile(`(?i)\bcontent\s*=\s*["']?WordPress (\d+)`)
)

// wordPressVersion is the major version the site's home page names, when it names one. Many
// sites hide it.
func wordPressVersion(ctx context.Context, client *http.Client, at *url.URL) (int, bool) {
	_, status, body, err := ask(ctx, client, http.MethodGet, at.JoinPath("/"))
	if err != nil || status != http.StatusOK {
		return 0, false
	}
	for _, tag := range metaTag.FindAll(body, -1) {
		if m := generatorSays.FindSubmatch(tag); m != nil && generatorName.Match(tag) {
			v, err := strconv.Atoi(string(m[1]))
			return v, err == nil
		}
	}
	return 0, false
}

// CheckSite refuses an answer of a WordPress site that is not about site, the Site of the
// sign-in that was started.
func CheckSite(site, answered string) error {
	a, err := url.Parse(site)
	b, err2 := url.Parse(answered)
	if err != nil || err2 != nil || !SameSite(a, b) {
		return failf("The answer came from another site than the one you signed in to. Sign in again.")
	}
	return nil
}

func startNextcloud(ctx context.Context, client *http.Client, at *url.URL) (Started, error) {
	from, status, body, err := ask(ctx, client, http.MethodPost, at.JoinPath(loginFlowPath))
	if err != nil {
		return Started{}, err
	}
	if p, ok := strings.CutSuffix(from.Path, loginFlowPath); ok {
		at = &url.URL{Scheme: from.Scheme, Host: from.Host, Path: p}
	}
	var flow struct {
		Poll struct {
			Token    string `json:"token"`
			Endpoint string `json:"endpoint"`
		} `json:"poll"`
		Login string `json:"login"`
	}
	if status != http.StatusOK || json.Unmarshal(body, &flow) != nil || flow.Login == "" || flow.Poll.Token == "" || flow.Poll.Endpoint == "" {
		return Started{}, byHandf("No Nextcloud that signs apps in answers at %s. Check the address, or make the app password yourself.", at.String())
	}
	if !private(at) {
		return Started{}, notEncrypted()
	}
	login, err := onSite(at, flow.Login)
	if err != nil {
		return Started{}, err
	}
	poll, err := onSite(at, flow.Poll.Endpoint)
	if err != nil {
		return Started{}, err
	}
	return Started{URL: login, Address: at.String(), Site: at.String(), Poll: Poll{Endpoint: poll, Token: flow.Poll.Token}}, nil
}

// onSite is the page raw names, on the scheme, host and port at was checked with. A Nextcloud
// behind a proxy often calls itself http, or leaves the port out; one that names another host is
// refused.
func onSite(at *url.URL, raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return "", failf("%s gives a sign-in page whose address is not one.", at.Host)
	}
	if !sameHost(at.Hostname(), u.Hostname()) {
		return "", failf("This Nextcloud calls itself %s. Use that address.", u.Host)
	}
	u.Scheme, u.Host, u.User, u.Fragment = at.Scheme, at.Host, nil, ""
	return u.String(), nil
}

// Ask asks a Nextcloud for the password of a sign-in. waiting is true while the person has not
// approved, and when the Nextcloud cannot be reached for a moment. It gives the password once.
func Ask(ctx context.Context, client *http.Client, p Poll) (a Answer, waiting bool, err error) {
	at, err := url.Parse(p.Endpoint)
	if err != nil {
		return Answer{}, false, failf("The sign-in did not finish. Try again.")
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	status, _, body, err := send(ctx, client, http.MethodPost, at, url.Values{"token": {p.Token}})
	if err != nil || status == http.StatusNotFound || status == http.StatusTooManyRequests || status >= 500 {
		return Answer{}, true, nil
	}
	var got struct {
		Server   string `json:"server"`
		Login    string `json:"loginName"`
		Password string `json:"appPassword"`
	}
	if status != http.StatusOK || json.Unmarshal(body, &got) != nil || got.Login == "" || got.Password == "" ||
		len(got.Login) > maxPassword || len(got.Password) > maxPassword {
		return Answer{}, false, failf("The sign-in did not finish: %s gave no password.", at.Host)
	}
	if s, err := url.Parse(got.Server); err != nil || !sameHost(at.Hostname(), s.Hostname()) {
		return Answer{}, false, failf("The answer came from another site than the one you signed in to. Sign in again.")
	}
	return Answer{Username: got.Login, Password: got.Password}, false, nil
}
