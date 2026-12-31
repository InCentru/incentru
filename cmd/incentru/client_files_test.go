// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/base64"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/client"
)

// The app gives a file to AI tools, says what they see of it, and never sends a value of it back.
func TestTheAppGivesAFileToAITools(t *testing.T) {
	env, directory := startIndexedDemo(t)
	ops := &nodeOps{directory: directory, explicitDir: true, getenv: func(name string) string { return env[name] }, log: quietLog()}
	ctx := context.Background()
	const list = "E-mail,Plan\nana.pop@example.org,Free\nbo.lind@example.org,Paid\n"
	add := client.FileAdd{Name: "staff.csv", Data: base64.StdEncoding.EncodeToString([]byte(list))}
	f, err := ops.AddFile(ctx, add)
	if err != nil {
		t.Fatal(err)
	}
	if f.Rows != 2 || len(f.Sheets) != 1 || len(f.Sheets[0].Columns) != 2 || f.Sheets[0].Columns[0].Kind != "email" || f.Sheets[0].Columns[0].Shown {
		t.Fatalf("%+v", f)
	}
	if f, err = ops.ShowFileColumn(ctx, f.ID, client.FileColumnAsk{Column: "Plan", Show: true}); err != nil || !f.Sheets[0].Columns[1].Shown {
		t.Fatalf("show: %v %+v", err, f)
	}
	all, err := ops.Files(ctx)
	if err != nil || len(all.Files) != 1 || len(all.Systems) == 0 {
		t.Fatalf("list: %v %+v", err, all)
	}
	if f, err = ops.AllowFile(ctx, f.ID, client.FileFlowAsk{System: all.Systems[0], Allow: true}); err != nil || !slices.Equal(f.Systems, all.Systems[:1]) {
		t.Fatalf("allow: %v %+v", err, f)
	}
	if f, err = ops.AllowFile(ctx, f.ID, client.FileFlowAsk{System: all.Systems[0]}); err != nil || len(f.Systems) != 0 {
		t.Fatalf("stop: %v %+v", err, f)
	}
	saved, err := ops.SaveFile(ctx, f.ID, "csv")
	raw, _ := base64.StdEncoding.DecodeString(saved.Data)
	if err != nil || saved.Name != "staff.csv" || !strings.Contains(string(raw), "bo.lind@example.org,Paid") {
		t.Fatalf("save: %v %s %q", err, saved.Name, raw)
	}
	// The same file with its first row as data takes the place of the one before.
	add.NoHeader, add.Again = true, f.ID
	if f, err = ops.AddFile(ctx, add); err != nil || f.Name != "staff.csv" || f.Rows != 3 || !f.Sheets[0].NoHeader {
		t.Fatalf("again: %v %+v", err, f)
	}
	if err := ops.RemoveFile(ctx, f.ID); err != nil {
		t.Fatal(err)
	}
	if all, err = ops.Files(ctx); err != nil || len(all.Files) != 0 {
		t.Fatalf("after removing: %v %+v", err, all)
	}
	if _, err := ops.SaveFile(ctx, f.ID, "csv"); err == nil {
		t.Error("a removed file was saved")
	}
}
