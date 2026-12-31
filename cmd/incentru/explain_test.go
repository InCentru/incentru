// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"strings"
	"testing"
)

func TestTechnicalFailuresAreSaidInPlainWords(t *testing.T) {
	for _, c := range []struct{ message, says string }{
		{"Get \"https://desk.example.org/api\": dial tcp 192.0.2.1:443: connect: connection refused", ""},
		{"the answer is larger than 1048576 bytes", "Ask for less at once"},
		{"the connection: GET /people failed: HTTP 503", ""},
		{"HTTP 422 from the desk", "did not accept this"},
	} {
		text, detail := explainFailure(t.Context(), c.message)
		if detail != c.message {
			t.Errorf("%q: the technical text is lost: %q", c.message, detail)
		}
		if text == c.message || strings.Contains(text, "{name}") || !strings.Contains(text, c.says) {
			t.Errorf("%q is said as %q", c.message, text)
		}
	}
	plain := "This ticket is closed already."
	if text, detail := explainFailure(t.Context(), plain); text != plain || detail != "" {
		t.Errorf("words meant for people changed: %q, %q", text, detail)
	}
	texts, detail := explainFailures(t.Context(), []string{"HTTP 422 a", "HTTP 422 b", plain})
	if len(texts) != 2 || detail != "HTTP 422 a\nHTTP 422 b" {
		t.Errorf("several failures: %q, %q", texts, detail)
	}
}
