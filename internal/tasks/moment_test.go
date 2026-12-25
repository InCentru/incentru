// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/secrets"
)

func bucharest(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Bucharest")
	if err != nil {
		t.Skip(err)
	}
	return loc
}

func TestADayAndTimeGetsTheOffsetOfItsDay(t *testing.T) {
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, bucharest(t))
	form := []contract.TaskInput{{Key: "at", Label: "When", Type: "datetime"}}
	for given, want := range map[string]string{
		"2026-12-20T09:00":          "2026-12-20T09:00:00+02:00",
		"2027-07-01T09:00":          "2027-07-01T09:00:00+03:00",
		"2027-07-01T09:00:30":       "2027-07-01T09:00:30+03:00",
		"2027-07-01 09:00":          "2027-07-01T09:00:00+03:00",
		"2027-07-01":                "2027-07-01T00:00:00+03:00",
		"2026-12-20T09:00:00-05:00": "2026-12-20T09:00:00-05:00",
		"2026-12-20T09:00Z":         "2026-12-20T09:00Z",
		"":                          "",
	} {
		in, _, err := check(form, map[string]any{"at": given}, now)
		if err != nil || in["at"] != want {
			t.Errorf("%q reaches the steps as %q (%v), want %q", given, in["at"], err, want)
		}
	}
	if _, _, err := check(form, map[string]any{"at": 5.0}, now); err == nil {
		t.Error("a number passes as a day and time")
	}
}

// A run planned for later, with a step that waits: the time it was given and now stay as they
// were when it was planned, also once summer time has begun and incentru has started again.
func TestALaterRunKeepsItsTimes(t *testing.T) {
	m, err := contract.Parse([]byte(`{"contract":1,"key":"chat","name":"Example Chat","kind":"builtin","version":"1","language":14,
"actions":{"send":{},"remind":{}},
"tasks":[{"key":"announce","title":"Announce","inputs":[{"key":"at","label":"When","type":"datetime","required":true}],"steps":[
  {"key":"send","title":"Send it","action":"send","input":{"at":"input.at","typed":"input.at.substring(0, 16)","made":"now"}},
  {"key":"remind","title":"Remind","action":"remind","when":"steps.send.ok","wait_days":2,"input":{"at":"input.at","made":"now"}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	store := NewStore(t.TempDir(), env)
	conn := Conn{Connection: local.Connection{ID: "c1", Name: "chat", Connector: "chat"}, C: fakeConn{m}}
	start := func() (*Engine, *fake) {
		e, f := newEngine(t, store)
		e.cfg.Conns = func() ([]Conn, error) { return []Conn{conn}, nil }
		return e, f
	}
	ctx := context.Background()
	e, f := start()
	f.now = time.Date(2026, 3, 27, 9, 0, 0, 0, bucharest(t))
	p, err := e.Plan(ctx, "task:chat:announce", Request{Inputs: map[string]any{"at": "2026-04-02T09:00"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	at := f.now.AddDate(0, 0, 3)
	r, err := e.Start(ctx, p.ID, By{}, at)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, days := range []int{0, 2} {
		e, f = start()
		f.now = at.AddDate(0, 0, days).Add(time.Hour)
		if err := e.Due(ctx); err != nil {
			t.Fatal(err)
		}
		r = wait(t, e, r.ID)
		got = append(got, f.changes()...)
	}
	want := []string{
		`send {"at":"2026-04-02T09:00:00+03:00","made":"2026-03-27T09:00:00+02:00","typed":"2026-04-02T09:00"}`,
		`remind {"at":"2026-04-02T09:00:00+03:00","made":"2026-03-27T09:00:00+02:00"}`,
	}
	if r.State != RunDone || !slices.Equal(got, want) {
		t.Fatalf("%s: %v", r.State, got)
	}
}
