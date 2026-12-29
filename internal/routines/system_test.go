// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/tasks"
)

// systemWorld is a world whose connection keeps the watches turned off for it.
func systemWorld(t *testing.T, now time.Time) (*world, func(key string, on bool) []SystemWatch) {
	t.Helper()
	people := `{"kind":"person","label":"People","action":"list_orders","rows":"out.people","fields":{"id":"row.id","title":"row.name"}},`
	w := newWorldWith(t, now, strings.Replace(shopModule, `"index":{"kinds":[`, `"index":{"kinds":[`+people, 1))
	conns, _ := w.tasks.Conns(t.Context())
	conn := conns[0]
	w.tasks = tasks.New(tasks.Config{Conns: func() ([]tasks.Conn, error) { return []tasks.Conn{conn}, nil }, Run: w.run, Now: w.clock})
	w.e.cfg.Tasks = w.tasks
	return w, func(key string, on bool) []SystemWatch {
		t.Helper()
		err := w.e.SetSystemWatch(t.Context(), "c1", key, "Watching Example Shop", on, func(off bool) error {
			conn.WatchOff = slices.DeleteFunc(slices.Clone(conn.WatchOff), func(k string) bool { return k == key })
			if off {
				conn.WatchOff = append(conn.WatchOff, key)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		ws, err := w.e.SystemWatches(t.Context(), "c1")
		if err != nil {
			t.Fatal(err)
		}
		return ws
	}
}

func watchOf(t *testing.T, ws []SystemWatch, key string) SystemWatch {
	t.Helper()
	i := slices.IndexFunc(ws, func(w SystemWatch) bool { return w.Key == key })
	if i < 0 {
		t.Fatalf("no watch %s in %+v", key, ws)
	}
	return ws[i]
}

func TestAWatchTurnedOnForASystemLooksAndSaysWhen(t *testing.T) {
	now := time.Date(2026, 12, 14, 7, 0, 0, 0, time.Local)
	w, set := systemWorld(t, now)
	ws := set("not_shipped", true)
	if x := watchOf(t, ws, "not_shipped"); !x.On || !x.Last.IsZero() || x.Routine != "watch-c1" {
		t.Fatalf("turned on: %+v", x)
	}
	if x := watchOf(t, ws, "paid"); x.On {
		t.Fatalf("another one is on too: %+v", x)
	}
	w.tick()
	ws, err := w.e.SystemWatches(t.Context(), "c1")
	if err != nil || !watchOf(t, ws, "not_shipped").Last.Equal(now) || len(w.notes) != 1 {
		t.Fatalf("looked: %+v %v, told %d", ws, err, len(w.notes))
	}
	// A second one joins the same routine, which goes with the last.
	set("paid", true)
	if it, err := w.e.Get("watch-c1"); err != nil || len(it.When.Found.Watches) != 2 {
		t.Fatalf("routine: %+v %v", it, err)
	}
	set("paid", false)
	set("not_shipped", false)
	if items, _ := w.e.List(); len(items) != 0 {
		t.Fatalf("left: %+v", items)
	}
}

func TestTheRoutineOfASystemKeepsWhatThePersonChanged(t *testing.T) {
	w, set := systemWorld(t, time.Now())
	set("not_shipped", true)
	it, err := w.e.Get("watch-c1")
	if err != nil {
		t.Fatal(err)
	}
	r := it.Routine
	r.Name, r.When.Found.Every, r.Do = "Shop", "2h", []contract.Do{{Tell: &contract.DoTell{Here: true, Email: true}}}
	if _, err := w.e.Save(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	for _, on := range []bool{true, false} {
		set("paid", on)
		it, err := w.e.Get("watch-c1")
		if err != nil || it.Name != "Shop" || it.When.Found.Every != "2h" || !it.Do[0].Tell.Email || slices.Contains(it.When.Found.Watches, "c1:paid") != on {
			t.Fatalf("paid %v: %+v %v", on, it, err)
		}
	}
	// The routine goes with its system.
	if err := ForgetSystem(w.e.cfg.State, "c1"); err != nil {
		t.Fatal(err)
	}
	if items, _ := w.e.List(); len(items) != 0 {
		t.Fatalf("left: %+v", items)
	}
}

func TestAJobInARoutineNamesItsSystems(t *testing.T) {
	r := contract.Routine{ID: "unlock", Name: "Unlock", When: contract.When{Schedule: &contract.Schedule{Every: "day", At: "08:00"}},
		Do: []contract.Do{{Task: &contract.DoTask{ID: "job:unlock"}}}}
	if err := Check(r); err == nil {
		t.Fatal("a job without systems is accepted")
	}
	r.Do[0].Task.Systems = []string{"staff"}
	if err := Check(r); err != nil {
		t.Fatal(err)
	}
}

func TestAWatchTurnedOffForASystemIsLeftOutOfEveryRoutine(t *testing.T) {
	now := time.Date(2026, 12, 14, 7, 0, 0, 0, time.Local)
	w, set := systemWorld(t, now)
	tell := []contract.Do{{Tell: &contract.DoTell{Here: true}}}
	for _, when := range []contract.When{
		{Found: &contract.WhenFound{Watches: []string{"orders_not_shipped"}}},
		{Change: &contract.WhenChange{Watch: "paid_order"}},
	} {
		if _, err := w.e.Save(t.Context(), contract.Routine{Name: "R" + strings.Join(watchRefs(contract.Routine{When: when}), ""), When: when, Do: tell}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.e.Save(t.Context(), contract.Routine{Name: "Morning", When: contract.When{Schedule: &contract.Schedule{Every: "day", At: "08:00"}},
		Do: append([]contract.Do{{Check: &contract.DoCheck{Watches: []string{"c1:not_shipped", "paid_order"}}}}, tell...)}); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"not_shipped", "paid"} {
		ws, _ := w.e.SystemWatches(t.Context(), "c1")
		if !watchOf(t, ws, key).On {
			t.Fatalf("%s is not on", key)
		}
		if x := watchOf(t, set(key, false), key); x.On {
			t.Fatalf("%s is still on: %+v", key, x)
		}
	}
	w.set(now.Add(2 * time.Hour))
	w.tick()
	w.mu.Lock()
	calls, notes := slices.Clone(w.calls), len(w.notes)
	w.mu.Unlock()
	if notes != 0 || slices.ContainsFunc(calls, func(c string) bool { return strings.HasPrefix(c, "orders ") }) {
		t.Fatalf("it still looks: %v, told %d", calls, notes)
	}
	// Turned on again, the routines that name it run it, and no other is made.
	if x := watchOf(t, set("not_shipped", true), "not_shipped"); !x.On || x.Routine == "watch-c1" {
		t.Fatalf("on again: %+v", x)
	}
}

func TestNewAdminsAreWatchedForOneSystem(t *testing.T) {
	w, set := systemWorld(t, time.Now())
	ev := index.Event{Conn: "c1", Kind: index.AdminGiven, Item: index.EventItem{Kind: index.KindPerson, ID: "7"}}
	hits := func(ref string) int {
		n := 0
		for _, x := range w.e.resolve(t.Context(), []string{ref}) {
			if x.matches(ev, map[string]any{}, "") {
				n++
			}
		}
		return n
	}
	if x := watchOf(t, set(NewAdmins, true), NewAdmins); !x.On || hits("c1:new_admins") != 1 {
		t.Fatalf("on: %+v, %d hits", x, hits("c1:new_admins"))
	}
	set(NewAdmins, false)
	if _, err := w.e.Save(t.Context(), contract.Routine{Name: "Admins", When: contract.When{Found: &contract.WhenFound{Watches: []string{"new_admin"}}},
		Do: []contract.Do{{Tell: &contract.DoTell{Here: true}}}}); err != nil {
		t.Fatal(err)
	}
	if hits("new_admin") != 1 {
		t.Fatal("a routine for every system does not look here")
	}
	if x := watchOf(t, set(NewAdmins, false), NewAdmins); x.On || hits("new_admin") != 0 {
		t.Fatalf("off: %+v, %d hits", x, hits("new_admin"))
	}
}
