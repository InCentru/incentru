// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package siem

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// selfSigned writes a certificate for 127.0.0.1 and returns it for a server and as a CA file.
func selfSigned(t *testing.T) (tls.Certificate, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "siem.example.org"},
		DNSNames:     []string{"siem.example.org"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IsCA:         true, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, ca
}

var header = regexp.MustCompile(`^<(\d+)>1 \d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z host-1 incentru \d+ (\w+) - `)

func TestSyslogTLS(t *testing.T) {
	cert, ca := selfSigned(t)
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan string, 2)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		r := bufio.NewReader(c)
		for i := 0; i < 2; i++ {
			n, err := r.ReadString(' ')
			if err != nil {
				return
			}
			size, _ := strconv.Atoi(strings.TrimSpace(n))
			buf := make([]byte, size)
			if _, err := io.ReadFull(r, buf); err != nil {
				return
			}
			got <- string(buf)
		}
	}()

	cfg, err := TLSConfig(ca, "", "", "siem.example.org")
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewSyslog("tls://"+ln.Addr().String(), cfg, "host-1")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, ev := range []Event{CEF.Entry([]byte(readLine), "host-1"), CEF.Alert(Alert{Problem: "cut"}, "host-1")} {
		if err := s.Send(ev); err != nil {
			t.Fatal(err)
		}
	}
	for i, want := range []struct {
		pri   int
		msgid string
	}{{13*8 + 6, "activity"}, {13*8 + 2, "chain"}} {
		select {
		case msg := <-got:
			m := header.FindStringSubmatch(msg)
			if m == nil || m[1] != fmt.Sprint(want.pri) || m[2] != want.msgid || !strings.Contains(msg, " - CEF:0|InCentru|") {
				t.Fatalf("message %d: %q", i, msg)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no message")
		}
	}
}

func TestSyslogTLSRefusesAnUnknownServer(t *testing.T) {
	cert, _ := selfSigned(t)
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { _ = c.(*tls.Conn).Handshake(); c.Close() }()
		}
	}()
	_, otherCA := selfSigned(t)
	cfg, err := TLSConfig(otherCA, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	s, _ := NewSyslog("tls://"+ln.Addr().String(), cfg, "host-1")
	if err := s.Send(JSONL.Entry([]byte(readLine), "")); err == nil {
		t.Fatal("sent to a server whose certificate is not trusted")
	}
}

func TestSyslogUDP(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	s, err := NewSyslog("udp://"+pc.LocalAddr().String(), nil, "host-1")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Send(JSONL.Entry([]byte(readLine), "host-1")); err != nil {
		t.Fatal(err)
	}
	_ = pc.SetReadDeadline(time.Now().Add(5 * time.Second))
	buf := make([]byte, 4096)
	n, _, err := pc.ReadFrom(buf)
	if err != nil {
		t.Fatal(err)
	}
	msg := string(buf[:n])
	if m := header.FindStringSubmatch(msg); m == nil || m[1] != "110" || !strings.HasSuffix(msg, " - "+readLine) {
		t.Fatalf("got %q", msg)
	}
}

func TestNewSyslogAddresses(t *testing.T) {
	for raw, addr := range map[string]string{
		"tls://siem.example.org":      "siem.example.org:6514",
		"tcp://siem.example.org":      "siem.example.org:601",
		"udp://siem.example.org:1514": "siem.example.org:1514",
	} {
		s, err := NewSyslog(raw, nil, "h")
		if err != nil || s.addr != addr {
			t.Errorf("%s: %v %v", raw, s, err)
		}
	}
	for _, raw := range []string{"http://siem.example.org", "siem.example.org", "tcp://siem.example.org/x"} {
		if _, err := NewSyslog(raw, nil, "h"); err == nil {
			t.Errorf("%s accepted", raw)
		}
	}
	if _, err := NewSyslog("udp://siem.example.org", &tls.Config{}, "h"); err == nil {
		t.Error("udp with certificates accepted")
	}
}
