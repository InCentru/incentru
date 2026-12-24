// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package checkup

import "slices"

// Point is one thing to fix, as CompareWith tells it from another: a whole finding, or one item of a
// finding whose items are fixed one by one.
type Point struct {
	Key   string `json:"key"`
	Site  string `json:"site,omitempty"`
	Item  string `json:"item,omitempty"`
	Group string `json:"group"`
}

// Change is what is different from the check-up before.
type Change struct {
	Fixed []Point `json:"fixed,omitempty"`
	New   []Point `json:"new,omitempty"`
}

// Any says something was fixed or is new.
func (c *Change) Any() bool { return c != nil && len(c.Fixed)+len(c.New) > 0 }

// checks names the check that gives each key, for keys that share one: when a certificate that
// runs out soon has run out, nothing was fixed.
var checks = map[string]string{
	"down": "answers", "not_found": "answers", "slow": "answers",
	"cert_bad": "certificate", "cert_soon": "certificate", "cert_ok": "certificate", "no_https": "certificate",
	"http_stays": "http", "http_moves": "http",
	"domain_soon": "domain", "domain_ok": "domain",
	"mail_open": "mail", "mail_part": "mail", "mail_ok": "mail",
	"visible": "hidden", "links_ok": "broken_links",
	"titles_ok": "pages", "hidden_pages": "pages", "no_title": "pages", "no_description": "pages", "mixed": "pages",
	"system_down": "system", "system_ok": "system",
	"wordpress_old": "first_page", "php_old": "first_page",
}

// CheckOf is the check that gives key.
func CheckOf(key string) string {
	if c := checks[key]; c != "" {
		return c
	}
	return key
}

// Mark names a check of a site in Result.Checked.
func Mark(check, site string) string {
	if site == "" {
		return check
	}
	return check + " " + site
}

// oneByOne are the keys whose items are each a thing to fix.
var oneByOne = []string{"broken_links", "no_two_step", "unused_accounts", "left_with_access", "public_files"}

// slot is where a point stands: two points in the same slot are the same thing to fix, maybe
// better or worse than before.
func (p Point) slot() Point {
	c := CheckOf(p.Key)
	if c == "pages" || c == "first_page" {
		c = p.Key
	}
	return Point{Key: c, Site: p.Site, Item: p.Item}
}

// whole says the finding's items can be told apart one by one: all of them are kept.
func (f *Finding) whole() bool {
	return slices.Contains(oneByOne, f.Key) && f.Count > 0 && f.Count == len(f.Items)
}

// points are the things to fix on a page. The keys in lump are taken as one thing each.
func (p *Page) points(lump map[Point]bool) []Point {
	var out []Point
	add := func(x Point) {
		if !slices.ContainsFunc(out, func(y Point) bool { return x.slot() == y.slot() && x.Key == y.Key }) {
			out = append(out, x)
		}
	}
	for i := range p.Findings {
		f := &p.Findings[i]
		if f.Group == Fine {
			continue
		}
		at := Point{Key: f.Key, Site: f.Site, Group: f.Group}
		if !f.whole() || lump[Point{Key: f.Key, Site: f.Site}] {
			add(at)
			continue
		}
		for _, it := range f.Items {
			x := at
			if x.Item = it.URL; x.Item == "" {
				x.Item = it.Title
			}
			add(x)
		}
	}
	for _, x := range p.Open {
		if lump[Point{Key: x.Key, Site: x.Site}] {
			x.Item = ""
		}
		add(x)
	}
	return out
}

// lumps are the findings of the pages that hold more items than are kept, so their items cannot
// be compared.
func lumps(pages ...*Page) map[Point]bool {
	out := map[Point]bool{}
	for _, p := range pages {
		for i := range p.Findings {
			if f := &p.Findings[i]; slices.Contains(oneByOne, f.Key) && !f.whole() {
				out[Point{Key: f.Key, Site: f.Site}] = true
			}
		}
		for _, x := range p.Open {
			if slices.Contains(oneByOne, x.Key) && x.Item == "" {
				out[Point{Key: x.Key, Site: x.Site}] = true
			}
		}
	}
	return out
}

// CompareWith notes on p what changed since before, which may be nil: a thing to fix is fixed
// only when its check was made again and did not find it.
func (p *Page) CompareWith(before *Page) {
	if before == nil {
		return
	}
	p.Before, p.Open = before.ID, nil
	lump := lumps(before, p)
	was, is := before.points(lump), p.points(lump)
	find := func(list []Point, x Point) *Point {
		for i := range list {
			if list[i].slot() == x.slot() {
				return &list[i]
			}
		}
		return nil
	}
	c := &Change{}
	for _, x := range is {
		old := find(was, x)
		if old == nil || old.Key != x.Key && (x.Group == FixNow || old.Group != FixNow) {
			c.New = append(c.New, x)
		}
	}
	for _, x := range was {
		switch {
		case find(is, x) != nil:
		case slices.Contains(p.Checked, Mark(CheckOf(x.Key), x.Site)):
			c.Fixed = append(c.Fixed, x)
		default:
			p.Open = append(p.Open, x)
		}
	}
	p.Change = c
}
