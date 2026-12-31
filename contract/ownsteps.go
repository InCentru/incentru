// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/InCentru/incentru/internal/values"
)

// Version 2 of an own task's file. Besides what version 1 has, a step can have conditions, a
// detail can be put together with a text or a formula, a step can work on a list without a system,
// several steps can run for each thing in a list, and a task can read tables (see OwnTable).

// OwnTaskVersion is the newest version of an own task's file. A file without a version is of
// version 1.
const OwnTaskVersion = 2

// OwnCondition is a condition on a step: the words of OwnConditions on a value from anywhere a
// detail can come from. Exactly one of Ask, From and Item is set.
type OwnCondition struct {
	Ask  string   `json:"ask,omitempty"`
	From *OwnFrom `json:"from,omitempty"`
	Item string   `json:"item,omitempty"`
	Is   string   `json:"is"`
	// Value is as in OwnWhere.
	Value any `json:"value,omitempty"`
}

// Where is the condition as one on the value alone.
func (c OwnCondition) Where() OwnWhere { return OwnWhere{Field: "value", Is: c.Is, Value: c.Value} }

// Source is where the condition's value comes from.
func (c OwnCondition) Source() OwnValue { return OwnValue{Ask: c.Ask, From: c.From, Item: c.Item} }

// OwnList is a step that works on a list an earlier step gave, without a system.
type OwnList struct {
	// Step is the step that gave the list, and Table the table of the task it is. One of them is
	// set, as in OwnEach and OwnIn.
	Step  string `json:"step,omitempty"`
	Table string `json:"table,omitempty"`
	// List is where the list stands, as in OwnEach.
	List string `json:"list,omitempty"`
	// Do is one of OwnListWords.
	Do string `json:"do"`
	// Where are the conditions of ListFilter.
	Where []OwnWhere `json:"where,omitempty"`
	// By is the field ListSort, ListUnique, ListGroup, ListTotal, ListLookup and ListCompare go
	// by, and Down sorts from the last to the first.
	By   string `json:"by,omitempty"`
	Down bool   `json:"down,omitempty"`
	// Fields are those ListKeep keeps or ListCompare compares, and Add those ListTotal adds up.
	Fields []OwnField `json:"fields,omitempty"`
	Add    []string   `json:"add,omitempty"`
	// In is the list ListLookup looks in, and As the name of the field it puts what it found in.
	In *OwnIn `json:"in,omitempty"`
	As string `json:"as,omitempty"`
	// First and Second are the lists ListCompare compares. It has no Step, Table and List.
	First  *OwnSide `json:"first,omitempty"`
	Second *OwnSide `json:"second,omitempty"`
}

// OwnIn is a list to look something up in, and the field that has to be the same.
type OwnIn struct {
	Step  string `json:"step,omitempty"`
	Table string `json:"table,omitempty"`
	List  string `json:"list,omitempty"`
	By    string `json:"by"`
}

// OwnSide is one of the two lists ListCompare compares, and what says which of its rows is which:
// the step's By, or By or Formula here when the other list has it under another name or writes it
// in another way.
type OwnSide struct {
	Step  string `json:"step,omitempty"`
	Table string `json:"table,omitempty"`
	List  string `json:"list,omitempty"`
	By    string `json:"by,omitempty"`
	// Formula is worked out for each row, which it reads as item.
	Formula string `json:"formula,omitempty"`
}

// OwnField is a field of a list step. ListCompare can compare a field with one of another name:
// First is its name in the first list and Second the one in the second. In a file a field with one
// name is only that name.
type OwnField struct {
	First, Second string
}

// OneField is a field with one name.
func OneField(name string) OwnField { return OwnField{name, name} }

func (f OwnField) MarshalJSON() ([]byte, error) {
	if f.First == f.Second {
		return json.Marshal(f.First)
	}
	return json.Marshal(fieldPair(f))
}

type fieldPair struct {
	First  string `json:"first"`
	Second string `json:"second"`
}

func (f *OwnField) UnmarshalJSON(raw []byte) error {
	var name string
	if json.Unmarshal(raw, &name) == nil {
		*f = OneField(name)
		return nil
	}
	var pair fieldPair
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&pair); err != nil {
		return fmt.Errorf(`a field is its name, or {"first": its name in the first list, "second": the one in the second}: %w`, err)
	}
	*f = OwnField(pair)
	return nil
}

// Lists are the lists the step reads: the one it goes through, the one it looks in, or the two it
// compares.
func (l OwnList) Lists() []OwnSide {
	if l.Do == ListCompare {
		var out []OwnSide
		for _, x := range []*OwnSide{l.First, l.Second} {
			if x != nil {
				out = append(out, *x)
			}
		}
		return out
	}
	out := []OwnSide{{Step: l.Step, Table: l.Table, List: l.List, By: l.By}}
	if l.In != nil {
		out = append(out, OwnSide{Step: l.In.Step, Table: l.In.Table, List: l.In.List, By: l.In.By})
	}
	return out
}

// From is the list the things at path come from, in what the step gives. ok is false when they are
// something else, such as groups. The things of ListDifferent and ListSame hold a row of each list,
// and count as things of the first.
func (l OwnList) From(path string) (from OwnSide, ok bool) {
	switch {
	case l.Do == ListGroup || l.Do == ListTotal:
	case l.Do != ListCompare:
		return l.Lists()[0], path == ListItems
	case path == ListOnlySecond && l.Second != nil:
		return *l.Second, true
	case slices.Contains(ListsCompared, path) && l.First != nil:
		return *l.First, true
	}
	return OwnSide{}, false
}

// Names are the fields of ListKeep.
func (l OwnList) Names() []string {
	out := make([]string, len(l.Fields))
	for i, f := range l.Fields {
		out[i] = f.First
	}
	return out
}

// MatchOf is what says which row of the side is which: a field, or a formula.
func (l OwnList) MatchOf(x OwnSide) (by, formula string) {
	if x.Formula != "" {
		return "", x.Formula
	}
	return cmp.Or(x.By, l.By), ""
}

// ListItems is where a list step gives its list, unless it compares two.
const ListItems = "items"

// What ListCompare gives: the rows only one list has, those that differ and those that do not,
// each with both rows, those that could not be compared, and how many there are of each.
const (
	ListOnlyFirst  = "only_first"
	ListOnlySecond = "only_second"
	ListDifferent  = "different"
	ListSame       = "same"
	ListApart      = "apart"
	ListCounts     = "counts"
)

// ListsCompared are the lists ListCompare gives that a later step can go through.
var ListsCompared = []string{ListOnlyFirst, ListOnlySecond, ListDifferent, ListSame}

// The fields of a thing in ListDifferent and ListSame: the row of each list, and in ListDifferent
// what differs, with the field and both values.
const (
	SideFirst  = "first"
	SideSecond = "second"
	DiffFields = "fields"
	DiffField  = "field"
)

// What OwnList.Do can be.
const (
	ListFilter  = "filter"
	ListSort    = "sort"
	ListKeep    = "keep"
	ListUnique  = "unique"
	ListGroup   = "group"
	ListTotal   = "total"
	ListLookup  = "lookup"
	ListCompare = "compare"
)

// OwnListWords are the words OwnList.Do can be.
var OwnListWords = []string{ListFilter, ListSort, ListKeep, ListUnique, ListGroup, ListTotal, ListLookup, ListCompare}

// ListMatch is the field ListLookup puts what it found in, when the step names none.
const ListMatch = "match"

// Match is the field ListLookup puts what it found in.
func (l OwnList) Match() string {
	if l.As != "" {
		return l.As
	}
	return ListMatch
}

// ListsLanguage is the declarative language version a module needs for what tasks that go through
// lists read of an action: at_once, makes and x-query.
const ListsLanguage = 21

// MaxAtOnce is the most Action.AtOnce can be.
const MaxAtOnce = 8

// MakesNew says the action with the key makes a new thing: it says so, or its key does.
func (a *Action) MakesNew(key string) bool {
	return !a.ReadOnly && (a.Makes || key == "create" || key == "add" || strings.HasPrefix(key, "create_"))
}

// Together is how many of the action may run at the same time.
func (a *Action) Together() int { return max(1, a.AtOnce) }

// How a thing of a block ended (the "ended" of what a block gives).
const (
	EndedMade    = "made"
	EndedChanged = "changed"
	EndedAlready = "already"
	EndedRead    = "read"
	EndedLeftOut = "left_out"
	EndedFailed  = "failed"
	EndedCheck   = "check"
	// EndedHeld is a thing whose message waits for a person's OK, when nothing else was done for it.
	EndedHeld = "held"
	// EndedUnsure is a thing a model gave no sure answer about, so nothing was done for it.
	EndedUnsure = "not_sure"
)

// The fields of each thing a block gives.
const (
	BlockItem  = "item"
	BlockEnded = "ended"
	BlockSteps = "steps"
)

// PlainThing is the field a plain value has as a thing of a list: an address in a list of
// addresses is {"value": address}.
const PlainThing = "value"

// Limits on a task of version 2.
const (
	MaxOwnSteps2 = 40
	// MaxOwnThings is the most things in a list a step gives, and MaxOwnRun the most all blocks of
	// one run go through together. A table can have more (MaxOwnRows).
	MaxOwnThings = 10_000
	MaxOwnRun    = 100_000
	MaxOwnDepth  = 2
	MaxOwnFields = 20
)

// Block are the steps that run for each thing, when the step goes through a list: those of Each,
// or the step's own action.
func (s OwnStep) Block() []OwnStep {
	switch {
	case s.Each == nil:
		return nil
	case len(s.Each.Steps) > 0:
		return s.Each.Steps
	}
	return []OwnStep{{Key: s.Key, System: s.System, Action: s.Action, Input: s.Input, Message: s.Message}}
}

// Walk visits every step of the task in order, those of a block after the block's own. depth is
// how many blocks a step is in.
func (t OwnTask) Walk(visit func(s OwnStep, depth int)) {
	var walk func(steps []OwnStep, depth int)
	walk = func(steps []OwnStep, depth int) {
		for _, s := range steps {
			visit(s, depth)
			if s.Each != nil {
				walk(s.Each.Steps, depth+1)
			}
		}
	}
	walk(t.Steps, 0)
}

// EditSteps is the task with every step changed by edit, those of a block before the block's own.
// The task itself is not changed, as long as edit replaces what a step points to.
func (t OwnTask) EditSteps(edit func(s *OwnStep) error) (OwnTask, error) {
	var walk func(steps []OwnStep) ([]OwnStep, error)
	walk = func(steps []OwnStep) ([]OwnStep, error) {
		steps = slices.Clone(steps)
		for i := range steps {
			s := &steps[i]
			if s.Each != nil {
				each := *s.Each
				inner, err := walk(each.Steps)
				if err != nil {
					return nil, err
				}
				each.Steps, s.Each = inner, &each
			}
			if err := edit(s); err != nil {
				return nil, err
			}
		}
		return steps, nil
	}
	var err error
	t.Steps, err = walk(t.Steps)
	return t, err
}

// Reads are the values the detail is worked out from.
func (v OwnValue) Reads() []values.Named {
	switch {
	case v.Ask != "":
		return []values.Named{{Path: []string{values.NameAsk, v.Ask}}}
	case v.From != nil:
		return []values.Named{{Path: append([]string{values.NameSteps, v.From.Step}, strings.Split(v.From.Value, ".")...)}}
	case v.Item != "":
		return []values.Named{{Path: append([]string{values.NameItem}, strings.Split(v.Item, ".")...)}}
	case v.Worded != nil:
		return v.Worded.reads()
	case v.Text != "":
		parts, _ := values.ParseText(v.Text)
		return values.TextReads(parts)
	case v.Formula != "":
		if f, err := values.ParseFormula(v.Formula); err == nil {
			return f.Refs
		}
	}
	return nil
}

// Asks are the keys of the inputs the step's own details, conditions and comparison use.
func (s OwnStep) Asks() []string {
	var out []string
	add := func(v OwnValue) {
		for _, r := range v.Reads() {
			if r.Path[0] == values.NameAsk && !slices.Contains(out, r.Path[1]) {
				out = append(out, r.Path[1])
			}
		}
	}
	details := s.Details()
	for _, k := range ownKeys(details) {
		add(details[k])
	}
	for _, c := range s.If {
		add(c.Source())
	}
	if s.List != nil {
		for _, x := range s.List.Lists() {
			add(OwnValue{Formula: x.Formula})
		}
	}
	return out
}

// newWord is a word of the step that only a file of version 2 has, or "".
func (s OwnStep) newWord() string {
	switch {
	case s.Every != "":
		return "every"
	case len(s.Work) > 0:
		return "work"
	case len(s.If) > 0:
		return "if"
	case s.Watch != nil:
		return "watch"
	case s.AskModel != nil:
		return "ask_model"
	case s.List != nil:
		return "list"
	case s.Message != nil:
		return "message"
	case s.Each != nil && len(s.Each.Steps) > 0:
		return "each.steps"
	case s.Each != nil && s.Each.Table != "":
		return "each.table"
	case s.Each != nil && s.Each.Only != "":
		return "each.only"
	}
	for _, v := range s.Input {
		switch {
		case v.Text != "":
			return "text"
		case v.Formula != "":
			return "formula"
		}
	}
	return ""
}

// ownSight is what a step of version 2 can use.
type ownSight struct {
	t      OwnTask
	inputs map[string]OwnInput
	// before are the earlier steps, and inside the blocks the step is in.
	before map[string]OwnStep
	inside map[string]OwnStep
	// item says the step runs for a thing, and depth in how many blocks it is.
	item  bool
	depth int
	// all are the keys of every table and every step so far, and tables the task's tables.
	all    map[string]bool
	tables map[string]OwnTable
	// draft collects what is wrong, when the check goes on after it.
	draft *draft
}

func checkOwnSteps2(t OwnTask, inputs map[string]OwnInput) error {
	return checkOwnSteps2In(ownSight{t: t, inputs: inputs, before: map[string]OwnStep{}, inside: map[string]OwnStep{}, all: map[string]bool{}, tables: map[string]OwnTable{}})
}

func checkOwnSteps2In(o ownSight) error {
	if err := checkOwnWorded(o.t, o.wrong); err != nil {
		return err
	}
	if o.draft == nil {
		if k, err := checkMessages(o.t); k != "" {
			return fmt.Errorf("the message %q: %w", k, err)
		} else if err != nil {
			return err
		}
	} else {
		if len(o.t.Messages) > MaxOwnMessages {
			_ = o.wrong("", "messages", fmt.Errorf("a task has at most %d messages", MaxOwnMessages))
		}
		for _, k := range ownKeys(o.t.Messages) {
			_ = o.wrong("", "message."+k, checkMessageKey(k, o.t.Messages[k]))
		}
	}
	o.t = o.t.WithMessages()
	t, n := o.t, 0
	t.Walk(func(OwnStep, int) { n++ })
	if n > MaxOwnSteps2 {
		if err := o.wrong("", "steps", fmt.Errorf("a task has at most %d steps, with those in its blocks", MaxOwnSteps2)); err != nil {
			return err
		}
	}
	if err := o.checkTables(); err != nil {
		return err
	}
	if err := o.steps(t.Steps); err != nil {
		return err
	}
	if err := o.wrong("", "most_questions", checkMostQuestions(t.MostQuestions)); err != nil {
		return err
	}
	if err := o.wrong("", "stop_if", CheckOwnStops(t.StopIf, t.hasBlock())); err != nil {
		return err
	}
	if err := o.wrong("", "result", o.result()); err != nil {
		return fmt.Errorf("result: %w", err)
	}
	if err := o.wrong("", "when", checkOwnWhens(t)); err != nil {
		return err
	}
	return o.checkTablesUsed()
}

func (o ownSight) steps(steps []OwnStep) error {
	before := map[string]OwnStep{}
	for k, s := range o.before {
		before[k] = s
	}
	o.before = before
	for i, s := range steps {
		if err := o.wrong(s.Key, "", o.step(s)); err != nil {
			where := fmt.Sprintf("step %d", i+1)
			if o.depth > 0 {
				where = fmt.Sprintf("step %d of the block", i+1)
			}
			return fmt.Errorf("%s: %w", where, err)
		}
		before[s.Key] = s
	}
	return nil
}

func (o ownSight) step(s OwnStep) error {
	if o.all[s.Key] {
		return fmt.Errorf("the key %q is there twice", s.Key)
	}
	o.all[s.Key] = true
	block := s.Each != nil && len(s.Each.Steps) > 0
	n := 0
	for _, set := range []bool{s.Action != "", s.Task != "", s.Recipe != "", s.Every != "", s.Watch != nil, s.AskModel != nil, s.List != nil, block} {
		if set {
			n++
		}
	}
	if n == 0 && s.Each != nil && o.draft != nil {
		_ = o.lacks(s.Key, "each", DraftNoStep, errors.New("a step that goes through a list has at least one step"))
		if err := o.conditions(s); err != nil {
			return err
		}
		return o.through(s)
	}
	if n != 1 {
		return errors.New("give exactly one of action, task, recipe, every, watch, ask_model, list and each.steps")
	}
	if o.depth > 0 {
		switch {
		case s.Watch != nil:
			return errors.New("a watch step runs once, outside a block")
		case s.Task != "" || s.Recipe != "" || s.Every != "":
			return errors.New("a step of a block runs a single action, or asks a model")
		case s.Optional || s.Off:
			return errors.New("a step of a block cannot be left out by a choice: give it a condition with if")
		}
	}
	if err := o.conditions(s); err != nil {
		return err
	}
	switch {
	case s.Watch != nil:
		if s.System != "" || len(s.Systems) > 0 || len(s.Choices) > 0 || len(s.Input) > 0 || s.Each != nil || len(s.Work) > 0 || s.Message != nil {
			return errors.New("a watch step has only watch and if")
		}
		if len(s.Watch) == 0 {
			return errors.New("watch: give at least one topic")
		}
		for i, topic := range s.Watch {
			if !IsWord(topic) || slices.Contains(s.Watch[:i], topic) {
				return fmt.Errorf("watch: %q is not a topic or is there twice", topic)
			}
		}
		return checkOwnTarget(o.t, s)
	case s.AskModel != nil:
		return o.askModel(s)
	case s.List != nil:
		if s.System != "" || len(s.Systems) > 0 || len(s.Choices) > 0 || len(s.Input) > 0 || s.Each != nil || len(s.Work) > 0 || s.Message != nil {
			return errors.New("a list step has only list and if")
		}
		if err := checkOwnTarget(o.t, s); err != nil {
			return err
		}
		return o.wrong(s.Key, "list", o.list(*s.List))
	case block:
		if s.System != "" || len(s.Systems) > 0 || len(s.Choices) > 0 || len(s.Input) > 0 || len(s.Work) > 0 || s.Message != nil {
			return errors.New("a step with each.steps has no system or input of its own: they belong to its steps")
		}
		if err := checkOwnTarget(o.t, s); err != nil {
			return err
		}
		return o.block(s)
	}
	if err := o.wrong(s.Key, "run", checkOwnTarget(o.t, s)); err != nil {
		return err
	}
	if s.Each != nil {
		if s.Action == "" {
			return errors.New("only a step that runs a single action goes through a list")
		}
		return o.block(s)
	}
	return o.details(s)
}

// block checks the list a step goes through, and the steps that run for each thing in it.
func (o ownSight) block(s OwnStep) error {
	if o.depth == MaxOwnDepth {
		return fmt.Errorf("blocks stand at most %d deep in each other", MaxOwnDepth)
	}
	if err := o.through(s); err != nil {
		return err
	}
	inside := map[string]OwnStep{s.Key: s}
	for k, x := range o.inside {
		inside[k] = x
	}
	in := o
	in.item, in.depth, in.inside = true, o.depth+1, inside
	steps := s.Block()
	if !slices.ContainsFunc(steps, func(x OwnStep) bool { return x.usesItem(s.Key) }) {
		if err := o.lacks(s.Key, "each", DraftNoItem, errors.New("each: at least one of its steps has to use the item")); err != nil {
			return err
		}
	}
	if len(s.Each.Steps) == 0 {
		return in.details(steps[0])
	}
	return in.steps(steps)
}

// through checks the list a step goes through, and which things of it the step takes.
func (o ownSight) through(s OwnStep) error {
	if err := o.wrong(s.Key, "each", o.listOf("each", s.Each.Step, s.Each.Table, s.Each.List)); err != nil {
		return err
	}
	if len(s.Each.Where) > MaxOwnWhere {
		if err := o.wrong(s.Key, "each", checkOwnWheres(s.Each.Where)); err != nil {
			return err
		}
	}
	for i, w := range s.Each.Where {
		if err := o.wrong(s.Key, fmt.Sprintf("each.where.%d", i), checkOwnWhere(w)); err != nil {
			return fmt.Errorf("condition %d: %w", i+1, err)
		}
	}
	switch s.Each.Only {
	case "":
	case OnlyChanged:
		if o.tables[s.Each.Table].ID == "" {
			if err := o.wrong(s.Key, "each", errors.New("each: only takes the rows of a table that has an id, the column that names a row")); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("each: only is %q, or is left out", OnlyChanged)
	}
	return nil
}

// usesItem says the step uses the thing the block with the key runs for.
func (s OwnStep) usesItem(block string) bool {
	uses := func(v OwnValue) bool {
		return slices.ContainsFunc(v.Reads(), func(r values.Named) bool {
			return r.Path[0] == values.NameItem || r.Path[0] == values.NameSteps && r.Path[1] == block
		})
	}
	for _, v := range s.Details() {
		if uses(v) {
			return true
		}
	}
	return slices.ContainsFunc(s.If, func(c OwnCondition) bool { return uses(c.Source()) }) ||
		s.Each != nil && s.Each.Step == block ||
		s.List != nil && slices.ContainsFunc(s.List.Lists(), func(x OwnSide) bool { return x.Step == block })
}

func (o ownSight) details(s OwnStep) error {
	if err := o.wrong(s.Key, "message", o.message(s)); err != nil {
		return fmt.Errorf("message: %w", err)
	}
	for _, k := range ownKeys(s.Input) {
		if err := o.wrong(s.Key, "input."+k, ownText("a detail's key", k, 128, true, false)); err != nil {
			return err
		}
		if err := o.wrong(s.Key, "input."+k, o.value(s.Input[k])); err != nil {
			return fmt.Errorf("%s: %w", k, err)
		}
	}
	return nil
}

func (o ownSight) value(v OwnValue) error {
	if v.Worded != nil {
		return o.worded(*v.Worded)
	}
	n := 0
	for _, set := range []bool{v.Always != nil, v.Ask != "", v.From != nil, v.Item != "", v.DaysAgo != nil, v.Text != "", v.Formula != ""} {
		if set {
			n++
		}
	}
	if n != 1 {
		return errors.New("give exactly one of always, ask, from, item, days_ago, text and formula")
	}
	switch {
	case v.Always != nil:
		return ownPlainValue("the value", v.Always)
	case v.Ask != "":
		in, ok := o.inputs[v.Ask]
		switch {
		case !ok:
			return fmt.Errorf("the task does not ask for %q", v.Ask)
		case o.depth > 0 && in.Type == "password":
			return errors.New("a step of a block cannot use a password the task asks for")
		}
		return nil
	case v.DaysAgo != nil:
		if !ownDays(float64(*v.DaysAgo)) {
			return fmt.Errorf("days_ago is whole days from 0 to %d", MaxOwnDays)
		}
		return nil
	case v.Item != "":
		if !o.item {
			return errors.New("item is only for a step that runs for each thing in a list")
		}
		return CheckOwnPath(v.Item)
	case v.From != nil:
		return o.from(*v.From)
	case v.Text != "":
		if err := ownPlainValue("the text", v.Text); err != nil {
			return err
		}
		parts, err := values.ParseText(v.Text)
		if err != nil {
			return fmt.Errorf("the text: %w", err)
		}
		return o.reads(values.TextReads(parts))
	}
	if err := ownPlainValue("the formula", v.Formula); err != nil {
		return err
	}
	f, err := values.ParseFormula(v.Formula)
	if err != nil {
		return fmt.Errorf("the formula: %w", err)
	}
	return o.reads(f.Refs)
}

// reads checks the values a text or a formula names.
func (o ownSight) reads(list []values.Named) error {
	for _, r := range list {
		switch r.Path[0] {
		case values.NameItem:
			if !o.item {
				return errors.New("item is only for a step that runs for each thing in a list")
			}
		case values.NameAsk:
			if err := o.asked(r.Path[1]); err != nil {
				return err
			}
		case values.NameSteps:
			if err := o.gives(r.Path[1]); err != nil {
				return err
			}
		}
	}
	return nil
}

// asked checks an answer that is worked with, not only passed on.
func (o ownSight) asked(key string) error {
	in, ok := o.inputs[key]
	switch {
	case !ok:
		return fmt.Errorf("the task does not ask for %q", key)
	case in.Type == "password" || in.Type == "period" || IsIndexKind(in.Type):
		return fmt.Errorf("the answer to %q can only be a detail as it is: use ask", in.Label)
	}
	return nil
}

func (o ownSight) from(f OwnFrom) error {
	if f.Take != "" && f.Take != TakeFirst && f.Take != TakeAll {
		return errors.New("take is first or all")
	}
	if err := o.gives(f.Step); err != nil {
		return err
	}
	return CheckOwnPath(f.Value)
}

// gives checks that the step with the key gives something to the one checked.
func (o ownSight) gives(key string) error {
	src, ok := o.before[key]
	if _, in := o.inside[key]; !ok && in {
		return nil
	}
	switch {
	case !ok:
		return NotEarlierError(key)
	case o.holds(src):
		return fmt.Errorf("%q sends a message that waits for an OK, so it gives nothing to later steps", key)
	case src.Task != "" || src.Recipe != "" || src.Every != "":
		return fmt.Errorf("%q runs a task, and only a step that runs a single action, a list or a block gives values to later steps", key)
	}
	return nil
}

func (o ownSight) holds(s OwnStep) bool {
	_, held := o.t.Held(s)
	return held
}

// listOf checks the list at the path in what a step gives, or the table a list is.
func (o ownSight) listOf(word, step, table, path string) error {
	if (step == "") == (table == "") {
		return fmt.Errorf("%s: give either the step or the table the list comes from", word)
	}
	if table != "" {
		if o.depth > 0 {
			return fmt.Errorf("%s: a step of a block cannot go through a table, which would be read again for each thing: do it before the block", word)
		}
		if _, ok := o.tables[table]; !ok {
			return fmt.Errorf("%s: the task has no table %q", word, table)
		}
		if path != "" {
			return fmt.Errorf("%s: a table is a list itself, so it has no list", word)
		}
		return nil
	}
	if err := o.gives(step); err != nil {
		return fmt.Errorf("%s: %w", word, err)
	}
	if path != "" {
		if err := CheckOwnPath(path); err != nil {
			return fmt.Errorf("%s: the list: %w", word, err)
		}
	}
	return nil
}

func (o ownSight) conditions(s OwnStep) error {
	if len(s.If) > MaxOwnWhere {
		if err := o.wrong(s.Key, fmt.Sprintf("if.%d", MaxOwnWhere), fmt.Errorf("if: at most %d conditions", MaxOwnWhere)); err != nil {
			return err
		}
	}
	for i, c := range s.If {
		n := 0
		for _, set := range []bool{c.Ask != "", c.From != nil, c.Item != ""} {
			if set {
				n++
			}
		}
		err := errors.New("give exactly one of ask, from and item")
		if n == 1 {
			if err = checkOwnWhere(c.Where()); err == nil {
				if err = o.value(c.Source()); err == nil && c.Ask != "" {
					err = o.asked(c.Ask)
				}
			}
		}
		if err := o.wrong(s.Key, fmt.Sprintf("if.%d", i), err); err != nil {
			return fmt.Errorf("if %d: %w", i+1, err)
		}
	}
	return nil
}

func checkOwnWheres(where []OwnWhere) error {
	if len(where) > MaxOwnWhere {
		return fmt.Errorf("each: at most %d conditions", MaxOwnWhere)
	}
	for i, w := range where {
		if err := checkOwnWhere(w); err != nil {
			return fmt.Errorf("condition %d: %w", i+1, err)
		}
	}
	return nil
}

// listUses says which words each kind of list step takes, and "!" before one it needs.
var listUses = map[string][]string{
	ListFilter:  {"!where"},
	ListSort:    {"!by", "down"},
	ListKeep:    {"!fields"},
	ListUnique:  {"by"},
	ListGroup:   {"!by"},
	ListTotal:   {"by", "add"},
	ListLookup:  {"!by", "!in", "as"},
	ListCompare: {"!first", "!second", "by", "fields"},
}

func (o ownSight) list(l OwnList) error {
	uses, ok := listUses[l.Do]
	if !ok {
		return fmt.Errorf("list: %q is not something to do: use one of %s", l.Do, strings.Join(OwnListWords, ", "))
	}
	if l.Do != ListCompare {
		if err := o.listOf("list", l.Step, l.Table, l.List); err != nil {
			return err
		}
	} else if l.Step != "" || l.Table != "" || l.List != "" {
		return errors.New("list: compare takes its two lists as first and second, so it has no step, table and list of its own")
	}
	for _, w := range []struct {
		word string
		set  bool
	}{{"where", len(l.Where) > 0}, {"by", l.By != ""}, {"down", l.Down}, {"fields", len(l.Fields) > 0}, {"add", len(l.Add) > 0}, {"in", l.In != nil}, {"as", l.As != ""},
		{"first", l.First != nil}, {"second", l.Second != nil}} {
		needs := slices.Contains(uses, "!"+w.word)
		switch {
		case needs && !w.set:
			return fmt.Errorf("list: %s needs %s", l.Do, w.word)
		case !needs && w.set && !slices.Contains(uses, w.word):
			return fmt.Errorf("list: %s has no %s", l.Do, w.word)
		}
	}
	if err := checkOwnWheres(l.Where); err != nil {
		return err
	}
	fields := slices.Clone(l.Add)
	for _, f := range l.Fields {
		if l.Do == ListCompare {
			if f.First == "" || f.Second == "" {
				return errors.New(`list: a field to compare needs its name in both lists: {"first": ..., "second": ...}`)
			}
			fields = append(fields, f.First, f.Second)
		} else if f.First == f.Second {
			fields = append(fields, f.First)
		} else {
			return fmt.Errorf("list: a field of %s has one name: only compare can compare two", l.Do)
		}
	}
	if len(l.Fields)+len(l.Add) > MaxOwnFields {
		return fmt.Errorf("list: at most %d fields", MaxOwnFields)
	}
	if l.By != "" {
		fields = append(fields, l.By)
	}
	if l.In != nil {
		if err := o.listOf("list: in", l.In.Step, l.In.Table, l.In.List); err != nil {
			return err
		}
		if o.tables[l.In.Table].MayBeEmpty {
			return fmt.Errorf("list: the table %q may be empty, and then nothing would be found in it: leave out may_be_empty", l.In.Table)
		}
		fields = append(fields, l.In.By)
	}
	if l.Do == ListCompare {
		for i, x := range l.Lists() {
			word := []string{SideFirst, SideSecond}[i]
			if err := o.side("list: "+word, l, x); err != nil {
				return err
			}
			if x.By != "" {
				fields = append(fields, x.By)
			}
		}
		if o.tables[l.First.Table].MayBeEmpty {
			return fmt.Errorf("list: the table %q may be empty, and then everything in the second list would seem to be too much: leave out may_be_empty", l.First.Table)
		}
	}
	for _, f := range fields {
		if err := CheckOwnPath(f); err != nil {
			return fmt.Errorf("list: %w", err)
		}
	}
	if l.As != "" && !ownKey.MatchString(l.As) {
		return errors.New("list: as is lower-case letters, digits and _, starting with a letter")
	}
	return nil
}

// side checks one of the two lists of a comparison and what says which of its rows is which.
func (o ownSight) side(word string, l OwnList, x OwnSide) error {
	if err := o.listOf(word, x.Step, x.Table, x.List); err != nil {
		return err
	}
	n := 0
	for _, set := range []string{l.By, x.By, x.Formula} {
		if set != "" {
			n++
		}
	}
	if n != 1 {
		return fmt.Errorf("%s: what is the same in both lists is either by for the two of them, or by or formula in each", word)
	}
	if x.Formula == "" {
		return nil
	}
	if err := ownPlainValue("the formula", x.Formula); err != nil {
		return fmt.Errorf("%s: %w", word, err)
	}
	f, err := values.ParseFormula(x.Formula)
	if err != nil {
		return fmt.Errorf("%s: the formula: %w", word, err)
	}
	item := false
	for _, r := range f.Refs {
		switch r.Path[0] {
		case values.NameItem:
			item = true
		case values.NameAsk:
			if err := o.asked(r.Path[1]); err != nil {
				return fmt.Errorf("%s: %w", word, err)
			}
		case values.NameSteps:
			return fmt.Errorf("%s: the formula is worked out for each row, so it reads only item, ask and today", word)
		}
	}
	if !item {
		return fmt.Errorf("%s: the formula has to read a field of the row, such as item.name", word)
	}
	return nil
}
