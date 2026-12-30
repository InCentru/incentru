// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/local"
)

// siteCalls calls each tool, with its input, in one MCP session, and returns the text of each
// result; a result that is an error fails the test.
func siteCalls(t *testing.T, env map[string]string, calls [][2]any) []string {
	t.Helper()
	var in strings.Builder
	in.WriteString(`{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}` + "\n")
	for i, c := range calls {
		args, _ := json.Marshal(map[string]any{"name": c[0], "arguments": map[string]any{"input": c[1]}})
		fmt.Fprintf(&in, `{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":%s}`+"\n", i+1, args)
	}
	withStdin(t, in.String())
	code, out, errOut := invoke(t, env, "mcp")
	if code != 0 {
		t.Fatalf("mcp: code %d, %s", code, errOut)
	}
	texts := make([]string, len(calls))
	for _, line := range strings.Split(out, "\n") {
		var resp struct {
			ID     int
			Result struct {
				IsError bool
				Content []struct{ Text string }
			}
		}
		if json.Unmarshal([]byte(line), &resp) != nil || resp.ID < 1 || resp.ID > len(calls) {
			continue
		}
		var text strings.Builder
		for _, c := range resp.Result.Content {
			text.WriteString(c.Text)
		}
		if resp.Result.IsError {
			t.Errorf("%s: %s", calls[resp.ID-1][0], text.String())
		}
		texts[resp.ID-1] = text.String()
	}
	return texts
}

func TestDemoWebsite(t *testing.T) {
	env := standaloneEnv(t)
	useHidePeople(t, env)
	getenv := func(name string) string { return env[name] }
	directory := stateDir("", getenv)
	store, err := local.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sys, err := startDemo(ctx, store, directory, "", getenv, demoAddresses{"127.0.0.1:0", "127.0.0.1:0", "127.0.0.1:0"}, nil, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	if sys.notice != demoMissingIntegrations {
		t.Errorf("notice %q", sys.notice)
	}
	if code, out, errOut := invoke(t, env, "connection", "test", demoSiteName); code != 0 {
		t.Fatalf("test %s: %s%s", demoSiteName, out, errOut)
	}
	out := siteCalls(t, env, [][2]any{{"read_" + demoSiteName + "__certificate", map[string]any{}}})
	if !strings.Contains(out[0], "runs out") {
		t.Errorf("certificate: %s", out[0])
	}
}

// The demo website answers the WordPress and WooCommerce integrations the way a real site does.
// They live in their own repository: set INCENTRU_INTEGRATIONS to its checkout to run this test.
func TestDemoWebsiteIntegrations(t *testing.T) {
	repo := os.Getenv("INCENTRU_INTEGRATIONS")
	if repo == "" {
		t.Skip("INCENTRU_INTEGRATIONS is not set to a checkout of the integrations repository")
	}
	env := standaloneEnv(t)
	getenv := func(name string) string { return env[name] }
	directory := stateDir("", getenv)
	store, err := local.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	install := func(ctx context.Context, key string) error {
		if code, out, errOut := invoke(t, env, "integrations", "install", "--dev", filepath.Join(repo, "integrations", key)); code != 0 {
			return fmt.Errorf("%s%s", out, errOut)
		}
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var received []string
	sys, err := startDemo(ctx, store, directory, "", getenv, demoAddresses{"127.0.0.1:0", "127.0.0.1:0", "127.0.0.1:0"}, install,
		func(line string) { received = append(received, line) })
	if err != nil {
		t.Fatal(err)
	}
	if sys.notice != "" {
		t.Fatalf("notice %q", sys.notice)
	}
	for _, name := range []string{demoWordPressName, demoShopName} {
		if code, out, errOut := invoke(t, env, "connection", "test", name); code != 0 {
			t.Fatalf("test %s: %s%s", name, out, errOut)
		}
	}
	wp := func(action string) string { return "read_" + demoWordPressName + "__" + action }
	shop := func(action string) string { return "read_" + demoShopName + "__" + action }
	calls := [][2]any{
		{wp("find_users"), map[string]any{"role": "subscriber"}},
		{wp("list_comments"), map[string]any{}},
		{wp("list_plugins"), map[string]any{}},
		{wp("list_themes"), map[string]any{}},
		{wp("site_health"), map[string]any{}},
		{wp("list_posts"), map[string]any{}},
		{wp("list_media"), map[string]any{"unattached_only": true}},
		{wp("core_version"), map[string]any{}},
		{shop("orders_to_ship"), map[string]any{}},
		{shop("low_stock"), map[string]any{}},
		{shop("find_orders"), map[string]any{"status": "completed"}},
		{shop("get_order"), map[string]any{"order_id": 1041}},
		{shop("sales_report"), map[string]any{"from": time.Now().UTC().AddDate(0, 0, -30).Format(time.DateOnly),
			"to": time.Now().UTC().Format(time.DateOnly)}},
		{shop("count_orders"), map[string]any{}},
		{shop("find_customers"), map[string]any{}},
		{shop("list_coupons"), map[string]any{}},
		{shop("list_reviews"), map[string]any{}},
		{wp("site_activity"), map[string]any{"from": time.Now().UTC().AddDate(0, 0, -30).Format(time.DateOnly),
			"to": time.Now().UTC().Format(time.DateOnly)}},
	}
	out := siteCalls(t, env, calls)
	// Names and emails reach the model as placeholders, so the checks look for other values.
	for i, want := range []string{`"count":7`, "prize.example.net", "old-slider", "example-theme", "critical",
		"Holiday delivery dates", "workshop-tour", "6.8.1", "waiting_days", "Canvas Tote Bag", `"status":"completed"`,
		"broken", "total_sales", "processing", `"paying":true`, "welcome10", "Canvas Tote Bag", `"posts":2`} {
		if !strings.Contains(out[i], want) {
			t.Errorf("%s: want %q in %.600s", calls[i][0], want, out[i])
		}
	}

	// The changes the website and shop tasks make reach the site. Each runs in a session of its
	// own: after a session reads what visitors wrote, its changes wait for the user's approval. A
	// refund always waits for it, so TestSite in the demo package checks that one.
	write := func(conn, action string) string { return conn + "__" + action }
	for _, c := range [][2]any{
		{write(demoWordPressName, "spam_comment"), map[string]any{"comment_id": 7}},
		{write(demoWordPressName, "approve_comment"), map[string]any{"comment_id": 5}},
		{write(demoWordPressName, "set_plugin_status"), map[string]any{"plugin": "old-slider/old-slider", "status": "active"}},
		{write(demoWordPressName, "change_role"), map[string]any{"user_id": 3, "role": "administrator"}},
		{write(demoWordPressName, "create_draft"), map[string]any{"title": "Spring opening hours"}},
		{write(demoWordPressName, "remove_user"), map[string]any{"user_id": 13, "delete_their_content": true}},
		{write(demoShopName, "add_order_note"), map[string]any{"order_id": 1041, "note": "Refunded the broken mug.", "to_customer": true}},
		{write(demoShopName, "mark_orders_shipped"), map[string]any{"order_ids": []int{1042}}},
		{write(demoShopName, "set_stock"), map[string]any{"product_id": 105, "quantity": 20}},
	} {
		siteCalls(t, env, [][2]any{c})
	}
	log := strings.Join(received, "\n")
	for _, want := range []string{"comment 7 by Best Deals is now spam", "comment 5 by Noah Fischer is now approved",
		"Old Slider is now active", "ines-duarte is now administrator", `"Spring opening hours" as draft`,
		"removed the user best-deals-4471", "added a note to order 1041",
		"order 1042 is now completed", "Canvas Tote Bag: stock 20"} {
		if !strings.Contains(log, want) {
			t.Errorf("the site never received %q:\n%s", want, log)
		}
	}
}
