// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMCPRunsALocalConnection(t *testing.T) {
	env := standaloneEnv(t)
	if code, _, errOut := invoke(t, env, "connection", "add", "echo", "--name", "demo"); code != 0 {
		t.Fatalf("add: %s", errOut)
	}
	withStdin(t, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"read_demo__echo","arguments":{"input":{"message":"hi"}}}}
`)
	code, out, errOut := invoke(t, env, "mcp")
	if code != 0 {
		t.Fatalf("mcp: code %d, %s", code, errOut)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 {
		t.Fatalf("stdout %q", out)
	}
	var r struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[1]), &r); err != nil || r.Result.IsError || len(r.Result.Content) != 1 ||
		!strings.Contains(r.Result.Content[0].Text, `"message"`) {
		t.Fatalf("call %s", lines[1])
	}
}
