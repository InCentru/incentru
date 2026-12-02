// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"errors"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/fingerprint"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/secrets"
)

// runFingerprint computes keyed fingerprints of the task's values under the org key the task
// names, current or earlier, or under the current org key when it names none. Only the key id and
// the fingerprints go back; no error message quotes a value.
func (a *Agent) runFingerprint(fp *agentv2.Fingerprint) (map[string]any, error) {
	keys := a.orgKeys()
	k := keys.cur()
	if id := fp.GetKeyId(); id != "" {
		k = keys.find(id)
		if k == nil {
			e := connector.Errorf(agentv2.ErrorCode_ERROR_CODE_PERMANENT, "this node does not hold the org key the task names")
			e.NoSideEffects = true
			return nil, e
		}
	}
	var material string
	if k != nil {
		material = k.material
	}
	if material == "" {
		e := connector.Errorf(agentv2.ErrorCode_ERROR_CODE_PERMANENT, "this node does not hold the org key, so it cannot compute fingerprints")
		e.NoSideEffects = true
		return nil, e
	}
	values := fp.GetValues()
	if len(fp.GetSealedTerm()) > 0 {
		term, err := a.openSearchTerm(fp)
		if err != nil {
			return nil, err
		}
		values = [][]byte{term}
	}
	hashes, err := fingerprint.Hashes(material, fp.GetPurpose(), fp.GetScope(), values)
	var in *fingerprint.InputError
	switch {
	case errors.As(err, &in):
		return nil, invalid("%s", err)
	case err != nil:
		e := connector.Errorf(agentv2.ErrorCode_ERROR_CODE_AGENT, "the org key cannot be used for fingerprints")
		e.NoSideEffects = true
		return nil, e
	}
	return map[string]any{"key_id": secrets.KeyID(material), "hashes": hashes}, nil
}

// openSearchTerm opens a run-search term sealed in the browser to this node's encryption key and
// returns its normalised text (contracts/fingerprints.md). Every refusal is a fixed
// message: none quotes the term, and the term is never logged.
func (a *Agent) openSearchTerm(fp *agentv2.Fingerprint) ([]byte, error) {
	if fp.GetPurpose() != "run-search" || len(fp.GetValues()) > 0 {
		return nil, invalid("an encrypted search term needs the run-search purpose and no other values")
	}
	if len(fp.GetSealedTerm()) > fingerprint.MaxValueBytes {
		return nil, invalid("the encrypted search term is larger than 64 KiB")
	}
	a.mu.Lock()
	state := a.state
	a.mu.Unlock()
	private, err := state.EncryptionPrivateKey()
	if err != nil {
		return nil, connector.Errorf(agentv2.ErrorCode_ERROR_CODE_AGENT, "this node's encryption key is unusable")
	}
	text, err := secrets.Unseal(private, string(fp.GetSealedTerm()), secrets.RunSearchSealInfo)
	if err != nil {
		return nil, invalid("the search term was not encrypted to this node's key")
	}
	normalised, ok := fingerprint.NormaliseSearch(text)
	if !ok {
		return nil, invalid("the search term is empty or longer than %d characters", fingerprint.MaxSearchRunes)
	}
	return []byte(normalised), nil
}

// errSearchKey is the fixed failure when the org key cannot make run-search fingerprints.
var errSearchKey = errors.New("the org key cannot be used for fingerprints")

// searchHashes is the run-search fingerprint of each (field, text) pair under the org key given
// as material: `[{"field", "hash"}, ...]`, an empty list for no pairs. Its only error is
// errSearchKey, which never quotes a text.
func searchHashes(material string, pairs [][2]string) ([]any, error) {
	out := []any{}
	if len(pairs) == 0 {
		return out, nil
	}
	texts := make([][]byte, len(pairs))
	for i, pair := range pairs {
		texts[i] = []byte(pair[1])
	}
	hashes, err := fingerprint.Hashes(material, "run-search", "runs", texts)
	if err != nil {
		return nil, errSearchKey
	}
	for i, pair := range pairs {
		out = append(out, map[string]any{"field": pair[0], "hash": hashes[i]})
	}
	return out, nil
}
