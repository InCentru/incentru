// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/connector"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// scheduled is a system whose lists are read by the refresher's own ticks, on a clock the test
// moves.
type scheduled struct {
	t     *testing.T
	s     *Store
	r     *Refresher
	now   time.Time
	conn  Conn
	every time.Duration // the setting for all systems
	rows  map[string][]string
	more  map[string]bool // the lists the system gives only a part of
	fail  map[string]agentv2.ErrorCode
	reads map[string]int
	since map[string][]bool // of each read, whether it asked only for what changed
}

func newScheduled(t *testing.T, kinds ...contract.IndexKind) *scheduled {
	x := &scheduled{t: t, s: testStore(t), now: time.Now().UTC().Add(-30 * 24 * time.Hour),
		conn: Conn{ID: "c1", Name: "Base", Connector: "base", Config: map[string]any{}, Spec: &contract.Index{Kinds: kinds}},
		rows: map[string][]string{}, more: map[string]bool{}, fail: map[string]agentv2.ErrorCode{}, reads: map[string]int{}, since: map[string][]bool{}}
	x.restart()
	return x
}

// restart replaces the refresher, as a restart of incentru does.
func (x *scheduled) restart() {
	x.r = &Refresher{Store: x.s, Activity: x.t.TempDir(), Now: func() time.Time { return x.now },
		Every: func() time.Duration { return x.every },
		Conns: func() ([]Conn, error) { return []Conn{x.conn}, nil },
		Read: func(_ context.Context, _ Conn, action string, in map[string]any) (map[string]any, error) {
			x.reads[action]++
			if code, ok := x.fail[action]; ok {
				return nil, &connector.Error{Code: code, Message: action + " failed"}
			}
			_, changes := in["since"]
			x.since[action] = append(x.since[action], changes)
			var rows []any
			if !changes {
				for _, id := range x.rows[action] {
					rows = append(rows, id)
				}
			}
			return map[string]any{"rows": rows, "more": x.more[action]}, nil
		}}
}

// run ticks every step for d.
func (x *scheduled) run(d, step time.Duration) {
	x.t.Helper()
	for end := x.now.Add(d); x.now.Before(end); {
		x.now = x.now.Add(step)
		x.tick()
	}
}

func (x *scheduled) tick() { _ = x.r.refresh(context.Background(), "", true) }

func (x *scheduled) want(what string, reads map[string]int) {
	x.t.Helper()
	for action, n := range reads {
		if x.reads[action] != n {
			x.t.Errorf("%s: %s was read %d times, want %d", what, action, x.reads[action], n)
		}
	}
}

func (x *scheduled) status() Status { return x.s.Statuses()["c1"] }

func (x *scheduled) things() string {
	x.t.Helper()
	snap, err := x.s.Load("c1")
	if err != nil || snap == nil {
		x.t.Fatalf("no snapshot: %v", err)
	}
	var out []string
	for _, r := range snap.Records {
		out = append(out, r.Kind+" "+r.ID)
	}
	return strings.Join(out, ", ")
}

func (x *scheduled) events() string {
	var out []string
	for _, e := range x.s.Events(time.Time{}) {
		out = append(out, e.Item.Kind+" "+e.Item.ID+" "+e.Kind)
	}
	return strings.Join(out, ", ")
}

func list(kind, every string) contract.IndexKind {
	return contract.IndexKind{Kind: kind, Label: kind, Action: kind, Rows: "out.rows", Every: every, Fields: map[string]string{"id": "row"}}
}

const quarterHour = 15 * time.Minute

func TestAListIsReadAsOftenAsItSays(t *testing.T) {
	x := newScheduled(t, list("other", "24h"), list("order", ""))
	x.rows["other"], x.rows["order"] = []string{"t1", "t2"}, []string{"o1"}
	x.tick()
	x.run(12*time.Hour, quarterHour)
	x.restart()
	x.run(11*time.Hour+45*time.Minute, quarterHour)
	x.want("within a day", map[string]int{"other": 1, "order": 96})
	if got := x.things(); got != "other t1, other t2, order o1" {
		t.Errorf("kept: %s", got)
	}
	if got := x.events(); got != "" {
		t.Errorf("noticed: %s", got)
	}
	x.rows["other"] = []string{"t1"}
	x.run(time.Hour, quarterHour)
	x.want("after a day", map[string]int{"other": 2, "order": 100})
	if got := x.events(); got != "other t2 removed" {
		t.Errorf("noticed after a day: %s", got)
	}
	if st := x.status(); st.State != StateIdle || !st.Last.Equal(x.now) || !st.Lists[0].Read.Equal(x.now.Add(-45*time.Minute)) {
		t.Errorf("status: %+v", st)
	}
}

func TestNothingIsReadOrSavedWhileNoListIsDue(t *testing.T) {
	x := newScheduled(t, list("other", "24h"))
	x.tick()
	stamp := x.s.Stamps()["c1"]
	x.run(23*time.Hour, time.Minute*10)
	x.want("within a day", map[string]int{"other": 1})
	if !x.s.Stamps()["c1"].Equal(stamp) {
		t.Error("the snapshot was saved again")
	}
	if err := x.s.Remove("c1"); err != nil {
		t.Fatal(err)
	}
	x.tick()
	x.want("without a snapshot", map[string]int{"other": 2})
}

func TestAListIsReadAtOnceWhenAskedOrChanged(t *testing.T) {
	x := newScheduled(t, list("other", "24h"))
	x.tick()
	x.now = x.now.Add(time.Hour)
	if err := x.r.Refresh(context.Background(), "Base"); err != nil {
		t.Fatal(err)
	}
	x.want("asked", map[string]int{"other": 2})
	x.conn.Config = map[string]any{"base": "b2"}
	x.run(time.Hour, quarterHour)
	x.want("another setting", map[string]int{"other": 3})
	x.conn.Limit = 10
	x.run(time.Hour, quarterHour)
	x.want("another limit", map[string]int{"other": 4})
}

func TestAChangedLimitCountsAtTheNextTickOnce(t *testing.T) {
	for name, failing := range map[string]bool{"a refresh that works": false, "a refresh that fails": true} {
		x := newScheduled(t, list("other", "24h"))
		x.rows["other"] = []string{"t1", "t2", "t3"}
		x.conn.Limit = 2
		x.tick()
		if !x.status().Partial {
			t.Fatalf("%s: not cut", name)
		}
		if failing {
			x.fail["other"] = agentv2.ErrorCode_ERROR_CODE_TRANSIENT
		}
		x.conn.Limit = 5
		x.run(3*time.Second, time.Second)
		x.want(name, map[string]int{"other": 2})
		if st := x.status(); st.Limit != 5 || !failing && st.Partial {
			t.Errorf("%s: %+v", name, st)
		}
	}
	// The usual limit written out is no change of what is kept, and is not taken for one again.
	x := newScheduled(t, list("other", "24h"))
	x.tick()
	x.conn.Limit = DefaultLimit
	x.run(3*time.Second, time.Second)
	x.want("the same limit", map[string]int{"other": 1})
	if st := x.status(); st.Limit != DefaultLimit {
		t.Errorf("the limit stays %d", st.Limit)
	}
}

func TestALimitRaisedDuringAReadCountsForIt(t *testing.T) {
	k := list("other", "24h")
	k.Next = &contract.IndexNext{Input: "page", Value: "get(out, 'next')"}
	for limit, want := range map[int]int{6: 6, 2: 3} {
		x := newScheduled(t, k)
		x.conn.Limit = 3
		reads, changed := 0, x.now
		x.r.Changed = func() time.Time { return changed }
		x.r.Read = func(_ context.Context, _ Conn, _ string, in map[string]any) (map[string]any, error) {
			reads++
			if in["page"] == nil {
				return map[string]any{"rows": []any{"1", "2"}, "next": "b"}, nil
			}
			x.conn.Limit, changed = limit, changed.Add(time.Second)
			return map[string]any{"rows": []any{"3", "4", "5", "6"}}, nil
		}
		x.tick()
		if st := x.status(); st.Records != want || st.Partial != (want == 3) {
			t.Errorf("changed to %d: %+v", limit, st)
		}
		x.now = x.now.Add(2 * time.Second)
		x.tick()
		// A lower limit is read again, by itself.
		if st := x.status(); reads != map[int]int{6: 2, 2: 4}[limit] || st.Limit != limit || st.Records != limit {
			t.Errorf("after a change to %d: %d reads, %+v", limit, reads, st)
		}
	}
}

func TestAListTheSystemCutsIsNotWhole(t *testing.T) {
	x := newScheduled(t, list("person", "24h"), list("order", ""))
	x.rows["person"], x.more["person"] = []string{"p1", "p2"}, true
	check := func(what string, short bool) {
		t.Helper()
		snap, err := x.s.Load("c1")
		if err != nil {
			t.Fatal(err)
		}
		l := x.status().Lists[0]
		if l.Short != short || l.Given != 2 || snap.PeopleWhole() == short || snap.GroupsWhole() == short {
			t.Errorf("%s: %+v, people whole %v", what, l, snap.PeopleWhole())
		}
	}
	x.tick()
	check("cut", true)
	x.run(time.Hour, quarterHour)
	x.want("not due", map[string]int{"person": 1})
	check("not due", true)
	x.more["person"] = false
	x.run(24*time.Hour, quarterHour)
	check("whole", false)
}

func TestReadingChangesDoesNotMakeACutListWhole(t *testing.T) {
	k := list("person", "")
	k.Since = &contract.IndexSince{Input: "since"}
	x := newScheduled(t, k)
	x.rows["person"], x.more["person"] = []string{"p1"}, true
	x.tick()
	x.more["person"] = false
	x.run(quarterHour, quarterHour)
	if l := x.status().Lists[0]; !x.since["person"][1] || !l.Short || l.Given != 1 {
		t.Errorf("after reading changes only (%v): %+v", x.since, l)
	}
}

func TestAnInterruptedRefreshDoesNotLeaveItsState(t *testing.T) {
	x := newScheduled(t, list("other", "24h"))
	x.tick()
	x.now = x.now.Add(time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	read := x.r.Read
	x.r.Read = func(ctx context.Context, _ Conn, _ string, _ map[string]any) (map[string]any, error) {
		cancel()
		return nil, ctx.Err()
	}
	if err := x.r.Refresh(ctx, "Base"); err == nil || x.status().State != StateFailed {
		t.Fatalf("interrupted: %v, %+v", err, x.status())
	}
	x.r.Read = read
	x.run(time.Hour, quarterHour)
	x.want("after an interrupted refresh", map[string]int{"other": 1})
	if st := x.status(); st.State != StateIdle || st.Error != "" {
		t.Errorf("status: %+v", st)
	}
	// One that ended with the program leaves it refreshing.
	x.r.setStatus(x.conn, x.status(), StateRefreshing, "")
	x.run(quarterHour, quarterHour)
	if st := x.status(); st.State != StateIdle {
		t.Errorf("status after a restart: %+v", st)
	}
}

func TestAListIsNeverReadMoreOftenThanTheSetting(t *testing.T) {
	x := newScheduled(t, list("other", "15m"))
	x.every = time.Hour
	x.tick()
	x.run(3*time.Hour, quarterHour)
	x.want("three hours", map[string]int{"other": 4})
}

func TestAFailingListLeavesTheOthersToTheirSchedule(t *testing.T) {
	x := newScheduled(t, list("other", "24h"), list("order", ""))
	x.rows["other"], x.rows["order"] = []string{"t1"}, []string{"o1"}
	x.fail["order"] = agentv2.ErrorCode_ERROR_CODE_TRANSIENT
	x.tick()
	x.run(6*time.Hour, quarterHour)
	x.want("the other fails", map[string]int{"other": 1, "order": 25})
	if st := x.status(); st.State != StateFailed || !strings.Contains(st.Error, "order failed") || x.things() != "other t1" {
		t.Errorf("the other fails: %+v, %s", st, x.things())
	}
	delete(x.fail, "order")
	x.run(quarterHour, quarterHour)
	if st := x.status(); st.State != StateIdle || x.things() != "other t1, order o1" || x.events() != "" {
		t.Errorf("the other works again: %+v, %s, noticed %s", st, x.things(), x.events())
	}

	x = newScheduled(t, list("other", "24h"), list("order", ""))
	x.rows["other"], x.rows["order"] = []string{"t1"}, []string{"o1"}
	x.fail["other"] = agentv2.ErrorCode_ERROR_CODE_RATE_LIMITED
	x.tick()
	x.run(4*time.Hour, quarterHour)
	x.want("it fails itself", map[string]int{"other": 5, "order": 12})
	if st := x.status(); st.State != StateFailed || x.things() != "order o1" {
		t.Errorf("it fails itself: %+v, %s", st, x.things())
	}
	delete(x.fail, "other")
	x.run(time.Hour, quarterHour)
	if st := x.status(); st.State != StateIdle || x.things() != "other t1, order o1" || x.events() != "" {
		t.Errorf("it works again: %+v, %s, noticed %s", st, x.things(), x.events())
	}
}

func TestAListWithNothingReadYetIsTriedAgainAfterAnHour(t *testing.T) {
	for _, code := range []agentv2.ErrorCode{agentv2.ErrorCode_ERROR_CODE_TRANSIENT, agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED} {
		x := newScheduled(t, list("other", "24h"))
		x.fail["other"] = code
		x.tick()
		x.run(4*time.Hour, quarterHour)
		x.want(code.String(), map[string]int{"other": 5})
		if st := x.status(); st.State != StateFailed || st.Error == "" {
			t.Errorf("%s: %+v", code, st)
		}
	}
}

func TestARefusedListWaitsItsTurn(t *testing.T) {
	x := newScheduled(t, list("other", "24h"), list("order", ""))
	x.fail["other"] = agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED
	x.tick()
	x.run(6*time.Hour, quarterHour)
	x.want("refused", map[string]int{"other": 1, "order": 25})
	if st := x.status(); st.State != StateIdle || len(st.Unread) != 1 || st.Unread[0].Label != "other" {
		t.Errorf("status: %+v", st)
	}
}

func TestAListOfChangesIsReadWholeOnceAWeek(t *testing.T) {
	k := list("other", "24h")
	k.Since = &contract.IndexSince{Input: "since"}
	x := newScheduled(t, k)
	x.rows["other"] = []string{"t1", "t2"}
	x.tick()
	x.rows["other"] = []string{"t1"}
	x.run(6*24*time.Hour, time.Hour)
	if got := fmt.Sprint(x.since["other"]); got != "[false true true true true true true]" || x.events() != "" {
		t.Errorf("within a week: %s, noticed %s", got, x.events())
	}
	x.run(24*time.Hour, time.Hour)
	if got := x.since["other"]; len(got) != 8 || got[7] || x.events() != "other t2 removed" {
		t.Errorf("after a week: %v, noticed %s", got, x.events())
	}
}

func TestListsAreCutAtTheSamePlaceWhileOneIsNotDue(t *testing.T) {
	x := newScheduled(t, list("other", "24h"), list("order", ""), list("product", ""))
	x.conn.Limit = 4
	x.rows["other"], x.rows["order"], x.rows["product"] = []string{"t1", "t2", "t3"}, []string{"o1", "o2"}, []string{"p1"}
	x.tick()
	x.run(25*time.Hour, quarterHour)
	if got := x.things(); got != "other t1, other t2, other t3, order o1" || x.events() != "" {
		t.Errorf("kept %s, noticed %s", got, x.events())
	}
	x.want("past the limit", map[string]int{"other": 2, "product": 0})
	if st := x.status(); !st.Partial {
		t.Errorf("status: %+v", st)
	}
}

func TestGroupsKeepTheirMembersWhileNotDue(t *testing.T) {
	g := list("group", "24h")
	g.Members = &contract.IndexMembers{Action: "members", Input: map[string]string{"group": "group.id"}, Rows: "out.rows", Member: "row"}
	x := newScheduled(t, list("person", ""), g)
	x.rows["person"], x.rows["group"], x.rows["members"] = []string{"ada", "bo"}, []string{"g1"}, []string{"ada"}
	x.fail["group"] = agentv2.ErrorCode_ERROR_CODE_TRANSIENT
	x.tick()
	if snap, _ := x.s.Load("c1"); len(snap.Accounts) != 2 || snap.GroupsWhole() {
		t.Errorf("before the groups were read: %+v", snap)
	}
	delete(x.fail, "group")
	x.run(6*time.Hour, quarterHour)
	x.want("not due", map[string]int{"group": 2, "members": 1})
	snap, _ := x.s.Load("c1")
	if len(snap.Groups) != 1 || len(snap.Groups[0].Members) != 1 || !snap.GroupsWhole() || x.events() != "" {
		t.Errorf("kept %+v, noticed %s", snap, x.events())
	}
}

func TestAnOwnChangeIsKnownFromTheListsLastRead(t *testing.T) {
	x := newScheduled(t, list("other", "24h"), list("order", ""))
	x.now = time.Now().UTC().Add(-34 * time.Hour)
	x.rows["other"], x.rows["order"] = []string{"t1", "t2"}, []string{"o1", "o2"}
	x.tick()
	if err := x.s.NoteChange("c1", []byte(`{"id":"t2","order":"o2"}`)); err != nil {
		t.Fatal(err)
	}
	made := time.Now().UTC()
	x.r.Activity = t.TempDir()
	rec := &activity.Recorder{Dir: x.r.Activity}
	if err := rec.Record(activity.Entry{Time: made, Connection: "Base", Action: "delete", Change: true, OK: true}); err != nil {
		t.Fatal(err)
	}
	// The orders are read soon after the change; the other list ten hours later.
	x.now = made.Add(-10 * time.Minute)
	x.fail["other"] = agentv2.ErrorCode_ERROR_CODE_RATE_LIMITED
	x.tick()
	delete(x.fail, "other")
	x.now = made.Add(20 * time.Minute)
	x.rows["order"] = []string{"o1", "o2", "o3"}
	x.tick()
	x.now = made.Add(10 * time.Hour)
	x.rows["other"], x.rows["order"] = []string{"t1"}, []string{"o1", "o3"}
	x.tick()
	own := map[string]bool{}
	for _, e := range x.s.AllEvents(time.Time{}, time.Time{}) {
		own[e.Item.ID+" "+e.Kind] = e.Own
	}
	if got := fmt.Sprint(own); got != "map[o2 removed:false o3 added:false t2 removed:true]" {
		t.Errorf("own: %s", got)
	}
}

func TestAListIsReadWholeAtLeastOnceAWeek(t *testing.T) {
	for every, want := range map[string]time.Duration{"": 2 * time.Hour, "15m": 2 * time.Hour, "1h": 7 * time.Hour,
		"24h": 7 * 24 * time.Hour, "50h": 150 * time.Hour, "100h": 100 * time.Hour, "168h": 168 * time.Hour} {
		if k := list("other", every); wholeEvery(&k) != want {
			t.Errorf("every %q: read whole every %v, want %v", every, wholeEvery(&k), want)
		}
	}
}
