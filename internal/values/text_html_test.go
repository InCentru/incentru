// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package values

import (
	"strings"
	"testing"
)

func TestAValueInHTMLIsText(t *testing.T) {
	for _, c := range []struct{ html, value, want string }{
		{"<p>Hello {item.x}</p>", "<b>Ada</b> & co", "<p>Hello &lt;b&gt;Ada&lt;/b&gt; &amp; co</p>"},
		{`<a title="{item.x}">y</a>`, `" onclick="z`, `<a title="&#34; onclick=&#34;z">y</a>`},
		{`<a href="{item.x}">y</a>`, "javascript:alert(1)", `<a href="#ZgotmplZ">y</a>`},
		{`<a href="{item.x}">y</a>`, "https://example.org/a?b=c", `<a href="https://example.org/a?b=c">y</a>`},
		{`<script>var x = {item.x}</script>`, `"</script><b>`, `<script>var x = "\"\u003c/script\u003e\u003cb\u003e"</script>`},
		{"<style>p {{ color: red }}</style>{item.x}", "{{index . 0}}", "<style>p { color: red }</style>{{index . 0}}"},
		{"{{{{ not code }}}} {item.x}", "a", "{{ not code }} a"},
	} {
		parts, err := ParseTextUpTo(c.html, 1000)
		if err != nil {
			t.Fatal(err)
		}
		words := make([]string, len(parts))
		for i, p := range parts {
			if p.Path != nil {
				words[i] = c.value
			}
		}
		if got, err := RenderHTML(parts, words); err != nil || got != c.want {
			t.Errorf("%s with %q is %q, %v; want %q", c.html, c.value, got, err, c.want)
		}
	}
}

func TestBrokenHTMLIsRefused(t *testing.T) {
	for _, html := range []string{`<a href="x`, `<p {item.x`, `<script>var x = "a`} {
		if out, err := RenderHTML([]TextPart{{Words: html}}, []string{""}); err == nil {
			t.Errorf("%s gives %q", html, out)
		}
	}
	if _, err := RenderHTML([]TextPart{{Words: htmlOpen + "index . 0" + htmlClose}}, []string{"a"}); err == nil {
		t.Error("a text can hold the marks around a value")
	}
	if _, err := ParseTextUpTo(strings.Repeat("a", 11), 10); err == nil {
		t.Error("a text is longer than it may be")
	}
}
