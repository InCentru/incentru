// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// sftpStore is a folder on an SFTP server.
type sftpStore struct {
	ssh  *ssh.Client
	c    *sftp.Client
	base string
}

// knownHostsLock keeps two connections from writing the known hosts file at once.
var knownHostsLock sync.Mutex

func (f Files) openSFTP(ctx context.Context, u *url.URL, conn map[string]any) (fileStore, error) {
	addr := u.Host
	if u.Port() == "" {
		addr = net.JoinHostPort(u.Hostname(), "22")
	}
	user := strings.TrimSpace(str(conn["username"]))
	if user == "" && u.User != nil {
		user = u.User.Username()
	}
	if user == "" {
		return nil, invalidf("the connection needs a user name to sign in to the SFTP server")
	}
	password := str(conn["password"])
	var auth []ssh.AuthMethod
	if key := strings.TrimSpace(str(conn["private_key"])); key != "" {
		signer, err := ssh.ParsePrivateKey([]byte(key))
		var missing *ssh.PassphraseMissingError
		if errors.As(err, &missing) && password != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(key), []byte(password))
		}
		if err != nil {
			return nil, invalidf("the private key can't be read: paste the whole key, from -----BEGIN to -----END")
		}
		auth = append(auth, ssh.PublicKeys(signer))
	}
	if password != "" {
		auth = append(auth, ssh.Password(password), ssh.KeyboardInteractive(
			func(_, _ string, questions []string, _ []bool) ([]string, error) {
				answers := make([]string, len(questions))
				for i := range answers {
					answers[i] = password
				}
				return answers, nil
			}))
	}
	if len(auth) == 0 {
		return nil, invalidf("the connection needs a password or a private key to sign in to the SFTP server")
	}
	cfg := &ssh.ClientConfig{User: user, Auth: auth, Timeout: filesTimeout,
		HostKeyCallback: f.hostKeyCheck(strings.TrimSpace(str(conn["host_key"])))}
	dial := f.Dial
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	dctx, cancel := context.WithTimeout(ctx, filesTimeout)
	defer cancel()
	nc, err := dial(dctx, "tcp", addr)
	if err != nil {
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, NoSideEffects: true,
			Message: fmt.Sprintf("can't reach the SFTP server %s: %v", addr, err)}
	}
	if d, ok := ctx.Deadline(); ok {
		_ = nc.SetDeadline(d)
	}
	sc, chans, reqs, err := ssh.NewClientConn(nc, addr, cfg)
	if err != nil {
		nc.Close()
		var e *Error
		if errors.As(err, &e) {
			return nil, e
		}
		if strings.Contains(err.Error(), "unable to authenticate") {
			return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED, NoSideEffects: true,
				Message: "the SFTP server refused the user name, password or key"}
		}
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, NoSideEffects: true,
			Message: fmt.Sprintf("can't connect to the SFTP server %s: %v", addr, err)}
	}
	client := ssh.NewClient(sc, chans, reqs)
	c, err := sftp.NewClient(client)
	if err != nil {
		client.Close()
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMANENT, NoSideEffects: true,
			Message: "the server signed incentru in but offers no SFTP"}
	}
	base := u.Path
	if base == "" {
		base = "."
	}
	return &sftpStore{ssh: client, c: c, base: base}, nil
}

// hostKeyCheck checks the server's key: against the fingerprint the connection gives, or else
// against the key seen the first time, which is remembered in files/known_hosts in the state
// directory.
func (f Files) hostKeyCheck(pinned string) ssh.HostKeyCallback {
	return func(host string, remote net.Addr, key ssh.PublicKey) error {
		if pinned != "" {
			if ssh.FingerprintSHA256(key) == pinned || "SHA256:"+pinned == ssh.FingerprintSHA256(key) {
				return nil
			}
			return &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED, NoSideEffects: true,
				Message: fmt.Sprintf("the SFTP server's key is %s, not the one the connection gives: someone may be in the way, or the server was set up again", ssh.FingerprintSHA256(key))}
		}
		knownHostsLock.Lock()
		defer knownHostsLock.Unlock()
		dir := memoryDir(f.Dir, "files")
		file := filepath.Join(dir, "known_hosts")
		if _, err := os.Stat(file); err == nil {
			cb, err := knownhosts.New(file)
			if err != nil {
				return err
			}
			err = cb(host, remote, key)
			var ke *knownhosts.KeyError
			if err == nil || !errors.As(err, &ke) {
				return err
			}
			if len(ke.Want) > 0 {
				return &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED, NoSideEffects: true,
					Message: "the SFTP server's key changed since incentru first connected: someone may be in the way, or the server was set up again. If you know it was set up again, give its new key in the connection's server key field"}
			}
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		h, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(h, knownhosts.Line([]string{knownhosts.Normalize(host)}, key))
		if cerr := h.Close(); err == nil {
			err = cerr
		}
		return err
	}
}

func (s *sftpStore) full(p string) string { return path.Join(s.base, p) }

func (s *sftpStore) List(_ context.Context, dir string) ([]fileEntry, error) {
	infos, err := s.c.ReadDir(s.full(dir))
	if err != nil {
		return nil, err
	}
	out := make([]fileEntry, 0, len(infos))
	for _, info := range infos {
		if info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		e := fileEntry{Path: path.Join(dir, info.Name()), Modified: info.ModTime(), Folder: info.IsDir()}
		if !e.Folder {
			e.Size = info.Size()
		}
		out = append(out, e)
	}
	return out, nil
}

func (s *sftpStore) Get(_ context.Context, p string) (io.ReadCloser, error) {
	h, err := s.c.Open(s.full(p))
	if err != nil {
		return nil, err
	}
	return h, nil
}

func (s *sftpStore) Put(_ context.Context, p string, r io.Reader, _ int64) error {
	if dir := path.Dir(p); dir != "." {
		if err := s.c.MkdirAll(s.full(dir)); err != nil {
			return err
		}
	}
	h, err := s.c.OpenFile(s.full(p), os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return err
	}
	if _, err := io.Copy(h, r); err != nil {
		h.Close()
		return err
	}
	return h.Close()
}

func (s *sftpStore) Close() error {
	s.c.Close()
	return s.ssh.Close()
}
