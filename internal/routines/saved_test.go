// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/tasks"
)

var updateSaved = flag.Bool("update-saved", false, "write testdata/saved, the state folder of a computer that has been in use")

// The state folder in testdata/saved is that of a computer where a person turned routines on, a
// routine waits for their OK, a task ran and they made a task of their own. It is sealed with
// savedKey, which protects nothing else.
const savedKey = "aW52ZW50ZWQga2V5IG9mIGFuIGludmVudGVkIG9yZy4="

var savedAt = time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)

const officeModule = `{"contract":1,"key":"shop","name":"Example Shop","kind":"builtin","version":"1","language":15,
"actions":{"list_orders":{"read_only":true},"list_people":{"read_only":true},"post":{},"sales":{"read_only":true},
  "disable":{"undo":"enable"},"enable":{},
  "send":{"input_schema":{"type":"object","properties":{"to":{"type":"string"},"subject":{"type":"string"},"body":{"type":"string"},
    "attachments":{"type":"array","items":{"type":"object"}}}}}},
"index":{"kinds":[
  {"kind":"order","label":"Orders","action":"list_orders","rows":"out.orders","fields":{"id":"row.id","title":"row.number"}},
  {"kind":"person","label":"People","action":"list_people","rows":"out.people","fields":{"id":"row.id","title":"row.name"}}]},
"tasks":[
  {"key":"sales","title":"Sales","recipe":"report","steps":[
    {"key":"sales","title":"Count orders","action":"sales","input":{"from":"input.period.from"},"show":{"label":"Orders","value":"out.count"}}]},
  {"key":"leaving","title":"Turn off the account","recipe":"someone_leaving","steps":[
    {"key":"off","title":"Turn off the account","action":"disable","input":{"id":"input.person.id"}}]},
  {"key":"announce","title":"Post it","recipe":"announcement","steps":[{"key":"post","title":"Post","action":"post","input":{"text":"input.message"}}]}],
"watches":[
  {"key":"leaving","title":"Leaving","topic":"person_leaving","index":{"kind":"person","changes":["turned_off"]},"says":"{count} people are leaving"},
  {"key":"paid","title":"Paid orders","topic":"paid_order","index":{"kind":"order","changes":["added"]},"says":"{count} new paid orders"}]}`

// leaves notices, at at, that Priya Nair's account was turned off.
func (w *world) leaves(at time.Time) {
	w.t.Helper()
	if err := w.idx.Save(&index.Snapshot{Conn: "c1", ConnName: "Example Shop", Connector: "shop", At: at, LastFull: at,
		Entries:  []index.SnapshotEntry{{Kind: index.KindPerson, Label: "People"}, {Kind: "order", Label: "Orders"}},
		Accounts: []index.Account{{ID: "p1", Name: "Priya Nair", Email: "priya.nair@example.org"}, {ID: "p2", Name: "Jonas Berg", Email: "jonas.berg@example.org"}}}); err != nil {
		w.t.Fatal(err)
	}
	if err := w.idx.Record([]index.Event{{ID: "e1", Time: at, Conn: "c1", ConnName: "Example Shop", Kind: index.TurnedOff,
		Item: index.EventItem{Kind: index.KindPerson, ID: "p1", Title: "Priya Nair", Email: "priya.nair@example.org"}}}); err != nil {
		w.t.Fatal(err)
	}
}

func saveState(t *testing.T, dir string) {
	t.Helper()
	w := newWorldIn(t, savedAt, officeModule, dir, savedKey)
	ctx := t.Context()
	for key, in := range map[string]map[string]any{
		"big_orders": {"amount": 500, "post_to": "c1"}, "monthly_report": {"to": "owner@example.org"}, "someone_leaving": nil} {
		if _, err := w.e.FromReady(ctx, key, in); err != nil {
			t.Fatal(err)
		}
	}
	leaving, err := w.e.Get("someone-leaving")
	if err != nil {
		t.Fatal(err)
	}
	leaving.Do = []contract.Do{{Task: &contract.DoTask{ID: "recipe:someone_leaving", Input: map[string]string{"person": "item.email"}}}}
	if _, err := w.e.Save(ctx, leaving.Routine); err != nil {
		t.Fatal(err)
	}
	at := savedAt.Add(time.Second)
	w.leaves(at)
	w.set(at.Add(time.Second))
	w.tick()
	p, err := w.tasks.Plan(ctx, "recipe:someone_leaving", tasks.Request{Inputs: map[string]any{"person": "jonas.berg@example.org"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err := w.tasks.Start(ctx, p.ID, tasks.By{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if r, err = w.tasks.Wait(ctx, r.ID); err != nil || r.State != tasks.RunDone {
		t.Fatalf("%+v %v", r, err)
	}
	own, err := contract.ParseOwnTask([]byte(`{"name":"Tell everyone","inputs":[{"key":"what","label":"What?","type":"long_text","required":true}],
"steps":[{"key":"tell","recipe":"announcement","input":{"title":{"always":"News"},"message":{"ask":"what"}}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	own.ID = "tell-everyone"
	if _, err := w.tasks.Own().Save(own); err != nil {
		t.Fatal(err)
	}
}

// TestASavedStateGoesOn holds that what is saved on a computer goes on working: routines turned on
// from ready-made ones, a routine's run that waits for an OK, a run that can be undone, and a
// person's own task that runs a ready-made one.
func TestASavedStateGoesOn(t *testing.T) {
	saved := filepath.Join("testdata", "saved")
	if *updateSaved {
		if err := os.RemoveAll(saved); err != nil {
			t.Fatal(err)
		}
		saveState(t, saved)
		if err := filepath.WalkDir(saved, func(path string, _ os.DirEntry, err error) error {
			if err == nil && strings.HasSuffix(path, ".lock") {
				err = os.Remove(path)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(saved)); err != nil {
		t.Fatal(err)
	}
	w := newWorldIn(t, savedAt.Add(time.Hour), officeModule, dir, savedKey)
	ctx := t.Context()

	items, err := w.e.List()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, it := range items {
		if it.Problem != "" || !it.On {
			t.Fatalf("%s: on %v, %s", it.ID, it.On, it.Problem)
		}
		names = append(names, it.ID+" "+it.Ready+" "+it.Name)
	}
	slices.Sort(names)
	if got := strings.Join(names, "; "); got != "big-orders big_orders Big orders to Slack; monthly-report monthly_report Monthly report; someone-leaving someone_leaving When someone leaves" {
		t.Fatalf("routines: %s", got)
	}

	// The run that waits goes on after the OK.
	runs := w.e.Runs("someone-leaving")
	if len(runs) != 1 || runs[0].State != StateWaiting {
		t.Fatalf("runs: %+v", runs)
	}
	if _, err := w.ap.Decide(runs[0].ApprovalID, true, ""); err != nil {
		t.Fatal(err)
	}
	w.tick()
	run, err := w.e.Run(runs[0].ID)
	if err != nil || run.State != StateDone || run.TaskRun == "" {
		t.Fatalf("after the OK: %+v %v", run, err)
	}
	if r, err := w.tasks.Wait(ctx, run.TaskRun); err != nil || r.State != tasks.RunDone || r.Plan.Task != "recipe:someone_leaving" {
		t.Fatalf("task: %+v %v", r, err)
	}

	// The run that is done can be undone.
	all, err := w.tasks.Runs()
	if err != nil || len(all) != 2 {
		t.Fatalf("%d runs: %v", len(all), err)
	}
	i := slices.IndexFunc(all, func(r *tasks.Run) bool { return r.ID != run.TaskRun })
	if _, r, err := w.tasks.Undo(ctx, all[i].ID, nil, false); err != nil {
		t.Fatalf("undo: %+v %v", r, err)
	}
	if _, err := w.tasks.Wait(ctx, all[i].ID); err != nil {
		t.Fatal(err)
	}

	// The big order is posted, and the person's own task and the report run.
	yes := false
	big, err := w.e.Get("big-orders")
	if err != nil {
		t.Fatal(err)
	}
	big.AskFirst = &yes
	if _, err := w.e.Save(ctx, big.Routine); err != nil {
		t.Fatal(err)
	}
	w.paid("1051", "740.00 EUR", w.clock().Add(time.Second))
	w.set(w.clock().Add(5 * time.Second))
	w.tick()
	w.tasks.WaitAll(ctx)
	p, err := w.tasks.Plan(ctx, "own:tell-everyone", tasks.Request{Inputs: map[string]any{"what": "The office is closed on Monday."}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err := w.tasks.Start(ctx, p.ID, tasks.By{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if r, err = w.tasks.Wait(ctx, r.ID); err != nil || r.State != tasks.RunDone {
		t.Fatalf("own task: %+v %v", r, err)
	}
	if run, err := w.e.RunNow(ctx, "monthly-report"); err != nil || run.State != StateDone {
		t.Fatalf("report: %+v %v", run, err)
	}
	var did []string
	for _, c := range w.changes() {
		if !strings.HasPrefix(c, "sales ") {
			did = append(did, c)
		}
	}
	if len(did) != 5 || !strings.HasPrefix(did[0], "disable ") || !strings.HasPrefix(did[1], "enable ") ||
		did[2] != `post {"text":"Order Order 1051, 740.00 EUR"}` || did[3] != `post {"text":"The office is closed on Monday."}` || !strings.HasPrefix(did[4], "send ") {
		t.Fatalf("did %d things: %.600s", len(did), strings.Join(did, "\n"))
	}
}

func TestWhenSomeoneLeavesPreparesTheirTask(t *testing.T) {
	w := newWorldIn(t, savedAt, officeModule, t.TempDir(), savedKey)
	if _, err := w.e.FromReady(t.Context(), "someone_leaving", nil); err != nil {
		t.Fatal(err)
	}
	at := savedAt.Add(time.Second)
	w.leaves(at)
	w.set(at.Add(time.Second))
	w.tick()
	runs := w.e.Runs("someone-leaving")
	if len(runs) != 1 || runs[0].State != StateWaiting {
		t.Fatalf("runs: %+v", runs)
	}
	if _, err := w.ap.Decide(runs[0].ApprovalID, true, ""); err != nil {
		t.Fatal(err)
	}
	w.tick()
	w.tasks.WaitAll(t.Context())
	if got := strings.Join(w.changes(), "; "); got != `disable {"id":"p1"}` {
		t.Fatalf("did: %s", got)
	}
}
