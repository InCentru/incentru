// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/tasks"
)

// reportView is a report's page in the person's language. module gives a connector's module, for
// its own texts; nil leaves them in English.
func reportView(lang string, r *tasks.Report, module func(connector string) *contract.Module) *client.ReportPage {
	if r == nil {
		return nil
	}
	r = r.Gathered()
	v := &client.ReportPage{Plan: r.Plan, Title: i18n.T(lang, r.Title), Client: r.Client, Made: r.Made, Period: tasks.PeriodWords(lang, r.Period),
		From: r.Period.From, To: r.Period.To, Sections: []client.ReportSection{}}
	if r.Before.From != "" {
		v.Before = tasks.PeriodWords(lang, r.Before)
	}
	for _, s := range r.Sections {
		t := texts{lang: lang}
		if s.Connector != "" && module != nil {
			t.module = module(s.Connector)
		}
		sec := client.ReportSection{Title: s.Title, Says: s.Says, Connector: s.Connector, Family: s.Family,
			Figures: []client.ReportFigure{}, Lists: []client.ReportList{}}
		if s.Conn == "" {
			sec.Title = i18n.T(lang, s.Title)
		}
		if s.Note != "" {
			sec.Note = i18n.T(lang, s.Note)
		}
		if s.Problem != nil {
			sec.Problem = s.Problem.In(lang, t.fn())
		}
		for _, f := range s.Figures {
			fv := client.ReportFigure{Label: t.of(f.Label), Value: f.Value, Was: f.Was, Change: f.Change}
			if f.Group != "" {
				fv.Group = t.of(f.Group)
			}
			if f.Change == "no change" {
				fv.Change = i18n.T(lang, "no change")
			}
			sec.Figures = append(sec.Figures, fv)
		}
		for _, l := range s.Lists {
			lv := client.ReportList{Label: t.of(l.Label), Columns: []string{}, Rows: l.Cells(lang), More: l.More, Cut: l.Cut}
			for _, c := range l.Columns {
				lv.Columns = append(lv.Columns, t.of(c))
			}
			if lv.Rows == nil {
				lv.Rows = [][]string{}
			}
			sec.Lists = append(sec.Lists, lv)
		}
		v.Sections = append(v.Sections, sec)
	}
	return v
}
