// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package preflight checks, from the machine the agent will run on, whether the control plane
// can be reached the way the agent needs: through the configured proxy if there is one, over TLS
// that the agent can trust, and with HTTP/2. It changes nothing and sends no credentials.
package preflight

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/enroll"
)

// Report is what one check found. Problems is empty when the agent can connect.
type Report struct {
	Target string // host:port that was checked
	Proxy  string // the proxy used, or "" for a direct connection

	Connected  bool
	TLSVersion string
	ALPN       string // "h2", "http/1.1" or "" when the server chose none
	Subject    string
	Issuer     string
	// TrustedBy says what vouches for the server: "the system's certificate authorities" or
	// "the authority named in the setup key". Empty when nothing does.
	TrustedBy string
	// ClientCertificateRequested is true when the server asked the agent to identify itself
	// with a certificate, as the control plane does. A proxy that inspects TLS does not.
	ClientCertificateRequested bool

	Problems []string
}

// OK reports whether nothing stands in the agent's way.
func (r Report) OK() bool { return len(r.Problems) == 0 }

// Options adjusts a check. The zero value is what the agent uses.
type Options struct {
	// Pin is the SHA-256 of the SubjectPublicKeyInfo of the authority the server must chain
	// to. Nil means the system roots decide.
	Pin []byte
	// Roots replaces the system roots.
	Roots *x509.CertPool
	// Proxy returns the proxy for a request; the default reads the environment.
	Proxy func(*http.Request) (*url.URL, error)
	// Now is the clock used to check certificates.
	Now func() time.Time
	// Timeout bounds the whole check. The default is 15 s.
	Timeout time.Duration
}

// Check examines the path to baseURL (an https URL).
func Check(ctx context.Context, baseURL string, opts Options) Report {
	var report Report
	u, err := url.Parse(baseURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		report.Problems = append(report.Problems, fmt.Sprintf("%q is not an https address", baseURL))
		return report
	}
	host := u.Hostname()
	port := u.Port()
	if port == "" {
		port = "443"
	}
	report.Target = net.JoinHostPort(host, port)

	timeout := opts.Timeout
	if timeout == 0 {
		timeout = 15 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	proxyFor := opts.Proxy
	if proxyFor == nil {
		proxyFor = http.ProxyFromEnvironment
	}

	conn, proxy, err := dial(ctx, u, report.Target, proxyFor)
	report.Proxy = proxy
	if err != nil {
		report.Problems = append(report.Problems, err.Error())
		return report
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}

	client := tls.Client(conn, &tls.Config{
		ServerName: host,
		NextProtos: []string{"h2", "http/1.1"},
		MinVersion: tls.VersionTLS12,
		// The certificate is judged below, so that a failure is reported, not just refused.
		InsecureSkipVerify: true, //nolint:gosec // verified explicitly after the handshake
		GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
			report.ClientCertificateRequested = true
			return &tls.Certificate{}, nil // preflight has no identity to present
		},
	})
	if err := client.HandshakeContext(ctx); err != nil {
		report.Problems = append(report.Problems, fmt.Sprintf(
			"the TLS handshake with %s failed: %v", report.Target, err))
		return report
	}
	state := client.ConnectionState()
	report.Connected = true
	report.TLSVersion = tls.VersionName(state.Version)
	report.ALPN = state.NegotiatedProtocol
	leaf := state.PeerCertificates[0]
	report.Subject = name(leaf.Subject.CommonName, leaf.Subject.Organization)
	report.Issuer = name(leaf.Issuer.CommonName, leaf.Issuer.Organization)

	report.TrustedBy, err = trust(state.PeerCertificates, host, opts, now())
	if err != nil {
		report.Problems = append(report.Problems, fmt.Sprintf(
			"the certificate %s presents is not trusted (issued by %q): %v. If this network "+
				"inspects TLS, exempt %s from inspection.", report.Target, report.Issuer, err, host))
	}
	if report.ALPN != "h2" {
		offered := report.ALPN
		if offered == "" {
			offered = "no protocol"
		}
		report.Problems = append(report.Problems, fmt.Sprintf(
			"%s offers %s, not HTTP/2, which the agent's connection needs. A proxy or load "+
				"balancer that ends TLS and speaks only HTTP/1.1 is in the way.", report.Target, offered))
	}
	return report
}

// trust says what vouches for the chain, or why nothing does.
func trust(chain []*x509.Certificate, host string, opts Options, now time.Time) (string, error) {
	if opts.Pin != nil {
		if err := enroll.VerifyPinned(chain, host, opts.Pin, now); err != nil {
			return "", err
		}
		return "the authority named in the setup key", nil
	}
	intermediates := x509.NewCertPool()
	for _, cert := range chain[1:] {
		intermediates.AddCert(cert)
	}
	_, err := chain[0].Verify(x509.VerifyOptions{
		Roots:         opts.Roots, // nil means the system roots
		Intermediates: intermediates,
		DNSName:       host,
		CurrentTime:   now,
	})
	if err != nil {
		return "", err
	}
	return "the system's certificate authorities", nil
}

// dial connects to target, through the proxy the environment names for u if there is one.
func dial(ctx context.Context, u *url.URL, target string,
	proxyFor func(*http.Request) (*url.URL, error)) (net.Conn, string, error) {
	var dialer net.Dialer
	proxy, err := proxyFor(&http.Request{URL: u})
	if err != nil {
		return nil, "", fmt.Errorf("the proxy settings cannot be read: %w", err)
	}
	if proxy == nil {
		conn, err := dialer.DialContext(ctx, "tcp", target)
		if err != nil {
			return nil, "", fmt.Errorf("%s cannot be reached directly: %w", target, err)
		}
		return conn, "", nil
	}

	shown := proxy.Redacted()
	if proxy.Scheme != "http" {
		return nil, shown, fmt.Errorf("the proxy %s uses a scheme this check does not support", shown)
	}
	address := proxy.Host
	if proxy.Port() == "" {
		address = net.JoinHostPort(proxy.Hostname(), "80")
	}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, shown, fmt.Errorf("the proxy %s cannot be reached: %w", shown, err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	request := &http.Request{
		Method: http.MethodConnect,
		URL:    &url.URL{Opaque: target},
		Host:   target,
		Header: http.Header{},
	}
	if user := proxy.User; user != nil {
		password, _ := user.Password()
		request.SetBasicAuth(user.Username(), password)
		request.Header.Set("Proxy-Authorization", request.Header.Get("Authorization"))
		request.Header.Del("Authorization")
	}
	if err := request.Write(conn); err != nil {
		conn.Close()
		return nil, shown, fmt.Errorf("the proxy %s closed the connection: %w", shown, err)
	}
	reader := bufio.NewReader(conn)
	response, err := http.ReadResponse(reader, request)
	if err != nil {
		conn.Close()
		return nil, shown, fmt.Errorf("the proxy %s gave no usable answer: %w", shown, err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		conn.Close()
		hint := ""
		if response.StatusCode == http.StatusProxyAuthRequired {
			hint = " (it wants credentials: put them in the proxy address)"
		}
		return nil, shown, fmt.Errorf("the proxy %s refused to connect to %s: %s%s",
			shown, target, response.Status, hint)
	}
	if reader.Buffered() > 0 {
		conn.Close()
		return nil, shown, errors.New("the proxy sent data before the tunnel was used")
	}
	return conn, shown, nil
}

func name(commonName string, organisation []string) string {
	if commonName != "" && len(organisation) > 0 {
		return commonName + " (" + strings.Join(organisation, ", ") + ")"
	}
	if commonName != "" {
		return commonName
	}
	return strings.Join(organisation, ", ")
}

// String renders the report for a terminal.
func (r Report) String() string {
	var b strings.Builder
	line := func(label, value string) {
		if value != "" {
			fmt.Fprintf(&b, "  %-22s %s\n", label, value)
		}
	}
	line("control plane", r.Target)
	if r.Proxy != "" {
		line("through proxy", r.Proxy)
	} else if r.Target != "" {
		line("through proxy", "none (direct connection)")
	}
	if r.Connected {
		line("TLS", r.TLSVersion)
		protocol := r.ALPN
		if protocol == "" {
			protocol = "none offered"
		}
		line("protocol", protocol)
		line("certificate for", r.Subject)
		line("issued by", r.Issuer)
		trusted := r.TrustedBy
		if trusted == "" {
			trusted = "nothing this agent trusts"
		}
		line("trusted by", trusted)
		asked := "no"
		if r.ClientCertificateRequested {
			asked = "yes"
		}
		line("asks for a certificate", asked)
	}
	if r.OK() {
		b.WriteString("\nThe agent can connect from here.\n")
		return b.String()
	}
	b.WriteString("\nThe agent cannot connect from here:\n")
	for _, problem := range r.Problems {
		fmt.Fprintf(&b, "  - %s\n", problem)
	}
	return b.String()
}
