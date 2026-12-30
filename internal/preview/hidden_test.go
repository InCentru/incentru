// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package preview

import (
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/approval"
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
	if r := got.Rows[1]; r.Field != "Sales" || r.Before != "[name 1]" || r.After != "lap[value 2]" {
		t.Errorf("row without forms %+v", r)
	}
	if got := Hidden(approval.Preview{Summary: "Remove Sam Reed"}, hide); got.Summary != "Remove [name 1]" {
		t.Errorf("summary without a form %q", got.Summary)
	}
}
