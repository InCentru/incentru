// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package masking

import (
	"testing"
)

// Help articles are free text: held back unless one connection's articles are sent
// with names hidden, as `incentru settings masking --articles` sets.
func TestHelpArticlesAreSentOnlyFromTheConnectionThatAllowsIt(t *testing.T) {
	article := func() map[string]any {
		return map[string]any{
			"article_id":    "11",
			"article_title": "Set an alternative email for two-factor sign-in",
			"article_text":  "Open Security and add an alternative email. Example: ada@example.org gets the codes.",
			"article_url":   "https://help.example.org/support/solutions/articles/11",
		}
	}
	optIn := func(rule string) []Exception {
		var ex []Exception
		for _, f := range []string{"article_title", "article_text", "article_url"} {
			ex = append(ex, Exception{Field: f, Conn: "kb", Rule: rule})
		}
		return ex
	}
	withText := func(s Settings) Settings {
		s.Text = map[string]bool{"article_title": true, "article_text": true, "article_url": true}
		return s
	}

	got := Mask(article(), NewTable(), withText(settings(Masked)), "kb", "", 0).(map[string]any)
	for _, f := range []string{"article_title", "article_text", "article_url"} {
		if _, held := got[f].(map[string]any); !held {
			t.Errorf("by default %s = %#v, want it held back", f, got[f])
		}
	}

	s := withText(settings(Masked, optIn(Record)...))
	tb := NewTable()
	Mask(map[string]any{"mail": "ada@example.org"}, tb, s, "dir", "", 0) // the chat already holds this address
	got = Mask(article(), tb, s, "kb", "", 0).(map[string]any)
	if got["article_title"] != "Set an alternative email for two-factor sign-in" ||
		got["article_url"] != "https://help.example.org/support/solutions/articles/11" {
		t.Errorf("title and link = %#v, %#v, want them as written", got["article_title"], got["article_url"])
	}
	if want := "Open Security and add an alternative email. Example: [email 1] gets the codes."; got["article_text"] != want {
		t.Errorf("text = %#v, want %q", got["article_text"], want)
	}

	got = Mask(article(), NewTable(), s, "other", "", 0).(map[string]any)
	if _, held := got["article_text"].(map[string]any); !held {
		t.Errorf("another connection's article = %#v, want it held back", got["article_text"])
	}

	s.Floor = Masked
	got = Mask(article(), NewTable(), s, "kb", "", 0).(map[string]any)
	if _, held := got["article_text"].(map[string]any); !held {
		t.Errorf("under a masked floor = %#v, want it held back", got["article_text"])
	}
}
