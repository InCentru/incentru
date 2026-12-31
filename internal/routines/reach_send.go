// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/tasks"
)

const (
	wordAnnouncement = "announcement"
	// ChannelField is the connection setting that holds the channel announcements go to.
	ChannelField = "announcement_channel"
	// maxMessage is how many characters a chat message has at most, the link aside.
	maxMessage = 1500
)

var channelPattern = regexp.MustCompile(`\bconn\.` + ChannelField + `\b`)

// Poster is how a system posts a message: the one step of its announcement task.
type Poster struct {
	Step contract.Step
	// NeedsChannel says the message goes to a channel, room or topic that has to be named.
	NeedsChannel bool
}

// PosterOf says how the module's system posts a message, if it can: it has a task for
// announcements with exactly one step that is on, which sends the message's text.
func PosterOf(m *contract.Module) (Poster, bool) {
	if m == nil {
		return Poster{}, false
	}
	for _, t := range m.Tasks {
		if !slices.Contains(contract.WordsOf(t), wordAnnouncement) {
			continue
		}
		var on []contract.Step
		for _, s := range t.Steps {
			if !s.Off {
				on = append(on, s)
			}
		}
		if len(on) != 1 || m.Actions[on[0].Action] == nil {
			continue
		}
		p, text := Poster{Step: on[0]}, false
		for _, x := range on[0].Input {
			text = text || strings.Contains(x, "input.message")
			p.NeedsChannel = p.NeedsChannel || channelPattern.MatchString(x)
		}
		if text {
			return p, true
		}
	}
	return Poster{}, false
}

// message is one message as it goes out.
type message struct {
	title, body, route string
}

// flush sends what waits: here as notifications, and each other way as one message. Only the one
// that holds due.lock calls it.
func (e *Engine) flush(ctx context.Context) {
	st, err := e.st.state()
	if err != nil || len(st.Reach.Queue) == 0 {
		return
	}
	reach, now := e.reach(), e.cfg.Now()
	if reach.Quiet(now) {
		return
	}
	ended := reach.QuietEnded(now)
	var pending map[string]approval.Change
	due := map[string][]queued{}
	var drop []string
	for _, q := range st.Reach.Queue {
		since := q.At
		if ended.After(since) {
			since = ended
		}
		known := q.Way == wayHere || slices.ContainsFunc(reach.Ways, func(w local.ReachWay) bool { return w.ID == q.Way })
		keep := keepQueued
		if q.Way == wayHere {
			keep = keepHere
		}
		stale := !known || now.Sub(since) > keep || e.sent[q.ID]
		if strings.HasPrefix(q.Key, approvalKey("")) && !stale {
			if pending == nil {
				pending = e.waiting(now)
			}
			_, waits := pending[q.Key]
			stale = !waits
		}
		if stale {
			drop = append(drop, q.ID)
			continue
		}
		due[q.Way] = append(due[q.Way], q)
	}
	if len(drop) > 0 {
		e.done(drop, nil)
	}
	lang := e.cfg.Lang()
	if qs := due[wayHere]; len(qs) > 0 && e.cfg.Notify != nil {
		e.showHere(lang, qs)
	}
	for _, w := range reach.Ways {
		if qs := due[w.ID]; len(qs) > 0 && ctx.Err() == nil {
			var s wayState
			if x := st.Reach.Ways[w.ID]; x != nil {
				s = *x
			}
			e.sendWay(ctx, lang, w, s, qs)
		}
	}
}

// done takes what was sent or dropped off the queue, and changes the way's state in the same
// write, so nothing is sent twice.
func (e *Engine) done(ids []string, also func(*reachState)) {
	err := e.st.update(func(f *stateFile) error {
		f.Reach.Queue = slices.DeleteFunc(f.Reach.Queue, func(q queued) bool { return slices.Contains(ids, q.ID) })
		if also != nil {
			also(&f.Reach)
		}
		return nil
	})
	if err != nil {
		e.cfg.Log.Warn("the messages sent cannot be noted", "error", err)
		return
	}
	for _, id := range ids {
		delete(e.sent, id)
	}
}

// showHere shows a notification for each run that found something, or one for many.
func (e *Engine) showHere(lang string, qs []queued) {
	var runs []string
	lines, ids := map[string][]string{}, make([]string, 0, len(qs))
	titles := map[string]string{}
	for _, q := range qs {
		if !slices.Contains(runs, q.Run) {
			runs = append(runs, q.Run)
			titles[q.Run] = q.Title
		}
		lines[q.Run] = append(lines[q.Run], q.Line)
		ids = append(ids, q.ID)
	}
	if len(runs) > maxSends {
		m := e.compose(lang, qs)
		e.cfg.Notify(Notice{ID: "routine-" + runs[0], Title: m.title, Body: m.body, Run: runs[0]})
	} else {
		for _, r := range runs {
			e.cfg.Notify(Notice{ID: "routine-" + r, Title: titles[r], Body: strings.Join(lines[r], "\n"), Run: r})
		}
	}
	e.noteSent(ids)
	e.done(ids, nil)
}

func (e *Engine) noteSent(ids []string) {
	if e.sent == nil {
		e.sent = map[string]bool{}
	}
	for _, id := range ids {
		e.sent[id] = true
	}
}

// compose makes one message of everything given: a single thing is the title, and many are
// counted there and listed under it.
func (e *Engine) compose(lang string, qs []queued) message {
	if len(qs) == 1 {
		q := qs[0]
		if q.Body != "" {
			return message{title: q.Title, body: q.Body, route: q.Route}
		}
		if q.Title != "" && q.Way != wayHere {
			return message{title: q.Title, body: q.Line, route: q.Route}
		}
		return message{title: q.Line, body: i18n.T(lang, "Seen at %s.", q.At.In(e.cfg.Now().Location()).Format("15:04")), route: q.Route}
	}
	var lines []string
	need := true
	for _, q := range qs {
		lines = append(lines, q.Line)
		need = need && q.Urgent && !q.Over
	}
	m := message{body: strings.Join(lines, "\n"), route: "home"}
	if need {
		m.title = i18n.N(lang, len(qs), "%d thing needs you", "%d things need you", len(qs))
	} else {
		m.title = i18n.N(lang, len(qs), "%d thing to tell you", "%d things to tell you", len(qs))
	}
	return m
}

// sendWay sends what is due one way: one message for the findings, and each text that goes by
// itself, such as the morning summary. After a few messages in a row it holds the rest for a
// while, and after one that failed it waits longer each time.
func (e *Engine) sendWay(ctx context.Context, lang string, w local.ReachWay, s wayState, qs []queued) {
	if e.cfg.Now().Before(s.Next) {
		return
	}
	var groups [][]queued
	var lines []queued
	for _, q := range qs {
		if q.Body != "" {
			groups = append(groups, []queued{q})
		} else {
			lines = append(lines, q)
		}
	}
	if len(lines) > 0 {
		groups = append([][]queued{lines}, groups...)
	}
	for _, g := range groups {
		now := e.cfg.Now()
		s.Sent = slices.DeleteFunc(slices.Clone(s.Sent), func(t time.Time) bool { return now.Sub(t) >= sendWindow })
		if len(s.Sent) >= maxSends {
			return
		}
		if err := e.send(ctx, lang, w, e.compose(lang, g)); err != nil {
			if ctx.Err() != nil {
				return // stopping: not the way's fault
			}
			why := e.maskText(err.Error())
			e.cfg.Log.Warn("a message could not be sent", "way", w.ID, "error", why)
			e.done(nil, func(r *reachState) {
				x := r.way(w.ID)
				x.Problem, x.Next = why, now.Add(retryAfter[min(x.Tries, len(retryAfter)-1)])
				x.Tries++
			})
			return
		}
		ids := make([]string, len(g))
		for i, q := range g {
			ids[i] = q.ID
		}
		e.noteSent(ids)
		s.Sent = append(s.Sent, now)
		sent := s.Sent
		e.done(ids, func(r *reachState) { r.Ways = with(r.Ways, w.ID, &wayState{Last: now, Sent: sent}) })
	}
}

func with(m map[string]*wayState, id string, s *wayState) map[string]*wayState {
	if m == nil {
		m = map[string]*wayState{}
	}
	m[id] = s
	return m
}

func (e *Engine) maskText(s string) string {
	out, _ := e.cfg.Mask(s).(string)
	return out
}

// send sends one message one way, people's details replaced, with the link that opens the app.
func (e *Engine) send(ctx context.Context, lang string, w local.ReachWay, m message) error {
	title, body := strings.Join(strings.Fields(e.maskText(m.title)), " "), e.maskText(m.body)
	link := ""
	if e.cfg.Link != nil {
		link = e.cfg.Link(m.route)
	}
	run := &Run{ID: newRunID(), Name: i18n.T(lang, "How to reach you")}
	if w.Kind == local.ReachEmail {
		return e.email(ctx, run, w, w.To, title, strings.TrimRight(body, "\n")+"\n"+openLine(lang, link), nil)
	}
	return e.post(ctx, lang, run, w, title, cutLines(lang, strings.TrimSpace(body)), link)
}

func openLine(lang, link string) string {
	if link == "" {
		return ""
	}
	return "\n" + i18n.T(lang, "Open incentru: %s", link)
}

// cutLines keeps the first lines of a long text.
func cutLines(lang, s string) string {
	if utf8.RuneCountInString(s) <= maxMessage {
		return s
	}
	more := i18n.T(lang, "and more in the app")
	room := maxMessage - utf8.RuneCountInString(more) - 1
	out, n := "", 0
	for _, line := range strings.SplitAfter(s, "\n") {
		if n += utf8.RuneCountInString(line); n > room {
			break
		}
		out += line
	}
	if out == "" {
		out = string([]rune(s)[:room]) + "\n"
	}
	return strings.TrimRight(out, "\n") + "\n" + more
}

// post posts a message with the system's own step for announcements, to the way's channel in
// place of the connection's: what a website does is not for everyone who reads announcements.
func (e *Engine) post(ctx context.Context, lang string, run *Run, w local.ReachWay, title, body, link string) error {
	c, ok := e.conn(ctx, w.Connection)
	if !ok {
		return errors.New(i18n.T(lang, "the connection is gone"))
	}
	p, ok := PosterOf(c.Module())
	if !ok {
		return errors.New(i18n.T(lang, "%s cannot post a message", c.Name))
	}
	if p.NeedsChannel && w.Channel == "" {
		return errors.New(i18n.T(lang, "no channel is chosen"))
	}
	if link != "" {
		if in := linkInput(c.Module().Actions[p.Step.Action], p.Step, link); in != "" {
			return e.postStep(ctx, run, c, p, w.Channel, title, body, map[string]any{in: link})
		}
		body += "\n" + openLine(lang, link)
	}
	return e.postStep(ctx, run, c, p, w.Channel, title, body, nil)
}

func (e *Engine) postStep(ctx context.Context, run *Run, c Conn, p Poster, channel, title, body string, inputs map[string]any) error {
	settings := map[string]any{}
	for k, v := range tasks.Settings(c) {
		settings[k] = v
	}
	settings[ChannelField] = channel
	vars := withScope(map[string]any{"conn": settings, "input": map[string]any{"title": title, "message": body}})
	if inputs == nil {
		inputs = map[string]any{}
	}
	for _, k := range sortedKeys(p.Step.Input) {
		v, err := connector.EvalTask(p.Step.Input[k], vars)
		if err != nil {
			return fmt.Errorf("%s: %w", k, err)
		}
		inputs[k] = v
	}
	return e.act(ctx, run, c.Name, p.Step.Action, inputs)
}

// linkInput is the action's input for a link to open, when the step leaves it free: "click" on a
// notification, or "link", a button that takes web addresses only.
func linkInput(a *contract.Action, s contract.Step, link string) string {
	props, _ := a.InputSchema["properties"].(map[string]any)
	for _, k := range []string{"click", "link"} {
		if props[k] != nil && s.Input[k] == "" && (k == "click" || strings.HasPrefix(link, "http")) {
			return k
		}
	}
	return ""
}

// conn is the connection of a way to reach people. Whoever looks after this machine chose the ways, so
// a message goes out on them whether or not its routine's owner may use the system otherwise.
func (e *Engine) conn(ctx context.Context, ref string) (Conn, bool) {
	for _, c := range e.conns(rules.OnMachine(ctx)) {
		if c.ID == ref || c.Name == ref {
			return c, true
		}
	}
	return Conn{}, false
}

// act sends a message through a way: it runs one action of the way's system as a task and waits for
// it. The locks apply.
func (e *Engine) act(ctx context.Context, run *Run, conn, action string, inputs map[string]any) error {
	ctx = rules.OnMachine(ctx)
	by := tasks.By{Tool: activity.RoutineTool, RoutineRun: run.ID, Routine: run.Name, Message: true}
	p, err := e.cfg.Tasks.Plan(ctx, tasks.PrefixAction+conn+":"+action, tasks.Request{Inputs: inputs, By: by}, nil)
	if err != nil {
		return err
	}
	if b := p.Blocked(); len(b) > 0 {
		return errors.New(b[0].In(e.cfg.Lang(), nil))
	}
	tr, err := e.cfg.Tasks.Start(ctx, p.ID, by, time.Time{})
	if err != nil {
		return err
	}
	wctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if tr, err = e.cfg.Tasks.Wait(wctx, tr.ID); err != nil {
		return err
	}
	if tr.State != tasks.RunDone {
		if why := failure(tr); why != "" {
			return errors.New(why)
		}
		return errors.New(i18n.T(e.cfg.Lang(), "the message was not sent"))
	}
	return nil
}

// wayName is how a sentence names a way: "email", "phone", or the connection's name.
func (e *Engine) wayName(ctx context.Context, w local.ReachWay) i18n.Msg {
	switch w.Kind {
	case local.ReachEmail:
		return i18n.F("email")
	case local.ReachPhone:
		return i18n.F("phone")
	}
	for _, c := range e.conns(ctx) {
		if c.ID == w.Connection || c.Name == w.Connection {
			return i18n.V(c.Name)
		}
	}
	if e.cfg.Rules.Current() != nil {
		return i18n.F("a chat") // a system this person may not know of
	}
	return i18n.V(w.Connection)
}

// TestWay sends a test message one way at once, whatever the hour.
func (e *Engine) TestWay(ctx context.Context, w local.ReachWay) error {
	if e.cfg.Env == nil || e.cfg.Tasks == nil {
		return errors.New("messages need the local key")
	}
	lang := e.cfg.Lang()
	err := e.send(ctx, lang, w, message{title: i18n.T(lang, "A test from incentru"),
		body: i18n.T(lang, "Messages reach you here."), route: "home"})
	if err != nil {
		return errors.New(e.maskText(err.Error()))
	}
	return nil
}

// failure is what the system said when a run's step failed.
func failure(r *tasks.Run) string {
	if r.Plan == nil {
		return ""
	}
	for _, sys := range r.Plan.Systems {
		for _, st := range sys.Steps {
			for _, it := range st.Items {
				if it.Message != "" {
					return it.Message
				}
			}
		}
	}
	return ""
}
