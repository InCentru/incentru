// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
)

func TestFindUnderstandsPlainWords(t *testing.T) {
	env, directory := startIndexedDemo(t)
	ops := &nodeOps{directory: directory, explicitDir: true, getenv: func(name string) string { return env[name] }, log: quietLog()}
	ctx := context.Background()
	find := func(ctx context.Context, q string) client.FindResult {
		t.Helper()
		start := time.Now()
		res, err := ops.Find(ctx, q, nil, nil, 0, client.FindFor{})
		if err != nil {
			t.Fatalf("%q: %v", q, err)
		}
		t.Logf("%q took %v", q, time.Since(start))
		return res
	}
	start, err := ops.FindStart(ctx)
	if err != nil || len(start.Systems) != 6 || len(start.Opened) != 0 {
		t.Fatalf("start: %v %+v", err, start)
	}
	for _, sys := range start.Systems {
		if len(sys.Kinds) == 0 || sys.Read.IsZero() {
			t.Errorf("system: %+v", sys)
		}
	}
	for _, l := range start.Looks {
		if res := find(ctx, l.Query); res.Total != l.Count || res.Groups[0].Kind != "person" {
			t.Errorf("%q finds %d, not %d", l.Query, res.Total, l.Count)
		}
	}

	res := find(ctx, "set a new password for mei chen")
	if len(res.Tasks) == 0 || res.Tasks[0].Input == "" || len(res.Tasks[0].For) != 1 || res.Tasks[0].For[0].Title != "Mei Chen" {
		t.Fatalf("the task and the person: %+v", res.Tasks)
	}
	if res.Total != 1 || res.Rows[0].Title != "Mei Chen" || res.Conditions[0].What != "task" || res.Conditions[0].Without != "for mei chen" {
		t.Fatalf("the person: %+v", res)
	}
	ro := find(i18n.WithLang(ctx, "ro"), "conturi dezactivate")
	if en := find(ctx, "disabled accounts"); ro.Total != en.Total || len(ro.Conditions) != 2 || ro.Conditions[0].Value != "Persoane" || ro.Conditions[1].Key != "off" {
		t.Errorf("in Romanian: %d, not %d, %+v", ro.Total, en.Total, ro.Conditions)
	}
	if res = find(ctx, "mei chne"); !res.Closest || res.Total != 0 || len(res.Rows) == 0 || len(res.Lists) != 6 {
		t.Errorf("the closest: %+v", res)
	}

	mei := find(ctx, "mei chen").Rows[0]
	if _, err := ops.Person(ctx, mei.ID, 0); err != nil {
		t.Fatal(err)
	}
	if start, err = ops.FindStart(ctx); err != nil || !slices.ContainsFunc(start.Opened, func(x client.FindItem) bool { return x.ID == mei.ID }) {
		t.Fatalf("opened: %v %+v", err, start.Opened)
	}
}
