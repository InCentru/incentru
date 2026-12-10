// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"regexp"
	"strings"
	"testing"
)

// The usage text and every command's help speak in the product's words.
func TestHelpAvoidsInternalWords(t *testing.T) {
	internal := regexp.MustCompile(`(?i)control plane|standalone|\bsealed\b|\bunseal|\bagents?\b|masking floor|root-owned|orchestrat`)
	commands := []string{"", "demo", "up", "update", "health", "status", "preflight", "service", "client",
		"connection", "settings", "setup", "admit", "trust", "recover", "mcp", "activity", "workflows", "data"}
	for _, c := range commands {
		args := []string{"-h"}
		if c != "" {
			args = []string{c, "-h"}
		}
		var out, errOut bytes.Buffer
		run(context.Background(), args, &out, &errOut, func(string) string { return "" })
		text := strings.ReplaceAll(out.String()+errOut.String(), "AGENTS.md", "")
		if m := internal.FindString(text); m != "" {
			t.Errorf("incentru %s -h shows %q", c, m)
		}
	}
}
