// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

// FieldTally counts what masking did with the values of one field. A value nested under a field
// counts under the nearest key that names it, as its rule does.
type FieldTally struct {
	Shown       int            // sent as read
	Hidden      int            // replaced by a placeholder
	LeftOut     int            // not sent: a secret, or a field whose rule is never
	NamesHidden int            // free text sent with its record's names hidden
	Summarised  int            // free text sent as a summary a local model wrote
	HeldWhole   int            // free text replaced by a placeholder, of the Hidden ones
	Looks       map[string]int // values sent as read that look personal, by Detect name
}

// Add adds what q counts to r.
func (r *Report) Add(q Report) {
	r.Written += q.Written
	r.Summaries += q.Summaries
	r.Removed += q.Removed
	for field, ft := range q.Fields {
		sum := r.field(field)
		sum.Shown += ft.Shown
		sum.Hidden += ft.Hidden
		sum.LeftOut += ft.LeftOut
		sum.NamesHidden += ft.NamesHidden
		sum.Summarised += ft.Summarised
		sum.HeldWhole += ft.HeldWhole
		for d, n := range ft.Looks {
			if sum.Looks == nil {
				sum.Looks = map[string]int{}
			}
			sum.Looks[d] += n
		}
	}
}

// field returns the tally of a field, made on first use.
func (r *Report) field(name string) *FieldTally {
	if r.Fields == nil {
		r.Fields = map[string]*FieldTally{}
	}
	ft := r.Fields[name]
	if ft == nil {
		ft = &FieldTally{}
		r.Fields[name] = ft
	}
	return ft
}

// tally returns the tally of a field when s keeps a report, and nil otherwise.
func (s Settings) tally(field string) *FieldTally {
	if s.report == nil || field == "" {
		return nil
	}
	return s.report.field(field)
}

// countShown counts a value sent as read, and what it looks like when that is personal.
func (ft *FieldTally) countShown(v any) {
	if ft == nil {
		return
	}
	ft.Shown++
	text, ok := v.(string)
	if !ok {
		return
	}
	if d := Detect(text); d != "" && d != DetectSecret {
		if ft.Looks == nil {
			ft.Looks = map[string]int{}
		}
		ft.Looks[d]++
	}
}

// LooksLike says in plain words what values a Detect name stands for, such as "email
// addresses", and "" for a name that is not personal.
func LooksLike(detected string) string {
	return detectorClass[detected].what
}
