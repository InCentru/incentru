// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"slices"
	"strings"
	"testing"
)

func TestReadyRoutinesNameWhatExists(t *testing.T) {
	ready := ReadyRoutines()
	if len(ready) != 10 {
		t.Fatalf("%d ready-made routines", len(ready))
	}
	for _, r := range ready {
		if r.Key == "" || r.Name == "" || r.Description == "" || r.Routine.Name == "" || len(r.Routine.Do) == 0 {
			t.Errorf("%s: incomplete", r.Key)
		}
		for _, n := range r.Needs {
			if n != "accounts" && n != "systems" && !slices.Contains(WatchTopics, n) && Recipe(n) == nil {
				t.Errorf("%s: needs %q, neither a topic nor a recipe", r.Key, n)
			}
		}
		for _, d := range r.Routine.Do {
			if d.Task != nil && strings.HasPrefix(d.Task.ID, "recipe:") && Recipe(strings.TrimPrefix(d.Task.ID, "recipe:")) == nil {
				t.Errorf("%s: no recipe %q", r.Key, d.Task.ID)
			}
			if d.Check != nil {
				for _, w := range d.Check.Watches {
					if !slices.Contains(WatchTopics, w) {
						t.Errorf("%s: checks %q, not a topic", r.Key, w)
					}
				}
			}
		}
	}
	if ReadyRoutineByKey("morning_check").Routine.When.Schedule.At != "08:00" {
		t.Fatal("morning check")
	}
}
