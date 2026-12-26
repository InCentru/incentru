// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package control

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
)

type fakeRestorer struct {
	got string
	key *rundata.Key
}

func (f *fakeRestorer) RestoreOrgKey(kit []byte) (string, error) {
	f.got = string(kit)
	if f.got == "wrong" {
		return "", errors.New("this is not your organisation's current kit")
	}
	return "k1", nil
}

func (f *fakeRestorer) Trust(fp string) (string, error) {
	f.got = fp
	return "6e75-6362-9896-b556", nil
}

func (f *fakeRestorer) Admit(key []byte) error {
	f.got = string(key)
	if f.got == "inc_refused" {
		return errors.New("this setup key admits another node")
	}
	return nil
}

// socketPath is short: t.TempDir paths can exceed the Unix socket path limit.
func socketPath(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "ic")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return filepath.Join(dir, SocketFile)
}

func TestRecoverReachesTheNode(t *testing.T) {
	path := socketPath(t)
	if _, err := Recover(path, []byte("kit")); err == nil {
		t.Fatal("recovered with no node")
	}
	ctx, cancel := context.WithCancel(context.Background())
	f := &fakeRestorer{}
	done := make(chan struct{})
	go func() { Serve(ctx, path, f, slog.New(slog.NewTextHandler(io.Discard, nil))); close(done) }()
	for range 100 {
		if info, err := os.Stat(path); err == nil && info.Mode().Perm()&0o077 == 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("socket %v %v", info, err)
	}

	keyID, err := Recover(path, []byte("AAAA-BBBB"))
	if err != nil || keyID != "k1" || f.got != "AAAA-BBBB" {
		t.Fatalf("got %q %v, restorer saw %q", keyID, err, f.got)
	}
	if _, err := Recover(path, []byte("wrong")); err == nil || err.Error() != "this is not your organisation's current kit" {
		t.Fatalf("error %v", err)
	}
	code, err := Trust(path, "6e7563629896b556c92cbe98f692d648")
	if err != nil || code != "6e75-6362-9896-b556" || f.got != "6e7563629896b556c92cbe98f692d648" {
		t.Fatalf("trust: %q %v, node saw %q", code, err, f.got)
	}
	long := "inc_" + strings.Repeat("A", 4092) // as long as a setup key may be
	if err := Admit(path, []byte(long)); err != nil || f.got != long {
		t.Fatalf("admit: %v, node saw %d bytes", err, len(f.got))
	}
	if err := Admit(path, []byte("inc_refused")); err == nil || err.Error() != "this setup key admits another node" {
		t.Fatalf("admit error %v", err)
	}
	if err := Admit(path, []byte("inc_a\nb")); err == nil || err.Error() != "a setup key is one line" {
		t.Fatalf("admit of two lines: %v", err)
	}
	cancel()
	<-done
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("left the socket behind")
	}
}
func (f *fakeRestorer) OpenRunData(blobs map[string]*agentv2.SealedData) (map[string][]byte, error) {
	out := map[string][]byte{}
	for id, d := range blobs {
		if d.GetKeyId() == "k1" {
			out[id] = append([]byte("open:"), d.GetCiphertext()...)
		}
	}
	return out, nil
}

// SealRunData seals with key k; with no key it answers as a node holding none.
func (f *fakeRestorer) SealRunData(values map[string][]byte) (map[string]*agentv2.SealedData, error) {
	if f.key == nil {
		return nil, errors.New("this node holds no organisation key")
	}
	out := map[string]*agentv2.SealedData{}
	for id, v := range values {
		d, err := rundata.Seal(f.key, v)
		if err != nil {
			return nil, err
		}
		out[id] = d
	}
	return out, nil
}

func TestSealReachesTheNode(t *testing.T) {
	path := socketPath(t)
	if _, err := Seal(path, map[string][]byte{"a": []byte("x")}); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("sealed with no node: %v", err)
	}
	key, err := rundata.NewKey("example-org-key-material")
	if err != nil {
		t.Fatal(err)
	}
	node := &fakeRestorer{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go Serve(ctx, path, node, slog.New(slog.NewTextHandler(io.Discard, nil)))
	for range 100 {
		if _, err := os.Stat(path); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := Seal(path, map[string][]byte{"a": []byte("x")}); !errors.Is(err, ErrNoOrgKey) {
		t.Fatalf("sealed with no key: %v", err)
	}
	node.key = key
	big := bytes.Repeat([]byte("y"), 100<<10)
	blobs, err := Seal(path, map[string][]byte{"a": []byte(`"Ada"`), "b": big})
	if err != nil || len(blobs) != 2 {
		t.Fatalf("sealed %v %v", blobs, err)
	}
	if v, err := rundata.Open(key, blobs["a"]); err != nil || string(v) != `"Ada"` {
		t.Fatalf("a opens to %q %v", v, err)
	}
	if v, err := rundata.Open(key, blobs["b"]); err != nil || !bytes.Equal(v, big) {
		t.Fatalf("b opens wrong: %v", err)
	}
}

func TestOpenReachesTheNode(t *testing.T) {
	path := socketPath(t)
	if _, err := Open(path, nil); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("opened with no node: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go Serve(ctx, path, &fakeRestorer{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	for range 100 {
		if _, err := os.Stat(path); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	big := bytes.Repeat([]byte("x"), 100<<10)
	got, err := Open(path, map[string]*agentv2.SealedData{
		"a": {KeyId: "k1", Salt: []byte("s"), Ciphertext: big},
		"b": {KeyId: "other", Ciphertext: []byte("y")},
	})
	if err != nil || len(got) != 1 || !bytes.Equal(got["a"], append([]byte("open:"), big...)) {
		t.Fatalf("open: %d values, %v", len(got), err)
	}
	if keyID, err := Recover(path, []byte("kit")); err != nil || keyID != "k1" {
		t.Fatalf("recover after open: %q %v", keyID, err)
	}

	// More values than one request carries, and more bytes, all open over several requests.
	many := map[string]*agentv2.SealedData{}
	for i := range maxOpenBlobs + 40 {
		many[fmt.Sprintf("m%04d", i)] = &agentv2.SealedData{KeyId: "k1", Ciphertext: []byte{byte(i)}}
	}
	for i := range 3 {
		many[fmt.Sprintf("big%d", i)] = &agentv2.SealedData{KeyId: "k1", Ciphertext: bytes.Repeat([]byte("z"), 3<<20)}
	}
	got, err = Open(path, many)
	if err != nil || len(got) != len(many) {
		t.Fatalf("open in batches: %d of %d values, %v", len(got), len(many), err)
	}
}

func TestOnlyOpenReadsPastTheCap(t *testing.T) {
	path := socketPath(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go Serve(ctx, path, &fakeRestorer{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	for range 100 {
		if _, err := os.Stat(path); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	for _, op := range []string{opRecover, opTrust, opAdmit} {
		c, err := net.Dial("unix", path)
		if err != nil {
			t.Fatal(err)
		}
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		got, err := exchange(c, []byte(op+"\n"+strings.Repeat("x", maxRequest+10)+"\n"))
		c.Close()
		if err == nil || err.Error() != "the request is too long" {
			t.Fatalf("%s took an oversized request: %q %v", op, got, err)
		}
	}
}
