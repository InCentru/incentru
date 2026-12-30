// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package sessions keeps a plain record of each AI session: which AI tool it was, what it said the
// session was for, and its steps in order, in the words of the integrations and in counts. What a
// person said yes to, what then changed and what was taken back is part of it.
//
// A record holds no value of a system: a name or an address is there as its placeholder, and only
// package reveal, which forgets sooner, knows what stands behind one. The conversation with the AI
// tool never reaches incentru, so it is not in a record either. The one text an AI tool writes
// itself is what a session is for (Purpose).
//
// Each session is a file of lines under <state>/ai-sessions/, each line sealed under the machine's
// local key and bound to its session. The `incentru mcp` process of the session, the app and
// `incentru up` all add lines, so the order in the file says nothing: Open puts them together.
package sessions

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/secrets"
)

const (
	// Dir is the directory under the state directory that holds the records.
	Dir = "ai-sessions"
	// Keep is how long a record is kept after its last line, and MaxSize how much all of them may
	// take together: beyond it the oldest go first.
	Keep    = 365 * 24 * time.Hour
	MaxSize = 64 << 20
	// MaxSteps is how many steps a record tells one by one; of the later ones it only counts.
	MaxSteps = 5000
	// MaxAbout and MaxFields are the most placeholders and field names a step names.
	MaxAbout  = 20
	MaxFields = 12
	// MaxPurpose is the most characters of what an AI tool says a session is for.
	MaxPurpose = 200

	suffix    = ".log"
	lockFile  = ".lock"
	countEach = 100 // past MaxSteps, a line is written once for this many steps
)

var validID = regexp.MustCompile(`^[a-z2-7]{8}$`)

// ValidID reports whether id has the shape of a session id. Check it before using an id from
// outside in a path.
func ValidID(id string) bool { return validID.MatchString(id) }

// ErrNoSession is returned for a session there is no record of.
var ErrNoSession = errors.New("no such AI session")

// What a step was.
const (
	// Prep is the AI tool finding its way: which systems there are, what an action takes.
	Prep = "prep"
	// Searched looked for people and things, and Read read from a system.
	Searched = "searched"
	Read     = "read"
	// Tried checked a change without making it.
	Tried = "tried"
	// Asked is a change that waits for somebody's yes; Changed is one that ran.
	Asked   = "asked"
	Changed = "changed"
	// Refused did not run because incentru said no (Step.Why), and Failed because the system did.
	Refused = "refused"
	Failed  = "failed"
	// AskedToSee asked the person to show the AI tool a hidden field, and Shown gave the person a
	// text to read.
	AskedToSee = "asked_to_see"
	Shown      = "shown"
	// Task ran a task of several steps (Step.Run).
	Task = "task"
)

// Why a step was refused.
const (
	WhyRules        = "rules"        // the rules about who may do what
	WhyLock         = "lock"         // a lock the owner set
	WhyFlow         = "flow"         // a value would have gone to a system it may not go to
	WhyPlaceholder  = "placeholder"  // a placeholder nobody knows, or that cannot be used there
	WhyOrganisation = "organisation" // the organisation's rule for changes, or it could not be asked
	WhyApproval     = "approval"     // somebody said no, or the yes was used or too old
	WhyInput        = "input"        // what was asked for cannot run as it was asked
)

// States of a Decision.
const (
	Approved = "approved"
	Rejected = "rejected"
	Expired  = "expired"
)

// Who decided (By.Kind).
const (
	ByYou          = "you"          // the person at this computer
	ByApp          = "app"          // an app paired with this server
	ByPerson       = "person"       // somebody else the rules name
	ByOrganisation = "organisation" // an approver in InCentru Cloud
)

// By is who decided or acted.
type By struct {
	Kind string `json:"kind"`
	ID   string `json:"id,omitempty"`
	Name string `json:"name,omitempty"`
}

// Start opens a record.
type Start struct {
	Tool string `json:"tool,omitempty"`
	// Person is the id the rules about who may do what give the person of the session.
	Person string `json:"person,omitempty"`
	// Told is the notice the AI tool got when the session began, where the person's organisation
	// collects records of their sessions; nil when it got none.
	Told *Told `json:"told,omitempty"`
}

// Told is the notice that an organisation collects the record of a session. Only a session whose
// record holds it is ever sent.
type Told struct {
	// Person is who it is about, and Terms the digest of the terms it told (package oversight).
	Person string    `json:"person"`
	Terms  string    `json:"terms"`
	At     time.Time `json:"at"`
}

// Look is somebody of the organisation opening the names of a session.
type Look struct {
	User string    `json:"user"`
	Name string    `json:"name,omitempty"`
	Why  string    `json:"why"`
	At   time.Time `json:"at"`
	// Values is how many values they got: 0 when the machine no longer kept any.
	Values int `json:"values"`
}

// Purpose is what the AI tool said the session is for. Own is the words as it wrote them, kept
// only for the person at this computer; Clean is the same without what is known to be somebody's
// detail. A later line with the same N replaces Clean.
type Purpose struct {
	N     int       `json:"n"`
	Own   string    `json:"own,omitempty"`
	Clean string    `json:"clean"`
	At    time.Time `json:"at,omitzero"`
}

// Step is one thing the AI tool did. It holds names of systems, actions and fields, counts, and
// placeholders, never a value.
type Step struct {
	N    int       `json:"n"`
	At   time.Time `json:"at"`
	What string    `json:"what"`
	// System is the connection's name and Integration its connector. Action is the action's key and
	// Title its title; for a task Title is the task's.
	System      string `json:"system,omitempty"`
	Integration string `json:"integration,omitempty"`
	Action      string `json:"action,omitempty"`
	Title       string `json:"title,omitempty"`
	// Does is the kind of a change (contract.ChangeKinds).
	Does string `json:"does,omitempty"`
	// Found is how many things a read found, or how many of Of changes worked. Of is set on a call
	// that made several changes.
	Found *int `json:"found,omitempty"`
	Of    int  `json:"of,omitempty"`
	// Hidden is how many values the answer hid from the AI tool, and Texts how many of them were
	// whole texts.
	Hidden int `json:"hidden,omitempty"`
	Texts  int `json:"texts,omitempty"`
	// Why says why a step was refused.
	Why string `json:"why,omitempty"`
	// Fields are the inputs the AI tool gave, by name, and About the placeholders in them.
	Fields []string `json:"fields,omitempty"`
	About  []string `json:"about,omitempty"`
	// From holds, for each placeholder of About, the ids of the connections its value came from.
	From map[string][]string `json:"from,omitempty"`
	// Approval is the id of the change a person decides on, and Until how long it waits.
	Approval string    `json:"approval,omitempty"`
	Until    time.Time `json:"until,omitzero"`
	// Task and Run are the ids of the task and of its run.
	Task string `json:"task,omitempty"`
	Run  string `json:"run,omitempty"`
	// Line is the call's number in the reveal session, 0 when that keeps none.
	Line int `json:"line,omitempty"`

	// The fields below are filled in by Open. Times is how many equal steps in a row this one
	// stands for, when more than one, and Last when the last of them was.
	Times int       `json:"times,omitempty"`
	Last  time.Time `json:"last,omitzero"`
	// Decision is what became of Approval, and Ended how the run Run went.
	Decision *Decision `json:"decision,omitempty"`
	Ended    *RunEnd   `json:"ended,omitempty"`
}

// Decision is somebody's yes or no to a change.
type Decision struct {
	Approval string    `json:"approval"`
	State    string    `json:"state"`
	At       time.Time `json:"at"`
	By       By        `json:"by"`
}

// RunEnd is how a task's run ended, or that it was taken back.
type RunEnd struct {
	Run   string    `json:"run"`
	State string    `json:"state"`
	At    time.Time `json:"at"`
	// Changes is how many changes the run made in how many Systems, and Undone how many of them were
	// taken back since, by By.
	Changes int `json:"changes,omitempty"`
	Systems int `json:"systems,omitempty"`
	Undone  int `json:"undone,omitempty"`
	By      *By `json:"by,omitempty"`
}

// Line is one line of a record: exactly one of its parts is set.
type Line struct {
	At       time.Time `json:"at"`
	Start    *Start    `json:"start,omitempty"`
	Purpose  *Purpose  `json:"purpose,omitempty"`
	Step     *Step     `json:"step,omitempty"`
	More     int       `json:"more,omitempty"` // how many steps came after MaxSteps
	Decision *Decision `json:"decision,omitempty"`
	Run      *RunEnd   `json:"run,omitempty"`
	Look     *Look     `json:"look,omitempty"`
	End      bool      `json:"end,omitempty"`
}

// Session is a record, put together.
type Session struct {
	ID     string `json:"id"`
	Tool   string `json:"tool"`
	Person string `json:"person,omitempty"`
	Told   *Told  `json:"told,omitempty"`
	// Began is when the session made its first call. Last is when anything was added, and Ended when
	// the AI tool closed it, if it did.
	Began    time.Time `json:"began"`
	Last     time.Time `json:"last"`
	Ended    time.Time `json:"ended,omitzero"`
	Purposes []Purpose `json:"purposes,omitempty"`
	Steps    []Step    `json:"steps,omitempty"`
	// More is how many steps came after those in Steps.
	More int `json:"more,omitempty"`
	// Looks are the times somebody of the organisation opened the names, oldest first. They are not
	// part of the session, so Last doesn't count them.
	Looks []Look `json:"looks,omitempty"`
}

// Systems are the systems of the session's steps, in the order it first used them.
func (s *Session) Systems() []string {
	var out []string
	for _, st := range s.Steps {
		if st.System != "" && !slices.Contains(out, st.System) {
			out = append(out, st.System)
		}
	}
	return out
}

func binding(id string) string { return "incentru-session-record:" + id }

func file(stateDir, id string) string { return filepath.Join(stateDir, Dir, id+suffix) }

// lock keeps the other processes that add lines, or delete records, out.
func lock(stateDir string) (func(), error) {
	dir := filepath.Join(stateDir, Dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return fileutil.Lock(filepath.Join(dir, lockFile))
}

func seal(env *secrets.Envelope, id string, l Line) (string, error) {
	raw, err := json.Marshal(l)
	if err != nil {
		return "", err
	}
	return env.Put(binding(id), string(raw))
}

// add appends lines to the record id. With fresh the record is started when there is none, by
// the lines fresh returns; without, there must be one.
func add(stateDir string, env *secrets.Envelope, id string, fresh func() []Line, lines ...Line) error {
	if env == nil {
		return errors.New("sessions: no key to encrypt with")
	}
	if !ValidID(id) {
		return ErrNoSession
	}
	unlock, err := lock(stateDir)
	if err != nil {
		return err
	}
	defer unlock()
	path := file(stateDir, id)
	flags := os.O_RDWR | os.O_APPEND
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		if fresh == nil {
			return ErrNoSession
		}
		flags |= os.O_CREATE
		lines = append(fresh(), lines...)
	} else if err != nil {
		return err
	}
	var b strings.Builder
	for _, l := range lines {
		ref, err := seal(env, id, l)
		if err != nil {
			return err
		}
		b.WriteString(ref + "\n")
	}
	f, err := os.OpenFile(path, flags, 0o600)
	if err != nil {
		return err
	}
	text := b.String()
	// A process that was stopped in the middle of a line leaves it without its end.
	if end, err := f.Seek(0, io.SeekEnd); err == nil && end > 0 {
		last := make([]byte, 1)
		if _, err := f.ReadAt(last, end-1); err == nil && last[0] != '\n' {
			text = "\n" + text
		}
	}
	_, err = f.WriteString(text)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// Append adds a line to the record of session id, for what happens outside the session's own
// process. It returns ErrNoSession when there is no record, so nothing is added to a deleted one.
func Append(stateDir string, env *secrets.Envelope, id string, l Line) error {
	if l.At.IsZero() {
		l.At = time.Now()
	}
	l.At = l.At.UTC()
	return add(stateDir, env, id, nil, l)
}

// Writer adds the lines of the session's own process.
type Writer struct {
	dir string
	env *secrets.Envelope
	id  string
	now func() time.Time

	mu       sync.Mutex
	start    Start
	n        int
	more     int
	counted  int
	purposes []Purpose
	wrote    bool
}

// New returns the writer of the record of session id under stateDir. Its file is made at the first
// step, so a session that never does anything leaves no record.
func New(stateDir string, env *secrets.Envelope, id string, now func() time.Time) (*Writer, error) {
	if env == nil {
		return nil, errors.New("sessions: no key to encrypt with")
	}
	if !ValidID(id) {
		return nil, ErrNoSession
	}
	if now == nil {
		now = time.Now
	}
	return &Writer{dir: stateDir, env: env, id: id, now: now}, nil
}

// ID is the session's id.
func (w *Writer) ID() string { return w.id }

// Begin says who the session is of. It counts for the record's first line.
func (w *Writer) Begin(s Start) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.start = s
}

func (w *Writer) put(l Line) error {
	l.At = w.now().UTC()
	err := add(w.dir, w.env, w.id, func() []Line {
		s := w.start
		return []Line{{At: l.At, Start: &s}}
	}, l)
	if err == nil {
		w.wrote = true
	}
	return err
}

// Step adds a step and returns its number.
func (w *Writer) Step(s Step) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.n++
	if w.n > MaxSteps {
		w.more++
		if w.more == 1 || w.more-w.counted >= countEach {
			w.counted = w.more
			return w.n, w.put(Line{More: w.more})
		}
		return w.n, nil
	}
	s.N, s.At = w.n, w.now().UTC()
	s.About, s.Fields = s.About[:min(len(s.About), MaxAbout)], s.Fields[:min(len(s.Fields), MaxFields)]
	s.Until = s.Until.UTC()
	return w.n, w.put(Line{Step: &s})
}

// Decide adds a decision the session's own process learned of.
func (w *Writer) Decide(d Decision) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	d.At = w.now().UTC()
	return w.put(Line{Decision: &d})
}

// Purpose adds what the AI tool says it is doing now. own is left empty where the words as written
// may not be kept. The same words again add nothing.
func (w *Writer) Purpose(own, clean string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if n := len(w.purposes); clean == "" || n > 0 && w.purposes[n-1].Clean == clean && w.purposes[n-1].Own == own {
		return nil
	}
	p := Purpose{N: len(w.purposes) + 1, Own: own, Clean: clean, At: w.now().UTC()}
	if err := w.put(Line{Purpose: &p}); err != nil {
		return err
	}
	w.purposes = append(w.purposes, p)
	return nil
}

// Clean goes through what the AI tool said the session is for again, with clean, and keeps what
// changed: the session has learned since what in it is somebody's detail.
func (w *Writer) Clean(clean func(string) string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	for i := range w.purposes {
		p := &w.purposes[i]
		if now := clean(p.Clean); now != p.Clean {
			next := Purpose{N: p.N, Clean: now}
			if err := w.put(Line{Purpose: &next}); err != nil {
				return err
			}
			p.Clean = now
		}
	}
	return nil
}

// End closes the record of a session whose AI tool went away.
func (w *Writer) End() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.wrote {
		return nil
	}
	if w.more > w.counted {
		w.counted = w.more
		if err := w.put(Line{More: w.more}); err != nil {
			return err
		}
	}
	// Not after the record was deleted: closing it would start it again.
	return Append(w.dir, w.env, w.id, Line{At: w.now(), End: true})
}

// Open returns the record of session id.
func Open(stateDir, id string, env *secrets.Envelope) (Session, error) {
	if !ValidID(id) || env == nil {
		return Session{}, ErrNoSession
	}
	f, err := os.Open(file(stateDir, id))
	if errors.Is(err, fs.ErrNotExist) {
		return Session{}, ErrNoSession
	}
	if err != nil {
		return Session{}, err
	}
	defer f.Close()
	var lines []Line
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		ref := strings.TrimSpace(sc.Text())
		if ref == "" {
			continue
		}
		name, value, err := env.Get(ref)
		if err != nil || name != binding(id) {
			continue
		}
		var l Line
		if json.Unmarshal([]byte(value), &l) == nil {
			lines = append(lines, l)
		}
	}
	if err := sc.Err(); err != nil {
		return Session{}, err
	}
	return assemble(id, lines)
}

func assemble(id string, lines []Line) (Session, error) {
	s := Session{ID: id}
	purposes := map[int]*Purpose{}
	decided := map[string]*Decision{}
	ended := map[string]*RunEnd{}
	for _, l := range lines {
		if l.Look != nil {
			s.Looks = append(s.Looks, *l.Look)
			continue
		}
		if l.At.After(s.Last) {
			s.Last = l.At
		}
		switch {
		case l.Start != nil:
			if s.Began.IsZero() {
				s.Tool, s.Person, s.Told, s.Began = l.Start.Tool, l.Start.Person, l.Start.Told, l.At
			}
		case l.Purpose != nil:
			p, ok := purposes[l.Purpose.N]
			if !ok {
				p = &Purpose{N: l.Purpose.N}
				purposes[p.N] = p
			}
			p.Clean = l.Purpose.Clean
			if !l.Purpose.At.IsZero() {
				p.Own, p.At = l.Purpose.Own, l.Purpose.At
			}
		case l.Step != nil:
			s.Steps = append(s.Steps, *l.Step)
		case l.More > 0:
			s.More = max(s.More, l.More)
		case l.Decision != nil:
			d := l.Decision
			if have := decided[d.Approval]; have == nil || !d.At.Before(have.At) {
				decided[d.Approval] = d
			}
		case l.Run != nil:
			r := *l.Run
			if have := ended[r.Run]; have != nil {
				if r.At.Before(have.At) {
					r, *have = *have, r
				}
				if r.Changes == 0 { // what was taken back was made before
					r.Changes, r.Systems = have.Changes, have.Systems
				}
			}
			ended[r.Run] = &r
		case l.End:
			s.Ended = l.At
		}
	}
	if s.Began.IsZero() {
		return Session{}, ErrNoSession
	}
	for _, p := range purposes {
		s.Purposes = append(s.Purposes, *p)
	}
	slices.SortFunc(s.Purposes, func(a, b Purpose) int { return a.N - b.N })
	slices.SortStableFunc(s.Steps, func(a, b Step) int { return a.N - b.N })
	s.Steps = fold(s.Steps, s.Purposes)
	for i := range s.Steps {
		st := &s.Steps[i]
		if st.Approval != "" {
			st.Decision = decided[st.Approval]
		}
		if st.Run != "" {
			st.Ended = ended[st.Run]
		}
	}
	if s.Ended.Before(s.Last) {
		// A change can still be decided or taken back once the AI tool is gone, but no step follows.
		if n := len(s.Steps); n > 0 && s.Ended.Before(s.Steps[n-1].At) {
			s.Ended = time.Time{}
		}
	}
	return s, nil
}

// fold makes one step of equal steps in a row, and of a change that was asked for again while it
// waited. A new purpose between two steps keeps them apart.
func fold(steps []Step, purposes []Purpose) []Step {
	parted := func(a, b time.Time) bool {
		return slices.ContainsFunc(purposes, func(p Purpose) bool { return p.At.After(a) && !p.At.After(b) })
	}
	var out []Step
	asked := map[string]int{}
	for _, st := range steps {
		if st.What == Asked && st.Approval != "" {
			if i, ok := asked[st.Approval]; ok {
				out[i].Last = st.At
				continue
			}
			asked[st.Approval] = len(out)
		}
		if n := len(out); n > 0 && out[n-1].same(st) && !parted(out[n-1].until(), st.At) {
			out[n-1].take(st)
			continue
		}
		out = append(out, st)
	}
	return out
}

func (s Step) until() time.Time {
	if s.Last.IsZero() {
		return s.At
	}
	return s.Last
}

func (s Step) same(o Step) bool {
	return s.What == o.What && s.System == o.System && s.Integration == o.Integration && s.Action == o.Action &&
		s.Title == o.Title && s.Does == o.Does && s.Why == o.Why && s.Task == o.Task && (s.Found == nil) == (o.Found == nil) &&
		s.Approval == "" && o.Approval == "" && s.Run == "" && o.Run == "" && s.Of == 0 && o.Of == 0
}

func (s *Step) take(o Step) {
	s.Times = max(s.Times, 1) + 1
	s.Last = o.At
	s.Hidden += o.Hidden
	s.Texts += o.Texts
	if s.Found != nil {
		sum := *s.Found + *o.Found
		s.Found = &sum
	}
	s.About = union(s.About, o.About, MaxAbout)
	from := maps.Clone(s.From)
	for tok, names := range o.From {
		if from == nil {
			from = map[string][]string{}
		}
		from[tok] = union(from[tok], names, len(from[tok])+len(names))
	}
	s.From = from
	s.Fields = union(s.Fields, o.Fields, MaxFields)
}

func union(a, b []string, most int) []string {
	out := slices.Clone(a)
	for _, x := range b {
		if len(out) >= most {
			break
		}
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

// stored is a record's file.
type stored struct {
	id   string
	size int64
	mod  time.Time
}

func files(stateDir string) ([]stored, error) {
	entries, err := os.ReadDir(filepath.Join(stateDir, Dir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []stored
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), suffix)
		if !ok || e.IsDir() || !ValidID(id) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue // deleted meanwhile
		}
		out = append(out, stored{id, info.Size(), info.ModTime()})
	}
	slices.SortFunc(out, func(a, b stored) int { return b.mod.Compare(a.mod) })
	return out, nil
}

// Count is how many records there are.
func Count(stateDir string) int {
	all, _ := files(stateDir)
	return len(all)
}

// Has reports whether there is a record of session id.
func Has(stateDir, id string) bool {
	if !ValidID(id) {
		return false
	}
	_, err := os.Stat(file(stateDir, id))
	return err == nil
}

// List returns the records that something was added to since since, the most recently active first,
// at most most of them.
func List(stateDir string, env *secrets.Envelope, since time.Time, most int) ([]Session, error) {
	return (&Cache{}).List(stateDir, env, since, most)
}

// Cache keeps the records List opened, and opens one again only when it has grown. It is for one
// state directory and key.
type Cache struct {
	mu   sync.Mutex
	kept map[string]cached
}

type cached struct {
	stored
	s Session
}

// List is like the function List. The steps of the sessions it returns are shared: they are only read.
func (c *Cache) List(stateDir string, env *secrets.Envelope, since time.Time, most int) ([]Session, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	all, err := files(stateDir)
	if err != nil || env == nil {
		return nil, err
	}
	var out []Session
	kept := map[string]cached{}
	for _, f := range all {
		if len(out) >= most || f.mod.Before(since) {
			break
		}
		k, ok := c.kept[f.id]
		if !ok || k.size != f.size || !k.mod.Equal(f.mod) {
			s, err := Open(stateDir, f.id, env)
			if err != nil {
				continue
			}
			k = cached{stored: f, s: s}
		}
		kept[f.id] = k
		out = append(out, k.s)
	}
	c.kept = kept
	slices.SortStableFunc(out, func(a, b Session) int { return b.Last.Compare(a.Last) })
	return out, nil
}

// Delete deletes the record of session id, or every record when id is "".
func Delete(stateDir, id string) error {
	if id != "" && !ValidID(id) {
		return ErrNoSession
	}
	if _, err := os.Stat(filepath.Join(stateDir, Dir)); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	unlock, err := lock(stateDir)
	if err != nil {
		return err
	}
	defer unlock()
	all := []stored{{id: id}}
	if id == "" {
		if all, err = files(stateDir); err != nil {
			return err
		}
	}
	for _, f := range all {
		if err := os.Remove(file(stateDir, f.id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// ForgetWords takes the AI tool's own words out of the record of session id and keeps the rest.
func ForgetWords(stateDir string, env *secrets.Envelope, id string) error {
	if !ValidID(id) || env == nil {
		return ErrNoSession
	}
	unlock, err := lock(stateDir)
	if err != nil {
		return err
	}
	defer unlock()
	data, err := os.ReadFile(file(stateDir, id))
	if errors.Is(err, fs.ErrNotExist) {
		return ErrNoSession
	}
	if err != nil {
		return err
	}
	var b strings.Builder
	for ref := range strings.Lines(string(data)) {
		ref = strings.TrimSpace(ref)
		name, value, err := env.Get(ref)
		var l Line
		if err != nil || name != binding(id) || json.Unmarshal([]byte(value), &l) != nil {
			continue
		}
		if l.Purpose != nil && l.Purpose.Own != "" {
			l.Purpose.Own = ""
			if ref, err = seal(env, id, l); err != nil {
				return err
			}
		}
		b.WriteString(ref + "\n")
	}
	return fileutil.WriteAtomic(filepath.Join(stateDir, Dir), id+suffix, []byte(b.String()), 0o600)
}

// Sweep deletes the records nothing was added to for Keep, and the oldest while all of them take
// more than MaxSize.
func Sweep(stateDir string, now func() time.Time) error { return sweep(stateDir, now, MaxSize) }

func sweep(stateDir string, now func() time.Time, most int64) error {
	if now == nil {
		now = time.Now
	}
	if _, err := os.Stat(filepath.Join(stateDir, Dir)); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	unlock, err := lock(stateDir)
	if err != nil {
		return err
	}
	defer unlock()
	all, err := files(stateDir)
	if err != nil {
		return err
	}
	oldest, sum := now().Add(-Keep), int64(0)
	for _, f := range all { // the latest first
		sum += f.size
		if f.mod.Before(oldest) || sum > most {
			if err := os.Remove(file(stateDir, f.id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}
