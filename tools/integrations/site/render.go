// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package site

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"html/template"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// csp is every page's content security policy: the site loads nothing from elsewhere and runs
// only its own script.
const csp = "default-src 'self'; img-src 'self' data:; script-src 'self'; style-src 'self'; font-src 'self'; " +
	"base-uri 'none'; form-action 'none'; object-src 'none'"

// page is what a template is given.
type page struct {
	Title, Description, Path, Canonical, CSP string
	Site                                     *Data
	// Category is the category a category page lists.
	Category string
	// Shown are the integrations a list shows.
	Shown       []*Integration
	Integration *Integration
	Categories  []Pair
	NotFound    bool
}

type entry struct{ path, lastmod string }

type renderer struct {
	d          *Data
	base, dir  string
	tpl        map[string]*template.Template
	categories []Pair
	pages      []entry
}

var funcs = template.FuncMap{
	"category": CategoryLabel,
	"join":     strings.Join,
}

func newRenderer(d *Data, base, dir string) (*renderer, error) {
	r := &renderer{d: d, base: base, dir: dir, tpl: map[string]*template.Template{}}
	layout, err := template.New("layout.html").Funcs(funcs).ParseFS(templateFS, "templates/layout.html")
	if err != nil {
		return nil, err
	}
	for _, name := range []string{"home", "integration", "about"} {
		t, err := template.Must(layout.Clone()).ParseFS(templateFS, "templates/"+name+".html")
		if err != nil {
			return nil, err
		}
		r.tpl[name] = t
	}
	used := map[string]bool{}
	for _, in := range d.Integrations {
		used[in.Category] = true
	}
	for c := range used {
		if _, ok := Categories[c]; ok {
			r.categories = append(r.categories, Pair{c, Categories[c]})
		}
	}
	slices.SortFunc(r.categories, func(a, b Pair) int { return strings.Compare(a.Value, b.Value) })
	return r, nil
}

func (r *renderer) all() error {
	gen := day(r.d.Generated)
	if err := r.render("home", "/", gen, page{Title: "incentru integrations",
		Description: "Integrations for incentru, tested against real systems and signed by InCentru.",
		Shown:       r.d.Integrations}); err != nil {
		return err
	}
	for _, c := range r.categories {
		var shown []*Integration
		for _, in := range r.d.Integrations {
			if in.Category == c.Name {
				shown = append(shown, in)
			}
		}
		if err := r.render("home", "/category/"+c.Name+"/", gen, page{Title: c.Value + " integrations for incentru",
			Description: c.Value + " integrations for incentru, tested against real systems and signed by InCentru.",
			Category:    c.Name, Shown: shown}); err != nil {
			return err
		}
	}
	for _, in := range r.d.Integrations {
		desc := in.Description
		if desc == "" {
			desc = in.Name + " integration for incentru."
		}
		if err := r.render("integration", "/"+in.Key+"/", in.Shown.Date, page{Title: in.Name + " integration for incentru",
			Description: desc, Integration: in}); err != nil {
			return err
		}
	}
	if err := r.render("about", "/about/", gen, page{Title: "How integrations are verified and published",
		Description: "What the Verified by InCentru mark means, how to submit an integration and how a version is withdrawn."}); err != nil {
		return err
	}
	if err := r.render("home", "/404.html", "", page{Title: "Page not found", Description: "This page does not exist.",
		NotFound: true}); err != nil {
		return err
	}
	if err := r.sitemap(); err != nil {
		return err
	}
	robots := "User-agent: *\nAllow: /\n\nSitemap: " + r.base + "/sitemap.xml\n"
	if err := r.file("robots.txt", []byte(robots)); err != nil {
		return err
	}
	return fs.WalkDir(assetFS, "assets", func(p string, de fs.DirEntry, err error) error {
		if err != nil || de.IsDir() {
			return err
		}
		b, err := fs.ReadFile(assetFS, p)
		if err != nil {
			return err
		}
		return r.file(p, b)
	})
}

// render writes the page at path p (a directory, ending in /, or a file) with template name,
// and lists it in the sitemap unless it is the not-found page.
func (r *renderer) render(name, p, lastmod string, pg page) error {
	pg.Path, pg.Canonical, pg.CSP, pg.Site, pg.Categories = p, r.base+p, csp, r.d, r.categories
	var buf bytes.Buffer
	if err := r.tpl[name].ExecuteTemplate(&buf, "layout.html", pg); err != nil {
		return fmt.Errorf("%s: %w", p, err)
	}
	file := strings.TrimPrefix(p, "/")
	if file == "" || strings.HasSuffix(file, "/") {
		file += "index.html"
	}
	if !pg.NotFound {
		r.pages = append(r.pages, entry{p, lastmod})
	}
	return r.file(file, buf.Bytes())
}

func (r *renderer) file(name string, b []byte) error {
	p := filepath.Join(r.dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o644)
}

func (r *renderer) sitemap() error {
	type u struct {
		Loc     string `xml:"loc"`
		LastMod string `xml:"lastmod,omitempty"`
	}
	set := struct {
		XMLName xml.Name `xml:"urlset"`
		NS      string   `xml:"xmlns,attr"`
		URLs    []u      `xml:"url"`
	}{NS: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	for _, e := range r.pages {
		set.URLs = append(set.URLs, u{r.base + e.path, e.lastmod})
	}
	b, err := xml.MarshalIndent(set, "", "  ")
	if err != nil {
		return err
	}
	return r.file("sitemap.xml", append([]byte(xml.Header), append(b, '\n')...))
}
