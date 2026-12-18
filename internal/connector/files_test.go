// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/xml"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
	"golang.org/x/net/webdav"
)

// fileTree makes a folder with a backup folder of two backups, an old file and a large file.
func fileTree(t *testing.T, now time.Time) string {
	t.Helper()
	dir := t.TempDir()
	write := func(p string, size int, age time.Duration) {
		full := filepath.Join(dir, filepath.FromSlash(p))
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
		at := now.Add(-age)
		_ = os.Chtimes(full, at, at)
	}
	write("daily/site-1.tar.gz", 4000, 30*time.Hour)
	write("daily/site-2.tar.gz", 3900, 2*time.Hour)
	write("daily/notes.txt", 10, time.Hour)
	write("archive/2019.zip", 2_000_000, 800*24*time.Hour)
	write("readme.txt", 5, time.Hour)
	return dir
}

func TestFilesOnThisComputer(t *testing.T) {
	now := time.Now()
	dir := fileTree(t, now)
	f := Files{Dir: t.TempDir(), Now: func() time.Time { return now }}
	conn := map[string]any{"address": dir, "backup_folder": "daily", "backup_pattern": "*.tar.gz"}
	ctx := context.Background()
	run := func(action string, in map[string]any) map[string]any {
		t.Helper()
		out, err := f.Invoke(ctx, Call{Action: action, Connection: conn, Input: in})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		return out
	}
	if got := run("list", nil); got["count"] != 3 {
		t.Errorf("list: %v", got)
	}
	if got := run("list", map[string]any{"recursive": "true"}); got["count"] != 7 {
		t.Errorf("list everything: %v", got)
	}
	if got := run("usage", nil); got["files"] != 5 || got["folders"] != 2 {
		t.Errorf("usage: %v", got)
	}
	if got := run("old_files", nil); got["count"] != 1 {
		t.Errorf("old files: %v", got)
	}
	if got := run("large_files", map[string]any{"megabytes": 1}); got["count"] != 1 ||
		got["entries"].([]any)[0].(map[string]any)["path"] != "archive/2019.zip" {
		t.Errorf("large files: %v", got)
	}
	b := run("latest_backup", nil)
	if b["found"] != true || b["recent"] != true || b["newest"].(map[string]any)["name"] != "site-2.tar.gz" {
		t.Errorf("latest backup: %v", b)
	}
	if got := run("watch_backup_old", nil); got["found"] != false {
		t.Errorf("a recent backup is reported: %v", got)
	}
	if got := run("watch_backup_old", map[string]any{"hours": 1}); got["found"] != true {
		t.Errorf("an old backup isn't reported: %v", got)
	}
	if got := run("watch_new_files", nil); got["first_check"] != true || got["found"] != false {
		t.Errorf("first check: %v", got)
	}
	up := run("upload", map[string]any{"folder": "reports", "name": "week.txt", "content": "All fine."})
	if up["path"] != "reports/week.txt" {
		t.Errorf("upload: %v", up)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "reports", "week.txt")); string(b) != "All fine." {
		t.Errorf("uploaded %q", b)
	}
	if _, err := f.Invoke(ctx, Call{Action: "upload", Connection: conn,
		Input: map[string]any{"folder": "reports", "name": "week.txt", "content": "x"}}); err == nil {
		t.Error("an existing file is replaced without being asked")
	}
	if got := run("watch_new_files", nil); got["count"] != 1 {
		t.Errorf("new files: %v", got)
	}
	if _, err := f.Invoke(ctx, Call{Action: "list", Connection: conn, Input: map[string]any{"folder": "../"}}); err == nil {
		t.Error("a folder outside the connection's is listed")
	}
	out, err := f.Test(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range out["checks"].([]any) {
		if c.(map[string]any)["ok"] != true {
			t.Errorf("check: %v", c)
		}
	}
}

// sftpServer serves dir over SFTP on 127.0.0.1 to user "files" with password "secret", with a
// host key of its own.
func sftpServer(t *testing.T, dir string) (string, ssh.PublicKey) {
	t.Helper()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
		if c.User() == "files" && string(pass) == "secret" {
			return nil, nil
		}
		return nil, fmt.Errorf("refused")
	}}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	t.Cleanup(func() { ln.Close(); wg.Wait() })
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, chans, reqs, err := ssh.NewServerConn(nc, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for nch := range chans {
					ch, creqs, err := nch.Accept()
					if err != nil {
						continue
					}
					go func() {
						for r := range creqs {
							_ = r.Reply(r.Type == "subsystem" && string(r.Payload[4:]) == "sftp", nil)
						}
					}()
					srv, err := sftp.NewServer(ch, sftp.WithServerWorkingDirectory(dir))
					if err == nil {
						_ = srv.Serve()
					}
					ch.Close()
				}
			}()
		}
	}()
	return ln.Addr().String(), signer.PublicKey()
}

func TestFilesOverSFTP(t *testing.T) {
	dir := fileTree(t, time.Now())
	addr, key := sftpServer(t, dir)
	state := t.TempDir()
	f := Files{Dir: state}
	conn := map[string]any{"address": "sftp://" + addr + dir, "username": "files", "password": "secret"}
	out, err := f.Invoke(context.Background(), Call{Action: "list", Connection: conn})
	if err != nil {
		t.Fatal(err)
	}
	if out["count"] != 3 {
		t.Errorf("list: %v", out)
	}
	if _, err := f.Invoke(context.Background(), Call{Action: "upload", Connection: conn,
		Input: map[string]any{"name": "up.txt", "content": "hello"}}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "up.txt")); string(b) != "hello" {
		t.Errorf("uploaded %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(state, "files", "known_hosts")); !strings.Contains(string(b), "ssh-ed25519") {
		t.Errorf("the host key is not remembered: %q", b)
	}
	// Another server at the same address, with another key, is refused.
	other, _ := sftpServer(t, dir)
	known, _ := os.ReadFile(filepath.Join(state, "files", "known_hosts"))
	_ = os.WriteFile(filepath.Join(state, "files", "known_hosts"), []byte(strings.Replace(string(known), knownhosts.Normalize(addr), knownhosts.Normalize(other), 1)), 0o600)
	conn["address"] = "sftp://" + other + dir
	if _, err := f.Invoke(context.Background(), Call{Action: "list", Connection: conn}); err == nil ||
		!strings.Contains(err.Error(), "key changed") {
		t.Errorf("a changed key: %v", err)
	}
	conn["host_key"] = ssh.FingerprintSHA256(key)
	if _, err := f.Invoke(context.Background(), Call{Action: "list", Connection: conn}); err == nil {
		t.Error("a key other than the pinned one is accepted")
	}
}

func TestFilesOverWebDAV(t *testing.T) {
	dir := fileTree(t, time.Now())
	h := &webdav.Handler{Prefix: "/dav", FileSystem: webdav.Dir(dir), LockSystem: webdav.NewMemLS()}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "alex" || p != "app-pass" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	}))
	defer srv.Close()
	f := Files{}
	conn := map[string]any{"address": srv.URL + "/dav/", "username": "alex", "password": "app-pass", "backup_folder": "daily",
		"backup_pattern": "*.tar.gz"}
	out, err := f.Invoke(context.Background(), Call{Action: "list", Connection: conn, Input: map[string]any{"recursive": true}})
	if err != nil {
		t.Fatal(err)
	}
	if out["count"] != 7 {
		t.Errorf("list: %v", out)
	}
	b, err := f.Invoke(context.Background(), Call{Action: "latest_backup", Connection: conn})
	if err != nil || b["newest"].(map[string]any)["name"] != "site-2.tar.gz" {
		t.Errorf("latest backup: %v %v", b, err)
	}
	if _, err := f.Invoke(context.Background(), Call{Action: "upload", Connection: conn,
		Input: map[string]any{"folder": "reports", "name": "week.txt", "content": "All fine."}}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "reports", "week.txt")); string(b) != "All fine." {
		t.Errorf("uploaded %q", b)
	}
	conn["password"] = "wrong"
	if _, err := f.Invoke(context.Background(), Call{Action: "list", Connection: conn}); err == nil {
		t.Error("a wrong password is accepted")
	}
}

// s3Fake answers ListObjectsV2 from a fixed list of keys and keeps what PutObject sends.
type s3Fake struct {
	mu   sync.Mutex
	keys map[string]int
	put  map[string]string
}

func (s *s3Fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !strings.HasPrefix(r.URL.Path, "/backups") {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if r.Method == http.MethodPut {
		b, _ := io.ReadAll(r.Body)
		s.put[strings.TrimPrefix(r.URL.Path, "/backups/")] = string(b)
		w.Header().Set("ETag", `"x"`)
		return
	}
	prefix, delim := r.URL.Query().Get("prefix"), r.URL.Query().Get("delimiter")
	type obj struct {
		Key          string
		LastModified string
		Size         int
	}
	type pre struct{ Prefix string }
	res := struct {
		XMLName        xml.Name `xml:"ListBucketResult"`
		Name           string
		Prefix         string
		KeyCount       int
		IsTruncated    bool
		Contents       []obj
		CommonPrefixes []pre
	}{Name: "backups", Prefix: prefix}
	seen := map[string]bool{}
	for k, size := range s.keys {
		if !strings.HasPrefix(k, prefix) {
			continue
		}
		rest := strings.TrimPrefix(k, prefix)
		if i := strings.Index(rest, "/"); delim == "/" && i >= 0 {
			if p := prefix + rest[:i+1]; !seen[p] {
				seen[p] = true
				res.CommonPrefixes = append(res.CommonPrefixes, pre{p})
			}
			continue
		}
		res.Contents = append(res.Contents, obj{k, time.Now().Add(-time.Hour).UTC().Format(time.RFC3339), size})
	}
	res.KeyCount = len(res.Contents) + len(res.CommonPrefixes)
	w.Header().Set("Content-Type", "application/xml")
	_ = xml.NewEncoder(w).Encode(res)
}

func TestFilesInS3Storage(t *testing.T) {
	fake := &s3Fake{keys: map[string]int{"site/daily/a.tar.gz": 100, "site/daily/b.tar.gz": 120, "site/readme.txt": 5},
		put: map[string]string{}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	f := Files{}
	conn := map[string]any{"address": "s3://backups/site", "endpoint": srv.URL, "region": "eu-central-1",
		"username": "AKEXAMPLE", "password": "secret"}
	out, err := f.Invoke(context.Background(), Call{Action: "list", Connection: conn})
	if err != nil {
		t.Fatal(err)
	}
	if out["count"] != 2 {
		t.Errorf("list: %v", out)
	}
	usage, err := f.Invoke(context.Background(), Call{Action: "usage", Connection: conn})
	if err != nil || usage["files"] != 3 || usage["bytes"] != int64(225) {
		t.Errorf("usage: %v %v", usage, err)
	}
	if _, err := f.Invoke(context.Background(), Call{Action: "upload", Connection: conn,
		Input: map[string]any{"name": "report.txt", "content": "All fine.", "replace": true}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fake.put["site/report.txt"], "All fine.") {
		t.Errorf("uploaded: %v", fake.put)
	}
	if got := f.Reaches(conn); len(got) != 1 || got[0] != "127.0.0.1" {
		t.Errorf("reaches %v", got)
	}
}
