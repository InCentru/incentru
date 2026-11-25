// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package rundata

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"errors"
	"testing"
)

func TestSealAsOpensOnlyUnderItsContext(t *testing.T) {
	k := key(t, "org-key-material")
	ctx := "incentru-chat:v1:state:" + k.ID() + ":org-1:chat-1:user-1"
	plain := []byte(`{"transcript":[]}`)
	d, err := SealAs(k, ctx, plain)
	if err != nil {
		t.Fatal(err)
	}
	got, err := OpenAs(k, ctx, d)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("OpenAs = %q, %v", got, err)
	}
	for _, other := range []string{
		"incentru-chat:v1:turn:" + k.ID() + ":org-1:chat-1:user-1",
		"incentru-chat:v1:state:" + k.ID() + ":org-1:chat-2:user-1",
		"incentru-chat:v1:state:" + k.ID() + ":org-1:chat-1:user-2",
	} {
		if _, err := OpenAs(k, other, d); !errors.Is(err, ErrOpen) {
			t.Fatalf("opened under %q: %v", other, err)
		}
	}
	if _, err := Open(k, d); !errors.Is(err, ErrOpen) {
		t.Fatalf("a context blob opened as run data: %v", err)
	}
	if _, err := OpenAs(key(t, "other-material"), ctx, d); !errors.Is(err, ErrOpen) {
		t.Fatalf("opened under another key: %v", err)
	}
}

// The documented construction, built directly: HKDF-SHA256(org key, salt, info=context) to an
// AES-256-GCM key, zero nonce, additional data = context.
func TestSealAsKnownAnswer(t *testing.T) {
	k := key(t, "org-key-material")
	ctx := "incentru-chat:v1:message:" + k.ID() + ":org-1:chat-1:user-1"
	salt := bytes.Repeat([]byte{7}, saltLen)
	plain := []byte(`"hello"`)
	dk, err := hkdf.Key(sha256.New, []byte("org-key-material"), salt, ctx, 32)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := aes.NewCipher(dk)
	gcm, _ := cipher.NewGCM(block)
	want := gcm.Seal(nil, make([]byte, gcm.NonceSize()), plain, []byte(ctx))
	d, err := sealAsWithSalt(k, ctx, salt, plain)
	if err != nil {
		t.Fatal(err)
	}
	if d.GetKeyId() != k.ID() || !bytes.Equal(d.GetSalt(), salt) || !bytes.Equal(d.GetCiphertext(), want) {
		t.Fatalf("ciphertext differs from the documented construction")
	}
}
