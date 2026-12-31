// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/agent"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/copies"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/tasks"
)

// maxCopyHits is the most hits of each kind a copy of a search holds.
const maxCopyHits = 1000

// connSchemas gives each connection's classes from its own schemas.
type connSchemas map[string]masking.Schemas

func (c connSchemas) Classes(conn string) map[string]masking.Classed {
	if s := c[conn]; s != nil {
		return s.Classes(conn)
	}
	return nil
}

// copyState is what making a copy needs: the masking an AI tool gets on this computer, the
// connections by name, the people the index knows and the store of copies.
type copyState struct {
	settings masking.Settings
	conns    map[string]string // connection name → id
	words    []copies.Word
	store    *copies.Store
}

func (o *nodeOps) copyState(withPeople bool) (*copyState, error) {
	if !hasLocalKey(o.directory) {
		return nil, client.Problemf(http.StatusConflict, "Set up incentru first.")
	}
	return o.textState(withPeople)
}

// textState is copyState for a text, which needs no system and no finished setup: the local key
// is made when there is none yet.
func (o *nodeOps) textState(withPeople bool) (*copyState, error) {
	store, data, err := o.open()
	if err != nil {
		return nil, err
	}
	env, err := store.Key()
	if err != nil {
		return nil, err
	}
	settings, err := maskingHere(o.directory, o.locksFile, o.getenv, data)
	if err != nil {
		return nil, err
	}
	// A thing's title is written by people: it is free text, with the names in it replaced.
	settings.Text["title"] = true
	cs := &copyState{conns: map[string]string{}, store: copies.NewStore(o.directory, env)}
	for _, c := range data.Connections {
		cs.conns[c.Name] = c.ID
	}
	cs.settings = settings
	if withPeople {
		cs.words = copies.OwnWords(data)
		if c, err := o.index(); err == nil && c != nil {
			cs.words = append(cs.words, copies.KnownPeople(c.Store)...)
		}
	}
	return cs, nil
}

// maskingHere are the privacy settings AI tools get values by on this machine, with the classes of the
// fields of its connections.
func maskingHere(directory, locksFile string, getenv func(string) string, data local.Data) (masking.Settings, error) {
	inForce, registry, err := nodeLocks(directory, locksFile, getenv)
	if err != nil {
		return masking.Settings{}, err
	}
	m, err := mcpMasking(directory, data)
	if err != nil {
		return masking.Settings{}, err
	}
	settings := masking.Default(inForce.MaskingFloor)
	if m != nil {
		settings = masking.From(m, inForce.MaskingFloor)
	}
	per := connSchemas{}
	for _, c := range data.Connections {
		per[c.ID] = agent.PreviewSchemas(directory, registry, c.ID, c.Connector, connectionSchema(c))
	}
	settings.Schemas = per
	return settings, nil
}

// made is a copy made of a source, before it is saved.
type made struct {
	copy   *copies.Copy
	masker *copies.Masker
	// what names the copy in its file name: person, search, list or a thing's kind.
	what string
}

// makeCopy builds the copy of src, with a new table.
func (o *nodeOps) makeCopy(ctx context.Context, cs *copyState, src client.CopySource) (*made, error) {
	m := copies.NewMasker(cs.settings, copies.NewScanner(cs.words))
	m.Yes, m.No = i18n.Tc(ctx, "yes"), i18n.Tc(ctx, "no")
	source, _ := json.Marshal(src)
	c := &copies.Copy{Kind: copies.KindPage, Source: source}
	out := &made{copy: c, masker: m}
	var err error
	switch {
	case src.Report != "":
		return o.reportCopy(ctx, cs, src, source)
	case src.Person != "":
		out.what = i18n.Tc(ctx, "person")
		err = o.personCopy(ctx, cs, m, c, src.Person)
	case src.Thing != "":
		out.what, err = o.thingCopy(ctx, cs, m, c, src.Thing)
	case src.Review != "" || src.Access != nil:
		out.what, err = o.accessCopy(ctx, m, c, src)
	case src.CheckUp != "":
		out.what, err = o.checkUpCopy(ctx, m, c, src.CheckUp)
	case src.Find != nil:
		out.what = i18n.Tc(ctx, "search")
		c.Kind = copies.KindList
		err = o.findCopy(ctx, cs, m, c, *src.Find)
	default:
		return nil, client.Problemf(http.StatusBadRequest, "Say what to make a copy of.")
	}
	if err != nil {
		return nil, err
	}
	c.Table = m.Map()
	c.Replaced = c.Sheet.Replaced()
	return out, nil
}

// reportCopy is a copy of a report's page, while its plan is kept: each section's figures in
// the period and the period before, and its lists, with people's details replaced.
func (o *nodeOps) reportCopy(ctx context.Context, cs *copyState, src client.CopySource, source []byte) (*made, error) {
	e, err := o.taskEngine()
	if err != nil {
		return nil, err
	}
	page, err := e.ReportOf(ctx, src.Report)
	if errors.Is(err, tasks.ErrNotFound) {
		return nil, client.Problemf(http.StatusNotFound, "This report is too old, make it again.")
	}
	if err != nil {
		return nil, err
	}
	_, c := page.Masked(i18n.From(ctx), cs.words, time.Now())
	c.Source = source
	return &made{copy: c, what: i18n.Tc(ctx, "report")}, nil
}

var notWord = regexp.MustCompile(`[^\p{L}\p{N}]+`)

// factKey is the field name a fact's label is masked under.
func factKey(label string) string {
	return strings.Trim(notWord.ReplaceAllString(strings.ToLower(label), "_"), "_")
}

// columns gathers the fields of records in order: the fixed ones first, then the others as they
// come.
type columns struct {
	keys   []string
	labels map[string]string
}

func (c *columns) add(key, label string) {
	if c.labels == nil {
		c.labels = map[string]string{}
	}
	if _, ok := c.labels[key]; !ok {
		c.keys = append(c.keys, key)
		c.labels[key] = label
	}
}

func (c *columns) section(title string, rows []map[string]string) copies.Section {
	sec := copies.Section{Title: title, Rows: [][]string{}}
	for _, k := range c.keys {
		sec.Columns = append(sec.Columns, c.labels[k])
	}
	for _, r := range rows {
		row := make([]string, len(c.keys))
		for i, k := range c.keys {
			row[i] = r[k]
		}
		sec.Rows = append(sec.Rows, row)
	}
	return sec
}

func when(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format("2006-01-02 15:04")
}

func (o *nodeOps) personCopy(ctx context.Context, cs *copyState, m *copies.Masker, c *copies.Copy, id string) error {
	v, err := o.person(ctx, id, maxPageItems)
	if err != nil {
		return err
	}
	c.Title = cmp.Or(v.Name, v.Email, v.ID)
	kind := "name"
	if strings.Contains(c.Title, "@") {
		kind = "email"
	}
	c.Sheet = &copies.Sheet{Title: m.Table.Token(c.Title, kind)}
	var cols columns
	cols.add("system", i18n.Tc(ctx, "System"))
	for _, f := range accountFields(ctx) {
		cols.add(f[0], f[1])
	}
	var rows []map[string]string
	for _, a := range v.Accounts {
		rec := map[string]any{"id": a.ID, "name": a.Name, "email": a.Email, "login": a.Login, "groups": strs(a.Groups), "roles": strs(a.Roles), "last_sign_in": when(a.LastSignIn)}
		if a.On != nil {
			rec["off"] = !*a.On
		}
		for k, v := range map[string]*bool{"admin": a.Admin, "two_step": a.TwoStep} {
			if v != nil {
				rec[k] = *v
			}
		}
		for _, f := range a.Facts {
			k := factKey(f.Label)
			if _, taken := rec[k]; k == "" || taken {
				continue
			}
			rec[k] = f.Value
			cols.add(k, f.Label)
		}
		row := m.Record(rec, cs.conns[a.System])
		row["system"] = a.System
		rows = append(rows, row)
	}
	c.Sheet.Sections = append(c.Sheet.Sections, cols.section(i18n.Tc(ctx, "Accounts"), rows))
	if lately := latelySection(ctx, m, v.Noticed); lately != nil {
		c.Sheet.Sections = append(c.Sheet.Sections, *lately)
	}
	return nil
}

// accountFields are the fields of an account in a copy, with their labels.
func accountFields(ctx context.Context) [][2]string {
	return [][2]string{
		{"id", i18n.Tc(ctx, "ID")}, {"name", i18n.Tc(ctx, "Name")}, {"email", i18n.Tc(ctx, "Email address")},
		{"login", i18n.Tc(ctx, "Login")}, {"off", i18n.Tc(ctx, "Turned off")}, {"admin", i18n.Tc(ctx, "Administrator")},
		{"groups", i18n.Tc(ctx, "Groups")}, {"roles", i18n.Tc(ctx, "Roles")},
		{"two_step", i18n.Tc(ctx, "Two-step sign-in")}, {"last_sign_in", i18n.Tc(ctx, "Last sign-in")},
	}
}

func strs(s []string) []any {
	out := make([]any, len(s))
	for i, v := range s {
		out[i] = v
	}
	return out
}

func latelySection(ctx context.Context, m *copies.Masker, noticed []client.Noticed) *copies.Section {
	if len(noticed) == 0 {
		return nil
	}
	sec := copies.Section{Title: i18n.Tc(ctx, "Lately"),
		Columns: []string{i18n.Tc(ctx, "When"), i18n.Tc(ctx, "System"), i18n.Tc(ctx, "What happened")}}
	for _, n := range noticed {
		sec.Rows = append(sec.Rows, []string{when(n.Time), n.System, m.Text(n.Words)})
	}
	return &sec
}

func (o *nodeOps) thingCopy(ctx context.Context, cs *copyState, m *copies.Masker, c *copies.Copy, ref string) (string, error) {
	v, err := o.thing(ctx, ref, maxPageItems)
	if err != nil {
		return "", err
	}
	conn := cs.conns[v.System]
	c.Title = cmp.Or(v.Title, v.ID)
	rec := map[string]any{"kind": v.Label, "id": v.ID, "title": v.Title, "state": v.State,
		"created": when(v.Created), "updated": when(v.Updated), "url": v.URL}
	if v.Kind == index.KindGroup {
		rec["name"], rec["email"] = v.Title, v.Detail
		delete(rec, "title")
	}
	fields := [][2]string{{"kind", i18n.Tc(ctx, "Kind")}, {"id", i18n.Tc(ctx, "ID")}, {"title", i18n.Tc(ctx, "Name or title")},
		{"name", i18n.Tc(ctx, "Name")}, {"email", i18n.Tc(ctx, "Email address")}, {"state", i18n.Tc(ctx, "State")},
		{"created", i18n.Tc(ctx, "Created")}, {"updated", i18n.Tc(ctx, "Updated")}, {"url", i18n.Tc(ctx, "Link")}}
	for _, f := range v.Facts {
		k := factKey(f.Label)
		if _, taken := rec[k]; k == "" || taken {
			continue
		}
		rec[k] = f.Value
		fields = append(fields, [2]string{k, f.Label})
	}
	cells := m.Record(rec, conn)
	title := cmp.Or(cells["title"], cells["name"], cells["id"])
	c.Sheet = &copies.Sheet{Title: strings.TrimSpace(v.Label + " " + title)}
	details := copies.Section{Title: i18n.Tc(ctx, "Details"), Columns: []string{i18n.Tc(ctx, "Field"), i18n.Tc(ctx, "Value")}}
	for _, f := range fields {
		if _, ok := rec[f[0]]; !ok || cells[f[0]] == "" {
			continue
		}
		details.Rows = append(details.Rows, []string{f[1], cells[f[0]]})
	}
	c.Sheet.Sections = append(c.Sheet.Sections, details)
	linked := copies.Section{Title: i18n.Tc(ctx, "Linked"), Columns: []string{i18n.Tc(ctx, "Kind"), i18n.Tc(ctx, "Name or title")}}
	for _, l := range v.Links {
		for _, it := range l.Items {
			title := m.Text(it.Title)
			if it.Kind == index.KindPerson {
				title = m.Table.Token(it.Title, "name")
			}
			linked.Rows = append(linked.Rows, []string{l.Label, title})
		}
		for _, val := range l.Values {
			linked.Rows = append(linked.Rows, []string{l.Label, m.Text(val)})
		}
	}
	if len(linked.Rows) > 0 {
		c.Sheet.Sections = append(c.Sheet.Sections, linked)
	}
	if lately := latelySection(ctx, m, v.Noticed); lately != nil {
		c.Sheet.Sections = append(c.Sheet.Sections, *lately)
	}
	return cmp.Or(v.Label, v.Kind), nil
}

func (o *nodeOps) findCopy(ctx context.Context, cs *copyState, m *copies.Masker, c *copies.Copy, f client.CopyFind) error {
	if strings.TrimSpace(f.Q) == "" && len(f.Systems) == 0 && len(f.People) == 0 {
		return client.Problemf(http.StatusBadRequest, "Search for something first.")
	}
	s, registry, err := o.searcher(ctx)
	if err != nil {
		return err
	}
	c.Title = cmp.Or(strings.TrimSpace(f.Q), strings.Join(f.Systems, ", "))
	title := i18n.Tc(ctx, "Search: %s", m.Text(c.Title))
	if len(f.People) > 0 {
		c.Title = i18n.Tc(ctx, "People you chose")
		title = c.Title
	}
	c.Sheet = &copies.Sheet{Title: title}
	if s == nil {
		return nil
	}
	var groups []index.ResultGroup
	if len(f.People) > 0 {
		chosen := index.ResultGroup{Key: index.KindPerson, Kind: index.KindPerson}
		for _, id := range f.People[:min(len(f.People), maxCopyHits)] {
			if p := s.People.ByID[id]; p != nil {
				chosen.Hits = append(chosen.Hits, index.Hit{Kind: index.KindPerson, Person: p})
			}
		}
		groups = append(groups, chosen)
	} else {
		groups = s.Search(f.Q, index.Options{Kinds: f.Kinds, Systems: f.Systems, List: true, Limit: maxCopyHits, SplitOther: true, Words: findWords(ctx, registry)})
	}
	sys := i18n.Tc(ctx, "System")
	for _, g := range groups {
		var cols columns
		cols.add("system", sys)
		var rows []map[string]string
		add := func(rec map[string]any, snap *index.Snapshot) {
			row := m.Record(rec, snap.Conn)
			row["system"] = snap.ConnName
			rows = append(rows, row)
		}
		for _, h := range g.Hits {
			switch {
			case h.Person != nil:
				for _, k := range []string{"name", "email", "login", "off", "admin", "groups"} {
					for _, f := range accountFields(ctx) {
						if f[0] == k {
							cols.add(f[0], f[1])
						}
					}
				}
				for _, r := range h.Person.Accounts {
					a := r.Account
					rec := map[string]any{"name": a.Name, "email": a.Email, "login": a.Login, "groups": strs(s.People.AccountGroups(r))}
					if on := a.On(); on != nil {
						rec["off"] = !*on
					}
					if admin := a.AdminFlag(); admin != nil {
						rec["admin"] = *admin
					}
					add(rec, r.Snap)
				}
			case h.Group != nil:
				cols.add("id", i18n.Tc(ctx, "ID"))
				cols.add("name", i18n.Tc(ctx, "Name"))
				cols.add("email", i18n.Tc(ctx, "Email address"))
				add(map[string]any{"id": h.Group.ID, "name": h.Group.Name, "email": h.Group.Email}, h.Snap)
			case h.Record != nil:
				cols.add("id", i18n.Tc(ctx, "ID"))
				cols.add("title", i18n.Tc(ctx, "Name or title"))
				cols.add("state", i18n.Tc(ctx, "State"))
				r := h.Record
				add(map[string]any{"id": r.ID, "title": r.Title, "state": r.State}, h.Snap)
			}
		}
		var snap *index.Snapshot
		if len(g.Hits) > 0 {
			snap = g.Hits[0].Snap
		}
		c.Sheet.Sections = append(c.Sheet.Sections, cols.section(kindLabel(ctx, registry, snap, g.Kind), rows))
	}
	return nil
}

// counts says how many details of each kind a copy replaces, in words.
func counts(ctx context.Context, replaced map[string]int, texts int) []client.CopyCount {
	out := []client.CopyCount{}
	for _, k := range []string{"name", "email", "phone", "id", "group", "value", "text"} {
		n := replaced[k]
		if n == 0 {
			continue
		}
		var words string
		switch k {
		case "name":
			words = i18n.Nc(ctx, n, "%d name", "%d names", n)
		case "email":
			words = i18n.Nc(ctx, n, "%d email address", "%d email addresses", n)
		case "phone":
			words = i18n.Nc(ctx, n, "%d phone number", "%d phone numbers", n)
		case "id":
			words = i18n.Nc(ctx, n, "%d login or number", "%d logins or numbers", n)
		case "group":
			words = i18n.Nc(ctx, n, "%d group", "%d groups", n)
		case "value":
			words = i18n.Nc(ctx, n, "%d other detail", "%d other details", n)
		case "text":
			words = i18n.Nc(ctx, n, "%d text left out whole", "%d texts left out whole", n)
		}
		out = append(out, client.CopyCount{Kind: k, Count: n, Words: words})
	}
	if texts > 0 {
		out = append(out, client.CopyCount{Kind: "texts", Count: texts,
			Words: i18n.Nc(ctx, texts, "%d text, with the names in it replaced", "%d texts, with the names in them replaced", texts)})
	}
	return out
}

// labels returns the column labels of the fields named.
func fieldLabels(ctx context.Context, fields []string) []string {
	known := map[string]string{"system": i18n.Tc(ctx, "System"), "kind": i18n.Tc(ctx, "Kind"), "title": i18n.Tc(ctx, "Name or title"),
		"state": i18n.Tc(ctx, "State"), "created": i18n.Tc(ctx, "Created"), "updated": i18n.Tc(ctx, "Updated"),
		"url": i18n.Tc(ctx, "Link")}
	for _, f := range accountFields(ctx) {
		known[f[0]] = f[1]
	}
	out := []string{}
	for _, f := range fields {
		label := known[f]
		if label == "" {
			label = strings.ReplaceAll(f, "_", " ")
			label = strings.ToUpper(label[:1]) + label[1:]
		}
		if !slices.Contains(out, label) {
			out = append(out, label)
		}
	}
	return out
}

func (o *nodeOps) PreviewCopy(ctx context.Context, src client.CopySource) (client.CopyPreview, error) {
	if src.List != "" {
		c, err := o.listCopy(src.List)
		if err != nil {
			return client.CopyPreview{}, err
		}
		return previewOf(ctx, c, nil), nil
	}
	cs, err := o.copyState(true)
	if err != nil {
		return client.CopyPreview{}, err
	}
	mc, err := o.makeCopy(ctx, cs, src)
	if err != nil {
		return client.CopyPreview{}, err
	}
	return previewOf(ctx, mc.copy, mc.masker), nil
}

func previewOf(ctx context.Context, c *copies.Copy, m *copies.Masker) client.CopyPreview {
	p := client.CopyPreview{Title: c.Sheet.Title, LeftOut: []string{}, Kept: []string{}}
	texts := 0
	if m != nil {
		p.LeftOut, p.Kept, texts = fieldLabels(ctx, m.LeftOutFields()), fieldLabels(ctx, m.KeptFields()), m.TextsWithNames()
	}
	p.Replaced = counts(ctx, c.Replaced, texts)
	p.Sample = client.CopyTable{Columns: []string{}, Rows: [][]string{}}
	if len(c.Sheet.Sections) > 0 {
		sec := c.Sheet.Sections[0]
		p.Sample = client.CopyTable{Title: sec.Title, Columns: sec.Columns, Rows: sec.Rows[:min(len(sec.Rows), 5)]}
	}
	return p
}

// listCopy is the copy a routine kept of a list it wrote.
func (o *nodeOps) listCopy(id string) (*copies.Copy, error) {
	cs, err := o.copyState(false)
	if err != nil {
		return nil, err
	}
	c, err := cs.store.Load(id)
	if err != nil || c.Sheet == nil {
		return nil, client.Problemf(http.StatusNotFound, "This copy is not on this computer any more.")
	}
	return c, nil
}

// copyLabels are the words a copy's file says about itself.
func copyLabels(ctx context.Context) copies.Labels {
	return copies.Labels{
		Footer: i18n.Tc(ctx, "Some details in this copy are replaced by stand-ins such as [name 1]. Only the computer that made it can put them back."),
		Page:   i18n.Tc(ctx, "Page %d of %d"),
	}
}

func (o *nodeOps) SaveCopy(ctx context.Context, save client.CopySave) (client.CopyFile, error) {
	if !slices.Contains([]string{copies.CSV, copies.XLSX, copies.PDF}, save.Format) {
		return client.CopyFile{}, client.Problemf(http.StatusBadRequest, "Choose a spreadsheet, CSV or PDF.")
	}
	if save.Names {
		return o.saveWithNames(ctx, save)
	}
	cs, err := o.copyState(save.Source.List == "")
	if err != nil {
		return client.CopyFile{}, err
	}
	var c *copies.Copy
	what := i18n.Tc(ctx, "list")
	if save.Source.List != "" {
		if c, err = cs.store.Load(save.Source.List); err != nil || c.Sheet == nil {
			return client.CopyFile{}, client.Problemf(http.StatusNotFound, "This copy is not on this computer any more.")
		}
	} else {
		mc, err := o.makeCopy(ctx, cs, save.Source)
		if err != nil {
			return client.CopyFile{}, err
		}
		c, what = mc.copy, mc.what
		c.ID = copies.NewID()
		c.Format = save.Format
	}
	if err := tooLongForPDF(save.Format, c.Sheet); err != nil {
		return client.CopyFile{}, err
	}
	b, err := copies.File(save.Format, c.Sheet, c.ID, copyLabels(ctx))
	if err != nil {
		return client.CopyFile{}, err
	}
	if h := copies.Hash(b); !slices.Contains(c.Hashes, h) {
		c.Hashes = append(c.Hashes, h)
	}
	if err := cs.store.Save(c); err != nil {
		return client.CopyFile{}, err
	}
	name := copies.FileName(what, i18n.Tc(ctx, "without names"), save.Format, time.Now())
	return copyFile(c.ID, name, save.Format, b), nil
}

func copyFile(id, name, format string, b []byte) client.CopyFile {
	return client.CopyFile{Copy: id, Name: name, Type: copies.Type(format), Data: base64.StdEncoding.EncodeToString(b)}
}

func (o *nodeOps) Copies(ctx context.Context) ([]client.CopySummary, error) {
	if !hasLocalKey(o.directory) {
		return []client.CopySummary{}, nil // no copy was ever made here
	}
	cs, err := o.copyState(false)
	if err != nil {
		return nil, err
	}
	list, err := cs.store.List()
	if err != nil {
		return nil, err
	}
	out := []client.CopySummary{}
	for _, c := range list {
		out = append(out, client.CopySummary{ID: c.ID, Title: c.Title, Kind: c.Kind, Format: c.Format, Made: c.Made,
			Replaced: counts(ctx, c.Replaced, 0)})
	}
	return out, nil
}

func (o *nodeOps) ForgetCopy(_ context.Context, id string) error {
	cs, err := o.copyState(false)
	if err != nil {
		return err
	}
	if err := cs.store.Delete(id); errors.Is(err, copies.ErrNotFound) {
		return client.Problemf(http.StatusNotFound, "This copy is not on this computer any more.")
	} else if err != nil {
		return err
	}
	return nil
}

func (o *nodeOps) SafeText(ctx context.Context, text string) (client.SafeText, error) {
	if strings.TrimSpace(text) == "" {
		return client.SafeText{}, client.Problemf(http.StatusBadRequest, "Paste some text first.")
	}
	cs, err := o.textState(true)
	if err != nil {
		return client.SafeText{}, err
	}
	m := copies.NewMasker(cs.settings, copies.NewScanner(cs.words))
	safe := cs.safe(m, text)
	c := &copies.Copy{Kind: copies.KindText, Title: firstLine(text), Text: safe, Table: m.Map(), Replaced: copies.Count(safe)}
	if err := cs.store.Save(c); err != nil {
		return client.SafeText{}, err
	}
	return client.SafeText{Copy: c.ID, Text: safe, Replaced: counts(ctx, c.Replaced, 0)}, nil
}

// safe is text with people's details replaced, with stand-ins that text does not hold already:
// a text copied from a chat may hold those of another copy.
func (cs *copyState) safe(m *copies.Masker, text string) string {
	text, _ = masking.CleanText(text) // an invisible character inside a name would hide it
	m.Table.Reserve(copies.Stands(text))
	return m.Text(text)
}

// firstLine is the start of a text's first line, to name a copy of it on this computer.
func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	if r := []rune(line); len(r) > 60 {
		line = string(r[:60]) + "…"
	}
	return line
}

func (o *nodeOps) NamesBack(_ context.Context, ask client.NamesBackAsk) (client.NamesBack, error) {
	if !hasLocalKey(o.directory) {
		return client.NamesBack{Text: ask.Text, Unknown: orEmpty(copies.Stands(ask.Text))}, nil
	}
	cs, err := o.copyState(false)
	if err != nil {
		return client.NamesBack{}, err
	}
	var c *copies.Copy
	if ask.Copy != "" {
		if c, err = cs.store.Load(ask.Copy); err != nil {
			return client.NamesBack{}, client.Problemf(http.StatusNotFound, "This copy is not on this computer any more.")
		}
	} else {
		list, err := cs.store.List()
		if err != nil {
			return client.NamesBack{}, err
		}
		c = copies.Match(list, copies.Stands(ask.Text))
	}
	if c == nil {
		return client.NamesBack{Text: ask.Text, Unknown: orEmpty(copies.Stands(ask.Text))}, nil
	}
	text, filled, unknown := copies.NamesBack(ask.Text, c.Table)
	return client.NamesBack{Copy: c.ID, Text: text, Filled: filled, Unknown: orEmpty(unknown)}, nil
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func (o *nodeOps) OpenCopy(ctx context.Context, ask client.CopyOpenAsk) (client.CopyOpened, error) {
	b, err := base64.StdEncoding.DecodeString(ask.Data)
	if err != nil {
		return client.CopyOpened{}, client.Problemf(http.StatusBadRequest, "The file could not be read.")
	}
	if len(b) > copies.MaxFile {
		return client.CopyOpened{}, client.Problemf(http.StatusRequestEntityTooLarge, "The file is too large. Open files of at most 20 MB.")
	}
	cs, err := o.copyState(false)
	if err != nil {
		return client.CopyOpened{}, err
	}
	list, err := cs.store.List()
	if err != nil {
		return client.CopyOpened{}, err
	}
	opened, err := copies.Open(b, list)
	if errors.Is(err, copies.ErrNoCopy) {
		return client.CopyOpened{}, client.Problemf(http.StatusNotFound, "This file was not made on this computer, or its copy was forgotten.")
	}
	if err != nil {
		return client.CopyOpened{}, client.Problemf(http.StatusBadRequest, "This is not a spreadsheet, CSV or PDF file incentru can read.")
	}
	out := client.CopyOpened{Copy: opened.Copy.ID, Title: opened.Back.Title, Sections: []client.CopyTable{},
		Filled: opened.Filled, Unknown: orEmpty(opened.Unknown)}
	for _, sec := range opened.Back.Sections {
		out.Sections = append(out.Sections, client.CopyTable{Title: sec.Title, Columns: orEmpty(sec.Columns), Rows: sec.Rows})
	}
	if ask.File {
		format := opened.Format
		if format == copies.PDF {
			format = copies.XLSX // a PDF is read from the copy; the names go back in a spreadsheet
		}
		fb, err := copies.File(format, opened.Back, "", copyLabels(ctx))
		if err != nil {
			return client.CopyOpened{}, err
		}
		without, with := copies.Slug(i18n.Tc(ctx, "without names")), copies.Slug(i18n.Tc(ctx, "with names"))
		base := strings.TrimSuffix(filepath.Base(ask.Name), filepath.Ext(ask.Name))
		if strings.Contains(base, without) {
			base = strings.Replace(base, without, with, 1)
		} else {
			base = cmp.Or(copies.Slug(base), "copy") + "-" + with
		}
		name := base + "." + format
		out.File = &client.CopyFile{Copy: opened.Copy.ID, Name: name, Type: copies.Type(format), Data: base64.StdEncoding.EncodeToString(fb)}
	}
	return out, nil
}
