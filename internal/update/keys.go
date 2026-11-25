// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package update

import (
	"crypto/ed25519"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
)

// TrustedKeys are the release keys this build accepts, by key id, from release_keys.json. With
// none, the node refuses every release. To rotate, a release carries the old key and the new
// one, and the release after it is signed by the new key: a node checks a release with the keys
// of the build it runs.
//
// The private half is the GitHub Actions secret INCENTRU_RELEASE_SIGNING_KEY of the agent's
// repository, used by the node-release workflow; `go run ./tools/release keygen` makes both.
var TrustedKeys = mustKeys(releaseKeys)

//go:embed release_keys.json
var releaseKeys []byte

// PublicKey is one entry of release_keys.json.
type PublicKey struct {
	KeyID  string `json:"key_id"`
	Public string `json:"public"`
}

// ParseKeys reads a release_keys.json list.
func ParseKeys(b []byte) (map[string]ed25519.PublicKey, error) {
	var list []PublicKey
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, err
	}
	keys := map[string]ed25519.PublicKey{}
	for _, k := range list {
		raw, err := base64.StdEncoding.DecodeString(k.Public)
		if err != nil || len(raw) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("key %q is not an Ed25519 public key", k.KeyID)
		}
		if KeyID(raw) != k.KeyID {
			return nil, fmt.Errorf("key %q does not have that id", k.KeyID)
		}
		keys[k.KeyID] = raw
	}
	return keys, nil
}

func mustKeys(b []byte) map[string]ed25519.PublicKey {
	keys, err := ParseKeys(b)
	if err != nil {
		panic("update: release_keys.json: " + err.Error())
	}
	return keys
}
