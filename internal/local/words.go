// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package local

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// The limits of the owner's own words (Data.OwnWords).
const (
	MaxOwnWords = 500
	MaxOwnWord  = 80
	MinOwnWord  = 2
)

// OwnWordError is a word that cannot be one of the owner's own words.
type OwnWordError struct {
	Word string
	// Long says the word is too long; otherwise it is too short.
	Long bool
}

func (e OwnWordError) Error() string {
	if e.Long {
		return fmt.Sprintf("%q is longer than %d characters", e.Word, MaxOwnWord)
	}
	return fmt.Sprintf("%q is shorter than %d characters", e.Word, MinOwnWord)
}

// ErrOwnWords is a list with more than MaxOwnWords words.
var ErrOwnWords = fmt.Errorf("at most %d words", MaxOwnWords)

// CleanOwnWords returns list with single spaces in each word and each word once whatever its
// case, without the empty ones. It fails with an OwnWordError or ErrOwnWords.
func CleanOwnWords(list []string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, w := range list {
		w = strings.Join(strings.Fields(w), " ")
		if w == "" || seen[strings.ToLower(w)] {
			continue
		}
		switch n := utf8.RuneCountInString(w); {
		case n < MinOwnWord:
			return nil, OwnWordError{Word: w}
		case n > MaxOwnWord:
			return nil, OwnWordError{Word: w, Long: true}
		}
		seen[strings.ToLower(w)] = true
		out = append(out, w)
	}
	if len(out) > MaxOwnWords {
		return nil, ErrOwnWords
	}
	return out, nil
}
