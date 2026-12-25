// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package site

import (
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
)

func TestEveryCategoryHasALabel(t *testing.T) {
	for _, c := range contract.Categories {
		if Categories[c] == "" {
			t.Errorf("the category %q has no label", c)
		}
		if categoryAreas[c] == "" {
			t.Errorf("the category %q has no area", c)
		}
	}
}

func TestMarkdown(t *testing.T) {
	got := string(Markdown("# Changelog\n\n## 1.1.0\n\nFixed `x` and\na <script>.\n\n- One [link](https://example.com/a)\n  continued\n" +
		"- Not a [link](javascript:alert(1))\n"))
	want := "<h4>1.1.0</h4>\n<p>Fixed <code>x</code> and a &lt;script&gt;.</p>\n<ul>\n" +
		`<li>One <a href="https://example.com/a" rel="nofollow noopener">link</a> continued</li>` + "\n" +
		"<li>Not a [link](javascript:alert(1))</li>\n</ul>\n"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if strings.Contains(string(Markdown("[x](https://a\" onmouseover=\"y)")), "onmouseover=\"") {
		t.Error("an attribute got through")
	}
}
