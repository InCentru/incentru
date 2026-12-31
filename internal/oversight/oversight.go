// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package oversight knows whether an organisation collects records of a person's AI sessions, since
// when, and who may look at them. Only a document an administrator signed can turn that on, and
// what can't be read collects nothing.
package oversight

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/identity"
	"github.com/InCentru/incentru/internal/roster"
	"github.com/InCentru/incentru/internal/sessions"
)

const (
	// FileName is the document in force, in the state directory.
	FileName = "oversight.json"
	// ShownFile says when the app showed a person the terms that cover them.
	ShownFile = "oversight-shown.json"
)

// ErrOlder means a document is older than the one in force, or another one with its number.
var ErrOlder = errors.New("the oversight document is older than the one in force")

// Signed is a document that verified when it arrived.
type Signed struct {
	Statement []byte `json:"statement"`
	Signature []byte `json:"signature"`
	// Key is the signing key of the administrator who signed it. The document stays in force when
	// that administrator leaves later.
	Key []byte `json:"key"`
}

// Digest identifies a document: the hex SHA-256 of its bytes.
func (s Signed) Digest() string {
	sum := sha256.Sum256(s.Statement)
	return hex.EncodeToString(sum[:])
}

// arrival is when the terms with a digest came to cover a person, by this machine's clock.
type arrival struct {
	Terms string    `json:"terms"`
	At    time.Time `json:"at"`
}

type fileJSON struct {
	Version int `json:"version"`
	Signed
	// Since holds, for each covered person, when the terms in force for them arrived.
	Since map[string]arrival `json:"since,omitempty"`
}

// Terms are what a document means for one person it covers.
type Terms struct {
	Person string
	// Org is the organisation's id and OrgName its name.
	Org, OrgName  string
	Number        int64
	Reason        string
	KeepDays      int
	LongerBecause string
	// Look names who may look at the records.
	Look []string
	// Since is when these terms arrived on this machine.
	Since time.Time
	// Digest identifies the terms: it changes when who may look, how long, why or the person's
	// covered groups do. A document that changes something else leaves it as it is.
	Digest string
}

// Set is a document in force.
type Set struct {
	doc   *contract.OversightDocument
	node  string
	since map[string]arrival
}

// Person is the id of the person whose own computer this machine is, or "".
func (s *Set) Person() string {
	if s == nil || s.node == "" {
		return ""
	}
	for i := range s.doc.People {
		if slices.Contains(s.doc.People[i].Nodes, s.node) {
			return s.doc.People[i].ID
		}
	}
	return ""
}

// Terms are the terms in force for person. ok is false when their sessions are not collected.
func (s *Set) Terms(person string) (t Terms, ok bool) {
	if s == nil || person == "" {
		return Terms{}, false
	}
	t, ok = terms(s.doc, person)
	a := s.since[person]
	if !ok || a.Terms != t.Digest || a.At.IsZero() {
		return Terms{}, false
	}
	t.Since = a.At
	return t, true
}

// MayLook reports whether user may look at the records of person's sessions: the person always may,
// and otherwise those the document names.
func (s *Set) MayLook(user, person string) bool {
	if user == "" || person == "" {
		return false
	}
	return user == person || s != nil && slices.Contains(lookers(s.doc), user)
}

// Earliest is when the first of the terms in force arrived, and how many days records are kept. on is
// false when nothing is collected.
func (s *Set) Earliest() (since time.Time, keepDays int, on bool) {
	if s == nil || !s.doc.On {
		return time.Time{}, 0, false
	}
	for person := range s.since {
		if t, ok := s.Terms(person); ok && (!on || t.Since.Before(since)) {
			since, keepDays, on = t.Since, t.KeepDays, true
		}
	}
	return since, keepDays, on
}

// Name is the name of a person in the document, or "".
func (s *Set) Name(person string) string {
	if s != nil {
		for i := range s.doc.People {
			if s.doc.People[i].ID == person {
				return s.doc.People[i].Name
			}
		}
	}
	return ""
}

// lookers are the ids of the people who may look at the records, sorted.
func lookers(d *contract.OversightDocument) []string {
	var out []string
	for _, w := range d.Look {
		if w.Person != "" {
			out = append(out, w.Person)
			continue
		}
		for i := range d.People {
			if slices.Contains(d.People[i].Groups, w.Group) {
				out = append(out, d.People[i].ID)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// terms are what d means for person, without when they arrived.
func terms(d *contract.OversightDocument, person string) (Terms, bool) {
	if !d.On {
		return Terms{}, false
	}
	i := slices.IndexFunc(d.People, func(p contract.RulePerson) bool { return p.ID == person })
	if i < 0 {
		return Terms{}, false
	}
	var covered []string
	for _, g := range d.Covers {
		if slices.Contains(d.People[i].Groups, g) {
			covered = append(covered, g)
		}
	}
	if len(covered) == 0 {
		return Terms{}, false
	}
	slices.Sort(covered)
	t := Terms{Person: person, Org: d.Org, OrgName: d.OrgName, Number: d.Number, Reason: d.Reason, KeepDays: d.KeepDays, LongerBecause: d.LongerBecause}
	for _, w := range d.Look {
		t.Look = append(t.Look, name(d, w))
	}
	raw, err := json.Marshal([]any{d.Org, d.OrgName, d.Reason, d.KeepDays, d.LongerBecause, covered, t.Look, lookers(d)})
	if err != nil {
		return Terms{}, false
	}
	sum := sha256.Sum256(raw)
	t.Digest = hex.EncodeToString(sum[:])
	return t, true
}

func name(d *contract.OversightDocument, w contract.RuleWho) string {
	for i := range d.People {
		if w.Person != "" && d.People[i].ID == w.Person {
			return d.People[i].Name
		}
	}
	for _, g := range d.Groups {
		if w.Group != "" && g.ID == w.Group {
			return g.Name
		}
	}
	return ""
}

// Load reads the document in force and checks its signature again. Without one it returns a nil
// document; a file it can't read or that doesn't verify is an error, never no document.
func Load(stateDir string) (*contract.OversightDocument, Signed, error) {
	doc, f, err := loadFile(stateDir)
	return doc, f.Signed, err
}

func loadFile(stateDir string) (*contract.OversightDocument, fileJSON, error) {
	data, err := os.ReadFile(filepath.Join(stateDir, FileName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fileJSON{}, nil
	}
	if err != nil {
		return nil, fileJSON{}, err
	}
	var f fileJSON
	if err := json.Unmarshal(data, &f); err != nil || f.Version != 1 {
		return nil, fileJSON{}, fmt.Errorf("%s is damaged", FileName)
	}
	doc, err := roster.OversightSignedBy(f.Key, f.Statement, f.Signature)
	if err != nil {
		return nil, fileJSON{}, fmt.Errorf("%s is damaged: %w", FileName, err)
	}
	return doc, f, nil
}

// Take puts a document that verified in force at now, unless the one in force is newer (ErrOlder).
// The same document again changes nothing. A damaged file, or one of another organisation, is
// replaced. Terms that stay as they are for a person keep the time they arrived.
func Take(stateDir string, doc *contract.OversightDocument, s Signed, now time.Time) (changed bool, err error) {
	held, f, err := loadFile(stateDir)
	if err == nil && held != nil && held.Org == doc.Org {
		switch {
		case doc.Number == held.Number && bytes.Equal(s.Statement, f.Statement):
			return false, nil
		case doc.Number == held.Number:
			return false, fmt.Errorf("%w: another document has number %d", ErrOlder, held.Number)
		case doc.Number < held.Number:
			return false, fmt.Errorf("%w: number %d, and number %d is in force", ErrOlder, doc.Number, held.Number)
		}
	} else {
		f = fileJSON{}
	}
	since := map[string]arrival{}
	for _, p := range doc.People {
		t, ok := terms(doc, p.ID)
		if !ok {
			continue
		}
		a := f.Since[p.ID]
		if a.Terms != t.Digest || a.At.IsZero() {
			a = arrival{Terms: t.Digest, At: now.UTC()}
		}
		since[p.ID] = a
	}
	data, err := json.Marshal(fileJSON{Version: 1, Signed: s, Since: since})
	if err != nil {
		return false, err
	}
	return true, fileutil.WriteAtomic(stateDir, FileName, append(data, '\n'), 0o600)
}

var shownMu sync.Mutex

func shown(stateDir string) map[string]arrival {
	data, _ := os.ReadFile(filepath.Join(stateDir, ShownFile))
	all := map[string]arrival{}
	if json.Unmarshal(data, &all) == nil && all != nil {
		return all
	}
	// Read a single arrival kept by an older installation.
	var a arrival
	all = map[string]arrival{}
	if json.Unmarshal(data, &a) == nil {
		person, _, _ := strings.Cut(a.Terms, ":")
		all[person] = a
	}
	return all
}

// MarkShown keeps the first time each person saw their current terms.
func MarkShown(stateDir string, t Terms, now time.Time) error {
	shownMu.Lock()
	defer shownMu.Unlock()
	all := shown(stateDir)
	key := t.Person + ":" + t.Digest
	if all[t.Person].Terms == key {
		return nil
	}
	all[t.Person] = arrival{Terms: key, At: now.UTC()}
	data, err := json.Marshal(all)
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(stateDir, ShownFile, data, 0600)
}

// Shown is when the app first showed t, or the zero time.
func Shown(stateDir string, t Terms) time.Time {
	a := shown(stateDir)[t.Person]
	if a.Terms != t.Person+":"+t.Digest {
		return time.Time{}
	}
	return a.At
}

// Source gives the document in force in a state directory, also when another process of incentru
// changes it.
type Source struct {
	dir string

	mu   sync.Mutex
	info fs.FileInfo // of the file set was read from; nil without one
	set  *Set
}

// NewSource returns the document in stateDir.
func NewSource(stateDir string) *Source { return &Source{dir: stateDir} }

// Current returns the document in force, or nil when there is none, when it can't be read, or when
// this machine is in another organisation: then nothing is collected. Ask it each time instead of
// keeping the Set.
func (s *Source) Current() *Set {
	if s == nil || s.dir == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	info, err := os.Stat(filepath.Join(s.dir, FileName))
	if err != nil {
		s.info, s.set = nil, nil
		return nil
	}
	if s.info != nil && os.SameFile(info, s.info) && info.ModTime().Equal(s.info.ModTime()) && info.Size() == s.info.Size() {
		return s.set
	}
	s.info, s.set = nil, nil
	doc, f, err := loadFile(s.dir)
	if err != nil || doc == nil {
		return nil
	}
	store, err := identity.Open(s.dir)
	if err != nil {
		return nil
	}
	state, err := store.Load()
	if err != nil || state.OrgID != doc.Org {
		return nil
	}
	s.info, s.set = info, &Set{doc: doc, node: state.AgentID, since: f.Since}
	return s.set
}

// Here are the terms for the person whose own computer this machine is.
func (s *Source) Here() (Terms, bool) {
	set := s.Current()
	return set.Terms(set.Person())
}

// Collects returns the terms session s is collected under. ok is false unless its AI tool was given
// the notice of the very terms in force, after they arrived.
func (s *Set) Collects(r *sessions.Session) (t Terms, ok bool) {
	if r.Told == nil {
		return Terms{}, false
	}
	t, ok = s.Terms(r.Told.Person)
	if !ok || r.Told.Terms != t.Digest || r.Told.At.Before(t.Since) || r.Began.Before(t.Since) {
		return Terms{}, false
	}
	return t, true
}

// Waits reports whether r is collected and the organisation doesn't have all of it yet. sent is
// what was last sent of it, or nil.
func (s *Set) Waits(r *sessions.Session, sent *sessions.Sent, now time.Time) bool {
	t, ok := s.Collects(r)
	if !ok || r.Last.Before(t.Oldest(now)) {
		return false
	}
	return sent == nil || sent.Acked < sent.Revision || r.Last.After(sent.Out.Last)
}

// Oldest is the time before which the organisation keeps no record any more.
func (t Terms) Oldest(now time.Time) time.Time { return now.AddDate(0, 0, -t.KeepDays) }

// Notice is what the person reads about the terms before their AI tool does anything.
func (t Terms) Notice() string {
	line := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	sentence := func(s string) string {
		if s = line(s); s != "" && !strings.ContainsAny(s[len(s)-1:], ".!?") {
			s += "."
		}
		return s
	}
	org := line(t.OrgName)
	days := "1 day"
	if t.KeepDays != 1 {
		days = fmt.Sprintf("%d days", t.KeepDays)
	}
	kept := org + " keeps it for " + days + "."
	if t.LongerBecause != "" {
		kept += " It is kept that long because: " + sentence(t.LongerBecause)
	}
	who := make([]string, len(t.Look))
	for i, w := range t.Look {
		who[i] = line(w)
	}
	return org + " has kept a record of your AI sessions since " + t.Since.Local().Format("2 January 2006, 15:04") + ". Why: " + sentence(t.Reason) +
		" In the record: which AI tool it was, what the tool said the session is for, the systems, the steps and the counts. Names and other details are hidden in it." +
		" What you and the AI tool write to each other is not in it. Who can look at it: " + strings.Join(who, ", ") + ". " + kept +
		" They can open the hidden names only with a reason, and incentru shows you who did, when and why."
}
