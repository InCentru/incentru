// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"bytes"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

// pageFacts are what a page says about itself.
type pageFacts struct {
	Title       string
	Description string
	// NoIndex says it asks search engines not to show it.
	NoIndex bool
	// Generator is what made it, such as "WordPress 6.9".
	Generator string
	// Unprotected are the http addresses an https page loads or sends a form to. Plain links to
	// other pages are not among them.
	Unprotected []string
}

// readPage reads a page's facts from its answer and its text.
func readPage(resp *http.Response, body []byte) pageFacts {
	var f pageFacts
	for _, v := range resp.Header.Values("X-Robots-Tag") {
		f.NoIndex = f.NoIndex || robotsTagHides(v)
	}
	base := resp.Request.URL
	secure := base.Scheme == "https"
	load := func(ref string) {
		u, err := base.Parse(strings.TrimSpace(ref))
		if secure && ref != "" && err == nil && u.Scheme == "http" {
			f.Unprotected = append(f.Unprotected, u.String())
		}
	}
	z := html.NewTokenizer(bytes.NewReader(body))
	drawing := 0
	for {
		switch tt := z.Next(); tt {
		case html.ErrorToken:
			return f
		case html.EndTagToken:
			if name, _ := z.TagName(); string(name) == "svg" && drawing > 0 {
				drawing--
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			t := z.Token()
			a := map[string]string{}
			for _, x := range t.Attr {
				if _, ok := a[x.Key]; !ok {
					a[x.Key] = x.Val
				}
			}
			switch t.Data {
			case "svg":
				if tt == html.StartTagToken {
					drawing++
				}
			case "title":
				// A drawing in the page has titles of its own.
				if drawing == 0 && f.Title == "" && tt == html.StartTagToken && z.Next() == html.TextToken {
					f.Title = strings.TrimSpace(string(z.Text()))
				}
			case "base":
				if b, err := base.Parse(a["href"]); err == nil && a["href"] != "" {
					base = b
				}
			case "meta":
				content := strings.TrimSpace(a["content"])
				switch strings.ToLower(a["name"]) {
				case "description":
					if f.Description == "" {
						f.Description = content
					}
				case "robots", "googlebot":
					f.NoIndex = f.NoIndex || hidesPage(content)
				case "generator":
					if f.Generator == "" || strings.HasPrefix(content, "WordPress ") {
						f.Generator = content
					}
				}
			case "script", "img", "iframe", "audio", "video", "source", "embed":
				load(a["src"])
			case "object":
				load(a["data"])
			case "form":
				load(a["action"])
			case "link":
				if strings.Contains(strings.ToLower(a["rel"]), "stylesheet") {
					load(a["href"])
				}
			}
		}
	}
}

// hidesPage says a list of robots directives asks search engines not to show the page.
func hidesPage(directives string) bool {
	for _, d := range strings.Split(strings.ToLower(directives), ",") {
		if d = strings.TrimSpace(d); d == "noindex" || d == "none" {
			return true
		}
	}
	return false
}

// robotsTagHides reads an X-Robots-Tag header, whose directives may be for one search engine
// only: "googlebot: noindex".
func robotsTagHides(v string) bool {
	if agent, rest, ok := strings.Cut(v, ":"); ok {
		switch agent = strings.ToLower(strings.TrimSpace(agent)); {
		case agent == "googlebot":
			return hidesPage(rest)
		case !strings.ContainsAny(agent, ", ") && !strings.HasPrefix(agent, "max-") && agent != "unavailable_after":
			return false
		}
	}
	return hidesPage(v)
}

// pagePath is a page's address as people tell it from the site's other pages.
func pagePath(u *url.URL) string {
	p := u.EscapedPath()
	if p == "" {
		p = "/"
	}
	if u.RawQuery != "" {
		p += "?" + u.RawQuery
	}
	return p
}
