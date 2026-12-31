// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/doing"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/suggest"

	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/health"
	"github.com/InCentru/incentru/internal/reveal"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/statedir"
	"rsc.io/qr"
)

//go:embed web
var web embed.FS

// maxKitBody is the largest body POST /api/recover reads: a kit is 69 characters, base64 in JSON.
const maxKitBody = 1 << 10

// maxOpenAPIBody is the largest body POST /api/openapi/summary reads.
const maxOpenAPIBody = 1 << 20

// maxImportBody is the largest body POST /api/data/import reads: a whole setup file.
const maxImportBody = 4 << 20

// importTimeout is how long bringing a setup file in may take, with the integrations it needs.
const importTimeout = 5 * time.Minute

// joinTimeout bounds joining an organisation, retries included.
const joinTimeout = 60 * time.Second

// pageFiles serves the page's files: the app's page at /, and the rest of web under its own path.
// Each answer carries the file's hash, so a browser that has the file already asks once and gets
// no body, and a new version of incentru never runs with an old version's files.
func pageFiles() http.Handler {
	static, _ := fs.Sub(web, "web")
	tags := map[string]string{}
	_ = fs.WalkDir(static, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(static, name)
		if err == nil {
			sum := sha256.Sum256(b)
			tags[name] = strconv.Quote(hex.EncodeToString(sum[:]))
		}
		return err
	})
	build, _ := fs.ReadFile(static, "app/build.txt")
	mark := strings.TrimSpace(string(build))
	files := http.FileServerFS(static)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "" {
			name = appPage
		}
		// A window opened before an update asks for the parts of its own build. A part of another one
		// does not fit the script it runs, so it gets none, and loads itself again.
		if asked := r.URL.Query().Get("build"); asked != "" && asked != mark {
			w.Header().Set("Cache-Control", "no-store")
			http.NotFound(w, r)
			return
		}
		if tag, ok := tags[name]; ok {
			w.Header().Set("ETag", tag)
			w.Header().Set("Cache-Control", "no-cache")
		}
		if name == appPage {
			http.ServeFileFS(w, r, static, appPage)
			return
		}
		files.ServeHTTP(w, r)
	})
}

// appPage is the app's page in web.
const appPage = "app/index.html"

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /", pageFiles())

	mux.HandleFunc("POST /api/session", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Token string `json:"token"`
		}
		if !decode(w, r, &in) {
			return
		}
		session, ok := s.exchange(in.Token)
		if !ok {
			fail(w, http.StatusForbidden, "This link was used already or has expired. Run `incentru` for a new one.")
			return
		}
		reply(w, map[string]string{"session": session})
	})
	// The launch key, from client.json, lets an incentru process on this machine get a new link
	// for the browser, or stop this Client.
	mux.HandleFunc("POST /api/link", func(w http.ResponseWriter, r *http.Request) {
		if !s.launcher(r) {
			fail(w, http.StatusUnauthorized, "This needs the link that opens the Client.")
			return
		}
		// The incentru app asks with {"app": true} for its window's link.
		var in struct {
			App bool `json:"app"`
		}
		if r.ContentLength != 0 && !decode(w, r, &in) {
			return
		}
		t, err := s.newLinkFor("", in.App)
		if err != nil {
			fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		reply(w, map[string]string{"url": s.linkURL(t)})
	})
	// The incentru app asks with the launch key what its menu shows and which notifications
	// to show, and approves a change from its menu or a notification.
	mux.HandleFunc("GET /api/app", func(w http.ResponseWriter, r *http.Request) {
		if !s.launcher(r) {
			fail(w, http.StatusUnauthorized, "This needs the link that opens the Client.")
			return
		}
		reply(w, s.appState(r.Context()))
	})
	mux.HandleFunc("POST /api/app/approve", func(w http.ResponseWriter, r *http.Request) {
		if !s.launcher(r) {
			fail(w, http.StatusUnauthorized, "This needs the link that opens the Client.")
			return
		}
		var in struct {
			ID string `json:"id"`
		}
		if !decode(w, r, &in) {
			return
		}
		if !approval.ValidID(in.ID) {
			fail(w, http.StatusBadRequest, "there is no such change")
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (ApprovalDetail, error) { return s.ops.DecideApproval(r.Context(), in.ID, true, "") }))
	})
	mux.HandleFunc("POST /api/stop", func(w http.ResponseWriter, r *http.Request) {
		if !s.launcher(r) {
			fail(w, http.StatusUnauthorized, "This needs the link that opens the Client.")
			return
		}
		reply(w, map[string]bool{"stopping": true})
		s.stopOnce.Do(func() { close(s.stop) })
	})
	mux.HandleFunc("GET /api/overview", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (Overview, error) {
			v, err := s.ops.Overview(r.Context())
			if err == nil {
				v.Waiting = s.waitingFor(r, v.ApprovalsPending)
			}
			return v, err
		}))
	})
	mux.HandleFunc("GET /api/guides", func(w http.ResponseWriter, r *http.Request) {
		reply(w, guides(r.Context()))
	})
	mux.HandleFunc("POST /api/recognise", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Address string `json:"address"`
		}
		if decode(w, r, &body) {
			answer(w, s, call(func() (Recognised, error) { return s.ops.Recognise(r.Context(), body.Address) }))
		}
	})
	mux.HandleFunc("GET /api/connectors", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() ([]ConnectorInfo, error) { return s.ops.Connectors(r.Context()) }))
	})
	mux.HandleFunc("GET /api/connectors/{key}/logo.svg", func(w http.ResponseWriter, r *http.Request) {
		connectors, err := s.ops.Connectors(r.Context())
		if err != nil {
			answer(w, s, result{err: err})
			return
		}
		i := slices.IndexFunc(connectors, func(c ConnectorInfo) bool { return c.Key == r.PathValue("key") })
		if i < 0 || len(connectors[i].LogoSVG) == 0 {
			fail(w, http.StatusNotFound, "There is no such logo.")
			return
		}
		writeLogo(w, connectors[i].LogoSVG)
	})
	mux.HandleFunc("GET /api/integrations/{key}/logo", func(w http.ResponseWriter, r *http.Request) {
		svg, err := s.ops.IntegrationLogo(r.Context(), r.PathValue("key"))
		if err != nil {
			answer(w, s, result{err: err})
			return
		}
		writeLogo(w, svg)
	})
	mux.HandleFunc("GET /api/integrations", func(w http.ResponseWriter, r *http.Request) {
		refresh := r.URL.Query().Get("refresh") == "1"
		answer(w, s, call(func() (IntegrationsView, error) { return s.ops.Integrations(r.Context(), refresh) }))
	})
	mux.HandleFunc("POST /api/integrations/install", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Key     string `json:"key"`
			Version string `json:"version"`
		}
		if !decode(w, r, &in) {
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (IntegrationResult, error) {
			return s.ops.InstallIntegration(r.Context(), in.Key, in.Version)
		}))
	})
	mux.HandleFunc("DELETE /api/integrations/{key}", func(w http.ResponseWriter, r *http.Request) {
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (IntegrationResult, error) { return s.ops.RemoveIntegration(r.Context(), r.PathValue("key")) }))
	})
	mux.HandleFunc("GET /api/connections", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() ([]ConnectionView, error) { return s.ops.Connections(r.Context()) }))
	})
	mux.HandleFunc("POST /api/connections", func(w http.ResponseWriter, r *http.Request) {
		var edit ConnectionEdit
		if !decode(w, r, &edit) {
			return
		}
		edit.New, edit.TellDown = true, true
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (ConnectionView, error) {
			handle := edit.SignIn
			if err := s.applySignIn(&edit, signInBy(r)); err != nil {
				return ConnectionView{}, err
			}
			v, err := s.ops.SaveConnection(r.Context(), edit)
			if err == nil {
				s.forgetSignIn(handle, edit.Connector)
			}
			return v, err
		}))
	})
	mux.HandleFunc("PUT /api/connections/{name}", func(w http.ResponseWriter, r *http.Request) {
		var edit ConnectionEdit
		if !decode(w, r, &edit) {
			return
		}
		edit.Name, edit.New, edit.Connector = r.PathValue("name"), false, ""
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (ConnectionView, error) {
			handle := edit.SignIn
			if err := s.applySignIn(&edit, signInBy(r)); err != nil {
				return ConnectionView{}, err
			}
			v, err := s.ops.SaveConnection(r.Context(), edit)
			if err == nil {
				s.forgetSignIn(handle, edit.Connector)
			}
			return v, err
		}))
	})
	mux.HandleFunc("POST /api/sign-in/start", func(w http.ResponseWriter, r *http.Request) {
		var start SignInStart
		if !decode(w, r, &start) {
			return
		}
		answer(w, s, call(func() (SignInStarted, error) {
			setup, err := s.ops.SignInSetup(r.Context(), start)
			if err != nil {
				return SignInStarted{}, err
			}
			back := r.Host
			if fromApp(r) {
				// A paired app's own address, which the browser comes back to.
				back = r.Header.Get(signInHostHeader)
			}
			return s.startSignIn(r.Context(), setup, back, signInBy(r))
		}))
	})
	mux.HandleFunc("POST /api/sign-in/finish", func(w http.ResponseWriter, r *http.Request) {
		var f SignInFinish
		if !decode(w, r, &f) {
			return
		}
		if !fromApp(r) {
			// What a site sent back to this computer never comes from the page. A paired app
			// adds it itself (proxy).
			f.SiteAnswer = s.takeSiteAnswer(f.State, "")
		}
		answer(w, s, call(func() (SignedIn, error) { return s.finishSignIn(r.Context(), f, signInBy(r)) }))
	})
	mux.HandleFunc("GET "+signedInPath, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		s.noteSignInBack(q)
		if q.Has("password") {
			// A WordPress site puts the password in this address. With no content to show, the
			// browser stays on the site's page and writes the address nowhere: neither to its
			// history nor to its cache.
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		http.ServeFileFS(w, r, web, "web/signed-in.html")
	})
	// What the system's sign-in sent back, for a page that cannot hear the sign-in tab: the
	// incentru app's window, whose sign-in opens in the browser.
	mux.HandleFunc("GET /api/sign-in/{state}", func(w http.ResponseWriter, r *http.Request) {
		b, ok := s.signInBackFor(r.PathValue("state"))
		if !ok {
			reply(w, map[string]bool{"waiting": true})
			return
		}
		reply(w, b)
	})
	mux.HandleFunc("DELETE /api/connections/{name}", func(w http.ResponseWriter, r *http.Request) {
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (map[string]bool, error) {
			return map[string]bool{"removed": true}, s.ops.RemoveConnection(r.Context(), r.PathValue("name"))
		}))
	})
	mux.HandleFunc("POST /api/connections/{name}/test", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (TestResult, error) { return s.ops.TestConnection(r.Context(), r.PathValue("name")) }))
	})
	s.indexRoutes(mux)
	mux.HandleFunc("GET /api/doing", func(w http.ResponseWriter, r *http.Request) {
		// A page that waits for a change does not keep the Client from closing.
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		defer context.AfterFunc(s.closing, cancel)()
		answer(w, s, call(func() (doing.View, error) { return s.ops.Doing(ctx, r.URL.Query().Get("after")) }))
	})
	mux.HandleFunc("POST /api/doing/stop", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID string `json:"id"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (map[string]bool, error) {
			err := s.ops.StopDoing(r.Context(), in.ID)
			return map[string]bool{"stopped": err == nil}, err
		}))
	})
	s.peopleAccessRoutes(mux)
	s.reviewRoutes(mux)
	s.checkUpRoutes(mux)
	s.besideRoutes(mux)
	s.updateRoutes(mux)
	s.taskRoutes(mux)
	s.listRoutes(mux)
	s.clientRoutes(mux)
	s.ownTaskRoutes(mux)
	s.offerRoutes(mux)
	s.ownActionRoutes(mux)
	s.routineRoutes(mux)
	s.jobRoutes(mux)
	s.usageRoutes(mux)
	s.copyRoutes(mux)
	s.fileRoutes(mux)
	s.scriptRoutes(mux)
	s.clipRoutes(mux)
	s.serverRoutes(mux)
	mux.HandleFunc("GET /api/connections/{name}", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (ConnectionDetail, error) { return s.ops.Connection(r.Context(), r.PathValue("name")) }))
	})
	mux.HandleFunc("POST /api/connections/test", func(w http.ResponseWriter, r *http.Request) {
		var edit ConnectionEdit
		if !decode(w, r, &edit) {
			return
		}
		edit.New = true
		answer(w, s, call(func() (TestResult, error) {
			if err := s.applySignIn(&edit, signInBy(r)); err != nil {
				return TestResult{}, err
			}
			return s.ops.TestDraft(r.Context(), edit)
		}))
	})
	mux.HandleFunc("POST /api/masking/preview", func(w http.ResponseWriter, r *http.Request) {
		var edit MaskingEdit
		if !decode(w, r, &edit) {
			return
		}
		answer(w, s, call(func() (Preview, error) { return s.ops.MaskingPreview(r.Context(), edit) }))
	})
	mux.HandleFunc("POST /api/connections/{name}/sample", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Action string `json:"action"`
		}
		if !decode(w, r, &req) {
			return
		}
		answer(w, s, call(func() (SampleView, error) { return s.ops.Sample(r.Context(), r.PathValue("name"), req.Action) }))
	})
	mux.HandleFunc("GET /api/activity", func(w http.ResponseWriter, r *http.Request) {
		days := 1
		if v := r.URL.Query().Get("days"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 90 {
				fail(w, http.StatusBadRequest, "Days must be between 1 and 90.")
				return
			}
			days = n
		}
		answer(w, s, call(func() (ActivityView, error) { return s.ops.Activity(r.Context(), days) }))
	})
	mux.HandleFunc("POST /api/activity/new", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Name    string `json:"name"`
			Confirm bool   `json:"confirm"`
		}
		if !decode(w, r, &req) {
			return
		}
		if !req.Confirm {
			fail(w, http.StatusBadRequest, "Confirm that you want to start a new log.")
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (string, error) { return s.ops.StartNewLog(r.Context(), req.Name) }))
	})
	mux.HandleFunc("GET /api/suggestions", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() ([]suggest.Entry, error) {
			return s.ops.Suggestions(r.Context(), r.URL.Query().Get("connection"))
		}))
	})
	mux.HandleFunc("POST /api/suggestions", func(w http.ResponseWriter, r *http.Request) {
		var a SuggestionAnswer
		if !decode(w, r, &a) {
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (string, error) { return "", s.ops.AnswerSuggestion(r.Context(), a) }))
	})
	mux.HandleFunc("GET /api/masking", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (MaskingView, error) { return s.ops.Masking(r.Context()) }))
	})
	mux.HandleFunc("PUT /api/masking", func(w http.ResponseWriter, r *http.Request) {
		var edit MaskingEdit
		if !decode(w, r, &edit) {
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (MaskingView, error) { return s.ops.SetMasking(r.Context(), edit) }))
	})
	mux.HandleFunc("POST /api/masking/field", func(w http.ResponseWriter, r *http.Request) {
		var c FieldCorrection
		if !decode(w, r, &c) {
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (MaskingView, error) { return s.ops.CorrectField(r.Context(), c) }))
	})
	mux.HandleFunc("POST /api/masking/each-system", func(w http.ResponseWriter, r *http.Request) {
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (MaskingView, error) { return s.ops.MaskingEachSystem(r.Context()) }))
	})
	mux.HandleFunc("GET /api/mcp", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (MCPConfig, error) { return s.ops.MCPConfig(r.Context()) }))
	})
	mux.HandleFunc("GET /api/workflows", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (WorkflowsView, error) { return s.ops.Workflows(r.Context()) }))
	})
	mux.HandleFunc("PUT /api/workflows", func(w http.ResponseWriter, r *http.Request) {
		var edit WorkflowsEdit
		if !decode(w, r, &edit) {
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (WorkflowsView, error) { return s.ops.SetWorkflows(r.Context(), edit) }))
	})
	mux.HandleFunc("DELETE /api/workflows", func(w http.ResponseWriter, r *http.Request) {
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (map[string]bool, error) {
			return map[string]bool{"removed": true}, s.ops.RemoveWorkflows(r.Context())
		}))
	})
	mux.HandleFunc("GET /api/local-model", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (LocalModelView, error) { return s.ops.LocalModel(r.Context()) }))
	})
	mux.HandleFunc("PUT /api/local-model", func(w http.ResponseWriter, r *http.Request) {
		var edit LocalModelEdit
		if !decode(w, r, &edit) {
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (LocalModelView, error) { return s.ops.SetLocalModel(r.Context(), edit) }))
	})
	mux.HandleFunc("GET /api/local-model/setup", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (LocalModelSetupView, error) { return s.ops.LocalModelSetup(r.Context()) }))
	})
	mux.HandleFunc("POST /api/local-model/setup", func(w http.ResponseWriter, r *http.Request) {
		var edit LocalModelSetupEdit
		if !decode(w, r, &edit) {
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (LocalModelSetupView, error) { return s.ops.StartLocalModelSetup(r.Context(), edit) }))
	})
	mux.HandleFunc("DELETE /api/local-model/setup", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (LocalModelSetupView, error) { return s.ops.CancelLocalModelSetup(r.Context()) }))
	})
	mux.HandleFunc("POST /api/join", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			TellSystems bool   `json:"tell_systems"`
			SetupKey    string `json:"setup_key"`
			Name        string `json:"name"`
		}
		if !decode(w, r, &in) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), joinTimeout)
		defer cancel()
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (JoinResult, error) { return s.ops.Join(ctx, in.SetupKey, in.Name, in.TellSystems) }))
	})
	mux.HandleFunc("POST /api/recover", func(w http.ResponseWriter, r *http.Request) {
		kit, ok := readKit(w, r)
		defer secrets.Wipe(kit)
		if !ok {
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (map[string]string, error) {
			keyID, err := s.ops.Recover(r.Context(), kit)
			return map[string]string{"key_id": keyID}, err
		}))
	})
	mux.HandleFunc("POST /api/imports", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Choices []ImportChoice `json:"choices"`
		}
		if !decode(w, r, &in) {
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() ([]ConnectionView, error) { return s.ops.ChooseImports(r.Context(), in.Choices) }))
	})
	mux.HandleFunc("GET /api/sessions", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (SessionsView, error) { return s.ops.Sessions(r.Context()) }))
	})
	mux.HandleFunc("DELETE /api/sessions", func(w http.ResponseWriter, r *http.Request) {
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (ClearedSessions, error) { return s.ops.ClearSessions(r.Context(), "") }))
	})
	mux.HandleFunc("GET /api/oversight", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (OversightView, error) { return s.ops.Oversight(r.Context()) }))
	})
	mux.HandleFunc("POST /api/oversight/shown", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Terms string `json:"terms"`
		}
		if !decode(w, r, &in) {
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (OversightView, error) {
			if err := s.ops.OversightShown(r.Context(), in.Terms); err != nil {
				return OversightView{}, err
			}
			return s.ops.Oversight(r.Context())
		}))
	})
	mux.HandleFunc("GET /api/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := sessionID(w, r)
		if !ok {
			return
		}
		answer(w, s, call(func() (SessionDetail, error) { return s.ops.Session(r.Context(), id) }))
	})
	mux.HandleFunc("GET /api/sessions/{id}/fields", func(w http.ResponseWriter, r *http.Request) {
		id, ok := sessionID(w, r)
		if !ok {
			return
		}
		answer(w, s, call(func() (SessionFields, error) { return s.ops.SessionFields(r.Context(), id) }))
	})
	mux.HandleFunc("GET /api/sessions/{id}/chat", func(w http.ResponseWriter, r *http.Request) {
		id, ok := sessionID(w, r)
		if !ok {
			return
		}
		answer(w, s, call(func() (SessionChat, error) { return s.ops.SessionChat(r.Context(), id) }))
	})
	mux.HandleFunc("POST /api/sessions/{id}/text", func(w http.ResponseWriter, r *http.Request) {
		id, ok := sessionID(w, r)
		if !ok {
			return
		}
		var in struct {
			Text string `json:"text"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (RevealedText, error) { return s.ops.RevealText(r.Context(), id, in.Text) }))
	})
	mux.HandleFunc("DELETE /api/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := sessionID(w, r)
		if !ok {
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (ClearedSessions, error) { return s.ops.ClearSessions(r.Context(), id) }))
	})
	mux.HandleFunc("GET /api/approvals", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (ApprovalsView, error) {
			if r.URL.Query().Get("names") == "1" {
				return s.ops.ApprovalsNamed(r.Context())
			}
			return s.ops.Approvals(r.Context())
		}))
	})
	mux.HandleFunc("GET /api/approvals/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := approvalID(w, r)
		if !ok {
			return
		}
		answer(w, s, call(func() (ApprovalDetail, error) {
			d, err := s.ops.Approval(r.Context(), id)
			if scope := requestScope(r); scope == ScopeApprovals || scope == ScopeDeviceApprovals {
				d.Story, d.Field = nil, nil // these see the change alone
			}
			return d, err
		}))
	})
	mux.HandleFunc("POST /api/approvals/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := approvalID(w, r)
		if !ok {
			return
		}
		var in struct {
			Decision string `json:"decision"`
			Reason   string `json:"reason"`
			Tell     bool   `json:"tell"`
		}
		if !decode(w, r, &in) {
			return
		}
		if in.Decision != "approve" && in.Decision != "reject" {
			fail(w, http.StatusBadRequest, `the decision is "approve" or "reject"`)
			return
		}
		if in.Tell && (in.Decision != "reject" || strings.TrimSpace(in.Reason) == "") {
			fail(w, http.StatusBadRequest, "write what to tell the AI tool, and don't approve the change")
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (ApprovalDetail, error) {
			return s.decide(r.Context(), id, in.Decision == "approve", in.Reason, in.Tell)
		}))
	})
	// Several changes at once: each is decided on its own, and the answer says how each went.
	mux.HandleFunc("POST /api/approvals/decide", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			IDs      []string `json:"ids"`
			Decision string   `json:"decision"`
			Reason   string   `json:"reason"`
			Tell     bool     `json:"tell"`
		}
		if !decode(w, r, &in) {
			return
		}
		if in.Decision != "approve" && in.Decision != "reject" {
			fail(w, http.StatusBadRequest, `the decision is "approve" or "reject"`)
			return
		}
		if in.Tell && (in.Decision != "reject" || strings.TrimSpace(in.Reason) == "") {
			fail(w, http.StatusBadRequest, "write what to tell the AI tool, and don't approve the change")
			return
		}
		if len(in.IDs) == 0 || len(in.IDs) > maxDecide {
			fail(w, http.StatusBadRequest, fmt.Sprintf("choose between 1 and %d changes", maxDecide))
			return
		}
		out := struct {
			Results []ApprovalDecision `json:"results"`
		}{Results: []ApprovalDecision{}}
		s.write.Lock()
		defer s.write.Unlock()
		for _, id := range in.IDs {
			res := ApprovalDecision{ID: id}
			if !approval.ValidID(id) {
				res.Error = "there is no such change"
				out.Results = append(out.Results, res)
				continue
			}
			d, err := s.decide(r.Context(), id, in.Decision == "approve", in.Reason, in.Tell)
			var p *Problem
			switch {
			case err == nil:
				res.State, res.Routine = d.State, d.Routine
			case errors.As(err, &p):
				res.Error = p.In(i18n.From(r.Context()))
			default:
				s.log.Warn("a change could not be decided", "error", err)
				res.Error = "it could not be decided: " + err.Error()
			}
			out.Results = append(out.Results, res)
		}
		reply(w, out)
	})
	mux.HandleFunc("PUT /api/reveal", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			KeepHours *int `json:"keep_hours"`
		}
		if !decode(w, r, &in) {
			return
		}
		if in.KeepHours == nil {
			fail(w, http.StatusBadRequest, "say how many hours to keep AI sessions (keep_hours)")
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (SessionsView, error) { return s.ops.SetReveal(r.Context(), *in.KeepHours) }))
	})
	mux.HandleFunc("PUT /api/reveal/chats", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Source string `json:"source"`
			On     *bool  `json:"on"`
		}
		if !decode(w, r, &in) {
			return
		}
		if in.Source == "" || in.On == nil {
			fail(w, http.StatusBadRequest, "say which AI tool's chats (source) and whether to read them (on)")
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (SessionsView, error) { return s.ops.SetChats(r.Context(), in.Source, *in.On) }))
	})
	mux.HandleFunc("GET /api/demo", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (DemoView, error) { return s.ops.Demo(r.Context()) }))
	})
	mux.HandleFunc("POST /api/demo/start", func(w http.ResponseWriter, r *http.Request) {
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (DemoView, error) { return s.ops.StartDemo(r.Context()) }))
	})
	mux.HandleFunc("POST /api/demo/stop", func(w http.ResponseWriter, r *http.Request) {
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (DemoView, error) { return s.ops.StopDemo(r.Context()) }))
	})
	mux.HandleFunc("DELETE /api/demo", func(w http.ResponseWriter, r *http.Request) {
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (DemoView, error) { return s.ops.RemoveDemo(r.Context()) }))
	})
	mux.HandleFunc("POST /api/mcp/setup", func(w http.ResponseWriter, r *http.Request) {
		var in ToolSetup
		if !decode(w, r, &in) {
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (ToolSetupResult, error) { return s.ops.SetUpTool(r.Context(), in) }))
	})
	mux.HandleFunc("GET /api/recommendations", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (RecommendationsView, error) { return s.ops.Recommendations(r.Context()) }))
	})
	mux.HandleFunc("PUT /api/recommendations/dismiss", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID        string `json:"id"`
			Dismissed bool   `json:"dismissed"`
		}
		if !decode(w, r, &in) {
			return
		}
		if in.ID == "" {
			fail(w, http.StatusBadRequest, "say which recommendation (id)")
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (RecommendationsView, error) {
			return s.ops.DismissRecommendation(r.Context(), in.ID, in.Dismissed)
		}))
	})
	mux.HandleFunc("PUT /api/first-run", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Closed bool `json:"closed"`
		}
		if !decode(w, r, &in) {
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (Overview, error) { return s.ops.SetFirstRun(r.Context(), in.Closed) }))
	})
	mux.HandleFunc("GET /api/machine", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (MachineView, error) { return s.ops.Machine(r.Context()) }))
	})
	mux.HandleFunc("POST /api/machine/check-update", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (UpdateCheck, error) { return s.ops.CheckUpdate(r.Context()) }))
	})
	mux.HandleFunc("PUT /api/machine/update-check", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			On bool `json:"on"`
		}
		if !decode(w, r, &in) {
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (MachineView, error) { return s.ops.SetUpdateCheck(r.Context(), in.On) }))
	})
	// The download can take minutes, so it does not hold the write lock; ApplyUpdate runs one at
	// a time by itself.
	mux.HandleFunc("POST /api/machine/update", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (UpdateResult, error) { return s.ops.ApplyUpdate(r.Context()) }))
	})
	mux.HandleFunc("PUT /api/settings/history", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			KeepDays *int   `json:"keep_days"`
			MaxMB    *int64 `json:"max_mb"`
		}
		if !decode(w, r, &in) {
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (MachineView, error) { return s.ops.SetHistory(r.Context(), in.KeepDays, in.MaxMB) }))
	})
	// Pausing AI access keeps AI tools from calling any action until the owner resumes it; the
	// marker is a file in the state directory, which `incentru mcp` checks on every call.
	mux.HandleFunc("PUT /api/pause", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Paused bool `json:"paused"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (PauseState, error) {
			if s.stateDir == "" {
				return PauseState{}, Problemf(http.StatusConflict, "This Client keeps nothing on this computer, so it can't pause AI access.")
			}
			if err := statedir.SetPaused(s.stateDir, in.Paused); err != nil {
				return PauseState{}, err
			}
			return PauseState{Paused: statedir.Paused(s.stateDir)}, nil
		}))
	})
	mux.HandleFunc("PUT /api/machine/background", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			On bool `json:"on"`
		}
		if !decode(w, r, &in) {
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (BackgroundResult, error) { return s.ops.SetBackground(r.Context(), in.On) }))
	})
	// The other address takes effect at once and is saved for the Client's next start.
	mux.HandleFunc("PUT /api/machine/address", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Host string `json:"host"`
		}
		if !decode(w, r, &in) {
			return
		}
		host := strings.TrimSpace(in.Host)
		s.write.Lock()
		defer s.write.Unlock()
		before := s.Host()
		if err := s.SetHost(host); err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := s.ops.SetClientHost(r.Context(), host); err != nil {
			_ = s.SetHost(before)
			answer(w, s, call(func() (MachineView, error) { return MachineView{}, err }))
			return
		}
		answer(w, s, call(func() (MachineView, error) { return s.ops.Machine(r.Context()) }))
	})
	// The addresses offered for the other address, and how many devices may approve changes.
	mux.HandleFunc("GET /api/machine/addresses", func(w http.ResponseWriter, r *http.Request) {
		reply(w, AddressesView{
			Addresses:       PrivateAddresses(),
			Current:         s.Host(),
			ApprovalDevices: s.countSessions(ScopeApprovals),
		})
	})
	// A link for another device, for every right or, with {"scope":"approvals"}, for approving
	// changes only. The QR code holds the same link, for a phone's camera.
	mux.HandleFunc("POST /api/machine/address/link", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Scope string `json:"scope"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil && !errors.Is(err, io.EOF) {
			fail(w, http.StatusBadRequest, "The request could not be read.")
			return
		}
		if in.Scope != "" && in.Scope != ScopeApprovals {
			fail(w, http.StatusBadRequest, `the scope is "approvals" or none`)
			return
		}
		link, err := s.HostLink(in.Scope)
		switch {
		case err != nil:
			fail(w, http.StatusInternalServerError, err.Error())
		case link == "":
			fail(w, http.StatusConflict, "The Client listens on this computer only. Set an address first.")
		default:
			code, err := qrDataURL(link)
			if err != nil {
				fail(w, http.StatusInternalServerError, err.Error())
				return
			}
			reply(w, HostLinkView{URL: link, QR: code, Scope: in.Scope})
		}
	})
	// Signs out every device that may only approve changes; the browsers with every right stay.
	mux.HandleFunc("DELETE /api/machine/address/sessions", func(w http.ResponseWriter, r *http.Request) {
		scope := r.URL.Query().Get("scope")
		if scope != ScopeApprovals {
			fail(w, http.StatusBadRequest, `say which devices to sign out: scope=approvals`)
			return
		}
		reply(w, map[string]int{"signed_out": s.endSessions(scope)})
	})
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (health.View, error) { return s.learnProblems(s.ops.Health(r.Context(), s.healthLocal(), false)) }))
	})
	mux.HandleFunc("POST /api/health/check", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (health.View, error) { return s.learnProblems(s.ops.Health(r.Context(), s.healthLocal(), true)) }))
	})
	// Turning AI access back on and listening on the other address again are the server's
	// own; every other fix is the node's.
	mux.HandleFunc("POST /api/health/fix", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Action  string `json:"action"`
			Subject string `json:"subject"`
		}
		if !decode(w, r, &in) {
			return
		}
		// A paired app may not set up AI tools or this machine's other address: those act on
		// the server machine itself, as the routes deviceDenied lists do.
		if fromApp(r) {
			switch in.Action {
			case health.ActionSetUpAI, health.ActionUpdateAITool, health.ActionRetryPhone:
				fail(w, http.StatusForbidden, "Do this on the server itself.")
				return
			}
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (health.View, error) {
			switch in.Action {
			case health.ActionResume:
				if s.stateDir == "" {
					return health.View{}, Problemf(http.StatusConflict, "This Client keeps nothing on this computer, so AI access can't be paused or resumed here.")
				}
				if err := statedir.SetPaused(s.stateDir, false); err != nil {
					return health.View{}, err
				}
				v, err := s.learnProblems(s.ops.Health(r.Context(), s.healthLocal(), false))
				v.Message = i18n.Tc(r.Context(), "AI access is on again.")
				return v, err
			case health.ActionRetryPhone:
				host, broken := s.HostProblem()
				if broken {
					if err := s.SetHost(host); err != nil {
						return health.View{}, Problemf(http.StatusConflict, "Phone access is still off: another program on this computer is using the address it needs.")
					}
				}
				v, err := s.learnProblems(s.ops.Health(r.Context(), s.healthLocal(), false))
				v.Message = i18n.Tc(r.Context(), "Phone access is on again.")
				return v, err
			default:
				return s.learnProblems(s.ops.FixHealth(r.Context(), s.healthLocal(), in.Action, in.Subject))
			}
		}))
	})
	mux.HandleFunc("GET /api/health/diagnostics", func(w http.ResponseWriter, r *http.Request) {
		out, err := s.ops.Diagnostics(r.Context(), s.healthLocal())
		if err != nil {
			answer(w, s, call(func() (struct{}, error) { return struct{}{}, err }))
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="incentru-diagnostics-`+s.now().Format("20060102")+`.txt"`)
		w.Write(out)
	})
	mux.HandleFunc("GET /api/data", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (DataView, error) { return s.ops.Data(r.Context()) }))
	})
	mux.HandleFunc("POST /api/data/export", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Passphrase string `json:"passphrase"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (SetupFile, error) { return s.ops.ExportSetup(r.Context(), in.Passphrase) }))
	})
	mux.HandleFunc("POST /api/data/import", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			File       string `json:"file"`
			Passphrase string `json:"passphrase"`
			Preview    bool   `json:"preview"`
			RoutinesOn bool   `json:"routines_on"`
		}
		if !decode(w, r, &in) {
			return
		}
		if !in.Preview {
			// Integrations may have to come from the marketplace.
			_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(importTimeout))
			s.write.Lock()
			defer s.write.Unlock()
		}
		answer(w, s, call(func() (ImportResult, error) {
			return s.ops.ImportSetup(r.Context(), in.File, in.Passphrase, in.Preview, in.RoutinesOn)
		}))
	})
	mux.HandleFunc("POST /api/data/delete", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Confirm bool `json:"confirm"`
		}
		if !decode(w, r, &in) {
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (Overview, error) {
			v, err := s.ops.DeleteEverything(r.Context(), in.Confirm)
			if err == nil {
				// Phones signed in to approve changes go with the rest.
				s.endSessions(ScopeApprovals)
			}
			return v, err
		}))
	})
	mux.HandleFunc("GET /api/data/activity", func(w http.ResponseWriter, r *http.Request) {
		out, err := s.ops.ActivityCopy(r.Context())
		if err != nil {
			answer(w, s, call(func() (struct{}, error) { return struct{}{}, err }))
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="incentru-activity-`+s.now().Format("20060102")+`.log"`)
		w.Write(out)
	})
	// What the session that asks may do: "" for everything, "approvals" for approving changes.
	mux.HandleFunc("GET /api/me", func(w http.ResponseWriter, r *http.Request) {
		v := MeView{Scope: requestScope(r), Language: s.ops.Language(r.Context())}
		if x := rightsOf(r); x.Rules {
			v.Rules, v.Person, v.Manages, v.Here = true, x.Name, x.Manages, x.Here
			v.Named = x.Person != ""
		}
		reply(w, v)
	})
	// A language's translations, for the page to load before it shows anything. They are the
	// same for everyone, so they need no session.
	mux.HandleFunc("GET /i18n/{file}", func(w http.ResponseWriter, r *http.Request) {
		lang, ok := strings.CutSuffix(r.PathValue("file"), ".json")
		b, found := i18n.Catalog(lang)
		if !ok || !found {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(b)
	})
	// The language the Client speaks: "" follows the computer, or one of i18n.Supported.
	mux.HandleFunc("PUT /api/settings/language", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Language string `json:"language"`
		}
		if !decode(w, r, &in) {
			return
		}
		if in.Language != "" && !i18n.IsSupported(in.Language) {
			fail(w, http.StatusBadRequest, "The Client can't show that language yet.")
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		if err := s.ops.SetLanguage(r.Context(), in.Language); err != nil {
			answer(w, s, call(func() (MeView, error) { return MeView{}, err }))
			return
		}
		reply(w, MeView{Scope: requestScope(r), Language: in.Language})
	})
	mux.HandleFunc("GET /api/locks", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (LocksView, error) { return s.ops.Locks(r.Context()) }))
	})
	mux.HandleFunc("PUT /api/locks", func(w http.ResponseWriter, r *http.Request) {
		var in UserLocks
		if !decode(w, r, &in) {
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (LocksView, error) { return s.ops.SetLocks(r.Context(), in) }))
	})
	mux.HandleFunc("POST /api/locks/try", func(w http.ResponseWriter, r *http.Request) {
		var in TryRequest
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (TrialView, error) { return s.ops.TryLocks(r.Context(), in) }))
	})
	mux.HandleFunc("GET /api/locks/trial", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (TrialView, error) { return s.ops.LockTrial(r.Context()) }))
	})
	mux.HandleFunc("PUT /api/locks/trial", func(w http.ResponseWriter, r *http.Request) {
		var in UserLocks
		if !decode(w, r, &in) {
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (TrialView, error) { return s.ops.StartLockTrial(r.Context(), in) }))
	})
	mux.HandleFunc("DELETE /api/locks/trial", func(w http.ResponseWriter, r *http.Request) {
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (LocksView, error) { return s.ops.EndLockTrial(r.Context(), false) }))
	})
	mux.HandleFunc("POST /api/locks/trial/turn-on", func(w http.ResponseWriter, r *http.Request) {
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (LocksView, error) { return s.ops.EndLockTrial(r.Context(), true) }))
	})
	mux.HandleFunc("POST /api/openapi/summary", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Document string `json:"document"`
		}
		if !decode(w, r, &in) {
			return
		}
		answer(w, s, call(func() (map[string]any, error) {
			text, fields, err := s.ops.OpenAPISummary(r.Context(), []byte(in.Document))
			credentials := []FieldClass{}
			for _, f := range fields {
				if f.Class == "credential" {
					credentials = append(credentials, f)
				}
			}
			return map[string]any{"description": text, "credentials": credentials, "fields": fields}, err
		}))
	})
	mux.HandleFunc("POST /api/preflight", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			SetupKey      string `json:"setup_key"`
			ManagementURL string `json:"management_url"`
		}
		if !decode(w, r, &in) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), joinTimeout)
		defer cancel()
		answer(w, s, call(func() (PreflightReport, error) { return s.ops.Preflight(ctx, in.SetupKey, in.ManagementURL) }))
	})
	mux.HandleFunc("POST /api/trust", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Fingerprint string `json:"fingerprint"`
		}
		if !decode(w, r, &in) {
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (map[string]string, error) {
			code, err := s.ops.Trust(r.Context(), in.Fingerprint)
			return map[string]string{"code": code}, err
		}))
	})
	mux.HandleFunc("GET /api/node", func(w http.ResponseWriter, r *http.Request) {
		answer(w, s, call(func() (NodeView, error) { return s.ops.Node(r.Context()) }))
	})
	mux.HandleFunc("PUT /api/node", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			On bool `json:"on"`
		}
		if !decode(w, r, &in) {
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (NodeView, error) { return s.ops.SetNode(r.Context(), in.On) }))
	})
	mux.HandleFunc("PUT /api/node/systems", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			On bool `json:"on"`
		}
		if !decode(w, r, &in) {
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (NodeView, error) { return s.ops.SetNodeSystems(r.Context(), in.On) }))
	})
	mux.HandleFunc("POST /api/leave", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Confirm string `json:"confirm"`
		}
		if !decode(w, r, &in) {
			return
		}
		s.write.Lock()
		defer s.write.Unlock()
		answer(w, s, call(func() (Overview, error) { return s.ops.Leave(r.Context(), in.Confirm) }))
	})
	return mux
}

// sessionID is the route's AI session id, checked before it reaches a path.
func sessionID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !reveal.ValidID(id) {
		fail(w, http.StatusNotFound, "There is no such AI session.")
		return "", false
	}
	return id, true
}

// maxDecide is how many changes one request decides at most.
const maxDecide = 50

// approvalID is the route's change id, checked before it reaches a path.
func approvalID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !approval.ValidID(id) {
		fail(w, http.StatusNotFound, "There is no such change.")
		return "", false
	}
	return id, true
}

type result struct {
	value any
	err   error
}

func call[T any](f func() (T, error)) result {
	v, err := f()
	return result{v, err}
}

// answer writes a call's value, or its error: a Problem as it is, anything else as a 500.
func answer(w http.ResponseWriter, s *Server, r result) {
	if r.err == nil {
		reply(w, r.value)
		return
	}
	var p *Problem
	if errors.As(r.err, &p) {
		failWith(w, p.Status, p.In(writerLang(w)), p.Detail, p.ByHand)
		return
	}
	s.log.Warn("a Client request failed", "error", r.err)
	failDetail(w, http.StatusInternalServerError, "Something went wrong. Try again.", r.err.Error())
}

// decode reads a JSON body into v, answering a bad one itself.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			fail(w, http.StatusRequestEntityTooLarge, "The request is too large.")
			return false
		}
		fail(w, http.StatusBadRequest, "The request could not be read.")
		return false
	}
	return true
}

// readKit reads {"kit": "<base64>"} into a buffer it wipes, and returns the kit as bytes for the
// caller to wipe. The kit never becomes a string, so it can be wiped once the node has it.
func readKit(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	body := make([]byte, maxKitBody)
	defer secrets.Wipe(body)
	n, err := io.ReadFull(r.Body, body)
	switch {
	case err == nil:
		fail(w, http.StatusRequestEntityTooLarge, "That is too long for a recovery kit.")
		return nil, false
	case !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF):
		fail(w, http.StatusBadRequest, "The request could not be read.")
		return nil, false
	}
	var in struct {
		Kit []byte `json:"kit"`
	}
	if err := json.Unmarshal(body[:n], &in); err != nil {
		secrets.Wipe(in.Kit)
		fail(w, http.StatusBadRequest, "The request could not be read.")
		return nil, false
	}
	if len(in.Kit) == 0 {
		fail(w, http.StatusBadRequest, "Type the recovery kit.")
		return nil, false
	}
	return in.Kit, true
}

// healthLocal is what Health needs to know about this server.
func (s *Server) healthLocal() HealthLocal {
	want, broken := s.HostProblem()
	return HealthLocal{Port: s.port, PhoneSet: want != "", PhoneOn: want != "" && !broken}
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, message string) {
	failDetail(w, status, message, "")
}

// failDetail is fail with the technical cause, when there is one, in "detail".
func failDetail(w http.ResponseWriter, status int, message, detail string) {
	failWith(w, status, message, detail, false)
}

// failWith is failDetail that also says whether the person has to sign in by hand.
func failWith(w http.ResponseWriter, status int, message, detail string, byHand bool) {
	body := map[string]any{"error": i18n.T(writerLang(w), message)}
	if detail != "" {
		body["detail"] = detail
	}
	if byHand {
		body["by_hand"] = true
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

// AddressesView is what GET /api/machine/addresses answers.
type AddressesView struct {
	// Addresses are this machine's private IPv4 addresses on the networks it is up on.
	Addresses []string `json:"addresses"`
	// Current is the other address the Client listens on, or "".
	Current string `json:"current"`
	// ApprovalDevices is how many devices are signed in to approve changes only.
	ApprovalDevices int `json:"approval_devices"`
}

// HostLinkView is a one-time link for another device.
type HostLinkView struct {
	URL string `json:"url"`
	// QR is a PNG image of a QR code holding URL, as a data: URL.
	QR string `json:"qr"`
	// Scope is the scope of the session the link opens; "" is every right.
	Scope string `json:"scope"`
}

// MeView is what GET /api/me answers: what the session that asks may do.
type MeView struct {
	Scope string `json:"scope"`
	// Language is the language chosen in Settings, or "" to follow the computer.
	Language string `json:"language"`
	// Rules says there are rules about who may do what here. Then Named says they name the person
	// behind this session, Person is their name, Manages says whether they may change what this
	// machine has, and Here whether this is their own computer.
	Rules   bool   `json:"rules,omitempty"`
	Named   bool   `json:"named,omitempty"`
	Person  string `json:"person,omitempty"`
	Manages bool   `json:"manages,omitempty"`
	Here    bool   `json:"here,omitempty"`
}

// qrDataURL draws text as a QR code: a PNG image, as a data: URL.
func qrDataURL(text string) (string, error) {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return "", err
	}
	code.Scale = 6
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(code.PNG()), nil
}

// writeLogo serves an SVG logo. A logo is shown as an image: it may not run anything or load
// anything.
func writeLogo(w http.ResponseWriter, svg []byte) {
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(svg)
}

// decide answers the change id: yes, no, or no with words for the AI tool to follow.
func (s *Server) decide(ctx context.Context, id string, approve bool, reason string, tell bool) (ApprovalDetail, error) {
	if tell {
		return s.ops.TellApproval(ctx, id, reason)
	}
	return s.ops.DecideApproval(ctx, id, approve, reason)
}
