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

	for _, c := range []context.Context{ctx, i18n.WithLang(ctx, "ro")} {
		start, err := ops.FindStart(c)
		if err != nil || len(start.Requests) != maxRequests {
			t.Fatalf("requests: %v %q", err, start.Requests)
		}
		for i, q := range start.Requests {
			if res := find(c, q); res.Total == 0 || (len(res.Tasks) > 0) != (i == maxRequests-1) {
				t.Errorf("the request %q finds %d and the tasks %+v", q, res.Total, res.Tasks)
			}
		}
		for _, sys := range start.Systems {
			for _, k := range sys.Kinds {
				if res := find(c, k.Query); res.Total != k.Count {
					t.Errorf("%q finds %d, not the %d %s in %s", k.Query, res.Total, k.Count, k.Label, sys.System)
				}
			}
		}
	}
	if res := find(ctx, "disabled accounts"); res.Rows[0].Off == nil || len(res.Rows[0].About) == 0 {
		t.Errorf("a person's row: %+v", res.Rows[0])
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
	if _, err := ops.Person(ctx, mei.ID, 0, false); err != nil {
		t.Fatal(err)
	}
	if _, err := ops.Person(ctx, find(ctx, "disabled accounts").Rows[0].ID, 0, true); err != nil {
		t.Fatal(err)
	}
	if start, err = ops.FindStart(ctx); err != nil || len(start.Opened) != 1 || !slices.ContainsFunc(start.Opened, func(x client.FindItem) bool { return x.ID == mei.ID }) {
		t.Fatalf("opened: %v %+v", err, start.Opened)
	}
}
