// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package setupfile

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

var pass = []byte("correct horse battery")

func TestRoundTrip(t *testing.T) {
	now := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	plain := []byte(`{"password":"s3cret-value-for-example"}`)
	out, err := Encrypt(plain, pass, now)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, []byte("s3cret-value-for-example")) {
		t.Fatal("the secret is readable in the file")
	}
	got, created, err := Decrypt(out, pass)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, plain) || !created.Equal(now) {
		t.Fatalf("got %s at %v", got, created)
	}
}

func TestWrongPassphraseOrChangedHeader(t *testing.T) {
	out, err := Encrypt([]byte("hello"), pass, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Decrypt(out, []byte("another passphrase")); !errors.Is(err, ErrPassphrase) {
		t.Fatalf("wrong passphrase: %v", err)
	}
	var f map[string]any
	json.Unmarshal(out, &f)
	f["created"] = "2001-01-01T00:00:00Z"
	edited, _ := json.Marshal(f)
	if _, _, err := Decrypt(edited, pass); !errors.Is(err, ErrPassphrase) {
		t.Fatalf("edited header: %v", err)
	}
}

func TestNotSetupFile(t *testing.T) {
	for _, in := range []string{"garbage", "{}", `{"format":"incentru-setup:v1","kdf":{"name":"argon2id","time":99}}`} {
		if _, _, err := Decrypt([]byte(in), pass); !errors.Is(err, ErrNotSetupFile) {
			t.Errorf("%s: %v", in, err)
		}
	}
	if _, err := Encrypt([]byte("x"), []byte("short"), time.Now()); !errors.Is(err, ErrShortPassphrase) {
		t.Errorf("short passphrase: %v", err)
	}
}
