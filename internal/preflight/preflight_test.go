// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package preflight

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// server starts a TLS server. configure may adjust it before it starts.
func server(t *testing.T, http2 bool, configure func(*httptest.Server)) (*httptest.Server, *x509.CertPool) {
	t.Helper()
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	s.EnableHTTP2 = http2
	if configure != nil {
		configure(s)
	}
	s.StartTLS()
	t.Cleanup(s.Close)
	roots := x509.NewCertPool()
	roots.AddCert(s.Certificate())
	return s, roots
}

func direct(*http.Request) (*url.URL, error) { return nil, nil }

func mentions(t *testing.T, r Report, phrases ...string) {
	t.Helper()
	all := strings.Join(r.Problems, "\n")
	for _, phrase := range phrases {
		if !strings.Contains(all, phrase) {
			t.Errorf("problems do not mention %q:\n%s", phrase, all)
		}
	}
}

func TestAReachableTrustedHTTP2ServerPasses(t *testing.T) {
	s, roots := server(t, true, nil)
	r := Check(context.Background(), s.URL, Options{Roots: roots, Proxy: direct})
	if !r.OK() {
		t.Fatalf("problems: %v", r.Problems)
	}
	if !r.Connected || r.ALPN != "h2" || r.Proxy != "" || r.ClientCertificateRequested ||
		r.TrustedBy != "the system's certificate authorities" || !strings.HasPrefix(r.TLSVersion, "TLS 1.") {
		t.Errorf("report: %+v", r)
	}
	if r.Issuer == "" || r.Target != strings.TrimPrefix(s.URL, "https://") {
		t.Errorf("issuer %q, target %q", r.Issuer, r.Target)
	}
	if text := r.String(); !strings.Contains(text, "The agent can connect from here.") ||
		!strings.Contains(text, "none (direct connection)") {
		t.Errorf("rendered as:\n%s", text)
	}
}

func TestAnHTTP1OnlyPathIsNamed(t *testing.T) {
	s, roots := server(t, false, nil)
	r := Check(context.Background(), s.URL, Options{Roots: roots, Proxy: direct})
	if r.OK() || r.ALPN == "h2" {
		t.Fatalf("an HTTP/1.1-only server passed: %+v", r)
	}
	mentions(t, r, "not HTTP/2", "speaks only HTTP/1.1")
	if len(r.Problems) != 1 {
		t.Errorf("the certificate is trusted here; only the protocol is wrong: %v", r.Problems)
	}
	if !strings.Contains(r.String(), "The agent cannot connect from here:") {
		t.Errorf("rendered as:\n%s", r.String())
	}
}

func TestAnUntrustedCertificateNamesItsIssuer(t *testing.T) {
	s, _ := server(t, true, nil) // signed by nobody the system trusts
	r := Check(context.Background(), s.URL, Options{Proxy: direct})
	if r.OK() || r.TrustedBy != "" {
		t.Fatalf("an untrusted server passed: %+v", r)
	}
	mentions(t, r, "is not trusted", r.Issuer, "inspects TLS")
	if !r.Connected || r.Issuer == "" {
		t.Errorf("the handshake details should still be reported: %+v", r)
	}
}

func TestAPinDecidesInsteadOfTheSystemRoots(t *testing.T) {
	s, _ := server(t, true, nil)
	pin := sha256.Sum256(s.Certificate().RawSubjectPublicKeyInfo)
	r := Check(context.Background(), s.URL, Options{Pin: pin[:], Proxy: direct})
	if !r.OK() || r.TrustedBy != "the authority named in the setup key" {
		t.Errorf("the pinned server: %+v", r)
	}

	other := sha256.Sum256([]byte("another authority"))
	r = Check(context.Background(), s.URL, Options{Pin: other[:], Proxy: direct})
	if r.OK() {
		t.Fatal("a server that does not match the pin passed")
	}
	mentions(t, r, "authority named in the setup key")
}

func TestARequestForAClientCertificateIsReported(t *testing.T) {
	s, roots := server(t, true, func(s *httptest.Server) {
		s.TLS = &tls.Config{ClientAuth: tls.RequestClientCert}
	})
	r := Check(context.Background(), s.URL, Options{Roots: roots, Proxy: direct})
	if !r.OK() || !r.ClientCertificateRequested {
		t.Errorf("report: %+v", r)
	}
	if !strings.Contains(r.String(), "asks for a certificate yes") {
		t.Errorf("rendered as:\n%s", r.String())
	}
}

// connectProxy is a minimal HTTP proxy: it tunnels CONNECT requests and reports the targets it
// was asked for.
func connectProxy(t *testing.T) (*url.URL, <-chan string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	targets := make(chan string, 8)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				reader := bufio.NewReader(conn)
				request, err := http.ReadRequest(reader)
				if err != nil || request.Method != http.MethodConnect {
					return
				}
				targets <- request.Host
				upstream, err := net.Dial("tcp", request.Host)
				if err != nil {
					return
				}
				defer upstream.Close()
				_, _ = io.WriteString(conn, "HTTP/1.1 200 Connection established\r\n\r\n")
				go func() { _, _ = io.Copy(upstream, reader) }()
				_, _ = io.Copy(conn, upstream)
			}()
		}
	}()
	return &url.URL{Scheme: "http", Host: listener.Addr().String()}, targets
}

func TestThroughAProxy(t *testing.T) {
	s, roots := server(t, true, nil)
	proxy, targets := connectProxy(t)
	r := Check(context.Background(), s.URL, Options{
		Roots: roots,
		Proxy: func(*http.Request) (*url.URL, error) { return proxy, nil },
	})
	if !r.OK() || r.ALPN != "h2" || r.Proxy != proxy.String() {
		t.Fatalf("report: %+v", r)
	}
	select {
	case asked := <-targets:
		if asked != r.Target {
			t.Errorf("the proxy was asked for %s, want %s", asked, r.Target)
		}
	default:
		t.Error("the connection did not go through the proxy")
	}
	if !strings.Contains(r.String(), "through proxy") || strings.Contains(r.String(), "none (direct") {
		t.Errorf("rendered as:\n%s", r.String())
	}
}

func TestAProxyThatRefuses(t *testing.T) {
	s, roots := server(t, true, nil)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_, _ = http.ReadRequest(bufio.NewReader(conn))
			_, _ = io.WriteString(conn,
				"HTTP/1.1 407 Proxy Authentication Required\r\nContent-Length: 0\r\n\r\n")
			conn.Close()
		}
	}()
	proxy := &url.URL{Scheme: "http", Host: listener.Addr().String(), User: url.UserPassword("u", "secret-pw")}
	r := Check(context.Background(), s.URL, Options{
		Roots: roots,
		Proxy: func(*http.Request) (*url.URL, error) { return proxy, nil },
	})
	if r.OK() || r.Connected {
		t.Fatalf("report: %+v", r)
	}
	mentions(t, r, "refused to connect", "407", "wants credentials")
	if strings.Contains(r.String()+strings.Join(r.Problems, ""), "secret-pw") {
		t.Error("the report shows the proxy password")
	}
}

func TestWhatCannotBeChecked(t *testing.T) {
	// A port nothing listens on.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := listener.Addr().String()
	listener.Close()

	for _, c := range []struct{ target, says string }{
		{"http://cp.example.test", "not an https address"},
		{"cp.example.test", "not an https address"},
		{"https://", "not an https address"},
		{"https://" + closed, "cannot be reached directly"},
	} {
		r := Check(context.Background(), c.target, Options{Proxy: direct})
		if r.OK() || r.Connected {
			t.Errorf("%s: %+v", c.target, r)
		}
		mentions(t, r, c.says)
	}

	// A server that is not TLS at all.
	plain := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer plain.Close()
	r := Check(context.Background(), "https://"+strings.TrimPrefix(plain.URL, "http://"), Options{Proxy: direct})
	if r.OK() || r.Connected {
		t.Errorf("a plain HTTP server: %+v", r)
	}
	mentions(t, r, "TLS handshake")
}
