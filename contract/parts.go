// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"errors"
	"fmt"
	"strings"
)

// PartsLanguage is the declarative language version a module needs for Action.Parts.
const PartsLanguage = 22

// Parts says how an action reads a list that is longer than one answer.
type Parts struct {
	// Ask is the input that asks for a part, and First what it holds for the first one when it
	// cannot be left out.
	Ask   string `json:"ask"`
	First any    `json:"first,omitempty"`
	// Next is the output that holds what to put into Ask for the next part. It is empty or missing
	// after the last one.
	Next string `json:"next"`
}

func (a *Action) checkParts() error {
	switch p := a.Parts; {
	case p == nil:
		return nil
	case !a.ReadOnly:
		return errors.New("parts is only for read_only actions")
	case a.InputProperty(p.Ask) == nil:
		return fmt.Errorf("parts: the action has no input %q", p.Ask)
	case p.Next == "":
		return errors.New("parts needs next")
	}
	return nil
}

// FirstPart is the input that reads the first part of the action's list: in itself, unless the
// action needs to be asked for parts.
func (a *Action) FirstPart(in map[string]any) map[string]any {
	if a == nil || a.Parts == nil || a.Parts.First == nil || in[a.Parts.Ask] != nil {
		return in
	}
	return withInput(in, a.Parts.Ask, a.Parts.First)
}

// NextPart is the input that reads the part after the one that in gave as out, when out says there
// is one. got is how many things that part had. ok is false when out names no next
// part; the list can still have more, when the action has no way to ask for it.
func (a *Action) NextPart(in, out map[string]any, got int) (next map[string]any, ok bool) {
	if a == nil {
		return nil, false
	}
	if p := a.Parts; p != nil {
		if given(out[p.Next]) {
			return withInput(in, p.Ask, out[p.Next]), true
		}
		return nil, false
	}
	keys := ownKeys(out)
	for _, k := range keys {
		what, is := strings.CutPrefix(k, "next_")
		if !is || !given(out[k]) {
			continue
		}
		for _, ask := range []string{what, what + "_at", k} {
			if a.InputProperty(ask) != nil {
				return withInput(in, ask, out[k]), true
			}
		}
	}
	if (out["more"] == true || out["truncated"] == true) && got > 0 && a.InputProperty("offset") != nil {
		start := 0.0
		switch n := in["offset"].(type) {
		case float64:
			start = n
		case int:
			start = float64(n)
		}
		return withInput(in, "offset", start+float64(got)), true
	}
	return nil, false
}

func given(v any) bool { return v != nil && v != "" && v != false && v != float64(0) }

func withInput(in map[string]any, key string, v any) map[string]any {
	out := make(map[string]any, len(in)+1)
	for k, x := range in {
		out[k] = x
	}
	out[key] = v
	return out
}
