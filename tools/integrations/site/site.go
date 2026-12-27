// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package site builds the marketplace's static web site from its signed index. Only what
// verifies is shown: the index's signature, every release's signature, and the bundle of each
// integration's shown release, all checked against the marketplace keys given. When anything
// fails to verify, no site is written.
package site

import (
	"bytes"
	"context"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/integrations"
	"github.com/InCentru/incentru/internal/marketplace"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/releases"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed assets
var assetFS embed.FS

// Repository is where integrations are submitted.
const Repository = "https://github.com/InCentru/integrations"

// Categories are the labels of contract.Categories.
var Categories = map[string]string{
	"directory":  "Directory",
	"identity":   "Identity",
	"database":   "Databases",
	"helpdesk":   "Help desk",
	"issues":     "Issue tracking",
	"chat":       "Chat",
	"code":       "Code",
	"mail":       "Email",
	"http":       "HTTP APIs",
	"alerts":     "Alerts",
	"monitoring": "Monitoring",
	"assets":     "Assets",
	"hr":         "HR",
	"documents":  "Documents",
	"website":    "Websites",
	"shop":       "Shops",
	"payments":   "Payments",
	"crm":        "CRM",
	"accounting": "Accounting",
	"ai":         "AI",
	"utility":    "Utilities",
}

// reserved are the keys whose page would take the place of one of the site's own.
var reserved = map[string]bool{"about": true, "assets": true, "category": true}

// Data is what the site shows.
type Data struct {
	// IndexURL is where the index was read from.
	IndexURL string
	// Generated is when the index was made, as the index says.
	Generated string
	// Keys are the ids of the keys the index and releases were checked with.
	Keys         []string
	Integrations []*Integration
}

// Integration is one integration's page.
type Integration struct {
	Key, Name, Category, Description, Publisher string
	// Shown is the release the page describes: the newest one the public incentru runs, or the
	// newest when it runs none or every release was withdrawn.
	Shown        *Version
	AllWithdrawn bool
	// Public is the newest public version of incentru, and Installable says that it runs Shown.
	Public      string
	Installable bool
	// Newer is a release newer than Shown that no public incentru runs yet, and Brings its part
	// of the changelog.
	Newer  *Version
	Brings template.HTML
	// Versions are every release, newest first.
	Versions []*Version
	// Logo is a data: URI of the shown release's logo, or empty.
	Logo template.URL
	// Initial stands in for a missing logo.
	Initial   string
	Changelog template.HTML
	// Builtin is true when the public incentru ships a connector with the same key.
	Builtin bool
	// Jobs are what a person can do in the system without an AI tool, and Shared the parts it
	// has in tasks across several systems.
	Jobs, Shared []Job
	// Watches are what incentru can look for in the system.
	Watches []string
	Reports []Report
	// Asks are examples of what to ask an AI tool.
	Asks           []Job
	Connect        Connect
	Reads, Changes []Action
	Classes        []ClassRow
	Kinds          []Pair
	OutsideContent bool
	Controls       []contract.PrivacyControl
	Setup          []string
	Fields         []Field
}

// Version is one release.
type Version struct {
	Version, Date, Bundle, Source string
	Withdrawn                     *marketplace.Withdrawn
	System                        string
	Compat                        []Compat
	// Needs is the oldest public incentru that runs it, or empty when none does.
	Needs string
}

// Soon says that nobody can have the integration yet: it comes with the next incentru.
func (in *Integration) Soon() bool { return !in.AllWithdrawn && !in.Installable && !in.Builtin }

// updated is when the page last had something new.
func (in *Integration) updated() string {
	if in.Newer != nil {
		return in.Newer.Date
	}
	return in.Shown.Date
}

// Compat is one row of a compatibility table.
type Compat struct {
	Target, Tested, Result, Date, Incentru string
	Fails                                  bool
}

// Action is one thing an integration can do.
type Action struct{ Key, Title, Description string }

// ClassRow is the fields of one class and what the model gets of them by default.
type ClassRow struct {
	Class, Label, Rule string
	Fields             []string
}

// Pair is a name and a value.
type Pair struct{ Name, Value string }

// Field is one connection field.
type Field struct {
	Label, Type, Help string
	Required, Secret  bool
}

// Load reads the index from src, verifies it and every release it lists, and downloads the
// bundle of each integration's shown release. public is the newest public version of incentru,
// and runs says what it and the releases before it run.
func Load(ctx context.Context, src *integrations.Source, public string, runs releases.Table) (*Data, error) {
	tmp, err := os.MkdirTemp("", "incentru-site-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	s := *src
	s.CacheDir = tmp
	ix, _, err := s.Index(ctx)
	if err != nil {
		return nil, err
	}
	d := &Data{IndexURL: s.URL, Generated: ix.Generated}
	for id := range s.Keys {
		d.Keys = append(d.Keys, id)
	}
	slices.Sort(d.Keys)
	seen := map[string]bool{}
	for i := range ix.Integrations {
		e := &ix.Integrations[i]
		if !integrations.ValidKey(e.Key) || seen[e.Key] {
			return nil, fmt.Errorf("the index lists the integration %q more than once or under a key that is not valid", e.Key)
		}
		if reserved[e.Key] {
			return nil, fmt.Errorf("the integration key %q names a page of the site", e.Key)
		}
		seen[e.Key] = true
		in, err := load(ctx, &s, e, public, runs)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.Key, err)
		}
		if in != nil {
			d.Integrations = append(d.Integrations, in)
		}
	}
	slices.SortFunc(d.Integrations, func(a, b *Integration) int {
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return strings.Compare(a.Key, b.Key)
	})
	return d, nil
}

// listed is a release as the index lists it, and as the site shows it.
type listed struct {
	ir *marketplace.IndexRelease
	r  *marketplace.Release
	v  *Version
}

func load(ctx context.Context, s *integrations.Source, e *marketplace.IndexEntry, public string, runs releases.Table) (*Integration, error) {
	base, err := url.Parse(s.URL)
	if err != nil {
		return nil, err
	}
	in := &Integration{Key: e.Key, AllWithdrawn: true, Public: public, Builtin: runs.Has(e.Key)}
	// newest is the newest release that is not withdrawn, and shown the newest of those that the
	// public incentru runs.
	var first, newest, shown *listed
	for _, ir := range integrations.Releases(e) {
		sig, err := json.Marshal(ir.Signature)
		if err != nil {
			return nil, err
		}
		r, err := marketplace.VerifyRelease(ir.Release, sig, s.Keys)
		if err != nil {
			return nil, fmt.Errorf("release %s: %w", ir.Version, err)
		}
		if r.Key != e.Key || r.Version != ir.Version {
			return nil, fmt.Errorf("the release listed as %s is %s %s", ir.Version, r.Key, r.Version)
		}
		l := &listed{&ir, r, version(r, &ir, base)}
		l.v.Needs, _ = runs.Since(r)
		in.Versions = append(in.Versions, l.v)
		if first == nil {
			first = l
		}
		if ir.Withdrawn != nil {
			continue
		}
		in.AllWithdrawn = false
		if newest == nil {
			newest = l
		}
		if shown == nil && l.v.Needs != "" {
			shown = l
		}
	}
	if first == nil {
		return nil, nil
	}
	in.Installable = shown != nil
	switch {
	case shown == nil && newest == nil:
		shown = first
	case shown == nil:
		shown = newest
	case shown != newest:
		in.Newer = newest.v
	}
	in.Shown = shown.v
	shownRel := shown.r
	in.Name, in.Category, in.Description, in.Publisher = shownRel.Name, shownRel.Category, shownRel.Description, shownRel.Publisher
	if in.Name == "" {
		in.Name = in.Key
	}
	if _, ok := Categories[in.Category]; !ok {
		// The site has a page only for the categories it knows.
		in.Category = ""
	}
	fsys, err := s.Bundle(ctx, shown.ir, shownRel)
	if err != nil {
		return nil, err
	}
	m, err := contract.Load(fsys, ".")
	if err != nil {
		return nil, err
	}
	describe(in, m)
	in.Logo = logo(fsys, m)
	in.Initial = strings.ToUpper(string([]rune(in.Name)[:1]))
	if in.Newer != nil {
		// The changelog of the newest release also tells what is coming.
		if fsys, err = s.Bundle(ctx, newest.ir, newest.r); err != nil {
			return nil, err
		}
	}
	if b, err := fs.ReadFile(fsys, "CHANGELOG.md"); err == nil {
		text := sayNeeded(string(b), runs)
		in.Changelog = Markdown(text)
		if in.Newer != nil {
			in.Brings = Markdown(since(text, in.Shown.Version))
		}
	}
	return in, nil
}

func version(r *marketplace.Release, ir *marketplace.IndexRelease, base *url.URL) *Version {
	v := &Version{Version: r.Version, Date: day(r.Released), Withdrawn: ir.Withdrawn, System: r.Compatibility.System}
	if ref, err := url.Parse(ir.URL); err == nil {
		if u := base.ResolveReference(ref); u.Scheme == "https" || u.Scheme == "http" {
			v.Bundle = u.String()
		}
	}
	if strings.HasPrefix(r.Source.Repository, "https://") && r.Source.Tag != "" {
		v.Source = r.Source.Repository + "/tree/" + r.Source.Tag
	}
	for _, res := range r.Compatibility.Results {
		c := Compat{Date: res.Date, Incentru: res.Incentru, Result: "works"}
		switch {
		case res.SystemVersion != "":
			c.Target = strings.TrimSpace(r.Compatibility.System + " " + res.SystemVersion)
		case res.API != "":
			c.Target = "API " + res.API
		default:
			c.Target = r.Compatibility.System
		}
		c.Tested = "fixtures from the API documentation"
		if res.Mode == "live" {
			c.Tested = "live system"
		}
		if res.Result != "pass" {
			c.Fails = true
			c.Result = "fails"
			if res.Expected == "fail" {
				c.Result = "known failure"
			}
		}
		v.Compat = append(v.Compat, c)
	}
	return v
}

// day is the date part of an RFC 3339 time.
func day(t string) string {
	if len(t) >= 10 {
		return t[:10]
	}
	return t
}

var classLabels = map[string]string{
	contract.ClassCredential:     "Secrets",
	contract.ClassPersonal:       "About a person",
	contract.ClassIdentifier:     "Identifiers",
	contract.ClassText:           "Free text",
	contract.ClassOrganisational: "Identify nobody",
}

var ruleLabels = map[string]string{
	masking.Never:   "never leaves this machine",
	masking.Standin: "replaced by a placeholder",
	masking.Hints:   "replaced by a placeholder, with facts that name nobody",
	masking.Real:    "sent as it is",
}

// describe fills in what the module says it does and reads.
func describe(in *Integration, m *contract.Module) {
	for _, k := range m.ActionKeys() {
		a := m.Actions[k]
		act := Action{Key: k, Title: a.Title, Description: a.Description}
		if act.Title == "" {
			act.Title = k
		}
		if a.ReadOnly {
			in.Reads = append(in.Reads, act)
		} else {
			in.Changes = append(in.Changes, act)
		}
	}
	in.Jobs, in.Shared, in.Reports = jobs(m), shared(m), reports(m)
	in.Asks, in.Connect = asks(m, in.Name), connect(m)
	for _, w := range m.Watches {
		in.Watches = append(in.Watches, w.Title)
	}
	byClass := map[string][]string{}
	for f, c := range m.FieldClasses() {
		byClass[c] = append(byClass[c], f)
	}
	for _, c := range contract.Classes {
		if len(byClass[c]) == 0 {
			continue
		}
		slices.Sort(byClass[c])
		in.Classes = append(in.Classes, ClassRow{Class: c, Label: classLabels[c],
			Rule: ruleLabels[masking.DefaultRule(masking.Class(c))], Fields: byClass[c]})
	}
	for f, k := range m.Privacy.Kinds {
		in.Kinds = append(in.Kinds, Pair{f, k})
	}
	slices.SortFunc(in.Kinds, func(a, b Pair) int { return strings.Compare(a.Name, b.Name) })
	in.OutsideContent = m.Privacy.OutsideContent
	in.Controls = m.Privacy.Controls
	in.Setup = m.Connection.Setup
	for _, f := range m.Connection.Fields {
		label := f.Label
		if label == "" {
			label = f.Key
		}
		typ := f.Type
		if typ == "" {
			typ = "string"
		}
		in.Fields = append(in.Fields, Field{Label: label, Type: typ, Help: f.Help, Required: f.Required, Secret: f.Secret})
	}
}

// logo is the module's logo as a data: URI, when it is an SVG or PNG file no larger than a
// module may have. A logo is only ever shown inline in an <img>, never served as a file of its
// own, so an SVG cannot run as a page of the site.
func logo(fsys fs.FS, m *contract.Module) template.URL {
	p, ok := contract.LocalPath(m.Logo)
	if !ok {
		return ""
	}
	var mime string
	switch strings.ToLower(path.Ext(p)) {
	case ".svg":
		mime = "image/svg+xml"
	case ".png":
		mime = "image/png"
	default:
		return ""
	}
	b, err := fs.ReadFile(fsys, p)
	if err != nil || len(b) == 0 || len(b) > connector.MaxLogo {
		return ""
	}
	if mime == "image/png" && !bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")) {
		return ""
	}
	return template.URL("data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b))
}

// CategoryLabel is the label of category c.
func CategoryLabel(c string) string {
	if l, ok := Categories[c]; ok {
		return l
	}
	return c
}

// Write renders the site into dir out, replacing what is there only once every page is
// written. base is the address the site is served at. The same data gives the same bytes.
func Write(d *Data, out, base string) (pages int, err error) {
	base = strings.TrimRight(base, "/")
	parent := filepath.Dir(filepath.Clean(out))
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return 0, err
	}
	tmp, err := os.MkdirTemp(parent, ".site-")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(tmp)
	r, err := newRenderer(d, base, tmp)
	if err != nil {
		return 0, err
	}
	if err := r.all(); err != nil {
		return 0, err
	}
	if err := os.Chmod(tmp, 0o755); err != nil {
		return 0, err
	}
	old := tmp + ".old"
	if err := os.Rename(out, old); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return 0, err
	}
	if err := os.Rename(tmp, out); err != nil {
		_ = os.Rename(old, out)
		return 0, err
	}
	_ = os.RemoveAll(old)
	return len(r.pages), nil
}
