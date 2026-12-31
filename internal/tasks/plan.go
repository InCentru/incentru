// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/doing"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/preview"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/values"
)

// Limits on planning.
const (
	PlanTTL         = 30 * time.Minute
	previewAll      = 30 * time.Second
	previewEach     = 5 * time.Second
	previewParallel = 4
	// UndoFor is how long a run's steps can be undone, and how long a run is kept.
	UndoFor = 30 * 24 * time.Hour
)

// Request is what the person chose: the inputs, and which steps and systems are on. A step is
// named "<connection>/<step key>"; a step or system left out of the maps keeps its default.
type Request struct {
	Inputs  map[string]any  `json:"inputs,omitempty"`
	Steps   map[string]bool `json:"steps,omitempty"`
	Systems map[string]bool `json:"systems,omitempty"`
	// Only, when not nil, are the ids of the only connections the task may run on: every other one
	// is out, one added since included. An empty list is none of them.
	Only []string `json:"only,omitzero"`
	// Client is the name of the client whose systems Only are, for a report to say whom it is for.
	Client string `json:"client,omitempty"`
	// Each are the people the task runs for, one after the other, in place of its one person
	// input. The other inputs, steps and systems are the same for everyone. See Def.Many.
	Each []Each `json:"each,omitempty"`
	// Tables are what a person gives for the tables of the task, by their keys.
	Tables map[string]TableGiven `json:"-"`
	// Pick, when set, takes only some of the things of the task's list.
	Pick *Choice `json:"pick,omitempty"`
	// StopIf, when not nil, is when the plan would change too much, in place of what the task says.
	StopIf []contract.OwnStop `json:"stop_if,omitempty"`
	// Seen, when set, is what whoever asks for the plan may see of what a step gives. The
	// conditions of an own task's steps are then judged on that.
	Seen Seen `json:"-"`
	// Carry, when set besides Seen, decides which values of earlier steps later ones may use.
	Carry Carry `json:"-"`
	// Worked, when set besides Seen, is told of what a task worked out from hidden values.
	Worked Worked `json:"-"`
	// sample asks for what the texts and formulas come to, and only reads. See Engine.Sample.
	sample bool
	// look, set besides sample, asks only for examples of one value. See Engine.Examples.
	look *looking
	// beside, when set, asks for what the task would do beside the script it replaces. Nothing can
	// start from such a plan. See Engine.StartBefore.
	beside *besideAsk
	// By is who the reads made while planning are recorded for; empty for the Client.
	By By `json:"-"`
	// May, when set, decides which values UpToDate may use for whoever asks.
	May May `json:"-"`
}

// Prepare fills in, for connection conn, what the inputs hold that only that connection may
// see, such as an AI tool's placeholders. An error leaves the connection out.
type Prepare func(conn string, inputs map[string]any) (map[string]any, error)

// Plan is a task worked out before it runs: every step of every system, with what each change
// does. It runs as it is.
type Plan struct {
	// GivenTarget is a hash of a supplied file and the ids of its connections, and GivenSettings
	// one that also covers the settings of the connections.
	GivenTarget   string `json:"given_target,omitempty"`
	GivenSettings string `json:"given_settings,omitempty"`
	// Who is who it was worked out for.
	Who     rules.Caller `json:"who,omitzero"`
	ID      string       `json:"id"`
	Task    string       `json:"task"`
	Title   string       `json:"title"`
	Created time.Time    `json:"created"`
	Expires time.Time    `json:"expires"`
	// Inputs are the inputs as checked, before they are bound to a connection.
	Inputs  map[string]any `json:"inputs,omitempty"`
	Systems []*System      `json:"systems"`
	// Report says no step changes anything: the results are there at once.
	Report bool `json:"report,omitempty"`
	// Passwords are the keys of the inputs that are passwords.
	Passwords []string `json:"passwords,omitempty"`
	// MessagePasswords are the passwords the messages of the plan have in them because a person chose
	// so. They are kept only until the run is over.
	MessagePasswords []string `json:"message_passwords,omitempty"`
	// Made are the keys of the inputs whose password incentru makes when the plan runs.
	Made []string `json:"made,omitempty"`
	// Person is who the task makes accounts for, when it does.
	Person *NewPerson `json:"person,omitempty"`
	// At is when the plan runs, when its inputs name a day that is still to come.
	At time.Time `json:"at,omitzero"`
	// Kinds are the index kinds of the inputs that pick a person or a thing, by key.
	Kinds map[string]string `json:"kinds,omitempty"`

	// BySeen and ByCarry say the plan was made with Request.Seen and Request.Carry. Without them a
	// run that needs them stops: they are not kept with a run that starts later.
	BySeen  bool `json:"by_seen,omitempty"`
	ByCarry bool `json:"by_carry,omitempty"`
	// Version2 says the plan is of a task of version 2 (contract.OwnTaskVersion).
	Version2 bool `json:"version2,omitempty"`
	// File stands for what the task's file said when the plan was made: see fileSum.
	File string `json:"file,omitempty"`
	// Uses are the actions the plan may run, and Needs whose OK its changes wait for, one entry for
	// each set of people: see package rules.
	Uses  []Use        `json:"uses"`
	Needs []rules.Need `json:"needs,omitempty"`
	// Tables are those the task read before its first step.
	Tables []*PlanTable `json:"tables,omitempty"`
	// Questions is what the task asked a model while it was worked out.
	Questions *Questions `json:"questions,omitempty"`
	// Brake says the plan would change too much, when it would: it then starts only with By.Released.
	Brake *Braked `json:"brake,omitempty"`

	// rules are when the plan would change too much, and last the counts of the run before.
	rules []contract.OwnStop
	last  *Counts
	// kept says a person left things out after the check (LeaveOut).
	kept bool
	by   By
	// req and prepare are what the plan was made with, so a report can plan the period before.
	req     Request
	prepare Prepare
	// seen and carry are those of the request.
	seen   Seen
	carry  Carry
	worked Worked
	// form is the task's inputs.
	form []contract.TaskInput
	// in is where the plan of one thing of a block is, and budget how many things the whole run
	// goes through.
	in     *inside
	store  *Store
	budget *atomic.Int64
	// asks is what the whole run asks a model.
	asks *asking
	// picksIn is that of the task (Def.picksIn).
	picksIn map[string][]string
	// gathers are those of the task (Def.gathers).
	gathers map[string]bool
	// open are the kept tables, and changing says the task changes something.
	open     *openTables
	changing bool
}

// System is the task's steps on one connection, for one person when the plan is for several.
type System struct {
	Conn string `json:"conn"`
	// For is who the steps are for, when the plan is for several people.
	For       *For   `json:"for,omitempty"`
	ConnID    string `json:"conn_id"`
	Connector string `json:"connector"`
	// LeftOut says why the task does not run here, when it does not.
	LeftOut *i18n.Msg `json:"left_out,omitempty"`
	// Unsure says it was left out without knowing that it should be: a fact a condition reads is not
	// known, or its answers could not be filled in.
	Unsure bool `json:"unsure,omitempty"`
	// Aside is the system as it would be if the condition that leaves it out held. Only a
	// comparison with a script works it out, to see whether the script went by the condition.
	Aside *System `json:"aside,omitempty"`
	// Off says the person turned the system off.
	Off bool `json:"off,omitempty"`
	// Blocked says why the task cannot run here, when the new person's login or address is taken.
	Blocked *i18n.Msg `json:"blocked,omitempty"`
	// SignIn is the address where the new person signs in, when the module says.
	SignIn string         `json:"sign_in,omitempty"`
	Bound  map[string]any `json:"bound,omitempty"`
	Steps  []*Step        `json:"steps"`
	// Next is the index of the next step a run considers here.
	Next int `json:"next,omitempty"`
	// Spec is the task as it was planned, and Action says it is one action's form.
	Spec contract.Task `json:"spec"`
	// Match is what the system changes to agree with another one, in UpToDate.
	Match  *Match `json:"match,omitempty"`
	Action bool   `json:"action,omitempty"`

	// The rest is set only in an own task: Stage is the key of its step, StageOf the id of the
	// task or action that step runs and StageTitle its title, and StageOptional says the person
	// may leave the step out.
	Stage         string `json:"stage,omitempty"`
	StageTitle    string `json:"stage_title,omitempty"`
	StageOf       string `json:"stage_of,omitempty"`
	StageOptional bool   `json:"stage_optional,omitempty"`
	// Given is where each detail comes from, and Each the list the step goes through.
	Given []Given `json:"given,omitempty"`
	Each  *EachOf `json:"each,omitempty"`
	// Later says a detail comes from a step that has not run yet: the steps are worked out when
	// they run, with the details known before that in Known.
	Later bool           `json:"later,omitempty"`
	Known map[string]any `json:"known,omitempty"`
	// If are the conditions of the step, and List what it does with a list. A list step has no
	// connection: Conn is empty.
	If   []contract.OwnCondition `json:"if,omitempty"`
	List *contract.OwnList       `json:"list,omitempty"`
	// Watch says the list came from checking watches while planning.
	Watch bool `json:"watch,omitempty"`
	// Model is what the step asked a model, and NotSure why there is no answer to go by.
	Model   *contract.OwnModelAsk `json:"model,omitempty"`
	NotSure *i18n.Msg             `json:"not_sure,omitempty"`
	// Facts are the facts the conditions read, by the field on a thing of the list or conditionKey,
	// and NotKnown how many things were left out only because one of them is not known.
	Facts    map[string]Fact `json:"facts,omitempty"`
	NotKnown []NotKnown      `json:"not_known,omitempty"`
	// Table is the id of the kept table with what a list step gave, when that is not in the plan.
	Table string `json:"table,omitempty"`
	// Tables are the ids of the kept tables with the lists of a comparison, by their names, and Holes
	// why something can be missing from a list it compared, by contract.SideFirst or
	// contract.SideSecond. Picked says it kept only the ones the person chose.
	Tables map[string]string   `json:"tables,omitempty"`
	Holes  map[string]i18n.Msg `json:"holes,omitempty"`
	Picked bool                `json:"picked,omitempty"`
	// Apart is how many rows a comparison was not sure of, whether the person chose them or not.
	Apart int `json:"apart,omitempty"`
	// Part says a block went through only a part of its things: those a person chose, or the changed ones.
	Part bool `json:"part,omitempty"`
	// Whole is the list of the output a later step goes through or looks something up in, so it is
	// read to its end, and CutAt how many things were read when that did not work.
	Whole string `json:"whole,omitempty"`
	CutAt int    `json:"cut_at,omitempty"`
	// Holds is the name of the message the step sends, when each one waits for a person's OK.
	Holds string `json:"holds,omitempty"`
	// Things is what a block does for each thing in its list. Conn is empty then, too.
	Things *Things `json:"things,omitempty"`
	// Answers are those a text or a formula needs that is worked out when the step runs.
	Answers map[string]Answer `json:"answers,omitempty"`

	// read reads a table in place of the stage's one action.
	read func(ctx context.Context, action string, in map[string]any, info callInfo) string
	// listSeen is the copy of what a list step gave that whoever asked for the plan may see, and
	// copied that of any other step, once something needed it.
	listSeen any
	copyLock sync.Mutex
	// lost is what is lost in the things of a block, once a step had to know.
	lost lostCache
	// handed are the details taken from earlier steps or from the thing in hand, as they were worked
	// out for this plan. They tell the repeated things of a block apart.
	handed []handedValue
	// sampled are the details as they were worked out for a sample.
	sampled map[string]any
	// warn is what a person should know of what a list step gave, and differs how many values of the
	// two lists it compared are not the same.
	warn        []i18n.Msg
	differs     int
	apartGroups []*apartGroup
	// unmet says a condition left the step out, and gives what a block gave, once it was needed.
	unmet bool
	// seen are the rows of a block that takes only the changed ones.
	seen *blockSeen
	// aside says of each row of a block whether the conditions leave it out, for a comparison.
	aside  []byte
	gives  *both
	copied *both

	conn Conn
	// now is when the plan was made: the steps' now, the same for the whole run.
	now time.Time
	// after says an earlier step of the plan changes something on the same connection, so this
	// one's reads wait for it.
	after bool
}

// Step is one step of the task on one system.
type Step struct {
	// ID is "<connection>/<step key>", or "<connection>@<n>/<step key>" for the n-th person of a
	// plan for several.
	ID    string `json:"id"`
	Key   string `json:"key"`
	Title string `json:"title"`
	// Says is the title with the values it is about, for a person.
	Says     *i18n.Msg `json:"says,omitempty"`
	Action   string    `json:"action"`
	Changes  bool      `json:"changes,omitempty"`
	Optional bool      `json:"optional,omitempty"`
	On       bool      `json:"on"`
	WaitDays int       `json:"wait_days,omitempty"`
	// Later says the step's input is worked out when it runs, from a step before it.
	Later bool `json:"later,omitempty"`
	Begun bool `json:"begun,omitempty"`
	// Names are what the step goes through, such as the groups it adds someone to, when that is
	// known although the rest of its input is worked out when it runs.
	Names []string `json:"names,omitempty"`
	// Does says what each of those runs will do, one sentence for each change counted.
	Does []i18n.Msg `json:"does,omitempty"`
	// CutFrom is how many items the list the step goes through had, when that is more than
	// contract.MaxStepItems: the step runs for the first of them only.
	CutFrom int `json:"cut_from,omitempty"`
	// Admin says the step gives administrator rights; Left names what it leaves out while it is
	// off.
	Admin bool     `json:"admin,omitempty"`
	Left  []string `json:"left,omitempty"`
	// Own says the step's action is one the user added, which incentru has not checked.
	Own bool `json:"own,omitempty"`
	// Skipped says the step's when does not hold, so it does not run.
	Skipped bool `json:"skipped,omitempty"`
	// Blocked says why the step cannot run on this machine, when it cannot.
	Blocked *i18n.Msg `json:"blocked,omitempty"`
	// Undo is "yes" when the step's changes can be undone from here, "no" when they cannot, and
	// "" when it is not known.
	Undo  string  `json:"undo,omitempty"`
	Items []*Item `json:"items,omitempty"`
	// State is the step's state in a run (Item states, for the whole step).
	State string `json:"state,omitempty"`

	// each are the items behind Names, for the plan's binding.
	each []any
}

// Item is one run of a step: the step itself, or one item of its each.
type Item struct {
	// ID is the step's id, with "/<n>" for an item of each.
	ID      string            `json:"id"`
	Item    any               `json:"item,omitempty"`
	Input   map[string]any    `json:"input,omitempty"`
	Preview *approval.Preview `json:"preview,omitempty"`
	// Names are what a person calls the things the input holds by an id, by input.
	Names map[string]string `json:"names,omitempty"`
	// Same says the system already is as the change would make it, so it is not made.
	Same bool `json:"same,omitempty"`
	// Anyway says the change is made although it is Same, because a later step of the job reads
	// what it gives. It counts as a change, so the person is asked for it.
	Anyway   bool     `json:"anyway,omitempty"`
	Problems []string `json:"problems,omitempty"`
	// Warnings are what the person should know before they say OK; the item runs all the same.
	Warnings []i18n.Msg `json:"warnings,omitempty"`
	// What a run did.
	State   string         `json:"state,omitempty"`
	Due     time.Time      `json:"due,omitzero"`
	Started time.Time      `json:"started,omitzero"`
	Ended   time.Time      `json:"ended,omitzero"`
	Out     any            `json:"out,omitempty"`
	Before  map[string]any `json:"before,omitempty"`
	// Message is the system's own words about a failure; Note is incentru's.
	Message string    `json:"message,omitempty"`
	Note    *i18n.Msg `json:"note,omitempty"`
	Shown   *Shown    `json:"shown,omitempty"`
	// UndoAction and UndoInput undo the item once it ran.
	UndoAction string         `json:"undo_action,omitempty"`
	UndoInput  map[string]any `json:"undo_input,omitempty"`
	// Unchanged is set when the action said it changed nothing, so there is nothing to undo.
	Unchanged bool `json:"unchanged,omitempty"`
	// Held is the id of the message the item left for a person's OK (HeldMessage). It is then Unchanged:
	// nothing was sent.
	Held string `json:"held,omitempty"`

	// bind is Input as Binding compares it, when Input was worked out from the time.
	bind map[string]any
}

// Shown is what a step that reads shows: one value, or a table.
type Shown = approval.Shown

// MaxShownRows is the most rows a shown table keeps.
const MaxShownRows = 200

// The states of a step item.
const (
	StateRead      = "read" // ran when the task was planned
	StatePending   = "pending"
	StateWaiting   = "waiting"
	StateRunning   = "running"
	StateDone      = "done"
	StateFailed    = "failed"
	StateSkipped   = "skipped"
	StateStopped   = "stopped"
	StateUndone    = "undone"
	StateCancelled = "cancelled"
)

// Idle says the item's change is not made, because the system already is as it would make it.
func (it *Item) Idle() bool { return it.Same && !it.Anyway }

// Changes counts the changes the plan makes: the items of steps that change something and
// run, without those that are already so, and the steps worked out when they run.
func (p *Plan) Changes() (changes, systems int) {
	in := map[string]bool{}
	for _, s := range p.Systems {
		if s.Things != nil && s.LeftOut == nil && !s.Off {
			if s.Things.Changes > 0 {
				changes += s.Things.Changes
				for _, c := range s.Things.Conns {
					in[c] = true
				}
			}
			continue
		}
		n := 0
		for _, st := range s.Steps {
			if !st.Changes || !st.On || st.Skipped || s.LeftOut != nil || s.Off {
				continue
			}
			if st.Later {
				n += max(1, len(st.Names))
			} else {
				for _, it := range st.Items {
					if !it.Idle() {
						n++
					}
				}
			}
		}
		if n > 0 {
			changes += n
			in[s.Conn] = true
		}
	}
	return changes, len(in)
}

// markAnyway marks the changes that are made although they are already so, for what later steps
// read of them.
func (p *Plan) markAnyway() {
	for _, s := range p.Systems {
		for _, st := range s.Steps {
			for _, it := range st.Items {
				it.Anyway = it.Same && (readsOut(s.steps(), st.Key) || p.takesOut(s))
			}
		}
	}
}

// Nothing says there is nothing left to change, because the systems already are as the plan
// would make them.
func (p *Plan) Nothing() bool {
	if n, _ := p.Changes(); n > 0 {
		return false
	}
	return slices.ContainsFunc(p.Systems, func(s *System) bool {
		if s.Things != nil && s.LeftOut == nil && !s.Off && s.Things.Counts[ThingAlready] > 0 {
			return true
		}
		return s.LeftOut == nil && !s.Off && slices.ContainsFunc(s.Steps, func(st *Step) bool {
			return st.On && !st.Skipped && slices.ContainsFunc(st.Items, func(it *Item) bool { return it.Same })
		})
	})
}

// NothingMsg is what a person is told when Nothing holds.
func NothingMsg() i18n.Msg { return i18n.F("Nothing to change: it is already so.") }

// Cuts says which steps go through only the first items of a longer list, once per message.
func (p *Plan) Cuts() []i18n.Msg {
	var out []i18n.Msg
	for _, s := range p.Systems {
		if s.Off || s.LeftOut != nil {
			continue
		}
		for _, m := range s.cuts() {
			if !slices.ContainsFunc(out, func(o i18n.Msg) bool { return o.English() == m.English() }) {
				out = append(out, m)
			}
		}
	}
	return out
}

// HiddenLast says which lists are not sorted as a person would see them, because the AI tool cannot
// see some of the values, once per message.
func (p *Plan) HiddenLast() []i18n.Msg {
	var out []i18n.Msg
	for _, s := range p.Systems {
		if s.Off || s.LeftOut != nil || s.List == nil || s.List.Do != contract.ListSort {
			continue
		}
		for _, it := range s.Steps[0].Items {
			for _, m := range it.Warnings {
				if !slices.ContainsFunc(out, func(o i18n.Msg) bool { return o.English() == m.English() }) {
					out = append(out, m)
				}
			}
		}
	}
	return out
}

func (s *System) cuts() []i18n.Msg {
	var out []i18n.Msg
	for _, st := range s.Steps {
		if st.CutFrom > 0 && st.On && !st.Skipped {
			out = append(out, i18n.F("%s in %s: only the first %s of %s are included.", i18n.M(st.Title), i18n.V(s.Conn),
				i18n.V(strconv.Itoa(contract.MaxStepItems)), i18n.V(strconv.Itoa(st.CutFrom))))
		}
	}
	return out
}

// cut is the part of list the step goes through. It notes on the step when that is not all of it.
func (st *Step) cut(list []any) []any {
	st.CutFrom = 0
	if len(list) > contract.MaxStepItems {
		st.CutFrom = len(list)
		list = list[:contract.MaxStepItems]
	}
	return list
}

// AtMsg says when the plan runs, when its inputs name a day still to come, or nil.
func (p *Plan) AtMsg() *i18n.Msg {
	if p.At.IsZero() {
		return nil
	}
	return note(i18n.F("Runs on %s", i18n.V(p.At.Format("2006-01-02 15:04"))))
}

// Blocked lists why the plan cannot run, once per reason: what stops its steps, and the problems
// its dry runs found.
func (p *Plan) Blocked() []i18n.Msg {
	out := p.Stopped()
	if m := p.Failing(); m != nil {
		out = append(out, *m)
	}
	return out
}

// Failing says in which systems a dry run found a problem, or is nil. What it found is on the
// items. A step of the person's own task that follows a change on the same connection does not
// count: its dry run cannot see that change, such as a group the task makes first.
func (p *Plan) Failing() *i18n.Msg {
	var in []string
	for _, s := range p.Systems {
		if s.Off || s.LeftOut != nil || s.after || slices.Contains(in, s.Conn) {
			continue
		}
		if slices.ContainsFunc(s.Steps, func(st *Step) bool {
			return st.On && !st.Skipped && slices.ContainsFunc(st.Items, func(it *Item) bool { return len(it.Problems) > 0 })
		}) {
			in = append(in, s.Conn)
		}
	}
	if len(in) == 0 {
		return nil
	}
	return note(i18n.F("The check found a problem in %s. Fix it before you run the task.", i18n.V(strings.Join(in, ", "))))
}

// Stopped lists why steps of the plan cannot run, once per reason, without the problems the dry
// runs found.
func (p *Plan) Stopped() []i18n.Msg {
	var out []i18n.Msg
	for _, s := range p.Systems {
		if s.Blocked != nil && !s.Off && s.LeftOut == nil {
			out = append(out, *s.Blocked)
		}
	}
	for _, s := range p.Systems {
		for _, st := range s.Steps {
			if st.Blocked != nil && st.On && !slices.ContainsFunc(out, func(m i18n.Msg) bool { return m.English() == st.Blocked.English() }) {
				out = append(out, *st.Blocked)
			}
		}
	}
	return out
}

// NothingRuns says why each system is left out, when all of those chosen are.
func (p *Plan) NothingRuns() []i18n.Msg {
	var out []i18n.Msg
	for _, s := range p.Systems {
		switch {
		case s.Off:
		case s.LeftOut == nil:
			return nil
		default:
			out = append(out, *s.LeftOut)
		}
	}
	return out
}

// Results are what the plan's reads show.
func (p *Plan) Results() []*Shown {
	var out []*Shown
	for _, s := range p.Systems {
		for _, st := range s.Steps {
			for _, it := range st.Items {
				if it.Shown != nil {
					out = append(out, it.Shown)
				}
			}
		}
	}
	return out
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Plan works out task id with the person's choices: it checks and binds the inputs, runs the
// reads that come before the first change, and shows each change with its preview and a dry
// run. Nothing changes. prepare may be nil.
func (e *Engine) Plan(ctx context.Context, id string, req Request, prepare Prepare) (*Plan, error) {
	d, err := e.Def(ctx, id)
	if err == nil && strings.HasPrefix(id, prefixWord) {
		err = fmt.Errorf("task %q: %w", id, ErrNotFound) // it only runs as a step
	}
	if errors.Is(err, ErrNotFound) {
		err = e.Hidden(ctx, id, req.By)
	}
	if err != nil {
		return nil, err
	}
	return e.planDef(ctx, d, req, prepare)
}

// planDef is Plan for a task that was found already.
func (e *Engine) planDef(ctx context.Context, d Def, req Request, prepare Prepare) (*Plan, error) {
	p, err := e.plan(ctx, d, req, prepare, planFrom{searcher: e.searcher(ctx), conns: e.conns})
	if err != nil {
		return nil, err
	}
	now := e.cfg.Now()
	p.Expires = now.Add(PlanTTL) // the check itself can take long
	e.warnWritten(ctx, p)
	e.mu.Lock()
	for k, old := range e.plans {
		if now.After(old.Expires) {
			delete(e.plans, k)
			delete(e.reports, k)
		}
	}
	p.Who = rules.From(ctx)
	e.plans[p.ID] = p
	e.mu.Unlock()
	e.rememberTables(d.ID, req.Tables)
	return p, nil
}

// planFrom is what a plan is worked out from besides the task and the request. Many plans can
// share it.
type planFrom struct {
	searcher *index.Searcher
	conns    func(context.Context) ([]Conn, error)
	// person, when set, is who the task makes accounts for, already worked out.
	person *NewPerson
}

// plan works out task d as Plan does, without keeping the plan for Start.
func (e *Engine) plan(ctx context.Context, d Def, req Request, prepare Prepare, from planFrom) (*Plan, error) {
	if d.Problem != nil {
		return nil, &ProblemError{*d.Problem}
	}
	if req.Only != nil {
		var err error
		if d, err = d.only(req.Only); err != nil {
			return nil, err
		}
		if len(d.Parts) == 0 && !e.peopleReportOf(ctx, d, req.Only) {
			return nil, &InputError{Msg: i18n.F("None of the systems you chose can do this.")}
		}
	}
	if err := d.chosen(req.Only); err != nil {
		return nil, err
	}
	if isUpToDate(d) {
		// What the task changes is known first, so that the rules are asked about just that.
		var err error
		if d, err = e.matched(ctx, d, req, prepare, from); err != nil {
			return nil, err
		}
	}
	uses, needs, err := e.mayPlan(ctx, d, req)
	if err != nil {
		return nil, err
	}
	if d.Every && len(d.Parts) > MaxSystems {
		return nil, &InputError{Msg: i18n.F("Choose at most %s systems at once.", i18n.V(fmt.Sprint(MaxSystems)))}
	}
	now := e.cfg.Now()
	many, err := d.each(&req)
	if err != nil {
		return nil, err
	}
	req.Inputs = fillPlaces(d, req.Inputs, from.searcher)
	if d.Own != nil {
		if req.Inputs, err = d.findTyped(req.Inputs, nil, from.searcher); err != nil {
			return nil, err
		}
	}
	checked, left, err := check(d.Needed(req.Steps), req.Inputs, now)
	if err != nil {
		return nil, err
	}
	if d.Action {
		for _, k := range left {
			delete(checked, k)
		}
	}
	conns, err := from.conns(ctx)
	if err != nil {
		return nil, err
	}
	namePicks(d.Inputs, checked, d.Parts, conns, from.searcher)
	if d.Every {
		d.byName(checked)
	}
	// The name the AI tool gave the job shows only in the job's description. Approvals, runs and
	// notifications don't use it, since it can say something other than what the job does.
	if d.Written != nil {
		d.Title = WrittenTitle
	}
	ctx, job := e.showTask(ctx, doing.Plan, d.Title, req.By, false)
	defer job.End()
	searcher := from.searcher
	file := ""
	if d.Own != nil && d.Version2() {
		file = fileSum(d.Own)
	}
	p := &Plan{File: file, ID: newID(), Uses: uses, Needs: needs, store: e.cfg.Store, Task: d.ID, Title: d.Title, Created: now, Expires: now.Add(PlanTTL), Inputs: checked, by: req.By,
		req: req, prepare: prepare, seen: req.Seen, carry: req.Carry, worked: req.Worked, Version2: d.Version2(), BySeen: req.Seen != nil, ByCarry: req.Carry != nil, form: d.Inputs, changing: d.Version2() && d.Changes(), picksIn: d.picksIn(), gathers: d.gathers(),
		Person: from.person, open: newOpenTables(nil)}
	for _, in := range d.Inputs {
		switch {
		case in.Type == "password":
			p.Passwords = append(p.Passwords, in.Key)
		case in.Type == contract.NewPassword:
			p.Made = append(p.Made, in.Key)
		case contract.IsIndexKind(in.Type):
			if p.Kinds == nil {
				p.Kinds = map[string]string{}
			}
			p.Kinds[in.Key] = in.Type
		}
	}
	if key := d.Starts(); key != "" {
		var ok bool
		if p.At, ok = startAt(inputText(checked, key), now); !ok {
			return nil, badInput(d.Inputs, key)
		}
	}
	if d.Own != nil && d.Own.AsksModel() {
		if req.Seen != nil || req.Carry != nil {
			return nil, &ProblemError{i18n.F("This task asks a model, so only you can run it.")}
		}
		p.asks = newAsking(d.Own.Questions(), req)
	}
	jobs := &previews{}
	switch {
	case len(req.Each) > 0:
		e.planEach(ctx, p, d, many, checked, left, jobs)
	case d.Own != nil:
		if err := e.planOwn(ctx, p, d, searcher, jobs); err != nil {
			return nil, err
		}
	case isAdmins(d):
		e.planAdmins(p, d, searcher)
	default:
		if err := e.planParts(ctx, p, d, checked, left, from, jobs); err != nil {
			return nil, err
		}
	}
	jobs.run(ctx, planTime(max(len(req.Each), len(jobs.jobs))))
	// The person sees a password they typed as such, never its value.
	p.hidePreviews()
	if d.Written != nil {
		p.markAnyway()
	}
	p.Questions = p.asks.count()
	changes, _ := p.Changes()
	p.Report = changes == 0 && !slices.ContainsFunc(p.Systems, func(s *System) bool {
		return slices.ContainsFunc(s.Steps, func(st *Step) bool { return st.Changes })
	})
	if p.rules = req.StopIf; p.rules == nil && d.Own != nil {
		p.rules = d.Own.StopIf
	} else if d.Own != nil && d.unstopped(p.rules) != nil {
		p.rules = slices.Concat(p.rules, d.Own.StopIf) // a comparison is never without the rules it needs
	}
	if len(p.rules) > 0 {
		if e.cfg.Given == nil {
			p.last = e.lastCounts(p.Task)
		}
		p.Brake = p.brake(p.rules, p.last)
	}
	return p, nil
}

// planPart works out the task's steps on one connection: it fills in and binds the inputs for it,
// and works out its steps.
func (e *Engine) planPart(ctx context.Context, p *Plan, d Def, part Part, checked map[string]any, left []string, from planFrom, jobs *previews) (*System, error) {
	s := &System{Conn: part.Conn.Name, ConnID: part.Conn.ID, Connector: part.Conn.Connector, Action: d.Action, conn: part.Conn}
	if on, ok := p.req.Systems[s.Conn]; ok && !on {
		s.Off = true
	}
	in := checked
	if p.prepare != nil {
		filled, err := p.prepare(s.Conn, checked)
		if err != nil {
			m := i18n.F("%s", i18n.V(err.Error()))
			s.LeftOut = &m
			in = nil
		} else {
			in = filled
		}
	}
	if s.LeftOut == nil {
		found, err := d.findTyped(in, p.typedIn(d, part.Conn), from.searcher)
		switch {
		case err == nil:
			in = found
		case d.Every:
			s.LeftOut = problemOf(err)
		default:
			return s, err
		}
	}
	if s.LeftOut == nil {
		d.Inputs, in, left, s.LeftOut = d.form(part, in, left, e.cfg.Now())
	}
	if s.LeftOut == nil {
		if err := checkTeams(d, in, from.searcher); err != nil {
			return s, err
		}
	}
	s.fill(d, part, in, left, from.searcher)
	if s.LeftOut == nil {
		if d.joining() {
			if p.Person == nil {
				var err error
				conns, _ := from.conns(ctx)
				if p.Person, err = newPerson(d.Inputs, from.searcher, conns, in); err != nil {
					return s, err
				}
			}
			snap := snapOf(from.searcher, part.Conn)
			joinSystem(s, p.Person, snap)
			if c, _ := s.Bound["colleague"].(map[string]any); !empty(in["colleague"]) && c["found"] != true && snap != nil && s.Blocked == nil && !p.req.Systems[s.Conn] {
				// The colleague does not use this system, so the new person starts without it.
				s.Off = true
			}
			if part.Task.SignIn != "" {
				v, _ := connector.EvalTask(part.Task.SignIn, map[string]any{"conn": settings(part.Conn)})
				s.SignIn, _ = v.(string)
			}
		}
	}
	if s.Blocked != nil && IsUnread(*s.Blocked) {
		e.listSteps(s, p.req, false)
		return s, nil
	}
	e.planSystem(ctx, p, s, s.Spec, p.req, jobs)
	s.teamSteps(d, snapOf(from.searcher, part.Conn))
	if part.match != nil {
		s.sayMatch(part.match)
	}
	return s, nil
}

// fill binds the inputs in for the system, unless it is left out, and sets the steps it runs.
// left are the inputs left empty that are not sent.
func (s *System) fill(d Def, part Part, in map[string]any, left []string, searcher *index.Searcher) {
	if d.Action {
		in = maps.Clone(in)
		maps.DeleteFunc(in, func(k string, _ any) bool { return slices.Contains(left, k) })
	}
	if s.LeftOut == nil {
		if d.Action {
			s.Bound, s.LeftOut = bindAction(d.Inputs, in, part.Conn, actionOf(part), searcher)
		} else {
			s.Bound, s.LeftOut = bind(d.Inputs, in, part.Conn, searcher)
			if d.changing() {
				s.LeftOut = compareTeams(d.Inputs, s.Bound, snapOf(searcher, part.Conn), part.Conn.Name, s.LeftOut)
			}
			if part.match != nil && s.LeftOut == nil {
				s.bindMatch(part.match)
			}
		}
	}
	if d.Action {
		s.Spec = actionTask(part.Task, d.Inputs, in)
	} else {
		s.Spec = leaveOut(part.Task, left)
		if !d.changing() && part.match == nil {
			s.unread(d.Inputs, in, searcher)
		}
	}
}

// actionOf is what the module says about the action of an action's form.
func actionOf(p Part) *contract.Action {
	if m := p.Conn.Module(); m != nil && m.Actions[p.Task.Steps[0].Action] != nil {
		return m.Actions[p.Task.Steps[0].Action]
	}
	return &contract.Action{}
}

// actionTask maps the inputs the person gave to the action's input: a person or a thing gives
// the value bindAction found for it. An input left empty is not sent, so the action's own
// default applies.
func actionTask(t contract.Task, inputs []contract.TaskInput, given map[string]any) contract.Task {
	step := t.Steps[0]
	step.Input = map[string]string{}
	for _, in := range inputs {
		v, ok := given[in.Key]
		if !ok || empty(v) {
			continue
		}
		if contract.IsIndexKind(in.Type) {
			step.Input[in.Key] = "input." + in.Key + "." + sendKey
		} else {
			step.Input[in.Key] = "input." + in.Key
		}
	}
	t.Steps = []contract.Step{step}
	return t
}

// planSystem works out the steps on one system. Reads before the first change run now; a
// change whose input depends on a step after it is worked out when it runs.
func (e *Engine) planSystem(ctx context.Context, p *Plan, s *System, task contract.Task, req Request, jobs *previews) {
	s.now = p.Created
	unknown := map[string]bool{} // steps whose output is not known before the run
	results := map[string]any{}
	changed := s.after
	for i, cs := range task.Steps {
		st := e.addStep(s, cs, req)
		doing.Current(ctx).TaskStep(s.Conn, shownTitle(p.Task, st.Title), i+1, len(task.Steps), s.conn.Module())
		if !st.On || s.LeftOut != nil || s.Off {
			if cs.Admin && s.LeftOut == nil && !s.Off {
				if _, names, ok := e.each(ctx, s, cs, unknown, results); ok {
					st.Left, st.Skipped = names, len(names) == 0
				}
			}
			unknown[cs.Key] = true
			continue
		}
		if dependsOn(cs, unknown) || cs.WaitDays > 0 {
			st.Later = true
			if cs.WaitDays == 0 {
				if items, names, ok := e.each(ctx, s, cs, unknown, results); ok {
					if cs.Each != "" {
						st.each = st.cut(items)
						st.Names = names[:len(st.each)]
					}
					if len(names) == 0 {
						st.Later, st.Skipped = false, true
					}
				}
			}
			if st.Changes && st.Later {
				st.Does = e.laterDoes(ctx, p, s, st, cs, results)
			}
			unknown[cs.Key] = true
			continue
		}
		vars := s.vars(results, nil)
		if cs.When != "" {
			ok, err := connector.EvalTask(cs.When, vars)
			if err != nil {
				st.Later = true
				unknown[cs.Key] = true
				continue
			}
			if ok != true {
				st.Skipped = true
				results[cs.Key] = map[string]any{"ok": false, "ran": false, "out": nil}
				continue
			}
		}
		items, err := e.items(st, cs, vars)
		if err != nil {
			st.Later = true
			unknown[cs.Key] = true
			continue
		}
		st.Items = items
		if s.Connector == "ldap" && cs.Action == "modify" && cs.Undo == nil && ldapPasswordsOnly(items) {
			st.Undo = "no"
		}
		if !st.Changes && !changed {
			e.readNow(ctx, p, s, st, cs, results)
			continue
		}
		if st.Changes {
			changed = true
			unknown[cs.Key] = true
			for _, it := range items {
				it.Names = e.namesFor(ctx, p, s, cs, it.Item, it.Input)
				jobs.add(func(ctx context.Context) { e.previewItem(ctx, p, s, st, cs, it) })
			}
			continue
		}
		// A read after a change runs after it.
		st.Later = true
		st.Items = nil
		unknown[cs.Key] = true
	}
}

// addStep adds a step to the system, on or off as the person chose.
func (e *Engine) addStep(s *System, cs contract.Step, req Request) *Step {
	m := s.conn.Module()
	a := m.Actions[cs.Action]
	st := &Step{ID: s.name() + "/" + cs.Key, Key: cs.Key, Title: cs.Title, Action: cs.Action,
		Changes: a == nil || !a.ReadOnly, Optional: cs.Optional || cs.Off, On: !cs.Off, WaitDays: cs.WaitDays, Admin: cs.Admin,
		Own: a != nil && a.Own}
	id := s.Conn + "/" + cs.Key
	if s.Stage != "" {
		id = st.ID
	}
	if on, ok := req.Steps[id]; ok && st.Optional {
		st.On = on
	}
	s.Steps = append(s.Steps, st)
	st.Undo = undoState(m, cs)
	if st.Changes && e.cfg.ReadOnly != nil && e.cfg.ReadOnly() {
		b := i18n.F("incentru may only look at your systems on this computer.")
		st.Blocked = &b
	}
	return st
}

// listSteps adds the steps of s.Spec without working them out. later says they are worked out
// when they run.
func (e *Engine) listSteps(s *System, req Request, later bool) {
	for _, cs := range s.Spec.Steps {
		st := e.addStep(s, cs, req)
		st.Later = later && st.On
	}
}

// each are the items a step goes through and their names, when they do not depend on a step
// that has not run. For a step that runs once, the one name is its title. ok is false when they
// are not known; there are none when the step's when does not hold. They are the whole list, which
// can be longer than what a step runs for.
func (e *Engine) each(ctx context.Context, s *System, cs contract.Step, unknown map[string]bool, results map[string]any) (items []any, names []string, ok bool) {
	if dependsOn(contract.Step{When: cs.When, Each: cs.Each}, unknown) {
		return nil, nil, false
	}
	vars := s.vars(results, nil)
	if cs.When != "" {
		v, err := connector.EvalTask(cs.When, vars)
		if err != nil {
			return nil, nil, false
		}
		if v != true {
			return nil, nil, true
		}
	}
	if cs.Each == "" {
		return []any{nil}, []string{cs.Title}, true
	}
	v, err := connector.EvalTask(cs.Each, vars)
	if err != nil {
		return nil, nil, false
	}
	items, _ = v.([]any)
	snap := snapOf(e.searcher(ctx), s.conn)
	for _, x := range items {
		names = append(names, itemName(x, snap))
	}
	return items, names, true
}

// itemName is what a person calls an item of a step's each: a group by its name, a thing by its
// title.
func itemName(x any, snap *index.Snapshot) string {
	if n := nameOfItem(x, snap); n != "" {
		return n
	}
	if m, ok := x.(map[string]any); ok {
		if s, _ := m["id"].(string); s != "" {
			return s
		}
	}
	return preview.Words(x)
}

// items are the step's runs: one, or one per item of its each, with the input worked out.
func (e *Engine) items(st *Step, cs contract.Step, vars map[string]any) ([]*Item, error) {
	if cs.Each == "" {
		in, err := evalInput(cs.Input, vars)
		if err != nil {
			return nil, err
		}
		return []*Item{{ID: st.ID, Input: in, bind: bindInput(cs.Input, vars)}}, nil
	}
	list, err := connector.EvalTask(cs.Each, vars)
	if err != nil {
		return nil, err
	}
	xs, _ := list.([]any)
	xs = st.cut(xs)
	var out []*Item
	for i, x := range xs {
		v := withItem(vars, x)
		in, err := evalInput(cs.Input, v)
		if err != nil {
			return nil, err
		}
		out = append(out, &Item{ID: fmt.Sprintf("%s/%d", st.ID, i+1), Item: x, Input: in, bind: bindInput(cs.Input, v)})
	}
	return out, nil
}

// bindInput is the input worked out as at the start of the day, or nil when no expression reads
// the time. Plans made on the same day then have the same binding, although now has moved on.
func bindInput(exprs map[string]string, vars map[string]any) map[string]any {
	reads := false
	for _, expr := range exprs {
		reads = reads || contract.ReadsNow(expr)
	}
	if !reads {
		return nil
	}
	text, _ := vars["now"].(string)
	now, err := time.Parse(time.RFC3339, text)
	if err != nil {
		return nil
	}
	v := maps.Clone(vars)
	v["now"] = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).Format(time.RFC3339)
	in, err := evalInput(exprs, v)
	if err != nil {
		return nil
	}
	return in
}

func withItem(vars map[string]any, item any) map[string]any {
	v := make(map[string]any, len(vars)+1)
	for k, x := range vars {
		v[k] = x
	}
	v["item"] = item
	return v
}

func evalInput(exprs map[string]string, vars map[string]any) (map[string]any, error) {
	in := map[string]any{}
	for k, expr := range exprs {
		v, err := connector.EvalTask(expr, vars)
		if err != nil {
			return nil, fmt.Errorf("input %s: %w", k, err)
		}
		if v != nil {
			in[k] = v
		}
	}
	return in, nil
}

// vars are the names a step's expressions see.
func (s *System) vars(results map[string]any, extra map[string]any) map[string]any {
	steps := make(map[string]any, len(results))
	for k, v := range results {
		steps[k] = v
	}
	v := map[string]any{"input": s.Bound, "steps": steps, "conn": settings(s.conn), "item": nil, "out": nil, "before": nil,
		"now": s.now.Format(time.RFC3339)}
	for k, x := range extra {
		v[k] = x
	}
	return v
}

var stepName = regexp.MustCompile(`steps\.([A-Za-z0-9_]+)`)

// dependsOn says one of the step's expressions names a step in unknown.
func dependsOn(cs contract.Step, unknown map[string]bool) bool {
	for at, expr := range cs.Exprs() {
		if strings.HasPrefix(at, "undo.") || strings.HasPrefix(at, "show.") || at == "expect" {
			continue
		}
		for _, m := range stepName.FindAllStringSubmatch(expr, -1) {
			if unknown[m[1]] {
				return true
			}
		}
	}
	return false
}

// A password-only modify has no previous values for the directory to restore.
func ldapPasswordsOnly(items []*Item) bool {
	for _, it := range items {
		changes, _ := it.Input["changes"].(map[string]any)
		for name := range changes {
			if !connector.LDAPCredential(name) {
				return false
			}
		}
	}
	return len(items) > 0
}

// undoState says whether the step's changes can be undone from here.
func undoState(m *contract.Module, cs contract.Step) string {
	a := m.Actions[cs.Action]
	switch {
	case a == nil || a.ReadOnly:
		return ""
	case cs.Undo != nil || a.Undo.Action != "":
		return "yes"
	case a.Undo.Never:
		return "no"
	}
	return ""
}

// readNow runs a read step while planning and keeps what it read.
func (e *Engine) readNow(ctx context.Context, p *Plan, s *System, st *Step, cs contract.Step, results map[string]any) {
	var outs []any
	ok := true
	for _, it := range st.Items {
		out, msg := e.readItem(ctx, s, cs.Action, it.Input, callInfo{task: p.Task, step: it.ID, by: p.by})
		it.State, it.Out, it.Message = StateRead, out, msg
		if msg != "" {
			it.State, ok = StateFailed, false
		} else if cs.Expect != "" {
			if v, err := connector.EvalTask(cs.Expect, s.vars(results, map[string]any{"out": out, "item": it.Item})); err != nil || v != true {
				it.State, ok = StateFailed, false
			}
		}
		if cs.Taken != "" && s.Blocked == nil {
			s.Blocked = e.takenHere(s, cs, it, results)
		}
		it.Shown = shown(ctx, cs, s, results, it, e)
		outs = append(outs, out)
	}
	st.State = StateRead
	if !ok {
		st.State = StateFailed
	}
	results[cs.Key] = stepResult(cs, ok, true, outs)
}

// readItem runs a read action, and reads its list to the end when a later step needs all of it.
func (e *Engine) readItem(ctx context.Context, s *System, action string, in map[string]any, info callInfo) (out any, msg string) {
	switch {
	case s.read != nil:
		return nil, s.read(ctx, action, in, info)
	case s.Whole == "" || !s.readOnly(action):
		return e.call(ctx, s, in, action, false, info)
	}
	in = s.action(action).FirstPart(in)
	if out, msg = e.call(ctx, s, in, action, false, info); msg != "" {
		return out, msg
	}
	all, cut, msg := e.readWhole(ctx, s, action, s.Whole, in, out, info)
	if cut {
		m, _ := all.(map[string]any)
		s.CutAt = max(1, lengthOf(m, s.Whole))
	}
	return all, msg
}

// takenHere is why the task cannot run on the system, by what the step read about the new
// person's login or address: it is in use there, or the step could not tell.
func (e *Engine) takenHere(s *System, cs contract.Step, it *Item, results map[string]any) *i18n.Msg {
	why := it.Message
	if why == "" {
		v, err := connector.EvalTask(cs.Taken, s.vars(results, map[string]any{"out": it.Out, "item": it.Item}))
		if err == nil {
			if t, _ := v.(string); t != "" {
				return takenIn(t, s.Conn)
			}
			return nil
		}
		why = err.Error()
	}
	return note(i18n.F("Could not check in %s that the login and the address are free: %s", i18n.V(s.Conn), i18n.V(why)))
}

func stepResult(cs contract.Step, ok, ran bool, outs []any) map[string]any {
	var out any
	if cs.Each != "" {
		out = outs
		if outs == nil {
			out = []any{}
		}
	} else if len(outs) > 0 {
		out = outs[0]
	}
	return map[string]any{"ok": ok, "ran": ran, "out": out}
}

// look reads the values now that the item's change is about, and makes its preview of them.
func (e *Engine) look(ctx context.Context, p *Plan, s *System, st *Step, cs contract.Step, it *Item) {
	plan := preview.For(e.change(ctx, p, s, cs, st.Title, it.Input, it.Names))
	var before map[string]any
	failed := false
	if plan.Read != "" {
		before, failed = preview.ReadBefore(rules.PreviewOf(ctx, cs.Action), preview.RunFunc(e.read), s.conn.C, &s.conn.Connection, plan.Read, plan.ReadInput, "task-preview-"+newID())
		e.record(callInfo{step: it.ID}, s, plan.Read, false, !failed, true)
	}
	it.Preview, it.Before = plan.Make(before, failed, e.cfg.Now(), nil), before
}

// previewItem shows one change: what its preview read finds now and what it sets, and the
// problems a dry run finds.
func (e *Engine) previewItem(ctx context.Context, p *Plan, s *System, st *Step, cs contract.Step, it *Item) {
	e.look(ctx, p, s, st, cs, it)
	if st.Blocked != nil {
		return
	}
	// A password like the one it will send, thrown away after the dry run.
	pw := newPassword()
	in, made := p.withMade(cs, it.Input, func() string { return pw })
	out, msg := e.call(ctx, s, in, st.Action, true, callInfo{})
	if made {
		out, msg = unmade(out, pw), unmade(msg, pw).(string)
	}
	if msg != "" {
		it.Problems = append(it.Problems, msg)
	}
	if m, ok := out.(map[string]any); ok {
		if ps, ok := m["problems"].([]any); ok {
			for _, x := range ps {
				it.Problems = append(it.Problems, fmt.Sprint(x))
			}
		}
	}
	it.Same = len(it.Problems) == 0 && p.At.IsZero() && !made && !sends(it.Input, p.passwordValues()) &&
		showsAll(s.conn.C, st.Action, it.Input) && already(it)
}

// previews runs the preview jobs, a few at a time, within a time limit.
type previews struct{ jobs []func(context.Context) }

func (p *previews) add(f func(context.Context)) { p.jobs = append(p.jobs, f) }

func (p *previews) run(ctx context.Context, limit time.Duration) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	sem := make(chan struct{}, previewParallel)
	var wg sync.WaitGroup
	for _, f := range p.jobs {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			c, cancel := context.WithTimeout(ctx, previewEach+previewEach)
			defer cancel()
			f(c)
		}()
	}
	wg.Wait()
}

type callInfo struct {
	started         time.Time // when the call was made
	task, run, step string
	by              By
	undo            bool
	// unsure, when set, is told that a call failed and may still have changed something.
	unsure *bool
}

// call runs one action on the system, as a dry run when dry is set. It returns the output, and
// a message in plain words when the call failed.
func (e *Engine) call(ctx context.Context, s *System, input map[string]any, action string, dry bool, info callInfo) (any, string) {
	out, msg, _ := e.callTask(ctx, s, input, action, dry, info, &agentv2.Task{}, nil)
	return out, msg
}

// callParts runs an action that gives a long list, or a part of one. each gets the parts, as JSON,
// when the action's connector gives them one by one; streamed says so. Otherwise out is what it
// gave.
func (e *Engine) callParts(ctx context.Context, s *System, input map[string]any, action string, info callInfo, each func(part []byte) error) (out any, msg string, streamed bool) {
	return e.callTask(ctx, s, input, action, false, info, &agentv2.Task{TimeoutMs: uint64(listTime.Milliseconds()), MaxOutputBytes: listBytes}, each)
}

// callTask runs the action as the task t, whose limits it keeps.
func (e *Engine) callTask(ctx context.Context, s *System, input map[string]any, action string, dry bool, info callInfo, t *agentv2.Task, each func(part []byte) error) (any, string, bool) {
	if input == nil {
		input = map[string]any{}
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err.Error(), false
	}
	pc, err := s.conn.Proto()
	if err != nil {
		return nil, err.Error(), false
	}
	e.mu.Lock()
	e.seq++
	id := fmt.Sprintf("task-%d", e.seq)
	e.mu.Unlock()
	t.TaskId, t.DryRun, t.Kind = id, dry, &agentv2.Task_Invoke{Invoke: &agentv2.Invoke{Connector: s.Connector, Action: action, InputJson: raw, Connection: pc}}
	info.started = time.Now()
	var r *agentv2.Result
	var detail string
	streamed := false
	recent, _ := ctx.Value(readsKey{}).(*recentReads)
	recentKey := ""
	if recent != nil {
		recentKey = strings.Join([]string{s.ConnID, s.Connector, action, string(raw)}, "\x00")
		r = recent.find(recentKey, e.cfg.Now())
	} else if each != nil && e.cfg.RunParts != nil {
		r, detail, streamed = e.cfg.RunParts(ctx, t, each)
	}
	if r == nil || !streamed && r.GetFailed().GetError().GetCode() == agentv2.ErrorCode_ERROR_CODE_RATE_LIMITED {
		r, detail = e.run(ctx, t, sentOnce(s.action(action)))
		if recent != nil && s.readOnly(action) && r.GetSucceeded() != nil {
			recent.keep(recentKey, r, e.cfg.Now())
		}
	}
	var out any
	if ok := r.GetSucceeded(); ok != nil {
		_ = json.Unmarshal(ok.GetOutputJson(), &out)
		if !dry && info.task != "" {
			e.record(info, s, action, !s.readOnly(action), true, false)
		}
		return out, "", streamed
	}
	msg := "the step gave no result"
	if f := r.GetFailed(); f != nil {
		msg = f.GetError().GetMessage()
		if d := connector.ShortDetail(detail); d != "" {
			msg += ": " + d
		}
		_ = json.Unmarshal(f.GetOutputJson(), &out)
	}
	if info.unsure != nil {
		*info.unsure = !refusedWhole(r.GetFailed(), s.action(action))
	}
	if !dry && info.task != "" {
		e.record(info, s, action, !s.readOnly(action), false, false)
	}
	return out, msg, streamed
}

func (s *System) readOnly(action string) bool {
	a := s.action(action)
	return a != nil && a.ReadOnly
}

// action is what the module says about the action, or nil.
func (s *System) action(key string) *contract.Action {
	if m := s.conn.Module(); m != nil {
		return m.Actions[key]
	}
	return nil
}

// record writes the activity entry of a call a task made: names only.
func (e *Engine) record(info callInfo, s *System, action string, change, ok, previewRead bool) {
	if e.cfg.Activity == nil {
		return
	}
	tool := info.by.tool()
	if previewRead {
		tool = activityPreviewTool
	}
	entry := activityEntry(e.cfg.Now(), tool, s.Conn, action, change, ok, info)
	if !info.started.IsZero() {
		entry.TookMS = new(time.Since(info.started).Milliseconds())
	}
	e.cfg.Activity(entry)
}

// shown is what a read step's item shows.
func shown(ctx context.Context, cs contract.Step, s *System, results map[string]any, it *Item, e *Engine) *Shown {
	if it.Message != "" {
		return nil
	}
	if cs.Show == nil {
		if s.Action {
			a := s.action(cs.Action)
			var order []string
			if a != nil {
				order = a.OutputOrder
			}
			sh := autoShow(s.Spec.Title, it.Out, order)
			sh.Says = sentences(a, it.Out)
			if out, ok := it.Out.(map[string]any); ok && len(out) == 1 && out["says"] != nil && len(sh.Says) > 0 {
				sh.Columns, sh.Rows = nil, nil
			}
			tables := sh.Parts
			if len(tables) == 0 {
				tables = []*Shown{sh}
			}
			for _, t := range tables {
				t.Cut = len(t.Rows) > 0 && cutList(a, it.Input, it.Out, len(t.Rows)+t.More)
			}
			e.link(ctx, sh, s, cs.Action, it.Out, order)
			return sh
		}
		return nil
	}
	vars := s.vars(results, map[string]any{"out": it.Out, "item": it.Item})
	a := s.action(cs.Action)
	sh := &Shown{Label: cs.Show.Label, Says: sentences(a, it.Out)}
	if cs.Show.Value != "" {
		v, err := connector.EvalTask(cs.Show.Value, vars)
		if err != nil {
			return nil
		}
		sh.Value = preview.Words(v)
		return sh
	}
	rows, err := connector.EvalTask(cs.Show.Rows, vars)
	if err != nil {
		return nil
	}
	for _, c := range cs.Show.Columns {
		sh.Columns = append(sh.Columns, c.Label)
	}
	list, _ := rows.([]any)
	for i, r := range list {
		if i >= MaxShownRows {
			sh.More = len(list) - MaxShownRows
			break
		}
		row := make([]string, len(cs.Show.Columns))
		for j, c := range cs.Show.Columns {
			if v, err := connector.EvalColumn(c.Value, withRow(vars, r)); err == nil {
				row[j] = cell(v)
			}
		}
		sh.Rows = append(sh.Rows, row)
	}
	sh.Cut = len(list) > 0 && cutList(a, it.Input, it.Out, len(list))
	return sh
}

func withRow(vars map[string]any, row any) map[string]any {
	v := withItem(vars, vars["item"])
	v["row"] = row
	return v
}

// flatten keeps a row's plain values and lists of plain values, with those of the objects it
// holds one level down named "<key> <field>".
func flatten(row map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range row {
		switch x := v.(type) {
		case map[string]any:
			for k2, v2 := range x {
				if plain(v2) {
					out[k+" "+k2] = v2
				}
			}
		default:
			if plain(x) {
				out[k] = x
			}
		}
	}
	return out
}

// plain is a plain value, or a list of them.
func plain(v any) bool {
	if l, ok := v.([]any); ok {
		return !slices.ContainsFunc(l, func(x any) bool { return !scalar(x) })
	}
	return scalar(v)
}

func scalar(v any) bool {
	switch v.(type) {
	case string, float64, bool, nil:
		return true
	}
	return false
}

func sortedKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// waiting says something of the own task's step is worked out only when it runs, because it waits
// for an earlier one.
func (s *System) waiting() bool {
	return s.Stage != "" && !s.Off && s.LeftOut == nil &&
		(s.Later || slices.ContainsFunc(s.Steps, func(st *Step) bool { return st.Later && st.On }))
}

// Binding is what the plan changes, for binding an approval to it: each change step that is on,
// with the input of each of its items, and whether it is worked out when it runs. A step of an
// own task that waits for an earlier one counts with where its details come from, also when it
// only reads: a later change may use what it finds. An input worked out from the time counts as at
// the start of the day. Two plans with the same binding make the same
// changes.
func (p *Plan) Binding() []any {
	var out []any
	for _, sys := range p.Systems {
		if sys.Match != nil && !sys.Off && sys.LeftOut == nil {
			// What the systems said counts too, so that an OK is only for what the person saw.
			out = append(out, map[string]any{"match": sys.Conn, "right": sys.Match.Right, "lines": sys.Match.Lines})
		}
		waits := sys.waiting()
		if waits {
			from, answers := map[string]any{}, map[string]any{}
			for _, g := range sys.Given {
				from[g.Key] = g.OwnValue
				if g.Ask != "" {
					answers[g.Key] = p.Inputs[g.Ask]
				} else if g.Text != "" || g.Formula != "" {
					for _, r := range g.Reads() {
						if r.Path[0] == values.NameAsk {
							answers["ask."+r.Path[1]] = p.Inputs[r.Path[1]]
						}
					}
				}
			}
			b := map[string]any{"stage": sys.name(), "of": sys.StageOf, "known": sys.Known, "from": from, "answers": answers}
			if sys.Each != nil {
				b["each"] = sys.Each.OwnEach
			}
			if len(sys.If) > 0 {
				b["if"] = sys.If
			}
			if sys.Holds != "" {
				b["holds"] = true
			}
			if sys.List != nil {
				b["list"] = sys.List
			}
			out = append(out, b)
		}
		if sys.Things != nil && !sys.Off && sys.LeftOut == nil {
			out = append(out, map[string]any{"block": sys.Stage, "each": sys.Each.OwnEach, "things": sys.Things.Digest})
			continue
		}
		for _, st := range sys.Steps {
			if !st.On || st.Skipped || !st.Changes && !(waits && st.Later) {
				continue
			}
			var items []any
			for _, it := range st.Items {
				in := it.Input
				if it.bind != nil {
					in = it.bind
				}
				b := map[string]any{"id": it.ID, "input": in}
				if it.Same {
					// It is not made: when it no longer is so, the plan makes one more change.
					b["same"] = true
				}
				items = append(items, b)
			}
			b := map[string]any{"id": st.ID, "later": st.Later, "items": items}
			if len(st.each) > 0 {
				b["each"] = st.each
			}
			if sys.Holds != "" {
				b["holds"] = true
			}
			out = append(out, b)
		}
	}
	if p.Person != nil && p.Person.Start != "" {
		out = append(out, map[string]any{"start": p.Person.Start})
	}
	if b := p.Brake; b != nil {
		out = append(out, map[string]any{"brake": b.Rule, "n": b.N})
	}
	return out
}

// Bound is Binding as text, to keep and to compare with that of a later plan.
func (p *Plan) Bound() string {
	raw, _ := json.Marshal(p.Binding())
	return string(raw)
}
