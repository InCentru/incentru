// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package approval

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/rules"
)

func TestOnlyThoseTheRulesNameDecide(t *testing.T) {
	set := rules.Fixed(&contract.RulesDocument{Groups: []contract.RuleGroup{{ID: "leads", Name: "Leads"}, {ID: "it", Name: "IT"}},
		People: []contract.RulePerson{{ID: "priya", Name: "Priya Nair", Groups: []string{"leads"}}, {ID: "tomas", Name: "Tomas Berg", Groups: []string{"leads"}},
			{ID: "mei", Name: "Mei Chen", Groups: []string{"it"}}, {ID: "omar", Name: "Omar Haddad"}}}, "").Current()
	leads, it := rules.Need{By: []contract.RuleWho{{Group: "leads"}}}, rules.Need{By: []contract.RuleWho{{Group: "it"}, {Person: "omar"}}}
	self := rules.Need{Self: true, By: []contract.RuleWho{{Group: "leads"}}}
	type step struct {
		by      string
		approve bool
		err     error
		state   string
	}
	for name, c := range map[string]struct {
		needs []rules.Need
		steps []step
		oks   []string
	}{
		"without a need the asker decides": {nil, []step{{"tomas", true, ErrNotYours, Pending}, {"priya", true, nil, Approved}}, []string{"priya"}},
		"a group never counts for the asker": {[]rules.Need{leads}, []step{{"priya", true, ErrNotYours, Pending}, {"mei", true, ErrNotYours, Pending},
			{"", true, ErrNotYours, Pending}, {"tomas", true, nil, Approved}, {"tomas", true, ErrDecided, Approved}}, []string{"tomas"}},
		"the asker where the rule says so": {[]rules.Need{self}, []step{{"priya", true, nil, Approved}}, []string{"priya"}},
		"each need gets its own": {[]rules.Need{leads, it}, []step{{"tomas", true, nil, Pending}, {"tomas", true, ErrNotYours, Pending},
			{"omar", true, nil, Approved}}, []string{"tomas", "omar"}},
		"any of them rejects":     {[]rules.Need{leads, it}, []step{{"tomas", true, nil, Pending}, {"mei", false, nil, Rejected}}, []string{"tomas"}},
		"the asker takes it back": {[]rules.Need{leads}, []step{{"mei", false, ErrNotYours, Pending}, {"priya", false, nil, Rejected}}, nil},
	} {
		s, now, _ := newStore(t)
		ch := sample(NewID())
		ch.Asker, ch.Needs = "priya", NeedsOf(c.needs)
		ch, err := s.Add(ch)
		if err != nil {
			t.Fatal(err)
		}
		for i, st := range c.steps {
			if _, err := s.DecideAs(ch.ID, st.approve, "", Decider{Person: st.by, Rules: set}); !errors.Is(err, st.err) {
				t.Errorf("%s, step %d: %v, want %v", name, i, err, st.err)
			}
			got, err := s.Find(ch.ID)
			if err != nil || got.State != st.state {
				t.Errorf("%s, step %d: %s %v, want %s", name, i, got.State, err, st.state)
			}
			ch = got
		}
		if !slices.Equal(ch.OKs(), c.oks) {
			t.Errorf("%s: the OK of %v, want %v", name, ch.OKs(), c.oks)
		}
		// Somebody else's OK stays good as long as the change would have waited.
		if name == "a group never counts for the asker" {
			now.t = now.t.Add(23 * time.Hour)
			if _, err := s.Use(ch.Session, ch.ID); err != nil {
				t.Errorf("%s: used after 23 hours: %v", name, err)
			}
		}
	}
}
