// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/suggest"
)

// approvalsOps answers the approvals reads with one pending change.
type approvalsOps struct{ fakeOps }

func (approvalsOps) Approvals(context.Context) (ApprovalsView, error) {
	return ApprovalsView{Changes: []ApprovalSummary{{ID: "abcdefgh", State: "pending"}}}, nil
}
func (o approvalsOps) ApprovalsNamed(ctx context.Context) (ApprovalsView, error) {
	return o.Approvals(ctx)
}
func (approvalsOps) Approval(_ context.Context, id string) (ApprovalDetail, error) {
	return ApprovalDetail{ApprovalSummary: ApprovalSummary{ID: id, State: "pending"}, Story: &ApprovalStory{Reads: 1}, Field: &suggest.Entry{Field: "status"}}, nil
}

// phoneHarness is a Client with an other address set, so it hands out links for other devices.
func phoneHarness(t *testing.T, dir string, now time.Time) *harness {
	h := &harness{t: t, now: now}
	s, err := Start(Config{Ops: approvalsOps{}, StateDir: dir, Now: func() time.Time { return h.now }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.ln.Close() })
	s.host = "192.0.2.10" // only the guard and the links read it; nothing listens there
	h.s, h.host = s, fmt.Sprintf("127.0.0.1:%d", s.port)
	return h
}

func bearer(session string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + session}
}

// phoneSession asks for an approvals link with the full session and opens it.
func (h *harness) phoneSession(full string) string {
	w := h.do("POST", "/api/machine/address/link", `{"scope":"approvals"}`, bearer(full))
	if w.Code != 200 {
		h.t.Fatalf("approvals link: %d %s", w.Code, w.Body)
	}
	var out HostLinkView
	json.Unmarshal(w.Body.Bytes(), &out)
	s, code := h.exchange(out.URL)
	if code != 200 || s == "" {
		h.t.Fatalf("open the approvals link: %d", code)
	}
	return s
}

func (h *harness) scope(session string) string {
	w := h.do("GET", "/api/me", "", bearer(session))
	if w.Code != 200 {
		h.t.Fatalf("/api/me: %d %s", w.Code, w.Body)
	}
	var me MeView
	json.Unmarshal(w.Body.Bytes(), &me)
	return me.Scope
}

func TestApprovalsLinkCarriesAQRCodeAndOpensAnApprovalsSession(t *testing.T) {
	h := phoneHarness(t, "", time.Now())
	full := h.session()
	w := h.do("POST", "/api/machine/address/link", `{"scope":"approvals"}`, bearer(full))
	var out HostLinkView
	json.Unmarshal(w.Body.Bytes(), &out)
	if w.Code != 200 || out.Scope != ScopeApprovals || !strings.HasPrefix(out.URL, fmt.Sprintf("http://192.0.2.10:%d/#t=", h.s.port)) {
		t.Fatalf("link %d %+v", w.Code, out)
	}
	png, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(out.QR, "data:image/png;base64,"))
	if !strings.HasPrefix(out.QR, "data:image/png;base64,") || err != nil || !bytes.HasPrefix(png, []byte("\x89PNG\r\n\x1a\n")) {
		t.Fatalf("qr %.40q: %v", out.QR, err)
	}
	phone, code := h.exchange(out.URL)
	if code != 200 {
		t.Fatalf("exchange %d", code)
	}
	if _, code := h.exchange(out.URL); code != 403 {
		t.Fatalf("the link worked twice: %d", code)
	}
	if got := h.scope(phone); got != ScopeApprovals {
		t.Fatalf("phone scope %q", got)
	}
	for token, want := range map[string]bool{phone: false, full: true} {
		w := h.do("GET", "/api/approvals/abcdefgh", "", bearer(token))
		if has := strings.Contains(w.Body.String(), `"story"`) && strings.Contains(w.Body.String(), `"field":{`); w.Code != 200 || has != want {
			t.Errorf("what the session did and its hidden field, want %v: %d %s", want, w.Code, w.Body)
		}
	}
	if got := h.scope(full); got != "" {
		t.Fatalf("full scope %q", got)
	}

	// A link made without a scope opens a full session, as before.
	w = h.do("POST", "/api/machine/address/link", "{}", bearer(full))
	json.Unmarshal(w.Body.Bytes(), &out)
	other, _ := h.exchange(out.URL)
	if h.scope(other) != "" || h.overview(other) != 200 {
		t.Fatal("a link without a scope is limited")
	}
	if w := h.do("POST", "/api/machine/address/link", `{"scope":"everything"}`, bearer(full)); w.Code != 400 {
		t.Fatalf("unknown scope: %d", w.Code)
	}
}

func TestApprovalsSessionReachesOnlyTheApprovals(t *testing.T) {
	h := phoneHarness(t, "", time.Now())
	full := h.session()
	phone := h.phoneSession(full)
	for _, path := range []string{"/api/approvals", "/api/approvals?names=1", "/api/approvals/abcdefgh"} {
		if w := h.do("GET", path, "", bearer(phone)); w.Code != 200 {
			t.Errorf("GET %s: %d %s", path, w.Code, w.Body)
		}
	}
	refused := []struct{ method, path, body string }{
		{"GET", "/api/connections", ""},
		{"GET", "/api/overview", ""},
		{"POST", "/api/access", `{"filter":"left"}`},
		{"GET", "/api/check-ups", ""},
		{"POST", "/api/check-ups", `{"address":"example.org"}`},
		{"GET", "/api/access/reviews", ""},
		{"POST", "/api/access/reviews", "{}"},
		{"PUT", "/api/access/reviews/abcdefgh/marks", `{"marks":{}}`},
		{"PUT", "/api/access/main", `{"system":"Staff"}`},
		{"POST", "/api/activity/new", `{"name":"activity","confirm":true}`},
		{"POST", "/api/access/fine", `{"account":"c1/7","reason":"off","fine":true}`},
		{"GET", "/api/sessions", ""},
		{"GET", "/api/machine", ""},
		{"GET", "/api/machine/addresses", ""},
		{"POST", "/api/machine/address/link", `{"scope":"approvals"}`},
		{"DELETE", "/api/machine/address/sessions?scope=approvals", "{}"},
		{"PUT", "/api/pause", `{"paused":true}`},
		{"DELETE", "/api/approvals/abcdefgh", "{}"},
		{"GET", "/api/approvals/abcdefgh/more", ""},
		{"GET", "/api/approvals/../connections", ""},
		{"GET", "/api/approvals/", ""},
		{"HEAD", "/api/me", ""},
	}
	for _, c := range refused {
		w := h.do(c.method, c.path, c.body, bearer(phone))
		if w.Code != 403 || !strings.Contains(w.Body.String(), "This device can only approve changes.") {
			t.Errorf("%s %s: %d %s", c.method, c.path, w.Code, w.Body)
		}
	}
	// The launch key's routes still need the key.
	if w := h.do("POST", "/api/link", "{}", bearer(phone)); w.Code != 401 {
		t.Errorf("POST /api/link: %d", w.Code)
	}
	// The page itself loads.
	if w := h.do("GET", "/", "", nil); w.Code != 200 {
		t.Errorf("GET /: %d", w.Code)
	}
	// The full session is untouched.
	if w := h.do("GET", "/api/machine/addresses", "", bearer(full)); w.Code != 200 {
		t.Errorf("full session: %d", w.Code)
	}
}

func TestApprovalsAllowList(t *testing.T) {
	allowed := [][2]string{
		{"GET", "/api/me"}, {"GET", "/api/approvals"}, {"GET", "/api/approvals/abcdefgh"},
		{"POST", "/api/approvals/abcdefgh"}, {"POST", "/api/approvals/decide"},
	}
	for _, c := range allowed {
		if !allows(ScopeApprovals, c[0], c[1]) {
			t.Errorf("%s %s refused", c[0], c[1])
		}
	}
	refused := [][2]string{
		{"PUT", "/api/approvals/abcdefgh"}, {"POST", "/api/approvals"}, {"GET", "/api/approvals/a/b"},
		{"GET", "/api/approvals/.."}, {"GET", "/api/approvals//"}, {"GET", "/api/me/"}, {"GET", "/api"},
		{"POST", "/api/me"}, {"GET", "/api/connections"},
		{"POST", "/api/runs/abc/passwords"}, {"POST", "/api/tasks/recipe:someone_joining/suggest"},
		{"POST", "/api/recognise"}, {"POST", "/api/email/find"}, {"POST", "/api/email/add"},
	}
	for _, c := range refused {
		if allows(ScopeApprovals, c[0], c[1]) {
			t.Errorf("%s %s allowed", c[0], c[1])
		}
	}
	if allows("something-else", "GET", "/api/me") {
		t.Error("an unknown scope may make a request")
	}
	if !allows("", "DELETE", "/api/connections/x") {
		t.Error("a full session is limited")
	}
}

func TestSigningOutPhonesKeepsTheOtherBrowsers(t *testing.T) {
	h := phoneHarness(t, "", time.Now())
	full := h.session()
	a, b := h.phoneSession(full), h.phoneSession(full)
	addresses := func() AddressesView {
		w := h.do("GET", "/api/machine/addresses", "", bearer(full))
		var v AddressesView
		json.Unmarshal(w.Body.Bytes(), &v)
		if w.Code != 200 || v.Addresses == nil {
			t.Fatalf("addresses %d %s", w.Code, w.Body)
		}
		return v
	}
	if v := addresses(); v.ApprovalDevices != 2 || v.Current != "192.0.2.10" {
		t.Fatalf("before: %+v", v)
	}
	if w := h.do("DELETE", "/api/machine/address/sessions", "{}", bearer(full)); w.Code != 400 {
		t.Fatalf("no scope: %d", w.Code)
	}
	w := h.do("DELETE", "/api/machine/address/sessions?scope=approvals", "{}", bearer(full))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"signed_out":2`) {
		t.Fatalf("sign out: %d %s", w.Code, w.Body)
	}
	if h.do("GET", "/api/approvals", "", bearer(a)).Code != 401 || h.do("GET", "/api/approvals", "", bearer(b)).Code != 401 {
		t.Fatal("a phone is still signed in")
	}
	if h.overview(full) != 200 || addresses().ApprovalDevices != 0 {
		t.Fatal("the full session was signed out or the count is off")
	}
}

func TestApprovalsSessionsIdleOutSoonerAndKeepTheirScope(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	a := phoneHarness(t, dir, now)
	full := a.session()
	phone := a.phoneSession(full)
	raw, _ := os.ReadFile(filepath.Join(dir, sessionsFile))
	if !strings.Contains(string(raw), `"scope":"approvals"`) {
		t.Fatalf("the scope is not written down: %s", raw)
	}
	b := phoneHarness(t, dir, now.Add(time.Hour))
	if b.scope(phone) != ScopeApprovals || b.do("GET", "/api/connections", "", bearer(phone)).Code != 403 {
		t.Fatal("the scope did not survive the restart")
	}
	b.now = b.now.Add(ApprovalsIdle - time.Minute)
	if b.overview(full) != 200 || b.do("GET", "/api/approvals", "", bearer(phone)).Code != 200 {
		t.Fatal("used in time")
	}
	b.now = b.now.Add(ApprovalsIdle + time.Minute)
	if b.do("GET", "/api/approvals", "", bearer(phone)).Code != 401 {
		t.Fatal("an idle phone stays signed in")
	}
	if b.overview(full) != 200 {
		t.Fatal("the full session idled out with the phone")
	}
	c := phoneHarness(t, dir, b.now)
	if c.overview(full) != 200 || c.do("GET", "/api/approvals", "", bearer(phone)).Code != 401 {
		t.Fatal("after a restart")
	}
}

func TestAClientWithoutScopesReadsOnlyFullSessions(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	a := phoneHarness(t, dir, now)
	full := a.session()
	phone := a.phoneSession(full)
	raw, err := os.ReadFile(filepath.Join(dir, sessionsFile))
	if err != nil {
		t.Fatal(err)
	}
	// What a Client that knows no scopes reads from the file.
	var old struct {
		Sessions []map[string]any `json:"sessions"`
	}
	if err := json.Unmarshal(raw, &old); err != nil {
		t.Fatal(err)
	}
	if len(old.Sessions) != 1 || old.Sessions[0]["hash"] != hash(full) {
		t.Fatalf("full sessions: %s", raw)
	}
	// A limited session listed with the full ones is still read with its scope.
	var both sessionsOnDisk
	if err := json.Unmarshal(raw, &both); err != nil || len(both.Scoped) != 1 {
		t.Fatalf("limited sessions: %s %v", raw, err)
	}
	both.Sessions, both.Scoped = append(both.Sessions, both.Scoped...), nil
	mixed, _ := json.Marshal(both)
	if err := os.WriteFile(filepath.Join(dir, sessionsFile), mixed, 0o600); err != nil {
		t.Fatal(err)
	}
	b := phoneHarness(t, dir, now.Add(time.Minute))
	if b.scope(phone) != ScopeApprovals || b.overview(full) != 200 {
		t.Fatal("sessions listed together lost their scope")
	}
}

func TestPrivateIPv4(t *testing.T) {
	ipnet := func(s string) net.Addr {
		ip, n, _ := net.ParseCIDR(s)
		n.IP = ip
		return n
	}
	got := privateIPv4([]net.Addr{
		ipnet("192.168.1.20/24"), ipnet("10.0.0.5/8"), ipnet("172.16.4.1/12"), ipnet("100.100.1.2/10"),
		ipnet("8.8.8.8/32"), ipnet("172.32.0.1/16"), ipnet("100.128.0.1/10"), ipnet("fd00::1/64"),
		ipnet("169.254.1.1/16"), &net.IPAddr{IP: net.ParseIP("192.168.1.20")},
	})
	want := []string{"10.0.0.5", "100.100.1.2", "172.16.4.1", "192.168.1.20"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v", got)
	}
}
