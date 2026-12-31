// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package routines runs routines: checks on a schedule, and "when this happens, do that". A
// routine starts on a schedule, when the index notices a change, or when a watch finds
// something new. It checks, tells the person, runs tasks and saves lists. A task that changes
// something waits for the person's OK unless they turned that off for the routine; the owner's
// locks apply to everything it does, as they do to every task.
package routines

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/access"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/copies"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/ready"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/tasks"
)

// Session is the approval session of the changes routines ask for.
const Session = "routines"

// ApprovalWait is how long a change a routine asks for waits for the person's OK.
const ApprovalWait = 24 * time.Hour

// maxChangeRuns is the most runs the changes noticed start in one go; the rest are told of in
// one note.
const maxChangeRuns = 20

// The states of a run.
const (
	StateDone     = "done"
	StateNothing  = "nothing"
	StateWaiting  = "waiting"
	StateDeclined = "declined"
	StateExpired  = "expired"
	StateFailed   = "failed"
	StateRunning  = "running"
	StateBlocked  = "blocked"
)

// The triggers of a run.
const (
	TriggerSchedule = "schedule"
	TriggerChange   = "change"
	TriggerFound    = "found"
	TriggerByHand   = "by hand"
)

// Finding is what one watch found on one system.
type Finding struct {
	// System is the connection's name, Conn its id.
	System string `json:"system"`
	Conn   string `json:"conn,omitempty"`
	Watch  string `json:"watch"`
	Topic  string `json:"topic,omitempty"`
	Count  int    `json:"count"`
	// Says is the sentence, {count} and {system} filled in, in English; Template is the watch's
	// own text, which the module's translations translate.
	Says     string `json:"says"`
	Template string `json:"template,omitempty"`
	// Items are the titles of a few of the items found, people's details replaced.
	Items []string `json:"items,omitempty"`
	Fix   string   `json:"fix,omitempty"`
	// Review is the access review that is ready.
	Review string `json:"review,omitempty"`
	// CheckUp is the check-up that found something changed, and Words what changed, in a form
	// any language can be made from.
	CheckUp string    `json:"check_up,omitempty"`
	Words   *i18n.Msg `json:"words,omitempty"`
	// Over says what was found is over; Minutes is about how long it lasted, as the checks saw it.
	Over    bool `json:"over,omitempty"`
	Minutes int  `json:"minutes,omitempty"`
}

// Quiet is one system a check looked at without finding anything, so that the run can say so in
// any language.
type Quiet struct {
	Watch  string `json:"watch"`
	Title  string `json:"title"`
	Conn   string `json:"conn,omitempty"`
	System string `json:"system,omitempty"`
	// Label is what the counted things are called, such as "People", and Count how many it looked
	// at, or -1 when the check cannot tell.
	Label string `json:"label,omitempty"`
	Count int    `json:"count"`
	// Unread says the check had nothing to look at, because the system has not been read yet.
	Unread bool `json:"unread,omitempty"`
	// One and Many are the check's own words for this, if it has any.
	One  string `json:"one,omitempty"`
	Many string `json:"many,omitempty"`
}

// Run is one run of a routine. It holds sentences, counts and stand-ins: never values read
// from a system as they are.
type Run struct {
	ID       string    `json:"id"`
	Routine  string    `json:"routine"`
	Name     string    `json:"name"`
	Trigger  string    `json:"trigger"`
	Started  time.Time `json:"started"`
	Finished time.Time `json:"finished,omitzero"`
	// Due is when a scheduled run was meant to start; Late says it started well after.
	Due   time.Time  `json:"due,omitzero"`
	Late  bool       `json:"late,omitempty"`
	Note  *i18n.Msg  `json:"note,omitempty"`
	Quiet []Quiet    `json:"quiet,omitempty"`
	Found []Finding  `json:"found,omitempty"`
	Did   []i18n.Msg `json:"did,omitempty"`
	// TaskRun is the task run it started; ApprovalID the change waiting for the person's OK.
	TaskRun    string `json:"task_run,omitempty"`
	ApprovalID string `json:"approval_id,omitempty"`
	// List is the file name of the list it saved; ListCopy the copy that can put the names in it
	// back.
	List     string `json:"list,omitempty"`
	ListCopy string `json:"list_copy,omitempty"`
	State    string `json:"state"`
	// Worked says the run checked the systems or made a report, rather than only telling someone or
	// stopping at the routine's condition. A run that started a task has TaskRun instead.
	Worked bool `json:"worked,omitempty"`
	// Page is the report the run made, people's details replaced; ReportCopy the copy of it, a
	// PDF that can put the names in it back. Report is what a report without a period shows.
	Page       *tasks.Report  `json:"page,omitempty"`
	ReportCopy string         `json:"report_copy,omitempty"`
	Report     []*tasks.Shown `json:"report,omitempty"`
	// Reports are the reports it made, one for each client.
	Reports []ClientReport `json:"reports,omitempty"`
	// reportPDF is the copy's file, attached to the run's email.
	reportPDF []byte
	attach    bool
	// Summary says the run goes into the next morning summary.
	Summary bool `json:"summary,omitempty"`
	// Waiting is what the run does once the person says OK.
	Waiting *waiting `json:"waiting,omitempty"`
	// After is what the run does once the task it started is done.
	After *after `json:"after,omitempty"`
	// ResultOf is the task run a result of the routine is of, and checked the check of a task that only
	// read, in its place.
	ResultOf string `json:"result_of,omitempty"`
	checked  *tasks.Run
}

// waiting is a run's task that waits for the person's OK, and what comes after it. It is
// dropped once the run goes on.
type waiting struct {
	Task    string         `json:"task"`
	Title   string         `json:"title"`
	Request tasks.Request  `json:"request"`
	Binding string         `json:"binding"`
	Next    int            `json:"next"`
	Vars    map[string]any `json:"vars,omitempty"`
	// Keys and Lasts are the fingerprints of each finding's items and whether they last, so what
	// was told of before the task is not told again after it.
	Keys  [][]string `json:"keys,omitempty"`
	Lasts []bool     `json:"lasts,omitempty"`
	// Stopped says the task waits because it would change more than its rules allow.
	Stopped bool `json:"stopped,omitempty"`
}

// Conn is a connection routines may use.
type Conn = tasks.Conn

// Notice is a notification for the person.
type Notice struct {
	ID         string
	Title      string
	Body       string
	ApprovalID string
	Run        string
}

// Config is what an Engine needs.
type Config struct {
	// State is the state folder; Files are the folders of routines written as files.
	State string
	Files []string
	// Env seals the runs. Without it no run is kept and the routines do not run.
	Env   *secrets.Envelope
	Tasks *tasks.Engine
	// Index is the index's store, nil when nothing is indexed.
	Index func() *index.Store
	// Approvals keeps the changes that wait for the person's OK.
	Approvals *approval.Store
	// Rules are the rules about who may do what.
	Rules *rules.Source
	// AskAlways says the owner's locks ask for an OK on every change.
	AskAlways func() bool
	// NoReveal keeps real values out of the lists shown for approval.
	NoReveal func() bool
	// Notify, when set, shows the person a notification on this computer.
	Notify func(Notice)
	// Reach is how the person wants to be reached: on this computer only when nil.
	Reach func() local.Reach
	// Link is the link that opens a page of the app, for a message read elsewhere.
	Link func(route string) string
	// Clients are the clients the systems are kept by, nil when there are none.
	Clients func() []local.Customer
	// OwnWords are the words the owner always wants replaced, nil when there are none.
	OwnWords func() []copies.Word
	// Test runs the connection test of a system.
	Test func(ctx context.Context, conn string) (TestResult, error)
	// Activity is told of every run.
	Activity func(activity.Entry)
	// Mask replaces people's details in a value with stand-ins, the way AI tools get it.
	Mask func(v any) any
	// Visible says AI tools get every value at the path in what an action of a connection gives, by the
	// connection's id. Without it none counts as such.
	Visible func(conn, path string, number bool) bool
	// Lang is the person's language.
	Lang func() string
	Now  func() time.Time
	Log  *slog.Logger
}

// Engine runs routines.
type Engine struct {
	cfg Config
	// fixed are the connections of an engine that only checks watches for one step of a task.
	fixed []Conn
	st    *store
	mu    sync.Mutex
	last  time.Time
	// watchMu is held while a system's watch is turned on or off.
	watchMu sync.Mutex
	kick    chan struct{}
	// sent are the messages that went out and could not be taken off the queue; only the holder
	// of due.lock uses it.
	sent map[string]bool
	// apartRuns are the long runs that go on by themselves, and leftOnce ends those a stopped
	// incentru left.
	apartRuns sync.WaitGroup
	leftOnce  sync.Once
}

// New returns an engine.
func New(cfg Config) *Engine {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}
	if cfg.Lang == nil {
		cfg.Lang = func() string { return i18n.English }
	}
	if cfg.Mask == nil {
		cfg.Mask = func(any) any { return nil }
	}
	return &Engine{cfg: cfg, kick: make(chan struct{}, 1),
		st: &store{dir: filepath.Join(cfg.State, Dir), files: cfg.Files, env: cfg.Env}}
}

// Item is a routine as lists show it.
type Item struct {
	contract.Routine
	// Owner is who turned it on.
	Owner rules.Caller `json:"-"`
	On    bool         `json:"on"`
	// File is the file it is written in, when it is; Problem says why it cannot run.
	File    string `json:"file,omitempty"`
	Problem string `json:"problem,omitempty"`
	// Ask says a change it makes waits for the person's OK.
	Ask  bool      `json:"ask"`
	Next time.Time `json:"next,omitzero"`
	Last *Run      `json:"last,omitempty"`
	// Lately are its last runs, the oldest first.
	Lately []Ran `json:"-"`
	// Unseen is the run whose findings the person was told of here and hasn't marked as seen.
	Unseen string `json:"unseen,omitempty"`
	// Checked is when a routine that also tells what is over last looked and nothing was wrong.
	Checked time.Time `json:"checked,omitzero"`
}

// noOwner is why a routine doesn't run that nobody the rules know turned on.
const noOwner = "it isn't known whose routine this is, and here everything runs for somebody: turn it off and on again to make it yours"

// owned returns ctx for the work of a routine of owner. ok is false when there are rules and it isn't
// known who the owner is.
func (e *Engine) owned(ctx context.Context, owner rules.Caller) (_ context.Context, ok bool) {
	set := e.cfg.Rules.Current()
	if set == nil {
		return ctx, true
	}
	owner = set.Asker(owner)
	return rules.For(ctx, owner), owner != (rules.Caller{})
}

// asOwner returns ctx for the work of the routine id.
func (e *Engine) asOwner(ctx context.Context, id string) context.Context {
	st, err := e.st.state()
	if err != nil {
		return rules.As(ctx, "") // nobody may do anything
	}
	ctx, _ = e.owned(ctx, st.of(id).Owner)
	return ctx
}

// keptTaskRuns is how many of the last runs of its task TaskRuns gives.
const keptTaskRuns = 3

// TaskRuns are the last runs of its task the routine with the id started, the last one first. since
// says that it also ran after them without starting one.
func (e *Engine) TaskRuns(id string) (runs []string, since bool) {
	st, err := e.st.state()
	if err != nil {
		return nil, false
	}
	for _, l := range slices.Backward(st.of(id).Lately) {
		r, err := e.st.run(l.Run)
		if err != nil || r == nil || r.TaskRun == "" {
			since = since || len(runs) == 0
			continue
		}
		if runs = append(runs, r.TaskRun); len(runs) == keptTaskRuns {
			break
		}
	}
	return runs, since
}

// List is every routine: those made in the app, then those written as files.
func (e *Engine) List() ([]Item, error) {
	saved, err := e.st.saved()
	if err != nil {
		return nil, err
	}
	st, err := e.st.state()
	if err != nil {
		return nil, err
	}
	var out []Item
	add := func(r contract.Routine, file, problem string) {
		s := st.of(r.ID)
		if _, ok := e.owned(context.Background(), s.Owner); !ok && problem == "" && !s.Off {
			problem = noOwner
		}
		it := Item{Routine: r, Owner: s.Owner, On: !s.Off && problem == "", File: file, Problem: problem, Ask: e.asks(r), Next: s.Next, Lately: s.Lately}
		if s.Last != "" {
			it.Last, _ = e.st.run(s.Last)
			if it.Last != nil {
				it.Last.Waiting, it.Last.After = nil, nil
			}
		}
		if s.Told != "" && e.st.hasRun(s.Told) {
			it.Unseen = s.Told
		}
		if tellsBack(r) && len(s.Open) == 0 {
			it.Checked = s.Checked
		}
		out = append(out, it)
	}
	ids := map[string]bool{}
	for _, r := range saved {
		ids[r.ID] = true
		add(r, "", "")
	}
	for _, f := range e.st.fromFiles() {
		if !ids[f.Routine.ID] {
			add(f.Routine, f.Path, f.Problem)
		}
	}
	return out, nil
}

// Get is the routine with the id.
func (e *Engine) Get(id string) (Item, error) {
	items, err := e.List()
	if err != nil {
		return Item{}, err
	}
	for _, it := range items {
		if it.ID == id {
			return it, nil
		}
	}
	return Item{}, fmt.Errorf("routine %q: %w", id, ErrNotFound)
}

// Unseen are the runs whose findings the person was told of here and hasn't marked as
// seen, one per routine, newest first.
func (e *Engine) Unseen() ([]*Run, error) {
	items, err := e.List()
	if err != nil {
		return nil, err
	}
	st, err := e.st.state()
	if err != nil {
		return nil, err
	}
	var out []*Run
	for _, it := range items {
		if it.Unseen == "" {
			continue
		}
		r, err := e.st.run(it.Unseen)
		if err != nil {
			continue
		}
		r.Waiting, r.After = nil, nil
		// What is over already is not shown as if it still were so.
		if open := st.of(it.ID).Open; len(open) > 0 {
			r.Found = stillOpen(open)
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Started.After(out[j].Started) })
	return out, nil
}

// Owner is who turned the routine id on; nobody for one that is gone.
func (e *Engine) Owner(id string) rules.Caller {
	st, err := e.st.state()
	if err != nil {
		return rules.Caller{}
	}
	return st.of(id).Owner
}

// Seen marks the run's findings as seen. A run already seen, or replaced by a newer one,
// is left as it is.
func (e *Engine) Seen(runID string) error {
	if !runPattern.MatchString(runID) {
		return fmt.Errorf("run %q: %w", runID, ErrNotFound)
	}
	return e.st.update(func(sf *stateFile) error {
		for _, s := range sf.Routines {
			if s != nil && s.Told == runID {
				s.Told = ""
			}
		}
		return nil
	})
}

// asks says a change the routine makes waits for an OK.
func (e *Engine) asks(r contract.Routine) bool {
	return r.AskFirst == nil || *r.AskFirst || (e.cfg.AskAlways != nil && e.cfg.AskAlways())
}

// Save keeps a routine made in the app, new or changed, and turns a new one on. A routine
// without an id gets one from its name.
func (e *Engine) Save(ctx context.Context, r contract.Routine) (contract.Routine, error) {
	if r.ID == "" {
		r.ID = idFrom(r.Name)
	}
	if err := Check(r); err != nil {
		return r, err
	}
	if err := e.CheckBrake(ctx, r); err != nil {
		return r, err
	}
	for _, f := range e.st.fromFiles() {
		if f.Routine.ID == r.ID {
			return r, ErrFromFile
		}
	}
	now := e.cfg.Now()
	isNew := true
	err := e.st.changeSaved(func(rs []contract.Routine) ([]contract.Routine, error) {
		if i := slices.IndexFunc(rs, func(x contract.Routine) bool { return x.ID == r.ID }); i >= 0 {
			isNew = false
			rs[i] = r
			return rs, nil
		}
		return append(rs, r), nil
	})
	if err != nil {
		return r, err
	}
	return r, e.st.update(func(f *stateFile) error {
		s := f.of(r.ID)
		if isNew {
			*s = state{}
			turnOn(s, now)
		}
		s.Next, s.Owner = time.Time{}, rules.From(ctx)
		return nil
	})
}

// Add keeps a routine brought from another computer, under its own id, on or off as given; on, it
// starts from now. A routine with that id that is here already is ErrHere.
func (e *Engine) Add(ctx context.Context, r contract.Routine, on bool) error {
	if err := Check(r); err != nil {
		return err
	}
	if !ValidID(r.ID) {
		return fmt.Errorf("%q is not a routine id", r.ID)
	}
	for _, f := range e.st.fromFiles() {
		if f.Routine.ID == r.ID {
			return ErrHere
		}
	}
	now := e.cfg.Now()
	return e.st.update(func(f *stateFile) error {
		rs, err := e.st.saved()
		if err != nil {
			return err
		}
		if slices.ContainsFunc(rs, func(x contract.Routine) bool { return x.ID == r.ID }) {
			return ErrHere
		}
		if err := e.st.writeSaved(append(rs, r)); err != nil {
			return err
		}
		s := f.of(r.ID)
		*s = state{Owner: rules.From(ctx)}
		turnOn(s, now)
		s.Off = !on
		return nil
	})
}

// Ready is the set of ready-made tasks, with their routines: the one of the task engine.
func (e *Engine) Ready() *ready.Set {
	if e.cfg.Tasks == nil {
		return ready.Bundled()
	}
	return e.cfg.Tasks.Ready()
}

// FromReady turns a ready-made routine on with the inputs: it becomes a routine of its own.
func (e *Engine) FromReady(ctx context.Context, key string, inputs map[string]any) (contract.Routine, error) {
	rr := e.Ready().Routine(key)
	if rr == nil {
		return contract.Routine{}, fmt.Errorf("ready-made routine %q: %w", key, ErrNotFound)
	}
	r := rr.Routine
	r.ID, r.Ready = strings.ReplaceAll(key, "_", "-"), key
	r.Inputs = map[string]any{}
	for _, in := range rr.Inputs {
		v, ok := inputs[in.Key]
		if !ok || v == nil || v == "" {
			v = in.Default
		}
		if v == nil && in.Required {
			return r, fmt.Errorf("%s: fill it in", in.Label)
		}
		if v != nil {
			r.Inputs[in.Key] = v
		}
	}
	if items, _ := e.List(); slices.ContainsFunc(items, func(it Item) bool { return it.ID == r.ID }) {
		if it, _ := e.Get(r.ID); it.Ready == key {
			r.AskFirst = it.AskFirst
		}
	}
	return e.Save(ctx, r)
}

// Delete removes a routine made in the app.
func (e *Engine) Delete(id string) error {
	for _, f := range e.st.fromFiles() {
		if f.Routine.ID == id {
			return ErrFromFile
		}
	}
	found := false
	err := e.st.changeSaved(func(rs []contract.Routine) ([]contract.Routine, error) {
		n := len(rs)
		rs = slices.DeleteFunc(rs, func(r contract.Routine) bool { return r.ID == id })
		found = len(rs) < n
		return rs, nil
	})
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("routine %q: %w", id, ErrNotFound)
	}
	return e.st.update(func(f *stateFile) error {
		delete(f.Routines, id)
		return nil
	})
}

// SetOn turns a routine on or off. One turned on starts from now: it does not make up for
// the times it was off.
func (e *Engine) SetOn(ctx context.Context, id string, on bool) error {
	if _, err := e.Get(id); err != nil {
		return err
	}
	now := e.cfg.Now()
	return e.st.update(func(f *stateFile) error {
		s := f.of(id)
		if on && s.Off {
			turnOn(s, now)
		}
		if on {
			s.Owner = rules.From(ctx)
		}
		s.Off = !on
		if !on && len(s.Open) > 0 {
			// Nothing would take what is open off Waiting for you once it is over.
			s.Told = ""
		}
		return nil
	})
}

func turnOn(s *state, now time.Time) {
	s.Off, s.Since, s.Cursor, s.Next = false, now, now, time.Time{}
	s.Open, s.Checked = nil, time.Time{}
}

// Runs are the kept runs of the routine with the id, or of every routine when id is empty,
// newest first.
func (e *Engine) Runs(id string) []*Run {
	var out []*Run
	for _, r := range e.st.runs(e.cfg.Now()) {
		if id == "" || r.Routine == id {
			r.Waiting, r.After = nil, nil
			out = append(out, r)
		}
	}
	return out
}

// Run is the kept run with the id.
func (e *Engine) Run(id string) (*Run, error) {
	r, err := e.st.run(id)
	if err != nil {
		return nil, err
	}
	r.Waiting, r.After = nil, nil
	return r, nil
}

// StoppedTask is the task that stopped the run with the id, which waits for a person's OK, or "".
func (e *Engine) StoppedTask(id string) string {
	r, err := e.st.run(id)
	if err != nil || r.Waiting == nil || !r.Waiting.Stopped {
		return ""
	}
	return r.Waiting.Task
}

// idFrom makes a routine id from a name.
func idFrom(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	id := strings.Trim(b.String(), "-")
	if len(id) > 40 {
		id = id[:40]
	}
	if id == "" {
		id = "routine"
	}
	var x [3]byte
	_, _ = rand.Read(x[:])
	return id + "-" + hex.EncodeToString(x[:])
}

func newRunID() string {
	var x [8]byte
	_, _ = rand.Read(x[:])
	return hex.EncodeToString(x[:])
}

// Check says what is wrong with a routine, if anything: every part is there once, and every
// expression compiles.
func Check(r contract.Routine) error {
	if r.ID != "" && !ValidID(r.ID) {
		return fmt.Errorf("the id %q is not lower-case letters, digits, - and _", r.ID)
	}
	if strings.TrimSpace(r.Name) == "" || utf8.RuneCountInString(r.Name) > 60 {
		return errors.New("a routine has a name of at most 60 characters")
	}
	w := r.When
	n := 0
	for _, set := range []bool{w.Schedule != nil, w.Change != nil, w.Found != nil} {
		if set {
			n++
		}
	}
	if n != 1 {
		return errors.New("when: give exactly one of schedule, change and found")
	}
	if w.Schedule != nil {
		if err := w.Schedule.Check(); err != nil {
			return fmt.Errorf("when: %w", err)
		}
	}
	if c := w.Change; c != nil {
		for _, k := range c.Changes {
			if !slices.Contains(contract.IndexChanges, k) {
				return fmt.Errorf("when: %q is not a kind of change", k)
			}
		}
		if c.Watch == "" && len(c.Changes) == 0 && len(c.Kinds) == 0 {
			return errors.New("when: name the changes, the kinds of thing or a watch")
		}
	}
	if f := w.Found; f != nil {
		if len(f.Watches) == 0 {
			return errors.New("when: name the watches")
		}
		if _, err := every(f.Every); err != nil {
			return fmt.Errorf("when: %w", err)
		}
	}
	if err := compiles("if", r.If); err != nil {
		return err
	}
	if len(r.Do) == 0 {
		return errors.New("a routine does at least one thing")
	}
	for i, d := range r.Do {
		if err := checkTell(d.Tell); err != nil {
			return fmt.Errorf("do %d: %w", i+1, err)
		}
		n := 0
		for _, set := range []bool{d.Check != nil, d.Tell != nil, d.Task != nil, d.List != nil, d.Review != nil, d.CheckUp != nil, d.Reports != nil, d.Result != nil} {
			if set {
				n++
			}
		}
		where := fmt.Sprintf("do %d", i+1)
		if n != 1 {
			return fmt.Errorf("%s: give exactly one of check, tell, task, list, review, check_up, reports and result", where)
		}
		switch {
		case d.Check != nil && len(d.Check.Watches) == 0:
			return fmt.Errorf("%s: name the watches", where)
		case d.Task != nil:
			id := d.Task.ID
			if !slices.ContainsFunc([]string{tasks.PrefixRecipe, tasks.PrefixTask, tasks.PrefixEvery, tasks.PrefixJob, tasks.PrefixAction, tasks.PrefixOwn}, func(p string) bool { return strings.HasPrefix(id, p) }) {
				return fmt.Errorf("%s: a task is recipe:<key>, every:<connector>:<key>, job:<job>, task:<connection>:<key>, action:<connection>:<key> or own:<id>", where)
			}
			if strings.HasPrefix(id, tasks.PrefixJob) && len(d.Task.Systems) == 0 {
				return fmt.Errorf("%s: name the systems the job runs on", where)
			}
			if strings.HasPrefix(id, tasks.PrefixOwn) && slices.ContainsFunc(d.Task.Systems, isClient) {
				return fmt.Errorf("%s: a task you made runs on the systems it was made with, not on a client's", where)
			}
			for _, k := range sortedKeys(d.Task.Input) {
				if err := compiles(where+": input "+k, d.Task.Input[k]); err != nil {
					return err
				}
			}
			if err := contract.CheckOwnStops(d.Task.StopIf, true); err != nil {
				return fmt.Errorf("%s: %w", where, err)
			}
			if d.Task.TrustAnswers && !strings.HasPrefix(id, tasks.PrefixOwn) {
				return fmt.Errorf("%s: trust_answers is for a task you made that asks a model", where)
			}
		case d.Result != nil:
			if err := checkResult(r.Do[:i], *d.Result); err != nil {
				return fmt.Errorf("%s: %w", where, err)
			}
		case d.Review != nil && d.Review.Filter != "" && !slices.Contains(access.Filters, d.Review.Filter):
			return fmt.Errorf("%s: a review's filter is one of %s", where, strings.Join(access.Filters, ", "))
		case d.Reports != nil && d.Reports.Report != "" && !isReport(d.Reports.Report):
			return fmt.Errorf("%s: reports takes a ready-made report, such as recipe:report", where)
		case d.List != nil && d.List.From != "found" && d.List.From != "index":
			return fmt.Errorf("%s: a list is from found or from index", where)
		case d.List != nil && !ValidID(d.List.Name):
			return fmt.Errorf("%s: a list's name is lower-case letters, digits, - and _", where)
		}
	}
	return nil
}

// isReport says the id can be that of a ready-made report. One that incentru does not ship is only
// known when it runs.
func isReport(id string) bool {
	key, ok := strings.CutPrefix(id, tasks.PrefixRecipe)
	set := ready.Bundled()
	return ok && key != "" && !contract.BuiltIn(key) && (set.Task(key) == nil || set.IsReport(key))
}

func checkResult(before []contract.Do, d contract.DoResult) error {
	switch {
	case !slices.ContainsFunc(before, func(x contract.Do) bool { return x.Task != nil }):
		return errors.New("a result comes after the task it is of")
	case d.Save == "" && !d.Email:
		return errors.New("a result has a name to save it by, or email, or both")
	case d.Save != "" && !ValidID(d.Save):
		return errors.New("the name a result is saved by is lower-case letters, digits, - and _")
	case d.Format != "" && d.Format != "csv" && d.Format != "xlsx":
		return errors.New("a result's format is csv or xlsx")
	case len(d.To) > 0 && !d.Email:
		return errors.New("a result with to has email too")
	}
	return nil
}

func checkTell(t *contract.DoTell) error {
	switch {
	case t == nil:
		return nil
	case t.Level != "" && t.Level != LevelUrgent && t.Level != LevelRest:
		return fmt.Errorf("a tell's level is %s or %s", LevelUrgent, LevelRest)
	case t.Level != "" && len(t.Via) > 0:
		return errors.New("a tell has a level or via, not both")
	case t.Level != "" && !t.Here:
		return errors.New("a tell with a level says here too")
	}
	return nil
}

func compiles(where, expr string) error {
	if expr == "" {
		return nil
	}
	if err := connector.CompileTask(expr); err != nil {
		return fmt.Errorf("%s: %q does not compile: %v", where, expr, err)
	}
	return nil
}

// every reads how often a found routine checks: an hour when empty, at least 15 minutes.
func every(s string) (time.Duration, error) {
	if s == "" {
		return time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("%q is not a time such as 1h or 30m", s)
	}
	if d < 15*time.Minute {
		return 0, errors.New("a check runs at most every 15 minutes")
	}
	return d, nil
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
