// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"sync"

	"github.com/InCentru/incentru/internal/activity"
)

// Session serializes messages as on stdio, including the bookkeeping around each call.
type Session struct {
	mu              sync.Mutex
	s               *server
	closed, started bool
}

type RPCError = rpcError

func (session *Session) prepare(ctx context.Context) error {
	if session.closed {
		return errors.New("session closed")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s := session.s
	if s.cfg.Machine != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		if err := s.cfg.Machine(&s.cfg); err != nil {
			return err
		}
	}
	return nil
}

func (session *Session) Handle(ctx context.Context, client, method string, params json.RawMessage) (any, error) {
	session.mu.Lock()
	defer session.mu.Unlock()
	if err := session.prepare(ctx); err != nil {
		return nil, err
	}
	s := session.s
	if !session.started {
		session.started = true
		if method != "initialize" {
			s.client = activity.ToolName(client)
			s.collected()
		}
	}
	return s.handle(ctx, method, params)
}

// ToolsDigest compares visible tools without recording a tools/list request.
func (session *Session) ToolsDigest(ctx context.Context) ([32]byte, error) {
	session.mu.Lock()
	defer session.mu.Unlock()
	if err := session.prepare(ctx); err != nil {
		return [32]byte{}, err
	}
	s := session.s
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	list, err := s.tools()
	if err != nil {
		return [32]byte{}, err
	}
	h := sha256.New()
	for _, t := range list {
		if t.blocked == "" && !t.unlisted {
			if err := json.NewEncoder(h).Encode(t.describe()); err != nil {
				return [32]byte{}, err
			}
		}
	}
	return [32]byte(h.Sum(nil)), nil
}
