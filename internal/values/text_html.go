// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package values

import (
	"html/template"
	"strconv"
	"strings"
)

// The marks around the place of a value while the HTML is put together. A text cannot have them:
// they are characters nobody can type or see.
const (
	htmlOpen  = "\x02"
	htmlClose = "\x03"
)

// RenderHTML puts together an HTML text with values in it. words are the values, at the places of
// their parts. Each is written as text, whatever stands in it: how it is escaped goes by where it
// stands, such as in a sentence, in an attribute or in a link. A link a value makes can only be a web
// or a mail address. Comments in the HTML are left out.
func RenderHTML(parts []TextPart, words []string) (string, error) {
	var source strings.Builder
	for i, p := range parts {
		if p.Path != nil {
			source.WriteString(htmlOpen + "index . " + strconv.Itoa(i) + htmlClose)
			continue
		}
		if strings.Contains(p.Words, htmlOpen) || strings.Contains(p.Words, htmlClose) {
			return "", errorf("the HTML has a character that cannot be seen")
		}
		source.WriteString(p.Words)
	}
	t, err := template.New("").Delims(htmlOpen, htmlClose).Parse(source.String())
	if err != nil {
		return "", errorf("the HTML cannot be read")
	}
	var out strings.Builder
	if err := t.Execute(&out, words); err != nil {
		return "", errorf("the HTML is not finished: a tag, a quote or a script in it is not closed, or a value stands where it cannot")
	}
	return out.String(), nil
}
