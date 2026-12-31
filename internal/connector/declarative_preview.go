// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"fmt"
	"strings"

	"github.com/InCentru/incentru/internal/i18n"
)

var _ Previewer = (*Declarative)(nil)

// runToUndo is how to undo a change whose action names the one that undoes it, without a note.
func runToUndo(action i18n.Msg) i18n.Msg { return i18n.F("Run \"%s\" to undo it.", action) }

// IsRunToUndo says how only names the action that undoes a change, and is not a note of the
// integration's own.
func IsRunToUndo(how *i18n.Msg) bool {
	return how != nil && !how.Module && how.Key == runToUndo(i18n.Msg{}).Key
}

// PreviewPlan is the plan for showing action's change before it runs, from the action's
// "preview", "undo" and "undo_note" keys. It is nil when the action has none of them.
//
// A preview is made without a connection's values: its expressions see conn with only the
// fields' defaults, so they should not rely on it.
func (d *Declarative) PreviewPlan(action string, input map[string]any) *PreviewPlan {
	op := d.m.Actions[action]
	if op == nil || (op.Preview == nil && op.Undo.IsZero() && op.UndoNote == "") {
		return nil
	}
	in := withDefaults(op.Defaults, input)
	conn := d.m.ConnectionDefaults()
	plan := &PreviewPlan{}
	switch {
	case op.Undo.Action != "":
		plan.Undo = UndoYes
		plan.SetUndo(runToUndo(d.actionName(op.Undo.Action)))
	case op.Undo.Never:
		plan.Undo = UndoNo
		plan.SetUndo(i18n.F("This can't be undone."))
	}
	if op.UndoNote != "" {
		plan.SetUndo(i18n.M(op.UndoNote))
	}
	p := op.Preview
	if p == nil {
		return plan
	}
	if p.Read != "" {
		read := map[string]any{}
		if p.Input != "" {
			v, err := evaluate(p.Input, map[string]any{"input": in, "conn": conn})
			obj, ok := v.(map[string]any)
			if err != nil || !ok {
				return plan
			}
			read = obj
		}
		plan.Read, plan.ReadInput = p.Read, read
	}
	plan.Build = func(before map[string]any) (string, []PreviewRow, error) {
		act := map[string]any{"input": in, "conn": conn, "before": nil}
		if before != nil {
			act["before"] = before
		}
		var target string
		var rows []PreviewRow
		if p.Target != "" {
			v, err := evaluate(p.Target, act)
			if err != nil {
				return "", nil, err
			}
			target = previewText(v)
		}
		if p.Rows != "" {
			v, err := evaluate(p.Rows, act)
			if err != nil {
				return "", nil, err
			}
			items, ok := v.([]any)
			if !ok {
				return "", nil, fmt.Errorf("preview rows is not a list")
			}
			for _, it := range items {
				m, ok := it.(map[string]any)
				if !ok {
					return "", nil, fmt.Errorf("a preview row is not an object")
				}
				// A row's texts may be words of the module, which its translations can translate.
				row := Row(i18n.M(previewText(m["field"])), i18n.M(previewText(m["after"])))
				if _, has := m["before"]; has && before != nil {
					row = row.WithBefore(i18n.M(previewText(m["before"])))
				} else {
					row.Before = previewText(m["before"])
				}
				rows = append(rows, row)
			}
		}
		return target, rows, nil
	}
	return plan
}

// actionName is an action's title, a text of the module, or its key when it has none.
func (d *Declarative) actionName(key string) i18n.Msg {
	if a := d.m.Actions[key]; a != nil && a.Title != "" {
		return i18n.M(a.Title)
	}
	return i18n.V(key)
}

// previewText turns a value into text for a person: nothing for null, a list's items joined
// with commas.
func previewText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case []any:
		parts := make([]string, len(x))
		for i, it := range x {
			parts[i] = previewText(it)
		}
		return strings.Join(parts, ", ")
	}
	return scalarText(v)
}
