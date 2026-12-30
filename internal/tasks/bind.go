// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
)

// InputError says an input is missing or not what its type takes.
type InputError struct {
	Input string
	Msg   i18n.Msg
}

func (e *InputError) Error() string { return e.Msg.English() }

// check turns the person's inputs into the values the task's steps see, before they are bound
// to a connection: numbers, yes or no, lists, periods, moments. People and records stay as given.
//
// left are the numbers and yes or no the person left empty that have no default. A step's
// expressions see them as 0 and false, but nobody chose those values: they are not sent to an
// action as if someone had (leaveOut, actionTask).
func check(inputs []contract.TaskInput, raw map[string]any, now time.Time) (out map[string]any, left []string, err error) {
	out = map[string]any{}
	for _, in := range inputs {
		v, given := raw[in.Key]
		if in.Type == contract.NewPassword {
			// Whatever was given: the password is made when the step that sends it runs.
			out[in.Key] = MadeMarker
			continue
		}
		if !given || empty(v) {
			v = in.Default
		}
		if empty(v) {
			if in.Required {
				return nil, nil, &InputError{in.Key, i18n.F("Fill in %s.", i18n.M(in.Label))}
			}
			if !contract.IsIndexKind(in.Type) {
				out[in.Key] = zero(in.Type)
			}
			if in.Type == "number" || in.Type == "yes_no" {
				left = append(left, in.Key)
			}
			continue
		}
		bad := &InputError{in.Key, i18n.F("%s is not filled in the right way.", i18n.M(in.Label))}
		switch in.Type {
		case "number":
			switch x := v.(type) {
			case float64:
				out[in.Key] = x
			case int:
				out[in.Key] = float64(x)
			case string:
				f, err := strconv.ParseFloat(strings.TrimSpace(strings.ReplaceAll(x, ",", ".")), 64)
				if err != nil {
					return nil, nil, bad
				}
				out[in.Key] = f
			default:
				return nil, nil, bad
			}
		case "yes_no":
			switch x := v.(type) {
			case bool:
				out[in.Key] = x
			case string:
				switch strings.ToLower(strings.TrimSpace(x)) {
				case "true", "yes", "on", "1":
					out[in.Key] = true
				case "false", "no", "off", "0":
					out[in.Key] = false
				default:
					return nil, nil, bad
				}
			default:
				return nil, nil, bad
			}
		case "list":
			switch x := v.(type) {
			case []any:
				out[in.Key] = x
			case string:
				out[in.Key] = splitList(x)
			default:
				return nil, nil, bad
			}
			if len(in.Options) > 0 {
				var chosen []any
				for _, x := range out[in.Key].([]any) {
					s := fmt.Sprint(x)
					if !offers(in, s) {
						return nil, nil, bad
					}
					if !slices.Contains(chosen, any(s)) {
						chosen = append(chosen, s)
					}
				}
				out[in.Key] = chosen
			}
		case "choice":
			s := fmt.Sprint(v)
			if !offers(in, s) {
				return nil, nil, bad
			}
			out[in.Key] = s
		case "period":
			p, ok := period(v, now)
			if !ok {
				return nil, nil, bad
			}
			out[in.Key] = p
		case "datetime":
			s, ok := v.(string)
			if !ok {
				return nil, nil, bad
			}
			out[in.Key] = moment(s, now.Location())
		case "long_text":
			s, ok := v.(string)
			if !ok {
				out[in.Key] = v
				continue
			}
			// A form for an action that takes an object sends it as JSON text.
			if t := strings.TrimSpace(s); !in.Plain && (strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[")) {
				var j any
				if json.Unmarshal([]byte(t), &j) == nil {
					out[in.Key] = j
					continue
				}
			}
			out[in.Key] = s
		default:
			if contract.IsIndexKind(in.Type) {
				out[in.Key] = v
				continue
			}
			switch v.(type) {
			case string, float64, bool:
				out[in.Key] = fmt.Sprint(v)
			default:
				return nil, nil, bad
			}
		}
	}
	return out, left, nil
}

func empty(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(x) == ""
	case []any:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	}
	return false
}

// passedOn is the input a step's expression passes on as it is, such as input.days or
// int(input.days), and "" for any other expression.
func passedOn(expr string) string {
	if m := bareInput.FindStringSubmatch(strings.TrimSpace(expr)); m != nil && (m[1] == "") == (m[3] == "") {
		return m[2]
	}
	return ""
}

var bareInput = regexp.MustCompile(`^((?:int|double|dyn)\()?input\.(\w+)(\))?$`)

// leaveOut is the task without the step inputs that only pass on an input left empty, so the
// action's own default applies there.
func leaveOut(t contract.Task, left []string) contract.Task {
	if len(left) == 0 {
		return t
	}
	t.Steps = slices.Clone(t.Steps)
	for i, st := range t.Steps {
		in := maps.Clone(st.Input)
		maps.DeleteFunc(in, func(_, expr string) bool { return slices.Contains(left, passedOn(expr)) })
		t.Steps[i].Input = in
	}
	return t
}

func zero(typ string) any {
	switch typ {
	case "number":
		return 0.0
	case "yes_no":
		return false
	case "list":
		return []any{}
	}
	return ""
}

// moment is a datetime input's value: a day and time without a time zone gets the seconds and the
// offset loc has at that moment, and a day alone is its first moment. Any other text, such as one
// that names its time zone, stays as given.
func moment(text string, loc *time.Location) string {
	for _, layout := range []string{"2006-01-02T15:04", "2006-01-02T15:04:05", "2006-01-02 15:04", time.DateTime, time.DateOnly} {
		if t, err := time.ParseInLocation(layout, strings.TrimSpace(text), loc); err == nil {
			return t.Format(time.RFC3339)
		}
	}
	return text
}

// period is a period input's value: {from, to} as dates, from a period's key or as given.
func period(v any, now time.Time) (map[string]any, bool) {
	const day = "2006-01-02"
	if m, ok := v.(map[string]any); ok {
		from, _ := m["from"].(string)
		to, _ := m["to"].(string)
		return map[string]any{"from": from, "to": to}, from != "" && to != ""
	}
	key, _ := v.(string)
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	var from, to time.Time
	switch key {
	case "this_month":
		from, to = first, now
	case "last_month":
		from, to = first.AddDate(0, -1, 0), first.AddDate(0, 0, -1)
	case "last_week":
		monday := time.Date(now.Year(), now.Month(), now.Day()-(int(now.Weekday())+6)%7, 0, 0, 0, 0, now.Location())
		from, to = monday.AddDate(0, 0, -7), monday.AddDate(0, 0, -1)
	case "last_7_days":
		from, to = now.AddDate(0, 0, -7), now
	case "last_30_days":
		from, to = now.AddDate(0, 0, -30), now
	default:
		return nil, false
	}
	return map[string]any{"from": from.Format(day), "to": to.Format(day), "key": key}, true
}

func notReadMsg(conn string) i18n.Msg {
	return i18n.F("The list of people in %s has not been read, so incentru cannot tell who has an account there. Refresh it (incentru index refresh), or leave %s out.", i18n.V(conn), i18n.V(conn))
}

func refusedMsg(conn string) i18n.Msg {
	return i18n.F("%s does not let incentru read its list of people, so incentru cannot tell who has an account there. Let it read the list, or leave %s out.", i18n.V(conn), i18n.V(conn))
}

// IsUnread says m is why a system is blocked whose list of people is not known. It names nothing
// but the system.
func IsUnread(m i18n.Msg) bool { return m.Key == notReadMsg("").Key || m.Key == refusedMsg("").Key }

// peopleKnown says whether the system's list of people tells who has an account there, and whether
// the system refused it. snap is what the index knows of c's system.
func peopleKnown(c Conn, snap *index.Snapshot) (known, refused bool) {
	m := c.Module()
	if m == nil || m.Index == nil || !slices.ContainsFunc(m.Index.Kinds, func(k contract.IndexKind) bool { return k.Kind == index.KindPerson }) {
		return snap != nil, false
	}
	read, refused := snap.PeopleRead()
	return read && !refused, refused
}

// unread blocks the system when its list of people is not known and its steps need more of a
// person who was not found there than was given. A step that needs only what was given, such as a
// login, runs: the system itself says whether there is such an account.
func (s *System) unread(inputs []contract.TaskInput, given map[string]any, searcher *index.Searcher) {
	m := s.conn.Module()
	if s.LeftOut != nil || m == nil || m.Index == nil {
		return
	}
	known, refused := peopleKnown(s.conn, snapOf(searcher, s.conn))
	if known || !slices.ContainsFunc(inputs, func(in contract.TaskInput) bool {
		b, _ := s.Bound[in.Key].(map[string]any)
		return in.Type == index.KindPerson && !empty(given[in.Key]) && b["found"] != true && needsList(s.Spec, in.Key, b)
	}) {
		return
	}
	if refused {
		s.Blocked = note(refusedMsg(s.Conn))
	} else {
		s.Blocked = note(notReadMsg(s.Conn))
	}
}

// needsList says a step of the task reads something of the person given for the input key that b,
// what is known without the system's list of people, does not hold.
func needsList(t contract.Task, key string, b map[string]any) bool {
	reads := regexp.MustCompile(`\binput\.` + regexp.QuoteMeta(key) + `\b(?:\.(\w+))?`)
	return slices.ContainsFunc(t.Steps, func(cs contract.Step) bool {
		for _, expr := range cs.Exprs() {
			for _, m := range reads.FindAllStringSubmatch(expr, -1) {
				if !slices.Contains([]string{"name", "email", "login", "id"}, m[1]) || empty(b[m[1]]) {
					return true
				}
			}
		}
		return false
	})
}

// bind binds the checked inputs to connection c: a person becomes their account there, a
// record is found in its own system. left is why the connection is left out, when a required
// person or record is not there.
func bind(inputs []contract.TaskInput, checked map[string]any, c Conn, s *index.Searcher) (map[string]any, *i18n.Msg) {
	out := make(map[string]any, len(checked))
	for k, v := range checked {
		out[k] = v
	}
	snap := snapOf(s, c)
	people, _ := peopleKnown(c, snap)
	for _, in := range inputs {
		if !contract.IsIndexKind(in.Type) {
			continue
		}
		v := checked[in.Key]
		var b map[string]any
		var name string
		if in.Type == index.KindPerson {
			b, name = bindPerson(v, c, s, snap)
			if in.AdminApart {
				apart(b)
			}
		} else {
			b, name = bindRecord(in.Type, v, c, snap)
		}
		out[in.Key] = b
		listed := snap != nil
		if in.Type == index.KindPerson {
			listed = people
		}
		if in.Required && b["found"] != true && (listed || b["elsewhere"] == true) {
			var m i18n.Msg
			switch {
			case b["elsewhere"] == true:
				m = i18n.F("%s is in another system.", i18n.V(name))
			case in.Type == index.KindPerson:
				m = i18n.F("%s has no account in %s.", i18n.V(name), i18n.V(c.Name))
			default:
				m = i18n.F("%s is not in %s.", i18n.V(name), i18n.V(c.Name))
			}
			return out, &m
		}
		delete(b, "elsewhere")
	}
	return out, nil
}

// snapOf is what the index knows of the connection's system, or nil.
func snapOf(s *index.Searcher, c Conn) *index.Snapshot {
	var snap *index.Snapshot
	if s != nil {
		for _, sn := range s.Snaps {
			if sn.Conn == c.ID || sn.ConnName == c.Name {
				snap = sn
			}
		}
	}
	return snap
}

func noPerson() map[string]any {
	return map[string]any{"found": false, "name": "", "email": "", "login": "", "id": "", "groups": []any{},
		"admin": false, "admin_groups": []any{}, "roles": []any{}}
}

// apart takes the groups and roles that give administrator rights out of a person's groups and
// roles: the groups are then only in admin_groups.
func apart(b map[string]any) {
	groups, _ := b["groups"].([]any)
	admin, _ := b["admin_groups"].([]any)
	b["groups"] = slices.DeleteFunc(slices.Clone(groups), func(g any) bool { return slices.Contains(admin, g) })
	roles, _ := b["roles"].([]any)
	b["roles"] = slices.DeleteFunc(slices.Clone(roles), func(r any) bool { return connector.AdminName(fmt.Sprint(r)) })
}

// personOf is the person an input picks, by the index's id, or by an email, a login or an id.
func personOf(v any, s *index.Searcher) *index.Person {
	if s == nil {
		return nil
	}
	switch x := v.(type) {
	case map[string]any:
		if id, _ := x["person"].(string); id != "" || x["kind"] != index.KindPerson {
			return s.People.ByID[id]
		}
		return holderOf(x, s)
	case string:
		return personBy(s, strings.TrimSpace(x))
	}
	return nil
}

// holderOf is whose account a thing of the index is, such as one a routine noticed a change of: it
// names the account by its id and its system.
func holderOf(account map[string]any, s *index.Searcher) *index.Person {
	id, _ := account["id"].(string)
	system, _ := account["system"].(string)
	i := slices.IndexFunc(s.Snaps, func(sn *index.Snapshot) bool { return sn.ConnName == system })
	if id == "" || i < 0 {
		return nil
	}
	return s.People.Of(s.Snaps[i].Conn, id)
}

// accountsMeant are the keys of the accounts in c's system that a picked person was given with.
// Someone can have several accounts in one system, and a task must not touch another one than
// the one that was meant. There are none when it was left open.
func accountsMeant(v any, c Conn) []string {
	x, _ := v.(map[string]any)
	list, _ := x["accounts"].([]any)
	var out []string
	for _, k := range list {
		if key, ok := k.(string); ok && strings.HasPrefix(key, c.ID+"/") {
			out = append(out, key)
		}
	}
	return out
}

func bindPerson(v any, c Conn, s *index.Searcher, snap *index.Snapshot) (map[string]any, string) {
	b := noPerson()
	if empty(v) {
		return b, ""
	}
	p := personOf(v, s)
	given := ""
	switch x := v.(type) {
	case map[string]any:
		for _, k := range []string{"person", "email", "login"} {
			if given, _ = x[k].(string); given != "" {
				break
			}
		}
	case string:
		given = strings.TrimSpace(x)
	}
	if p == nil {
		if strings.Contains(given, "@") {
			b["email"] = given
		} else {
			b["login"], b["id"] = given, given
		}
		b["name"] = given
		return b, given
	}
	b["name"], b["email"] = p.Name, p.Email
	meant := accountsMeant(v, c)
	for _, r := range p.Accounts {
		if r.Snap.Conn != c.ID && r.Snap.ConnName != c.Name || len(meant) > 0 && !slices.Contains(meant, r.Key()) {
			continue
		}
		a := r.Account
		groups := groupIDs(r.Snap, a)
		email := a.Email
		if all := a.AllEmails(); email == "" && len(all) > 0 {
			email = all[0]
		}
		if email == "" {
			email = p.Email
		}
		name := a.Name
		if name == "" {
			name = p.Name
		}
		roles := []any{}
		for _, r := range a.Roles {
			roles = append(roles, r)
		}
		return map[string]any{"found": true, "name": name, "email": email, "login": a.Login, "id": a.ID, "groups": groups,
			"admin": a.Admin, "admin_groups": adminGroups(r.Snap, groups), "roles": roles}, name
	}
	return b, p.Name
}

// personBy finds the person with an account whose email, login or id is given.
func personBy(s *index.Searcher, given string) *index.Person {
	g := strings.ToLower(given)
	for _, p := range s.People.List {
		for _, r := range p.Accounts {
			a := r.Account
			if slices.Contains(a.AllEmails(), g) || strings.EqualFold(a.Login, given) || a.ID == given {
				return p
			}
		}
	}
	return nil
}

func bindRecord(kind string, v any, c Conn, snap *index.Snapshot) (map[string]any, string) {
	b := map[string]any{"found": false, "id": "", "title": "", "state": "", "url": "", "system": c.Name, "kind": kind}
	if empty(v) {
		return b, ""
	}
	id := ""
	switch x := v.(type) {
	case map[string]any:
		id = fmt.Sprint(x["id"])
		if sys, _ := x["system"].(string); sys != "" && sys != c.Name && sys != c.ID {
			b["id"], b["system"], b["elsewhere"] = id, sys, true
			return b, id
		}
	case float64:
		id = idText(x)
	default:
		id = fmt.Sprint(x)
	}
	b["id"] = id
	if snap != nil && kind == index.KindGroup {
		// A group is given by its id, its email or its name.
		for _, g := range snap.Groups {
			if g.ID == id || (g.Email != "" && strings.EqualFold(g.Email, strings.TrimSpace(id))) {
				return foundGroup(b, g)
			}
		}
		for _, g := range snap.Groups {
			if g.Name != "" && strings.EqualFold(g.Name, strings.TrimSpace(id)) {
				return foundGroup(b, g)
			}
		}
	}
	if snap != nil {
		// Two kinds of things can share an id: the kind that is asked for goes first.
		at := slices.IndexFunc(snap.Records, func(r index.Record) bool { return r.ID == id && r.Kind == kind })
		if at < 0 {
			at = slices.IndexFunc(snap.Records, func(r index.Record) bool { return r.ID == id })
		}
		if at >= 0 {
			r := snap.Records[at]
			b["found"], b["title"], b["state"], b["url"], b["kind"] = true, r.Title, r.State, r.URL, r.Kind
			return b, r.Title
		}
	}
	if snap == nil {
		// Without an index of the system, the id is taken as given.
		b["found"] = true
	}
	return b, id
}

// adminGroups are those of the groups, by id, that give administrator rights: the system says
// so, or their name does.
func adminGroups(snap *index.Snapshot, ids []any) []any {
	out := []any{}
	for _, id := range ids {
		name, admin := fmt.Sprint(id), false
		for _, g := range snap.Groups {
			if g.ID == id {
				admin = g.Admin
				if g.Name != "" {
					name = g.Name
				}
			}
		}
		if admin || connector.AdminName(name) {
			out = append(out, id)
		}
	}
	return out
}

func foundGroup(b map[string]any, g index.Group) (map[string]any, string) {
	title := g.Name
	if title == "" {
		title = g.Email
	}
	if title == "" {
		title = g.ID
	}
	b["found"], b["id"], b["title"], b["url"], b["email"] = true, g.ID, title, g.URL, g.Email
	return b, title
}

// settings are a connection's settings without its secrets, for a step's conn.
func settings(c Conn) map[string]any {
	out := map[string]any{}
	for k, v := range c.Config {
		if m, ok := v.(map[string]any); ok {
			if _, secret := m["secret_ref"]; secret {
				continue
			}
		}
		out[k] = v
	}
	return out
}

// memberKeys are what a group may list the account as, in small letters: its addresses, id and
// login.
func memberKeys(a *index.Account) map[string]bool {
	keys := map[string]bool{}
	for _, k := range append(a.AllEmails(), a.ID, a.Login) {
		if k = strings.ToLower(strings.TrimSpace(k)); k != "" {
			keys[k] = true
		}
	}
	return keys
}

// groupIDs are the ids of the account's groups in its system: the groups that list it as a
// member, and the ones the system lists on the account, by id or name.
func groupIDs(snap *index.Snapshot, a *index.Account) []any {
	keys := memberKeys(a)
	out := []any{}
	add := func(id string) {
		if id != "" && !slices.Contains(out, any(id)) {
			out = append(out, id)
		}
	}
	for _, g := range snap.Groups {
		if slices.ContainsFunc(g.Members, func(m string) bool { return keys[strings.ToLower(strings.TrimSpace(m))] }) {
			add(g.ID)
		}
	}
	for _, name := range a.Groups {
		id := name
		for _, g := range snap.Groups {
			if g.ID == name || strings.EqualFold(g.Name, name) {
				id = g.ID
			}
		}
		add(id)
	}
	return out
}
