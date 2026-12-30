// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import "time"

// ReportPage is the page a report makes: per system, a few figures compared with the period
// before, and short lists, in the person's language.
type ReportPage struct {
	// Plan is the plan the page was made from; a copy of the page names it.
	Plan  string `json:"plan,omitempty"`
	Title string `json:"title"`
	// Client is the name of the client whose systems alone the page is about, or "".
	Client string    `json:"client,omitempty"`
	Made   time.Time `json:"made"`
	// Period and Before are the period and the period before in words, such as
	// "1–30 November 2026"; Before is empty when nothing is compared.
	Period   string          `json:"period"`
	Before   string          `json:"before,omitempty"`
	From     string          `json:"from"`
	To       string          `json:"to"`
	Sections []ReportSection `json:"sections"`
}

// ReportSection is what one system adds to a report.
type ReportSection struct {
	Says      []string       `json:"says,omitempty"`
	Title     string         `json:"title"`
	Connector string         `json:"connector,omitempty"`
	Family    string         `json:"family,omitempty"`
	Figures   []ReportFigure `json:"figures"`
	Lists     []ReportList   `json:"lists"`
	Problem   string         `json:"problem,omitempty"`
	Note      string         `json:"note,omitempty"`
}

// ReportFigure is one number of a report, with its value in the period before and the change,
// such as "+3 (+25%)".
type ReportFigure struct {
	Group  string `json:"group,omitempty"`
	Label  string `json:"label"`
	Value  string `json:"value"`
	Was    string `json:"was,omitempty"`
	Change string `json:"change,omitempty"`
}

// ReportList is a short list of a report.
type ReportList struct {
	Label   string     `json:"label"`
	Columns []string   `json:"columns"`
	Rows    [][]string `json:"rows"`
	More    int        `json:"more,omitempty"`
	// Cut says Rows are the first of a longer list that nobody counted.
	Cut bool `json:"cut,omitempty"`
}
