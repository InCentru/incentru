// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import "github.com/InCentru/incentru/internal/i18n"

// The undo values a PreviewPlan gives.
const (
	UndoYes     = "yes"
	UndoNo      = "no"
	UndoUnknown = ""
)

// PreviewRow is one line of what a change does: a field, its value now and its value after.
type PreviewRow struct {
	Field  string `json:"field"`
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
	// HasBefore says Before was read from the target (an empty Before then means "nothing").
	HasBefore bool `json:"has_before,omitempty"`
	// Reads, when set, is what a later read finds once the change is made, where After says it in
	// words of its own: "not locked" for an account that is unlocked.
	Reads string `json:"-"`
	// FieldMsg, BeforeMsg and AfterMsg are Field, Before and After in a form other languages can
	// be made from, or nil.
	FieldMsg, BeforeMsg, AfterMsg *i18n.Msg `json:"-"`
}

// Row is a row for field with value after, kept in both forms.
func Row(field, after i18n.Msg) PreviewRow {
	return PreviewRow{Field: field.English(), After: after.English(), FieldMsg: &field, AfterMsg: &after}
}

// WithBefore is r with before as the value read now.
func (r PreviewRow) WithBefore(before i18n.Msg) PreviewRow {
	r.Before, r.BeforeMsg, r.HasBefore = before.English(), &before, true
	return r
}

// PreviewPlan says how to show a change to a person before it runs.
type PreviewPlan struct {
	// Read is a read-only action of the same connection to run first, with ReadInput, so the
	// preview can show the values the change replaces. Empty means the preview shows only what
	// the change sets.
	Read      string
	ReadInput map[string]any
	// Build makes the preview from Read's output (nil when there is no read or it failed). Target
	// names what the change touches, such as a person's name; empty when unknown.
	Build func(before map[string]any) (target string, rows []PreviewRow, err error)
	// Undo is UndoYes, UndoNo or UndoUnknown, and UndoHow a plain sentence on how to undo it or
	// why it cannot be.
	Undo    string
	UndoHow string
	// UndoMsg is UndoHow in a form other languages can be made from, or nil.
	UndoMsg *i18n.Msg
	// Back, when set, tells afterwards whether the change was made, where Read can't: it finds what
	// an action makes, or that what it takes away is gone.
	Back *PreviewBack
}

// PreviewBack is a read-only action of the same connection that finds what a change leaves behind.
type PreviewBack struct {
	Read      string
	ReadInput map[string]any
	// Rows are the rows of the change with Before as the value found, and without one where the
	// read doesn't tell. Found is false when the target says the thing isn't there.
	Rows func(now map[string]any, found bool) []PreviewRow
}

// SetUndo sets how to undo the change, in both forms.
func (p *PreviewPlan) SetUndo(how i18n.Msg) {
	p.UndoHow, p.UndoMsg = how.English(), &how
}

// Previewer is a connector that describes its own changes before they run.
type Previewer interface {
	// PreviewPlan is the plan for action with input, or nil when the connector has none for it.
	PreviewPlan(action string, input map[string]any) *PreviewPlan
}
