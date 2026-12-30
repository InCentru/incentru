// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/statedir"
	"github.com/InCentru/incentru/internal/suggest"
)

type fakeOps struct{ Ops }

func (fakeOps) Language(context.Context) string { return "" }

func (fakeOps) Overview(context.Context) (Overview, error) { return Overview{Version: "test"}, nil }
func (fakeOps) ApplyUpdate(context.Context) (UpdateResult, error) {
	return UpdateResult{Version: "9.9.9", Restarting: true}, nil
}
func (fakeOps) RemoveConnection(context.Context, string) error {
	return Problemf(http.StatusNotFound, "there is no local connection called \"x\"")
}
func (fakeOps) MaskingEachSystem(context.Context) (MaskingView, error) {
	return MaskingView{Level: "masked", Exceptions: []Exception{{Field: "note", Rule: "never", Connection: "crm"}}}, nil
}
func (fakeOps) LocalModelSetup(context.Context) (LocalModelSetupView, error) {
	return LocalModelSetupView{Apps: []LocalModelApp{{ID: "ollama", Name: "Ollama", Running: true}}}, nil
}
func (fakeOps) StartLocalModelSetup(_ context.Context, e LocalModelSetupEdit) (LocalModelSetupView, error) {
	return LocalModelSetupView{Job: &LocalModelJob{App: e.App, Choice: e.Choice, Phase: "download"}}, nil
}
func (fakeOps) CancelLocalModelSetup(context.Context) (LocalModelSetupView, error) {
	return LocalModelSetupView{Job: &LocalModelJob{Phase: "cancelled"}}, nil
}
func (fakeOps) SessionFields(context.Context, string) (SessionFields, error) {
	return SessionFields{}, nil
}
func (fakeOps) Suggestions(context.Context, string) ([]suggest.Entry, error) { return nil, nil }
func (fakeOps) AnswerSuggestion(context.Context, SuggestionAnswer) error     { return nil }
func (fakeOps) CorrectField(context.Context, FieldCorrection) (MaskingView, error) {
	return MaskingView{Level: "masked"}, nil
}
func (fakeOps) SaveConnection(_ context.Context, e ConnectionEdit) (ConnectionView, error) {
	return ConnectionView{Name: e.Name, Connector: e.Connector}, nil
}

// lastKit is the kit fakeOps.Recover was given, to check the handler wipes it.
var lastKit []byte

func (fakeOps) Recover(_ context.Context, kit []byte) (string, error) {
	lastKit = kit
	if string(kit) != "good-kit" {
		return "", Problemf(http.StatusConflict, "this is not your organisation's current kit")
	}
	return "key-1", nil
}

func (fakeOps) ChooseImports(_ context.Context, choices []ImportChoice) ([]ConnectionView, error) {
	var out []ConnectionView
	for _, c := range choices {
		v := ConnectionView{Name: c.Name, Import: "declined", Personal: c.Personal}
		if c.Import {
			v.Import = "pending"
		}
		out = append(out, v)
	}
	return out, nil
}

func (fakeOps) Recommendations(context.Context) (RecommendationsView, error) {
	return RecommendationsView{Items: []Recommendation{{ID: "no-ai-tool", Rule: "no-ai-tool", Message: "m", Action: "a", Link: "#ai-tools"}}}, nil
}
func (fakeOps) DismissRecommendation(_ context.Context, id string, dismissed bool) (RecommendationsView, error) {
	return RecommendationsView{Items: []Recommendation{{ID: id, Rule: id, Dismissed: dismissed}}}, nil
}
func (fakeOps) ImportSetup(_ context.Context, file, _ string, preview, _ bool) (ImportResult, error) {
	return ImportResult{SystemsAdded: []string{strconv.Itoa(len(file))}}, nil
}
func (fakeOps) SetFirstRun(_ context.Context, closed bool) (Overview, error) {
	return Overview{Version: "test", FirstRunClosed: closed}, nil
}

type harness struct {
	t    *testing.T
	s    *Server
	now  time.Time
	host string
}

func newHarness(t *testing.T) *harness {
	h := &harness{t: t, now: time.Now()}
	s, err := Start(Config{Ops: fakeOps{}, Now: func() time.Time { return h.now }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.ln.Close() })
	h.s, h.host = s, fmt.Sprintf("127.0.0.1:%d", s.port)
	return h
}

func (h *harness) do(method, path, body string, header map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host = h.host
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for k, v := range header {
		if k == "Host" {
			r.Host = v
			continue
		}
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.s.Handler().ServeHTTP(w, r)
	return w
}

func (h *harness) link() string {
	_, t, _ := strings.Cut(h.s.URL(), "#t=")
	return t
}

func (h *harness) session() string {
	w := h.do("POST", "/api/session", `{"token":"`+h.link()+`"}`, nil)
	if w.Code != 200 {
		h.t.Fatalf("exchange: %d %s", w.Code, w.Body)
	}
	var out struct{ Session string }
	json.Unmarshal(w.Body.Bytes(), &out)
	return out.Session
}

func TestListensOnLoopbackOnly(t *testing.T) {
	h := newHarness(t)
	if ip := h.s.Addr().(*net.TCPAddr).IP; !ip.Equal(net.IPv4(127, 0, 0, 1)) {
		t.Fatalf("listens on %v", ip)
	}
	if !strings.HasPrefix(h.s.URL(), "http://"+h.host+"/#t=") {
		t.Fatalf("link %q", h.s.URL())
	}
}

func TestLinkWorksOnce(t *testing.T) {
	h := newHarness(t)
	token := h.link()
	if w := h.do("POST", "/api/session", `{"token":"wrong"}`, nil); w.Code != 403 {
		t.Fatalf("wrong token: %d", w.Code)
	}
	session := h.session()
	if w := h.do("POST", "/api/session", `{"token":"`+token+`"}`, nil); w.Code != 403 {
		t.Fatalf("second exchange: %d", w.Code)
	}
	if w := h.do("GET", "/api/overview", "", nil); w.Code != 401 {
		t.Fatalf("no bearer: %d", w.Code)
	}
	if w := h.do("GET", "/api/overview", "", map[string]string{"Authorization": "Bearer nope"}); w.Code != 401 {
		t.Fatalf("wrong bearer: %d", w.Code)
	}
	w := h.do("GET", "/api/overview", "", map[string]string{"Authorization": "Bearer " + session})
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"version":"test"`) {
		t.Fatalf("with bearer: %d %s", w.Code, w.Body)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("an API answer may be cached")
	}
}

func TestLinkExpires(t *testing.T) {
	h := newHarness(t)
	h.now = h.now.Add(LinkLifetime + time.Second)
	if w := h.do("POST", "/api/session", `{"token":"`+h.link()+`"}`, nil); w.Code != 403 {
		t.Fatalf("late exchange: %d", w.Code)
	}
}

func TestHostIsChecked(t *testing.T) {
	h := newHarness(t)
	port := fmt.Sprint(h.s.port)
	for _, path := range []string{"/", "/app/app.js", "/api/overview", "/api/session"} {
		if w := h.do("GET", path, "", map[string]string{"Host": "evil.example:" + port}); w.Code != http.StatusMisdirectedRequest {
			t.Fatalf("%s with a foreign host: %d", path, w.Code)
		}
	}
	if w := h.do("GET", "/", "", map[string]string{"Host": "127.0.0.1:1"}); w.Code != http.StatusMisdirectedRequest {
		t.Fatalf("another port: %d", w.Code)
	}
	if w := h.do("GET", "/", "", map[string]string{"Host": "localhost:" + port}); w.Code != 200 {
		t.Fatalf("localhost: %d", w.Code)
	}
}

func TestNoCrossOrigin(t *testing.T) {
	h := newHarness(t)
	session := h.session()
	bearer := "Bearer " + session
	if w := h.do("GET", "/api/overview", "", map[string]string{"Authorization": bearer, "Origin": "http://evil.example"}); w.Code != 403 {
		t.Fatalf("foreign origin: %d", w.Code)
	}
	if w := h.do("GET", "/api/overview", "", map[string]string{"Authorization": bearer, "Sec-Fetch-Site": "cross-site"}); w.Code != 403 {
		t.Fatalf("cross-site fetch: %d", w.Code)
	}
	if w := h.do("GET", "/api/overview", "", map[string]string{"Authorization": bearer,
		"Origin": "http://" + h.host, "Sec-Fetch-Site": "same-origin"}); w.Code != 200 {
		t.Fatalf("same origin: %d", w.Code)
	}
	w := h.do("OPTIONS", "/api/overview", "", map[string]string{"Origin": "http://" + h.host,
		"Access-Control-Request-Method": "PUT"})
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("OPTIONS: %d", w.Code)
	}
	for k := range w.Header() {
		if strings.HasPrefix(k, "Access-Control-") {
			t.Fatalf("a CORS header: %s", k)
		}
	}
}

func TestLinksFromOtherSitesOpenThePage(t *testing.T) {
	h := newHarness(t)
	bearer := "Bearer " + h.session()
	// with is a browser opening a link on another site, with some headers changed ("" leaves one out).
	with := func(changes ...string) map[string]string {
		m := map[string]string{"Sec-Fetch-Site": "cross-site", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document"}
		for i := 0; i < len(changes); i += 2 {
			if m[changes[i]] = changes[i+1]; changes[i+1] == "" {
				delete(m, changes[i])
			}
		}
		return m
	}
	for _, c := range []struct {
		name, method, path string
		headers            map[string]string
		want               int
	}{
		{"a link on another site", "GET", "/", with(), 200},
		{"a link on another port of this computer", "GET", "/", with("Sec-Fetch-Site", "same-site"), 200},
		{"a form", "POST", "/", with(), 403},
		{"HEAD", "HEAD", "/", with(), 403},
		{"a frame", "GET", "/", with("Sec-Fetch-Dest", "iframe"), 403},
		{"an embed", "GET", "/", with("Sec-Fetch-Dest", "embed"), 403},
		{"a script", "GET", "/", with("Sec-Fetch-Mode", "no-cors", "Sec-Fetch-Dest", "script"), 403},
		{"a request without CORS", "GET", "/", with("Sec-Fetch-Mode", "no-cors"), 403},
		{"a request with CORS", "GET", "/", with("Sec-Fetch-Mode", "cors", "Sec-Fetch-Dest", "empty"), 403},
		{"no mode", "GET", "/", with("Sec-Fetch-Mode", ""), 403},
		{"no destination", "GET", "/", with("Sec-Fetch-Dest", ""), 403},
		{"the API", "GET", "/api", with(), 403},
		{"the API with a session", "GET", "/api/overview", with("Authorization", bearer), 403},
		{"a foreign origin", "GET", "/", with("Origin", "http://evil.example"), 403},
		{"another host name", "GET", "/", with("Host", fmt.Sprintf("evil.example:%d", h.s.port)), 421},
	} {
		if w := h.do(c.method, c.path, "", c.headers); w.Code != c.want {
			t.Errorf("%s: %d, want %d", c.name, w.Code, c.want)
		} else if w.Code == 200 && (w.Header().Get("X-Frame-Options") != "DENY" || strings.Contains(w.Body.String(), bearer)) {
			t.Errorf("%s: the page may be framed or holds the session", c.name)
		}
	}
}

func TestBodiesAreJSONAndSmall(t *testing.T) {
	h := newHarness(t)
	bearer := "Bearer " + h.session()
	w := h.do("POST", "/api/connections", "", map[string]string{"Authorization": bearer, "Content-Type": "text/plain"})
	if w.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("text/plain: %d", w.Code)
	}
	big := `{"name":"` + strings.Repeat("a", maxBody) + `"}`
	if w := h.do("POST", "/api/connections", big, map[string]string{"Authorization": bearer}); w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("a large body: %d", w.Code)
	}
	w = h.do("POST", "/api/connections", `{"name":"a","connector":"http"}`, map[string]string{"Authorization": bearer})
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"name":"a"`) {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
}

func TestSetupFileFitsTheImportBody(t *testing.T) {
	h := newHarness(t)
	file := strings.Repeat("a", 2*maxBody)
	w := h.do("POST", "/api/data/import", `{"file":"`+file+`","passphrase":"x","preview":true}`,
		map[string]string{"Authorization": "Bearer " + h.session()})
	if w.Code != 200 || !strings.Contains(w.Body.String(), strconv.Itoa(len(file))) {
		t.Fatalf("import: %d %s", w.Code, w.Body)
	}
}

func TestProblemKeepsItsStatus(t *testing.T) {
	h := newHarness(t)
	w := h.do("DELETE", "/api/connections/x", "{}", map[string]string{"Authorization": "Bearer " + h.session()})
	if w.Code != 404 || !strings.Contains(w.Body.String(), "no local connection") {
		t.Fatalf("problem: %d %s", w.Code, w.Body)
	}
}

func TestApplyUpdateNeedsASession(t *testing.T) {
	h := newHarness(t)
	if w := h.do("POST", "/api/machine/update", "", nil); w.Code != 401 {
		t.Fatalf("without a session: %d %s", w.Code, w.Body)
	}
	w := h.do("POST", "/api/machine/update", "{}", map[string]string{"Authorization": "Bearer " + h.session()})
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"restarting":true`) {
		t.Fatalf("update: %d %s", w.Code, w.Body)
	}
}

func TestSecurityHeaders(t *testing.T) {
	h := newHarness(t)
	w := h.do("GET", "/", "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "app.js") {
		t.Fatalf("index: %d", w.Code)
	}
	for k, want := range map[string]string{
		"Content-Security-Policy": "frame-ancestors 'none'",
		"X-Frame-Options":         "DENY",
		"X-Content-Type-Options":  "nosniff",
		"Referrer-Policy":         "no-referrer",
	} {
		if !strings.Contains(w.Header().Get(k), want) {
			t.Fatalf("%s is %q", k, w.Header().Get(k))
		}
	}
}

func TestImportChoicesReachTheNode(t *testing.T) {
	h := newHarness(t)
	w := h.do("POST", "/api/imports", `{"choices":[{"name":"mail","import":true,"personal":true}]}`,
		map[string]string{"Authorization": "Bearer " + h.session()})
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"import":"pending"`) || !strings.Contains(w.Body.String(), `"personal":true`) {
		t.Fatalf("imports: %d %s", w.Code, w.Body)
	}
}

func TestRecommendationsReachTheNode(t *testing.T) {
	h := newHarness(t)
	auth := map[string]string{"Authorization": "Bearer " + h.session()}
	if w := h.do("GET", "/api/recommendations", "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("without a session: %d", w.Code)
	}
	if w := h.do("GET", "/api/recommendations", "", auth); w.Code != 200 || !strings.Contains(w.Body.String(), `"id":"no-ai-tool"`) {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	if w := h.do("PUT", "/api/recommendations/dismiss", `{}`, auth); w.Code != http.StatusBadRequest {
		t.Fatalf("no id: %d %s", w.Code, w.Body)
	}
	w := h.do("PUT", "/api/recommendations/dismiss", `{"id":"no-ai-tool","dismissed":true}`, auth)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"dismissed":true`) {
		t.Fatalf("dismiss: %d %s", w.Code, w.Body)
	}
}

func TestClosingTheFirstRunSetupReachesTheNode(t *testing.T) {
	h := newHarness(t)
	w := h.do("PUT", "/api/first-run", `{"closed":true}`, map[string]string{"Authorization": "Bearer " + h.session()})
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"first_run_closed":true`) {
		t.Fatalf("close: %d %s", w.Code, w.Body)
	}
}

func TestMovingMaskingIntoEachSystemReachesTheNode(t *testing.T) {
	h := newHarness(t)
	w := h.do("POST", "/api/masking/each-system", "{}", map[string]string{"Authorization": "Bearer " + h.session(),
		"Content-Type": "application/json"})
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"connection":"crm"`) {
		t.Fatalf("each system: %d %s", w.Code, w.Body)
	}
}

func TestLocalModelSetupReachesTheNode(t *testing.T) {
	h := newHarness(t)
	auth := map[string]string{"Authorization": "Bearer " + h.session(), "Content-Type": "application/json"}
	for _, c := range []struct{ method, body, want string }{
		{"GET", "", `"running":true`},
		{"POST", `{"app":"ollama","choice":"gemma3-1b"}`, `"choice":"gemma3-1b","name":"","phase":"download"`},
		{"DELETE", "", `"phase":"cancelled"`},
	} {
		w := h.do(c.method, "/api/local-model/setup", c.body, auth)
		if w.Code != 200 || !strings.Contains(w.Body.String(), c.want) {
			t.Errorf("%s: %d %s", c.method, w.Code, w.Body)
		}
	}
}

func TestRecoverHandsTheKitToTheNodeAndWipesIt(t *testing.T) {
	h := newHarness(t)
	auth := map[string]string{"Authorization": "Bearer " + h.session()}
	// "good-kit" and "bad-kit" in base64, as the page sends them.
	w := h.do("POST", "/api/recover", `{"kit":"Z29vZC1raXQ="}`, auth)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"key_id":"key-1"`) {
		t.Fatalf("recover: %d %s", w.Code, w.Body)
	}
	if string(lastKit) != strings.Repeat("\x00", len("good-kit")) {
		t.Fatalf("the kit was not wiped: %q", lastKit)
	}
	w = h.do("POST", "/api/recover", `{"kit":"YmFkLWtpdA=="}`, auth)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "not your organisation's current kit") {
		t.Fatalf("wrong kit: %d %s", w.Code, w.Body)
	}
	w = h.do("POST", "/api/recover", `{"kit":"`+strings.Repeat("A", 2000)+`"}`, auth)
	if w.Code != 413 {
		t.Fatalf("long kit: %d %s", w.Code, w.Body)
	}
}

func TestNewRoutesNeedTheSessionAndJSON(t *testing.T) {
	h := newHarness(t)
	for _, r := range [][2]string{{"GET", "/api/connections/x"}, {"GET", "/api/activity"}, {"POST", "/api/activity/new"},
		{"POST", "/api/connections/test"}, {"POST", "/api/masking/preview"}, {"POST", "/api/connections/x/sample"},
		{"GET", "/api/sessions"}, {"DELETE", "/api/sessions"}, {"GET", "/api/sessions/abcdefgh"},
		{"POST", "/api/sessions/abcdefgh/text"}, {"DELETE", "/api/sessions/abcdefgh"}, {"PUT", "/api/reveal"},
		{"GET", "/api/approvals"}, {"GET", "/api/approvals/abcdefgh"}, {"POST", "/api/approvals/abcdefgh"}} {
		if w := h.do(r[0], r[1], "{}", nil); w.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s without a session: %d", r[0], r[1], w.Code)
		}
	}
	bearer := "Bearer " + h.session()
	for _, p := range []string{"/api/connections/test", "/api/masking/preview", "/api/connections/x/sample", "/api/sessions/abcdefgh/text",
		"/api/approvals/abcdefgh"} {
		if w := h.do("POST", p, "{}", map[string]string{"Authorization": bearer, "Content-Type": "text/plain"}); w.Code != http.StatusUnsupportedMediaType {
			t.Fatalf("%s as text/plain: %d", p, w.Code)
		}
	}
	// A session id that is not one never reaches the node.
	for _, p := range []string{"/api/sessions/ABCDEFGH", "/api/sessions/..%2f..%2fx", "/api/sessions/abc",
		"/api/approvals/ABCDEFGH", "/api/approvals/..%2f..%2fx"} {
		if w := h.do("GET", p, "", map[string]string{"Authorization": bearer}); w.Code != http.StatusNotFound {
			t.Fatalf("GET %s: %d", p, w.Code)
		}
	}
	json := map[string]string{"Authorization": bearer, "Content-Type": "application/json"}
	if w := h.do("POST", "/api/approvals/abcdefgh", `{"decision":"maybe"}`, json); w.Code != http.StatusBadRequest {
		t.Fatalf("a decision that is not one: %d", w.Code)
	}
}

func TestPageFilesAreAskedForOnce(t *testing.T) {
	h := newHarness(t)
	w := h.do("GET", "/", "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `src="/app/app.js"`) {
		t.Fatalf("/: %d %s", w.Code, w.Body)
	}
	for _, p := range []string{"/", "/app/app.js", "/app/app.css"} {
		w := h.do("GET", p, "", nil)
		tag := w.Header().Get("ETag")
		if w.Code != 200 || tag == "" || w.Header().Get("Cache-Control") != "no-cache" {
			t.Fatalf("%s: %d, ETag %q, Cache-Control %q", p, w.Code, tag, w.Header().Get("Cache-Control"))
		}
		if w := h.do("GET", p, "", map[string]string{"If-None-Match": tag}); w.Code != http.StatusNotModified || w.Body.Len() != 0 {
			t.Fatalf("%s again: %d with %d bytes", p, w.Code, w.Body.Len())
		}
	}
}

func TestPartsOfAnotherBuildAreNotServed(t *testing.T) {
	h := newHarness(t)
	mark := strings.TrimSpace(h.do("GET", "/app/build.txt", "", nil).Body.String())
	if mark == "" {
		t.Fatal("app/build.txt holds no mark")
	}
	for query, want := range map[string]int{"": 200, "?build=" + mark: 200, "?build=0123456789abcdef": 404} {
		if w := h.do("GET", "/app/settings.js"+query, "", nil); w.Code != want {
			t.Errorf("settings.js%s: %d, want %d", query, w.Code, want)
		}
	}
}

func TestPageFilesGetTheHeadersAndTheHostCheck(t *testing.T) {
	h := newHarness(t)
	port := fmt.Sprint(h.s.port)
	for _, p := range []string{"/", "/app/app.js", "/app/app.css", "/fonts/ibm-plex-sans-latin-400-normal.woff2"} {
		w := h.do("GET", p, "", nil)
		if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Security-Policy"), "script-src 'self'") {
			t.Fatalf("%s: %d %q", p, w.Code, w.Header().Get("Content-Security-Policy"))
		}
		if w := h.do("GET", p, "", map[string]string{"Host": "evil.example:" + port}); w.Code != http.StatusMisdirectedRequest {
			t.Fatalf("%s with a foreign host: %d", p, w.Code)
		}
	}
}

func TestPausingAIAccessWritesTheMarker(t *testing.T) {
	h := newHarness(t)
	dir := t.TempDir()
	h.s.stateDir = dir
	auth := map[string]string{"Authorization": "Bearer " + h.session()}
	w := h.do("PUT", "/api/pause", `{"paused":true}`, auth)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"paused":true`) || !statedir.Paused(dir) {
		t.Fatalf("pause: %d %s", w.Code, w.Body)
	}
	w = h.do("PUT", "/api/pause", `{"paused":false}`, auth)
	if w.Code != 200 || statedir.Paused(dir) {
		t.Fatalf("resume: %d %s", w.Code, w.Body)
	}
}

func (fakeOps) StartNewLog(_ context.Context, name string) (string, error) {
	return name + "-until-2026-01-02.log", nil
}

func TestStartingANewLogRequiresConfirmation(t *testing.T) {
	h := newHarness(t)
	auth := bearer(h.session())
	if w := h.do("POST", "/api/activity/new", `{"name":"activity"}`, auth); w.Code != 400 {
		t.Fatalf("without confirmation: %d %s", w.Code, w.Body)
	}
	if w := h.do("POST", "/api/activity/new", `{"name":"activity","confirm":true}`, auth); w.Code != 200 || !strings.Contains(w.Body.String(), "activity-until-2026-01-02.log") {
		t.Fatalf("with confirmation: %d %s", w.Code, w.Body)
	}
}
