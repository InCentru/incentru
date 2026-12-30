// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/i18n"
)

func sitesReport(n int) *Report {
	r := &Report{Title: "Monthly report", Client: "Example Org", Period: Period{From: "2026-11-01", To: "2026-11-30"}, Before: Period{From: "2026-10-01", To: "2026-10-31"},
		Sections: []*Section{{Conn: "shop", Connector: "shop", Family: "shop", Title: "shop"}}}
	for i := range n {
		name := fmt.Sprintf("site-%d", i+1)
		r.Sections = append(r.Sections, &Section{Conn: name, Connector: "website", Family: "website", Title: name,
			Figures: []*Figure{{Group: "Website", Label: "Up", Value: "99.9%", Was: "98%"}, {Group: "Website", Label: "Checks", Value: "2880", Was: "2880"}},
			Lists:   []*List{{Label: "Times it was down", Columns: []string{"Site", "Minutes"}, Rows: [][]string{{name + ".example.org", "12"}}, More: 1}}})
	}
	return r
}

func TestSentencesOfManyWebsitesNameTheirWebsite(t *testing.T) {
	r := sitesReport(25)
	r.Sections[1].Says, r.Sections[2].Says = []string{"site-1 answers."}, []string{"It answers."}
	if says := r.Gathered().Sections[1].Says; !slices.Equal(says, []string{"site-1 answers.", "site-2: It answers."}) {
		t.Errorf("sentences: %q", says)
	}
}

func TestManyWebsitesAreOneTableOfAReport(t *testing.T) {
	few := sitesReport(3)
	if few.Gathered() != few {
		t.Error("three websites are gathered")
	}
	r := sitesReport(25)
	blocked := i18n.F("Not read")
	r.Sections[5].Problem = &blocked
	g := r.Gathered()
	if len(r.Sections) != 26 || len(g.Sections) != 3 {
		t.Fatalf("%d sections of %d", len(g.Sections), len(r.Sections))
	}
	all := g.Sections[1]
	if all.Title != "Websites" || g.Sections[2].Title != "site-5" || len(all.Lists) != 2 {
		t.Fatalf("sections: %+v", g.Sections)
	}
	if table := all.Lists[0]; len(table.Rows) != 24 || !slices.Equal(table.Columns, []string{"Website", "Up", "Checks"}) ||
		!slices.Equal(table.Cells("en")[0], []string{"site-1", "99.9% (was 98%)", "2880"}) {
		t.Errorf("table: %+v", all.Lists[0])
	}
	if down := all.Lists[1]; len(down.Rows) != 24 || !slices.Equal(down.Rows[0], []string{"site-1", "site-1.example.org", "12"}) || down.More != 24 {
		t.Errorf("times down: %+v", down)
	}
	if !slices.Equal(g.Gathered().Sections, g.Sections) {
		t.Error("a gathered page is gathered again")
	}
	if text := g.Text("en", nil); !strings.Contains(text, "Example Org: Monthly report\n") || !strings.Contains(text, "site-1 · Up: 99.9% (was 98%) · Checks: 2880") {
		t.Errorf("text:\n%s", text)
	}
	sheet := g.Sheet("en")
	if sheet.Title != "Example Org: Monthly report, 1–30 November 2026" || sheet.Sections[0].Title != "Websites: Each website" {
		t.Errorf("sheet: %q, %q", sheet.Title, sheet.Sections[0].Title)
	}
}
