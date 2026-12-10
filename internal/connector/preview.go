// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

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
}

// Previewer is a connector that describes its own changes before they run.
type Previewer interface {
	// PreviewPlan is the plan for action with input, or nil when the connector has none for it.
	PreviewPlan(action string, input map[string]any) *PreviewPlan
}
