// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package local

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestCleanOwnWords(t *testing.T) {
	got, err := CleanOwnWords([]string{" Blue   Heron ", "", "blue heron", "IT"})
	if err != nil || !slices.Equal(got, []string{"Blue Heron", "IT"}) {
		t.Fatalf("got %q, %v", got, err)
	}
	var bad OwnWordError
	if _, err := CleanOwnWords([]string{"x"}); !errors.As(err, &bad) || bad.Long {
		t.Fatalf("one character: %v", err)
	}
	if _, err := CleanOwnWords([]string{strings.Repeat("ș", 81)}); !errors.As(err, &bad) || !bad.Long {
		t.Fatalf("81 characters: %v", err)
	}
	var many []string
	for i := range MaxOwnWords + 1 {
		many = append(many, fmt.Sprintf("word %d", i))
	}
	if _, err := CleanOwnWords(many); !errors.Is(err, ErrOwnWords) {
		t.Fatalf("too many: %v", err)
	}
}
