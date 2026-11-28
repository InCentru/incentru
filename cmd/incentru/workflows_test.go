// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/local"
)

func TestWorkflowsTokenIsSealedAtRest(t *testing.T) {
	env := standaloneEnv(t)
	withStdin(t, "inc_pat_secret\n")
	if code, _, errOut := invoke(t, env, "settings", "workflows", "--token-stdin"); code != 1 || !strings.Contains(errOut, "not enrolled") {
		t.Fatalf("no URL: code %d, %q", code, errOut)
	}
	withStdin(t, "inc_pat_secret\n")
	code, out, errOut := invoke(t, env, "settings", "workflows", "--url", "https://cp.example.com/api", "--token-stdin")
	if code != 0 || !strings.Contains(out, "https://cp.example.com/api (API token set)") || strings.Contains(out, "inc_pat_secret") {
		t.Fatalf("set: code %d, %q %q", code, out, errOut)
	}
	dir := env["INCENTRU_STATE_DIR"]
	raw, _ := os.ReadFile(filepath.Join(dir, local.DataFile))
	if strings.Contains(string(raw), "inc_pat_secret") {
		t.Fatal("the token is in data.json in clear")
	}
	store, _ := local.Open(dir)
	c, err := workflowsClient(dir, store)()
	if err != nil || c == nil {
		t.Fatalf("client %v %v", c, err)
	}
	// The stored token goes only to the address it was set for: a new address needs it again.
	if code, _, errOut := invoke(t, env, "settings", "workflows", "--url", "https://other.example.net/api"); code != 1 || !strings.Contains(errOut, "needs its token again") {
		t.Fatalf("new address, old token: code %d, %q", code, errOut)
	}
	if code, _, errOut := invoke(t, env, "settings", "workflows", "--url", "https://cp.example.com/api"); code != 0 {
		t.Fatalf("same address, old token: code %d, %q", code, errOut)
	}
	if code, out, _ := invoke(t, env, "settings", "workflows", "--off"); code != 0 || !strings.Contains(out, "off") {
		t.Fatalf("off: %d %q", code, out)
	}
	if c, err := workflowsClient(dir, store)(); c != nil || err != nil {
		t.Fatalf("after off %v %v", c, err)
	}
}
