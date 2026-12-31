// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package approval keeps the changes an AI tool asked for that wait for a person's approval in
// the Client.
//
// When the owner's approve_changes lock is on, `incentru mcp` does not run a change: it keeps it
// here as a pending change and answers the AI tool with a link to the Client. The person reads the
// change there with the real values filled in and approves or rejects it. Once approved, the same
// call from the same session runs once.
//
// Each change is one file, <state>/approvals/<session>/<id>.json, sealed under the machine's local
// key and bound to its session and id, so a change cannot be read without the key or moved to
// another session or id. The states move one way: pending, then approved or rejected (by the
// Client), then used (by the `incentru mcp` session that asked, once it runs the change). A
// pending change expires Expiry after it was asked for, and an approved one Expiry after it was
// approved.
//
// The Client and every `incentru mcp` session open the changes from their own processes. Every read
// and change of the files holds a lock file under the approvals directory, so they all see one
// state: a change is decided once, used once, and never both decided and expired.
package approval

import (
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/rules"

	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/secrets"
)

// Dir is the directory under the state directory that holds the changes.
const Dir = "approvals"

// OthersExpiry is how long a change waits that somebody else than its asker has to give an OK for.
const OthersExpiry = 24 * time.Hour

// Expiry is how long a change waits for a decision, and how long an approval waits to be used.
const Expiry = 10 * time.Minute

// keepDecided is how long a change stays listed after it was asked for.
const keepDecided = 24 * time.Hour

// MaxInput caps the input a change keeps, in bytes.
const MaxInput = 64 << 10

// The states of a change.
const (
	Pending  = "pending"
	Approved = "approved"
	Rejected = "rejected"
	Used     = "used"
)

// Errors a decision or a use can fail with.
var (
	ErrNotFound    = errors.New("approval: no such change")
	ErrNotYours    = errors.New("approval: the rules don't let this person decide on the change")
	ErrDecided     = errors.New("approval: the change was already decided")
	ErrExpired     = errors.New("approval: the change has expired")
	ErrNotApproved = errors.New("approval: the change is not approved")
)

var validID = regexp.MustCompile(`^[a-z2-7]{8}$`)

// ValidID reports whether id has the shape of a change or session id. Check it before using an id
// from outside in a path.
func ValidID(id string) bool { return validID.MatchString(id) }

var idEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewID returns a random id with the shape ValidID accepts.
func NewID() string {
	b := make([]byte, 5)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return strings.ToLower(idEncoding.EncodeToString(b))
}

// Change is one change an AI tool asked for.
type Change struct {
	ID      string `json:"id"`
	Session string `json:"session"`
	// AITool is the AI tool's name, as it gave it.
	AITool     string `json:"ai_tool,omitempty"`
	Tool       string `json:"tool"`
	Connection string `json:"connection,omitempty"`
	Action     string `json:"action,omitempty"`
	// Title is what a message about the change calls it: the title of its action or its task,
	// which names nobody. It is empty when that is not certain.
	Title string `json:"title,omitempty"`
	// Input is the call's input as the AI tool sent it, with placeholders.
	Input string `json:"input,omitempty"`
	// Own says the change runs an action the user added, which incentru has not checked.
	Own bool `json:"own,omitempty"`
	// Why is the reason the AI tool gave for the change, with placeholders as it sent them.
	Why string `json:"why,omitempty"`
	// Values holds the real values behind the placeholders in Input. It is empty when the owner
	// keeps no values (no_reveal).
	Values    map[string]any `json:"values,omitempty"`
	Requested time.Time      `json:"requested"`
	Expires   time.Time      `json:"expires"`
	Decided   time.Time      `json:"decided,omitzero"`
	State     string         `json:"state"`
	// Read lists, latest last, what the session read from connections that hold outside content
	// (text people outside the AI session can write), when that is why the change waits.
	// ReadMore counts the earlier reads left out of the list.
	Read     []Read `json:"read,omitempty"`
	ReadMore int    `json:"read_more,omitempty"`
	// Preview shows what the change does, in placeholders like Input.
	Preview *Preview `json:"preview,omitempty"`
	// Task is set when the change is a task of several steps: the task's title. Steps then show
	// each change the task makes, like Preview.
	Task  string    `json:"task,omitempty"`
	Steps []Preview `json:"steps,omitempty"`
	// Stopped says a task would change more than its rules allow, and by how much. It names nobody.
	Stopped *i18n.Msg `json:"stopped,omitempty"`
	// Things are the lists the task goes through, one change or more for each thing in them.
	Things []Things `json:"things,omitempty"`
	// Comparisons are the counts and lists that led to the changes. Only the counts are
	// kept when real values are hidden.
	Comparisons []*Shown `json:"comparisons,omitempty"`
	// Reason is what the person wrote when they rejected the change, for the AI tool to read.
	Reason string `json:"reason,omitempty"`
	// Tell says Reason is an answer to the AI tool rather than why the person said no: the change
	// does not run, and the AI tool may ask again for one that follows it.
	Tell bool `json:"tell,omitempty"`
	// DecidedBy and DecidedByKey are set when an app paired with the server decided the change:
	// the app's name and its key's fingerprint. Both are empty when it was decided on the server.
	DecidedBy    string `json:"decided_by,omitempty"`
	DecidedByKey string `json:"decided_by_key,omitempty"`
	// Routine is set when a routine asks: the routine's name. RoutineRun is the routine run's id.
	Routine    string `json:"routine,omitempty"`
	RoutineRun string `json:"routine_run,omitempty"`
	// Asker is the person whose change it is, by the id the rules about who may do what give them.
	Asker string `json:"asker,omitempty"`
	// Needs are the OKs those rules ask for. The change is approved once each is given. With none
	// under rules, it waits for its asker's.
	Needs []Need `json:"needs,omitempty"`
	// Run is the id of the task's run that waits for the decision, when one does.
	Run string `json:"run,omitempty"`
}

// Need is an OK a change waits for.
type Need struct {
	rules.Need
	// OK is the id of the person who gave it, and At is when.
	OK string    `json:"ok,omitempty"`
	At time.Time `json:"at,omitzero"`
}

// NeedsOf are the needs of a change that nobody has given an OK for.
func NeedsOf(needs []rules.Need) []Need {
	var out []Need
	for _, n := range needs {
		out = append(out, Need{Need: n})
	}
	return out
}

// Others reports whether somebody else than the asker has to give an OK for c.
func (c Change) Others() bool {
	return slices.ContainsFunc(c.Needs, func(n Need) bool { return !n.Self })
}

// OKs are the people who gave c their OK.
func (c Change) OKs() []string {
	var out []string
	for _, n := range c.Needs {
		if n.OK != "" && !slices.Contains(out, n.OK) {
			out = append(out, n.OK)
		}
	}
	return out
}

// MayDecide reports whether person may approve or reject c under set.
func (c Change) MayDecide(set *rules.Set, person string) bool {
	if set == nil {
		return true
	}
	return person != "" && person == c.Asker || len(c.may(set, person)) > 0
}

// MayApprove reports whether an OK of person counts for c under set. Who asked may always reject
// their change, also when only others can approve it.
func (c Change) MayApprove(set *rules.Set, person string) bool {
	if set == nil {
		return true
	}
	if len(c.Needs) == 0 {
		c.Needs = []Need{{Need: rules.Need{Self: true}}}
	}
	return c.MayDecide(set, person) && len(c.may(set, person)) > 0
}

// may are the places in Needs of the OKs person may give.
func (c Change) may(set *rules.Set, person string) []int {
	var out []int
	for i, n := range c.Needs {
		if n.OK == "" && set.MayOK(person, c.Asker, n.Need) {
			out = append(out, i)
		}
	}
	return out
}

// Shown is what a task step shows, including any lists under its main table.
type Shown struct {
	Says    []string   `json:"says,omitempty"`
	Label   string     `json:"label"`
	Value   string     `json:"value,omitempty"`
	Columns []string   `json:"columns,omitempty"`
	Rows    [][]string `json:"rows,omitempty"`
	// More is how many rows were read and are not in Rows.
	More int `json:"more,omitempty"`
	// Cut says the system has more than was read: Rows are the first of them, and nobody
	// counted the rest.
	Cut bool `json:"cut,omitempty"`
	// Links are the rows' people and things in the index, one per row: "person/<id>",
	// "thing/<ref>", or "" for a row it has nothing about.
	Links []string `json:"links,omitempty"`
	// Parts are the lists a thing holds, each a table of its own, such as an order's items.
	Parts []*Shown `json:"parts,omitempty"`
}

// Things is a list a task goes through: how many things it has and what will become of them. The
// things themselves are kept with the task's plan, under ID.
type Things struct {
	ID     string         `json:"id"`
	Title  string         `json:"title"`
	Of     int            `json:"of"`
	Counts map[string]int `json:"counts"`
	// Undo says whether the changes can be undone: "yes", "part" or "no".
	Undo string `json:"undo,omitempty"`
	// Digest stands for everything the things change, in their order.
	Digest string `json:"digest"`
}

// Preview is what a change does, in words for the person who decides: what it touches, each
// field's value now and after, and whether it can be undone. Values the target holds are
// placeholders, filled in from the change's Values like its Input.
type Preview struct {
	// Summary is one sentence, such as "Unlock Priya Nair's account in Example Directory".
	Summary string `json:"summary,omitempty"`
	// Does is the summary without the system: "Unlock Priya Nair's account".
	Does string `json:"does,omitempty"`
	// Target names what the change touches, such as a person's name; empty when unknown.
	Target string `json:"target,omitempty"`
	// System is the connection a step of a task works in.
	System string       `json:"system,omitempty"`
	Rows   []PreviewRow `json:"rows,omitempty"`
	// ReadAt is when the values now were read, and ReadFailed says they could not be read.
	ReadAt     time.Time `json:"read_at,omitzero"`
	ReadFailed bool      `json:"read_failed,omitempty"`
	// Undo is "yes", "no" or "" (unknown); UndoHow says how, or why not, in a sentence.
	Undo    string `json:"undo,omitempty"`
	UndoHow string `json:"undo_how,omitempty"`
	// Own says the change is an action the user added, or adds one: incentru did not check it.
	Own bool `json:"own,omitempty"`
	// SummaryMsg, DoesMsg and UndoMsg are Summary, Does and UndoHow in a form other languages can be made from,
	// when there is one. They show the same text, with the same placeholders.
	SummaryMsg *i18n.Msg `json:"summary_msg,omitempty"`
	DoesMsg    *i18n.Msg `json:"does_msg,omitempty"`
	UndoMsg    *i18n.Msg `json:"undo_msg,omitempty"`
	// Warnings are what to know before the change is approved.
	Warnings []i18n.Msg `json:"warnings,omitempty"`
}

// PreviewRow is one field a change sets, with its value now (when read) and after.
type PreviewRow struct {
	Field     string `json:"field"`
	Before    string `json:"before,omitempty"`
	After     string `json:"after,omitempty"`
	HasBefore bool   `json:"has_before,omitempty"`
	// FieldMsg, BeforeMsg and AfterMsg are Field, Before and After in a form other languages can
	// be made from, when there is one.
	FieldMsg  *i18n.Msg `json:"field_msg,omitempty"`
	BeforeMsg *i18n.Msg `json:"before_msg,omitempty"`
	AfterMsg  *i18n.Msg `json:"after_msg,omitempty"`
}

// MaxReason caps the reason a rejection keeps, in characters.
const MaxReason = 500

// Read is one call of a session that read text from a connection holding outside content.
type Read struct {
	Connection string `json:"connection"`
	Tool       string `json:"tool"`
	// Input is the call's input as the AI tool sent it, with placeholders.
	Input string `json:"input,omitempty"`
	// Texts is how many free texts the call read as written, and Summaries how many as a
	// summary a local model wrote.
	Texts     int       `json:"texts,omitempty"`
	Summaries int       `json:"summaries,omitempty"`
	Time      time.Time `json:"time"`
	// N is the call's line in the session the Client shows, 0 when it was not kept.
	N int `json:"n,omitempty"`
}

// Expired reports whether c can no longer be decided (pending) or used (approved) at now.
func (c Change) Expired(now time.Time) bool {
	return (c.State == Pending || c.State == Approved) && !now.Before(c.Expires)
}

// Store keeps the changes of one machine.
type Store struct {
	root string
	env  *secrets.Envelope
	now  func() time.Time
	mu   sync.Mutex
}

// New opens the changes kept under stateDir, sealed with env.
func New(stateDir string, env *secrets.Envelope, now func() time.Time) (*Store, error) {
	if env == nil {
		return nil, errors.New("approval: no key to encrypt with")
	}
	if now == nil {
		now = time.Now
	}
	return &Store{root: filepath.Join(stateDir, Dir), env: env, now: now}, nil
}

// lock holds the changes against this Store and every other process until the returned func runs.
func (s *Store) lock() (func(), error) {
	s.mu.Lock()
	if err := os.MkdirAll(s.root, 0o700); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	unlock, err := fileutil.Lock(filepath.Join(s.root, ".lock"))
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	return func() {
		unlock()
		s.mu.Unlock()
	}, nil
}

func binding(session, id string) string { return "incentru-approval:" + session + "/" + id }

func (s *Store) path(session, id string) string {
	return filepath.Join(s.root, session, id+".json")
}

// Add keeps c as a new pending change of c.Session and returns it with its id and times set.
func (s *Store) Add(c Change) (Change, error) {
	if c.Others() {
		return s.AddFor(c, OthersExpiry)
	}
	return s.AddFor(c, Expiry)
}

// AddFor keeps c as a pending change that waits wait for a decision, such as a change a routine
// asks for while nobody is at the computer.
func (s *Store) AddFor(c Change, wait time.Duration) (Change, error) {
	if !ValidID(c.Session) {
		return Change{}, errors.New("approval: the session id is not valid")
	}
	if len(c.Input) > MaxInput {
		return Change{}, errors.New("approval: the change is too long to keep")
	}
	unlock, err := s.lock()
	if err != nil {
		return Change{}, err
	}
	defer unlock()
	now := s.now().UTC()
	c.Requested, c.Expires, c.Decided, c.State = now, now.Add(wait), time.Time{}, Pending
	for range 10 {
		c.ID = NewID()
		if _, err := os.Stat(s.path(c.Session, c.ID)); errors.Is(err, fs.ErrNotExist) {
			return c, s.write(c)
		}
	}
	return Change{}, errors.New("approval: could not pick an id")
}

// write seals c into its file, replacing the file whole.
func (s *Store) write(c Change) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	defer secrets.Wipe(raw)
	ref, err := s.env.Put(binding(c.Session, c.ID), string(raw))
	if err != nil {
		return err
	}
	dir := filepath.Join(s.root, c.Session)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	_, werr := f.WriteString(ref)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Chmod(f.Name(), 0o600)
	}
	if werr == nil {
		werr = os.Rename(f.Name(), s.path(c.Session, c.ID))
	}
	if werr != nil {
		_ = os.Remove(f.Name())
	}
	return werr
}

// read opens the change id of session.
func (s *Store) read(session, id string) (Change, error) {
	if !ValidID(session) || !ValidID(id) {
		return Change{}, ErrNotFound
	}
	ref, err := os.ReadFile(s.path(session, id))
	if errors.Is(err, fs.ErrNotExist) {
		return Change{}, ErrNotFound
	}
	if err != nil {
		return Change{}, err
	}
	name, value, err := s.env.Get(strings.TrimSpace(string(ref)))
	if err != nil {
		return Change{}, err
	}
	if name != binding(session, id) {
		return Change{}, errors.New("approval: the change was moved from where it was kept")
	}
	var c Change
	if err := json.Unmarshal([]byte(value), &c); err != nil {
		return Change{}, err
	}
	if c.Session != session || c.ID != id {
		return Change{}, errors.New("approval: the change does not match where it was kept")
	}
	return c, nil
}

// Get returns the change id of session.
func (s *Store) Get(session, id string) (Change, error) {
	unlock, err := s.lock()
	if err != nil {
		return Change{}, err
	}
	defer unlock()
	return s.read(session, id)
}

// find returns the change id, in whichever session holds it.
func (s *Store) find(id string) (Change, error) {
	if !ValidID(id) {
		return Change{}, ErrNotFound
	}
	sessions, err := os.ReadDir(s.root)
	if errors.Is(err, fs.ErrNotExist) {
		return Change{}, ErrNotFound
	}
	if err != nil {
		return Change{}, err
	}
	for _, d := range sessions {
		if !d.IsDir() || !ValidID(d.Name()) {
			continue
		}
		if _, err := os.Stat(s.path(d.Name(), id)); err == nil {
			return s.read(d.Name(), id)
		}
	}
	return Change{}, ErrNotFound
}

// Find returns the change id, in whichever session holds it.
func (s *Store) Find(id string) (Change, error) {
	unlock, err := s.lock()
	if err != nil {
		return Change{}, err
	}
	defer unlock()
	return s.find(id)
}

// Decide approves or rejects the pending change id. An approval may then be used for Expiry. A
// rejection keeps reason, trimmed and cut to MaxReason characters, for the AI tool to read.
func (s *Store) Decide(id string, approve bool, reason string) (Change, error) {
	return s.DecideAs(id, approve, reason, Decider{})
}

// Decider is who decides a change: an app paired with the server, by its name and its key's
// fingerprint, or nobody named (the zero Decider) for the server itself.
type Decider struct {
	App, AppKey string
	// Person is who decides, and Rules are the rules in force. Without rules anyone who opens the
	// change decides on it.
	Person string
	Rules  *rules.Set
	// Tell says the reason of a rejection is an answer for the AI tool to follow.
	Tell bool
}

// DecideAs is Decide, recording who decided on the change.
func (s *Store) DecideAs(id string, approve bool, reason string, by Decider) (Change, error) {
	unlock, err := s.lock()
	if err != nil {
		return Change{}, err
	}
	defer unlock()
	c, err := s.find(id)
	if err != nil {
		return Change{}, err
	}
	now := s.now().UTC()
	if c.State != Pending {
		return c, ErrDecided
	}
	if c.Expired(now) {
		return c, ErrExpired
	}
	if !c.MayDecide(by.Rules, by.Person) {
		return c, ErrNotYours
	}
	if approve && by.Rules != nil {
		if len(c.Needs) == 0 {
			c.Needs = []Need{{Need: rules.Need{Self: true}}}
		}
		mine := c.may(by.Rules, by.Person)
		if len(mine) == 0 {
			return c, ErrNotYours
		}
		for _, i := range mine {
			c.Needs[i].OK, c.Needs[i].At = by.Person, now
		}
		if slices.ContainsFunc(c.Needs, func(n Need) bool { return n.OK == "" }) {
			return c, s.write(c) // it waits for the others
		}
	}
	c.Decided, c.State = now, Rejected
	c.DecidedBy, c.DecidedByKey = by.App, by.AppKey
	if !approve {
		c.Reason = cutReason(reason)
		c.Tell = by.Tell && c.Reason != ""
	}
	if approve {
		c.State = Approved
		// Who asked may not be there when somebody else gives the OK, so that one stays good for as long
		// as the change would have waited.
		if until := now.Add(Expiry); !c.Others() || until.After(c.Expires) {
			c.Expires = until
		}
	}
	return c, s.write(c)
}

// Withdraw ends the change id of session that still waits for its decision, as if nobody had
// answered in time.
func (s *Store) Withdraw(session, id string) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	c, err := s.read(session, id)
	if err != nil {
		return err
	}
	if c.State != Pending {
		return ErrDecided
	}
	if now := s.now(); now.Before(c.Expires) {
		c.Expires = now
		return s.write(c)
	}
	return nil
}

// Use marks the approved change id of session as used, once: the caller then runs it.
func (s *Store) Use(session, id string) (Change, error) {
	unlock, err := s.lock()
	if err != nil {
		return Change{}, err
	}
	defer unlock()
	c, err := s.read(session, id)
	if err != nil {
		return Change{}, err
	}
	if c.State != Approved {
		return c, ErrNotApproved
	}
	if c.Expired(s.now()) {
		return c, ErrExpired
	}
	c.State = Used
	return c, s.write(c)
}

// List returns the changes kept, newest first. Changes that cannot be read are left out.
func (s *Store) List() ([]Change, error) {
	unlock, err := s.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	var out []Change
	err = s.each(func(session, id string) {
		if c, err := s.read(session, id); err == nil {
			out = append(out, c)
		}
	})
	sort.SliceStable(out, func(i, j int) bool { return out[i].Requested.After(out[j].Requested) })
	return out, err
}

// each calls f for every change file.
func (s *Store) each(f func(session, id string)) error {
	sessions, err := os.ReadDir(s.root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, d := range sessions {
		if !d.IsDir() || !ValidID(d.Name()) {
			continue
		}
		files, err := os.ReadDir(filepath.Join(s.root, d.Name()))
		if err != nil {
			continue
		}
		for _, file := range files {
			if id, ok := strings.CutSuffix(file.Name(), ".json"); ok && ValidID(id) {
				f(d.Name(), id)
			}
		}
	}
	return nil
}

// Sweep deletes the changes that expired before a decision or before they were used, and returns
// them, each once, so the caller can log them. It also deletes every change asked for more than a
// day ago, and changes that cannot be read.
func (s *Store) Sweep() ([]Change, error) {
	unlock, err := s.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	now := s.now()
	var expired []Change
	err = s.each(func(session, id string) {
		p := s.path(session, id)
		c, err := s.read(session, id)
		switch {
		case err != nil:
			info, serr := os.Stat(p)
			if serr == nil && now.Sub(info.ModTime()) > keepDecided {
				_ = os.Remove(p)
			}
		case c.Expired(now):
			// Whoever removes the file logs it, so a change expires once.
			if os.Remove(p) == nil {
				expired = append(expired, c)
			}
		case now.Sub(c.Requested) > keepDecided:
			_ = os.Remove(p)
		}
	})
	// Empty session directories go too.
	if dirs, derr := os.ReadDir(s.root); derr == nil {
		for _, d := range dirs {
			if d.IsDir() && ValidID(d.Name()) {
				_ = os.Remove(filepath.Join(s.root, d.Name()))
			}
		}
	}
	return expired, err
}

// cutReason trims reason and cuts it to MaxReason characters.
func cutReason(reason string) string {
	r := []rune(strings.TrimSpace(reason))
	if len(r) > MaxReason {
		r = r[:MaxReason]
	}
	return strings.TrimSpace(string(r))
}
