// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"fmt"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
	"github.com/InCentru/incentru/internal/secrets"
)

// orgKey is one org key in each form the agent uses it.
type orgKey struct {
	material  string
	taskStore *secrets.Envelope
	binding   []byte
	env       *secrets.Envelope
	run       *rundata.Key
}

func newOrgKey(material string) (*orgKey, error) {
	env, err := secrets.NewEnvelope(material)
	if err != nil {
		return nil, err
	}
	run, err := rundata.NewKey(material)
	if err != nil {
		return nil, err
	}
	store, err := secrets.NewEnvelope(string(secrets.Derive(material, "incentru/org-tasks/store/v1")))
	if err != nil {
		return nil, err
	}
	return &orgKey{taskStore: store, binding: secrets.Derive(material, "incentru/org-tasks/binding/v1"), material: material, env: env, run: run}, nil
}

func (k *orgKey) id() string { return k.env.KeyID() }

// keyring is the org keys this node holds: the current one, which seals, writes secret references
// and is wrapped for other nodes, and earlier ones the organisation rotated away from, which only
// open what names them and make fingerprints when a task names them. The current key may be nil
// while only earlier keys are held. A keyring never changes once made: the agent swaps the whole
// value, so a task that took one keeps a consistent view of the keys.
type keyring struct {
	current *orgKey
	earlier map[string]*orgKey
}

// cur is the current key, or nil.
func (r *keyring) cur() *orgKey {
	if r == nil {
		return nil
	}
	return r.current
}

// find is the key named id, current or earlier, or nil.
func (r *keyring) find(id string) *orgKey {
	if r == nil || id == "" {
		return nil
	}
	if r.current != nil && r.current.id() == id {
		return r.current
	}
	return r.earlier[id]
}

// empty reports whether the ring holds no key at all.
func (r *keyring) empty() bool {
	return r == nil || (r.current == nil && len(r.earlier) == 0)
}

func (r *keyring) clone() *keyring {
	n := &keyring{earlier: map[string]*orgKey{}}
	if r != nil {
		n.current = r.current
		for id, k := range r.earlier {
			n.earlier[id] = k
		}
	}
	return n
}

// withCurrent returns a ring with k as the current key. The previous current key, if it is another
// one, becomes an earlier key.
func (r *keyring) withCurrent(k *orgKey) *keyring {
	n := r.clone()
	if old := n.current; old != nil && old.id() != k.id() {
		n.earlier[old.id()] = old
	}
	delete(n.earlier, k.id())
	n.current = k
	return n
}

// withEarlier returns a ring that also holds k as an earlier key. It never replaces the current
// key: an earlier copy of the current key changes nothing.
func (r *keyring) withEarlier(k *orgKey) *keyring {
	if r.find(k.id()) != nil {
		return r
	}
	n := r.clone()
	n.earlier[k.id()] = k
	return n
}

// without returns a ring that no longer holds the earlier key id. It never removes the current
// key, and returns r itself when there is nothing to remove.
func (r *keyring) without(id string) *keyring {
	if r == nil || r.earlier[id] == nil {
		return r
	}
	n := r.clone()
	delete(n.earlier, id)
	return n
}

// holds reports whether the ring holds the key each blob names.
func (r *keyring) holds(sealed map[string]*agentv2.SealedData) bool {
	if r == nil {
		return false
	}
	for _, d := range sealed {
		if r.find(d.GetKeyId()) == nil {
			return false
		}
	}
	return true
}

// open decrypts run data under the key the blob names.
func (r *keyring) open(d *agentv2.SealedData) ([]byte, error) {
	k := r.find(d.GetKeyId())
	if k == nil {
		return nil, rundata.ErrOpen
	}
	return rundata.Open(k.run, d)
}

// openAs decrypts a blob sealed with a context under the key the blob names. ctx gives the context
// for that key id, for contexts that include it.
func (r *keyring) openAs(ctx func(keyID string) string, d *agentv2.SealedData) ([]byte, error) {
	k := r.find(d.GetKeyId())
	if k == nil {
		return nil, rundata.ErrOpen
	}
	return rundata.OpenAs(k.run, ctx(d.GetKeyId()), d)
}

// Get opens a secret reference under the key it names.
func (r *keyring) Get(ref string) (name, value string, err error) {
	kid, err := secrets.RefKeyID(ref)
	if err != nil {
		return "", "", err
	}
	k := r.find(kid)
	if k == nil {
		return "", "", fmt.Errorf("%w: encrypted under key %s, which this node does not hold", secrets.ErrSecret, kid)
	}
	return k.env.Get(ref)
}

// Put writes a secret reference under the current key.
func (r *keyring) Put(name, value string) (string, error) {
	k := r.cur()
	if k == nil {
		return "", errSecretUnavailable
	}
	return k.env.Put(name, value)
}
