// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/copies"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/tasks"
)

// reportTime is how long one client's report takes at most, with its email.
const reportTime = 5 * time.Minute

// ClientReport is one client's report in a run: what was made of that client's systems alone, and
// whom it was sent to.
type ClientReport struct {
	Client string `json:"client"`
	Name   string `json:"name"`
	// Page has people's details replaced; Copy is the copy of it, a PDF, that can put them back.
	Page *tasks.Report `json:"page,omitempty"`
	Copy string        `json:"copy,omitempty"`
	To   []string      `json:"to,omitempty"`
	Sent time.Time     `json:"sent,omitzero"`
	// Problem says why it was not made or not sent.
	Problem *i18n.Msg `json:"problem,omitempty"`
}

// clientReports makes each client's report and sends it. One that fails leaves the others to go
// out: the run then says which failed.
func (e *Engine) clientReports(ctx context.Context, r contract.Routine, run *Run, d contract.DoReports) {
	var list []local.Customer
	failed := false
	switch {
	case len(d.Clients) > 0:
		for _, which := range d.Clients {
			if c, ok := e.client(which); ok {
				list = append(list, c)
				continue
			}
			failed = true
			run.Did = append(run.Did, i18n.F("A client this routine names is not here any more."))
		}
	case e.cfg.Clients != nil:
		list = e.cfg.Clients()
	}
	way, _ := e.emailWay()
	otherwise := e.recipients(r, d.To, way.To)
	sent := 0
	for _, c := range list {
		if ids, err := e.clientSystems(ctx, c.ID); err != nil || len(ids) == 0 {
			continue
		}
		rep := e.clientReport(ctx, run, d.Report, c, way, otherwise)
		run.Reports = append(run.Reports, rep)
		switch {
		case rep.Problem != nil:
			failed = true
			run.Did = append(run.Did, i18n.F("The report of %s did not go out: %s", i18n.V(c.Name), *rep.Problem))
		default:
			sent++
		}
		run.Worked = run.Worked || rep.Page != nil
		// What is done is kept at once: the run may end before the last client.
		so := *run
		so.State = StateRunning
		if err := e.st.saveRun(&so); err != nil {
			e.cfg.Log.Warn("the routine run cannot be kept", "error", err)
		}
	}
	if sent > 0 {
		run.Did = append(run.Did, i18n.F("Sent %s.", i18n.P(sent, "%d client its report", "%d clients their reports")))
	}
	if len(run.Reports) == 0 && !failed {
		run.Did = append(run.Did, i18n.F("No client has any systems yet."))
	}
	if failed {
		run.State = StateFailed
	}
}

// clientReport makes one client's report from that client's connections, and nothing else, and
// sends it to the client's addresses, or to otherwise when it has none.
func (e *Engine) clientReport(ctx context.Context, run *Run, report string, c local.Customer, way local.ReachWay, otherwise []string) ClientReport {
	ctx, cancel := context.WithTimeout(ctx, reportTime)
	defer cancel()
	rep := ClientReport{Client: c.ID, Name: c.Name, To: c.Emails}
	if len(rep.To) == 0 {
		rep.To = otherwise
	}
	fail := func(err error) ClientReport {
		m := i18n.V(err.Error())
		rep.Problem = &m
		return rep
	}
	page, err := e.reportOf(ctx, run, report, c)
	if err != nil {
		return fail(err)
	}
	masked, id, pdf, err := e.keepReport(page)
	rep.Page, rep.Copy = masked, id
	if err != nil {
		return fail(errors.New(i18n.T(e.cfg.Lang(), "the report could not be saved as a PDF")))
	}
	if err := e.sendReport(ctx, run, way, &rep, pdf); err != nil {
		return fail(err)
	}
	return rep
}

// reportOf is the report's page about the client's connections alone.
func (e *Engine) reportOf(ctx context.Context, run *Run, report string, c local.Customer) (*tasks.Report, error) {
	only, err := e.clientSystems(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	if report == "" {
		report = tasks.PrefixRecipe + contract.RecipeReport
	}
	by := tasks.By{Tool: activity.RoutineTool, RoutineRun: run.ID, Routine: run.Name}
	p, err := e.cfg.Tasks.Plan(ctx, report, tasks.Request{Only: only, Client: c.Name, By: by}, nil)
	if err != nil {
		var in *tasks.InputError
		if errors.As(err, &in) {
			return nil, errors.New(i18n.T(e.cfg.Lang(), "none of the client's systems has anything for this report"))
		}
		return nil, err
	}
	page := e.cfg.Tasks.Report(ctx, p)
	if page == nil {
		return nil, fmt.Errorf("the task %q makes no report", report)
	}
	return page, nil
}

// words are the details a copy replaces wherever they are: the owner's own words and the people
// st knows.
func (e *Engine) words(st *index.Store) []copies.Word {
	var own []copies.Word
	if e.cfg.OwnWords != nil {
		own = e.cfg.OwnWords()
	}
	return append(own, copies.KnownPeople(st)...)
}

// keepReport gives the page with people's details replaced, and keeps it as a PDF copy that can
// put them back.
func (e *Engine) keepReport(page *tasks.Report) (masked *tasks.Report, id string, pdf []byte, err error) {
	var st *index.Store
	if e.cfg.Index != nil {
		st = e.cfg.Index()
	}
	lang := e.cfg.Lang()
	masked, c := page.Masked(lang, e.words(st), e.cfg.Now())
	if e.cfg.Env == nil {
		return masked, "", nil, nil
	}
	c.Format = copies.PDF
	b, err := copies.File(copies.PDF, c.Sheet, c.ID, reportLabels(lang))
	if err == nil {
		c.Hashes = []string{copies.Hash(b)}
		err = copies.NewStore(e.cfg.State, e.cfg.Env).Save(c)
	}
	if err != nil {
		e.cfg.Log.Warn("the report cannot be kept as a PDF", "error", err)
		return masked, "", nil, err
	}
	return masked, c.ID, b, nil
}

// reportFile is the report as an email's attachment.
func reportFile(lang string, page *tasks.Report, pdf []byte) map[string]any {
	return map[string]any{"name": copies.Slug(page.Heading(lang)) + "-" + page.Period.From + ".pdf",
		"content_type": "application/pdf", "data": base64.StdEncoding.EncodeToString(pdf)}
}

// sendReport emails a client's report. The message holds that report and nothing else of the run,
// which names the other clients.
func (e *Engine) sendReport(ctx context.Context, run *Run, way local.ReachWay, rep *ClientReport, pdf []byte) error {
	lang := e.cfg.Lang()
	body := rep.Page.Text(lang, nil)
	var files []any
	if len(pdf) > 0 && e.canAttach(ctx, way) {
		files = append(files, reportFile(lang, rep.Page, pdf))
		body += "\n" + i18n.T(lang, "The report is attached as a PDF. Names and email addresses of people in it are replaced.") + "\n"
	}
	subject := rep.Page.Heading(lang) + ", " + tasks.PeriodWords(lang, rep.Page.Period)
	if err := e.email(ctx, run, way, rep.To, subject, body, files); err != nil {
		return err
	}
	rep.Sent = e.cfg.Now()
	return nil
}

// SendReport sends a client's report of a run again, as it was made: to the addresses the client
// has now, or to those it went to when the client has none.
func (e *Engine) SendReport(ctx context.Context, runID, client string) (*Run, error) {
	run, err := e.Run(runID)
	if err != nil {
		return nil, err
	}
	if run.State == StateRunning {
		return nil, ErrRunning // the run keeps its reports as it makes them
	}
	i := slices.IndexFunc(run.Reports, func(r ClientReport) bool { return r.Client == client })
	if i < 0 || run.Reports[i].Page == nil {
		return nil, fmt.Errorf("the report of client %q: %w", client, ErrNotFound)
	}
	rep := run.Reports[i]
	if c, ok := e.client(client); ok && len(c.Emails) > 0 {
		rep.To = c.Emails
	}
	way, _ := e.emailWay()
	if len(rep.To) == 0 {
		rep.To = way.To
	}
	var pdf []byte
	if rep.Copy != "" && e.cfg.Env != nil {
		if c, err := copies.NewStore(e.cfg.State, e.cfg.Env).Load(rep.Copy); err == nil && c.Sheet != nil {
			if pdf, err = copies.File(copies.PDF, c.Sheet, c.ID, reportLabels(e.cfg.Lang())); err != nil {
				return nil, err
			}
		}
	}
	rep.Problem = nil
	sendErr := e.sendReport(ctx, run, way, &rep, pdf)
	if sendErr != nil {
		m := i18n.V(sendErr.Error())
		rep.Problem = &m
	}
	run.Reports[i] = rep
	if run.State == StateFailed && !slices.ContainsFunc(run.Reports, func(r ClientReport) bool { return r.Problem != nil }) {
		run.State = StateDone
	}
	if err := e.st.saveRun(run); err != nil {
		return nil, err
	}
	return run, sendErr
}

// ReportNow is a client's report as it is now, with people's details replaced, and its PDF. It is
// sent to nobody.
func (e *Engine) ReportNow(ctx context.Context, client string) (*tasks.Report, []byte, error) {
	c, ok := e.client(client)
	if !ok {
		return nil, nil, fmt.Errorf("client %q: %w", client, ErrNotFound)
	}
	page, err := e.reportOf(ctx, &Run{Name: strings.TrimSpace(c.Name)}, "", c)
	if err != nil {
		return nil, nil, err
	}
	masked, _, pdf, err := e.keepReport(page)
	return masked, pdf, err
}
