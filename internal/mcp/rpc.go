// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package mcp serves this node's local connections to AI tools over the Model Context Protocol,
// on stdin and stdout. Results are masked on the node before a client sees them.
package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
)

// JSON-RPC error codes.
const (
	codeParse          = -32700
	codeInvalidRequest = -32600
	codeNoMethod       = -32601
	codeInvalidParams  = -32602
	codeInternal       = -32603
)

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return e.Message }

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// handler answers one request. A returned *rpcError is sent as is; any other error is internal.
type handler func(ctx context.Context, method string, params json.RawMessage) (any, error)

// conn reads requests from r and writes responses to w, one request at a time.
type conn struct {
	dec *json.Decoder
	mu  sync.Mutex
	enc *json.Encoder
}

func newConn(r io.Reader, w io.Writer) *conn {
	enc := json.NewEncoder(w) // one message per line, as the stdio transport needs
	enc.SetEscapeHTML(false)
	return &conn{dec: json.NewDecoder(r), enc: enc}
}

func (c *conn) send(m response) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.enc.Encode(m)
}

// serve handles requests until r ends or ctx is done.
func (c *conn) serve(ctx context.Context, h handler) error {
	type next struct {
		raw json.RawMessage
		err error
	}
	for {
		got := make(chan next, 1)
		go func() {
			var raw json.RawMessage
			err := c.dec.Decode(&raw)
			got <- next{raw, err}
		}()
		var n next
		select {
		case <-ctx.Done():
			return nil
		case n = <-got:
		}
		if errors.Is(n.err, io.EOF) {
			return nil
		}
		if n.err != nil { // the stream cannot be read past a syntax error
			_ = c.send(response{JSONRPC: "2.0", ID: json.RawMessage("null"),
				Error: &rpcError{Code: codeParse, Message: "parse error: " + n.err.Error()}})
			return n.err
		}
		if err := c.one(ctx, n.raw, h); err != nil {
			return err
		}
	}
}

func (c *conn) one(ctx context.Context, raw json.RawMessage, h handler) error {
	var req request
	if bytes.HasPrefix(bytes.TrimSpace(raw), []byte("[")) || json.Unmarshal(raw, &req) != nil {
		return c.send(response{JSONRPC: "2.0", ID: json.RawMessage("null"),
			Error: &rpcError{Code: codeInvalidRequest, Message: "a request is one JSON-RPC 2.0 object"}})
	}
	notification := len(req.ID) == 0 || string(req.ID) == "null"
	if req.Method == "" { // a response to us, which we never ask for, or junk
		return nil
	}
	result, err := h(ctx, req.Method, req.Params)
	if notification {
		return nil
	}
	resp := response{JSONRPC: "2.0", ID: req.ID}
	if err != nil {
		var re *rpcError
		if !errors.As(err, &re) {
			re = &rpcError{Code: codeInternal, Message: err.Error()}
		}
		resp.Error = re
	} else {
		if result == nil {
			result = struct{}{}
		}
		resp.Result = result
	}
	return c.send(resp)
}
