// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package checkup

import (
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/secrets"
)

func page(findings []Finding, checked ...string) *Page {
	p := &Page{ID: NewID(), Subject: Subject{Conn: "c1", Name: "Website"}, Made: time.Now()}
	p.Findings, p.Checked = findings, checked
	return p
}

func links(urls ...string) Finding {
	f := Finding{Key: "broken_links", Site: "example.org", Group: WorthDoing}
	var items []Item
	for _, u := range urls {
		items = append(items, Item{Title: u, URL: u})
	}
	f.Set(items)
	return f
}

func TestCompareTellsWhatWasFixed(t *testing.T) {
	const site = "example.org"
	first := page([]Finding{links("/a", "/b"), {Key: "cert_soon", Site: site, Group: FixNow}, {Key: "mail_open", Site: site, Group: FixNow},
		{Key: "answers", Site: site, Group: Fine}})
	first.CompareWith(nil)
	if first.Change != nil {
		t.Error("the first check-up tells of a change")
	}

	// The certificate got worse, the mail better but not fine, and a link was fixed.
	second := page([]Finding{links("/b", "/c"), {Key: "cert_bad", Site: site, Group: FixNow}, {Key: "mail_part", Site: site, Group: WorthDoing}},
		Mark("broken_links", site), Mark("certificate", site), Mark("mail", site))
	second.CompareWith(first)
	if c := second.Change; len(c.Fixed) != 1 || c.Fixed[0].Item != "/a" || len(c.New) != 2 {
		t.Errorf("change = %+v", c)
	}

	// Checks that were not made fix nothing, and are remembered.
	third := page(nil, Mark("mail", site))
	third.CompareWith(second)
	if c := third.Change; len(c.Fixed) != 1 || c.Fixed[0].Key != "mail_part" || len(third.Open) != 3 {
		t.Errorf("change = %+v, open %+v", c, third.Open)
	}
	fourth := page([]Finding{links("/b")}, Mark("broken_links", site), Mark("certificate", site))
	fourth.CompareWith(third)
	if c := fourth.Change; len(c.Fixed) != 2 || len(c.New) != 0 || len(fourth.Open) != 0 {
		t.Errorf("change = %+v", c)
	}
	if got := ChangeWords(second.Change).English(); got != "1 fixed, 2 new" {
		t.Errorf("words = %q", got)
	}

	// With more items than are kept, the finding counts as one thing.
	many := links()
	many.Group, many.Count = WorthDoing, 80
	fifth := page([]Finding{many}, Mark("broken_links", site))
	fifth.CompareWith(fourth)
	if fifth.Change.Any() {
		t.Errorf("change = %+v", fifth.Change)
	}
}

func TestStoreKeepsTheLatest(t *testing.T) {
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	s := &Store{State: t.TempDir(), Env: env}
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var last *Page
	for i := range Keep + 3 {
		last = page([]Finding{{Key: "slow", Site: "example.org", Group: WorthDoing, Values: map[string]string{"seconds": "4.2"}}})
		last.Made = start.AddDate(0, 0, i)
		if err := s.Add(last); err != nil {
			t.Fatal(err)
		}
	}
	other := page(nil)
	other.Subject = Subject{Name: "example.org", Address: "Example.org"}
	if err := s.Add(other); err != nil {
		t.Fatal(err)
	}
	all, err := s.List()
	if err != nil || len(all) != Keep+1 {
		t.Fatalf("%d kept, %v", len(all), err)
	}
	got := s.Latest(last.Subject)
	if got == nil || got.ID != last.ID || got.Before == "" || got.Findings[0].Values["seconds"] != "4.2" {
		t.Errorf("latest = %+v", got)
	}
	if err := s.Delete(last.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(last.ID); err != ErrNone {
		t.Errorf("a deleted check-up: %v", err)
	}
	if _, err := s.Load("../secrets"); err != ErrNone {
		t.Errorf("a path as an id: %v", err)
	}
}

func TestEveryFindingHasWords(t *testing.T) {
	now := time.Now()
	for key := range checks {
		group := WorthDoing
		switch key {
		case "answers", "cert_ok", "http_moves", "domain_ok", "mail_ok", "visible", "links_ok", "titles_ok", "system_ok":
			group = Fine
		}
		title, means, do := Words(Finding{Key: key, Group: group, Count: 1, Values: map[string]string{"domain": "example.org"}}, now)
		if title.English() == key || group != Fine && (means.English() == "" || do.English() == "") {
			t.Errorf("%s: %q, %q, %q", key, title.English(), means.English(), do.English())
		}
	}
	for _, topic := range contract.WatchTopics {
		if HasTopic(topic) == Reports(topic) {
			t.Errorf("topic %s is neither told about nor left out", topic)
			continue
		}
		if !HasTopic(topic) {
			continue
		}
		f := Topic(topic, []Item{{Title: "x"}}, 1)
		title, means, do := Words(f, now)
		fine, _, _ := Words(Topic(topic, nil, 0), now)
		if f.Who == "" || WhoWords(f.Who).English() == "" || title.English() == "" || means.English() == "" || do.English() == "" || fine.English() == "" {
			t.Errorf("topic %s lacks words", topic)
		}
	}
}
