// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/checkup"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/tasks"
)

const checkedModule = `{"contract":1,"key":"shop","name":"Example Shop","kind":"builtin","version":"1","language":7,"capabilities":["test"],
"actions":{"orders":{"read_only":true}},
"watches":[
  {"key":"not_shipped","title":"Paid orders not shipped","topic":"orders_not_shipped","says":"{count} not shipped",
   "read":{"action":"orders","items":"out.orders.filter(o, o.age_days >= 2)"}},
  {"key":"low","title":"Low stock","topic":"low_stock","says":"{count} low",
   "read":{"action":"orders","items":"out.orders.filter(o, o.age_days >= 200)"}},
  {"key":"old","title":"Old orders","says":"{count} old","read":{"action":"orders","items":"out.nothing.here"}}]}`

func byKey(p *checkup.Page, key string) *checkup.Finding {
	for i := range p.Findings {
		if p.Findings[i].Key == key {
			return &p.Findings[i]
		}
	}
	return nil
}

func TestCheckUpOfASystem(t *testing.T) {
	w := newWorldWith(t, time.Date(2026, 12, 21, 8, 30, 0, 0, time.UTC), checkedModule)
	yes, no := true, false
	test := TestResult{Checks: []TestCheck{{Key: "read", OK: &yes, Title: i18n.V("Can read orders")},
		{Key: "stock", OK: &no, Title: i18n.V("Can't read stock"), Fix: "Give it the stock right"}, {Key: "unsure", Title: i18n.V("Unsure")}}}
	w.e.cfg.Test = func(context.Context, string) (TestResult, error) { return test, nil }
	p, err := w.e.CheckUp(context.Background(), "c1", tasks.By{})
	if err != nil {
		t.Fatal(err)
	}
	if f := byKey(p, "orders_not_shipped"); f == nil || f.Group != checkup.WorthDoing || f.Count != 2 || f.Items[0].Title != "Order 1041 for Mei Chen" {
		t.Errorf("not shipped = %+v", f)
	}
	if f := byKey(p, "low_stock"); f == nil || f.Group != checkup.Fine {
		t.Errorf("low stock = %+v", f)
	}
	if len(p.Skipped) != 1 || p.Skipped[0].Key != "Old orders" || byKey(p, "watch:old") != nil {
		t.Errorf("skipped = %+v", p.Skipped)
	}
	if f := byKey(p, "test:stock"); f == nil || f.Group != checkup.WorthDoing || f.Fix == "" || byKey(p, "test:unsure") != nil {
		t.Errorf("test = %+v", f)
	}
	test = TestResult{Problem: "the password is wrong"}
	p, err = w.e.CheckUp(context.Background(), "c1", tasks.By{})
	if err != nil || len(p.Findings) != 1 || p.Findings[0].Key != "system_down" {
		t.Errorf("a system that can't be used: %+v, %v", p, err)
	}
}

func TestCheckUpOfPeople(t *testing.T) {
	w, list := leaversWorld(t)
	yes, no := true, false
	list("dir", true, index.Account{ID: "1", Name: "Ada Example", Email: "ada@example.org"}, index.Account{ID: "2", Name: "Mei Chen", Email: "mei@example.org", Off: true})
	list("web", true, index.Account{ID: "10", Name: "Ada Example", Email: "ada@example.org", TwoStep: &yes},
		index.Account{ID: "11", Name: "Mei Chen", Email: "mei@example.org", Login: "mei", TwoStep: &no})
	p, err := w.e.CheckUp(context.Background(), "web", tasks.By{})
	if err != nil {
		t.Fatal(err)
	}
	if f := byKey(p, "no_two_step"); f == nil || f.Count != 1 || f.Items[0].Title != "Mei Chen (mei)" || f.Group != checkup.WorthDoing {
		t.Errorf("no second step = %+v", f)
	}
	if f := byKey(p, "left_with_access"); f == nil || f.Group != checkup.FixNow || f.Count != 1 {
		t.Errorf("left = %+v", f)
	}
	if byKey(p, "unused_accounts") != nil || len(p.Skipped) != 1 || p.Skipped[0].Why != checkup.WhyNotSaid {
		t.Errorf("the last sign-in nobody told of: %+v", p.Skipped)
	}

	// The routine tells of the first check-up's things to fix now, then only of what changed.
	r := *contract.ReadyRoutineByKey("check_up")
	r.Routine.ID = "check-up"
	if err := Check(r.Routine); err != nil {
		t.Fatal(err)
	}
	run := func() *Run {
		w.set(w.clock().Add(time.Hour))
		x := &Run{ID: "0123456789abcdef", Routine: "check-up", Name: "Check-up", Trigger: TriggerByHand, Started: w.clock()}
		w.e.execute(context.Background(), r.Routine, x, nil, nil)
		return x
	}
	first := run()
	if first.State != StateDone || len(first.Found) != 1 || !strings.HasSuffix(w.e.Says(t.Context(), "en", first.Found[0]), ": 1 thing to fix now, 1 worth doing") {
		t.Fatalf("first run = %+v", first)
	}
	if raw, _ := json.Marshal(first); strings.Contains(string(raw), "Mei") {
		t.Errorf("the run holds a name: %s", raw)
	}
	if again := run(); again.State != StateNothing || len(again.Found) != 0 {
		t.Errorf("nothing changed, and the run says %+v", again)
	}
	list("web", true, index.Account{ID: "10", Name: "Ada Example", Email: "ada@example.org", TwoStep: &no},
		index.Account{ID: "11", Name: "Mei Chen", Email: "mei@example.org", Login: "mei", TwoStep: &yes, Off: true})
	third := run()
	if len(third.Found) != 1 || !strings.HasSuffix(w.e.Says(t.Context(), "en", third.Found[0]), ": 2 fixed, 1 new") {
		t.Fatalf("third run = %+v", third)
	}
	if p, err := w.e.CheckUps().Load(third.Found[0].CheckUp); err != nil || !p.Routine || len(p.Change.Fixed) != 2 {
		t.Errorf("kept = %+v, %v", p, err)
	}
}
