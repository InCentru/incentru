// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package setupfile encrypts a computer's setup with a passphrase, so that it can be carried to
// another computer. The file is JSON text: a header that says how the key was made from the
// passphrase (Argon2id), and the setup encrypted with AES-256-GCM under that key. The header is
// bound to the ciphertext, so a changed header does not open.
package setupfile

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"

	"github.com/InCentru/incentru/internal/secrets"
)

// Format names this version of the file.
const Format = "incentru-setup:v1"

// MinPassphrase is the fewest characters a passphrase may have.
const MinPassphrase = 12

// The key derivation's settings for new files.
const (
	kdfTime    = 3
	kdfMemory  = 64 << 10 // KiB, so 64 MiB
	kdfThreads = 4
	saltSize   = 16
	keySize    = 32
)

// Limits on what a file may ask of the key derivation, so a crafted file cannot make the computer
// spend minutes or gigabytes on it.
const (
	maxTime    = 10
	maxMemory  = 1 << 20 // KiB, so 1 GiB
	maxThreads = 64
)

var (
	// ErrPassphrase is a passphrase that does not open the file, or a file that was changed.
	ErrPassphrase = errors.New("that passphrase doesn't open this file")
	// ErrNotSetupFile is a file that is not an incentru setup file.
	ErrNotSetupFile = errors.New("this isn't an incentru setup file")
	// ErrNewer is a setup file made by a newer incentru, in a form this one cannot read.
	ErrNewer = errors.New("this setup file was made by a newer incentru: update this one first")
	// ErrShortPassphrase is a passphrase shorter than MinPassphrase.
	ErrShortPassphrase = fmt.Errorf("use a passphrase of at least %d characters", MinPassphrase)
)

// KDF is how the key is made from the passphrase.
type KDF struct {
	Name      string `json:"name"`
	Time      uint32 `json:"time"`
	MemoryKiB uint32 `json:"memory_kib"`
	Threads   uint8  `json:"threads"`
	Salt      []byte `json:"salt"`
}

// header is the part of the file that is readable without the passphrase.
type header struct {
	Format  string    `json:"format"`
	Created time.Time `json:"created"`
	KDF     KDF       `json:"kdf"`
}

type file struct {
	header
	Nonce []byte `json:"nonce"`
	Data  []byte `json:"data"`
}

// aad is the header as the ciphertext is bound to it.
func (h header) aad() []byte {
	b, _ := json.Marshal(h)
	return b
}

func (k KDF) key(passphrase []byte) []byte {
	return argon2.IDKey(passphrase, k.Salt, k.Time, k.MemoryKiB, k.Threads, keySize)
}

func aead(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Encrypt returns plain encrypted under passphrase as a setup file made at now.
func Encrypt(plain, passphrase []byte, now time.Time) ([]byte, error) {
	if utf8.RuneCount(passphrase) < MinPassphrase {
		return nil, ErrShortPassphrase
	}
	salt := make([]byte, saltSize)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	h := header{Format: Format, Created: now.UTC().Truncate(time.Second),
		KDF: KDF{Name: "argon2id", Time: kdfTime, MemoryKiB: kdfMemory, Threads: kdfThreads, Salt: salt}}
	key := h.KDF.key(passphrase)
	defer secrets.Wipe(key)
	gcm, err := aead(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	f := file{header: h, Nonce: nonce, Data: gcm.Seal(nil, nonce, plain, h.aad())}
	return json.MarshalIndent(f, "", "  ")
}

// Decrypt opens a setup file with passphrase, and returns its content and when it was made.
func Decrypt(data, passphrase []byte) (plain []byte, created time.Time, err error) {
	var f file
	if json.Unmarshal(data, &f) != nil || !strings.HasPrefix(f.Format, "incentru-setup:") {
		return nil, time.Time{}, ErrNotSetupFile
	}
	if f.Format != Format {
		return nil, time.Time{}, ErrNewer
	}
	k := f.KDF
	if k.Name != "argon2id" || k.Time == 0 || k.Time > maxTime || k.MemoryKiB < 8*uint32(k.Threads) ||
		k.MemoryKiB > maxMemory || k.Threads == 0 || k.Threads > maxThreads || len(k.Salt) < 8 {
		return nil, time.Time{}, ErrNotSetupFile
	}
	key := k.key(passphrase)
	defer secrets.Wipe(key)
	gcm, err := aead(key)
	if err != nil {
		return nil, time.Time{}, err
	}
	if len(f.Nonce) != gcm.NonceSize() {
		return nil, time.Time{}, ErrNotSetupFile
	}
	plain, err = gcm.Open(nil, f.Nonce, f.Data, f.header.aad())
	if err != nil {
		return nil, time.Time{}, ErrPassphrase
	}
	return plain, f.Created, nil
}
