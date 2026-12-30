// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/InCentru/incentru/internal/strictjson"
)

// OversightSchema is a JSON Schema of an oversight document.
//
//go:embed oversight.schema.json
var OversightSchema []byte

const (
	// MaxOversight is the size of the largest oversight document, in bytes.
	MaxOversight = 1 << 20
	// MaxOversightDays is how long records are kept at most, and MaxOversightDaysLonger how long
	// when the document says why.
	MaxOversightDays       = 30
	MaxOversightDaysLonger = 365
	// maxOversightText is the length of a reason, in characters: people read it in a notice.
	maxOversightText = 500
)

// OversightDocument says whether an organisation collects records of the AI sessions of some of its
// people, why, for how long, and who may look at them. An administrator signs the document as a
// whole; each new one has a higher number and replaces the one before.
type OversightDocument struct {
	V int `json:"v"`
	// Org is the id of the organisation, and OrgName its name for the people it is about.
	Org     string `json:"org"`
	OrgName string `json:"org_name"`
	// Number grows with every document of the organisation, starting at 1.
	Number    int64     `json:"number"`
	CreatedAt time.Time `json:"created_at"`
	// On says records are collected. A document with it off holds nothing after it.
	On bool `json:"on"`
	// Reason is why, in the organisation's words.
	Reason string `json:"reason,omitempty"`
	// KeepDays is how many days the organisation keeps a record. More than MaxOversightDays takes
	// LongerBecause, the reason for that.
	KeepDays      int    `json:"keep_days,omitempty"`
	LongerBecause string `json:"longer_because,omitempty"`
	// Covers are the ids of the groups whose people's sessions are collected.
	Covers []string     `json:"covers,omitempty"`
	Groups []RuleGroup  `json:"groups,omitempty"`
	People []RulePerson `json:"people,omitempty"`
	// Look are the people and groups who may look at the records.
	Look []RuleWho `json:"look,omitempty"`
}

// ParseOversight reads an oversight document and checks it. It refuses anything it doesn't know,
// since a part it skipped could be one that narrows who is covered or who may look.
func ParseOversight(data []byte) (*OversightDocument, error) {
	const what = "oversight document"
	if len(data) > MaxOversight {
		return nil, errors.New("the oversight document is too large")
	}
	d := &OversightDocument{}
	if err := strictjson.Decode(data, what, d); err != nil {
		return nil, err
	}
	if err := d.check(); err != nil {
		return nil, fmt.Errorf("the oversight document %w", err)
	}
	return d, nil
}

func (d *OversightDocument) check() error {
	switch {
	case d.V != 1:
		return errors.New("is not v1")
	case d.Org == "" || d.OrgName == "":
		return errors.New("names no organisation")
	case d.Number < 1 || d.Number > strictjson.MaxSafe:
		return errors.New("has no usable number")
	case d.CreatedAt.IsZero():
		return errors.New("doesn't say when it was made")
	}
	if !d.On {
		if d.Reason != "" || d.KeepDays != 0 || d.LongerBecause != "" || d.Covers != nil || d.Groups != nil || d.People != nil || d.Look != nil {
			return errors.New("collects nothing and holds more")
		}
		return nil
	}
	switch {
	case strings.TrimSpace(d.Reason) == "":
		return errors.New("doesn't say why records are collected")
	case utf8.RuneCountInString(d.Reason) > maxOversightText || utf8.RuneCountInString(d.LongerBecause) > maxOversightText:
		return errors.New("has a reason that is too long")
	case d.KeepDays < 1 || d.KeepDays > MaxOversightDaysLonger:
		return fmt.Errorf("must keep records for 1 to %d days", MaxOversightDaysLonger)
	case d.KeepDays > MaxOversightDays && strings.TrimSpace(d.LongerBecause) == "":
		return fmt.Errorf("keeps records for more than %d days and doesn't say why", MaxOversightDays)
	case d.KeepDays <= MaxOversightDays && d.LongerBecause != "":
		return fmt.Errorf("says why it keeps records for more than %d days, and doesn't", MaxOversightDays)
	case len(d.Covers) == 0:
		return errors.New("doesn't say whose sessions are collected")
	case len(d.Look) == 0:
		return errors.New("doesn't say who may look at the records")
	}
	groups, people, nodes := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, g := range d.Groups {
		if err := fresh(groups, "group", g.ID, g.Name); err != nil {
			return err
		}
	}
	apps := map[string]bool{}
	for _, p := range d.People {
		if err := fresh(people, "person", p.ID, p.Name); err != nil {
			return err
		}
		if err := known(groups, p.Groups, "group"); err != nil {
			return fmt.Errorf("has a person %q who %w", p.ID, err)
		}
		for _, a := range p.Apps {
			if !isFingerprint(a) {
				return fmt.Errorf("has a person %q with an app that is not a fingerprint", p.ID)
			}
			if err := fresh(apps, "app", a, a); err != nil {
				return err
			}
		}
		// A computer of two people would make it unclear whose session it is.
		for _, n := range p.Nodes {
			if err := fresh(nodes, "computer", n, n); err != nil {
				return err
			}
		}
	}
	covered := map[string]bool{}
	for _, g := range d.Covers {
		if err := known(groups, []string{g}, "group"); err != nil {
			return err
		}
		if err := fresh(covered, "covered group", g, g); err != nil {
			return err
		}
	}
	for _, w := range d.Look {
		if err := w.check(groups, people); err != nil {
			return err
		}
	}
	return nil
}
