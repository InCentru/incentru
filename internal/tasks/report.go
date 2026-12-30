// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
)

// Report is the page a report task makes: per system, a few figures compared with the period
// before, and short lists.
type Report struct {
	Plan  string `json:"plan"`
	Task  string `json:"task"`
	Title string `json:"title"`
	// Client is the name of the client whose systems alone the report is about, or "".
	Client   string     `json:"client,omitempty"`
	Period   Period     `json:"period"`
	Before   Period     `json:"before"`
	Made     time.Time  `json:"made"`
	Sections []*Section `json:"sections"`
}

// Period is a report's period: from and to are dates, both days included.
type Period struct {
	From string `json:"from"`
	To   string `json:"to"`
	Key  string `json:"key,omitempty"`
}

// Section is what one system adds to a report. The People section, made from the changes the
// index noticed, has no connection.
type Section struct {
	Says      []string `json:"says,omitempty"`
	Conn      string   `json:"conn,omitempty"`
	ConnID    string   `json:"conn_id,omitempty"`
	Connector string   `json:"connector,omitempty"`
	Family    string   `json:"family,omitempty"`
	// Title is the connection's name, or "People".
	Title   string    `json:"title"`
	Figures []*Figure `json:"figures,omitempty"`
	Lists   []*List   `json:"lists,omitempty"`
	// Problem says why some or all of the system could not be read.
	Problem *i18n.Msg `json:"problem,omitempty"`
	// Note says where the section's numbers come from, when that is not obvious.
	Note string `json:"note,omitempty"`
}

// Figure is one number of a report: its value in the period, and in the period before.
type Figure struct {
	// Group is the label of the table the figure comes from, when it has several.
	Group  string `json:"group,omitempty"`
	Label  string `json:"label"`
	Value  string `json:"value"`
	Was    string `json:"was,omitempty"`
	Change string `json:"change,omitempty"`
	// Signs says the value is the signs of a spam sign-up, which are for the person only.
	Signs bool `json:"-"`
	key   string
}

// List is a short list of a report.
type List struct {
	Label   string     `json:"label"`
	Columns []string   `json:"columns,omitempty"`
	Rows    [][]string `json:"rows,omitempty"`
	More    int        `json:"more,omitempty"`
	// Cut says Rows are the first of a longer list that nobody counted; see Shown.Cut.
	Cut bool `json:"cut,omitempty"`
	// Was are the values the period before, cell by cell, "" where there is none.
	Was [][]string `json:"was,omitempty"`
	// Named says the first column names a connection, which is no person's detail.
	Named bool `json:"-"`
	// Fields is the field of the system each column shows, "" when it is worked out in another
	// way. Nil means none is known.
	Fields []string `json:"-"`
	// Signs says which columns show the signs of a spam sign-up. They are for the person only.
	Signs []bool `json:"-"`
}

// moreWords says what the list leaves out, or "" when it is whole.
func (l *List) moreWords(lang string) string {
	switch {
	case l.Cut:
		return i18n.N(lang, len(l.Rows), "Showing the first %d.", "Showing the first %d.", len(l.Rows))
	case l.More > 0:
		return i18n.N(lang, l.More, "and %d more", "and %d more", l.More)
	}
	return ""
}

// ReportRows is how many rows a report's list shows.
const ReportRows = 10

// sectionOrder is the order of a report's sections by family; the rest follow by name.
var sectionOrder = []string{"shop", "helpdesk", "website", "people", "devices"}

const dayLayout = "2006-01-02"

// PeriodBefore is the period just before p, of the same kind: the month before a month, the week
// before a week, else as many days just before.
func PeriodBefore(p Period) Period {
	from, err1 := time.Parse(dayLayout, p.From)
	to, err2 := time.Parse(dayLayout, p.To)
	if err1 != nil || err2 != nil || to.Before(from) {
		return Period{}
	}
	switch p.Key {
	case "last_month", "this_month":
		start := from.AddDate(0, -1, 0)
		end := start.AddDate(0, 1, -1)
		if p.Key == "this_month" {
			if e := start.AddDate(0, 0, int(to.Sub(from).Hours()/24)); e.Before(end) {
				end = e
			}
		}
		return Period{From: start.Format(dayLayout), To: end.Format(dayLayout)}
	case "last_week":
		return Period{From: from.AddDate(0, 0, -7).Format(dayLayout), To: to.AddDate(0, 0, -7).Format(dayLayout)}
	}
	days := int(math.Round(to.Sub(from).Hours()/24)) + 1
	end := from.AddDate(0, 0, -1)
	return Period{From: end.AddDate(0, 0, -(days - 1)).Format(dayLayout), To: end.Format(dayLayout)}
}

// periodInput is the key of the task's period input and its value, or "".
func (e *Engine) periodInput(ctx context.Context, p *Plan) (string, Period) {
	d, err := e.Def(ctx, p.Task)
	if err != nil {
		return "", Period{}
	}
	for _, in := range d.Inputs {
		if in.Type != "period" {
			continue
		}
		v, _ := p.Inputs[in.Key].(map[string]any)
		from, _ := v["from"].(string)
		to, _ := v["to"].(string)
		key, _ := v["key"].(string)
		if from != "" && to != "" {
			return in.Key, Period{From: from, To: to, Key: key}
		}
	}
	return "", Period{}
}

// peopleReportOf says whether the task is a report with a People section the index can fill, from
// the connections with the ids in only.
func (e *Engine) peopleReportOf(ctx context.Context, d Def, only []string) bool {
	rc := contract.Recipe(strings.TrimPrefix(d.ID, PrefixRecipe))
	return d.Recipe && rc != nil && e.peopleReport(ctx, *rc, only)
}

// peopleReport says whether the recipe is a report with a People section the index can fill, from
// the connections with the ids in only, or from any when it is nil.
func (e *Engine) peopleReport(ctx context.Context, r contract.Task, only []string) bool {
	if !contract.IsReport(r.Key) || (len(r.Sections) > 0 && !slices.Contains(r.Sections, "people")) ||
		e.cfg.Events == nil || e.cfg.Index == nil {
		return false
	}
	s, err := e.cfg.Index(ctx)
	if err != nil || s == nil {
		return false
	}
	return slices.ContainsFunc(s.Snaps, func(sn *index.Snapshot) bool { return len(sn.Accounts) > 0 && allowed(only, sn.Conn) })
}

// allowed says whether the connection with id is among only; nil is every connection.
func allowed(only []string, id string) bool { return only == nil || slices.Contains(only, id) }

// Report is the page of a plan that only reads and has a period: each system's reads, and the
// same reads for the period before to compare with. It is nil for any other plan. A page is
// made once per plan.
func (e *Engine) Report(ctx context.Context, p *Plan) *Report {
	if p == nil || !p.Report {
		return nil
	}
	e.mu.Lock()
	r := e.reports[p.ID]
	e.mu.Unlock()
	if r != nil {
		return r
	}
	key, period := e.periodInput(ctx, p)
	if key == "" {
		return nil
	}
	r = &Report{Plan: p.ID, Task: p.Task, Title: p.Title, Client: p.req.Client, Period: period, Before: PeriodBefore(period), Made: p.Created}
	r.Sections = sections(p)
	if r.Before.From != "" && len(p.Systems) > 0 {
		req := p.req
		req.Inputs = make(map[string]any, len(p.req.Inputs))
		for k, v := range p.req.Inputs {
			req.Inputs[k] = v
		}
		req.Inputs[key] = map[string]any{"from": r.Before.From, "to": r.Before.To}
		if before, err := e.Plan(ctx, p.Task, req, p.prepare); err == nil {
			e.mu.Lock()
			delete(e.plans, before.ID)
			e.mu.Unlock()
			compare(r.Sections, sections(before))
		}
	}
	if d, err := e.Def(ctx, p.Task); err == nil {
		if e.peopleReportOf(ctx, d, p.req.Only) {
			r.Sections = append(r.Sections, e.peopleSection(ctx, r.Period, r.Before, p.req.Only))
		}
	}
	order := func(s *Section) int {
		if i := slices.Index(sectionOrder, s.Family); i >= 0 {
			return i
		}
		return len(sectionOrder)
	}
	slices.SortStableFunc(r.Sections, func(a, b *Section) int {
		if oa, ob := order(a), order(b); oa != ob {
			return oa - ob
		}
		return strings.Compare(a.Title, b.Title)
	})
	e.mu.Lock()
	e.reports[p.ID] = r
	e.mu.Unlock()
	return r
}

// ReportOf is the page of the plan with the id, while the plan is kept.
func (e *Engine) ReportOf(ctx context.Context, planID string) (*Report, error) {
	e.mu.Lock()
	p := e.plans[planID]
	e.mu.Unlock()
	if p == nil || e.cfg.Now().After(p.Expires) {
		return nil, fmt.Errorf("report %q: %w", planID, ErrNotFound)
	}
	if r := e.Report(ctx, p); r != nil {
		return r, nil
	}
	return nil, fmt.Errorf("report %q: %w", planID, ErrNotFound)
}

// sections turns each system's reads into figures and lists: a value is a figure, a table made
// of one object (its rows are a list written out, such as [out]) a figure per column, any other
// table a list.
func sections(p *Plan) []*Section {
	var out []*Section
	for _, s := range p.Systems {
		if s.Off {
			continue
		}
		sec := &Section{Conn: s.Conn, ConnID: s.ConnID, Connector: s.Connector, Title: s.Conn,
			Family: contract.SectionFamily(s.Spec, s.conn.Module()), Problem: s.LeftOut}
		seen := map[string]int{}
		for _, st := range s.Steps {
			for _, it := range st.Items {
				if it.Message != "" && sec.Problem == nil {
					m := i18n.F("Some of it could not be read: %s", i18n.V(it.Message))
					sec.Problem = &m
				}
				sh := it.Shown
				if sh == nil {
					continue
				}
				sec.Says = append(sec.Says, sh.Says...)
				base := st.Key + "\x00" + sh.Label
				seen[base]++
				if n := seen[base]; n > 1 {
					base += "\x00" + strconv.Itoa(n)
				}
				switch {
				case sh.Columns == nil && sh.Value == "" && len(sh.Says) > 0:
					// The sentences are all there is.
				case sh.Columns == nil:
					sec.Figures = append(sec.Figures, &Figure{Label: sh.Label, Value: sh.Value, key: base})
				case len(sh.Rows) == 1 && sh.More == 0 && oneObject(s.Spec, st.Key):
					signs := signColumns(s.Spec, st.Key)
					for j, c := range sh.Columns {
						v := ""
						if j < len(sh.Rows[0]) {
							v = sh.Rows[0][j]
						}
						sec.Figures = append(sec.Figures, &Figure{Group: sh.Label, Label: c, Value: v, Signs: j < len(signs) && signs[j], key: base + "\x00" + c})
					}
				default:
					l := &List{Label: sh.Label, Columns: sh.Columns, More: sh.More, Cut: sh.Cut, Fields: sourceFields(s.Spec, st.Key), Signs: signColumns(s.Spec, st.Key)}
					l.Rows = sh.Rows
					if len(l.Rows) > ReportRows {
						l.More += len(l.Rows) - ReportRows
						l.Rows = l.Rows[:ReportRows]
					}
					sec.Lists = append(sec.Lists, l)
				}
			}
		}
		if cuts := s.cuts(); len(cuts) > 0 && sec.Problem == nil {
			sec.Problem = &cuts[0]
		}
		out = append(out, sec)
	}
	return out
}

// sourceFields are the fields the columns of the step's show read, one per column.
func sourceFields(t contract.Task, step string) []string {
	for _, cs := range t.Steps {
		if cs.Key == step && cs.Show != nil {
			out := make([]string, len(cs.Show.Columns))
			for i, c := range cs.Show.Columns {
				out[i] = sourceField(c.Value)
			}
			return out
		}
	}
	return nil
}

// signColumns says which columns of the step's show call signs, one per column.
func signColumns(t contract.Task, step string) []bool {
	for _, cs := range t.Steps {
		if cs.Key == step && cs.Show != nil {
			out := make([]bool, len(cs.Show.Columns))
			for i, c := range cs.Show.Columns {
				out[i] = contract.ReadsSigns(c.Value)
			}
			return out
		}
	}
	return nil
}

var rowField = regexp.MustCompile(`^row(?:\.[A-Za-z_]\w*)*\.([A-Za-z_]\w*)$`)

// sourceField is the field an expression such as row.quantity reads, and "" for any other
// expression.
func sourceField(expr string) string {
	if m := rowField.FindStringSubmatch(strings.TrimSpace(expr)); m != nil {
		return m[1]
	}
	return ""
}

// oneObject says whether the step's show makes its rows from a list written out, such as [out].
func oneObject(t contract.Task, step string) bool {
	for _, cs := range t.Steps {
		if cs.Key == step && cs.Show != nil {
			return strings.HasPrefix(strings.TrimSpace(cs.Show.Rows), "[")
		}
	}
	return false
}

// compare sets each figure's value in the period before, and the change.
func compare(now, before []*Section) {
	was := map[string]string{}
	for _, s := range before {
		for _, f := range s.Figures {
			was[s.ConnID+"\x00"+f.key] = f.Value
		}
	}
	for _, s := range now {
		for _, f := range s.Figures {
			if v, ok := was[s.ConnID+"\x00"+f.key]; ok {
				f.Was = v
				f.Change = Change(f.Value, v)
			}
		}
	}
}

// number reads a shown value as a number: spaces, thousands commas, currency signs and a
// percent sign are left out.
func number(s string) (float64, bool) {
	s = strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\u00a0', ',', '%', '€', '$', '£', '¥':
			return -1
		}
		return r
	}, s)
	if s == "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(s, 64)
	return f, err == nil
}

// IsNumber says whether a shown value is a number, such as "1,204", "99.5%" or "€ 120".
func IsNumber(s string) bool {
	_, ok := number(s)
	return ok
}

// Change says how a value moved from was: "+3 (+25%)", "−2 (−10%)" or "no change". It is ""
// when either is not a number. A percentage moves by points, without a percent of its own.
func Change(value, was string) string {
	v, ok1 := number(value)
	w, ok2 := number(was)
	if !ok1 || !ok2 {
		return ""
	}
	d := math.Round((v-w)*100) / 100
	if d == 0 {
		return "no change"
	}
	out := signed(d)
	if w != 0 && !strings.Contains(value, "%") {
		out += " (" + signed(math.Round(d/math.Abs(w)*100)) + "%)"
	}
	return out
}

func signed(f float64) string {
	s := strconv.FormatFloat(math.Abs(f), 'f', -1, 64)
	if f < 0 {
		return "−" + s
	}
	return "+" + s
}

// peopleSection counts the people who joined and left in the period and the period before,
// from the changes the index noticed in the connections with the ids in only, or in every one
// when it is nil. Under rules those are the changes the person in ctx may see.
func (e *Engine) peopleSection(ctx context.Context, p, before Period, only []string) *Section {
	sec := &Section{Family: "people", Title: i18n.F("People").Key,
		Note: i18n.F("From the changes incentru noticed in your systems.").Key}
	ruled, snaps := e.cfg.Rules.Current() != nil, map[string]*index.Snapshot{}
	if s := e.searcher(ctx); ruled && s != nil {
		for _, sn := range s.Snaps {
			snaps[sn.Conn] = sn
		}
	}
	type count struct {
		joined, left, off int
		who               [2][][]string
	}
	tally := func(per Period) count {
		var c count
		from, err1 := time.ParseInLocation(dayLayout, per.From, time.Local)
		to, err2 := time.ParseInLocation(dayLayout, per.To, time.Local)
		if err1 != nil || err2 != nil {
			return c
		}
		seen := [2]map[string]bool{{}, {}}
		for _, ev := range e.cfg.Events(from, to.AddDate(0, 0, 1)) {
			if ev.Item.Kind != index.KindPerson || !allowed(only, ev.Conn) {
				continue
			}
			if sn := snaps[ev.Conn]; ruled && (sn == nil || !sn.Shows(ev.Item.Kind, ev.Item.Entry, false)) {
				continue
			}
			id := strings.ToLower(ev.Item.Email)
			if id == "" {
				id = strings.ToLower(ev.Item.Title)
			}
			if id == "" {
				id = ev.Item.ID
			}
			name := ev.Item.Title
			if name == "" {
				name = ev.Item.Email
			}
			row := []string{name, ev.ConnName, ev.Time.Local().Format(dayLayout)}
			switch ev.Kind {
			case index.Added, index.Removed:
				i := 0
				if ev.Kind == index.Removed {
					i = 1
				}
				if !seen[i][id] {
					seen[i][id] = true
					c.who[i] = append(c.who[i], row)
				}
			case index.TurnedOff:
				c.off++
			}
		}
		c.joined, c.left = len(c.who[0]), len(c.who[1])
		return c
	}
	now, was := tally(p), tally(before)
	fig := func(label string, v, w int) *Figure {
		f := &Figure{Label: label, Value: strconv.Itoa(v)}
		if before.From != "" {
			f.Was = strconv.Itoa(w)
			f.Change = Change(f.Value, f.Was)
		}
		return f
	}
	sec.Figures = []*Figure{
		fig(i18n.F("People who joined").Key, now.joined, was.joined),
		fig(i18n.F("People who left").Key, now.left, was.left),
		fig(i18n.F("Accounts turned off").Key, now.off, was.off),
	}
	for i, label := range []string{i18n.F("Who joined").Key, i18n.F("Who left").Key} {
		l := &List{Label: label, Columns: []string{i18n.F("Name").Key, i18n.F("System").Key, i18n.F("Date").Key}, Rows: now.who[i]}
		if len(l.Rows) > ReportRows {
			l.More = len(l.Rows) - ReportRows
			l.Rows = l.Rows[:ReportRows]
		}
		sec.Lists = append(sec.Lists, l)
	}
	return sec
}

// months are the names of the months, for a period's words. Each is written as a message so
// its translation is found.
var months = []string{i18n.F("January").Key, i18n.F("February").Key, i18n.F("March").Key, i18n.F("April").Key, i18n.F("May").Key, i18n.F("June").Key, i18n.F("July").Key, i18n.F("August").Key, i18n.F("September").Key, i18n.F("October").Key, i18n.F("November").Key, i18n.F("December").Key}

// PeriodWords says a period in words: "1–30 November 2026", "28 October – 3 November 2026".
func PeriodWords(lang string, p Period) string {
	from, err1 := time.Parse(dayLayout, p.From)
	to, err2 := time.Parse(dayLayout, p.To)
	if err1 != nil || err2 != nil {
		return p.From + " – " + p.To
	}
	month := func(t time.Time) string { return i18n.T(lang, months[t.Month()-1]) }
	switch {
	case from.Year() != to.Year():
		return fmt.Sprintf("%d %s %d – %d %s %d", from.Day(), month(from), from.Year(), to.Day(), month(to), to.Year())
	case from.Month() != to.Month():
		return fmt.Sprintf("%d %s – %d %s %d", from.Day(), month(from), to.Day(), month(to), to.Year())
	case from.Day() == to.Day():
		return fmt.Sprintf("%d %s %d", from.Day(), month(from), from.Year())
	}
	return fmt.Sprintf("%d–%d %s %d", from.Day(), to.Day(), month(from), from.Year())
}

// Text is the page in plain words, for an email or a terminal. module translates a system's
// own texts (labels from its module); nil leaves them.
func (r *Report) Text(lang string, module func(conn, text string) string) string {
	if module == nil {
		module = func(_, s string) string { return s }
	}
	var b strings.Builder
	b.WriteString(r.Heading(lang) + "\n" + PeriodWords(lang, r.Period))
	if r.Before.From != "" {
		b.WriteString(", " + i18n.T(lang, "compared with %s", PeriodWords(lang, r.Before)))
	}
	b.WriteString("\n")
	if len(r.Sections) == 0 {
		b.WriteString("\n" + i18n.T(lang, "None of your systems has anything for this report yet.") + "\n")
	}
	for _, s := range r.Sections {
		title := s.Title
		if s.Conn == "" {
			title = i18n.T(lang, s.Title)
		}
		tr := func(t string) string {
			if s.Conn == "" {
				return i18n.T(lang, t)
			}
			return module(s.Conn, t)
		}
		b.WriteString("\n" + title + "\n")
		if s.Problem != nil {
			b.WriteString("  " + s.Problem.In(lang, func(t string) string { return module(s.Conn, t) }) + "\n")
		}
		for _, line := range s.Says {
			b.WriteString("  " + line + "\n")
		}
		for _, f := range s.Figures {
			label := tr(f.Label)
			if f.Group != "" {
				label = tr(f.Group) + ", " + label
			}
			line := "  " + label + ": " + f.Value
			switch {
			case f.Was != "" && f.Change != "":
				line += " (" + i18n.T(lang, "was %s", f.Was) + ", " + changeWords(lang, f.Change) + ")"
			case f.Was != "":
				line += " (" + i18n.T(lang, "was %s", f.Was) + ")"
			}
			b.WriteString(line + "\n")
		}
		for _, l := range s.Lists {
			b.WriteString("  " + tr(l.Label) + ":\n")
			if len(l.Rows) == 0 {
				b.WriteString("    " + i18n.T(lang, "Nothing in this period") + "\n")
			}
			for _, row := range l.Cells(lang) {
				if l.Was != nil {
					// A row of figures says what each one is.
					for j := 1; j < len(row); j++ {
						if row[j] != "" {
							row[j] = tr(l.Columns[j]) + ": " + row[j]
						}
					}
				}
				b.WriteString("    " + strings.Join(slices.DeleteFunc(row, func(c string) bool { return c == "" }), " · ") + "\n")
			}
			if w := l.moreWords(lang); w != "" {
				b.WriteString("    " + w + "\n")
			}
		}
		if s.Note != "" {
			b.WriteString("  " + i18n.T(lang, s.Note) + "\n")
		}
	}
	return b.String()
}

func changeWords(lang, c string) string {
	if c == "no change" {
		return i18n.T(lang, "no change")
	}
	return c
}

// Cells calls f with every text of the page that can hold a person's details: values, list
// cells and problems, so a copy or a message can replace them.
func (r *Report) Cells(f func(string) string) {
	for _, s := range r.Sections {
		for i, line := range s.Says {
			s.Says[i] = f(line)
		}
		for _, fg := range s.Figures {
			fg.Value, fg.Was = f(fg.Value), f(fg.Was)
		}
		for _, l := range s.Lists {
			for _, row := range l.Rows {
				for i := range row {
					if i > 0 || !l.Named {
						row[i] = f(row[i])
					}
				}
			}
			for _, row := range l.Was {
				for i := range row {
					row[i] = f(row[i])
				}
			}
		}
		if s.Problem != nil {
			m := s.Problem.Map(f)
			s.Problem = &m
		}
	}
}

func cloneRows(rows [][]string) [][]string {
	if rows == nil {
		return nil
	}
	out := make([][]string, len(rows))
	for i, row := range rows {
		out[i] = slices.Clone(row)
	}
	return out
}

// Clone is a deep copy of the page.
func (r *Report) Clone() *Report {
	c := *r
	c.Sections = make([]*Section, len(r.Sections))
	for i, s := range r.Sections {
		sc := *s
		sc.Says = append([]string(nil), s.Says...)
		sc.Figures = make([]*Figure, len(s.Figures))
		for j, f := range s.Figures {
			fc := *f
			sc.Figures[j] = &fc
		}
		sc.Lists = make([]*List, len(s.Lists))
		for j, l := range s.Lists {
			lc := *l
			lc.Fields = slices.Clone(l.Fields)
			lc.Signs = slices.Clone(l.Signs)
			lc.Rows, lc.Was = cloneRows(l.Rows), cloneRows(l.Was)
			sc.Lists[j] = &lc
		}
		c.Sections[i] = &sc
	}
	return &c
}
