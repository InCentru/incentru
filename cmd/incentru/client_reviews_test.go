// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/access"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/copies"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/tasks"
)

func TestAnAccessReviewEndsInOneTaskAndAFile(t *testing.T) {
	env, directory := startIndexedDemoWith(t, func(context.Context, string) error { return nil })
	ops := &nodeOps{directory: directory, getenv: func(name string) string { return env[name] }}
	ctx := context.Background()
	made, err := ops.StartReview(ctx, client.PeopleAccessQuery{})
	if err != nil {
		t.Fatal(err)
	}
	look := func(q client.ReviewQuery) client.ReviewView {
		t.Helper()
		v, err := ops.Review(ctx, made.ID, q)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	all := look(client.ReviewQuery{Limit: 1000})
	if all.Total != made.People || all.Accounts != made.Accounts || len(all.Rounds) != 0 {
		t.Fatalf("a new review: %+v", all.ReviewSummary)
	}
	// Two people lose their access, and the rest keep theirs.
	leaving := map[string]bool{"Viktor Olsen": true, "Priya Nair": true}
	marks := map[string]string{}
	removed := 0
	for _, r := range all.Rows {
		for _, c := range r.Cells {
			marks[c.Account] = "keep"
			if leaving[r.Name] {
				marks[c.Account] = "remove"
				removed++
			}
		}
	}
	if err := ops.MarkReview(ctx, made.ID, map[string]string{all.Rows[0].Cells[0].Account: "keep"}); err != nil {
		t.Fatal(err)
	}
	if err := ops.FinishReview(ctx, made.ID, ""); err == nil || !strings.Contains(err.Error(), "have no answer yet") {
		t.Fatalf("finish too early: %v", err)
	}
	if err := ops.MarkReview(ctx, made.ID, marks); err != nil {
		t.Fatal(err)
	}
	if v := look(client.ReviewQuery{Only: "open"}); v.Total != 0 {
		t.Errorf("%d people are still open", v.Total)
	}
	if err := ops.FinishReview(ctx, made.ID, "Dana Example"); err != nil {
		t.Fatal(err)
	}
	v := look(client.ReviewQuery{Only: "remove"})
	if v.Total != 2 || v.Remove != removed || len(v.Rounds) != 1 || len(v.Rounds[0]) != 2 {
		t.Fatalf("to remove: %+v, rounds %+v, by hand %+v", v.ReviewSummary, v.Rounds, v.ByHand)
	}

	// One task takes the access of both away, each only where the review says so.
	req := client.TaskRequest{}
	for _, p := range v.Rounds[0] {
		req.Each = append(req.Each, client.TaskFor{Person: map[string]any{"person": p.ID, "title": p.Name, "accounts": anys(p.Accounts)}, Systems: p.Systems})
	}
	plan, err := ops.PreviewTask(ctx, leavingTask, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Systems) == 0 || plan.Systems[0].For == nil || !leaving[plan.Systems[0].For.Name] {
		t.Fatalf("plan: %+v", plan.Systems)
	}
	run, err := ops.RunTask(ctx, plan.ID, time.Time{}, false)
	if err != nil {
		t.Fatal(err)
	}
	e, err := ops.taskEngine()
	if err != nil {
		t.Fatal(err)
	}
	wait, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if r, err := e.Wait(wait, run.ID); err != nil || r.State == tasks.RunFailed {
		t.Fatalf("run: %v, %v", r, err)
	}
	if v := look(client.ReviewQuery{}); len(v.Rounds) != 0 || v.Taken+len(v.ByHand) != removed {
		t.Errorf("after the task: rounds %+v, %d taken, by hand %+v", v.Rounds, v.Taken, v.ByHand)
	}

	// The file with names holds them and leaves nothing behind; the other one has stand-ins.
	src := client.CopySource{Review: made.ID}
	text := func(names bool) (client.CopyFile, string) {
		t.Helper()
		f, err := ops.SaveCopy(ctx, client.CopySave{Source: src, Format: copies.CSV, Names: names})
		if err != nil {
			t.Fatal(err)
		}
		b, _ := base64.StdEncoding.DecodeString(f.Data)
		return f, string(b)
	}
	f, with := text(true)
	if f.Copy != "" || !strings.Contains(f.Name, "with-names") || !strings.Contains(with, "Viktor Olsen") || !strings.Contains(with, "Dana Example") || !strings.Contains(with, "Not known") {
		t.Errorf("with names: %s\n%s", f.Name, with)
	}
	if kept, _ := os.ReadDir(filepath.Join(directory, copies.Dir)); len(kept) != 0 {
		t.Errorf("the file with names was kept: %v", kept)
	}
	f, without := text(false)
	if f.Copy == "" || !strings.Contains(f.Name, "without-names") {
		t.Errorf("without names: %+v", f.Name)
	}
	for _, name := range []string{"Viktor", "viktor", "Priya", "Dana", "@example.org"} {
		if strings.Contains(without, name) {
			t.Errorf("the file without names holds %q", name)
		}
	}
	if _, err := ops.SaveCopy(ctx, client.CopySave{Source: client.CopySource{Access: &client.PeopleAccessQuery{Filter: "admins"}}, Format: copies.PDF, Names: true}); err != nil {
		t.Errorf("the table as a PDF: %v", err)
	}
	if _, err := ops.SaveCopy(ctx, client.CopySave{Source: client.CopySource{Person: "x"}, Format: copies.CSV, Names: true}); err == nil {
		t.Error("a person's page was saved with names")
	}
	if err := ops.DeleteReview(ctx, made.ID); err != nil {
		t.Fatal(err)
	}
	if list, err := ops.Reviews(ctx); err != nil || len(list) != 0 {
		t.Errorf("after the delete: %+v, %v", list, err)
	}
}

func TestAFinishedReviewOfThousandsComesInPages(t *testing.T) {
	env, directory := startIndexedDemoWith(t, func(context.Context, string) error { return nil })
	ops := &nodeOps{directory: directory, getenv: func(name string) string { return env[name] }}
	ctx := context.Background()
	s, err := ops.reviews()
	if err != nil {
		t.Fatal(err)
	}
	c, err := ops.index()
	if err != nil {
		t.Fatal(err)
	}
	e, err := ops.taskEngine()
	if err != nil {
		t.Fatal(err)
	}
	d, err := e.Def(ctx, leavingTask)
	if err != nil {
		t.Fatal(err)
	}
	// 1,100 people have an account in a system the task takes accounts away in, and one in a
	// system incentru does not know any more.
	var in *index.Snapshot
	for id := range c.Store.Stamps() {
		if snap, err := c.Store.Load(id); err == nil && slices.Contains(d.Systems(), snap.ConnName) && len(snap.Accounts) > 0 {
			in = snap
		}
	}
	if in == nil {
		t.Fatal("the task has no system")
	}
	in.Accounts = nil
	r := &access.Review{Head: access.Head{ID: copies.NewID(), Made: time.Now().UTC()}}
	marks := map[string]string{}
	for i := range 1100 {
		id := fmt.Sprintf("many-%d", i)
		in.Accounts = append(in.Accounts, index.Account{ID: id, Name: "Person " + id, Login: id})
		here, gone := index.AccountKey(in.Conn, id), "gone/"+id
		r.Rows = append(r.Rows, access.ReviewRow{Person: id, Name: "Person " + id, Accounts: []access.ReviewAccount{
			{Key: here, Conn: in.Conn, System: in.ConnName, Login: id}, {Key: gone, Conn: "gone", System: "Old system", Login: id}}})
		marks[here], marks[gone] = access.Remove, access.Remove
	}
	r.People, r.Accounts = 1100, 2200
	if err := errors.Join(c.Store.Save(in), s.Add(r), s.Mark(r.ID, marks), s.Finish(r.ID, "", time.Now())); err != nil {
		t.Fatal(err)
	}
	if err := ops.ReviewByHand(ctx, r.ID, "gone/many-3", true); err != nil {
		t.Fatal(err)
	}
	v, err := ops.Review(ctx, r.ID, client.ReviewQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Rounds) != maxRounds || v.RoundsTotal != 11 || len(v.Rounds[9]) != tasks.MaxEach {
		t.Errorf("%d rounds of %d", len(v.Rounds), v.RoundsTotal)
	}
	if len(v.ByHand) != accessRows || v.HandTotal != 1100 || v.HandLeft != 1099 || v.Taken != 1 || len(v.Rows) != accessRows {
		t.Errorf("%d by hand of %d, %d left, %d taken, %d rows", len(v.ByHand), v.HandTotal, v.HandLeft, v.Taken, len(v.Rows))
	}
	next, err := ops.Review(ctx, r.ID, client.ReviewQuery{HandOffset: 1050})
	if err != nil || len(next.ByHand) != 50 || next.ByHand[0].Account != "gone/many-1050" || next.HandTotal != 1100 {
		t.Errorf("the last page: %d by hand of %d, %v", len(next.ByHand), next.HandTotal, err)
	}
}

func anys(list []string) []any {
	out := make([]any, 0, len(list))
	for _, x := range list {
		out = append(out, x)
	}
	return out
}

// Someone with two accounts in one system can keep one of them.
func TestAReviewTakesAwayOnlyTheAccountMarked(t *testing.T) {
	env, directory := startIndexedDemoWith(t, func(context.Context, string) error { return nil })
	ops := &nodeOps{directory: directory, getenv: func(name string) string { return env[name] }}
	ctx := context.Background()
	st, err := openIndex(directory)
	if err != nil {
		t.Fatal(err)
	}
	const second = "cn=priya.second,ou=people,dc=example,dc=org"
	conn, first := "", ""
	for id := range st.Stamps() {
		s, err := st.Load(id)
		if err != nil {
			t.Fatal(err)
		}
		if s.ConnName != "staff-directory" {
			continue
		}
		for _, a := range s.Accounts {
			if a.Name == "Priya Nair" {
				conn, first = id, a.ID
				a.ID, a.Login = second, "priya.second"
				s.Accounts = append(s.Accounts, a)
				break
			}
		}
		if err := st.Save(s); err != nil {
			t.Fatal(err)
		}
	}
	if first == "" {
		t.Fatal("Priya is not in the directory")
	}
	for _, remove := range [][]string{{second}, {first, second}} {
		made, err := ops.StartReview(ctx, client.PeopleAccessQuery{})
		if err != nil {
			t.Fatal(err)
		}
		v, err := ops.Review(ctx, made.ID, client.ReviewQuery{Limit: 1000})
		if err != nil {
			t.Fatal(err)
		}
		marks := map[string]string{}
		for _, r := range v.Rows {
			for _, c := range r.Cells {
				marks[c.Account] = "keep"
			}
		}
		for _, id := range remove {
			marks[conn+"/"+id] = "remove"
		}
		if err := ops.MarkReview(ctx, made.ID, marks); err != nil {
			t.Fatal(err)
		}
		if err := ops.FinishReview(ctx, made.ID, ""); err != nil {
			t.Fatal(err)
		}
		if v, err = ops.Review(ctx, made.ID, client.ReviewQuery{}); err != nil || len(v.Rounds) != 1 || len(v.Rounds[0]) != len(remove) {
			t.Fatalf("rounds: %+v, %v", v.Rounds, err)
		}
		req := tasks.Request{}
		for _, p := range v.Rounds[0] {
			req.Each = append(req.Each, tasks.Each{Person: map[string]any{"person": p.ID, "accounts": anys(p.Accounts)}, Systems: p.Systems})
		}
		e, err := ops.taskEngine()
		if err != nil {
			t.Fatal(err)
		}
		p, err := e.Plan(ctx, leavingTask, req, nil)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, s := range p.Systems {
			who, _ := s.Bound["person"].(map[string]any)
			id, _ := who["id"].(string)
			got = append(got, id)
		}
		slices.Sort(got)
		want := slices.Sorted(slices.Values(remove))
		if !slices.Equal(got, want) {
			t.Errorf("the task is for %v, not %v", got, want)
		}
	}
}
