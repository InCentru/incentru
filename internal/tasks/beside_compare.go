// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/InCentru/incentru/internal/i18n"
)

// A task can be tried beside the script it replaces. This file compares what the two did, or would
// do, one thing at a time, without reading or writing anything itself. The rules lean one way: a
// value nobody could read is said to be unseen, never the same and never different.

// What became of one value, one thing, or a group of them.
const (
	BesideSame       = "same"
	BesideDifferent  = "different"
	BesideOnlyScript = "only_script"
	BesideOnlyTask   = "only_task"
	BesideUnseen     = "unseen"
)

// The verdicts of a comparison, besides BesideSame and BesideDifferent.
const (
	// BesideUnsure is a comparison that something got in the way of: Why says what.
	BesideUnsure = "unsure"
	// BesideNothing is one in which neither the script nor the task did anything to compare.
	BesideNothing = "nothing"
)

// The marks of a comparison: one letter for each thing, in their order.
const (
	markSame       = 's'
	markDifferent  = 'd'
	markOnlyScript = 'S'
	markOnlyTask   = 'T'
	markUnseen     = 'u'
	markApart      = 'a' // no key of its own, so nobody can say which thing it is
	markIdle       = 'n' // neither the script nor the task did anything to it
	markFine       = 'f' // differs only in ways the person said are fine
)

const (
	besideGroups    = 100 // the most groups a comparison keeps apart
	besideFirst     = 3   // the rows kept with each group
	besideShortCut  = 10  // a single value cut at fewer letters may as well be another value
	besideSeparator = ", "
)

// besideValue is one value as it is compared. List says the system holds it as a list, whose order
// says nothing.
type besideValue struct {
	Text string `json:"text,omitempty"`
	List bool   `json:"list,omitempty"`
}

// sameAs says the two are the same value: without regard to the spaces around them, but with
// regard to capitals. A list is the same in any order.
func (a besideValue) sameAs(b besideValue) bool {
	x, y := strings.TrimSpace(a.Text), strings.TrimSpace(b.Text)
	if x == y {
		return true
	}
	if !a.List && !b.List {
		return false
	}
	xs, ys := strings.Split(x, besideSeparator), strings.Split(y, besideSeparator)
	slices.Sort(xs)
	slices.Sort(ys)
	return slices.Equal(xs, ys)
}

// besideCell is one value of one thing: as it was before the script ran, when there was a before,
// as the script left it and as the task gives it.
type besideCell struct {
	Conn, Field, What   string
	Start, Script, Task besideValue
	State               string
}

// judge says who did what to a value that was read before and after the script ran. Planned says
// the task would set it.
func (c *besideCell) judge(planned bool) (idle bool) {
	moved := !c.Script.sameAs(c.Start)
	switch {
	case !planned && !moved:
		return true
	case !planned:
		c.State = BesideOnlyScript
	case c.Script.sameAs(c.Task):
		c.State = BesideSame
		return !moved
	case !moved:
		c.State = BesideOnlyTask
	default:
		c.State = BesideDifferent
	}
	return false
}

// besideThing is one thing as it is compared.
type besideThing struct {
	N   int
	Key string
	// Look holds what is known of the thing, to say what those that only one of the two did have
	// in common.
	Look  []besideLook
	Cells []besideCell
	Apart bool
}

type besideLook struct{ Name, Value string }

// BesideRow is one difference: a value of one thing that the script and the task don't agree on.
type BesideRow struct {
	N     int    `json:"n"`
	Key   string `json:"key"`
	Conn  string `json:"conn,omitempty"`
	Field string `json:"field,omitempty"`
	What  string `json:"what,omitempty"`
	State string `json:"state"`
	// Start is the value before the script ran; a comparison with a file has none.
	Start  string `json:"start,omitempty"`
	Script string `json:"script,omitempty"`
	Task   string `json:"task,omitempty"`
	Group  int    `json:"group"`
}

// BesideGroup are the differences that look alike.
type BesideGroup struct {
	N     int    `json:"n"`
	Conn  string `json:"conn,omitempty"`
	Field string `json:"field,omitempty"`
	What  string `json:"what,omitempty"`
	State string `json:"state"`
	// Guess names what the differences have in common and Say is the sentence for it; both are
	// empty when nothing was found that holds for every one of them.
	Guess string    `json:"guess,omitempty"`
	Say   *i18n.Msg `json:"say,omitempty"`
	// Choice is what the person said of differences like these: BesideFine, BesideFix or nothing.
	Choice string `json:"choice,omitempty"`
	Count  int    `json:"count"`
	// First are the first few of them.
	First []BesideRow `json:"first,omitempty"`
}

// key names differences like these in a later comparison of the same task.
func (g *BesideGroup) key() string {
	return strings.Join([]string{g.What, g.Field, g.State, g.Guess}, "\x1f")
}

// BesideCounts say how many things there are of each sort.
type BesideCounts struct {
	Of         int `json:"of"`
	Same       int `json:"same,omitempty"`
	Different  int `json:"different,omitempty"`
	OnlyScript int `json:"only_script,omitempty"`
	OnlyTask   int `json:"only_task,omitempty"`
	Unseen     int `json:"unseen,omitempty"`
	Apart      int `json:"apart,omitempty"`
	Idle       int `json:"idle,omitempty"`
	// Fine are those among Same that differ only in ways the person said are fine.
	Fine int `json:"fine,omitempty"`
	// UnseenValues are the values nobody could read, also those of things counted elsewhere.
	UnseenValues int `json:"unseen_values,omitempty"`
}

func (c BesideCounts) differ() int { return c.Different + c.OnlyScript + c.OnlyTask }

func (c *BesideCounts) mark(m byte) {
	c.Of++
	switch m {
	case markFine:
		c.Fine++
		c.Same++
	case markSame:
		c.Same++
	case markDifferent:
		c.Different++
	case markOnlyScript:
		c.OnlyScript++
	case markOnlyTask:
		c.OnlyTask++
	case markUnseen:
		c.Unseen++
	case markApart:
		c.Apart++
	default:
		c.Idle++
	}
}

// verdict is what the counts come to, when nothing got in the way of the comparison.
func (c BesideCounts) verdict() string {
	switch {
	case c.differ() > 0:
		return BesideDifferent
	case c.Same > 0:
		return BesideSame
	}
	return BesideNothing
}

// besideTally compares things as they are handed to it, one after the other, so that a list of any
// length takes the same memory.
type besideTally struct {
	put    func(BesideRow) error
	counts BesideCounts
	marks  strings.Builder
	last   byte
	run    int
	groups []*besideGroup
	byKey  map[string]*besideGroup
	fields map[string]*besideField
	looks  map[string]*besideCommon
	// Of the things only one of the two did, and of those both did.
	onlyScript, onlyTask, both int
}

// besideGroup is a group while the things are still coming.
type besideGroup struct {
	BesideGroup
	guess besideGuess
	field *besideField
	// All says every difference in it is of a thing that only one of the two did.
	all bool
	// Around is the text one side has around the other's, as far as it is the same for all.
	around *besideAround
}

// besideField is what is known of all the values of one field.
type besideField struct{ longScript, longTask int }

// besideCommon says, for one thing known of the things, how often it was empty or filled in.
type besideCommon struct {
	name                      string
	at                        int
	scriptEmpty, scriptFilled int
	taskEmpty, taskFilled     int
	bothEmpty, bothFilled     int
}

func newBesideTally(put func(BesideRow) error) *besideTally {
	return &besideTally{put: put, byKey: map[string]*besideGroup{}, fields: map[string]*besideField{}, looks: map[string]*besideCommon{}}
}

// add takes the next thing.
func (t *besideTally) add(x besideThing) error {
	var same, different, script, task, unseen int
	for _, c := range x.Cells {
		switch c.State {
		case BesideSame:
			same++
		case BesideDifferent:
			different++
		case BesideOnlyScript:
			script++
		case BesideOnlyTask:
			task++
		case BesideUnseen:
			unseen++
		}
	}
	// A thing that the script and the task both did, in part differently, is different, whatever
	// its values are one by one.
	mark := byte(markIdle)
	switch {
	case x.Apart:
		mark = markApart
	case different > 0, script > 0 && (task > 0 || same > 0), task > 0 && same > 0:
		mark = markDifferent
	case script > 0:
		mark = markOnlyScript
	case task > 0:
		mark = markOnlyTask
	case same > 0:
		mark = markSame
	case unseen > 0:
		mark = markUnseen
	}
	t.mark(mark)
	t.counts.UnseenValues += unseen
	if x.Apart {
		return nil
	}
	t.look(x, mark)
	for _, c := range x.Cells {
		f := t.field(c)
		if c.State != BesideUnseen {
			f.longScript = max(f.longScript, utf8.RuneCountInString(strings.TrimSpace(c.Script.Text)))
			f.longTask = max(f.longTask, utf8.RuneCountInString(strings.TrimSpace(c.Task.Text)))
		}
		if c.State == BesideSame || c.State == BesideUnseen {
			continue
		}
		g := t.group(c, f)
		row := BesideRow{N: x.N, Key: x.Key, Conn: c.Conn, Field: c.Field, What: c.What, State: c.State, Start: c.Start.Text, Script: c.Script.Text, Task: c.Task.Text, Group: g.N}
		g.take(row, mark)
		if err := t.put(row); err != nil {
			return err
		}
	}
	return nil
}

func (t *besideTally) mark(m byte) {
	t.counts.mark(m)
	if m != t.last {
		t.flushMark()
		t.last = m
	}
	t.run++
}

func (t *besideTally) flushMark() {
	if t.run > 0 {
		t.marks.WriteByte(t.last)
		if t.run > 1 {
			t.marks.WriteString(strconv.Itoa(t.run))
		}
	}
	t.run = 0
}

func (t *besideTally) field(c besideCell) *besideField {
	key := c.What + "\x1f" + c.Field
	f := t.fields[key]
	if f == nil {
		f = &besideField{}
		t.fields[key] = f
	}
	return f
}

func (t *besideTally) group(c besideCell, f *besideField) *besideGroup {
	guess := besideGuess{}
	if c.State == BesideDifferent {
		guess = guessOf(c.Script.Text, c.Task.Text)
	}
	of := func(guess besideGuess) string {
		return strings.Join([]string{c.What, c.Field, c.State, guess.kind, strconv.Itoa(guess.at)}, "\x1f")
	}
	g := t.byKey[of(guess)]
	if g == nil && len(t.groups) >= besideGroups && guess.kind != "" {
		guess = besideGuess{}
		g = t.byKey[of(guess)]
	}
	if g == nil {
		g = &besideGroup{BesideGroup: BesideGroup{N: len(t.groups), Conn: c.Conn, Field: c.Field, What: c.What, State: c.State}, guess: guess, field: f, all: true}
		t.groups = append(t.groups, g)
		t.byKey[of(guess)] = g
	}
	return g
}

func (g *besideGroup) take(row BesideRow, mark byte) {
	g.Count++
	if len(g.First) < besideFirst {
		g.First = append(g.First, row)
	}
	g.all = g.all && (mark == markOnlyScript || mark == markOnlyTask)
	if g.State == BesideDifferent {
		g.around = g.around.with(row.Script, row.Task)
	}
}

// look counts what is known of a thing, for the sentence on what the others lack.
func (t *besideTally) look(x besideThing, mark byte) {
	switch mark {
	case markOnlyScript:
		t.onlyScript++
	case markOnlyTask:
		t.onlyTask++
	case markSame, markDifferent:
		t.both++
	default:
		return
	}
	for _, l := range x.Look {
		c := t.looks[l.Name]
		if c == nil {
			if len(t.looks) >= besideGroups {
				continue
			}
			c = &besideCommon{name: l.Name, at: len(t.looks)}
			t.looks[l.Name] = c
		}
		blank := strings.TrimSpace(l.Value) == ""
		switch {
		case mark == markOnlyScript && blank:
			c.scriptEmpty++
		case mark == markOnlyScript:
			c.scriptFilled++
		case mark == markOnlyTask && blank:
			c.taskEmpty++
		case mark == markOnlyTask:
			c.taskFilled++
		case blank:
			c.bothEmpty++
		default:
			c.bothFilled++
		}
	}
}

// skipped is the first thing known of which every thing that only one of the two did has nothing,
// and every thing that both did has something.
func (t *besideTally) skipped(state string) string {
	var best *besideCommon
	for _, c := range t.looks {
		empty, of := c.taskEmpty, t.onlyTask
		if state == BesideOnlyScript {
			empty, of = c.scriptEmpty, t.onlyScript
		}
		if of > 0 && empty == of && t.both > 0 && c.bothFilled == t.both && (best == nil || c.at < best.at) {
			best = c
		}
	}
	if best == nil {
		return ""
	}
	return best.name
}

// done gives the groups, and for each number a row was given while the things came, the number of
// the group it ended up in.
func (t *besideTally) done() (groups []BesideGroup, now []int) {
	t.flushMark()
	now = make([]int, len(t.groups))
	into := make([]*besideGroup, len(t.groups))
	// A guess that doesn't hold after all takes its differences back among the field's others.
	for i, g := range t.groups {
		into[i] = g
		switch g.guess.kind {
		case guessCutScript, guessCutTask:
			at := g.field.longScript
			if g.guess.kind == guessCutTask {
				at = g.field.longTask
			}
			if !g.guess.reaches(at) {
				into[i] = nil
				continue
			}
			g.guess.at = at
		}
	}
	// Values of different lengths that all lack the same end weren't cut: the other side adds it.
	for i, g := range t.groups {
		if g.guess.at == 0 || into[i] == nil {
			continue
		}
		all, more := g.around, false
		for _, o := range t.groups {
			if o != g && g.alike(o) && g.guess.kind == o.guess.kind {
				all, more = all.and(o.around), true
			}
		}
		if more && all.guess().kind != "" {
			into[i] = nil
		}
	}
	settle := func(same func(a, b *besideGroup) bool) {
		for i := range into {
			for j := range i {
				if into[i] != nil && into[j] != nil && into[i] != into[j] && same(into[j], into[i]) {
					t.merge(into, into[j], into[i])
				}
			}
		}
	}
	settle(func(a, b *besideGroup) bool {
		return a.alike(b) && a.guess.kind == b.guess.kind && a.guess.at == b.guess.at
	})
	for i, g := range into {
		if g == nil || g != t.groups[i] {
			continue
		}
		switch g.guess.kind {
		case guessCutScript, guessCutTask:
			if g.Count < 2 && g.guess.at < besideShortCut {
				into[i] = nil
			}
		case guessDateDM, guessDateMD:
			// Days that agree only when some are read day first and others month first don't agree.
			for j, o := range into {
				if o != nil && g.alike(o) && o.guess.kind != g.guess.kind && (o.guess.kind == guessDateDM || o.guess.kind == guessDateMD) {
					into[i], into[j] = nil, nil
				}
			}
		}
	}
	plain := map[string]*besideGroup{}
	for i, g := range t.groups {
		if into[i] == g && g.guess.kind == "" {
			plain[g.home()] = g
		}
	}
	for i, g := range t.groups {
		if into[i] != nil {
			continue
		}
		home := plain[g.home()]
		if home == nil {
			g.guess = besideGuess{}
			plain[g.home()], into[i] = g, g
			continue
		}
		home.join(g)
		into[i] = home
	}
	// A group that was merged into one that then lost its guess follows it.
	end := func(g *besideGroup) *besideGroup {
		for into[g.N] != g {
			g = into[g.N]
		}
		return g
	}
	var kept []*besideGroup
	for i, g := range t.groups {
		if into[i] == g {
			kept = append(kept, g)
		}
	}
	slices.SortStableFunc(kept, func(a, b *besideGroup) int { return b.Count - a.Count })
	at := map[*besideGroup]int{}
	for i, g := range kept {
		at[g] = i
		t.name(g)
		out := g.BesideGroup
		out.N = i
		out.First = slices.Clone(out.First)
		for j := range out.First {
			out.First[j].Group = i
		}
		groups = append(groups, out)
	}
	for i, g := range t.groups {
		now[i] = at[end(g)]
	}
	return groups, now
}

func (t *besideTally) merge(into []*besideGroup, to, from *besideGroup) {
	to.join(from)
	for i := range into {
		if into[i] == from {
			into[i] = to
		}
	}
}

func (g *besideGroup) home() string {
	return strings.Join([]string{g.What, g.Field, g.State}, "\x1f")
}

func (g *besideGroup) alike(o *besideGroup) bool { return g.home() == o.home() }

func (g *besideGroup) join(o *besideGroup) {
	g.Count += o.Count
	g.First = append(g.First, o.First...)
	slices.SortStableFunc(g.First, func(a, b BesideRow) int { return a.N - b.N })
	g.First = g.First[:min(len(g.First), besideFirst)]
	g.all = g.all && o.all
	g.around = g.around.and(o.around)
}

// name gives a group its guess and the sentence for it.
func (t *besideTally) name(g *besideGroup) {
	guess := g.guess
	switch {
	case g.State == BesideDifferent && guess.kind == "" && g.Count > 1:
		guess = g.around.guess()
	case g.State != BesideDifferent && g.all:
		if col := t.skipped(g.State); col != "" {
			guess = besideGuess{kind: guessSkippedScript, of: col}
			if g.State == BesideOnlyScript {
				guess.kind = guessSkippedTask
			}
		}
	}
	g.Guess, g.Say = guess.name(), guess.say()
}

// runMarks is marks in short: each letter once for things that follow each other, with how many
// they are when there is more than one.
func runMarks(marks []byte) string {
	t := besideTally{}
	for _, m := range marks {
		t.mark(m)
	}
	t.flushMark()
	return t.marks.String()
}

// eachMark goes through marks in short.
func eachMark(short string, visit func(m byte, n int)) {
	for i := 0; i < len(short); {
		m := short[i]
		i++
		from := i
		for i < len(short) && short[i] >= '0' && short[i] <= '9' {
			i++
		}
		n := 1
		if i > from {
			n, _ = strconv.Atoi(short[from:i])
		}
		visit(m, n)
	}
}
