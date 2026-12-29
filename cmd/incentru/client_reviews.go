// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/access"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/copies"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/tasks"
)

// leavingTask takes someone's accounts away.
const leavingTask = tasks.PrefixRecipe + "someone_leaving"

func (o *nodeOps) reviews() (*access.Reviews, error) {
	store, _, err := o.open()
	if err != nil {
		return nil, err
	}
	if !store.HasKey() {
		return nil, client.Problemf(http.StatusConflict, "Set up incentru first.")
	}
	env, err := store.Key()
	if err != nil {
		return nil, err
	}
	return &access.Reviews{State: o.directory, Env: env}, nil
}

func reviewProblem(ctx context.Context, err error) error {
	var open *access.Unmarked
	switch {
	case errors.Is(err, access.ErrNoReview):
		return client.Problemf(http.StatusNotFound, "This access review is not on this computer any more.")
	case errors.Is(err, access.ErrFinished):
		return client.Problemf(http.StatusConflict, "This access review is finished.")
	case errors.Is(err, access.ErrNobody):
		return client.Problemf(http.StatusBadRequest, "There is nobody to review here.")
	case errors.As(err, &open):
		return client.Problemf(http.StatusConflict, "%s", i18n.Nc(ctx, open.N, "%d account has no answer yet.", "%d accounts have no answer yet.", open.N))
	}
	return err
}

func reviewSummary(m *access.Marks) client.ReviewSummary {
	h := m.Head
	return client.ReviewSummary{ID: h.ID, Made: h.Made, Filter: h.Filter, Systems: append([]string{}, h.Systems...), Main: h.Main,
		Routine: h.Routine, People: h.People, Accounts: h.Accounts, Keep: m.Count(access.Keep), Remove: m.Count(access.Remove),
		Finished: m.Finished, By: m.By}
}

func (o *nodeOps) Reviews(context.Context) ([]client.ReviewSummary, error) {
	out := []client.ReviewSummary{}
	s, err := o.reviews()
	if err != nil {
		return out, nil // nothing is set up yet, so there are none
	}
	list, err := s.List()
	for _, m := range list {
		out = append(out, reviewSummary(m))
	}
	return out, err
}

// accessQuery is the table's query for what the person chose, with the systems' ids.
func accessQuery(t *access.Table, q client.PeopleAccessQuery) (access.Query, error) {
	if q.Filter != "" && !slices.Contains(access.Filters, q.Filter) {
		return access.Query{}, client.Problemf(http.StatusBadRequest, "There is no filter %q.", q.Filter)
	}
	out := access.Query{Text: q.Text, Filter: q.Filter, Outside: q.Outside, Now: time.Now()}
	for _, x := range t.Systems {
		if slices.Contains(q.Systems, x.Name) {
			out.Systems = append(out.Systems, x.ID)
		}
	}
	if len(q.Systems) > 0 && len(out.Systems) == 0 {
		return out, client.Problemf(http.StatusNotFound, "There is no list of people from %s.", strings.Join(q.Systems, ", "))
	}
	return out, nil
}

func (o *nodeOps) StartReview(ctx context.Context, q client.PeopleAccessQuery) (client.ReviewSummary, error) {
	s, err := o.reviews()
	if err != nil {
		return client.ReviewSummary{}, err
	}
	t, _, _, err := o.accessTable(ctx)
	if err != nil {
		return client.ReviewSummary{}, err
	}
	if t == nil {
		return client.ReviewSummary{}, reviewProblem(ctx, access.ErrNobody)
	}
	aq, err := accessQuery(t, q)
	if err != nil {
		return client.ReviewSummary{}, err
	}
	r, err := t.NewReview(aq)
	if err != nil {
		return client.ReviewSummary{}, reviewProblem(ctx, err)
	}
	if err := s.Add(r); err != nil {
		return client.ReviewSummary{}, err
	}
	return reviewSummary(&access.Marks{Head: r.Head}), nil
}

func (o *nodeOps) loadReview(ctx context.Context, id string) (*access.Review, *access.Marks, error) {
	s, err := o.reviews()
	if err != nil {
		return nil, nil, err
	}
	r, err := s.Load(id)
	if err != nil {
		return nil, nil, reviewProblem(ctx, err)
	}
	m, err := s.Marks(id)
	return r, m, reviewProblem(ctx, err)
}

func reviewLeft(ctx context.Context, r *access.Review, x *access.ReviewRow) string {
	return leftWords(ctx, &access.Row{Left: x.Left, LeftAt: x.LeftAt, Domain: x.Domain}, r.Main)
}

func (o *nodeOps) Review(ctx context.Context, id string, q client.ReviewQuery) (client.ReviewView, error) {
	r, m, err := o.loadReview(ctx, id)
	if err != nil {
		return client.ReviewView{}, err
	}
	v := client.ReviewView{ReviewSummary: reviewSummary(m), Whole: r.Whole, NotSaid: []client.AccessNotSaid{},
		Rows: []client.ReviewRow{}, Rounds: [][]client.ReviewPerson{}, ByHand: []client.ReviewByHand{}}
	for _, n := range r.NotSaid {
		v.NotSaid = append(v.NotSaid, client.AccessNotSaid{System: n.System, Count: n.Count, Of: n.Of})
	}
	limit := min(cmp.Or(max(q.Limit, 0), accessRows), maxAccessRows)
	for i := range r.Rows {
		x := &r.Rows[i]
		if q.Only != "" && !slices.ContainsFunc(x.Accounts, func(a access.ReviewAccount) bool {
			return cmp.Or(m.Marks[a.Key], "open") == q.Only
		}) || !x.Matches(q.Text) {
			continue
		}
		v.Total++
		if v.Total <= q.Offset || len(v.Rows) >= limit {
			continue
		}
		row := client.ReviewRow{ID: x.Person, Name: x.Name, Email: x.Email, Words: reviewLeft(ctx, r, x)}
		for _, a := range x.Accounts {
			row.Cells = append(row.Cells, client.ReviewCell{Mark: m.Marks[a.Key], AccessCell: client.AccessCell{System: a.System, Account: a.Key,
				Login: a.Login, On: a.On, Admin: a.Admin, AdminBy: a.AdminBy, TwoStep: a.TwoStep, LastSignIn: a.LastSignIn, Outside: a.Outside}})
		}
		v.Rows = append(v.Rows, row)
	}
	if !m.Finished.IsZero() {
		err = o.removals(ctx, r, m, &v, max(q.HandOffset, 0))
	}
	return v, err
}

// maxRounds is how many rounds of a finished review are shown at once. Later ones follow when these
// are done.
const maxRounds = 10

// removals fills in what is left to take away, now: the people for a task, in groups one task
// takes, and the accounts in systems the task has no part in, those after the first handOffset.
func (o *nodeOps) removals(ctx context.Context, r *access.Review, m *access.Marks, v *client.ReviewView, handOffset int) error {
	e, err := o.taskEngine()
	if err != nil {
		return err
	}
	var can []string
	if d, err := e.Def(ctx, leavingTask); err == nil && d.Many() != "" {
		can = d.Systems()
	}
	taken := takenAway(e, m.Finished)
	// The accounts as the index has them now, by key.
	type account struct {
		person *index.Person
		on     *bool
	}
	here := map[string]account{}
	listed := map[string]bool{}
	if t, _, _, err := o.accessTable(ctx); err == nil && t != nil {
		for _, s := range t.Systems {
			listed[s.ID] = true
		}
		for _, x := range t.Rows {
			for i := range x.Cells {
				here[x.Cells[i].Key()] = account{x.Person, x.Cells[i].On}
			}
		}
	}
	var people []client.ReviewPerson
	at := map[string][]int{} // the entries of each person: a second one for a second account in a system
	for i := range r.Rows {
		x := &r.Rows[i]
		for _, a := range x.Accounts {
			if m.Marks[a.Key] != access.Remove {
				continue
			}
			now, there := here[a.Key]
			id, name, email := x.Person, x.Name, x.Email
			if there {
				id, name, email = now.person.ID, now.person.Name, now.person.Email
			}
			gone := !there && listed[a.Conn] || there && now.on != nil && !*now.on
			if gone || taken[a.Key] {
				v.Taken++
				continue
			}
			if !there || !slices.Contains(can, a.System) {
				if m.Hand[a.Key] {
					v.Taken++
				} else {
					v.HandLeft++
				}
				v.HandTotal++
				if v.HandTotal <= handOffset || len(v.ByHand) >= accessRows {
					continue
				}
				v.ByHand = append(v.ByHand, client.ReviewByHand{Account: a.Key, System: a.System, Name: name, Login: a.Login, Done: m.Hand[a.Key]})
				continue
			}
			n := slices.IndexFunc(at[id], func(n int) bool { return !slices.Contains(people[n].Systems, a.System) })
			if n < 0 {
				n = len(at[id])
				at[id] = append(at[id], len(people))
				people = append(people, client.ReviewPerson{ID: id, Name: name, Email: email})
			}
			p := &people[at[id][n]]
			p.Systems, p.Accounts = append(p.Systems, a.System), append(p.Accounts, a.Key)
		}
	}
	v.RoundsTotal = (len(people) + tasks.MaxEach - 1) / tasks.MaxEach
	for part := range slices.Chunk(people[:min(len(people), maxRounds*tasks.MaxEach)], tasks.MaxEach) {
		v.Rounds = append(v.Rounds, part)
	}
	return nil
}

// takenAway are the keys of the accounts a task took away since. A system that does not say
// whether an account is on still counts, as the change went through.
func takenAway(e *tasks.Engine, since time.Time) map[string]bool {
	out := map[string]bool{}
	runs, err := e.Runs()
	if err != nil {
		return out
	}
	if rows, err := e.RunsOfRows(leavingTask, since); err == nil {
		runs = append(runs, rows...)
	}
	for _, r := range runs {
		if r.Plan.Task != leavingTask || r.Plan.Created.Before(since) {
			continue
		}
		for _, s := range r.Plan.Systems {
			who, _ := s.Bound["person"].(map[string]any)
			account, _ := who["id"].(string)
			changed, failed := false, false
			for _, st := range s.Steps {
				changed = changed || st.Changes && st.State == tasks.StateDone && len(st.Items) > 0
				failed = failed || st.State == tasks.StateFailed || st.State == tasks.StateUndone
			}
			if account != "" && changed && !failed {
				out[index.AccountKey(s.ConnID, account)] = true
			}
		}
	}
	return out
}

func (o *nodeOps) MarkReview(ctx context.Context, id string, marks map[string]string) error {
	s, err := o.reviews()
	if err != nil {
		return err
	}
	return reviewProblem(ctx, s.Mark(id, marks))
}

func (o *nodeOps) FinishReview(ctx context.Context, id, by string) error {
	s, err := o.reviews()
	if err != nil {
		return err
	}
	return reviewProblem(ctx, s.Finish(id, by, time.Now()))
}

func (o *nodeOps) ReviewByHand(ctx context.Context, id, account string, done bool) error {
	s, err := o.reviews()
	if err != nil {
		return err
	}
	return reviewProblem(ctx, s.ByHand(id, account, done))
}

func (o *nodeOps) DeleteReview(ctx context.Context, id string) error {
	s, err := o.reviews()
	if err != nil {
		return err
	}
	return reviewProblem(ctx, s.Delete(id))
}

// filterWords names a filter of the table.
func filterWords(ctx context.Context, filter, main string) string {
	switch filter {
	case access.Left:
		return i18n.Tc(ctx, "Left, still has access")
	case access.Admins:
		return i18n.Tc(ctx, "Administrators")
	case access.NoTwoStep:
		return i18n.Tc(ctx, "No second step")
	case access.Unused:
		return i18n.Tc(ctx, "Not signed in for 90 days")
	case access.OffElsewhere:
		return i18n.Tc(ctx, "Off in one, not in another")
	case access.NotInMain:
		return i18n.Tc(ctx, "Not in %s", main)
	}
	return i18n.Tc(ctx, "Everyone")
}

// accessSheet writes a review, or the table as it is now, as a sheet. With masker nil it holds
// the people's names; otherwise their details are replaced.
func accessSheet(ctx context.Context, r *access.Review, m *access.Marks, masker *copies.Masker) *copies.Sheet {
	person := func(v, kind string) string {
		if masker == nil || v == "" {
			return v
		}
		return masker.Table.Token(v, kind)
	}
	known := func(b *bool) string {
		switch {
		case b == nil:
			return i18n.Tc(ctx, "Not known")
		case *b:
			return i18n.Tc(ctx, "yes")
		}
		return i18n.Tc(ctx, "no")
	}
	title := i18n.Tc(ctx, "Who has access")
	about := [][]string{{i18n.Tc(ctx, "Date"), when(r.Made)}, {i18n.Tc(ctx, "Main list of people"), cmp.Or(r.Main, i18n.Tc(ctx, "Not chosen"))},
		{i18n.Tc(ctx, "Shown"), filterWords(ctx, r.Filter, r.Main)}}
	add := func(label, value string) { about = append(about, []string{label, value}) }
	if len(r.Systems) > 0 {
		add(i18n.Tc(ctx, "Systems"), strings.Join(r.Systems, ", "))
	}
	add(i18n.Tc(ctx, "People"), strconv.Itoa(r.People))
	add(i18n.Tc(ctx, "Accounts"), strconv.Itoa(r.Accounts))
	if m != nil {
		title = i18n.Tc(ctx, "Access review")
		if m.By != "" {
			add(i18n.Tc(ctx, "Reviewed by"), person(m.By, "name"))
		}
		if m.Finished.IsZero() {
			add(i18n.Tc(ctx, "Finished"), i18n.Tc(ctx, "Not yet"))
		} else {
			add(i18n.Tc(ctx, "Finished"), when(m.Finished))
		}
		add(i18n.Tc(ctx, "To keep"), strconv.Itoa(m.Count(access.Keep)))
		add(i18n.Tc(ctx, "To remove"), strconv.Itoa(m.Count(access.Remove)))
	}
	if r.Main != "" && !r.Whole {
		add(i18n.Tc(ctx, "Not known"), i18n.Tc(ctx, "%s was not read to its end, so nobody is said to be missing from it.", r.Main))
	}
	rows := copies.Section{Title: i18n.Tc(ctx, "Accounts"), Rows: [][]string{}, Columns: []string{i18n.Tc(ctx, "Person"), i18n.Tc(ctx, "Email address"),
		i18n.Tc(ctx, "System"), i18n.Tc(ctx, "Login"), i18n.Tc(ctx, "On"), i18n.Tc(ctx, "Administrator"), i18n.Tc(ctx, "Second step"), i18n.Tc(ctx, "Last sign-in")}}
	if m != nil {
		rows.Columns = append(rows.Columns, i18n.Tc(ctx, "Answer"))
	}
	missing := map[string]*[5]int{} // by system: accounts, then what was not said of on, admin, second step, last sign-in
	var order []string
	for i := range r.Rows {
		x := &r.Rows[i]
		kind := "name"
		if strings.Contains(x.Name, "@") {
			kind = "email"
		}
		for _, a := range x.Accounts {
			n := missing[a.System]
			if n == nil {
				n = &[5]int{}
				missing[a.System] = n
				order = append(order, a.System)
			}
			n[0]++
			for j, no := range []bool{a.On == nil, a.Admin == nil, a.TwoStep == nil, a.LastSignIn.IsZero()} {
				if no {
					n[j+1]++
				}
			}
			admin := known(a.Admin)
			if a.AdminBy != "" {
				admin += " (" + person(a.AdminBy, "group") + ")"
			}
			login := "id"
			if strings.Contains(a.Login, "@") {
				login = "email"
			}
			row := []string{person(x.Name, kind), person(x.Email, "email"), a.System, person(a.Login, login), known(a.On), admin, known(a.TwoStep),
				cmp.Or(when(a.LastSignIn), i18n.Tc(ctx, "Not known"))}
			if m != nil {
				row = append(row, map[string]string{access.Keep: i18n.Tc(ctx, "Keep"), access.Remove: i18n.Tc(ctx, "Remove"), "": i18n.Tc(ctx, "No answer")}[m.Marks[a.Key]])
			}
			rows.Rows = append(rows.Rows, row)
		}
	}
	for _, s := range order {
		n := missing[s]
		for j, what := range []string{i18n.Tc(ctx, "On or off"), i18n.Tc(ctx, "Administrator"), i18n.Tc(ctx, "Second step"), i18n.Tc(ctx, "Last sign-in")} {
			if n[j+1] > 0 {
				add(i18n.Tc(ctx, "Not known"), i18n.Tc(ctx, "%s: for %d of %d in %s", what, n[j+1], n[0], s))
			}
		}
	}
	return &copies.Sheet{Title: title, Sections: []copies.Section{
		{Title: i18n.Tc(ctx, "About this list"), Columns: []string{i18n.Tc(ctx, "Field"), i18n.Tc(ctx, "Value")}, Rows: about}, rows}}
}

// accessSource is the review a copy is of: one kept here, or the table as it is now.
func (o *nodeOps) accessSource(ctx context.Context, src client.CopySource) (*access.Review, *access.Marks, error) {
	if src.Review != "" {
		return o.loadReview(ctx, src.Review)
	}
	t, _, _, err := o.accessTable(ctx)
	if err != nil {
		return nil, nil, err
	}
	if t == nil {
		return nil, nil, reviewProblem(ctx, access.ErrNobody)
	}
	q, err := accessQuery(t, *src.Access)
	if err != nil {
		return nil, nil, err
	}
	r, err := t.List(q)
	return r, nil, reviewProblem(ctx, err)
}

func (o *nodeOps) accessCopy(ctx context.Context, m *copies.Masker, c *copies.Copy, src client.CopySource) (string, error) {
	r, marks, err := o.accessSource(ctx, src)
	if err != nil {
		return "", err
	}
	c.Kind = copies.KindList
	c.Sheet = accessSheet(ctx, r, marks, m)
	c.Title = c.Sheet.Title + " " + r.Made.Local().Format(time.DateOnly)
	return c.Sheet.Title, nil
}

// maxPDFRows is the most accounts a PDF lists.
const maxPDFRows = 5000

// tooLongForPDF refuses a PDF nobody could read.
func tooLongForPDF(format string, sheet *copies.Sheet) error {
	n := 0
	for _, s := range sheet.Sections {
		n += len(s.Rows)
	}
	if format == copies.PDF && n > maxPDFRows {
		return client.Problemf(http.StatusBadRequest, "This list is too long for a PDF. Save it as a spreadsheet.")
	}
	return nil
}

// saveWithNames makes the file as it is, with people's names. Nothing of it is kept here.
func (o *nodeOps) saveWithNames(ctx context.Context, save client.CopySave) (client.CopyFile, error) {
	if save.Source.CheckUp != "" {
		return o.saveCheckUp(ctx, save)
	}
	if save.Source.Review == "" && save.Source.Access == nil {
		return client.CopyFile{}, client.Problemf(http.StatusBadRequest, "Only who has access, an access review and a check-up can be saved with names.")
	}
	r, marks, err := o.accessSource(ctx, save.Source)
	if err != nil {
		return client.CopyFile{}, err
	}
	sheet := accessSheet(ctx, r, marks, nil)
	if err := tooLongForPDF(save.Format, sheet); err != nil {
		return client.CopyFile{}, err
	}
	b, err := copies.File(save.Format, sheet, "", copies.Labels{Footer: i18n.Tc(ctx, "This file holds people's names. Share it only with those who need it."),
		Page: i18n.Tc(ctx, "Page %d of %d")})
	if err != nil {
		return client.CopyFile{}, err
	}
	return copyFile("", copies.FileName(sheet.Title, i18n.Tc(ctx, "with names"), save.Format, time.Now()), save.Format, b), nil
}
