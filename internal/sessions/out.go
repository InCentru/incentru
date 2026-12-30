// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package sessions

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
)

// MaxOut is the size of the largest record that is sent to an organisation, in bytes.
const MaxOut = 256 << 10

// Out is the record of a session as an organisation that collects it gets it. It is made field by
// field from a Session, so what a Session learns to hold later stays on the machine until somebody
// adds it here. It holds no words of the person or the AI tool but the cleaned purpose.
type Out struct {
	V        int          `json:"v"`
	Tool     string       `json:"tool"`
	Began    time.Time    `json:"began"`
	Last     time.Time    `json:"last"`
	Ended    time.Time    `json:"ended,omitzero"`
	Purposes []OutPurpose `json:"purposes,omitempty"`
	Steps    []OutStep    `json:"steps,omitempty"`
	// More is how many steps came after those the machine's own record holds.
	More int `json:"more,omitempty"`
	// Cut is how many steps were left out to keep the record small: they stand before Steps[CutAt].
	Cut   int `json:"cut,omitempty"`
	CutAt int `json:"cut_at,omitempty"`
}

// OutPurpose is what the AI tool said the session is for, cleaned.
type OutPurpose struct {
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

// OutStep is a step as it is sent; the fields mean what they mean on a Step.
type OutStep struct {
	At          time.Time `json:"at"`
	Last        time.Time `json:"last,omitzero"`
	Times       int       `json:"times,omitempty"`
	What        string    `json:"what"`
	System      string    `json:"system,omitempty"`
	Integration string    `json:"integration,omitempty"`
	Action      string    `json:"action,omitempty"`
	Title       string    `json:"title,omitempty"`
	Does        string    `json:"does,omitempty"`
	Found       *int      `json:"found,omitempty"`
	Of          int       `json:"of,omitempty"`
	Hidden      int       `json:"hidden,omitempty"`
	Texts       int       `json:"texts,omitempty"`
	Why         string    `json:"why,omitempty"`
	Fields      []string  `json:"fields,omitempty"`
	About       []string  `json:"about,omitempty"`
	// Untold says the step was in a system the organisation wasn't told about. Then only the kind of
	// step and its counts are here.
	Untold bool `json:"untold,omitempty"`
	// Decided is what became of a change that waited for a yes, and DecidedBy the kind of who decided.
	Decided   string `json:"decided,omitempty"`
	DecidedBy string `json:"decided_by,omitempty"`
	// Ran is how a task's run ended.
	Ran     string `json:"ran,omitempty"`
	Changes int    `json:"changes,omitempty"`
	Systems int    `json:"systems,omitempty"`
	Undone  int    `json:"undone,omitempty"`
}

// Known says which systems an organisation knows of.
type Known struct {
	// System reports whether it knows the system with this name and integration.
	System func(name, integration string) bool
	// From reports whether it knows the system whose connection has this id, which a value came from.
	From func(id string) bool
	// Untold are the names of the systems and integrations it doesn't know: they are taken out of
	// the purposes and titles too.
	Untold []string
}

// unnamed stands for the name of a system the organisation wasn't told about.
const unnamed = "[system]"

// mark holds the place of a name while others are looked for. No name can match it, not even one that
// is a word of unnamed.
const mark = "\uE000"

func (k Known) scrub(names []string) func(string) string {
	names = slices.Clone(names)
	names = slices.DeleteFunc(names, func(n string) bool { return strings.TrimSpace(n) == "" })
	if len(names) == 0 {
		return func(s string) string { return s }
	}
	// The longest first, so that a name that starts with another one goes as a whole.
	slices.SortFunc(names, func(a, b string) int { return len(b) - len(a) })
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = regexp.QuoteMeta(n)
	}
	re := regexp.MustCompile(`(?i)(^|[^\pL\pN])(?:` + strings.Join(quoted, "|") + `)($|[^\pL\pN])`)
	return func(s string) string {
		for { // two names may share the space between them
			next := re.ReplaceAllString(s, "${1}"+mark+"${2}")
			if next == s {
				return strings.ReplaceAll(s, mark, unnamed)
			}
			s = next
		}
	}
}

// about are the placeholders of st whose values came from a system the organisation knows. The others
// would let it open what only a system it wasn't told about holds.
func (k Known) about(st *Step) []string {
	var out []string
	for _, tok := range st.About {
		if slices.ContainsFunc(st.From[tok], k.From) {
			out = append(out, tok)
		}
	}
	return out
}

// Out makes what is sent of s.
func (s *Session) Out(k Known) Out {
	names := slices.Clone(k.Untold)
	for _, st := range s.Steps {
		if st.System != "" && !k.System(st.System, st.Integration) {
			names = append(names, st.System)
		}
	}
	scrub := k.scrub(names)
	o := Out{V: 1, Tool: s.Tool, Began: s.Began, Last: s.Last, Ended: s.Ended, More: s.More}
	for _, p := range s.Purposes {
		o.Purposes = append(o.Purposes, OutPurpose{Text: scrub(p.Clean), At: p.At})
	}
	for i := range s.Steps {
		st := &s.Steps[i]
		t := OutStep{At: st.At, Last: st.Last, Times: st.Times, What: st.What, Found: st.Found, Of: st.Of,
			Hidden: st.Hidden, Texts: st.Texts, Why: st.Why}
		switch {
		case st.System == "":
			t.About = k.about(st)
			if st.What != Shown { // what a text for the person is about
				t.Title = scrub(st.Title)
			}
		case k.System(st.System, st.Integration):
			t.System, t.Integration, t.Does, t.About = st.System, st.Integration, st.Does, k.about(st)
			// The words of an action the person added are the person's own, not the integration's.
			if !strings.HasPrefix(st.Action, contract.OwnPrefix) {
				t.Action, t.Title, t.Fields = st.Action, st.Title, st.Fields
			}
		default:
			t.Untold = true
		}
		if d := st.Decision; d != nil {
			t.Decided, t.DecidedBy = d.State, d.By.Kind
		}
		if r := st.Ended; r != nil {
			t.Ran, t.Changes, t.Systems, t.Undone = r.State, r.Changes, r.Systems, r.Undone
		}
		o.Steps = append(o.Steps, t)
	}
	return o
}

// Placeholders are the placeholders o names.
func (o *Out) Placeholders() []string {
	var out []string
	for _, st := range o.Steps {
		for _, p := range st.About {
			if !slices.Contains(out, p) {
				out = append(out, p)
			}
		}
	}
	return out
}

// Fit leaves steps out of the middle of o until it takes at most most bytes, and says how many.
func (o *Out) Fit(most int) error {
	raw, err := json.Marshal(o)
	if err != nil || len(raw) <= most {
		return err
	}
	all := o.Steps
	cut := func(keep int) {
		head := keep - keep/2
		o.Steps = slices.Concat(all[:head], all[len(all)-keep/2:])
		o.Cut, o.CutAt = 0, head
		for _, st := range all[head : len(all)-keep/2] {
			o.Cut += max(st.Times, 1)
		}
	}
	low, high := 0, len(all)-1 // low fits, or nothing does
	for low < high {
		mid := (low + high + 1) / 2
		cut(mid)
		if raw, err = json.Marshal(o); err != nil {
			return err
		}
		if len(raw) <= most {
			low = mid
		} else {
			high = mid - 1
		}
	}
	cut(low)
	return nil
}
