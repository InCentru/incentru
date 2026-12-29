// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/InCentru/incentru/internal/applink"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/health"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/preview"
	"github.com/InCentru/incentru/internal/statedir"
	"github.com/InCentru/incentru/internal/version"
)

// The incentru app (incentru-tray) asks the Client, with the launch key, what its menu shows and
// which notifications to show. Every text it shows comes from here, in the owner's language.

// maxNotices is how many notifications wait for the app before the oldest are dropped.
const maxNotices = 20

// maxMore is how many other things that need the owner the app's menu lists.
const maxMore = 3

// MaxText is the most characters of text the app or a notification shows from a name an AI tool
// gave.
const MaxText = 120

// Notice is a notification for the app to show. Route is the Client page it opens; ApproveID,
// when set, is the change its Approve button approves.
type Notice struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	Route     string `json:"route"`
	ApproveID string `json:"approve_id,omitempty"`
}

// AppState is what the app shows: its menu, in the owner's language, and the notifications that
// wait for it.
type AppState struct {
	// Version is the release that answers.
	Version string            `json:"version"`
	Lang    string            `json:"lang"`
	Labels  map[string]string `json:"labels"`
	Needs   AppNeeds          `json:"needs"`
	Paused  bool              `json:"paused"`
	Notices []Notice          `json:"notices"`
	// NextRoutine says when the next routine runs, and opens the tasks; nil when none is on a
	// schedule.
	NextRoutine *AppItem `json:"next_routine,omitempty"`
	// Shortcuts are the keys to ask the system for, when they are on, and what the app last
	// reported came of it.
	Shortcuts ShortcutsView `json:"shortcuts"`
}

// AppNeeds are the things that need the owner: changes that wait for approval, newest first,
// what routines found and told of here, and problems they can fix.
type AppNeeds struct {
	Count  int        `json:"count"`
	Newest *AppChange `json:"newest"`
	More   []AppItem  `json:"more"`
}

// AppChange is the newest change that waits for approval.
type AppChange struct {
	ID      string `json:"id"`
	Ask     string `json:"ask"`
	Summary string `json:"summary"`
}

// AppItem is one line of the menu and the Client page it opens.
type AppItem struct {
	Text  string `json:"text"`
	Route string `json:"route"`
}

// notices is the queue of notifications the app has not taken yet.
type notices struct {
	mu   sync.Mutex
	list []Notice
}

// Notify queues n for the incentru app, which shows it the next time it asks.
func (s *Server) Notify(n Notice) {
	if n.ID == "" {
		n.ID = randomToken(9)
	}
	n.Title, n.Body = CleanText(n.Title), CleanText(n.Body)
	s.notices.mu.Lock()
	defer s.notices.mu.Unlock()
	s.notices.list = append(s.notices.list, n)
	if over := len(s.notices.list) - maxNotices; over > 0 {
		s.notices.list = s.notices.list[over:]
	}
}

func (s *Server) takeNotices() []Notice {
	s.notices.mu.Lock()
	defer s.notices.mu.Unlock()
	out := s.notices.list
	s.notices.list = nil
	if out == nil {
		out = []Notice{}
	}
	return out
}

// appLabels are the app's fixed texts in lang.
func appLabels(lang string) map[string]string {
	return map[string]string{
		"open":             i18n.T(lang, "Open incentru"),
		"pause":            i18n.T(lang, "Pause AI access"),
		"quit":             i18n.T(lang, "Quit incentru"),
		"approve":          i18n.T(lang, "Approve"),
		"details":          i18n.T(lang, "See details"),
		"nothing":          i18n.T(lang, "Nothing needs you right now."),
		"approved":         i18n.T(lang, "Approved. Your AI tool can go ahead once."),
		"approved_routine": i18n.T(lang, "Approved. The routine goes ahead now."),
		"open_n":           i18n.T(lang, "Open"),
		"starting":         i18n.T(lang, "incentru is starting…"),
		"stopped":          i18n.T(lang, "incentru stopped. Choose Open incentru to try again."),
		"paused":           i18n.T(lang, "AI access is paused"),
		// Copying safely from the menu or a shortcut.
		"safe":         i18n.T(lang, "Make what I copied safe"),
		"back":         i18n.T(lang, "Put the names back in what I copied"),
		"clip_holding": i18n.T(lang, "incentru is making this safe…"),
		"clip_reading": i18n.T(lang, "incentru is reading what you copied…"),
		"safe_failed":  i18n.T(lang, "Not made safe. What you copied still has the names."),
		"safe_lost":    i18n.T(lang, "Not made safe. Copy the text again."),
		"back_failed":  i18n.T(lang, "The names were not put back. What you copied is as it was."),
		"clip_changed": i18n.T(lang, "You copied something else meanwhile, so nothing was replaced."),
		"clip_no_text": i18n.T(lang, "What you copied has no text, so nothing was replaced."),
		"clip_unread":  i18n.T(lang, "incentru could not read what you copied."),
		// The window on Windows.
		"no_webview2": i18n.T(lang, "To open incentru in its own window, install Microsoft Edge WebView2 from microsoft.com, then choose Open incentru."),
		// The macOS menu bar's menus while the window is in front.
		"hide":       i18n.T(lang, "Hide incentru"),
		"edit":       i18n.T(lang, "Edit"),
		"undo":       i18n.T(lang, "Undo"),
		"redo":       i18n.T(lang, "Redo"),
		"cut":        i18n.T(lang, "Cut"),
		"copy":       i18n.T(lang, "Copy"),
		"paste":      i18n.T(lang, "Paste"),
		"select_all": i18n.T(lang, "Select all"),
		"window":     i18n.T(lang, "Window"),
		"close":      i18n.T(lang, "Close window"),
	}
}

// appState gathers what the app shows.
func (s *Server) appState(ctx context.Context) AppState {
	lang := s.ownerLang(ctx)
	ctx = i18n.WithLang(ctx, lang)
	out := AppState{Version: version.Version, Lang: lang, Labels: appLabels(lang), Needs: AppNeeds{More: []AppItem{}}}
	if s.stateDir != "" {
		out.Paused = statedir.Paused(s.stateDir)
	}
	if v, err := s.ops.Shortcuts(ctx); err == nil {
		out.Shortcuts = v
	}
	// What counts here is what waitingFor counts for the page, so both show the same number.
	if v, err := s.ops.Approvals(ctx); err == nil {
		var waiting []ApprovalSummary
		for _, c := range v.Changes {
			if c.State == approval.Pending && !c.NotYours {
				waiting = append(waiting, c)
			}
		}
		for i := range waiting {
			if waiting[i].Requested.After(waiting[0].Requested) {
				waiting[0], waiting[i] = waiting[i], waiting[0]
			}
		}
		out.Needs.Count = len(waiting)
		if len(waiting) > 0 {
			c := waiting[0]
			summary := c.Summary
			if summary == "" {
				summary = AskText(c, lang)
			}
			out.Needs.Newest = &AppChange{ID: c.ID, Ask: askWho(c, lang), Summary: CleanText(summary)}
			if n := len(waiting) - 1; n > 0 {
				out.Needs.More = append(out.Needs.More, AppItem{
					Text: i18n.N(lang, n, "%d more change waits for your OK", "%d more changes wait for your OK", n), Route: "approvals"})
			}
		}
	}
	if n := int(s.serverWaiting.Load()); n > 0 {
		out.Needs.Count += n
		if len(out.Needs.More) < maxMore {
			out.Needs.More = append(out.Needs.More, AppItem{
				Text: i18n.N(lang, n, "%d change on a server waits for your OK", "%d changes on servers wait for your OK", n), Route: "server"})
		}
	}
	if rs, err := s.ops.Routines(ctx); err == nil {
		for _, r := range rs {
			// What a routine found and told of here, as Waiting for you shows it until it is marked as seen.
			if r.Unseen != "" {
				out.Needs.Count++
				if len(out.Needs.More) < maxMore {
					out.Needs.More = append(out.Needs.More, AppItem{Text: i18n.T(lang, "%s found something", CleanText(r.Name)), Route: "approvals"})
				}
			}
		}
		if next := nextRoutine(rs); next != nil {
			out.NextRoutine = &AppItem{Text: i18n.T(lang, "Routines (next: %s)", next.NextWords), Route: "tasks"}
		}
	}
	for _, it := range s.problems.latest(ctx, s.findProblems) {
		out.Needs.Count++
		if len(out.Needs.More) < maxMore {
			out.Needs.More = append(out.Needs.More, it)
		}
	}
	if out.Needs.Count > 0 {
		out.Labels["needs"] = i18n.N(lang, out.Needs.Count, "%d thing needs you", "%d things need you", out.Needs.Count)
	}
	// Last, so nothing slow stands between taking the notifications and handing them over.
	out.Notices = s.takeNotices()
	return out
}

// findProblems are the problems the owner can fix, each with the page that fixes it. It can
// take as long as the checks of every system do. It leaves out what notNeeded names, and what a routine tells of.
func (s *Server) findProblems(ctx context.Context) ([]AppItem, bool) {
	v, err := s.ops.Health(ctx, s.healthLocal(), false)
	if err != nil {
		return nil, false
	}
	var out []AppItem
	for _, a := range v.Areas {
		for _, it := range a.Items {
			if !needsPerson(it) {
				continue
			}
			route := "health"
			if l, err := applink.ParseRoute(strings.TrimPrefix(it.Fix.Link, "#")); it.Fix.Link != "" && err == nil && l.Screen != "" {
				route = l.Route()
			}
			out = append(out, AppItem{Text: CleanText(it.Text), Route: route})
		}
	}
	return out, true
}

// needsPerson says a check found a problem the person can fix and is not told of elsewhere.
func needsPerson(it health.Item) bool {
	return it.Problem && it.Fix != nil && !it.Watched && !notNeeded[it.ID]
}

// learnProblems counts the problems in an answer a page asked for, so the menu's number follows
// what the page shows.
func (s *Server) learnProblems(v health.View, err error) (health.View, error) {
	if err == nil {
		n := 0
		for _, a := range v.Areas {
			for _, it := range a.Items {
				if needsPerson(it) {
					n++
				}
			}
		}
		s.problems.learn(n, s.now())
	}
	return v, err
}

// waitingFor counts what waits for the person behind r, given the changes that wait for their
// approval: those, the changes on paired servers, what routines found, and the problems they can fix.
func (s *Server) waitingFor(r *http.Request, changes int) int {
	scope := requestScope(r)
	if scope == ScopeApprovals || scope == ScopeDeviceApprovals { // these see the changes alone
		return changes
	}
	rights, n := rightsOf(r), changes
	if scope == "" && rights.may(needs("GET", "/api/servers")) {
		n += int(s.serverWaiting.Load())
	}
	if rights.may(needs("GET", "/api/routine-findings")) {
		if runs, err := s.ops.UnseenRoutineRuns(r.Context()); err == nil {
			n += len(runs)
		}
	}
	if rights.may(needs("GET", "/api/health")) {
		n += s.problems.recent(r.Context(), s.now, s.findProblems)
	}
	return n
}

// notNeeded are the checks that are no reason to call the person: an AI tool is optional (also
// one whose settings file incentru can't read), the first start asks for a system, and pausing was
// their own choice, shown on every page. Waiting for you leaves out the same ones
// (ui/src/places/waiting.ts), so both show the same number.
var notNeeded = map[string]bool{"ai-none": true, "ai-unreadable": true, "system-none": true, "paused": true}

// problemsWait is how long the app's menu waits for the problems before it shows the last ones
// found.
const problemsWait = 500 * time.Millisecond

// problems are the problems last found. Looking for them can take many seconds, when systems
// are tested, so the menu never waits for it: changes and notifications show at once.
type problems struct {
	mu      sync.Mutex
	list    []AppItem
	count   int           // how many were found last, here or by a page
	counted time.Time     // when that was; zero for never
	running chan struct{} // closed when the search that runs now is done; nil when none runs
}

// latest starts find unless it runs already, and returns what it found, or the last list when
// it takes longer than problemsWait.
func (p *problems) latest(ctx context.Context, find func(context.Context) ([]AppItem, bool)) []AppItem {
	done := p.search(ctx, find)
	wait := time.NewTimer(problemsWait)
	defer wait.Stop()
	select {
	case <-done:
	case <-wait.C:
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.list
}

// problemsFresh is how long the number of problems is good for before the page's menu looks again.
const problemsFresh = 5 * time.Minute

// recent is how many problems were found last. It never waits: when the number is older than
// problemsFresh, a search starts and the next answer has what it finds.
func (p *problems) recent(ctx context.Context, now func() time.Time, find func(context.Context) ([]AppItem, bool)) int {
	p.mu.Lock()
	n, old := p.count, p.counted.IsZero() || now().Sub(p.counted) > problemsFresh
	p.mu.Unlock()
	if old {
		p.search(ctx, find)
	}
	return n
}

// learn keeps the number of problems a page was just told of.
func (p *problems) learn(n int, at time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.count, p.counted = n, at
}

// search starts find unless it runs already. The channel closes when it is done.
func (p *problems) search(ctx context.Context, find func(context.Context) ([]AppItem, bool)) chan struct{} {
	p.mu.Lock()
	defer p.mu.Unlock()
	done := p.running
	if done == nil {
		done = make(chan struct{})
		p.running = done
		ctx := context.WithoutCancel(ctx)
		go func() {
			list, ok := find(ctx)
			p.mu.Lock()
			defer p.mu.Unlock()
			if ok {
				p.list, p.count, p.counted = list, len(list), time.Now()
			}
			p.running = nil
			close(done)
		}()
	}
	return done
}

// askWho is who asks for change c, as the app's menu heads it.
func askWho(c ApprovalSummary, lang string) string {
	who := c.AIToolName
	if who == "" {
		who = c.AITool
	}
	if who = CleanText(who); who == "" {
		return i18n.T(lang, "Your AI tool asks")
	}
	return i18n.T(lang, "%s asks", who)
}

// AskText says in one sentence who asks for what change, and where. It holds no values of the
// change, so it may show on a locked screen.
func AskText(c ApprovalSummary, lang string) string {
	who := c.AIToolName
	if who == "" {
		who = c.AITool
	}
	if c.Routine != "" {
		who = c.Routine
	}
	if c.Title != "" {
		what := c.Title
		if c.Connection != "" {
			what = i18n.T(lang, "%s in %s", what, c.Connection)
		}
		if who == "" {
			who = i18n.T(lang, "Your AI tool")
		}
		return CleanText(i18n.T(lang, "%s asks for your OK: %s", who, what))
	}
	what := strings.ToLower(preview.Humanize(c.Action))
	var body string
	switch {
	case who == "" && what == "" && c.Connection == "":
		body = i18n.T(lang, "An AI tool asks to make a change")
	case who == "" && what == "":
		body = i18n.T(lang, "An AI tool asks to make a change in %s", c.Connection)
	case who == "":
		if c.Connection == "" {
			body = i18n.T(lang, "An AI tool asks to %s", what)
		} else {
			body = i18n.T(lang, "An AI tool asks to %s in %s", what, c.Connection)
		}
	case what == "":
		if c.Connection == "" {
			body = i18n.T(lang, "%s asks to make a change", who)
		} else {
			body = i18n.T(lang, "%s asks to make a change in %s", who, c.Connection)
		}
	case c.Connection == "":
		body = i18n.T(lang, "%s asks to %s", who, what)
	default:
		body = i18n.T(lang, "%s asks to %s in %s", who, what, c.Connection)
	}
	return CleanText(body)
}

// CleanText makes s safe to show in a menu or a notification: control and invisible formatting
// characters go, and at most MaxText characters stay.
func CleanText(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > MaxText {
		s = string([]rune(s)[:MaxText-1]) + "…"
	}
	return s
}
