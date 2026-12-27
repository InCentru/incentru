// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/checkup"
	"github.com/InCentru/incentru/internal/client"
)

// waitCheckUp starts a check-up and waits for its result.
func waitCheckUp(t *testing.T, ops *nodeOps, ask client.CheckUpAsk) client.CheckUpView {
	t.Helper()
	v, _ := followCheckUp(t, ops, ask)
	return v
}

// followCheckUp also says whether findings showed while the check-up was still being made.
func followCheckUp(t *testing.T, ops *nodeOps, ask client.CheckUpAsk) (v client.CheckUpView, soFar bool) {
	t.Helper()
	ctx := context.Background()
	started, err := ops.StartCheckUp(ctx, ask)
	if err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		v, err := ops.CheckUp(ctx, started.ID)
		if err != nil {
			t.Fatal(err)
		}
		if v.State != client.CheckUpRunning {
			return v, soFar
		}
		soFar = soFar || v.FixNow+v.Worth+v.Fine > 0
	}
	t.Fatal("the check-up did not end within a minute")
	return client.CheckUpView{}, false
}

func TestCheckUpOfTheDemo(t *testing.T) {
	ops := testOps(t, nil)
	ops.base, ops.demoAddrs = t.Context(), [3]string{"127.0.0.1:0", "127.0.0.1:0", "127.0.0.1:0"}
	ctx := context.Background()
	demo, err := ops.StartDemo(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer ops.demo.stop()

	t.Run("a website", func(t *testing.T) {
		v, soFar := followCheckUp(t, ops, client.CheckUpAsk{System: demoSiteName})
		if v.State != client.CheckUpDone || !v.Website || v.FixNow == 0 || v.Worth == 0 || v.Fine == 0 || v.Pages == 0 {
			t.Fatalf("%+v", v)
		}
		if !soFar {
			t.Error("nothing showed until the whole check-up had ended")
		}
		for _, g := range v.Groups {
			for _, f := range g.Findings {
				if f.Title == "" || g.Key != "fine" && (f.Do == "" || f.Who == "") {
					t.Errorf("%s says too little: %+v", f.Key, f)
				}
			}
		}
		f, err := ops.SaveCopy(ctx, client.CopySave{Source: client.CopySource{CheckUp: v.ID}, Format: "pdf", Names: true})
		if err != nil {
			t.Fatal(err)
		}
		if b, err := base64.StdEncoding.DecodeString(f.Data); err != nil || !bytes.HasPrefix(b, []byte("%PDF")) || !strings.HasSuffix(f.Name, ".pdf") {
			t.Errorf("not a PDF: %s %v", f.Name, err)
		}
	})

	t.Run("by its address, with nothing set up", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "state")
		tmp := t.TempDir()
		t.Setenv("TMPDIR", tmp)
		code, out, errs := invoke(t, nil, "checkup", demo.SiteAddress, "--json", "--state-dir", dir)
		var v client.CheckUpView
		if err := json.Unmarshal([]byte(out), &v); code != 0 || err != nil {
			t.Fatalf("%d %v\n%s\n%s", code, err, out, errs)
		}
		// Its certificate is made by the demo, so nothing here trusts it.
		if v.FixNow == 0 || v.Address == "" {
			t.Errorf("%+v", v)
		}
		if _, err := os.Stat(dir); err == nil {
			t.Error("a check-up made a state directory")
		}
		if left, _ := os.ReadDir(tmp); len(left) != 0 {
			t.Errorf("left behind: %v", left)
		}
	})
}

func TestCheckUpOfADirectory(t *testing.T) {
	env, directory := startIndexedDemoWith(t, func(context.Context, string) error { return nil })
	ops := &nodeOps{directory: directory, getenv: func(name string) string { return env[name] }}
	ctx := context.Background()
	v := waitCheckUp(t, ops, client.CheckUpAsk{System: demoDirectoryName})
	if v.State != client.CheckUpDone || v.Website {
		t.Fatalf("%+v", v)
	}

	// The next check-up, made by hand, found people the directory lists.
	names := []string{"Viktor Olsen", "Priya Nair"}
	st, err := ops.checkUpStore()
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.Load(v.ID)
	if err != nil {
		t.Fatal(err)
	}
	first := p.ID
	p.ID, p.Made, p.Change = checkup.NewID(), p.Made.Add(time.Second), nil
	p.Findings = append(p.Findings, checkup.Topic("no_two_step", []checkup.Item{{Title: names[0]}, {Title: names[1]}}, 2))
	if err := st.Add(p); err != nil {
		t.Fatal(err)
	}
	text := func(as bool) string {
		f, err := ops.SaveCopy(ctx, client.CopySave{Source: client.CopySource{CheckUp: p.ID}, Format: "csv", Names: as})
		if err != nil {
			t.Fatal(err)
		}
		b, _ := base64.StdEncoding.DecodeString(f.Data)
		return string(b)
	}
	without, with := text(false), text(true)
	for _, n := range names {
		if strings.Contains(without, n) {
			t.Errorf("the copy without names holds %q", n)
		}
		if !strings.Contains(with, n) {
			t.Errorf("the copy with names lacks %q", n)
		}
	}

	shown, err := ops.CheckUp(ctx, p.ID)
	if err != nil || shown.Change == "" || len(shown.Earlier) != 1 || shown.Earlier[0].ID != first {
		t.Errorf("the second check-up: %+v %v", shown, err)
	}
	if list, err := ops.CheckUps(ctx); err != nil || len(list) != 1 || list[0].ID != p.ID {
		t.Errorf("the latest of each: %+v %v", list, err)
	}
	if err := ops.DeleteCheckUp(ctx, first); err != nil {
		t.Error(err)
	}
	if _, err := ops.CheckUp(ctx, first); err == nil {
		t.Error("a deleted check-up still opens")
	}
}
