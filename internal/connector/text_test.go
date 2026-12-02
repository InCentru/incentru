// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"strings"
	"testing"
)

func TestHTMLTextKeepsBlocksListsAndTables(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"plain", "Just text", "Just text"},
		{"paragraphs", "<h1>Set up</h1><p>Open the <b>Security</b>\n   page.</p><p>Done.</p>", "Set up\n\nOpen the Security page.\n\nDone."},
		{"entities and nbsp", "<p>Fish &amp; chips&nbsp;&nbsp;today &lt;3</p>", "Fish & chips today <3"},
		{"script and style", "<style>p{color:red}</style><p>Kept</p><script>alert(1)</script>", "Kept"},
		{"breaks", "one<br>two<br><br><br>three", "one\ntwo\n\nthree"},
		{"list", "<p>Steps:</p><ul><li>Sign in</li><li><p>Open <i>Settings</i></p></li></ul><p>End</p>", "Steps:\n\n- Sign in\n- Open Settings\n\nEnd"},
		{"nested list", "<ol><li>One<ul><li>Sub</li></ul></li><li>Two</li></ol>", "- One\n  - Sub\n- Two"},
		{"table", "<table><tr><th>Field</th><th>Value</th></tr><tr><td>Email</td><td>set</td></tr></table>", "Field | Value\nEmail | set"},
		{"pre", "<p>Run:</p><pre>a  b\n  c</pre>", "Run:\n\na  b\n  c"},
		{"divs", "<div>One</div><div>Two</div>", "One\nTwo"},
		{"inline spacing", "<p>a<b>b</b> <i>c</i></p>", "ab c"},
		{"empty", "  ", ""},
	} {
		if got := htmlText(c.in); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestTextPartCutsOnParagraphsLinesAndSpaces(t *testing.T) {
	type part struct {
		text string
		more bool
	}
	parts := func(text string, size int) []part {
		var out []part
		for n := 1; n < 20; n++ {
			s, more, err := textPart(text, n, size)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, part{s, more})
			if !more {
				break
			}
		}
		return out
	}
	check := func(name string, got []part, want ...part) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s: got %+v, want %+v", name, got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("%s: got %+v, want %+v", name, got, want)
			}
		}
	}
	check("short", parts("  Short text.  ", 100), part{"Short text.", false})
	check("paragraphs", parts("First para.\nStill first.\n\nSecond para.", 30),
		part{"First para.\nStill first.", true}, part{"Second para.", false})
	check("lines", parts("line one\nline two\nline three", 20),
		part{"line one\nline two", true}, part{"line three", false})
	check("spaces", parts("aaa bbb ccc ddd", 8), part{"aaa bbb", true}, part{"ccc ddd", false})
	check("hard cut", parts("abcdefghij", 4), part{"abcd", true}, part{"efgh", true}, part{"ij", false})
	check("runes", parts("ééé ççç", 4), part{"ééé", true}, part{"ççç", false})
	if s, more, err := textPart("short", 3, 100); err != nil || s != "" || more {
		t.Fatalf("past the end: %q %v %v", s, more, err)
	}
	if _, _, err := textPart("x", 0, 100); err == nil {
		t.Fatal("part 0 is refused")
	}
	long := strings.Repeat("word ", 3000)
	if s, more, _ := textPart(long, 1, 6000); len([]rune(s)) > 6000 || !more {
		t.Fatalf("long: %d %v", len(s), more)
	}
}
