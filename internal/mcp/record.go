// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/copies"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/sessions"
	"github.com/InCentru/incentru/internal/tasks"
)

// whyKey says on a result why the call was refused (sessions.Why), and stepKey holds what only the
// tool itself knows for the call's step in the record, a sessions.Step. Both are removed before the
// result is sent.
const (
	whyKey  = "incentru/why"
	stepKey = "incentru/step"
)

// numberedWord is a stand-in with its number. Those of cleanWords lose it, so that they never read as
// one of the session's placeholders.
var numberedWord = regexp.MustCompile(`^\[([\pL_][\pL_ ]*) \d+(?: part \d+)?\]$`)

// notePurpose keeps what the AI tool says this session is for, when it says so.
func (s *server) notePurpose(args map[string]any) {
	if s.cfg.Record == nil {
		return
	}
	said, _ := args["purpose"].(string)
	said, _ = masking.CleanText(said)
	said = cut(strings.Join(strings.Fields(said), " "), sessions.MaxPurpose, "…")
	if said == "" {
		return
	}
	clean := s.cleanWords(said)
	own := said
	if s.cfg.NoWords {
		own = ""
	}
	s.begin()
	if err := s.cfg.Record.Purpose(own, clean); err != nil {
		s.cfg.Log.Warn("what this session is for could not be kept", "err", err)
	}
}

// cleanWords is text, words an AI tool or a person wrote, without what is known to be somebody's
// detail or looks like one, whatever the privacy settings share: what the session knows by a
// placeholder becomes that placeholder, and anything else a word for its kind.
func (s *server) cleanWords(text string) string {
	text, _ = masking.CleanText(text)
	text = masking.HideSecrets(s.table.HideKnown(text))
	var words []copies.Word
	if data, err := s.cfg.Load(); err == nil {
		words = copies.OwnWords(data)
	}
	if s.cfg.Index != nil {
		words = append(words, copies.KnownPeople(s.cfg.Index.Store)...)
	}
	found := masking.NewTable()
	text = copies.NewScanner(words).Scan(text, found)
	for _, tok := range masking.Tokens(text) {
		if len(found.Subset([]string{tok})) > 0 && len(s.table.Subset([]string{tok})) == 0 {
			text = strings.ReplaceAll(text, tok, numberedWord.ReplaceAllString(tok, "[$1]"))
		}
	}
	return text
}

// begin says whose session it is, for the first line of the record.
func (s *server) begin() {
	_, who := s.rulesNow()
	s.cfg.Record.Begin(sessions.Start{Tool: aiTool(s.client), Person: who.Person, Told: s.told})
}

// collected begins the instructions of a session whose record the person's organisation collects:
// the user is told before anything else. It is "" for any other session.
func (s *server) collected() string {
	s.told, s.notice = nil, ""
	if s.cfg.Oversight == nil || s.cfg.Record == nil {
		return ""
	}
	t, ok := s.cfg.Oversight()
	if !ok {
		return ""
	}
	s.told = &sessions.Told{Person: t.Person, Terms: t.Digest, At: time.Now().UTC()}
	s.notice = t.Notice()
	return "Before you do anything else, tell the user: \"" + s.notice + "\" "
}

// noticeOnce adds the notice of collected to the first answer that is no error, for an AI tool
// that doesn't read the instructions.
func (s *server) noticeOnce(out any, err error) {
	m, ok := out.(map[string]any)
	if s.notice == "" || err != nil || !ok || m["isError"] == true {
		return
	}
	content, ok := m["content"].([]map[string]any)
	if !ok {
		return
	}
	m["content"] = append(slices.Clip(content), map[string]any{"type": "text", "text": "Tell the user, if you have not: " + s.notice})
	s.notice = ""
}

// addStep adds st to the record of the session.
func (s *server) addStep(st sessions.Step) {
	if s.cfg.Record == nil {
		return
	}
	s.begin()
	if _, err := s.cfg.Record.Step(st); err != nil {
		s.cfg.Log.Warn("a step could not be kept in the record of this session", "err", err)
	}
	if n := s.table.Len(); n != s.cleanedAt {
		s.cleanedAt = n
		if err := s.cfg.Record.Clean(s.table.HideKnown); err != nil {
			s.cfg.Log.Warn("what this session is for could not be gone through again", "err", err)
		}
	}
}

// decided adds to the record what an approver in InCentru Cloud decided on the change id.
func (s *server) decided(id, state string) {
	if s.cfg.Record == nil {
		return
	}
	err := s.cfg.Record.Decide(sessions.Decision{Approval: id, State: state, By: sessions.By{Kind: sessions.ByOrganisation}})
	if err != nil {
		s.cfg.Log.Warn("a decision could not be kept in the record of this session", "err", err)
	}
}

// recordStep adds a call of t to the record of the session: e, args and the answer m or callErr, with
// line its number in the reveal session. What it keeps is made of names and counts; of what the AI
// tool gave, only the names of the fields its action has and the placeholders of this session.
func (s *server) recordStep(t tool, e activity.Entry, args, m map[string]any, callErr error, line int) {
	if s.cfg.Record == nil {
		return
	}
	st, _ := m[stepKey].(sessions.Step)
	st.Line = line
	st.Approval, _ = m[approvalIDKey].(string)
	st.About = s.known(sentInput(t, args))
	for _, tok := range st.About {
		if from := s.table.From(tok); len(from) > 0 {
			if st.From == nil {
				st.From = map[string][]string{}
			}
			st.From[tok] = from
		}
	}
	conn := t.conn
	if conn == nil {
		if name, _ := args["connection"].(string); name != "" {
			conn, _ = s.find(args)
		} else if t.name == toolReadMore && e.Connection != "" {
			conn, _ = s.find(map[string]any{"connection": e.Connection})
		}
	}
	if conn != nil {
		st.System, st.Integration = conn.Name, conn.Connector
	}
	dry := e.DryRun && !t.readOnly
	answer := answerText(m)
	did := s.does(t, args, dry, answer, &st)
	if t.name == ToolAddAction && did == sessions.Changed && m[approvalKey] == nil {
		st.Found = new(int) // it was there already
	}

	why, _ := m[whyKey].(string)
	var rpc *rpcError
	switch {
	case did == sessions.Prep:
		st.What = did
	case errors.As(callErr, &rpc):
		st.What, st.Why = sessions.Refused, sessions.WhyInput
	case callErr != nil:
		st.What = sessions.Failed
	case m[approvalKey] == activity.ApprovalRequested:
		st.What = sessions.Asked
	case m[approvalKey] == activity.ApprovalRejected:
		st.What, st.Why = sessions.Refused, sessions.WhyApproval
	case m[refusedKey] == true || why != "":
		st.What, st.Why = sessions.Refused, why
	case st.What != "":
	case m["isError"] == true && did != sessions.Task && (st.Found == nil || *st.Found == 0):
		st.What = sessions.Failed
	default:
		st.What = did
	}
	if st.What != sessions.Changed && st.What != sessions.Read && st.What != sessions.Searched && did != sessions.Task {
		st.Found = nil
	}
	if st.What == sessions.Prep {
		st.About, st.From = nil, nil
	}
	if callErr == nil && st.What != sessions.Refused && t.name != toolShow {
		st.Hidden, st.Texts = masking.CountHidden(answer), masking.CountTexts(answer)
	}
	s.addStep(st)
}

// does says what a call of t that went well did, and puts the words for it on st.
func (s *server) does(t tool, args map[string]any, dry bool, answer string, st *sessions.Step) string {
	switch t.name {
	case toolSearch, toolFind:
		st.Found = found(answer)
		return sessions.Searched
	case toolReadMore:
		return sessions.Read
	case toolAsk:
		if field, _ := args["field"].(string); st.System != "" && s.isField(st.System, field) {
			st.Fields = []string{field}
		}
		return sessions.AskedToSee
	case toolShow:
		return sessions.Shown
	case toolFiles:
		return s.readFile(args, answer, st)
	case ToolAddAction:
		if args["action"] == nil { // it read how to write one
			return sessions.Prep
		}
		st.Title = addActionTitle
		return sessions.Changed
	case toolRunTask:
		if id, _ := args["task"].(string); id != "" && args["job"] == nil {
			if d, err := s.cfg.Tasks.Def(s.as(context.Background()), id); err == nil {
				st.Task, st.Title = d.ID, d.Title
				if d.Written != nil {
					st.Title = tasks.WrittenTitle
				} else if d.Own != nil {
					st.Title = s.cleanWords(d.Title)
				}
			}
		} else if args["job"] != nil {
			st.Title = tasks.WrittenTitle
		}
		if dry {
			return sessions.Tried
		}
		return sessions.Task
	case toolRunWorkflow:
		st.Title = s.cleanWords(st.Title)
		if dry {
			return sessions.Tried
		}
		return sessions.Task
	}
	if t.conn == nil {
		return sessions.Prep
	}
	st.Action = t.action.Key
	st.Title, _ = actionText(t)
	inputs := s.inputsOf(t, args)
	st.Fields = fieldsGiven(t.schema, inputs)
	if t.readOnly {
		st.Found = found(answer)
		return sessions.Read
	}
	action := &contract.Action{}
	if mod := connector.ModuleOf(t.c); mod != nil && mod.Actions[t.action.Key] != nil {
		action = mod.Actions[t.action.Key]
	}
	var first map[string]any
	if len(inputs) > 0 {
		first = inputs[0]
	}
	st.Does, _ = action.Kind(t.action.Key, first)
	if several, ok := args["inputs"].([]any); ok && st.Of == 0 {
		st.Of = len(several)
	}
	if dry {
		return sessions.Tried
	}
	return sessions.Changed
}

// filesTitle is the title of a step that read a file the user gave. The file's name can be a detail of
// somebody, so it is not in the record.
var filesTitle = i18n.F("Read a list you gave").English()

// readFile is does for a call of the files tool.
func (s *server) readFile(args map[string]any, answer string, st *sessions.Step) string {
	if args["file"] == nil && args["path"] == nil { // it read which files there are
		return sessions.Prep
	}
	st.Title = filesTitle
	if m, _ := args["match"].(map[string]any); m != nil {
		if conn, err := s.find(map[string]any{"connection": m["connection"]}); err == nil && conn != nil {
			st.System, st.Integration = conn.Name, conn.Connector
		}
	}
	for _, k := range []string{"where", "fields", "rows", "after", "count_by"} {
		if args[k] != nil && args["save_as"] == nil {
			st.Found = found(answer)
		}
	}
	return sessions.Read
}

// inputsOf are the inputs a call of an action gives.
func (s *server) inputsOf(t tool, args map[string]any) []map[string]any {
	several, ok := args["inputs"].([]any)
	if !ok {
		several = []any{args["input"]}
	}
	var out []map[string]any
	for _, v := range several {
		if in, ok := v.(map[string]any); ok {
			out = append(out, in)
		}
	}
	return out
}

// fieldsGiven are the keys of inputs that the action's own schema names. A key the AI tool made up
// could be anything, so it is left out.
func fieldsGiven(schema map[string]any, inputs []map[string]any) []string {
	in := schema
	props, _ := schema["properties"].(map[string]any)
	if inner, ok := props["input"].(map[string]any); ok {
		in = inner
	}
	names, _ := in["properties"].(map[string]any)
	var out []string
	for _, input := range inputs {
		for k, v := range input {
			if _, ok := names[k]; ok && v != nil && !slices.Contains(out, k) {
				out = append(out, k)
			}
		}
	}
	slices.Sort(out)
	return out
}

// isField reports whether the connection's settings know a field of that name.
func (s *server) isField(system, field string) bool {
	conns, _ := s.usable()
	for _, c := range conns {
		if c.Name == system {
			_, ok := c.Classes[field]
			return ok
		}
	}
	return false
}

// known are the placeholders of this session in text.
func (s *server) known(text string) []string {
	var out []string
	for _, tok := range masking.Tokens(text) {
		if len(s.table.Subset([]string{tok})) > 0 {
			out = append(out, tok)
		}
	}
	return out
}

// answerText is the first part of an answer.
func answerText(m map[string]any) string {
	content, _ := m["content"].([]map[string]any)
	if len(content) == 0 {
		return ""
	}
	text, _ := content[0]["text"].(string)
	return text
}

// found is how many things an answer with a list says it found: the count of a list sent cut, or
// the length of its longest list. It is nil for an answer without a list.
func found(answer string) *int {
	var v any
	if json.Unmarshal([]byte(answer), &v) != nil {
		return nil
	}
	n := -1
	var look func(v any, depth int)
	look = func(v any, depth int) {
		switch v := v.(type) {
		case []any:
			n = max(n, len(v))
		case map[string]any:
			if c, ok := v["count"].(float64); ok && (len(v) == 1 || v["rows"] != nil || v["groups"] != nil) {
				n = max(n, int(c))
				return
			}
			if depth < 2 {
				for _, in := range v {
					look(in, depth+1)
				}
			}
		}
	}
	look(v, 0)
	if n < 0 {
		return nil
	}
	return &n
}

// titleOf is the title of an action a manifest names.
func titleOf(c connector.Connector, key string) string {
	title, _ := actionText(tool{c: c, action: connector.Action{Key: key}})
	return title
}
