// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package control

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeRestorer struct{ got string }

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
		if _, err := os.Stat(path); err == nil {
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
