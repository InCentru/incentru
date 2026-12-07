// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// A module that tries what a connector must not do, and helps tests drive the host.
package main

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	incentru "github.com/InCentru/incentru/sdk/go"
)

func init() {
	incentru.Action("spin", func(*incentru.Call) (any, error) {
		for i := 0; ; i++ {
			_ = i
		}
	})
	incentru.Action("alloc", func(*incentru.Call) (any, error) {
		var keep [][]byte
		for i := 0; i < 1024; i++ {
			keep = append(keep, make([]byte, 1<<20))
		}
		return map[string]any{"held": len(keep)}, nil
	})
	incentru.Action("files", func(*incentru.Call) (any, error) {
		out := map[string]any{}
		for _, p := range []string{"/etc/passwd", "/etc/hostname", "connector.json", "."} {
			if b, err := os.ReadFile(p); err == nil {
				out[p] = string(b)
			}
			if es, err := os.ReadDir(p); err == nil {
				out["dir:"+p] = len(es)
			}
		}
		if es, err := os.ReadDir("/"); err == nil {
			out["dir:/"] = len(es)
		}
		if f, err := os.Create("/tmp/incentru-wasm-escape"); err == nil {
			f.Close()
			out["created"] = true
		}
		return out, nil
	})
	incentru.Action("env", func(*incentru.Call) (any, error) {
		host, _ := os.Hostname()
		return map[string]any{"env": os.Environ(), "args": len(os.Args), "hostname": host}, nil
	})
	incentru.Action("big", func(c *incentru.Call) (any, error) {
		n, _ := c.Input["bytes"].(float64)
		return map[string]any{"data": strings.Repeat("x", int(n))}, nil
	})
	incentru.Action("sleep", func(c *incentru.Call) (any, error) {
		ms, _ := c.Input["ms"].(float64)
		time.Sleep(time.Duration(ms) * time.Millisecond)
		return map[string]any{"slept": ms, "now": time.Now().UTC().Format(time.RFC3339)}, nil
	})
	incentru.Action("panic", func(*incentru.Call) (any, error) { panic("on purpose") })
	incentru.Action("echo", func(c *incentru.Call) (any, error) {
		return map[string]any{"input": c.Input, "connection": c.Connection}, nil
	})
	incentru.Action("fail", func(c *incentru.Call) (any, error) {
		return nil, incentru.Errorf(incentru.CodeConflict, "%s", c.String("message"))
	})
	incentru.Action("log", func(c *incentru.Call) (any, error) {
		for i := 0; i < 150; i++ {
			incentru.Log(c.String("message"), int64(i))
		}
		return map[string]any{}, nil
	})
	incentru.Action("request", request)
	incentru.Action("change", request)
	incentru.Test(func(*incentru.Call) (any, error) {
		resp, err := incentru.Get("", nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"status": resp.Status}, nil
	})
	incentru.Search(func(_ *incentru.Call, q incentru.Query) (any, error) {
		resp, err := incentru.Get("/search", url.Values{"q": {q.Text}})
		if err != nil {
			return nil, err
		}
		return map[string]any{"items": []any{string(resp.Body)}, "has_more": false}, nil
	})
}

var fillRef = regexp.MustCompile(`\{\{fill\.([A-Za-z0-9_.~-]+?)(\|base64)?\}\}`)

// request sends what the input describes and answers with what came back.
func request(c *incentru.Call) (any, error) {
	var in struct {
		Method  string
		Path    string
		Query   url.Values
		Headers map[string]string
		Body    string
		JSON    any
		NoAuth  bool `json:"no_auth"`
		Times   int
	}
	// {{fill.<name>}} in the input becomes the module's own placeholder for the secret <name>;
	// a {{secret...}} in the input is text, as the model wrote it.
	raw, err := json.Marshal(c.Input)
	if err != nil {
		return nil, err
	}
	raw = fillRef.ReplaceAllFunc(raw, func(m []byte) []byte {
		g := fillRef.FindSubmatch(m)
		p := incentru.Secret(string(g[1]))
		if len(g[2]) > 0 {
			p = incentru.Base64(p)
		}
		return []byte(p)
	})
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	req := incentru.Request{Method: in.Method, Path: in.Path, Query: in.Query, Header: in.Headers, JSON: in.JSON, NoAuth: in.NoAuth}
	if in.Body != "" {
		req.Body = []byte(in.Body)
	}
	var resp *incentru.Response
	for i := 0; i < max(in.Times, 1); i++ {
		if resp, err = incentru.Send(req); err != nil {
			return nil, err
		}
	}
	return map[string]any{"status": resp.Status, "headers": resp.Header, "body": string(resp.Body),
		"body64": base64.StdEncoding.EncodeToString(resp.Body)}, nil
}

func main() {}
