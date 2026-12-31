// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/doing"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/secrets"
)

func TestDoingFirstDirectoryRead(t *testing.T) {
	o := testOps(t, nil)
	if err := os.MkdirAll(o.directory, 0700); err != nil {
		t.Fatal(err)
	}
	ask := appFor(t, &asSomebody{nodeOps: o, manages: true})
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	store := index.NewStore(o.directory, env)
	spec := &contract.Index{Kinds: []contract.IndexKind{{Kind: "person", Label: "People", Action: "people", Rows: "out.rows", Fields: map[string]string{"id": "row.id", "title": "row.name"}, Next: &contract.IndexNext{Input: "page", Value: "out.next"}}}}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	get := func(after string) doing.View {
		t.Helper()
		var v doing.View
		code, body := ask("GET", "/api/doing?after="+after, nil)
		if code != 200 || json.Unmarshal([]byte(body), &v) != nil {
			t.Fatalf("view: %d %s", code, body)
		}
		raw, _ := json.Marshal(v)
		if strings.Contains(string(raw), "Private value") {
			t.Fatal("the view includes directory data")
		}
		return v
	}
	paused := make(chan int)
	resume := make(chan struct{})
	r := &index.Refresher{Store: store, Log: o.log, Conns: func() ([]index.Conn, error) {
		return []index.Conn{{ID: "c1", Name: "Directory", Spec: spec}}, nil
	}, Read: func(ctx context.Context, c index.Conn, action string, in map[string]any) (map[string]any, error) {
		var page int
		_, _ = fmt.Sscan(fmt.Sprint(in["page"]), &page)
		if paused != nil && (page == 1 || page == 2) {
			select {
			case paused <- page:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			select {
			case <-resume:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		rows := make([]any, 1000)
		for i := range rows {
			rows[i] = map[string]any{"id": fmt.Sprint(page*1000 + i), "name": "Private value"}
		}
		out := map[string]any{"rows": rows, "next": nil}
		if page < 29 {
			out["next"] = fmt.Sprint(page + 1)
		}
		return out, nil
	}}
	done := make(chan error, 1)
	go func() { done <- r.Refresh(ctx, "Directory") }()
	var v doing.View
	for n := 1; n <= 2; n++ {
		select {
		case <-paused:
		case err := <-done:
			t.Fatalf("ended early: %v %+v", err, store.Statuses())
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		v = get(v.Revision)
		if len(v.Now) != 1 || v.Now[0].Count != 1000*n || v.Now[0].Total != 0 || !v.Now[0].Stoppable || v.Now[0].What != "Reading the people of Directory" {
			t.Fatalf("progress: %+v", v.Now)
		}
		if n == 1 {
			resume <- struct{}{}
		}
	}
	var out strings.Builder
	printDoing(o.directory, o.getenv, &out)
	if !strings.Contains(out.String(), "2000 so far") {
		t.Fatal(out.String())
	}
	if code, body := ask("POST", "/api/doing/stop", map[string]string{"id": v.Now[0].ID}); code != 200 {
		t.Fatalf("stop: %d %s", code, body)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if len(get(v.Revision).Now) != 0 || len(store.Stamps()) != 0 {
		t.Fatal("stopped read left work or an incomplete snapshot")
	}
	paused = nil
	if err := r.Refresh(ctx, "Directory"); err != nil {
		t.Fatal(err)
	}
	if st := store.Statuses()["c1"]; st.People != 30000 || st.State != index.StateIdle {
		t.Fatalf("continued: %+v", st)
	}
}

func TestDoingRecent(t *testing.T) {
	o := testOps(t, nil)
	if err := os.MkdirAll(o.directory, 0700); err != nil {
		t.Fatal(err)
	}
	a := activity.Recorder{Dir: o.directory}
	for _, e := range []activity.Entry{{OK: true}, {Connection: "Private value", Action: "Private value", TookMS: new(int64(123)), Refused: true}} {
		if err := a.Record(e); err != nil {
			t.Fatal(err)
		}
	}
	v, err := o.Doing(t.Context(), "")
	if err != nil || len(v.Just) != 2 || v.Just[0].Outcome != "Refused" || *v.Just[0].TookMS != 123 || v.Just[1].TookMS != nil || strings.Contains(v.Just[0].What, "Private value") {
		t.Fatalf("recent: %+v %v", v.Just, err)
	}
}

func TestDoingAndStatusShareTheListSchedule(t *testing.T) {
	o := testOps(t, nil)
	st, data, err := o.open()
	if err != nil {
		t.Fatal(err)
	}
	data.Connections = []local.Connection{{ID: "c1", Name: "Directory", Connector: "http", Index: &local.IndexSettings{Spec: &contract.Index{Kinds: []contract.IndexKind{{Kind: "person", Label: "People"}}}}}}
	if err := st.Save(data); err != nil {
		t.Fatal(err)
	}
	last := time.Now().UTC().Truncate(time.Second)
	if err := index.NewStore(o.directory, nil).SetStatus(index.Status{Conn: "c1", Last: last, State: index.StateIdle}); err != nil {
		t.Fatal(err)
	}
	_, job := doing.Start(t.Context(), o.directory, doing.Work{Kind: doing.Test, System: "Directory"})
	defer job.End()
	v, err := o.Doing(t.Context(), "")
	if err != nil || len(v.Now) != 1 || len(v.Next) != 3 || !v.Next[0].When.Equal(last.Add(index.DefaultEvery)) {
		t.Fatalf("work: %+v %+v %v", v.Now, v.Next, err)
	}
	var stdout, stderr strings.Builder
	if code := runStatus([]string{"--state-dir", o.directory}, &stdout, &stderr, o.getenv); code != 0 {
		t.Fatal(stderr.String())
	}
	for _, words := range []string{v.Now[0].What, v.Next[0].What, v.Next[0].When.Format(time.RFC3339)} {
		if !strings.Contains(stdout.String(), words) {
			t.Errorf("status missing %q in %s", words, stdout.String())
		}
	}
	ask := appFor(t, &asSomebody{nodeOps: o, person: "guest"})
	if code, _ := ask("GET", "/api/doing", nil); code != 403 {
		t.Errorf("guest got %d", code)
	}
	if code, _ := ask("POST", "/api/doing/stop", map[string]string{"id": v.Now[0].ID}); code != 403 {
		t.Errorf("guest stop got %d", code)
	}
}

func TestAllReadIsTheOldestReading(t *testing.T) {
	o := testOps(t, nil)
	st, data, err := o.open()
	if err != nil {
		t.Fatal(err)
	}
	people := &local.IndexSettings{Spec: &contract.Index{Kinds: []contract.IndexKind{{Kind: "person", Label: "People"}}}}
	data.Connections = []local.Connection{{ID: "c1", Name: "Directory", Connector: "http", Index: people}, {ID: "c2", Name: "Helpdesk", Connector: "http", Index: people}}
	if err := st.Save(data); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	store := index.NewStore(o.directory, nil)
	if err := store.SetStatus(index.Status{Conn: "c1", Last: now}); err != nil {
		t.Fatal(err)
	}
	if at := o.allRead(); !at.IsZero() {
		t.Errorf("a list was never read, and all are said to be read at %s", at)
	}
	if err := store.SetStatus(index.Status{Conn: "c2", Last: now.Add(-3 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if at := o.allRead(); !at.Equal(now.Add(-3 * time.Hour)) {
		t.Errorf("all read at %s, want the oldest reading", at)
	}
}
