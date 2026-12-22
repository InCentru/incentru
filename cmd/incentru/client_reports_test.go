// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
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
	for _, want := range []string{"demo-shop\n", "Sales, Orders: ", "Best-selling products:\n",
		"demo-wordpress\n", "Website, Posts published: ", "Website, Comments: "} {
		if !strings.Contains(out, want) {
			t.Errorf("want %q in\n%s", want, out)
		}
	}
}
