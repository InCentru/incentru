// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/health"
)

// appOps has two changes waiting and one problem with a fix.
type appOps struct{ fakeOps }

func (appOps) Approvals(context.Context) (ApprovalsView, error) {
	now := time.Now()
	return ApprovalsView{Changes: []ApprovalSummary{
		{ID: "bbbbbbbb", AIToolName: "Example AI", State: "pending", Requested: now.Add(-time.Minute), Summary: "Older change"},
		{ID: "aaaaaaaa", AIToolName: "Example AI", State: "pending", Requested: now, Summary: "Lock the account of {person_1}"},
		{ID: "cccccccc", State: "approved", Requested: now},
	}}, nil
}

func (appOps) Health(context.Context, HealthLocal, bool) (health.View, error) {
	return health.View{Areas: []health.Area{{ID: "ai", Items: []health.Item{
		{ID: "ai-stale", Problem: true, Text: "Example AI: set up again", Fix: &health.Fix{Label: "Set up again", Link: "#ai-tools"}},
		{ID: "note", Text: "Only a note"},
		{ID: "system-unreachable", Problem: true, Watched: true, Text: "A routine tells of this", Fix: &health.Fix{Label: "Try again", Action: health.ActionTestSystem}},
		{ID: "ai-none", Problem: true, Text: "No AI tool yet", Fix: &health.Fix{Label: "Connect one", Link: "#ai-tools"}},
	}}}}, nil
}

// foundOps also has a routine that found something and told of it here.
type foundOps struct{ appOps }

func (foundOps) Routines(context.Context) ([]RoutineSummary, error) {
	return []RoutineSummary{{ID: "morning-check", Name: "Morning check", On: true, Unseen: "0123456789abcdef"}}, nil
}

func newAppHarness(t *testing.T) *harness { return newAppHarnessWith(t, appOps{}) }

func newAppHarnessWith(t *testing.T, ops Ops) *harness {
	h := &harness{t: t, now: time.Now()}
	s, err := Start(Config{Ops: ops, Now: func() time.Time { return h.now }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.ln.Close() })
	h.s, h.host = s, fmt.Sprintf("127.0.0.1:%d", s.port)
	return h
}

func TestAppStateNeedsTheLaunchKey(t *testing.T) {
	h := newAppHarness(t)
	key := map[string]string{"Authorization": "Bearer " + h.s.Key()}
	session := map[string]string{"Authorization": "Bearer " + h.session()}
	if w := h.do("GET", "/api/app", "", session); w.Code != 401 {
		t.Fatalf("a session read the app state: %d", w.Code)
	}
	if w := h.do("POST", "/api/app/approve", `{"id":"aaaaaaaa"}`, session); w.Code != 401 {
		t.Fatalf("a session approved from the app: %d", w.Code)
	}

	h.s.Notify(Notice{Title: "A change waits for your approval", Body: "Example AI asks\x07 to lock", Route: "approvals/aaaaaaaa", ApproveID: "aaaaaaaa"})
	w := h.do("GET", "/api/app", "", key)
	if w.Code != 200 {
		t.Fatalf("app state: %d %s", w.Code, w.Body)
	}
	var st AppState
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.Lang != "en" || st.Labels["open"] != "Open incentru" || st.Needs.Count != 3 || st.Labels["needs"] != "3 things need you" {
		t.Fatalf("app state: %+v", st)
	}
	if n := st.Needs.Newest; n == nil || n.ID != "aaaaaaaa" || n.Ask != "Example AI asks" || n.Summary != "Lock the account of {person_1}" {
		t.Fatalf("newest change: %+v", st.Needs.Newest)
	}
	if len(st.Needs.More) != 2 || st.Needs.More[0].Route != "approvals" || st.Needs.More[1].Route != "ai-tools" {
		t.Fatalf("more: %+v", st.Needs.More)
	}
	if len(st.Notices) != 1 || st.Notices[0].Body != "Example AI asks to lock" || st.Notices[0].ID == "" {
		t.Fatalf("notices: %+v", st.Notices)
	}
	w = h.do("GET", "/api/app", "", key)
	json.Unmarshal(w.Body.Bytes(), &st)
	if len(st.Notices) != 0 {
		t.Fatalf("notices were shown twice: %+v", st.Notices)
	}

	if w := h.do("POST", "/api/app/approve", `{"id":"aaaaaaaa"}`, key); w.Code != 200 {
		t.Fatalf("approve: %d %s", w.Code, w.Body)
	}
	if w := h.do("POST", "/api/app/approve", `{"id":"../x"}`, key); w.Code != 400 {
		t.Fatalf("approve a bad id: %d", w.Code)
	}
}

func TestSlowChecksDoNotHoldUpTheMenu(t *testing.T) {
	var p problems
	release := make(chan struct{})
	find := func(context.Context) ([]AppItem, bool) {
		<-release
		return []AppItem{{Text: "Example Desk: sign in again"}}, true
	}
	if got := p.latest(context.Background(), find); len(got) != 0 {
		t.Fatalf("before the checks finish: %+v", got)
	}
	close(release)
	if got := p.latest(context.Background(), find); len(got) != 1 {
		t.Fatalf("after the checks finish: %+v", got)
	}
}

func TestTheAppHasOneSession(t *testing.T) {
	h := newHarness(t)
	key := map[string]string{"Authorization": "Bearer " + h.s.Key()}
	appLink := func() string {
		w := h.do("POST", "/api/link", `{"app":true}`, key)
		var out struct{ URL string }
		json.Unmarshal(w.Body.Bytes(), &out)
		return out.URL
	}
	browser := h.session()
	first, _ := h.exchange(appLink())
	second, _ := h.exchange(appLink())
	if h.overview(second) != 200 || h.overview(browser) != 200 {
		t.Fatal("the newest app session or the browser's does not work")
	}
	if h.overview(first) != 401 {
		t.Fatal("the app's earlier session still works")
	}
}

func TestSignedInPageKeepsTheAnswer(t *testing.T) {
	h := newHarness(t)
	auth := map[string]string{"Authorization": "Bearer " + h.session()}
	h.s.mu.Lock()
	h.s.signIns = map[string]pendingSignIn{"st4te": {expires: h.now.Add(signInWait)}}
	h.s.mu.Unlock()

	if w := h.do("GET", "/api/sign-in/st4te", "", nil); w.Code != 401 {
		t.Fatalf("no session: %d", w.Code)
	}
	w := h.do("GET", "/api/sign-in/st4te", "", auth)
	if w.Code != 200 || w.Body.String() != "{\"waiting\":true}\n" {
		t.Fatalf("before: %d %s", w.Code, w.Body)
	}
	h.do("GET", "/signed-in?"+url.Values{"state": {"unknown"}, "code": {"c"}}.Encode(), "", map[string]string{"Sec-Fetch-Site": "cross-site"})
	h.do("GET", "/signed-in?"+url.Values{"state": {"st4te"}, "code": {"c0de"}}.Encode(), "", map[string]string{"Sec-Fetch-Site": "cross-site"})
	var b SignInBack
	w = h.do("GET", "/api/sign-in/st4te", "", auth)
	json.Unmarshal(w.Body.Bytes(), &b)
	if b.State != "st4te" || b.Code != "c0de" {
		t.Fatalf("after: %s", w.Body)
	}
	if w := h.do("GET", "/api/sign-in/unknown", "", auth); w.Body.String() != "{\"waiting\":true}\n" {
		t.Fatalf("a sign-in this Client did not start was kept: %s", w.Body)
	}
	h.now = h.now.Add(signInWait + time.Second)
	if w := h.do("GET", "/api/sign-in/st4te", "", auth); w.Body.String() != "{\"waiting\":true}\n" {
		t.Fatalf("kept after the sign-in expired: %s", w.Body)
	}
}

func TestAppLinkOpensTheAppOnceInstalled(t *testing.T) {
	dir := t.TempDir()
	if got := AppLink(dir, 7437, "approvals/aaaaaaaa"); got != "http://127.0.0.1:7437/#approvals/aaaaaaaa" {
		t.Fatalf("without the app: %s", got)
	}
	if err := WriteDesktop(dir, Desktop{Tray: dir}); err != nil {
		t.Fatal(err)
	}
	if got := AppLink(dir, 7437, "approvals/aaaaaaaa"); got != "incentru://approvals/aaaaaaaa" {
		t.Fatalf("with the app: %s", got)
	}
	if err := WriteDesktop(dir, Desktop{Tray: filepath.Join(dir, "gone")}); err != nil {
		t.Fatal(err)
	}
	if got := AppLink(dir, 7437, "approvals/aaaaaaaa"); got != "http://127.0.0.1:7437/#approvals/aaaaaaaa" {
		t.Fatalf("with the app removed: %s", got)
	}
}

func TestAppStateCountsWhatRoutinesFound(t *testing.T) {
	h := newAppHarnessWith(t, foundOps{})
	w := h.do("GET", "/api/app", "", map[string]string{"Authorization": "Bearer " + h.s.Key()})
	var st AppState
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &st) != nil {
		t.Fatalf("app state: %d %s", w.Code, w.Body)
	}
	if st.Needs.Count != 4 || st.Labels["needs"] != "4 things need you" {
		t.Fatalf("app state: %+v", st)
	}
	if len(st.Needs.More) != 3 || st.Needs.More[1] != (AppItem{Text: "Morning check found something", Route: "approvals"}) {
		t.Fatalf("more: %+v", st.Needs.More)
	}
}

// A notification cut short would lose what it tells the owner to do.
func TestAppLabelsFitANotification(t *testing.T) {
	for _, lang := range []string{"en", "ro"} {
		for key, text := range appLabels(lang) {
			if CleanText(text) != text {
				t.Errorf("%s %s is cut short: %q", lang, key, CleanText(text))
			}
		}
	}
}

// countingOps counts how often the systems are tested.
type countingOps struct {
	foundOps
	tests *atomic.Int32
}

func (o countingOps) Health(ctx context.Context, l HealthLocal, now bool) (health.View, error) {
	o.tests.Add(1)
	return o.foundOps.Health(ctx, l, now)
}

func (countingOps) Overview(context.Context) (Overview, error) {
	return Overview{ApprovalsPending: 2}, nil
}

func (countingOps) UnseenRoutineRuns(context.Context) ([]RoutineRun, error) {
	return []RoutineRun{{ID: "0123456789abcdef"}}, nil
}

func TestThePageAndTheTrayCountTheSame(t *testing.T) {
	ops := countingOps{tests: new(atomic.Int32)}
	h := newAppHarnessWith(t, ops)
	h.s.serverWaiting.Store(3)
	var st AppState
	json.Unmarshal(h.do("GET", "/api/app", "", map[string]string{"Authorization": "Bearer " + h.s.Key()}).Body.Bytes(), &st)
	session := map[string]string{"Authorization": "Bearer " + h.session()}
	for range 3 {
		var o Overview
		if w := h.do("GET", "/api/overview", "", session); json.Unmarshal(w.Body.Bytes(), &o) != nil || o.Waiting != st.Needs.Count || o.Waiting != 7 {
			t.Fatalf("the page says %d, the tray %d", o.Waiting, st.Needs.Count)
		}
	}
	if n := ops.tests.Load(); n != 1 {
		t.Fatalf("the systems were tested %d times", n)
	}
}
