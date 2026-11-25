// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const plainKey = "inc_eyJ2IjoxLCJ1cmwiOiJodHRwczovL2NwLmV4YW1wbGUudGVzdCIsImlkIjoia183SHEyIiwic2VjcmV0IjoiQUFFQ0F3UUZCZ2NJQ1FvTERBME9EeEFSRWhNVUZSWVhHQmthR3h3ZEhoOCJ9m5IVTg"

func invoke(t *testing.T, env map[string]string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = run(context.Background(), args, &out, &errOut, func(name string) string { return env[name] })
	return code, out.String(), errOut.String()
}

func TestVersionAndUsage(t *testing.T) {
	code, out, _ := invoke(t, nil, "version")
	if code != 0 || !strings.HasPrefix(out, "incentru ") {
		t.Errorf("version: code %d, output %q", code, out)
	}
	if code, _, errOut := invoke(t, nil); code != 2 || !strings.Contains(errOut, "Usage:") {
		t.Errorf("no command: code %d, stderr %q", code, errOut)
	}
	if code, _, errOut := invoke(t, nil, "frobnicate"); code != 2 || !strings.Contains(errOut, `unknown command "frobnicate"`) {
		t.Errorf("unknown command: code %d, stderr %q", code, errOut)
	}
}

func TestPreflightNeedsATarget(t *testing.T) {
	code, _, errOut := invoke(t, nil, "preflight")
	if code != 2 || !strings.Contains(errOut, "give a setup key") {
		t.Errorf("code %d, stderr %q", code, errOut)
	}
	code, _, errOut = invoke(t, nil, "preflight", "--setup-key", "inc_garbage")
	if code != 2 || !strings.Contains(errOut, "incomplete or mistyped") {
		t.Errorf("a damaged key: code %d, stderr %q", code, errOut)
	}
	code, _, errOut = invoke(t, nil, "preflight", "--setup-key-file", filepath.Join(t.TempDir(), "absent"))
	if code != 2 || !strings.Contains(errOut, "cannot be read") {
		t.Errorf("a missing key file: code %d, stderr %q", code, errOut)
	}
}

func TestPreflightReportsAndFailsWhenTheControlPlaneIsOutOfReach(t *testing.T) {
	// A proxy nobody listens on: the check must fail there without reaching anything real.
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("NO_PROXY", "")

	file := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(file, []byte(plainKey+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string][]string{
		"flag":        {"preflight", "--setup-key", plainKey},
		"file":        {"preflight", "--setup-key-file", file},
		"address":     {"preflight", "--management-url", "https://cp.example.test"},
		"environment": {"preflight"},
	} {
		env := map[string]string{}
		if name == "environment" {
			env["INCENTRU_SETUP_KEY"] = plainKey
		}
		code, out, errOut := invoke(t, env, args...)
		if code != 1 {
			t.Errorf("%s: code %d, stderr %q", name, code, errOut)
		}
		for _, want := range []string{"cp.example.test:443", "The agent cannot connect from here:", "proxy"} {
			if !strings.Contains(out, want) {
				t.Errorf("%s: output does not mention %q:\n%s", name, want, out)
			}
		}
		if strings.Contains(out+errOut, "AAECAwQF") {
			t.Errorf("%s: the output shows the setup key's secret", name)
		}
	}
}

func TestTheStreamEndpointCanBeGivenAfterEnrolment(t *testing.T) {
	env := func(v string) func(string) string {
		return func(k string) string {
			if k == "INCENTRU_STREAM_ENDPOINT" {
				return v
			}
			return ""
		}
	}
	if got := streamEndpoint("", env(" agents.example.org:443 ")); got != "agents.example.org:443" {
		t.Fatalf("from the environment: %q", got)
	}
	if got := streamEndpoint("a.example.org:8443", env("b.example.org:443")); got != "a.example.org:8443" {
		t.Fatalf("the flag wins: %q", got)
	}
	if got := streamEndpoint("", env("https://agents.example.org")); got != "agents.example.org:443" {
		t.Fatalf("a bare host means port 443: %q", got)
	}
	for _, bad := range []string{"agents.example.org", ":443", "agents.example.org:0", "x:y"} {
		if validEndpoint(bad) == nil {
			t.Fatalf("%q was accepted", bad)
		}
	}
	if err := validEndpoint("agents.example.org:443"); err != nil {
		t.Fatal(err)
	}
}
