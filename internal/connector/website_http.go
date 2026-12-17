// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/version"
)

const (
	websiteTimeout = 15 * time.Second
	// websiteBodyLimit is the most of a page that is read.
	websiteBodyLimit = 2 << 20
	websiteRedirects = 10
)

func websiteUserAgent() string {
	return "incentru-website-check/" + version.Version + " (+https://github.com/InCentru/incentru)"
}

func (w Website) dialer() func(ctx context.Context, network, address string) (net.Conn, error) {
	if w.Dial != nil {
		return w.Dial
	}
	return (&net.Dialer{Timeout: websiteTimeout}).DialContext
}

// client is an HTTP client that follows up to ten redirects, or none when follow is false.
func (w Website) client(follow bool) *http.Client {
	tr := &http.Transport{
		DialContext:         w.dialer(),
		TLSClientConfig:     &tls.Config{RootCAs: w.RootCAs, MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout: websiteTimeout,
		DisableKeepAlives:   true,
	}
	return &http.Client{
		Transport: tr,
		Timeout:   websiteTimeout,
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			if !follow {
				return http.ErrUseLastResponse
			}
			if len(via) >= websiteRedirects {
				return errors.New("too many redirects")
			}
			return nil
		},
	}
}

// fetch requests u and reads up to websiteBodyLimit of the answer.
func (w Website) fetch(ctx context.Context, c *http.Client, method, u string) (*http.Response, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, u, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", websiteUserAgent())
	resp, err := c.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, websiteBodyLimit))
	return resp, body, nil
}

type siteStatus struct {
	Address string `json:"address"`
	// Answered is true when the site gave any HTTP answer.
	Answered bool `json:"-"`
	Up       bool `json:"up"`
	Status   int  `json:"status,omitempty"`
	// Seconds is the time to the first answer, rounded to a tenth.
	Seconds       float64  `json:"seconds,omitempty"`
	FinalURL      string   `json:"final_url,omitempty"`
	HTTPSRedirect bool     `json:"https_redirect"`
	Says          []string `json:"says"`
}

// status requests the site's address and, for an https site on the usual port, checks that the
// plain http address moves visitors to https.
func (w Website) status(ctx context.Context, s site) siteStatus {
	st := siteStatus{Address: s.Name, HTTPSRedirect: true}
	start := time.Now()
	resp, _, err := w.fetch(ctx, w.client(true), http.MethodGet, s.URL.String())
	if err != nil {
		st.Says = []string{s.Name + " does not answer"}
		if isCertError(err) {
			st.Says = []string{s.Name + " does not answer: its certificate is not trusted"}
		}
		return st
	}
	elapsed := time.Since(start)
	st.Answered = true
	st.Status = resp.StatusCode
	st.Seconds = float64(elapsed.Round(100*time.Millisecond).Milliseconds()) / 1000
	st.FinalURL = resp.Request.URL.String()
	st.Up = resp.StatusCode < 500
	if st.Up {
		st.Says = []string{fmt.Sprintf("%s answers in %s", s.Name, secondsWords(elapsed))}
	} else {
		st.Says = []string{fmt.Sprintf("%s answers with an error (%d)", s.Name, resp.StatusCode)}
	}
	if resp.StatusCode == http.StatusNotFound {
		st.Says = []string{fmt.Sprintf("%s answers, but the page is not found (404)", s.Name)}
	}
	if plainURL := httpAddress(s); plainURL != "" {
		if r, _, err := w.fetch(ctx, w.client(true), http.MethodGet, plainURL); err == nil &&
			r.Request.URL.Scheme == "http" {
			st.HTTPSRedirect = false
			st.Says = append(st.Says, plainURL+" does not move visitors to https")
		}
	}
	return st
}

// httpAddress is the plain http address whose redirect is checked: the address itself when it is
// http, the same host and path on port 80 when it is https on the usual port, otherwise none.
func httpAddress(s site) string {
	u := *s.URL
	switch {
	case u.Scheme == "http":
		return u.String()
	case u.Port() == "":
		u.Scheme = "http"
		return u.String()
	}
	return ""
}

func isCertError(err error) bool {
	var cv *tls.CertificateVerificationError
	var ua x509.UnknownAuthorityError
	var hn x509.HostnameError
	var ci x509.CertificateInvalidError
	return errors.As(err, &cv) || errors.As(err, &ua) || errors.As(err, &hn) || errors.As(err, &ci)
}

type certInfo struct {
	Address     string    `json:"address"`
	Found       bool      `json:"found"`
	Issuer      string    `json:"issuer,omitempty"`
	ValidFrom   time.Time `json:"valid_from,omitzero"`
	Expires     time.Time `json:"expires,omitzero"`
	DaysLeft    int       `json:"days_left"`
	Names       []string  `json:"covers,omitempty"`
	NameMatches bool      `json:"covers_host"`
	Trusted     bool      `json:"trusted"`
	Says        []string  `json:"says"`
}

// certificate reads the certificate the site's host shows on its https port, even an untrusted
// one, and says whether browsers would accept it.
func (w Website) certificate(ctx context.Context, s site) certInfo {
	host := s.host()
	port := "443"
	if s.URL.Scheme == "https" && s.URL.Port() != "" {
		port = s.URL.Port()
	}
	ci := certInfo{Address: s.Name}
	dctx, cancel := context.WithTimeout(ctx, websiteTimeout)
	defer cancel()
	raw, err := w.dialer()(dctx, "tcp", net.JoinHostPort(host, port))
	if err != nil {
		ci.Says = []string{host + " has no certificate: it does not answer on https"}
		return ci
	}
	defer raw.Close()
	if dl, ok := dctx.Deadline(); ok {
		_ = raw.SetDeadline(dl)
	}
	tc := tls.Client(raw, &tls.Config{ServerName: host, InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}) //nolint:gosec // verified below, so an untrusted certificate can still be described
	if err := tc.HandshakeContext(dctx); err != nil {
		ci.Says = []string{host + " has no certificate that could be read"}
		return ci
	}
	chain := tc.ConnectionState().PeerCertificates
	if len(chain) == 0 {
		ci.Says = []string{host + " has no certificate that could be read"}
		return ci
	}
	leaf := chain[0]
	ci.Found = true
	ci.Issuer = leaf.Issuer.CommonName
	if len(leaf.Issuer.Organization) > 0 {
		ci.Issuer = leaf.Issuer.Organization[0]
	}
	ci.ValidFrom, ci.Expires = leaf.NotBefore.UTC(), leaf.NotAfter.UTC()
	ci.Names = leaf.DNSNames
	ci.NameMatches = leaf.VerifyHostname(host) == nil
	inter := x509.NewCertPool()
	for _, c := range chain[1:] {
		inter.AddCert(c)
	}
	_, verr := leaf.Verify(x509.VerifyOptions{Roots: w.RootCAs, Intermediates: inter, CurrentTime: w.now()})
	ci.Trusted = verr == nil
	now := w.now()
	ci.DaysLeft = daysUntil(ci.Expires, now)
	switch {
	case ci.DaysLeft < 0:
		ci.Says = []string{fmt.Sprintf("The certificate for %s ran out on %s", host, dateWords(ci.Expires, now))}
	default:
		ci.Says = []string{fmt.Sprintf("The certificate for %s runs out on %s (%s)", host,
			dateWords(ci.Expires, now), daysWords(ci.DaysLeft))}
	}
	if !ci.NameMatches {
		ci.Says = append(ci.Says, "The certificate does not cover "+host)
	}
	if !ci.Trusted && ci.DaysLeft >= 0 {
		ci.Says = append(ci.Says, "The certificate for "+host+" is not trusted by browsers")
	}
	return ci
}

// sameSite reports whether u is on the host of base, http and https alike, and on the same port
// when either names one.
func sameSite(u, base *url.URL) bool {
	return strings.EqualFold(u.Hostname(), base.Hostname()) && u.Port() == base.Port()
}
