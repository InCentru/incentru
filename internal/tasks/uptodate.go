// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
)

// UpToDate is the id of the task that makes other systems say of one person or thing what the
// system that is right says.
const UpToDate = PrefixRecipe + contract.RecipeUpToDate

const (
	// againTime is how long one system may take to say what it has now, and maxAgain how many of its
	// groups it is asked about.
	againTime = 10 * time.Second
	maxAgain  = 20
	// listFresh is how old a list may be before the person is told that it is what was compared.
	listFresh = time.Hour
)

// Match is what a system changes to agree with the one that is right.
type Match struct {
	Right string `json:"right"`
	// Lines are the details that differ and that the steps change, with what each system said.
	Lines []MatchLine `json:"lines,omitempty"`
}

// MatchLine is one detail a step changes.
type MatchLine struct {
	Step   string `json:"step"`
	Detail string `json:"detail"`
	From   string `json:"from"` // what the system says now
	To     string `json:"to"`   // what the system that is right says
}

// May says whether what the side from says of the line may be used to change the system called to,
// for whoever asks. It is nil for a person at this machine.
type May func(c *index.Comparer, cmp *index.Comparison, l *index.Line, from *index.LineValue, to string) bool

// matching is a system's part of the task, worked out from the comparison.
type matching struct {
	*Match
	left *i18n.Msg
	// input is what the steps read as input.match, by step, and groups the lists of the person.
	input  map[string]any
	groups map[string][]any
	// says are the steps' titles with their values, and warn what to know of a step, by its key,
	// or of one group, by the step's key, "/" and the group's id.
	says map[string]i18n.Msg
	warn map[string][]i18n.Msg
}

func isUpToDate(d Def) bool { return d.ID == UpToDate }

// matchParts gives the task a part for each connection that can change something. Its steps are all
// the actions it could use there, so that whatever asks what the task may do sees them.
func matchParts(d Def, cs []Conn, s *index.Searcher) Def {
	for i := range d.Inputs {
		switch in := &d.Inputs[i]; in.Key {
		case "right":
			in.Type = "choice"
			for _, c := range cs {
				if snapOf(s, c) != nil {
					in.Options = append(in.Options, contract.Option{Value: c.Name, Label: c.Name})
				}
			}
			if len(in.Options) < 2 {
				return d
			}
		case "ref", "details":
			in.More = true
		}
	}
	for _, c := range cs {
		m := c.Module()
		if m == nil || snapOf(s, c) == nil {
			continue
		}
		t := contract.Task{Key: contract.RecipeUpToDate, Title: d.Title, Recipe: contract.RecipeUpToDate}
		add := func(action string) {
			if a := m.Actions[action]; a != nil && !slices.ContainsFunc(t.Steps, func(st contract.Step) bool { return st.Action == action }) {
				t.Steps = append(t.Steps, contract.Step{Key: action, Title: a.Title, Action: action, Optional: true, Off: true})
			}
		}
		if spec := indexOf(c); spec != nil {
			for _, k := range spec.Kinds {
				for _, set := range k.Set {
					add(set.Action)
				}
				for _, f := range k.Facts {
					if f.Set != nil {
						add(f.Set.Action)
					}
				}
			}
		}
		for _, list := range []string{newGroups, newAdminGroups, oldGroups, oldAdminGroups} {
			steps, _ := groupSteps(m, list)
			for _, st := range steps {
				add(st.Action)
			}
		}
		if len(t.Steps) > 0 {
			slices.SortFunc(t.Steps, func(a, b contract.Step) int { return strings.Compare(a.Key, b.Key) })
			d.Parts = append(d.Parts, Part{Conn: c, Task: t})
		}
	}
	return d
}

// indexOf is what the connection lists: what its integration says, or else the connection itself.
func indexOf(c Conn) *contract.Index {
	m := c.Module()
	switch {
	case m != nil && m.Index != nil:
		return m.Index
	case c.Index != nil:
		return c.Index.Spec
	}
	return nil
}

func moduleOfSnap(cs []Conn) func(*index.Snapshot) *contract.Module {
	return func(s *index.Snapshot) *contract.Module {
		i := slices.IndexFunc(cs, func(c Conn) bool { return c.ID == s.Conn })
		if i < 0 || cs[i].Module() == nil {
			return nil
		}
		own := *cs[i].Module()
		own.Index = indexOf(cs[i])
		return &own
	}
}

// matched works out what each system has to change to say what the right one does, and gives the
// task with exactly those steps. The systems with nothing to change are left out of it, or say why.
func (e *Engine) matched(ctx context.Context, d Def, req Request, prepare Prepare, from planFrom) (Def, error) {
	if _, _, err := check(d.Inputs, req.Inputs, e.cfg.Now()); err != nil {
		return d, err
	}
	cs, err := from.conns(ctx)
	if err != nil {
		return d, err
	}
	if from.searcher == nil {
		return d, &InputError{Msg: i18n.F("incentru has not read the lists of your systems yet.")}
	}
	c := &index.Comparer{Searcher: from.searcher, Module: moduleOfSnap(cs)}
	if e.cfg.Pairs != nil {
		if c.Pairs, err = e.cfg.Pairs(); err != nil {
			return d, err
		}
	}
	about, details, err := e.meant(c, d, req, prepare)
	if err != nil {
		return d, err
	}
	name := fmt.Sprint(req.Inputs["right"])
	right, err := rightSide(about, name)
	if err != nil {
		return d, err
	}
	about, notes := e.compareAgain(ctx, c, about, right, d.Parts)
	// A thing that has another name or key now can be one of another set of things.
	if right, err = rightSide(about, name); err != nil {
		return d, err
	}

	var parts []Part
	for _, p := range d.Parts {
		var here []int
		for i, s := range about.Sides {
			if s.Snap.Conn == p.Conn.ID {
				here = append(here, i)
			}
		}
		if len(here) == 0 || p.Conn.ID == about.Sides[right].Snap.Conn {
			continue
		}
		p.match = &matching{Match: &Match{Right: name}, input: map[string]any{}, groups: map[string][]any{}, says: map[string]i18n.Msg{}, warn: map[string][]i18n.Msg{}}
		p.Task.Steps = nil
		if len(here) > 1 {
			p.match.left = note(i18n.F("There are two accounts of this person in %s, so incentru cannot tell which one to change.", i18n.V(p.Conn.Name)))
		} else {
			b := &matcher{e: e, ctx: ctx, c: c, cmp: about, right: right, to: here[0], part: &p, details: details, may: req.May, notes: notes}
			if err := b.build(); err != nil {
				return d, err
			}
		}
		parts = append(parts, p)
	}
	if len(parts) == 0 {
		return d, &InputError{Msg: i18n.F("No other system has them and can be changed here.")}
	}
	d.Parts = parts
	return d, nil
}

// meant is the comparison of the person or thing of the request, and the details it names. What an
// AI tool gives can hold placeholders, which are filled in for one system at a time: the first that
// tells who is meant counts.
func (e *Engine) meant(c *index.Comparer, d Def, req Request, prepare Prepare) (*index.Comparison, []string, error) {
	given := []map[string]any{req.Inputs}
	if prepare != nil {
		given = nil
		for _, s := range c.Searcher.Snaps {
			if in, err := prepare(s.ConnName, req.Inputs); err == nil {
				given = append(given, in)
			}
		}
	}
	var about *index.Comparison
	var details []string
	for _, in := range given {
		if empty(in["person"]) == empty(in["ref"]) {
			return nil, nil, &InputError{"person", i18n.F("Choose one person or one thing.")}
		}
		if about == nil {
			if p := personOf(in["person"], c.Searcher); p != nil {
				about = c.Person(p)
			} else if ref := strings.TrimSpace(fmt.Sprint(in["ref"])); !empty(in["ref"]) {
				if snap, g, r := thingOf(c.Searcher, ref, fmt.Sprint(in["right"])); snap != nil {
					about = c.Thing(snap, g, r)
				}
			}
		}
		switch x := in["details"].(type) {
		case []any:
			for _, v := range x {
				details = append(details, fmt.Sprint(v))
			}
		case string:
			for _, v := range splitList(x) {
				details = append(details, fmt.Sprint(v))
			}
		}
	}
	if about == nil {
		return nil, nil, &InputError{"person", i18n.F("Nobody and nothing in your systems matches what you gave.")}
	}
	if !about.Several() {
		return nil, nil, &InputError{"person", i18n.F("Only one of your systems has them, so there is nothing to compare.")}
	}
	return about, details, nil
}

// thingOf is the thing with the ref, or else the only group or record of the system with that id or
// title.
func thingOf(s *index.Searcher, ref, system string) (*index.Snapshot, *index.Group, *index.Record) {
	if snap, g, r := s.Thing(ref); snap != nil {
		return snap, g, r
	}
	var found []index.Side
	for _, snap := range s.Snaps {
		if snap.ConnName != system {
			continue
		}
		for i := range snap.Groups {
			if g := &snap.Groups[i]; g.ID == ref || index.Fold(g.Name) == index.Fold(ref) {
				found = append(found, index.Side{Snap: snap, Group: g})
			}
		}
		for i := range snap.Records {
			if r := &snap.Records[i]; r.ID == ref || index.Fold(r.Title) == index.Fold(ref) {
				found = append(found, index.Side{Snap: snap, Record: r})
			}
		}
	}
	if len(found) != 1 {
		return nil, nil, nil
	}
	return found[0].Snap, found[0].Group, found[0].Record
}

// rightSide is the place of the system that is right among the sides.
func rightSide(cmp *index.Comparison, system string) (int, error) {
	at, n := -1, 0
	for i, s := range cmp.Sides {
		if s.Snap.ConnName == system {
			at = i
			n++
		}
	}
	switch n {
	case 0:
		return 0, &InputError{"right", i18n.F("%s does not have them. Choose a system that does.", i18n.V(system))}
	case 1:
		return at, nil
	}
	return 0, &InputError{"right", i18n.F("%s has two accounts of this person, so incentru cannot tell which one is right.", i18n.V(system))}
}

// compareAgain asks the systems for what they have now and compares again. A system that does not
// say keeps what its list says, with a note, by connection, when that is not recent.
func (e *Engine) compareAgain(ctx context.Context, c *index.Comparer, cmp *index.Comparison, right int, parts []Part) (*index.Comparison, map[string]i18n.Msg) {
	notes := map[string]i18n.Msg{}
	var fresh []index.Side
	var mu sync.Mutex
	var all sync.WaitGroup
	done := map[*index.Snapshot]bool{}
	for i, side := range cmp.Sides {
		if i != right && !slices.ContainsFunc(parts, func(p Part) bool { return p.Conn.ID == side.Snap.Conn }) || done[side.Snap] {
			continue
		}
		done[side.Snap] = true
		var ask []index.Side
		for _, s := range cmp.Sides {
			if s.Snap == side.Snap {
				ask = append(ask, s)
			}
		}
		groups := 0
		for _, l := range cmp.Lines {
			v := l.Of(i)
			if !l.IsGroup() || v == nil || v.Group == nil || l.State == index.LineSame {
				continue
			}
			if groups++; groups <= maxAgain {
				ask = append(ask, index.Side{Snap: side.Snap, Group: v.Group})
			}
		}
		all.Go(func() {
			got, whole := e.askAgain(ctx, side.Snap.Conn, ask)
			whole = whole && groups <= maxAgain
			mu.Lock()
			defer mu.Unlock()
			fresh = append(fresh, got...)
			if at := side.Snap.At; !whole && e.cfg.Now().Sub(at) > listFresh {
				notes[side.Snap.Conn] = i18n.F("What %s has comes from its list, which incentru read on %s. It can have changed since.",
					i18n.V(side.Snap.ConnName), i18n.V(at.In(e.cfg.Now().Location()).Format("2006-01-02 15:04")))
			}
		})
	}
	all.Wait()
	if len(fresh) == 0 {
		return cmp, notes
	}
	return c.Renewed(cmp, fresh), notes
}

// askAgain asks one system for the things, and says whether it told of all of them.
func (e *Engine) askAgain(ctx context.Context, conn string, ask []index.Side) (fresh []index.Side, whole bool) {
	if e.cfg.Again == nil {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(ctx, againTime)
	defer cancel()
	whole = true
	for _, s := range ask {
		got, err := e.cfg.Again(ctx, conn, s)
		if err != nil {
			whole = false
			if !errors.Is(err, index.ErrNoFind) {
				e.cfg.Log.Debug("a system did not say what it has now", "connection", s.Snap.ConnName, "error", err)
			}
			continue
		}
		fresh = append(fresh, got)
	}
	return fresh, whole
}

// matcher works out the steps of one system.
type matcher struct {
	e         *Engine
	ctx       context.Context
	c         *index.Comparer
	cmp       *index.Comparison
	right, to int
	part      *Part
	details   []string // those to change; none is all, with the usual ones on
	may       May
	notes     map[string]i18n.Msg
	// cannot are the labels of the details incentru cannot change here.
	cannot []string
}

func (b *matcher) build() error {
	m := b.part.match
	joins := map[string][]*index.LineValue{}
	for i := range b.cmp.Lines {
		l := &b.cmp.Lines[i]
		from, to := l.Of(b.right), l.Of(b.to)
		if from == nil || to == nil || l.State == index.LineSame || !b.asked(l, from, to) {
			continue
		}
		if l.IsGroup() {
			list := ""
			switch {
			case from.State == index.ValueIn && to.State == index.ValueOut:
				list = newGroups
			case from.State == index.ValueOut && to.State == index.ValueIn:
				list = oldGroups
			default:
				continue
			}
			if b.may != nil && !b.may(b.c, b.cmp, l, from, b.part.Conn.Name) {
				continue
			}
			if to.Group.Admin || connector.AdminName(to.Group.Name) {
				list = map[string]string{newGroups: newAdminGroups, oldGroups: oldAdminGroups}[list]
			}
			joins[list] = append(joins[list], to)
			continue
		}
		if err := b.detail(l, from, to); err != nil {
			return err
		}
	}
	for _, list := range []string{newGroups, newAdminGroups, oldGroups, oldAdminGroups} {
		if len(joins[list]) > contract.MaxStepItems {
			m.left = note(i18n.F("More than %s groups would change in %s: change them there.", i18n.V(strconv.Itoa(contract.MaxStepItems)), i18n.V(b.part.Conn.Name)))
			return nil
		}
		if len(joins[list]) > 0 {
			b.group(list, joins[list])
		}
	}
	switch {
	case len(b.part.Task.Steps) > 0:
	case len(b.cannot) > 0:
		m.left = note(i18n.F("incentru cannot change this in %s: %s. Change it there.", i18n.V(b.part.Conn.Name), i18n.V(strings.Join(b.cannot, ", "))))
	default:
		m.left = note(i18n.F("Nothing differs there that %s is sure of.", i18n.V(m.Right)))
	}
	return nil
}

// asked says that the line is among the details of the request: by its own name, by what a system
// calls it, or, for a group, by the group's name.
func (b *matcher) asked(l *index.Line, values ...*index.LineValue) bool {
	if len(b.details) == 0 {
		return true
	}
	names := []string{l.Detail, l.Label, strings.TrimPrefix(l.Detail, index.FactPrefix)}
	for _, v := range values {
		names = append(names, v.Label)
		if v.Group != nil {
			names = append(names, v.Group.ID, v.Group.Name)
		}
	}
	return slices.ContainsFunc(b.details, func(d string) bool {
		return slices.ContainsFunc(names, func(n string) bool { return n != "" && index.Fold(n) == index.Fold(d) })
	})
}

// allowed says whether the rules let the person use the action here.
func (b *matcher) allowed(action string) bool {
	_, refused, _ := b.e.allowed(b.ctx, []Use{{Conn: b.part.Conn.ID, Action: action}})
	return refused == nil
}

// CanMatch says incentru can change what the system says of the line, given its value there.
func CanMatch(c Conn, l *index.Line, v *index.LineValue) bool {
	if !l.IsGroup() {
		return v.Set != nil && v.State != index.ValueNotKnown
	}
	list := map[string]string{index.ValueOut: newGroups, index.ValueIn: oldGroups}[v.State]
	if list == "" || v.Group == nil {
		return false
	}
	steps, _ := groupSteps(c.Module(), list)
	return len(steps) > 0
}

// DetailLabel is what the system calls the detail of the line, in English.
func DetailLabel(l *index.Line, v *index.LineValue) string {
	switch l.Detail {
	case index.DetailName:
		return "Name"
	case index.DetailEmail:
		return "Email"
	case index.DetailLogin:
		return "Login"
	}
	return v.Label
}

// detail adds the step that changes one detail. A value that one of the two systems does not tell is
// not known, which is no reason to change anything.
func (b *matcher) detail(l *index.Line, from, to *index.LineValue) error {
	empties := from.State == index.ValueEmpty
	switch {
	case from.State == index.ValueNotKnown, to.State == index.ValueNotKnown, empties && to.State == index.ValueEmpty,
		empties && l.Detail == index.DetailName:
		return nil
	case !empties && to.State == index.ValueKnown && b.c.Same(b.cmp, l, from, to):
		return nil
	case b.may != nil && !b.may(b.c, b.cmp, l, from, b.part.Conn.Name):
		return nil
	}
	label := DetailLabel(l, to)
	if to.Set == nil || !b.allowed(to.Set.Action) {
		b.cannot = append(b.cannot, label)
		return nil
	}
	value := ""
	if !empties {
		value = b.c.Translate(b.cmp, from, to)
	}
	in, err := connector.SetInput(to.Set, settings(b.part.Conn), b.cmp.Sides[b.to].ID(), value)
	if err != nil {
		return err
	}
	says := i18n.F("Change “%s”", detailWord(label))
	if empties {
		says = i18n.F("Empty “%s”", detailWord(label))
	}
	st := contract.Step{Key: b.key("set_" + strings.TrimPrefix(l.Detail, index.FactPrefix)), Title: says.English(), Action: to.Set.Action, Input: map[string]string{},
		Optional: true, Off: empties && len(b.details) == 0, AfterFailure: true}
	for field := range in {
		st.Input[field] = "input.match[" + strconv.Quote(st.Key) + "][" + strconv.Quote(field) + "]"
	}
	m := b.part.match
	m.input[st.Key], m.says[st.Key] = in, says
	m.Lines = append(m.Lines, MatchLine{Step: st.Key, Detail: l.Detail, From: to.Text, To: value})
	b.part.Task.Steps = append(b.part.Task.Steps, st)
	b.warnings(st.Key)
	return nil
}

// warnings are what to know before the step changes the thing.
func (b *matcher) warnings(at string) {
	m, side := b.part.match, b.cmp.Sides[b.to]
	if from := side.Kept().SyncedFrom; from != nil {
		m.warn[at] = append(m.warn[at], SyncedMsg(side.Snap.ConnName, *from))
	}
	for _, conn := range []string{b.cmp.Sides[b.right].Snap.Conn, side.Snap.Conn} {
		if n, ok := b.notes[conn]; ok {
			m.warn[at] = append(m.warn[at], n)
		}
	}
}

// SyncedMsg says that a system gets what it says of a thing from another one, called from when the
// system tells.
func SyncedMsg(system, from string) i18n.Msg {
	if from == "" {
		return i18n.F("%s gets these details from another system by its own sync, so this change may be undone. Change it there.", i18n.V(system))
	}
	return i18n.F("%s gets these details from %s by its own sync, so this change may be undone. Change it there.", i18n.V(system), i18n.V(from))
}

// key makes a step's key of a detail's name.
func (b *matcher) key(name string) string {
	key := strings.Trim(strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return '_'
	}, index.Fold(name)), "_")
	key = key[:min(len(key), 40)]
	for n, base := 2, key; slices.ContainsFunc(b.part.Task.Steps, func(st contract.Step) bool { return st.Key == key }); n++ {
		key = base + "_" + strconv.Itoa(n)
	}
	return key
}

// group adds the steps that take the person into or out of the groups in the list.
func (b *matcher) group(list string, groups []*index.LineValue) {
	m := b.part.match
	joins, admin := list == newGroups || list == newAdminGroups, list == newAdminGroups || list == oldAdminGroups
	var names []string
	for _, g := range groups {
		names = append(names, g.Text)
	}
	steps, records := groupSteps(b.part.Conn.Module(), list)
	if len(steps) == 0 || slices.ContainsFunc(steps, func(st contract.Step) bool { return !b.allowed(st.Action) }) {
		b.cannot = append(b.cannot, names...)
		return
	}
	last := &steps[len(steps)-1]
	key, says := last.Key, i18n.F("Add them to: %s", i18n.V(strings.Join(names, ", ")))
	last.Title = i18n.F("Add them to the groups they are missing from").Key
	switch {
	case list == newAdminGroups:
		says = i18n.F("Give them administrator rights: %s", i18n.V(strings.Join(names, ", ")))
		last.Title = i18n.F("Give them administrator rights").Key
	case !joins:
		says = i18n.F("Take them out of: %s", i18n.V(strings.Join(names, ", ")))
		last.Title = i18n.F("Take them out of groups").Key
	}
	last.Optional, last.AfterFailure, last.Admin = true, true, list == newAdminGroups
	last.Off = admin || !joins && len(b.details) == 0
	m.says[key] = says
	var ids []any
	for _, g := range groups {
		id := g.Group.ID
		ids = append(ids, id)
		at := key + "/" + id
		word := [2]string{index.ValueOut, index.ValueIn}
		if !joins {
			word = [2]string{index.ValueIn, index.ValueOut}
		}
		m.Lines = append(m.Lines, MatchLine{Step: key, Detail: index.GroupPrefix + id, From: word[0], To: word[1]})
		b.warnings(at)
		if from := g.Group.SyncedFrom; from != nil && b.cmp.Sides[b.to].Kept().SyncedFrom == nil {
			m.warn[at] = append(m.warn[at], SyncedMsg(b.part.Conn.Name, *from))
		}
		if !joins && onlyMember(b.cmp.Sides[b.to].Snap, b.cmp.Sides[b.to].ID(), id) {
			m.warn[at] = append(m.warn[at], onlyMemberMsg())
		}
	}
	m.groups[list] = ids
	if records {
		var all []any
		for _, g := range groups {
			r, _ := foundGroup(map[string]any{}, *g.Group)
			all = append(all, r)
		}
		m.input[list] = all
		if joins {
			m.input["add_to"] = all[0]
		} else {
			m.input["remove_from"] = all[0]
		}
	}
	b.part.Task.Steps = append(b.part.Task.Steps, steps...)
}

// groupSteps are the steps with which the integration changes the groups of a person in the list:
// those of its task for someone who changes team when they need no colleague, or else its task that
// changes one group at a time, once for each. records says the steps go through the groups
// themselves in input.match, and not their ids on input.person. There are none when it can do neither.
func groupSteps(m *contract.Module, list string) (steps []contract.Step, records bool) {
	if m == nil {
		return nil, false
	}
	for _, t := range m.Tasks {
		if t.Recipe != contract.RecipeChanging {
			continue
		}
		for i := range t.Steps {
			if t.Steps[i].Each != "input.person."+list || readsColleague(t.Steps[i]) {
				continue
			}
			st := t.Steps[i]
			if a := m.Actions[st.Action]; a != nil && !a.ReadOnly && !strings.Contains(strings.Join(exprs(st), " "), "steps.") {
				return []contract.Step{st}, false
			}
		}
	}
	input, key := "add_to", "join"
	if list == oldGroups || list == oldAdminGroups {
		input, key = "remove_from", "leave"
	}
	if list == newAdminGroups || list == oldAdminGroups {
		key += "_admin"
	}
	for _, t := range m.Tasks {
		if !slices.ContainsFunc(t.Inputs, func(in contract.TaskInput) bool { return in.Key == input && in.Type == index.KindGroup }) ||
			!slices.ContainsFunc(t.Inputs, func(in contract.TaskInput) bool { return in.Key == "person" && in.Type == index.KindPerson }) {
			continue
		}
		for _, st := range t.Steps {
			a := m.Actions[st.Action]
			if a == nil || a.ReadOnly || st.Each != "" || strings.Contains(strings.Join(exprs(st), " "), "steps.") {
				continue
			}
			in, reads := map[string]string{}, false
			for k, x := range st.Input {
				in[k] = strings.ReplaceAll(x, "input."+input+".", "item.")
				reads = reads || in[k] != x
				if strings.Contains(in[k], "input."+input) {
					reads = false
					break
				}
			}
			if !reads {
				continue
			}
			// The condition only asks whether a group was given.
			return []contract.Step{{Key: key, Title: st.Title, Action: st.Action, Each: "input.match." + list, Input: in, Undo: st.Undo}}, true
		}
	}
	return nil, false
}

func exprs(st contract.Step) []string {
	var out []string
	for at, x := range st.Exprs() {
		if !strings.HasPrefix(at, "undo.") {
			out = append(out, x)
		}
	}
	return out
}

func readsColleague(st contract.Step) bool {
	return slices.ContainsFunc(exprs(st), func(x string) bool { return contract.ReadsInput(x, "colleague") })
}

// bindMatch gives the steps what they send, and leaves the system out when it has nothing to change.
func (s *System) bindMatch(m *matching) {
	s.Match = m.Match
	if m.left != nil {
		s.LeftOut = m.left
		return
	}
	s.Bound["match"] = m.input
	person, _ := s.Bound["person"].(map[string]any)
	for _, list := range []string{oldGroups, oldAdminGroups, newGroups, newAdminGroups} {
		if person == nil {
			break
		}
		if person[list] = []any{}; m.groups[list] != nil {
			person[list] = m.groups[list]
		}
	}
}

// MadeToMatch are the systems the plan of UpToDate changes.
func (p *Plan) MadeToMatch() []local.Connection {
	var out []local.Connection
	for _, s := range p.Systems {
		if s.Match != nil && !s.Off && s.LeftOut == nil {
			out = append(out, local.Connection{ID: s.ConnID, Name: s.Conn})
		}
	}
	return out
}

// Words is the step's title for a person, in English, with the values it is about.
func (st *Step) Words() string {
	if st.Says != nil {
		return st.Says.English()
	}
	return st.Title
}

// sayMatch puts what the steps are about, and what to know before they run, on them.
func (s *System) sayMatch(m *matching) {
	for _, st := range s.Steps {
		if says, ok := m.says[st.Key]; ok {
			st.Says = &says
		}
		st.Left = nil // Says names them
		for _, it := range st.Items {
			id := ""
			switch x := it.Item.(type) {
			case string:
				id = x
			case map[string]any:
				id, _ = x["id"].(string)
			}
			at := st.Key
			if id != "" {
				at += "/" + id
			}
			it.Warnings = append(it.Warnings, m.warn[at]...)
		}
	}
}
