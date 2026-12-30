// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/secrets"
)

// Dir is the folder of the state folder routines are kept in. FilesDir is the folder, in the
// state folder and next to the locks file, of the routines written as files.
const (
	Dir      = "routines"
	FilesDir = "routines.d"
	// KeepRuns is how long a run is kept.
	KeepRuns = 180 * 24 * time.Hour
	// maxSeen is how many found items a routine remembers, to tell only of new ones.
	maxSeen = 500
)

var (
	// ErrNotFound is the error of a routine or run that is not there.
	ErrNotFound = errors.New("not found")
	// ErrBusy says another incentru on the machine is running the routines.
	ErrBusy = errors.New("another incentru is running the routines")
	// ErrRunning says a long run of the routine still goes on.
	ErrRunning = errors.New("this routine is still running")
	// ErrFromFile is the error of a change to a routine written as a file, other than turning it
	// on or off.
	ErrFromFile = errors.New("the routine is written in a file: change the file")
	// ErrHere is the error of adding a routine whose id is here already.
	ErrHere    = errors.New("a routine with that id is here already")
	idPattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	runPattern = regexp.MustCompile(`^[a-f0-9]{16}$`)
)

// ValidID says id may name a routine.
func ValidID(id string) bool { return idPattern.MatchString(id) }

// state is what incentru remembers of one routine between runs.
type state struct {
	// Off says the person turned the routine off.
	Off bool `json:"off,omitempty"`
	// Owner is who saved the routine last or turned it on. Under rules about who may do what, it runs
	// as this person.
	Owner rules.Caller `json:"owner,omitzero"`
	// Since is when the routine was turned on: changes before it do not start it.
	Since time.Time `json:"since,omitzero"`
	// Next is when a scheduled routine runs next, or a found routine checks next.
	Next time.Time `json:"next,omitzero"`
	// Cursor is the time of the last change the routine looked at.
	Cursor time.Time `json:"cursor,omitzero"`
	// Seen are the fingerprints of the items its watches found and it told of.
	Seen []string `json:"seen,omitempty"`
	// Open is what a routine that also tells what is over found and has not seen end, by
	// fingerprint.
	Open map[string]openFind `json:"open,omitempty"`
	// Checked is when every watch of such a routine last ran.
	Checked time.Time `json:"checked,omitzero"`
	// Ran is when each watch last ran, by its ref, in a routine with many that ask a system:
	// they take turns. Missed says one could not run since Cursor, when the last round began.
	Ran    map[string]time.Time `json:"ran,omitempty"`
	Missed bool                 `json:"missed,omitempty"`
	// Last is the last run's id.
	Last string `json:"last,omitempty"`
	// Told is the run whose findings the person was told of here and hasn't marked as seen.
	Told string `json:"told,omitempty"`
	// Lately are the last runs, the oldest first.
	Lately []Ran `json:"lately,omitempty"`
}

// Ran is one of a routine's last runs. A check that found nothing new has no Run, because such runs
// are not kept. N is how much it found.
type Ran struct {
	Run   string    `json:"run,omitempty"`
	At    time.Time `json:"at"`
	State string    `json:"state"`
	N     int       `json:"n,omitempty"`
}

// keptLately is how many of a routine's last runs its state holds.
const keptLately = 30

// note keeps how a run went, in the place of what was noted about the same run before.
func (s *state) note(l Ran) {
	if i := slices.IndexFunc(s.Lately, func(x Ran) bool { return l.Run != "" && x.Run == l.Run }); i >= 0 {
		s.Lately[i] = l
		return
	}
	s.Lately = append(s.Lately, l)
	s.Lately = s.Lately[max(0, len(s.Lately)-keptLately):]
}

// summaryState is what incentru remembers of the morning summary.
type summaryState struct {
	Last time.Time `json:"last,omitzero"`
	Next time.Time `json:"next,omitzero"`
	// Runs are the runs to tell of in the next summary.
	Runs []string `json:"runs,omitempty"`
	// Changes counts the changes noticed since the last summary.
	Changes int `json:"changes,omitempty"`
	// Cursor is the time of the last change counted.
	Cursor time.Time `json:"cursor,omitzero"`
}

type stateFile struct {
	Nights   map[string]nightState `json:"nights,omitempty"`
	Routines map[string]*state     `json:"routines"`
	Summary  summaryState          `json:"summary"`
	Reach    reachState            `json:"reach,omitzero"`
	// Looked is when each watch last ran, by its ref, in whichever routine.
	Looked map[string]time.Time `json:"looked,omitempty"`
	// Parked are the runs that go on once the task they started is done.
	Parked []string `json:"parked,omitempty"`
}

func (f *stateFile) of(id string) *state {
	if f.Routines == nil {
		f.Routines = map[string]*state{}
	}
	if f.Routines[id] == nil {
		f.Routines[id] = &state{}
	}
	return f.Routines[id]
}

// store keeps routines, their state and their runs under <state>/routines.
type store struct {
	dir   string
	files []string
	env   *secrets.Envelope
}

func (s *store) ensure() error { return os.MkdirAll(filepath.Join(s.dir, "runs"), 0o700) }

// update changes the state file under its lock.
func (s *store) update(f func(*stateFile) error) error {
	if err := s.ensure(); err != nil {
		return err
	}
	unlock, err := fileutil.Lock(filepath.Join(s.dir, "state.lock"))
	if err != nil {
		return err
	}
	defer unlock()
	st, err := s.state()
	if err != nil {
		return err
	}
	if err := f(&st); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(s.dir, "state.json", raw, 0o600)
}

func (s *store) state() (stateFile, error) {
	var st stateFile
	b, err := os.ReadFile(filepath.Join(s.dir, "state.json"))
	if errors.Is(err, os.ErrNotExist) {
		return stateFile{Routines: map[string]*state{}}, nil
	}
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return st, fmt.Errorf("%s: %w", filepath.Join(s.dir, "state.json"), err)
	}
	if st.Routines == nil {
		st.Routines = map[string]*state{}
	}
	return st, nil
}

// saved are the routines made in the app or turned on from ready-made ones.
func (s *store) saved() ([]contract.Routine, error) {
	b, err := os.ReadFile(filepath.Join(s.dir, "routines.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []contract.Routine
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(s.dir, "routines.json"), err)
	}
	return out, nil
}

// changeSaved changes the saved routines under the state file's lock.
func (s *store) changeSaved(f func([]contract.Routine) ([]contract.Routine, error)) error {
	return s.update(func(*stateFile) error {
		rs, err := s.saved()
		if err != nil {
			return err
		}
		if rs, err = f(rs); err != nil {
			return err
		}
		return s.writeSaved(rs)
	})
}

// writeSaved writes the saved routines; the caller holds the state file's lock.
func (s *store) writeSaved(rs []contract.Routine) error {
	sort.Slice(rs, func(i, j int) bool { return rs[i].ID < rs[j].ID })
	raw, err := json.MarshalIndent(rs, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.WriteAtomic(s.dir, "routines.json", raw, 0o600)
}

// fromFile is a routine written as a file, or why it cannot be read.
type fromFile struct {
	Routine contract.Routine
	Path    string
	Problem string
}

// fromFiles reads every *.json file of the routines folders, the file's name its id. A routine
// in an earlier folder wins.
func (s *store) fromFiles() []fromFile {
	var out []fromFile
	seen := map[string]bool{}
	for _, dir := range s.files {
		names, _ := filepath.Glob(filepath.Join(dir, "*.json"))
		slices.Sort(names)
		for _, name := range names {
			id := strings.TrimSuffix(filepath.Base(name), ".json")
			if seen[id] {
				continue
			}
			seen[id] = true
			f := fromFile{Path: name, Routine: contract.Routine{ID: id, Name: id}}
			b, err := os.ReadFile(name)
			switch {
			case err != nil:
				f.Problem = err.Error()
			case !ValidID(id):
				f.Problem = "the file's name is not a routine id: lower-case letters, digits, - and _"
			default:
				var r contract.Routine
				dec := json.NewDecoder(strings.NewReader(string(b)))
				dec.DisallowUnknownFields()
				if err := dec.Decode(&r); err != nil {
					f.Problem = err.Error()
					break
				}
				r.ID = id
				f.Routine = r
				if err := Check(r); err != nil {
					f.Problem = err.Error()
				}
			}
			out = append(out, f)
		}
	}
	return out
}

func runSeal(id string) string { return "incentru-routine-run:" + id }

func (s *store) saveRun(r *Run) error {
	if s.env == nil {
		return errors.New("runs are not kept without the local key")
	}
	if !runPattern.MatchString(r.ID) {
		return fmt.Errorf("bad run id %q", r.ID)
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	ref, err := s.env.Put(runSeal(r.ID), string(raw))
	if err != nil {
		return err
	}
	if err := s.ensure(); err != nil {
		return err
	}
	return fileutil.WriteAtomic(filepath.Join(s.dir, "runs"), r.ID, []byte(ref), 0o600)
}

// hasRun says the run is kept.
func (s *store) hasRun(id string) bool {
	if !runPattern.MatchString(id) {
		return false
	}
	_, err := os.Stat(filepath.Join(s.dir, "runs", id))
	return err == nil
}

func (s *store) run(id string) (*Run, error) {
	if s.env == nil || !runPattern.MatchString(id) {
		return nil, fmt.Errorf("run %q: %w", id, ErrNotFound)
	}
	b, err := os.ReadFile(filepath.Join(s.dir, "runs", id))
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("run %q: %w", id, ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	name, plain, err := s.env.Get(strings.TrimSpace(string(b)))
	if err != nil {
		return nil, err
	}
	if name != runSeal(id) {
		return nil, errors.New("the run file belongs elsewhere")
	}
	var r Run
	if err := json.Unmarshal([]byte(plain), &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// runs are the kept runs, newest first; those older than KeepRuns are removed.
func (s *store) runs(now time.Time) []*Run {
	entries, _ := os.ReadDir(filepath.Join(s.dir, "runs"))
	var out []*Run
	for _, e := range entries {
		if !runPattern.MatchString(e.Name()) {
			continue
		}
		r, err := s.run(e.Name())
		if err != nil {
			continue
		}
		if now.Sub(r.Started) > KeepRuns && r.State != StateWaiting {
			_ = os.Remove(filepath.Join(s.dir, "runs", e.Name()))
			continue
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Started.After(out[j].Started) })
	return out
}
