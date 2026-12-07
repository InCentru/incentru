// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package marketplace reads and checks the signed releases of the integrations repository
// (github.com/InCentru/integrations).
//
// An integration release is a bundle (<key>-<version>.tar.gz) holding the module's files, and a
// release document (<key>-<version>.release.json) that lists the bundle's files with their
// hashes, the source commit it was built from, and the systems it was tested against. The
// release document is signed with Ed25519 by the marketplace key, whose public half every
// incentru build carries (TrustedKeys). The index (index.json) lists every release with its
// signed document, and is signed by the same key.
//
// An integration is a declarative module or a WebAssembly module, nothing else: a bundle holds
// no native code and no scripts. What is signed is what the integrations repository's release
// workflow built and tested from the tagged source.
package marketplace

import (
	"bytes"
	"crypto/ed25519"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/InCentru/incentru/internal/update"
)

// Signature is a .sig file: which key signed, and the signature.
type Signature = update.Signature

// TrustedKeys are the marketplace keys this build accepts, by key id. The private half is a
// secret of the integrations repository's release workflow. To rotate, a build carries the old
// key and the new one until every release is signed by the new key.
var TrustedKeys = mustKeys(marketplaceKeys)

//go:embed marketplace_keys.json
var marketplaceKeys []byte

func mustKeys(b []byte) map[string]ed25519.PublicKey {
	keys, err := update.ParseKeys(b)
	if err != nil {
		panic("marketplace: marketplace_keys.json: " + err.Error())
	}
	return keys
}

// signed is what a signature covers: the schema, then the document with its insignificant
// whitespace removed, so an indented copy and one embedded in the index verify alike.
func signed(schema string, doc []byte) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(schema + "\n")
	if err := json.Compact(&b, doc); err != nil {
		return nil, fmt.Errorf("the document is not JSON: %w", err)
	}
	return b.Bytes(), nil
}

// Sign signs a document of the given schema and returns the .sig file.
func Sign(key ed25519.PrivateKey, schema string, doc []byte) ([]byte, error) {
	pub, ok := key.Public().(ed25519.PublicKey)
	if !ok {
		return nil, errors.New("not an Ed25519 key")
	}
	msg, err := signed(schema, doc)
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(Signature{
		KeyID:     update.KeyID(pub),
		Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(key, msg)),
	}, "", "  ")
}

// verify checks sig over doc and that doc's "schema" is schema.
func verify(schema string, doc []byte, sig Signature, keys map[string]ed25519.PublicKey) error {
	pub, ok := keys[sig.KeyID]
	if !ok {
		return fmt.Errorf("signed by key %q, which this build does not trust", sig.KeyID)
	}
	msg, err := signed(schema, doc)
	if err != nil {
		return err
	}
	raw, err := base64.StdEncoding.DecodeString(sig.Signature)
	if err != nil || !ed25519.Verify(pub, msg, raw) {
		return errors.New("the signature is not valid")
	}
	var head struct {
		Schema string `json:"schema"`
	}
	if err := json.Unmarshal(doc, &head); err != nil {
		return err
	}
	if head.Schema != schema {
		return fmt.Errorf("the document's schema is %q, not %q", head.Schema, schema)
	}
	return nil
}

func parseSig(b []byte) (Signature, error) {
	var s Signature
	if err := json.Unmarshal(b, &s); err != nil {
		return s, fmt.Errorf("the signature cannot be read: %w", err)
	}
	return s, nil
}
