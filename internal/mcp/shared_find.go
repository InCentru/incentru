// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/secrets"
)

const (
	findFile       = "find.json"
	findRequest    = "incentru-find-v1"
	findReply      = "incentru-found-v1:"
	findTimeout    = 15 * time.Second
	maxFindRequest = 1 << 20
	maxFindReply   = 8 << 20
)

// ServeFind lets local MCP sessions search the same cache as the app or the
// scheduled tasks. Only the holder of the state directory's key can ask or
// read an answer. Session permissions, flows and masking stay in MCP.
func ServeFind(ctx context.Context, dir string, open func() (*index.Cache, error)) error {
	path := filepath.Join(dir, findFile)
	// The app and incentru up can run together. One advertises its
	// cache and the other takes over when it stops.
	for {
		unlock, err := fileutil.TryLock(path + ".lock")
		if err == nil {
			defer unlock()
			break
		}
		if !errors.Is(err, fileutil.ErrLocked) {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Second):
		}
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer ln.Close()
	host := findHost{Port: ln.Addr().(*net.TCPAddr).Port, ID: rand.Text()}
	raw, err := json.Marshal(host)
	if err != nil {
		return err
	}
	if err := fileutil.WriteAtomic(dir, findFile, raw, 0600); err != nil {
		return err
	}
	defer os.Remove(path)

	stop := context.AfterFunc(ctx, func() { ln.Close() })
	defer stop()
	// Bound simultaneous requests, including callers that never send one.
	slots := make(chan struct{}, 8)
	for {
		c, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		select {
		case slots <- struct{}{}:
			go func() {
				defer func() { <-slots }()
				answerFind(ctx, c, host.ID, open)
			}()
		default:
			c.Close()
		}
	}
}

// ID distinguishes two running copies of a state directory with the same key.
type findHost struct {
	Port int
	ID   string
}

type findRequestBody struct {
	Dir   string
	Host  string
	ID    string
	Query findQuery
}

func answerFind(ctx context.Context, c net.Conn, host string, open func() (*index.Cache, error)) {
	defer c.Close()
	ctx, cancel := context.WithTimeout(ctx, findTimeout)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	_ = c.SetReadDeadline(time.Now().Add(time.Second))
	cache, err := open()
	if err != nil || cache == nil {
		return
	}
	env := cache.Store.Env
	var r findRequestBody
	if !readFind(c, env, findRequest, maxFindRequest, &r) || r.Host != host || r.ID == "" || r.Query.Limit < 1 || r.Query.Limit > maxFind {
		return
	}
	// A copy of the state directory can include both the local key and
	// the running process's discovery file. Keep its searches separate.
	if dir, err := filepath.Abs(cache.Store.State); err != nil || r.Dir != dir {
		return
	}
	if found, err := r.Query.search(ctx, cache); err == nil {
		writeFind(c, env, findReply+r.ID, maxFindReply, found.matches)
	}
}

// lookup falls back to the same search here when there is no listener, the
// versions or keys differ, or the request or answer exceeds the wire limits.
func (q findQuery) lookup(ctx context.Context, cache *index.Cache) (*findFound, error) {
	if matches, ok := q.shared(ctx, cache.Store); ok {
		return &findFound{matches: matches}, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return q.search(ctx, cache)
}

func (q findQuery) shared(ctx context.Context, store *index.Store) ([]*findMatch, bool) {
	raw, err := os.ReadFile(filepath.Join(store.State, findFile))
	var host findHost
	if err != nil || json.Unmarshal(raw, &host) != nil || host.Port < 1 || host.Port > 65535 || host.ID == "" {
		return nil, false
	}
	// A process that was stopped leaves the file behind, and its port may be another program's by
	// now. The lock is free then.
	if unlock, err := fileutil.TryLock(filepath.Join(store.State, findFile+".lock")); err == nil {
		unlock()
		return nil, false
	}
	dial := net.Dialer{Timeout: time.Second}
	c, err := dial.DialContext(ctx, "tcp4", "127.0.0.1:"+strconv.Itoa(host.Port))
	if err != nil {
		return nil, false
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	_ = c.SetDeadline(time.Now().Add(findTimeout))
	dir, err := filepath.Abs(store.State)
	if err != nil {
		return nil, false
	}
	// Bind the answer to this call so a stale reply cannot be used with
	// another query or another set of permissions.
	r := findRequestBody{Dir: dir, Host: host.ID, ID: rand.Text(), Query: q}
	var matches []*findMatch
	if !writeFind(c, store.Env, findRequest, maxFindRequest, r) ||
		!readFind(c, store.Env, findReply+r.ID, maxFindReply, &matches) {
		return nil, false
	}
	for _, m := range matches {
		if m == nil {
			return nil, false
		}
		if _, ok := q.Visible[m.Conn]; !ok {
			return nil, false
		}
	}
	return matches, true
}

func writeFind(w io.Writer, env *secrets.Envelope, name string, maxBytes int, v any) bool {
	raw, err := json.Marshal(v)
	if err != nil || len(raw) > maxBytes {
		return false
	}
	sealed, err := env.Put(name, string(raw))
	return err == nil && len(sealed)+3 <= maxBytes && json.NewEncoder(w).Encode(sealed) == nil
}

func readFind(r io.Reader, env *secrets.Envelope, name string, maxBytes int64, v any) bool {
	var sealed string
	if json.NewDecoder(io.LimitReader(r, maxBytes)).Decode(&sealed) != nil {
		return false
	}
	got, plain, err := env.Get(sealed)
	return err == nil && got == name && json.Unmarshal([]byte(plain), v) == nil
}
