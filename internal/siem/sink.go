// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package siem

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/named"
)

// Sink is where events go.
type Sink interface {
	Send(Event) error
	Close() error
}

// Writer is a Sink that writes one event per line.
type Writer struct {
	W io.Writer
	// C is closed by Close when set.
	C io.Closer
}

// OpenFile opens path for appending events to, creating it readable by its owner only.
func OpenFile(path string) (*Writer, error) {
	f, err := named.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	return &Writer{W: f, C: f}, nil
}

// Send writes the event and a newline.
func (w *Writer) Send(ev Event) error {
	_, err := w.W.Write(append(ev.Data[:len(ev.Data):len(ev.Data)], '\n'))
	return err
}

// Close closes the file, if any.
func (w *Writer) Close() error {
	if w.C != nil {
		return w.C.Close()
	}
	return nil
}

// Syslog is a Sink that sends events to a syslog server as RFC 5424 messages: over TLS (RFC
// 5425), over TCP with octet counting (RFC 6587), or one per UDP datagram (RFC 5426). Messages use
// facility 13, log audit.
type Syslog struct {
	network string // "tcp" or "udp"
	addr    string
	tls     *tls.Config
	host    string
	pid     int
	conn    net.Conn
}

// facility is log audit (13).
const facility = 13

// timeout bounds a connection attempt and each write.
const timeout = 10 * time.Second

// NewSyslog sets up a syslog sink for a URL: tls://host[:port] (6514 when left out),
// tcp://host[:port] (601) or udp://host[:port] (514). cfg is used for tls:// and must be nil
// otherwise; its ServerName defaults to the URL's host. host is the HOSTNAME the messages carry.
// The connection is made on the first Send.
func NewSyslog(raw string, cfg *tls.Config, host string) (*Syslog, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" {
		return nil, fmt.Errorf("%q is not a syslog address: want tls://HOST[:PORT], tcp://HOST[:PORT] or udp://HOST[:PORT]", raw)
	}
	s := &Syslog{host: hostname(host), pid: os.Getpid()}
	var port string
	switch u.Scheme {
	case "tls":
		s.network, port = "tcp", "6514"
		if cfg == nil {
			cfg = &tls.Config{}
		}
		s.tls = cfg.Clone()
		if s.tls.ServerName == "" {
			s.tls.ServerName = u.Hostname()
		}
		if s.tls.MinVersion < tls.VersionTLS12 {
			s.tls.MinVersion = tls.VersionTLS12
		}
	case "tcp":
		s.network, port = "tcp", "601"
	case "udp":
		s.network, port = "udp", "514"
	default:
		return nil, fmt.Errorf("%q: the scheme must be tls, tcp or udp", raw)
	}
	if cfg != nil && u.Scheme != "tls" {
		return nil, errors.New("certificates are only used with a tls:// address")
	}
	if u.Port() != "" {
		port = u.Port()
	}
	s.addr = net.JoinHostPort(u.Hostname(), port)
	return s, nil
}

// TLSConfig builds the TLS settings for a syslog server. ca is a PEM file of the certificates
// that may sign the server's (the system's when empty); cert and key, given together, are this
// machine's certificate for servers that ask for one. serverName, when set, is the name the
// server's certificate must hold, in place of the address's host.
func TLSConfig(ca, cert, key, serverName string) (*tls.Config, error) {
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: serverName}
	if ca != "" {
		pem, err := named.ReadFile(ca)
		if err != nil {
			return nil, err
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("%s holds no PEM certificate", ca)
		}
		cfg.RootCAs = pool
	}
	if (cert == "") != (key == "") {
		return nil, errors.New("give the client certificate and its key together")
	}
	if cert != "" {
		certPEM, err := named.ReadFile(cert)
		if err != nil {
			return nil, err
		}
		keyPEM, err := named.ReadFile(key)
		if err != nil {
			return nil, err
		}
		pair, err := tls.X509KeyPair(certPEM, keyPEM)
		if err != nil {
			return nil, err
		}
		cfg.Certificates = []tls.Certificate{pair}
	}
	return cfg, nil
}

// Send sends one event, connecting first when there is no connection. A failed write is tried
// once more on a new connection.
func (s *Syslog) Send(ev Event) error {
	msg := s.message(ev)
	if s.network == "tcp" {
		msg = append([]byte(fmt.Sprintf("%d ", len(msg))), msg...)
	}
	var err error
	for try := 0; try < 2; try++ {
		if s.conn == nil {
			if err = s.dial(); err != nil {
				continue
			}
		}
		_ = s.conn.SetWriteDeadline(time.Now().Add(timeout))
		if _, err = s.conn.Write(msg); err == nil {
			return nil
		}
		s.conn.Close()
		s.conn = nil
	}
	return err
}

func (s *Syslog) dial() error {
	d := &net.Dialer{Timeout: timeout}
	var err error
	if s.tls != nil {
		s.conn, err = tls.DialWithDialer(d, s.network, s.addr, s.tls)
	} else {
		s.conn, err = d.Dial(s.network, s.addr)
	}
	if err != nil {
		s.conn = nil
	}
	return err
}

// Close closes the connection.
func (s *Syslog) Close() error {
	if s.conn == nil {
		return nil
	}
	err := s.conn.Close()
	s.conn = nil
	return err
}

// message writes ev as an RFC 5424 message, without structured data.
func (s *Syslog) message(ev Event) []byte {
	pri := facility*8 + syslogSeverity(ev.Severity)
	ts := ev.Time.UTC().Format("2006-01-02T15:04:05.000Z07:00")
	return []byte(fmt.Sprintf("<%d>1 %s %s incentru %d %s - %s", pri, ts, s.host, s.pid, ev.MsgID, ev.Data))
}

// syslogSeverity maps a CEF severity (0–10) to a syslog one.
func syslogSeverity(cef int) int {
	switch {
	case cef >= 9:
		return 2 // critical
	case cef >= 7:
		return 4 // warning
	case cef >= 4:
		return 5 // notice
	default:
		return 6 // informational
	}
}

// hostname makes host fit the syslog HOSTNAME field: printable ASCII without spaces, at most 255
// characters, "-" when empty.
func hostname(host string) string {
	host = strings.Map(func(r rune) rune {
		if r > 32 && r < 127 {
			return r
		}
		return -1
	}, host)
	if len(host) > 255 {
		host = host[:255]
	}
	if host == "" {
		return "-"
	}
	return host
}
