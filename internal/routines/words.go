// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
)

var (
	newAdminsSays   = i18n.F("People who became admins on {system}: {count}")
	newAdminsTitle  = i18n.F("New admins")
	leftAccessSays  = i18n.F("People who left and still have an account in {system}: {count}")
	leftAccessTitle = i18n.F("Someone who left still has access")
	dayNames        = map[string]i18n.Msg{"mon": i18n.F("Mondays"), "tue": i18n.F("Tuesdays"), "wed": i18n.F("Wednesdays"),
		"thu": i18n.F("Thursdays"), "fri": i18n.F("Fridays"), "sat": i18n.F("Saturdays"), "sun": i18n.F("Sundays")}
)

// Cadence gives the interval for a recurring check and the schedule for other routines.
func Cadence(r contract.Routine) i18n.Msg {
	if f := r.When.Found; f != nil {
		d, err := every(f.Every)
		if err == nil && d%time.Minute == 0 {
			if d%time.Hour == 0 {
				return i18n.F("every %s", i18n.P(int(d/time.Hour), "%d hour", "%d hours"))
			}
			return i18n.F("every %s", i18n.P(int(d/time.Minute), "%d minute", "%d minutes"))
		}
	}
	return WhenWords(r)
}

// topicWords says when a watch about the topic finds something, if incentru knows the topic.
func topicWords(topic string) (i18n.Msg, bool) {
	title := contract.BundledWords().WatchTitle(topic)
	return i18n.M(title), title != ""
}

// WhenWords says when a routine runs, such as "Every day at 08:00".
func WhenWords(r contract.Routine) i18n.Msg {
	w := r.When
	switch {
	case w.Schedule != nil:
		s := w.Schedule
		at := i18n.V(s.At)
		switch s.Every {
		case "day":
			return i18n.F("Every day at %s", at)
		case "weekdays":
			return i18n.F("Weekdays at %s", at)
		case "week":
			days := dayNames[s.Days[0]]
			for i, d := range s.Days[1:] {
				if i == len(s.Days)-2 {
					days = i18n.F("%s and %s", days, dayNames[d])
				} else {
					days = i18n.F("%s, %s", days, dayNames[d])
				}
			}
			return i18n.F("%s at %s", days, at)
		case "month":
			return i18n.F("Every month on day %s at %s", i18n.V(fmt.Sprint(s.Day)), at)
		case "quarter":
			return i18n.F("Every quarter on day %s at %s", i18n.V(fmt.Sprint(s.Day)), at)
		case "hours":
			if s.Hours == 1 {
				return i18n.F("Every hour")
			}
			return i18n.F("Every %s hours", i18n.V(fmt.Sprint(s.Hours)))
		}
	case w.Change != nil:
		if m, ok := topicWords(w.Change.Watch); ok {
			return m
		}
		return i18n.F("When something changes in your systems")
	case w.Found != nil:
		if len(w.Found.Watches) == 1 {
			if m, ok := topicWords(w.Found.Watches[0]); ok {
				return m
			}
		}
		return i18n.F("When a check finds something new")
	}
	return i18n.V("")
}

// StateWords says how a run ended, in a few words.
func StateWords(state string) i18n.Msg {
	switch state {
	case StateDone:
		return i18n.F("Done")
	case StateNothing:
		return i18n.F("All fine")
	case StateWaiting:
		return i18n.F("Waiting for your OK")
	case StateDeclined:
		return i18n.F("You said no")
	case StateExpired:
		return i18n.F("Nobody said OK in time")
	case StateBlocked:
		return i18n.F("Stopped by a lock")
	case StateRunning:
		return i18n.F("Working on it…")
	}
	return i18n.F("Did not finish")
}

// Headline is a run's result in one sentence: the first thing it found, or how it ended.
func (e *Engine) Headline(ctx context.Context, lang string, run *Run) string {
	if len(run.Found) > 0 {
		s := e.says(ctx, lang, run.Found[0])
		if n := len(run.Found) - 1; n > 0 {
			s += " " + i18n.N(lang, n, "(and %d more finding)", "(and %d more findings)", n)
		}
		return s
	}
	if len(run.Did) == 0 && (run.State == StateDone || run.State == StateNothing) {
		if says := e.quietHeadline(ctx, lang, run.Quiet); says != "" {
			return says
		}
	}
	return StateWords(run.State).In(lang, nil)
}

// quietHeadline sums up checks that found nothing, in one sentence.
func (e *Engine) quietHeadline(ctx context.Context, lang string, quiet []Quiet) string {
	if len(quiet) == 1 {
		q := quiet[0]
		says := e.quietSays(ctx, lang, q)
		if q.Unread || q.ownWords() {
			return says
		}
		return says + " " + i18n.T(lang, "Nothing there needs you.")
	}
	n := 0
	for _, q := range quiet {
		if !q.Unread {
			n++
		}
	}
	switch {
	case len(quiet) == 0:
		return ""
	case n == 0:
		return i18n.T(lang, "incentru has not read your systems yet. Check again in a few minutes.")
	}
	return i18n.N(lang, n, "%d check found nothing that needs you.", "%d checks found nothing that needs you.", n)
}

// QuietLines say what each check of a run looked at without finding anything. There are none
// when the headline already says it.
func (e *Engine) QuietLines(ctx context.Context, lang string, run *Run) []string {
	if len(run.Quiet) < 2 && len(run.Did) == 0 && len(run.Found) == 0 {
		return nil
	}
	var out []string
	for _, q := range run.Quiet {
		says := e.quietSays(ctx, lang, q)
		if q.ownWords() && !strings.Contains(says, q.System) {
			says = q.System + ": " + says
		}
		out = append(out, says)
	}
	return out
}

func (q Quiet) ownWords() bool { return q.One != "" && q.Count > 0 }

func (e *Engine) quietSays(ctx context.Context, lang string, q Quiet) string {
	var m *contract.Module
	for _, c := range e.conns(ctx) {
		if c.ID == q.Conn {
			m = c.Module()
		}
	}
	own := func(text string) string {
		if m != nil {
			if tr := m.Translations[lang][text]; tr != "" {
				return tr
			}
		}
		return text
	}
	title := watchTitle(lang, WatchInfo{Key: q.Watch, Title: q.Title}, m)
	switch {
	case q.Unread:
		return i18n.T(lang, "%s: incentru has not read %s yet. Check again in a few minutes.", title, q.System)
	case q.ownWords() && q.Count == 1:
		return Fill(own(q.One), 1, q.System)
	case q.ownWords():
		return Fill(own(q.Many), q.Count, q.System)
	case q.Count >= 0 && q.Label != "":
		return i18n.T(lang, "%s: nothing found. Looked at %s on %s: %d.", title, own(q.Label), q.System, q.Count)
	}
	return i18n.T(lang, "%s: nothing found on %s.", title, q.System)
}

// LastWords says when a routine last ran and what came of it, such as "Last run today at
// 08:00: 7 paid orders haven't shipped in 2 days".
func (e *Engine) LastWords(ctx context.Context, lang string, run *Run) string {
	if run == nil {
		return i18n.T(lang, "Has not run yet")
	}
	return i18n.T(lang, "Last run %s: %s", When(lang, run.Started, e.cfg.Now()), e.Headline(ctx, lang, run))
}

// When says a time near now in words: "today at 08:00", "tomorrow at 08:00", or the date.
func When(lang string, t, now time.Time) string {
	t = t.In(now.Location())
	day := func(x time.Time) time.Time { return time.Date(x.Year(), x.Month(), x.Day(), 0, 0, 0, 0, x.Location()) }
	clock := t.Format("15:04")
	switch day(t).Sub(day(now)).Hours() / 24 {
	case 0:
		return i18n.T(lang, "today at %s", clock)
	case -1:
		return i18n.T(lang, "yesterday at %s", clock)
	case 1:
		return i18n.T(lang, "tomorrow at %s", clock)
	}
	return i18n.T(lang, "%s at %s", t.Format("2006-01-02"), clock)
}

// lengthMsg says how long something lasted, in the largest unit that keeps it honest.
func lengthMsg(minutes int) i18n.Msg {
	switch {
	case minutes < 90:
		return i18n.P(max(minutes, 1), "%d minute", "%d minutes")
	case minutes < 48*60:
		return i18n.P((minutes+30)/60, "%d hour", "%d hours")
	}
	return i18n.P((minutes+12*60)/(24*60), "%d day", "%d days")
}

// CheckedWords says when a routine that also tells what is over last found nothing wrong.
func CheckedWords(lang string, checked, now time.Time) string {
	return i18n.T(lang, "Last checked %s: all fine", When(lang, checked, now))
}

// Says is a finding's sentence in the language.
func (e *Engine) Says(ctx context.Context, lang string, f Finding) string {
	return e.says(ctx, lang, f)
}

// topics are what a watch can be about: the topics incentru knows, and those the ready-made routines
// look for.
func (e *Engine) topics() []string {
	out := slices.Clone(contract.WatchTopics)
	add := func(topics []string) {
		for _, t := range topics {
			if !slices.Contains(out, t) {
				out = append(out, t)
			}
		}
	}
	for _, r := range e.Ready().Routines() {
		if f := r.Routine.When.Found; f != nil {
			add(f.Watches)
		}
		for _, d := range r.Routine.Do {
			if d.Check != nil {
				add(d.Check.Watches)
			}
		}
	}
	return out
}

// EnabledChecks names the checks that are on, by topic, each title once. It leaves out those that
// work with no other system than the ones called without.
func (e *Engine) EnabledChecks(ctx context.Context, lang string, without []string) map[string][]string {
	conns := slices.DeleteFunc(e.conns(ctx), func(c Conn) bool { return slices.Contains(without, c.Name) })
	checks := map[string][]string{}
	for _, w := range e.resolve(ctx, e.topics()) {
		var m *contract.Module
		switch {
		case w.conn.ID != "":
			if slices.Contains(without, w.conn.Name) {
				continue
			}
			m = w.conn.Module()
		case w.w.Key == NewAdmins:
			if !slices.ContainsFunc(conns, func(c Conn) bool { return ownNewAdmins(c) && !slices.Contains(w.except, c.ID) }) {
				continue
			}
		case !slices.ContainsFunc(conns, func(c Conn) bool { return listsPeople(c) }):
			continue
		}
		title := watchTitle(lang, w.info(), m)
		if !slices.Contains(checks[w.w.Topic], title) {
			checks[w.w.Topic] = append(checks[w.w.Topic], title)
		}
	}
	return checks
}

// WatchTitle is a watch's title in the language.
func (e *Engine) WatchTitle(ctx context.Context, lang string, w WatchInfo) string {
	for _, c := range e.conns(ctx) {
		if c.ID == w.Conn {
			return watchTitle(lang, w, c.Module())
		}
	}
	return watchTitle(lang, w, nil)
}

func watchTitle(lang string, w WatchInfo, m *contract.Module) string {
	if w.Key == NewAdmins {
		return newAdminsTitle.In(lang, nil)
	}
	if w.Key == LeftAccess {
		return leftAccessTitle.In(lang, nil)
	}
	if m != nil {
		if tr := m.Translations[lang][w.Title]; tr != "" {
			return tr
		}
	}
	return w.Title
}

func (e *Engine) says(ctx context.Context, lang string, f Finding) string {
	// One website is named, rather than counted.
	if f.Topic == "site_down" && len(f.Items) == 1 && f.Count == 1 {
		if f.Over {
			return i18n.F("%s is back. It was down for about %s.", i18n.V(f.Items[0]), lengthMsg(f.Minutes)).In(lang, nil)
		}
		return i18n.F("%s is down", i18n.V(f.Items[0])).In(lang, nil)
	}
	if f.Over {
		was := f
		was.Over = false
		return i18n.F("Over after about %s: %s", lengthMsg(f.Minutes), i18n.V(e.says(ctx, lang, was))).In(lang, nil)
	}
	text := f.Template
	switch {
	case f.Watch == NewAdmins:
		text = newAdminsSays.In(lang, nil)
	case f.Watch == ReviewReady:
		return i18n.F("Access review: %s accounts to go through", i18n.V(fmt.Sprint(f.Count))).In(lang, nil)
	case f.Watch == CheckUpChanged && f.Words != nil:
		return f.System + ": " + f.Words.In(lang, nil)
	case f.Watch == LeftAccess:
		text = leftAccessSays.In(lang, nil)
	case text == "":
		return f.Says
	default:
		for _, c := range e.conns(ctx) {
			if m := c.Module(); m != nil && c.ID == f.Conn {
				if tr := m.Translations[lang][text]; tr != "" {
					text = tr
				}
			}
		}
	}
	return Fill(text, f.Count, f.System)
}

// runText is a run as plain text, for an email: what it found, with a few of the items'
// stand-ins, and what it did.
func (e *Engine) runText(ctx context.Context, lang string, run *Run, fs []found) string {
	var b strings.Builder
	if run.Note != nil {
		b.WriteString(run.Note.In(lang, nil) + "\n")
	}
	if len(fs) == 0 && len(run.Did) == 0 && len(run.Report) == 0 && run.Page == nil {
		b.WriteString(StateWords(run.State).In(lang, nil) + "\n")
	}
	for _, f := range fs {
		b.WriteString("- " + e.says(ctx, lang, f.Finding))
		if len(f.Items) > 0 {
			b.WriteString(": " + strings.Join(f.Items, ", "))
		}
		b.WriteString("\n")
	}
	for _, d := range run.Did {
		b.WriteString("- " + d.In(lang, nil) + "\n")
	}
	if run.Page != nil {
		b.WriteString("\n" + run.Page.Text(lang, nil))
		if run.attach {
			b.WriteString("\n" + i18n.T(lang, "The report is attached as a PDF. Names and email addresses in it are replaced; you can put them back on the computer that made it, from Copy safely.") + "\n")
		}
	}
	for _, s := range run.Report {
		b.WriteString("\n" + s.Label + "\n")
		for _, line := range s.Says {
			b.WriteString(line + "\n")
		}
		if s.Value != "" {
			b.WriteString(s.Value + "\n")
		}
		if len(s.Columns) > 0 {
			b.WriteString(strings.Join(s.Columns, " | ") + "\n")
		}
		for _, row := range s.Rows {
			b.WriteString(strings.Join(row, " | ") + "\n")
		}
		if s.Cut {
			b.WriteString(i18n.N(lang, len(s.Rows), "Showing the first %d.", "Showing the first %d.", len(s.Rows)) + "\n")
		} else if s.More > 0 {
			b.WriteString(i18n.N(lang, s.More, "and %d more row", "and %d more rows", s.More) + "\n")
		}
	}
	return b.String()
}
