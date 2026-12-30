// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"testing"

	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/tasks"
)

func TestFinishedText(t *testing.T) {
	for _, c := range []struct {
		run  tasks.Run
		want string
	}{
		{tasks.Run{State: tasks.RunDone}, "Done."},
		{tasks.Run{State: tasks.RunWaiting}, "A step will run later. Open incentru to see when."},
		{tasks.Run{State: tasks.RunWaiting, Lost: true}, "A step did not work. Open incentru to see what happened."},
		{tasks.Run{State: tasks.RunFailed}, "A step did not work. Open incentru to see what happened."},
	} {
		if got := finishedText(context.Background(), &c.run); got != c.want {
			t.Errorf("run %s (lost %v): %q, want %q", c.run.State, c.run.Lost, got, c.want)
		}
	}
}

func TestTaskViewDescribesAutomaticUndoAndKeepsIntegrationNotes(t *testing.T) {
	ctx := i18n.WithLang(context.Background(), "ro")
	generated := i18n.F(`Run "%s" to undo it.`, i18n.V("Unsuspend a user"))
	note := i18n.M("Undoing sends another email.")
	for _, tc := range []struct {
		undo string
		msg  i18n.Msg
		want string
	}{
		{"yes", generated, "se poate anula"},
		{"yes", note, note.English()},
		{"", generated, generated.In("ro", nil)},
	} {
		p := &tasks.Plan{Systems: []*tasks.System{{Steps: []*tasks.Step{{
			Undo: tc.undo, Items: []*tasks.Item{{Preview: &approval.Preview{UndoMsg: &tc.msg}}},
		}}}}}
		o := &nodeOps{directory: t.TempDir(), getenv: func(string) string { return "" }}
		got := o.systemViews(ctx, p)[0].Steps[0].Items[0].Preview.UndoHow
		if got != tc.want {
			t.Errorf("undo %q, note %q: got %q, want %q", tc.undo, tc.msg.Key, got, tc.want)
		}
	}
}
