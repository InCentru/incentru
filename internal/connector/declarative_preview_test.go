// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func previewDeclarative(t *testing.T) *Declarative {
	t.Helper()
	raw, err := os.ReadFile("testdata/preview/connector.json")
	if err != nil {
		t.Fatal(err)
	}
	d, err := NewDeclarative(raw)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestPreviewPlanOfAChangeWithARead(t *testing.T) {
	d := previewDeclarative(t)
	plan := d.PreviewPlan("suspend_user", map[string]any{"id": "u1"})
	if plan == nil || plan.Read != "get_user" || !reflect.DeepEqual(plan.ReadInput, map[string]any{"id": "u1"}) {
		t.Fatalf("plan: %+v", plan)
	}
	if plan.Undo != UndoYes || plan.UndoHow != `Run "Allow a person to sign in again" to undo it.` {
		t.Fatalf("undo: %q %q", plan.Undo, plan.UndoHow)
	}
	target, rows, err := plan.Build(map[string]any{"name": "Ada Example", "suspended": false})
	if err != nil || target != "Ada Example" ||
		!reflect.DeepEqual(rows, []PreviewRow{{Field: "Account", Before: "active", After: "suspended", HasBefore: true}}) {
		t.Fatalf("build: %q %+v %v", target, rows, err)
	}
	if _, _, err := plan.Build(nil); err == nil {
		t.Fatal("a preview without what it reads should fail to build here")
	}
}

func TestPreviewPlanOfAChangeThatCannotBeUndone(t *testing.T) {
	d := previewDeclarative(t)
	plan := d.PreviewPlan("delete_user", map[string]any{"id": "u1"})
	if plan == nil || plan.Undo != UndoNo || plan.UndoHow != "The account is removed for good." || plan.Read != "" || plan.Build != nil {
		t.Fatalf("plan: %+v", plan)
	}
	if d.PreviewPlan("unsuspend_user", nil) != nil || d.PreviewPlan("get_user", nil) != nil || d.PreviewPlan("nope", nil) != nil {
		t.Fatal("an action without the keys has no plan")
	}
}

func TestPreviewTextOfValues(t *testing.T) {
	for in, want := range map[string]string{"": "", "x": "x"} {
		if got := previewText(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	if got := previewText([]any{"a", 2.0, nil, true}); got != "a, 2, , true" || previewText(nil) != "" {
		t.Fatalf("list: %q", got)
	}
}

func TestPreviewKeysNeedLanguage3AndAReadOnlyRead(t *testing.T) {
	raw, err := os.ReadFile("testdata/preview/connector.json")
	if err != nil {
		t.Fatal(err)
	}
	two := strings.Replace(string(raw), `"language": 3`, `"language": 2`, 1)
	two = strings.Replace(two, `"undo": false,`, ``, 1)
	two = strings.Replace(two, `"undo_note": "The account is removed for good."`, `"title": "Delete"`, 1)
	two = strings.Replace(two, `"undo": "unsuspend_user"`, `"title": "Suspend"`, 1)
	if _, err := NewDeclarative([]byte(two)); err == nil || !strings.Contains(err.Error(), `preview needs "language": 3`) {
		t.Fatalf("language 2: %v", err)
	}
	bad := strings.Replace(string(raw), `"read": "get_user"`, `"read": "unsuspend_user"`, 1)
	if _, err := NewDeclarative([]byte(bad)); err == nil || !strings.Contains(err.Error(), "not read_only") {
		t.Fatalf("read: %v", err)
	}
}
