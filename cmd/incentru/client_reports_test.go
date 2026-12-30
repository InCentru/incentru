// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
)

func TestReportPageAndItsCopyWithoutNames(t *testing.T) {
	env, directory := startIndexedDemo(t)
	getenv := func(name string) string { return env[name] }
	store, err := local.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	key, err := store.Key()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	lastMonth := time.Date(now.Year(), now.Month()-1, 3, 10, 0, 0, 0, time.Local)
	if err := index.NewStore(directory, key).Record([]index.Event{{ID: "e1", Time: lastMonth, ConnName: "Example Directory",
		Kind: index.Added, Item: index.EventItem{Kind: index.KindPerson, ID: "u9", Title: "Ilinca Marin", Email: "ilinca.marin@example.org"}}}); err != nil {
		t.Fatal(err)
	}
	ops := &nodeOps{directory: directory, explicitDir: true, getenv: getenv, log: quietLog()}
	ctx := context.Background()
	p, err := ops.PreviewTask(ctx, "recipe:report", client.TaskRequest{Inputs: map[string]any{"period": "last_month"}})
	if err != nil || p.Page == nil {
		t.Fatalf("plan: %v %+v", err, p)
	}
	var people *client.ReportSection
	for i := range p.Page.Sections {
		if p.Page.Sections[i].Family == "people" {
			people = &p.Page.Sections[i]
		}
	}
	if people == nil || people.Figures[0].Value != "1" || p.Page.Before == "" {
		t.Fatalf("page: %+v", p.Page)
	}
	src := client.CopySource{Report: p.ID}
	for _, format := range []string{"xlsx", "pdf"} {
		f, err := ops.SaveCopy(ctx, client.CopySave{Source: src, Format: format})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(f.Name, "report-without-names-") {
			t.Errorf("name %q", f.Name)
		}
		raw, _ := base64.StdEncoding.DecodeString(f.Data)
		if strings.Contains(string(raw), "Ilinca") {
			t.Fatalf("%s copy holds a name", format)
		}
	}
	prev, err := ops.PreviewCopy(ctx, src)
	if err != nil || len(prev.Replaced) == 0 {
		t.Fatalf("preview: %v %+v", err, prev)
	}
	if _, err := ops.SaveCopy(ctx, client.CopySave{Source: client.CopySource{Report: "gone"}, Format: "pdf"}); err == nil ||
		!strings.Contains(err.Error(), "too old") {
		t.Errorf("a report that is gone: %v", err)
	}
}

func TestTasksCommandPrintsAReportPage(t *testing.T) {
	env, _ := startIndexedDemo(t)
	code, out, errOut := invoke(t, env, "tasks", "run", "recipe:report", "--input", "period=last_month")
	if code != 0 || !strings.Contains(out, "Monthly report") || !strings.Contains(out, "compared with") || !strings.Contains(out, "People who joined: 0 (was 0, no change)") {
		t.Fatalf("run: %d %s%s", code, out, errOut)
	}
}

func TestMonthlyReportShowsTheShopAndWordPress(t *testing.T) {
	env := standaloneEnv(t)
	getenv := func(name string) string { return env[name] }
	directory := stateDir("", getenv)
	store, err := local.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	// The wordpress and woocommerce integrations come with incentru, so nothing is downloaded.
	install := func(context.Context, string) error { return errors.New("not downloaded") }
	if _, err := startDemo(ctx, store, directory, "", getenv, demoAddresses{"127.0.0.1:0", "127.0.0.1:0", "127.0.0.1:0"}, install, func(string) {}); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := invoke(t, env, "tasks", "run", "recipe:report", "--input", "period=last_month")
	if code != 0 {
		t.Fatalf("run: %d %s%s", code, out, errOut)
	}
	for _, want := range []string{"shop\n", "Sales, Orders: ", "Best-selling products:\n",
		"website-admin\n", "Website, Posts published: ", "Website, Comments: "} {
		if !strings.Contains(out, want) {
			t.Errorf("want %q in\n%s", want, out)
		}
	}
}

func TestDemoReportSendsCountsAsNumbers(t *testing.T) {
	env := standaloneEnv(t)
	useHidePeople(t, env)
	getenv := func(name string) string { return env[name] }
	directory := stateDir("", getenv)
	store, err := local.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	install := func(context.Context, string) error { return errors.New("not downloaded") }
	if _, err := startDemo(ctx, store, directory, "", getenv, demoAddresses{"127.0.0.1:0", "127.0.0.1:0", "127.0.0.1:0"}, install, func(string) {}); err != nil {
		t.Fatal(err)
	}
	const report = `"method":"tools/call","params":{"name":"run_task","arguments":{"task":"recipe:report","inputs":{"period":"last_7_days"}}}`
	day := func(ago int) string { return time.Now().AddDate(0, 0, -ago).Format("2006-01-02") }

	// The accounts come first, so their ids are hidden values the counts could be equal to.
	got := mcpCalls(t, env,
		tool("read_"+demoWordPressName+"__find_users", map[string]any{}), report,
		tool("read_"+demoWordPressName+"__site_activity", map[string]any{"from": day(7), "to": day(1)}))
	hidden := func(v any) bool {
		text, _ := v.(string)
		return len(masking.Tokens(text)) == 1
	}

	var accounts map[string]any
	if err := json.Unmarshal([]byte(callText(t, got[2])), &accounts); err != nil {
		t.Fatal(err)
	}
	people := 0
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, item := range x {
				if text, ok := item.(string); ok && text != "" && (k == "name" || k == "email") {
					people++
					if !hidden(item) {
						t.Errorf("an account's %s is sent: %v", k, item)
					}
				}
				walk(item)
			}
		case []any:
			for _, item := range x {
				walk(item)
			}
		}
	}
	walk(accounts)
	if people == 0 {
		t.Errorf("no accounts in %v", accounts)
	}

	var activity map[string]any
	if err := json.Unmarshal([]byte(callText(t, got[4])), &activity); err != nil {
		t.Fatal(err)
	}
	if _, ok := activity["comments"].(float64); !ok {
		t.Errorf("comments: %v", activity)
	}

	fresh := mcpCalls(t, env, report)
	for session, text := range map[string]string{"after the accounts": callText(t, got[3]), "fresh": callText(t, fresh[2])} {
		var out struct {
			Page struct {
				Sections []struct {
					Family string
					Lists  []struct{ Rows []map[string]any }
				}
			}
		}
		if err := json.Unmarshal([]byte(text), &out); err != nil {
			t.Fatal(err)
		}
		sold := 0
		for _, sec := range out.Page.Sections {
			for _, l := range sec.Lists {
				for _, row := range l.Rows {
					if v, ok := row["sold"]; ok {
						sold++
						if _, number := v.(float64); !number {
							t.Errorf("%s: sold is not a number: %v", session, row)
						}
					}
					if v, ok := row["name"]; ok && sec.Family == "people" && !hidden(v) {
						t.Errorf("%s: a person's name is sent: %v", session, row)
					}
				}
			}
		}
		if sold == 0 {
			t.Errorf("%s: no best sellers in %s", session, text)
		}
	}
}
