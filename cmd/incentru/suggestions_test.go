// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/local"
)

func TestUpgradeKeepsPrivacy(t *testing.T) {
	env := copy030(t)
	store, err := local.Open(env["INCENTRU_STATE_DIR"])
	if err != nil {
		t.Fatal(err)
	}
	data, err := store.Load()
	if err != nil || data.Settings.Masking == nil || data.Settings.Masking.Level != "masked" || len(data.Settings.Masking.Exceptions) == 0 {
		t.Fatal(data.Settings.Masking, err)
	}
}

func TestDemoPrivacyOnTheNextCall(t *testing.T) {
	r := startDemoRig(t, standaloneEnv(t), nil)
	data, err := r.data()
	if err != nil || data.Settings.Masking.Level != "layout" || len(data.Settings.Masking.Exceptions) != 0 {
		t.Fatal(data.Settings.Masking, err)
	}
	entries, err := r.ops.Suggestions(t.Context(), "helpdesk")
	if err != nil || len(entries) < 1 || entries[0].Field != "status" || len(entries) > 2 {
		t.Fatal(entries, err)
	}
	in, send := io.Pipe()
	out, receive := io.Pipe()
	done := make(chan int, 1)
	var log bytes.Buffer
	go func() {
		code := runMCP(t.Context(), []string{"--tools", "all"}, in, receive, &log, r.ops.getenv)
		receive.Close()
		done <- code
	}()
	defer func() {
		send.Close()
		out.Close()
		if code := <-done; code != 0 {
			t.Error(code, log.String())
		}
	}()
	reader := bufio.NewReader(out)
	count := func(id int) string {
		fmt.Fprintf(send, `{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"read_helpdesk__list_tickets","arguments":{"input":{},"count_by":"status"}}}`+"\n", id)
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		return line
	}
	if got := count(1); !strings.Contains(got, "privacy/helpdesk:status") || strings.Contains(got, "\"open") {
		t.Fatal(got)
	}
	entries, err = r.ops.Suggestions(t.Context(), "helpdesk")
	if err != nil || len(entries) == 0 || entries[0].Moment != "count" || len(entries[0].Examples) == 0 {
		t.Fatal(entries, err)
	}
	if code, _, msg := invoke(t, r.env, "settings", "suggestions", "--show", "status@helpdesk"); code != 0 {
		t.Fatal(msg)
	}
	if got := count(2); !strings.Contains(got, "open") || strings.Contains(got, "privacy/helpdesk:status") {
		t.Fatal(got)
	}
	if code, _, msg := invoke(t, r.env, "settings", "masking", "--clear-exceptions"); code != 0 {
		t.Fatal(msg)
	}
	if got := count(3); !strings.Contains(got, "privacy/helpdesk:status") {
		t.Fatal(got)
	}
	if code, _, msg := invoke(t, r.env, "settings", "suggestions", "--no", "status@helpdesk"); code != 0 {
		t.Fatal(msg)
	}
	if got := count(4); strings.Contains(got, "privacy/helpdesk:status") {
		t.Fatal(got)
	}
}
