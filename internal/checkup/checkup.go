// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package checkup holds what a check-up of a website or another system found: what to fix now, what
// is worth doing and what is fine. A finding is kept as a key and a few values; Words says it in
// plain words, so the app, the PDF, the command line and an AI tool all say the same thing.
package checkup

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/i18n"
)

// The groups of findings, in the order people see them.
const (
	FixNow     = "fix_now"
	WorthDoing = "worth_doing"
	Fine       = "fine"
)

// Groups are the groups in the order people see them.
var Groups = []string{FixNow, WorthDoing, Fine}

// Who can usually do what a finding asks for.
const (
	// You: the person reading, without anybody's help.
	You = "you"
	// WebsitePerson looks after the website's pages.
	WebsitePerson = "website"
	// Hosting is the company the website runs at.
	Hosting = "hosting"
	// DomainPerson looks after the domain and its DNS records.
	DomainPerson = "domain"
	// Admin is an administrator of the system.
	Admin = "admin"
)

// MaxItems is how many of a finding's items are kept; Count tells how many there are.
const MaxItems = 50

// Item is one thing a finding is about: a page, a link, an account, a file.
type Item struct {
	Title string `json:"title"`
	URL   string `json:"url,omitempty"`
	// FoundOn is the page a link was found on.
	FoundOn string `json:"found_on,omitempty"`
	// Status is the code a link answered with, 0 when it did not answer.
	Status int `json:"status,omitempty"`
}

// Finding is one thing a check-up found.
type Finding struct {
	Key string `json:"key"`
	// Site is the website or the domain the finding is about; "" for another system.
	Site   string            `json:"site,omitempty"`
	Group  string            `json:"group"`
	Who    string            `json:"who,omitempty"`
	Values map[string]string `json:"values,omitempty"`
	Items  []Item            `json:"items,omitempty"`
	// Count is how many items there are, also those that are not kept.
	Count int `json:"count,omitempty"`
	// Say is the sentence of a check whose words the system itself has. It takes the place of
	// the title.
	Say *i18n.Msg `json:"say,omitempty"`
	// Fix is what the system's own check says to do.
	Fix string `json:"fix,omitempty"`
}

// Set gives the finding its items, at most MaxItems of them, and their count.
func (f *Finding) Set(items []Item) {
	f.Count = len(items)
	f.Items = items[:min(len(items), MaxItems)]
}

// Skip is a check that could not be made, and why. It is never shown as fine.
type Skip struct {
	Key  string `json:"key"`
	Site string `json:"site,omitempty"`
	Why  string `json:"why"`
}

// Why a check was skipped.
const (
	// WhyDown: the website did not answer.
	WhyDown = "down"
	// WhyRobots: its robots.txt asks visitors like incentru not to read it.
	WhyRobots = "robots"
	// WhyRefused: it answered, and did not let incentru read it.
	WhyRefused = "refused"
	// WhyNoAnswer: whoever was asked, such as the DNS, did not answer.
	WhyNoAnswer = "no_answer"
	// WhyNotSaid: whoever was asked does not say.
	WhyNotSaid = "not_said"
	// WhyOutside: it cannot be seen from outside.
	WhyOutside = "outside"
	// WhyTime: there was no time left.
	WhyTime = "time"
	// WhyCertificate: the certificate is not trusted, so the pages were not read.
	WhyCertificate = "certificate"
	// WhyElsewhere: the address leads to another website.
	WhyElsewhere = "elsewhere"
	// WhyNoPage: there is no page at the address.
	WhyNoPage = "no_page"
	// WhyLocked: the locks on this computer do not allow it.
	WhyLocked = "locked"
)

// Result is what the checks gave.
type Result struct {
	Findings []Finding `json:"findings"`
	Skipped  []Skip    `json:"skipped,omitempty"`
	// Checked are the checks made to their end, as Mark names them. Only a check that was made
	// can tell that something was fixed.
	Checked []string `json:"checked,omitempty"`
	// Pages is how many pages were read, and Complete says that they were read without being cut
	// short.
	Pages    int  `json:"pages_checked,omitempty"`
	Complete bool `json:"complete"`
}

// Done notes that check was made to its end for site.
func (r *Result) Done(check, site string) {
	if m := Mark(check, site); !slices.Contains(r.Checked, m) {
		r.Checked = append(r.Checked, m)
	}
}

// Merge adds what o found.
func (r *Result) Merge(o Result) {
	r.Findings = append(r.Findings, o.Findings...)
	r.Skipped = append(r.Skipped, o.Skipped...)
	for _, c := range o.Checked {
		if !slices.Contains(r.Checked, c) {
			r.Checked = append(r.Checked, c)
		}
	}
	r.Pages += o.Pages
	r.Complete = r.Complete && o.Complete
}

// Sort puts the findings in the order people see them: by group, and as they came within one.
func (r *Result) Sort() {
	slices.SortStableFunc(r.Findings, func(a, b Finding) int {
		return slices.Index(Groups, a.Group) - slices.Index(Groups, b.Group)
	})
}

// FromOutput reads a result from the output of the website's check-up action.
func FromOutput(out map[string]any) (Result, error) {
	var r Result
	b, err := json.Marshal(out)
	if err != nil {
		return r, err
	}
	return r, json.Unmarshal(b, &r)
}

// In are the findings of a group.
func (r *Result) In(group string) []Finding {
	var out []Finding
	for _, f := range r.Findings {
		if f.Group == group {
			out = append(out, f)
		}
	}
	return out
}

// Sites are the websites and domains the findings are about.
func (r *Result) Sites() []string {
	var out []string
	for _, f := range r.Findings {
		if f.Site != "" && !slices.Contains(out, f.Site) {
			out = append(out, f.Site)
		}
	}
	return out
}

// Subject is what was checked: a connection, or a website's address nobody added.
type Subject struct {
	Conn string `json:"conn,omitempty"`
	Name string `json:"name"`
	// Address is the website's address when there is no connection.
	Address string `json:"address,omitempty"`
}

// Key tells one subject from another.
func (s Subject) Key() string {
	if s.Conn != "" {
		return "conn:" + s.Conn
	}
	return "address:" + strings.ToLower(s.Address)
}

// Page is one check-up. It never changes once it is made.
type Page struct {
	ID      string    `json:"id"`
	Subject Subject   `json:"subject"`
	Made    time.Time `json:"made"`
	// Website says the subject is a website, so there are no people's names on the page.
	Website bool `json:"website,omitempty"`
	// Routine says a routine made it.
	Routine bool `json:"routine,omitempty"`
	Result
	// Before is the id of the check-up this one was compared with, and Change what is different.
	Before string  `json:"before,omitempty"`
	Change *Change `json:"change,omitempty"`
	// Open are the things to fix an earlier check-up found and this one could not check again.
	Open []Point `json:"open,omitempty"`
}

// NewID makes a check-up's id.
func NewID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ValidID reports whether id has the form of a check-up's id.
func ValidID(id string) bool {
	b, err := hex.DecodeString(id)
	return err == nil && len(b) == 16 && id == strings.ToLower(id)
}
