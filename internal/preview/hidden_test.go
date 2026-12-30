// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package preview

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
)

func TestHiddenTouchesValuesAndNotTheWordsAroundThem(t *testing.T) {
	hide := strings.NewReplacer("Sam Reed", "[name 1]", "Sales", "[value 1]", "top", "[value 2]").Replace
	summary := i18n.F("%s laptop %s (%s)", i18n.M("Take back the top"), i18n.V("Sam Reed"), i18n.V("Sales"))
	field, after := i18n.F("Member of %s", i18n.V("Sales")), i18n.M("Sam Reed asked")
	p := approval.Preview{Summary: summary.English(), SummaryMsg: &summary, Target: "Sam Reed", UndoHow: "Put it on top again.",
		Rows: []approval.PreviewRow{{Field: field.English(), FieldMsg: &field, After: after.English(), AfterMsg: &after},
			{Field: "Sales", Before: "Sam Reed", After: "laptop"}}}
	was := summary.English()
	got := Hidden(p, hide)
	if p.SummaryMsg.English() != was || p.Rows[0].Field != "Member of Sales" || p.Rows[0].FieldMsg.English() != "Member of Sales" {
		t.Fatalf("the preview given was changed: %+v", p)
	}
	if strings.Contains(got.Summary, "Sam Reed") || !strings.HasPrefix(got.Summary, "Take back the top laptop [name 1]") {
		t.Errorf("summary %q", got.Summary)
	}
	if got.Target != "[name 1]" || got.UndoHow != p.UndoHow {
		t.Errorf("target %q, undo %q", got.Target, got.UndoHow)
	}
	if r := got.Rows[0]; r.Field != "Member of [value 1]" || r.FieldMsg.English() != r.Field || r.After != "[name 1] asked" {
		t.Errorf("row %+v", r)
	}
	// Without a form that keeps the values apart, the whole text is searched.
	if r := got.Rows[1]; r.Field != "[value 1]" || r.Before != "[name 1]" || r.After != "lap[value 2]" {
		t.Errorf("row without forms %+v", r)
	}
	if got := Hidden(approval.Preview{Summary: "Remove Sam Reed"}, hide); got.Summary != "Remove [name 1]" {
		t.Errorf("summary without a form %q", got.Summary)
	}
}

// A module can name a row after a value it read, such as a person.
func TestARowNamedAfterAValueIsHidden(t *testing.T) {
	hide := strings.NewReplacer("Sam Reed", "[name 1]").Replace
	name, long := i18n.M("Sam Reed"), i18n.M("Sam Reed "+strings.Repeat("x", 5000))
	plan := For(Change{Title: "Turn off"})
	plan.PreviewPlan = &connector.PreviewPlan{Build: func(map[string]any) (string, []connector.PreviewRow, error) {
		return "", []connector.PreviewRow{connector.Row(name, i18n.M("off")), connector.Row(long, i18n.M("off"))}, nil
	}}
	direct := plan.Make(nil, false, time.Now(), hide)
	later := Hidden(*plan.Make(nil, false, time.Now(), nil), hide)
	for _, p := range []approval.Preview{*direct, later} {
		b, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "Sam Reed") || len(p.Rows) != 2 || p.Rows[0].Field != "[name 1]" {
			t.Errorf("kept: %.300s", b)
		}
	}
}
