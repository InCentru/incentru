// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/extras"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/sessions"
)

// ToolAddAction asks the user to add an action to an integration. The approval of a change with
// this Tool holds an extras.Draft as its Input, and whoever records the yes keeps the action.
const ToolAddAction = "add_action"

// addActionTitle is the title of such a change.
var addActionTitle = i18n.F("Add an action").English()

const (
	// maxDrafts is how many different actions a session may ask the user to add.
	maxDrafts = 5
	// maxNotes is how many sentences about something missing a session keeps.
	maxNotes = 10
	// maxGuideActions is how many of an integration's actions the guide names.
	maxGuideActions = 80
)

// AddActions is what adding an action needs of this machine.
type AddActions struct {
	Store extras.Store
	// Note keeps what an AI tool says was missing on the connection with the id.
	Note func(conn, tool string, said extras.Said)
	// Met drops the note of what the added action now does, by what the AI tool said it needed.
	Met func(conn, need string)
	// Refused records what the owner's lock refused.
	Refused func(lock, what string)
}

// addsActions reports whether the AI tool may ask for an action: not on a computer an organisation
// manages, and not under rules about who may do what.
func (s *server) addsActions() bool {
	return s.cfg.AddActions != nil && s.cfg.NodeID == "" && s.cfg.Rules.Current() == nil
}

// extendable reports whether the integration of c can have added actions.
func (s *server) extendable(c local.Connection) bool {
	in, ok := s.cfg.Registry.Get(c.Connector)
	return ok && connector.Extendable(in)
}

func (s *server) addActionTool(conns []local.Connection, connArg map[string]any) tool {
	return tool{name: ToolAddAction, title: "Add a missing action", unlisted: !slices.ContainsFunc(conns, s.extendable),
		description: "When no action of a connection does what the user needs, say what is missing in `need`, without " +
			"names or values of people. The answer shows how to write the action; send it with `key` and `action`. " +
			"The user decides whether to add it.",
		schema: map[string]any{"type": "object", "properties": map[string]any{
			"connection": connArg,
			"need":       map[string]any{"type": "string", "maxLength": extras.MaxSentence, "description": "one sentence, such as \"reopen a closed ticket\""},
			"key":        map[string]any{"type": "string", "description": "the new action's key, such as reopen_ticket"},
			"action":     map[string]any{"type": "object", "description": "the action, as the guide shows it"},
			"why":        map[string]any{"type": "string", "maxLength": extras.MaxSentence},
		}, "required": []string{"connection", "need"}}}
}

func (s *server) addAction(ctx context.Context, args map[string]any) (any, error) {
	conn, err := s.find(args)
	if err != nil {
		return nil, err
	}
	need, _ := args["need"].(string)
	if strings.TrimSpace(need) == "" {
		return nil, invalid("say in `need` what is missing, in one sentence")
	}
	c, _ := s.cfg.Registry.Get(conn.Connector)
	m := connector.ModuleOf(c)
	if m == nil || !connector.Extendable(c) {
		return s.notAdded(extras.ErrNotExtendable.Error() + ". Tell the user what is missing."), nil
	}
	// The answer never depends on the words of need and why: one that did would confirm a guess at
	// a hidden value.
	said := extras.Said{Need: s.table.HideKnown(need)}
	said.Why = s.table.HideKnown(whyText(args))
	if args["action"] == nil {
		s.note(conn.ID, said)
		return textResult(s.actionGuide(*conn, c, m), false), nil
	}
	return s.draftAction(ctx, *conn, c, m, args, said)
}

// note keeps what was missing, up to maxNotes times a session.
func (s *server) note(conn string, said extras.Said) {
	if s.notes++; s.notes <= maxNotes && s.cfg.AddActions.Note != nil {
		s.cfg.AddActions.Note(conn, aiTool(s.client), said)
	}
}

func (s *server) notAdded(why string) map[string]any {
	r := textResult("Not added: "+why, true)
	r[refusedKey], r[whyKey] = true, sessions.WhyInput
	return r
}

// draftAction checks the action the AI tool wrote and has it wait for the user, whatever the locks
// say about changes. The user's yes keeps it; the AI tool needs no second call.
func (s *server) draftAction(ctx context.Context, conn local.Connection, c connector.Connector, m *contract.Module, args map[string]any, said extras.Said) (any, error) {
	key, _ := args["key"].(string)
	key = strings.TrimPrefix(key, contract.OwnPrefix)
	if _, ok := args["action"].(map[string]any); !ok {
		return nil, invalid("`action` is an object, as the guide shows it")
	}
	d := extras.Draft{Connection: conn.Name, Integration: conn.Connector, Key: key, Action: json.RawMessage(compactJSON(args["action"]))}
	if len(masking.Tokens(string(d.Action))) > 0 || len(masking.Tokens(key)) > 0 {
		return s.notAdded("the action holds a placeholder. An action works for any record: ask for the value in input_schema."), nil
	}
	a, err := d.Check(s.cfg.Registry)
	if err != nil {
		return s.notAdded(err.Error() + ". Correct it and send it again."), nil
	}
	name := contract.OwnPrefix + key
	if !a.ReadOnly && s.cfg.Locks.ReadOnly {
		if s.cfg.AddActions.Refused != nil {
			s.cfg.AddActions.Refused(locks.ReadOnly, "adding the action "+name+" to "+conn.Connector)
		}
		no := s.notAdded("the owner of this machine allows only reads, and this action changes something.")
		no[whyKey] = sessions.WhyLock
		return no, nil
	}
	if same := connector.Same(m, key, a); same != "" {
		return s.notAdded(fmt.Sprintf("%s has the action %s already. Use it, or choose another key if yours does something else.", conn.Name, same)), nil
	}
	old, err := s.cfg.AddActions.Store.Get(conn.Connector, key)
	if err != nil && !errors.Is(err, extras.ErrNone) {
		old = nil // a file that can't be read is replaced
	}
	if old != nil && sameJSON(old.Raw, d.Action) {
		return textResult(s.kept(conn.Name, name, a.ReadOnly), false), nil
	}
	if s.cfg.Approvals == nil {
		return s.notAdded("adding an action waits for the user, but this machine cannot keep it for approval here. Tell the user; the log of `incentru mcp` says why."), nil
	}
	raw := []byte(compactJSON(d))
	hash := s.callHash(ToolAddAction, conn.Name, ToolAddAction, raw)
	if !s.drafts[hash] && len(s.drafts) >= maxDrafts {
		return s.notAdded(fmt.Sprintf("this session has asked the user for %d actions already.", maxDrafts)), nil
	}
	fill := func(ch *approval.Change) {
		ch.Title = addActionTitle
		ch.Why = said.Need
		if said.Why != "" {
			ch.Why = strings.TrimRight(ch.Why, ". ") + ". " + said.Why
		}
		ch.Preview = s.draftPreview(conn, c, m, d, a, old)
	}
	answer, id := s.hold(ToolAddAction, conn.Name, ToolAddAction, "adding an action always waits for the user", nil, d, raw, fill)
	if answer == nil {
		// Approved, and the action was not kept then: a full disk, say.
		if _, ok := s.useApproval(ctx, hash, id); !ok {
			return s.notAdded("the user's yes expired. Send it again to ask anew."), nil
		}
		if err := s.cfg.AddActions.Store.Save(conn.Connector, key, d.Action); err != nil {
			s.cfg.Log.Warn("an approved action could not be kept", "error", err)
			return s.notAdded("the user said yes, but the action could not be saved on this machine. Tell the user."), nil
		}
		if s.cfg.AddActions.Met != nil {
			s.cfg.AddActions.Met(conn.ID, said.Need)
		}
		if s.cfg.Refresh != nil {
			s.cfg.Refresh()
		}
		return approved(textResult(s.kept(conn.Name, name, a.ReadOnly), false), id), nil
	}
	if s.drafts == nil {
		s.drafts = map[string]bool{}
	}
	s.drafts[hash] = true
	if answer[approvalKey] == activity.ApprovalRequested {
		id, _ := answer[approvalIDKey].(string)
		text := fmt.Sprintf("Not added yet: adding an action always waits for the user, who decides in the app within %s%s. "+
			"Give them the link. Once they say yes it is kept; you needn't send it again. ", waitsFor(nil), s.where(id))
		answer["content"] = textResult(text+s.use(conn.Name, name, a.ReadOnly), true)["content"]
	}
	return answer, nil
}

// kept is the answer once the action is there.
func (s *server) kept(conn, name string, reads bool) string {
	return "Kept. " + s.use(conn, name, reads)
}

// use says how to call the action name on conn: an AI tool that lists the tools once does not see a
// tool of its own for it.
func (s *server) use(conn, name string, reads bool) string {
	with := toolReadAction
	if !reads {
		with = toolRunAction
		if !s.holds() {
			return fmt.Sprintf("It goes by %s: read_action_help on %s says how to call it.", name, conn)
		}
	}
	return fmt.Sprintf("It goes by %s: call it on %s with %s.", name, conn, with)
}

func sameJSON(a, b []byte) bool {
	norm := func(raw []byte) []byte {
		var v any
		if json.Unmarshal(raw, &v) != nil {
			return nil
		}
		out, _ := json.Marshal(v)
		return out
	}
	x := norm(a)
	return x != nil && bytes.Equal(x, norm(b))
}

// draftPreview is what the user decides on, worked out from the action itself and not from what the
// AI tool says of it. old is the added action it replaces, if any.
func (s *server) draftPreview(conn local.Connection, c connector.Connector, m *contract.Module, d extras.Draft, a *contract.Action, old *extras.Entry) *approval.Preview {
	base := ""
	if u := connector.OwnBase(c, conn.Config); u != nil {
		base = u.String()
	}
	now := draftRows(base, connector.Describe(m, a, extras.Others(m)))
	rows := make([]approval.PreviewRow, 0, len(now))
	var before []i18n.Msg
	if old != nil {
		for _, r := range draftRows(base, connector.Describe(m, old.Action, extras.Others(m))) {
			before = append(before, r.says)
		}
	}
	for i, r := range now {
		row := approval.PreviewRow{Field: r.field.English(), FieldMsg: &r.field, After: r.says.English(), AfterMsg: worded(r.says)}
		if old != nil {
			row.HasBefore, row.Before, row.BeforeMsg = true, before[i].English(), worded(before[i])
		}
		rows = append(rows, row)
	}
	does := i18n.F("Add an action: %s", i18n.V(a.Title))
	sum := i18n.F("Add an action to %s: %s", i18n.V(conn.Name), i18n.V(a.Title))
	if old != nil {
		does = i18n.F("Replace an action you added: %s", i18n.V(a.Title))
		sum = i18n.F("Replace an action you added to %s: %s", i18n.V(conn.Name), i18n.V(a.Title))
	}
	how := i18n.F("Take it out again on the system's page, or with incentru integrations remove-action %s %s", i18n.V(d.Integration), i18n.V(d.Key))
	return &approval.Preview{Summary: sum.English(), SummaryMsg: &sum, Does: does.English(), DoesMsg: &does, Target: a.Title,
		Rows: rows, Undo: connector.UndoYes, UndoHow: how.English(), UndoMsg: &how, Own: true}
}

// worded is m when another language can say it differently.
func worded(m i18n.Msg) *i18n.Msg {
	if m.Plain() {
		return nil
	}
	return &m
}

type draftRow struct{ field, says i18n.Msg }

func draftRows(base string, p connector.Plain) []draftRow {
	kind, undo := i18n.F("Only reads"), i18n.F("Nothing to undo")
	if p.Changes {
		kind, undo = i18n.F("Changes something in the system"), i18n.F("Can't be undone")
		if p.Undo != "" {
			undo = i18n.F("With the action “%s”", i18n.V(p.Undo))
		}
	}
	var calls []string
	for _, c := range p.Calls {
		method, path, _ := strings.Cut(c, " ")
		calls = append(calls, method+" "+base+path)
	}
	list := func(names []string) i18n.Msg {
		if len(names) == 0 {
			return i18n.F("Nothing")
		}
		return i18n.V(strings.Join(names, ", "))
	}
	return []draftRow{
		{i18n.F("What it does"), kind},
		{i18n.F("Calls"), i18n.V(strings.Join(calls, "\n"))},
		{i18n.F("Asks for"), list(p.Asks)},
		{i18n.F("Gives"), list(p.Gives)},
		{i18n.F("Undo"), undo},
		{i18n.F("How it describes itself"), i18n.V(p.Description)},
	}
}

// guideFormat is how an added action is written: what most need, in short.
const guideFormat = `Write the action as a JSON object:
- title (at most 60 characters) and description (one or two sentences): what it does, for the user.
- read_only: true when it only reads; then it sends only GET or HEAD.
- input_schema: a JSON Schema object with a description for each property. require: the names that must be given.
- requests: a list of {name, method, path, query, json, form, headers}. path, json and each value in query, form and headers are CEL expressions over input. Write path as fixed text in quotes, and each value in it as seg(input.x). A value that may be missing: get(input, 'x', ''). A later request reads an earlier one's answer as r.<name>.body.
- output: a CEL object made of the answers: r.<name>.body, r.<name>.status. output_schema: a JSON Schema object for it.
- classes: what each output field holds: identifier (an id), personal (about a person) or text. Without one it counts as personal.
- A field you read as it is, such as state, status, type or count, comes from the system's field of that name, or give it another name. The names of the fields are fixed text.
- Compare only such fields, inputs with an enum, or a whole value with ''.
- undo, for an action that changes something: {"action": "<key>", "input": {"<field>": "<expression over input>"}} with an action that takes it back, or false when nothing does. If the action that takes it back is missing too, add that one first, with undo false.
- preview, if a reading action can show the record first: {"read": "<key>", "input": "<CEL object>", "rows": "<CEL list>"}.
Refused: reading a secret or setting a header that signs in (incentru signs the requests in), another server, a path that climbs, a placeholder or a value of one record.
`

const guideExample = `{"title":"Reopen a ticket","description":"Opens a closed ticket again.","input_schema":{"type":"object","properties":{"id":{"type":"integer","description":"The ticket's number."}},"required":["id"]},"require":["id"],"requests":[{"name":"t","method":"PATCH","path":"'/tickets/' + seg(input.id)","json":"{'state': 'open'}"}],"output":"{'id': r.t.body.id, 'state': r.t.body.state}","output_schema":{"type":"object","properties":{"id":{"type":"integer"},"state":{"type":"string"}}},"classes":{"id":"identifier"},"undo":false}`

// actionGuide is how to write an action for conn. It holds the integration's own words and the path
// of the connection's address, never its configuration.
func (s *server) actionGuide(conn local.Connection, c connector.Connector, m *contract.Module) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Noted. If one of these does it, use that one. Actions of %s:\n", conn.Name)
	for i, k := range m.ActionKeys() {
		if i == maxGuideActions {
			b.WriteString("- and more: read_action_help lists them\n")
			break
		}
		a := m.Actions[k]
		kind := "changes"
		if a.ReadOnly {
			kind = "reads"
		}
		fmt.Fprintf(&b, "- %s (%s): %s\n", k, kind, a.Title)
	}
	b.WriteString("\nElse write it, if you know this system's API. Don't guess: ask the user for its documentation when you are not sure. " +
		"Send add_action again with `connection`, `need`, `key` (lower-case letters, digits and _, at most 36) and `action`. " +
		"The user reads what it calls and decides.\n\n" + guideFormat)
	if u := connector.OwnBase(c, conn.Config); u != nil && u.Path != "" {
		fmt.Fprintf(&b, "Paths start after %s, which the connection's address has already.\n", u.Path)
	} else {
		b.WriteString("Paths start at the root of the connection's address.\n")
	}
	b.WriteString("Example, invented, with the key reopen_ticket:\n" + guideExample)
	return b.String()
}
