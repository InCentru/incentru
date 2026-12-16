// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !darwin || (desktop && cgo)

package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"sync"
	"time"
)

// nonceLife is how long a notification's Approve button works.
const nonceLife = 30 * time.Minute

// nonces are the single-use codes the app puts in a notification's Approve link, where the
// system opens that button as an incentru:// link. A link approves a change only with a code this
// app handed out for that change, once, within nonceLife.
type nonces struct {
	mu   sync.Mutex
	now  func() time.Time
	list map[string]nonce
}

type nonce struct {
	id    string
	until time.Time
}

func newNonces() *nonces { return &nonces{now: time.Now, list: map[string]nonce{}} }

// mint hands out a code for approving change id.
func (n *nonces) mint(id string) string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	code := base64.RawURLEncoding.EncodeToString(b)
	n.mu.Lock()
	defer n.mu.Unlock()
	now := n.now()
	for k, v := range n.list {
		if now.After(v.until) {
			delete(n.list, k)
		}
	}
	n.list[code] = nonce{id: id, until: now.Add(nonceLife)}
	return code
}

// use says code was handed out for change id and still works, and voids it.
func (n *nonces) use(id, code string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	var found string
	for k := range n.list {
		if subtle.ConstantTimeCompare([]byte(k), []byte(code)) == 1 {
			found = k
		}
	}
	if found == "" {
		return false
	}
	v := n.list[found]
	delete(n.list, found)
	return v.id == id && !n.now().After(v.until)
}
