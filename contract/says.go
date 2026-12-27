// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// SaysLanguage is the declarative language version a module needs for an action's says.
const SaysLanguage = 20

// SaysTarget is the hole of a sentence that is what the action's preview names as its target.
const SaysTarget = "target"

// Says are the sentences an action's change can be told in, such as "Turn off {user_id}’s
// account": a JSON string, or a list of {"if": CEL over input, "text": sentence}, of which the
// first whose if holds is used. A {name} in a sentence is what a person calls what that input
// holds, or the preview's target for {target}.
type Says []Saying

// Saying is one sentence, used when If holds or is empty.
type Saying struct {
	If   string `json:"if,omitempty"`
	Text string `json:"text"`
}

var saysHole = regexp.MustCompile(`\{([A-Za-z0-9_]+)\}`)

// Holes are the names in the sentence's {name} parts, each once.
func (s Saying) Holes() []string {
	var out []string
	for _, m := range saysHole.FindAllStringSubmatch(s.Text, -1) {
		if !slices.Contains(out, m[1]) {
			out = append(out, m[1])
		}
	}
	return out
}

// UnmarshalJSON reads a sentence or a list of them.
func (s *Says) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		var text string
		if err := json.Unmarshal(b, &text); err != nil {
			return err
		}
		*s = Says{{Text: text}}
		return nil
	}
	var list []Saying
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&list); err != nil {
		return fmt.Errorf("says is a sentence, or a list of {\"if\": expression, \"text\": sentence}: %w", err)
	}
	if len(list) == 0 {
		return errors.New("says needs at least one sentence")
	}
	*s = list
	return nil
}

// MarshalJSON writes the key the way it was read.
func (s Says) MarshalJSON() ([]byte, error) {
	if len(s) == 1 && s[0].If == "" {
		return json.Marshal(s[0].Text)
	}
	return json.Marshal([]Saying(s))
}

// check refuses a sentence that is empty or has a part no input fills.
func (s Says) check(a *Action) error {
	for i, x := range s {
		if strings.TrimSpace(x.Text) == "" {
			return errors.New("says has an empty sentence")
		}
		if x.If == "" && i < len(s)-1 {
			return errors.New("says: only the last sentence can go without an if")
		}
		for _, h := range x.Holes() {
			switch {
			case h == SaysTarget && a.InputProperty(h) == nil:
				if a.Preview == nil || a.Preview.Target == "" {
					return errors.New("says: {target} needs a preview with a target")
				}
			case a.InputProperty(h) == nil:
				return fmt.Errorf("says: {%s} is not an input of the action", h)
			}
		}
		if strings.ContainsAny(saysHole.ReplaceAllString(x.Text, ""), "{}") {
			return fmt.Errorf("says: %q has a brace that is not around the name of an input", x.Text)
		}
	}
	return nil
}
