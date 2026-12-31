// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/checkup"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/copies"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/routines"
	"github.com/InCentru/incentru/internal/tasks"
)

const (
	// checkUpTime is the longest a check-up may take.
	checkUpTime = 6 * time.Minute
	// checkUpDetails is the most items a check-up's file lists.
	checkUpDetails = 200
)

// checkUpRun is a check-up being made, or one that could not be.
type checkUpRun struct {
	page    checkup.Page // what was found so far
	problem string
	done    bool
}

// errNoWebsites says the owner's locks leave the website checks out.
var errNoWebsites = errors.New("the locks on this computer do not allow website checks")

// checkAddress checks a website nobody added, by its address, under the owner's locks.
func checkAddress(ctx context.Context, directory, locksFile string, getenv func(string) string, address string,
	progress func(checkup.Result)) (*checkup.Page, error) {
	name, err := connector.WebsiteAddress(address)
	if err != nil {
		return nil, err
	}
	_, registry, err := nodeLocks(directory, locksFile, getenv)
	if err != nil {
		return nil, err
	}
	if _, ok := registry.Get("website"); !ok {
		return nil, errNoWebsites
	}
	w := connector.NewWebsite()
	w.Dir = directory
	p := newAddressPage(name)
	p.Result, err = w.CheckUp(ctx, map[string]any{"addresses": address}, progress)
	return p, err
}

func newAddressPage(name string) *checkup.Page {
	return &checkup.Page{ID: checkup.NewID(), Made: time.Now().UTC(), Website: true, Subject: checkup.Subject{Name: name, Address: name}}
}

// testForCheckUp runs a system's connection test and gives its checks.
func testForCheckUp(ctx context.Context, directory, locksFile string, getenv func(string) string, log *slog.Logger, conn string) (routines.TestResult, error) {
	store, err := local.Open(directory)
	if err != nil {
		return routines.TestResult{}, err
	}
	data, err := store.Load()
	if err != nil {
		return routines.TestResult{}, err
	}
	i := slices.IndexFunc(data.Connections, func(c local.Connection) bool { return c.ID == conn })
	if i < 0 {
		return routines.TestResult{}, tasks.ErrNotFound
	}
	out, err := testConnection(ctx, directory, locksFile, getenv, store, data, data.Connections[i], log)
	var failed testConnectionFailed
	if errors.As(err, &failed) {
		return routines.TestResult{Problem: failed.message}, nil
	}
	if err != nil {
		return routines.TestResult{}, err
	}
	var v struct {
		Checks []struct {
			Key      string    `json:"key"`
			OK       *bool     `json:"ok"`
			Title    string    `json:"title"`
			TitleMsg *i18n.Msg `json:"title_msg"`
			Fix      string    `json:"fix"`
		} `json:"checks"`
	}
	_ = json.Unmarshal(out, &v)
	var r routines.TestResult
	for _, c := range v.Checks {
		t := routines.TestCheck{Key: c.Key, OK: c.OK, Title: i18n.V(c.Title), Fix: c.Fix}
		if c.TitleMsg != nil {
			t.Title = *c.TitleMsg
		}
		r.Checks = append(r.Checks, t)
	}
	return r, nil
}

func (o *nodeOps) checkUpStore() (*checkup.Store, error) {
	store, err := local.Open(o.directory)
	if err != nil || !store.HasKey() {
		return nil, err
	}
	env, err := store.Key()
	if err != nil {
		return nil, err
	}
	return &checkup.Store{State: o.directory, Env: env}, nil
}

// moduleWords translates a connection's module texts into the language ctx carries.
func (o *nodeOps) moduleWords(ctx context.Context) func(conn string) func(string) string {
	lang := i18n.From(ctx)
	_, data, err := o.open()
	if err != nil {
		return func(string) func(string) string { return nil }
	}
	_, registry, err := nodeLocks(o.directory, o.locksFile, o.getenv)
	return func(conn string) func(string) string {
		i := slices.IndexFunc(data.Connections, func(c local.Connection) bool { return c.ID == conn })
		if err != nil || i < 0 {
			return nil
		}
		m := registry.Module(data.Connections[i].Connector)
		if m == nil {
			return nil
		}
		return func(text string) string {
			if t := m.Translations[lang][text]; t != "" {
				return t
			}
			return text
		}
	}
}

func checkUpSummary(ctx context.Context, p *checkup.Page) client.CheckUpSummary {
	lang := i18n.From(ctx)
	s := client.CheckUpSummary{ID: p.ID, Website: p.Website, Made: p.Made, Routine: p.Routine,
		FixNow: len(p.In(checkup.FixNow)), Worth: len(p.In(checkup.WorthDoing)), Fine: len(p.In(checkup.Fine)),
		Words: p.Summary().In(lang, nil), Change: checkup.ChangeWords(p.Change).In(lang, nil)}
	if p.Subject.Conn != "" {
		s.System = p.Subject.Name
	} else {
		s.Address = p.Subject.Address
	}
	return s
}

// checkUpView says a check-up in the language ctx carries. module translates its system's texts.
func checkUpView(ctx context.Context, p *checkup.Page, module func(string) string) client.CheckUpView {
	lang := i18n.From(ctx)
	v := client.CheckUpView{CheckUpSummary: checkUpSummary(ctx, p), State: client.CheckUpDone, Pages: p.Pages,
		Fixed: []string{}, Skipped: []string{}, Earlier: []client.CheckUpSummary{}}
	many := severalSites(p)
	for _, g := range checkup.Groups {
		group := client.CheckUpGroup{Key: g, Title: checkup.GroupWords(g).In(lang, nil), Findings: []client.CheckUpFinding{}}
		for _, f := range p.In(g) {
			title, means, do := checkup.Words(f, p.Made)
			x := client.CheckUpFinding{Key: f.Key, Title: title.In(lang, module), Means: means.In(lang, module), Do: do.In(lang, module),
				Who: checkup.WhoWords(f.Who).In(lang, nil), Items: []client.CheckUpItem{}, Count: f.Count}
			if many {
				x.Site = f.Site
			}
			for _, it := range f.Items {
				x.Items = append(x.Items, client.CheckUpItem(it))
			}
			if p.Change != nil {
				x.New = slices.ContainsFunc(p.Change.New, func(pt checkup.Point) bool { return pt.Key == f.Key && pt.Site == f.Site })
			}
			group.Findings = append(group.Findings, x)
		}
		v.Groups = append(v.Groups, group)
	}
	if p.Change != nil {
		for _, pt := range p.Change.Fixed {
			v.Fixed = append(v.Fixed, checkup.PointWords(pt).In(lang, module))
		}
	}
	for _, s := range p.Skipped {
		words := checkup.SkipWords(s).In(lang, module)
		if many && s.Site != "" {
			words = s.Site + ": " + words
		}
		v.Skipped = append(v.Skipped, words)
	}
	return v
}

// severalSites says a check-up is about more than one website, not counting a website's own domain.
func severalSites(p *checkup.Page) bool {
	n := 0
	for _, s := range p.Sites() {
		if !slices.ContainsFunc(p.Sites(), func(x string) bool { return x != s && strings.HasSuffix(strings.SplitN(x, "/", 2)[0], "."+s) }) {
			n++
		}
	}
	return n > 1
}

func (o *nodeOps) CheckUps(ctx context.Context) ([]client.CheckUpSummary, error) {
	out := []client.CheckUpSummary{}
	st, err := o.checkUpStore()
	if err != nil || st == nil {
		return out, err
	}
	all, err := st.List()
	if err != nil {
		return nil, err
	}
	names := o.connectionNames()
	seen := map[string]bool{}
	for _, p := range all {
		if k := p.Subject.Key(); !seen[k] && nameNow(p, names) {
			seen[k] = true
			out = append(out, checkUpSummary(ctx, p))
		}
	}
	return out, nil
}

// connectionNames are the names of the connections by id.
func (o *nodeOps) connectionNames() map[string]string {
	out := map[string]string{}
	if _, data, err := o.open(); err == nil {
		for _, c := range data.Connections {
			out[c.ID] = c.Name
		}
	}
	return out
}

// nameNow gives the check-up its system's name as it is now, and says whether the system is
// still there.
func nameNow(p *checkup.Page, names map[string]string) bool {
	if p.Subject.Conn == "" {
		return true
	}
	name, ok := names[p.Subject.Conn]
	if ok {
		p.Subject.Name = name
	}
	return ok
}

func (o *nodeOps) StartCheckUp(ctx context.Context, ask client.CheckUpAsk) (client.CheckUpStarted, error) {
	var none client.CheckUpStarted
	var page *checkup.Page
	var check func(ctx context.Context, progress func(checkup.Result)) (*checkup.Page, error)
	if ask.System != "" {
		_, data, err := o.open()
		if err != nil {
			return none, err
		}
		i := data.Find(ask.System)
		if i < 0 {
			return none, client.Problemf(http.StatusNotFound, "There is no system called %q.", ask.System)
		}
		c := data.Connections[i]
		page = &checkup.Page{ID: checkup.NewID(), Made: time.Now().UTC(), Website: c.Connector == "website",
			Subject: checkup.Subject{Conn: c.ID, Name: c.Name}}
		check = func(ctx context.Context, progress func(checkup.Result)) (*checkup.Page, error) {
			e, err := o.routineEngine()
			if err != nil {
				return nil, err
			}
			return e.CheckUp(checkup.WithProgress(ctx, progress), c.ID, tasks.By{Tool: activity.ClientTool})
		}
	} else {
		name, err := connector.WebsiteAddress(ask.Address)
		if err != nil {
			return none, client.Problemf(http.StatusBadRequest, "Type a website's address, such as example.org.")
		}
		page = newAddressPage(name)
		check = func(ctx context.Context, progress func(checkup.Result)) (*checkup.Page, error) {
			p, err := checkAddress(ctx, o.directory, o.locksFile, o.getenv, ask.Address, progress)
			if rerr := (&activity.Recorder{Dir: o.directory}).Record(activity.Entry{Time: time.Now(), Tool: activity.ClientTool,
				Action: "check_up", OK: err == nil, Reach: true, Hosts: []string{hostOf(name)}}); rerr != nil {
				o.log.Warn("the activity log cannot be written", "error", rerr)
			}
			return p, err
		}
	}
	// A check-up is kept sealed, and a website, which has no sign-in, does not make the key.
	if err := ensureLocalKey(o.directory); err != nil {
		return none, err
	}
	o.checkUpsMu.Lock()
	defer o.checkUpsMu.Unlock()
	for id, r := range o.checkUps {
		if !r.done && r.page.Subject.Key() == page.Subject.Key() {
			return client.CheckUpStarted{ID: id}, nil
		}
	}
	run := &checkUpRun{page: *page}
	if o.checkUps == nil {
		o.checkUps = map[string]*checkUpRun{}
	}
	o.checkUps[page.ID] = run
	base := o.base
	if base == nil {
		base = context.WithoutCancel(ctx)
	}
	go func() {
		ctx, cancel := context.WithTimeout(base, checkUpTime)
		defer cancel()
		p, err := check(ctx, func(r checkup.Result) {
			o.checkUpsMu.Lock()
			run.page.Result = r
			o.checkUpsMu.Unlock()
		})
		if err == nil {
			p.ID, p.Subject = page.ID, page.Subject
			var st *checkup.Store
			if st, err = o.checkUpStore(); err == nil {
				err = st.Add(p)
			}
		}
		o.checkUpsMu.Lock()
		defer o.checkUpsMu.Unlock()
		if err == nil {
			// From here on it is read from where it is kept.
			delete(o.checkUps, page.ID)
			return
		}
		run.done, run.problem = true, err.Error()
	}()
	return client.CheckUpStarted{ID: page.ID}, nil
}

// hostOf is the host in a website's name.
func hostOf(name string) string {
	return strings.SplitN(strings.TrimPrefix(name, "http://"), "/", 2)[0]
}

func (o *nodeOps) CheckUp(ctx context.Context, id string) (client.CheckUpView, error) {
	words := o.moduleWords(ctx)
	o.checkUpsMu.Lock()
	run := o.checkUps[id]
	if run != nil {
		page, problem, done := run.page, run.problem, run.done
		o.checkUpsMu.Unlock()
		v := checkUpView(ctx, &page, words(page.Subject.Conn))
		v.State = client.CheckUpRunning
		v.Problem, v.Detail = explainFailure(ctx, problem)
		if done {
			v.State = client.CheckUpFailed
		}
		return v, nil
	}
	o.checkUpsMu.Unlock()
	p, st, err := o.loadCheckUp(id)
	if err != nil {
		return client.CheckUpView{}, err
	}
	v := checkUpView(ctx, p, words(p.Subject.Conn))
	all, err := st.List()
	if err != nil {
		return client.CheckUpView{}, err
	}
	for _, x := range all {
		if x.ID != p.ID && x.Subject.Key() == p.Subject.Key() {
			v.Earlier = append(v.Earlier, checkUpSummary(ctx, x))
		}
	}
	return v, nil
}

func (o *nodeOps) loadCheckUp(id string) (*checkup.Page, *checkup.Store, error) {
	st, err := o.checkUpStore()
	if err != nil {
		return nil, nil, err
	}
	gone := client.Problemf(http.StatusNotFound, "This check-up is not on this computer any more.")
	if st == nil {
		return nil, nil, gone
	}
	p, err := st.Load(id)
	if errors.Is(err, checkup.ErrNone) {
		return nil, nil, gone
	}
	if err != nil {
		return nil, nil, err
	}
	nameNow(p, o.connectionNames())
	return p, st, nil
}

func (o *nodeOps) DeleteCheckUp(_ context.Context, id string) error {
	_, st, err := o.loadCheckUp(id)
	if err != nil {
		return err
	}
	return st.Delete(id)
}

// checkUpSheet writes a check-up as a sheet: what it is about, a section for each group, and the
// pages, links and accounts. With masker nil it holds names as they are; otherwise people's
// details are replaced.
func checkUpSheet(ctx context.Context, p *checkup.Page, module func(string) string, masker *copies.Masker) *copies.Sheet {
	text := func(s string) string {
		if masker == nil || p.Website {
			return s
		}
		return masker.Text(s)
	}
	v := checkUpView(ctx, p, module)
	about := [][]string{{i18n.Tc(ctx, "Checked"), p.Subject.Name}, {i18n.Tc(ctx, "Date"), when(p.Made)}, {i18n.Tc(ctx, "Result"), v.Words}}
	if v.Change != "" {
		about = append(about, []string{i18n.Tc(ctx, "Since the last check-up"), v.Change})
	}
	if v.Pages > 0 {
		about = append(about, []string{i18n.Tc(ctx, "Pages read"), strconv.Itoa(v.Pages)})
	}
	for i, s := range v.Skipped {
		label := ""
		if i == 0 {
			label = i18n.Tc(ctx, "Could not be checked")
		}
		about = append(about, []string{label, text(s)})
	}
	sheet := &copies.Sheet{Title: i18n.Tc(ctx, "Check-up: %s", p.Subject.Name),
		Sections: []copies.Section{{Title: i18n.Tc(ctx, "About"), Columns: []string{"", ""}, Rows: about}}}
	details := copies.Section{Title: i18n.Tc(ctx, "Details"), Columns: []string{i18n.Tc(ctx, "What we found"), i18n.Tc(ctx, "Where")}}
	all := 0
	for _, g := range v.Groups {
		if len(g.Findings) == 0 {
			continue
		}
		sec := copies.Section{Title: g.Title, Columns: []string{i18n.Tc(ctx, "What we found"), i18n.Tc(ctx, "What to do"), i18n.Tc(ctx, "Who can usually do it")}}
		if g.Key == checkup.Fine {
			sec.Columns = sec.Columns[:1]
		}
		for _, f := range g.Findings {
			title := f.Title
			if f.Site != "" {
				title = f.Site + ": " + title
			}
			found := title
			if f.Means != "" {
				found += "\n" + f.Means
			}
			row := []string{text(found), text(f.Do), f.Who}
			sec.Rows = append(sec.Rows, row[:len(sec.Columns)])
			all += f.Count
			for i, it := range f.Items {
				if len(details.Rows) == checkUpDetails {
					break
				}
				where := it.Title
				if p.Website && it.URL != "" {
					where = it.URL
				}
				if masker != nil && !p.Website {
					// An account's name may be of someone the lists do not know.
					where = masker.Table.Token(it.Title, "name")
				}
				if it.FoundOn != "" {
					where += "\n" + i18n.Tc(ctx, "on %s", it.FoundOn)
				}
				label := ""
				if i == 0 {
					label = text(title)
				}
				details.Rows = append(details.Rows, []string{label, where})
			}
		}
		sheet.Sections = append(sheet.Sections, sec)
	}
	if n := all - len(details.Rows); len(details.Rows) > 0 {
		if n > 0 {
			details.Rows = append(details.Rows, []string{"", i18n.Nc(ctx, n, "and %d more", "and %d more", n)})
		}
		sheet.Sections = append(sheet.Sections, details)
	}
	return sheet
}

// checkUpCopy makes the copy of a check-up with people's details replaced.
func (o *nodeOps) checkUpCopy(ctx context.Context, m *copies.Masker, c *copies.Copy, id string) (string, error) {
	p, _, err := o.loadCheckUp(id)
	if err != nil {
		return "", err
	}
	c.Sheet = checkUpSheet(ctx, p, o.moduleWords(ctx)(p.Subject.Conn), m)
	c.Title = c.Sheet.Title
	return i18n.Tc(ctx, "check-up"), nil
}

// saveCheckUp makes a check-up's file as it is. Nothing of it is kept here.
func (o *nodeOps) saveCheckUp(ctx context.Context, save client.CopySave) (client.CopyFile, error) {
	p, _, err := o.loadCheckUp(save.Source.CheckUp)
	if err != nil {
		return client.CopyFile{}, err
	}
	b, err := checkUpFile(ctx, p, o.moduleWords(ctx)(p.Subject.Conn), save.Format)
	if err != nil {
		return client.CopyFile{}, err
	}
	what := copies.FileName(i18n.Tc(ctx, "check-up"), i18n.Tc(ctx, "with names"), save.Format, p.Made.Local())
	if p.Website {
		what = copies.FileName(i18n.Tc(ctx, "check-up"), p.Subject.Name, save.Format, p.Made.Local())
	}
	return copyFile("", what, save.Format, b), nil
}

// checkUpFile is a check-up as a file, with the names it holds.
func checkUpFile(ctx context.Context, p *checkup.Page, module func(string) string, format string) ([]byte, error) {
	labels := copies.Labels{Footer: i18n.Tc(ctx, "This file holds people's names. Share it only with those who need it."), Page: i18n.Tc(ctx, "Page %d of %d")}
	if p.Website {
		labels.Footer = i18n.Tc(ctx, "Made by incentru on %s", p.Made.Local().Format(time.DateOnly))
	}
	return copies.File(format, checkUpSheet(ctx, p, module, nil), "", labels)
}
