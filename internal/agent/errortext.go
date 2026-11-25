// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/InCentru/incentru/internal/masking"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/values"
)

// maxScanned is the most of an error message the agent masks: a longer one is cut first, so a
// target that echoes a large body costs little to mask. What is sent is at most maxMessage.
const maxScanned = 4 * maxMessage

// errorText is msg as a task's Result may carry it. The control plane keeps the error text of a
// run after it drops the run's data, so a message it gets in clear has the run's values in it
// replaced by placeholders: "entry already exists: uid=[value 1]" still says what went wrong.
// A message sealed under the org key, or one a local run keeps on the node, stays as it is.
// prepared is the task in the resolved form, or nil when it did not resolve.
func errorText(t *task, prepared *agentv2.Task, msg string) string {
	msg = strings.ToValidUTF8(msg, "�")
	if t.seal || t.local || msg == "" {
		return msg
	}
	known := runValues(t.assign.GetTask(), prepared, t)
	if len(known) == 0 {
		return msg
	}
	if len(msg) > maxScanned {
		// A value the cut runs through is no longer whole, so no match would find it.
		msg = masking.TrimPartial(cutText(msg, maxScanned), known)
	}
	return masking.HideValues(msg, known)
}

// runValues lists, as text, the values of the run that a task holds: the run's inputs, its
// variables and the step outputs in its scope, and what the task was given to work on (an
// action's input, each item of a for-each, a value to surface). Keys name fields and are left
// out; so are booleans and null, which name nobody.
func runValues(orig, prepared *agentv2.Task, t *task) []string {
	var out []string
	seen := map[string]bool{}
	var add func(v any)
	add = func(v any) {
		var s string
		switch x := v.(type) {
		case string:
			s = x
		case int64:
			s = strconv.FormatInt(x, 10)
		case float64:
			s = strconv.FormatFloat(x, 'f', -1, 64)
		case map[string]any:
			for _, e := range x {
				add(e)
			}
			return
		case []any:
			for _, e := range x {
				add(e)
			}
			return
		default:
			return
		}
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	addJSON := func(raw []byte) {
		if len(raw) == 0 {
			return
		}
		if v, err := values.Decode(raw); err == nil {
			add(v)
		}
	}
	// A scope that does not decode or open names nothing more than the error already says.
	if s, err := scopeOf(orig, t.runKey); err == nil {
		add(s.Inputs)
		add(s.Vars)
		add(s.Steps)
	}
	if prepared == nil {
		prepared = orig
	}
	switch k := prepared.GetKind().(type) {
	case *agentv2.Task_Invoke:
		addJSON(k.Invoke.GetInputJson())
	case *agentv2.Task_ForEach:
		for _, item := range k.ForEach.GetItems() {
			addJSON(item.GetInputJson())
		}
	case *agentv2.Task_Surface:
		addJSON(k.Surface.GetValueJson())
	}
	return out
}

// cutText returns s cut to at most n bytes, at a rune boundary.
func cutText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
