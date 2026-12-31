// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/access"
	"github.com/InCentru/incentru/internal/index"
)

func TestTheQuarterlyRoutineMakesAnAccessReview(t *testing.T) {
	w, list := leaversWorld(t)
	if len(w.e.TopicSystems(t.Context())["accounts"]) > 0 {
		t.Fatal("there are accounts before any list")
	}
	list("dir", true, index.Account{ID: "1", Name: "Ada Example", Email: "ada@example.org"}, index.Account{ID: "2", Name: "Mei Chen", Email: "mei@example.org", Off: true})
	list("web", true, index.Account{ID: "10", Name: "Ada Example", Email: "ada@example.org", Admin: true})
	r := *contract.ReadyRoutineByKey("access_review")
	r.Routine.ID = "access-review"
	if err := Check(r.Routine); err != nil {
		t.Fatal(err)
	}
	run := &Run{ID: "0123456789abcdef", Routine: "access-review", Name: "Access review", Trigger: TriggerByHand, Started: w.clock()}
	w.e.execute(context.Background(), r.Routine, run, nil, nil)
	if run.State != StateDone || len(run.Found) != 1 || run.Found[0].Count != 2 || w.e.Says(t.Context(), "en", run.Found[0]) != "Access review: 2 accounts to go through" {
		t.Fatalf("run: %+v", run)
	}
	if raw, _ := json.Marshal(run); strings.Contains(string(raw), "example.org") {
		t.Errorf("the run holds an address: %s", raw)
	}
	reviews := &access.Reviews{State: w.dir, Env: w.e.cfg.Env}
	rv, err := reviews.Load(run.Found[0].Review)
	if err != nil || !rv.Routine || rv.People != 1 || rv.Accounts != 2 {
		t.Fatalf("review: %+v, %v", rv, err)
	}

	only := &Run{}
	if _, ok := w.e.review(t.Context(), only, contract.DoReview{Filter: "admins", Systems: []string{"Website"}}); !ok || only.State != "" {
		t.Errorf("administrators of the website: %+v", only)
	}
	if fs, ok := w.e.review(t.Context(), only, contract.DoReview{Filter: "unused"}); !ok || len(fs) != 0 {
		t.Errorf("nobody to review: %+v", fs)
	}
	bad := r.Routine
	bad.Do = []contract.Do{{Review: &contract.DoReview{Filter: "nobody"}}}
	if err := Check(bad); err == nil {
		t.Error("a review with an unknown filter was accepted")
	}
}
