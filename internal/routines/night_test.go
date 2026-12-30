// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/tasks"
)

func nightWorld(t *testing.T, at time.Time) (*world, string) {
	t.Helper()
	w := newWorld(t, at.Add(-time.Hour))
	own := tasks.NewOwnStore(w.dir, nil)
	task, err := contract.ParseOwnTask([]byte(`{"name":"Ship","systems":{"shop":{"integration":"shop"}},"steps":[{"key":"find","system":"shop","action":"orders"},{"key":"ship","system":"shop","action":"ship"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if task, err = own.Save(task); err != nil {
		t.Fatal(err)
	}
	conns, _ := w.tasks.Conns(t.Context())
	w.tasks = tasks.New(tasks.Config{Conns: func() ([]tasks.Conn, error) { return conns, nil }, Run: w.run, Now: w.clock, Store: tasks.NewStore(w.dir, w.e.cfg.Env), Own: own})
	w.e.cfg.Tasks = w.tasks
	id := tasks.PrefixOwn + task.ID
	if err := w.e.SetBesideNight(t.Context(), id, &Night{At: at.Format("15:04"), Minutes: 10}); err != nil {
		t.Fatal(err)
	}
	return w, id
}

func TestNightReadsAcrossMidnightAndRestart(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 2, 0, 0, time.Local)
	w, id := nightWorld(t, at)
	ctx := t.Context()
	list := func() *tasks.BesideList {
		l, err := w.tasks.Besides(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	w.set(at.Add(-6 * time.Minute))
	w.e.nights(ctx)
	if len(list().Kept) != 0 {
		t.Fatal("too soon")
	}
	w.set(at.Add(-5 * time.Minute))
	w.e.nights(ctx)
	wait := func(state string) {
		l := list()
		if len(l.Kept) != 1 {
			t.Fatalf("%+v", l)
		}
		b, _, err := w.tasks.WaitBeside(ctx, l.Kept[0].ID)
		if err != nil || b.State != state || !b.ScriptAt.Equal(at) {
			t.Fatalf("%+v %v", b, err)
		}
	}
	wait(tasks.BesideWaiting)
	w.e = New(w.e.cfg)
	w.set(at.Add(11 * time.Minute))
	w.e.nights(ctx)
	wait(tasks.BesideWaiting)
	w.set(at.Add(12 * time.Minute))
	w.e.nights(ctx)
	wait(tasks.BesideDone)
	w.e.nights(ctx)
	if l := list(); len(l.Past) != 1 || len(w.changes()) != 0 {
		t.Fatalf("%+v %v", l, w.changes())
	}
	w.set(at.AddDate(0, 0, 1))
	w.e.nights(ctx)
	w.e.nights(ctx)
	if l := list(); len(l.Past) != 2 || l.Past[0].Missed == nil || l.Past[0].Verdict != tasks.BesideUnsure {
		t.Fatalf("%+v", l.Past)
	}
	w.set(at.AddDate(0, 0, 3).Add(-4 * time.Minute))
	w.e.nights(ctx)
	l := list()
	if len(l.Past) != 3 || l.Past[0].Missed == nil || len(l.Kept) != 2 {
		t.Fatalf("%+v", l)
	}
	if _, _, err := w.tasks.WaitBeside(ctx, l.Kept[0].ID); err != nil {
		t.Fatal(err)
	}
	w.set(at.AddDate(0, 0, 3).Add(time.Hour))
	w.e.nights(ctx)
	if l := list(); len(l.Past) != 4 || l.Past[0].Missed == nil || len(l.Kept) != 1 {
		t.Fatalf("%+v", l)
	}
	if err := w.e.SetBesideNight(ctx, id, nil); err != nil {
		t.Fatal(err)
	}
	w.set(at.AddDate(0, 0, 4))
	w.e.nights(ctx)
	if len(list().Past) != 4 {
		t.Fatal("ran after being turned off")
	}
}

func TestNightDoesNotReplaceADeletedBeforeOrFinishAfterBeingTurnedOff(t *testing.T) {
	at := time.Date(2026, 1, 1, 2, 0, 0, 0, time.Local)
	w, id := nightWorld(t, at)
	ctx := t.Context()
	for i := range 2 {
		w.set(at.Add(-beforeLead))
		w.e.nights(ctx)
		l, err := w.tasks.Besides(ctx, id)
		if err != nil || len(l.Kept) != 1 {
			t.Fatalf("%+v %v", l, err)
		}
		b, _, err := w.tasks.WaitBeside(ctx, l.Kept[0].ID)
		if err != nil || b.State != tasks.BesideWaiting {
			t.Fatalf("%+v %v", b, err)
		}
		if i == 0 {
			err = w.tasks.DropBeside(ctx, b.ID)
		} else {
			err = w.e.SetBesideNight(ctx, id, nil)
		}
		if err != nil {
			t.Fatal(err)
		}
		w.set(at.Add(12 * time.Minute))
		w.e.nights(ctx)
		l, err = w.tasks.Besides(ctx, id)
		if err != nil || len(l.Kept) != 0 || len(l.Past) != 1 || l.Past[0].Missed == nil {
			t.Fatalf("%+v %v", l, err)
		}
		at = at.AddDate(0, 0, 1)
	}
}

func TestNightWaitsForLoopAndEndsWithItsTask(t *testing.T) {
	at := time.Date(2026, 1, 1, 2, 0, 0, 0, time.Local)
	w, id := nightWorld(t, at)
	ctx := t.Context()
	w.set(at.Add(-beforeLead))
	w.tick() // a command that may end before a read does
	if l, err := w.tasks.Besides(ctx, id); err != nil || len(l.Kept) != 0 {
		t.Fatalf("%+v %v", l, err)
	}
	if err := w.tasks.DeleteOwn(ctx, id[len(tasks.PrefixOwn):]); err != nil {
		t.Fatal(err)
	}
	w.e.nights(ctx)
	if st, err := w.e.st.state(); err != nil || len(st.Nights) != 0 {
		t.Fatalf("%+v %v", st.Nights, err)
	}
}
