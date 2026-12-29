// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"fmt"
	"strings"
	"unicode"
)

const ScriptSignsLanguage = 23

// ScriptSign identifies a system without running the script or contacting any address.
type ScriptSign struct {
	Is        string            `json:"is"`
	Words     []string          `json:"words,omitempty"`
	Addresses []string          `json:"addresses,omitempty"`
	Paths     []string          `json:"paths,omitempty"`
	Options   map[string]string `json:"options,omitempty"`
	Set       map[string]string `json:"set,omitempty"`
	Given     bool              `json:"given,omitempty"`
	Rest      bool              `json:"rest,omitempty"`
}

func (s ScriptSign) Check() error {
	if strings.TrimSpace(s.Is) == "" || len(s.Words)+len(s.Addresses)+len(s.Paths) == 0 {
		return fmt.Errorf("give is and at least one word, address or path")
	}
	for _, list := range [][]string{s.Words, s.Addresses, s.Paths} {
		for _, v := range list {
			if strings.TrimSpace(v) == "" {
				return fmt.Errorf("a sign cannot be empty")
			}
		}
	}
	for _, w := range s.Words {
		n := 0
		for _, r := range w {
			if unicode.IsLetter(r) {
				n++
			}
		}
		if n < 3 || strings.Contains(strings.TrimSuffix(strings.TrimPrefix(w, "*"), "*"), "*") || strings.Count(w, "*") > 1 {
			return fmt.Errorf("word %q needs three letters and may have one * at an end", w)
		}
	}
	return nil
}
