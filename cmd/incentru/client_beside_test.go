// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/tasks"
)

// waited is the comparison v once it is no longer being worked out.
func (r *besideRig) waited(ctx context.Context, v client.BesideView, err error) client.BesideView {
	r.t.Helper()
	for end := time.Now().Add(time.Minute); err == nil && (v.State == tasks.BesideReading || v.State == tasks.BesideChecking); v, err = r.ops.Beside(ctx, v.ID) {
		if time.Now().After(end) {
			r.t.Fatal("the comparison doesn't end")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		r.t.Fatal(err)
	}
	return v
}

func TestTheAppComparesATaskWithItsScript(t *testing.T) {
	r := newBesideRig(t)
	ctx := i18n.WithLang(context.Background(), "ro")
	r.task(strings.Replace(strings.Replace(besidePeople, "WHERE", "", 1), `"name":`, `"script": {"name": "set-teams.ps1"}, "name":`, 1))

	l, err := r.ops.Besides(ctx, "own:try")
	if err != nil || l.Script != "set-teams.ps1" || !l.Changes || l.Now != nil || len(l.Past) != 0 || len(l.Routines) != 0 {
		t.Fatalf("%v %+v", err, l)
	}
	draft, err := r.ops.ReadTable(ctx, client.TableFile{Task: "own:try", Table: "people", Name: "people.csv",
		Data: base64.StdEncoding.EncodeToString([]byte("login,team\nmei.chen,Research\nhana.sato,\nfelix.novak,\n"))})
	if err != nil {
		t.Fatal(err)
	}
	given := client.BesideGiven{Tables: map[string]client.TaskTableGiven{"people": {Draft: draft.Draft, Match: draft.Match}}}
	b, err := r.ops.BesideBefore(ctx, "own:try", given)
	if b = r.waited(ctx, b, err); b.State != tasks.BesideWaiting || !b.Kept.After(b.Started) {
		t.Fatalf("%+v", b)
	}
	r.set("mei.chen", "description", "Works in Research")
	b, err = r.ops.BesideAfter(ctx, b.ID)
	b = r.waited(ctx, b, err)
	if b.Verdict != tasks.BesideDifferent || b.Same != 1 || b.OnlyTask != 2 || len(b.Groups) != 1 || !strings.HasPrefix(b.Groups[0].Say, "Scriptul sare peste") {
		raw, _ := json.MarshalIndent(b, "", " ")
		t.Fatalf("%s", raw)
	}
	rows, err := r.ops.BesideRows(ctx, b.ID, b.Groups[0].N, 1)
	if err != nil || rows.Of != 2 || len(rows.Rows) != 1 || rows.Rows[0].Task != "Works in" && rows.Rows[0].Task != "Works in " {
		t.Fatalf("%v %+v", err, rows)
	}
	if f, err := r.ops.SaveBeside(ctx, b.ID, "csv"); err != nil || !strings.HasPrefix(f.Name, "Diferențe ") {
		t.Fatalf("%v %s", err, f.Name)
	} else if raw, _ := base64.StdEncoding.DecodeString(f.Data); !strings.Contains(string(raw), "hana.sato") {
		t.Fatalf("%s", raw)
	}
	if b, err = r.ops.ChooseBeside(ctx, b.ID, b.Groups[0].N, tasks.BesideFine); err != nil || b.Verdict != tasks.BesideSame || b.Fine != 2 {
		t.Fatalf("%v %s %+v", err, b.Verdict, b.BesideCounts)
	}
	if l, err = r.ops.Besides(ctx, "own:try"); err != nil || l.Now == nil || l.Now.ID != b.ID || l.InARow != 1 || !l.Past[0].Kept {
		t.Fatalf("%v %+v", err, l)
	}
	if err := r.ops.DeleteBeside(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	if l, err = r.ops.Besides(ctx, "own:try"); err != nil || l.Now != nil || len(l.Past) != 1 || l.Past[0].Kept {
		t.Fatalf("%v %+v", err, l)
	}
	if _, err := r.ops.Beside(ctx, b.ID); statusOf(err) != http.StatusNotFound {
		t.Fatal(err)
	}
}

func TestTheAppComparesTheFileOfAScript(t *testing.T) {
	r := newBesideRig(t)
	ctx := context.Background()
	r.task(strings.Replace(besideExport, "NAME", "item.sn", 1))
	b, err := r.ops.ReadBesideFile(ctx, "own:try", client.BesideFile{Name: "export.csv", Data: base64.StdEncoding.EncodeToString([]byte("user;name\nmei.chen;Chen\nnobody;None\n"))})
	if err != nil || b.State != tasks.BesideWaiting || !slices.Equal(b.ScriptColumns, []string{"user", "name"}) {
		t.Fatalf("%v %+v", err, b)
	}
	if _, err := r.ops.CompareBeside(ctx, "own:other", client.BesideCompare{ID: b.ID}); err == nil {
		t.Fatal("it is compared with another task")
	}
	b, err = r.ops.CompareBeside(ctx, "own:try", client.BesideCompare{ID: b.ID, By: "Login", Columns: map[string]string{"user": "Login", "name": "Family name"}})
	b = r.waited(ctx, b, err)
	if b.Verdict != tasks.BesideDifferent || b.Same != 1 || b.OnlyScript != 1 || b.OnlyTask != b.Of-2 {
		t.Fatalf("%s %+v", b.Verdict, b.BesideCounts)
	}
	again, err := r.ops.BesideAgain(ctx, b.ID)
	if again = r.waited(ctx, again, err); again.BesideCounts != b.BesideCounts {
		t.Fatalf("%+v", again.BesideCounts)
	}
}

func TestTheAppComparesARunForEachRow(t *testing.T) {
	r := newBesideRig(t)
	ctx := context.Background()
	r.task(besidePhones)
	draft, err := r.ops.ReadList(ctx, client.ListFile{Task: "own:try", Name: "phones.csv", Data: base64.StdEncoding.EncodeToString([]byte("Who,Number\nmei.chen,+1 555 0201\nines.duarte,+1 555 0202\n"))})
	if err != nil {
		t.Fatal(err)
	}
	start := func(match map[string]string) (client.BesideView, error) {
		return r.ops.BesideBefore(ctx, "own:try", client.BesideGiven{List: &client.TaskTableGiven{Draft: draft.Draft, Match: match}})
	}
	for _, match := range []map[string]string{{"Who": ""}, {"Who": "login", "Number": "login"}} {
		if _, err := start(match); statusOf(err) != http.StatusBadRequest {
			t.Fatalf("%v: %v", match, err)
		}
	}
	b, err := start(map[string]string{"Who": "login", "Number": "phone"})
	b = r.waited(ctx, b, err)
	r.set("mei.chen", "telephoneNumber", "+1 555 0201")
	r.set("ines.duarte", "telephoneNumber", "+1 555 0202")
	b, err = r.ops.BesideAfter(ctx, b.ID)
	if b = r.waited(ctx, b, err); b.Verdict != tasks.BesideSame || b.Same != 2 {
		t.Fatalf("%s %+v %v", b.Verdict, b.BesideCounts, b.Why)
	}
}

func TestANewerVersionOfATaskNamesTheOneItReplaces(t *testing.T) {
	r := newBesideRig(t)
	ctx := context.Background()
	var own contract.OwnTask
	if err := json.Unmarshal([]byte(strings.Replace(besidePhones, `"name":`, `"script": {"name": "phones.ps1"}, "name":`, 1)), &own); err != nil {
		t.Fatal(err)
	}
	saved, err := r.ops.SaveOwnTask(ctx, "", "", own, nil)
	if err != nil {
		t.Fatal(err)
	}
	e, err := r.ops.taskEngine()
	if err != nil {
		t.Fatal(err)
	}
	own.ID, own.Name = "", "Set the phones"
	w, err := e.Written().Save(tasks.Written{Task: own, Time: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	x, err := r.ops.WrittenTask(ctx, w.ID)
	if err != nil || x.Over == nil || x.Over.ID != saved.ID || x.Over.Name != "Set phones" {
		t.Fatalf("%v %+v", err, x.Over)
	}
	if l, err := r.ops.Besides(ctx, tasks.PrefixOwn+saved.ID); err != nil || l.Rewritten != tasks.PrefixWritten+w.ID {
		t.Fatalf("%v %+v", err, l)
	}
	if _, err := r.ops.SaveOwnTask(ctx, saved.ID, w.ID, own, nil); err != nil {
		t.Fatal(err)
	}
	if l, err := r.ops.Besides(ctx, tasks.PrefixOwn+saved.ID); err != nil || l.Rewritten != "" || l.Title != "Set the phones" {
		t.Fatalf("%v %+v", err, l)
	}
}

func TestNightlyComparisonSettingsAreSharedByTheAppAndCommand(t *testing.T) {
	r := newBesideRig(t)
	ctx := t.Context()
	const task = "own:try"
	r.task(besideStaff)
	settings := client.BesideNight{At: "23:55", Minutes: 14}
	code, out, errOut := invoke(t, r.env, "tasks", "beside", "nightly", task, "--at", "23:55", "--minutes", "14")
	if code != 0 || !strings.Contains(out, "23:55") {
		t.Fatalf("%d: %s %s", code, out, errOut)
	}
	l, err := r.ops.Besides(ctx, task)
	if err != nil || l.Night == nil || *l.Night != settings || l.NightProblem != "" {
		t.Fatalf("%+v %v", l, err)
	}
	for _, bad := range []client.BesideNight{{At: "25:00", Minutes: 1}, {At: "01:00"}, {At: "00:00", Minutes: 1440}} {
		if _, err := r.ops.SetBesideNight(ctx, task, &bad); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	settings.At = "02:17"
	if l, err = r.ops.SetBesideNight(ctx, task, &settings); err != nil || l.Night == nil || *l.Night != settings {
		t.Fatalf("%+v %v", l, err)
	}
	code, out, errOut = invoke(t, r.env, "tasks", "beside", task, "--json")
	var got struct {
		Night client.BesideNight `json:"night"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &got) != nil || got.Night != settings {
		t.Fatalf("%d: %s %s", code, out, errOut)
	}
	if code, out, errOut = invoke(t, r.env, "tasks", "beside", "off", task); code != 0 {
		t.Fatalf("%d: %s %s", code, out, errOut)
	}
	for _, spec := range []string{besidePhones, strings.Replace(besidePeople, "WHERE", "", 1), strings.Replace(besideExport, "NAME", "item.sn", 1)} {
		r.task(spec)
		l, err = r.ops.Besides(ctx, task)
		if err != nil || l.Night != nil || l.Changes && l.NightProblem == "" {
			t.Fatalf("%+v %v", l, err)
		}
		if _, err := r.ops.SetBesideNight(ctx, task, &settings); err == nil {
			t.Fatalf("accepted %s", spec)
		}
	}
}
