// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/client"
)

func TestPersonCopyHoldsNoNameAndOpensBack(t *testing.T) {
	env, directory := startIndexedDemo(t)
	getenv := func(name string) string { return env[name] }
	ops := &nodeOps{directory: directory, explicitDir: true, getenv: getenv, log: quietLog()}
	ctx := context.Background()
	res, err := ops.Find(ctx, "mei", nil, nil, 0, client.FindFor{})
	if err != nil || len(res.Groups) == 0 {
		t.Fatalf("find: %v %+v", err, res)
	}
	src := client.CopySource{Person: res.Groups[0].Items[0].ID}
	p, err := ops.PreviewCopy(ctx, src)
	if err != nil || len(p.Replaced) == 0 || len(p.Sample.Rows) == 0 {
		t.Fatalf("preview: %v %+v", err, p)
	}
	for _, format := range []string{"csv", "xlsx"} {
		f, err := ops.SaveCopy(ctx, client.CopySave{Source: src, Format: format})
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := base64.StdEncoding.DecodeString(f.Data)
		if strings.Contains(string(raw), "Mei") || strings.Contains(string(raw), "mei.chen") || !strings.HasPrefix(f.Name, "person-without-names-") {
			t.Fatalf("%s copy %q holds a name: %q", format, f.Name, raw)
		}
		o, err := ops.OpenCopy(ctx, client.CopyOpenAsk{Name: f.Name, Data: f.Data, File: true})
		if err != nil || o.Copy != f.Copy || o.File == nil {
			t.Fatalf("open: %v %+v", err, o)
		}
		if !strings.Contains(strings.Join(o.Sections[0].Rows[0], " "), "mei.chen@example.org") {
			t.Fatalf("names not back: %+v", o.Sections[0])
		}
	}
	safe, err := ops.SafeText(ctx, "Please check Mei Chen's laptop, mei.chen@example.org")
	if err != nil || strings.Contains(safe.Text, "Mei") || strings.Contains(safe.Text, "mei.chen") {
		t.Fatalf("safe text: %v %+v", err, safe)
	}
	back, err := ops.NamesBack(ctx, client.NamesBackAsk{Text: "Done for " + strings.ToUpper(safe.Text[13:21]) + "."})
	if err != nil || !strings.Contains(back.Text, "Mei Chen") || back.Copy != safe.Copy {
		t.Fatalf("names back: %v %+v (safe %q)", err, back, safe.Text)
	}
	list, err := ops.Copies(ctx)
	if err != nil || len(list) != 3 {
		t.Fatalf("copies: %v %d", err, len(list))
	}
	if err := ops.ForgetCopy(ctx, list[0].ID); err != nil {
		t.Fatal(err)
	}
}

func TestCopyOfChosenPeopleHoldsOnlyThem(t *testing.T) {
	env, directory := startIndexedDemo(t)
	ops := &nodeOps{directory: directory, explicitDir: true, getenv: func(name string) string { return env[name] }, log: quietLog()}
	ctx := context.Background()
	id := func(q string) string {
		res, err := ops.Find(ctx, q, nil, nil, 0, client.FindFor{})
		if err != nil || len(res.Groups) == 0 {
			t.Fatalf("find %s: %v %+v", q, err, res)
		}
		return res.Groups[0].Items[0].ID
	}
	src := client.CopySource{Find: &client.CopyFind{People: []string{id("mei chen"), "gone"}}}
	f, err := ops.SaveCopy(ctx, client.CopySave{Source: src, Format: "csv"})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := base64.StdEncoding.DecodeString(f.Data)
	if strings.Contains(string(raw), "Mei") {
		t.Fatalf("the copy holds a name: %q", raw)
	}
	o, err := ops.OpenCopy(ctx, client.CopyOpenAsk{Name: f.Name, Data: f.Data, File: true})
	if err != nil || len(o.Sections) != 1 || len(o.Sections[0].Rows) == 0 {
		t.Fatalf("open: %v %+v", err, o)
	}
	for _, row := range o.Sections[0].Rows {
		if !strings.Contains(strings.ToLower(strings.Join(row, " ")), "mei") {
			t.Fatalf("somebody who was not chosen: %v", row)
		}
	}
	if _, err := ops.PreviewCopy(ctx, client.CopySource{Find: &client.CopyFind{}}); err == nil {
		t.Fatal("a copy of nothing was made")
	}
}
