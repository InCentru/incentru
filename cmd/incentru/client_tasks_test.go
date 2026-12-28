// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"testing"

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
