// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/mail"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/tasks"
	"github.com/InCentru/incentru/internal/values"
)

// maxSites is the most websites added at once.
const maxSites = 500

// siteColumns are the columns of a list of websites.
type siteColumns struct{ address, name, client, email int }

// The names people give the columns of a list of websites, in English and Romanian, as
// tasks.FoldColumn gives them.
var (
	addressWords = []string{"address", "website", "websites", "website address", "web address", "site", "sites", "url", "urls", "link",
		"domain", "domains", "domain name", "adresa", "adresa site", "adresa web", "domeniu", "domenii", "pagina"}
	clientWords = []string{"client", "clients", "client name", "customer", "customer name", "company", "organisation", "organization",
		"clientul", "nume client", "numele clientului", "firma", "companie", "organizatie"}
	clientEmailWords = []string{"email", "e mail", "mail", "email address", "client email", "client e mail", "customer email", "contact",
		"contact email", "report to", "adresa de email", "adresa email", "email client", "emailul clientului"}
	siteNameWords = []string{"name", "site name", "website name", "system", "system name", "title", "nume", "numele", "nume site", "denumire", "titlu"}
)

func (o *nodeOps) ReadSites(ctx context.Context, file client.SitesFile) (client.SitesDraft, error) {
	name, b := file.Name, []byte(file.Text)
	if file.Data != "" {
		var err error
		if b, err = base64.StdEncoding.DecodeString(file.Data); err != nil {
			return client.SitesDraft{}, client.Problemf(http.StatusBadRequest, "The file could not be read. Choose it again.")
		}
	} else {
		name = "sites.csv"
	}
	draft, err := readSites(name, b, file.Sheet)
	if err != nil {
		return client.SitesDraft{}, err
	}
	_, d, err := o.open()
	if err != nil {
		return client.SitesDraft{}, err
	}
	draft.Rows = checkSites(i18n.From(ctx), d, draft.Rows)
	return draft, nil
}

// readSites reads the rows of a list of websites, as they are written.
func readSites(name string, b []byte, sheet string) (client.SitesDraft, error) {
	var none client.SitesDraft
	if len(b) > tasks.MaxListFile {
		return none, client.Problemf(http.StatusBadRequest, "The file is larger than %d MB.", tasks.MaxListFile>>20)
	}
	if filepath.Ext(name) == "" {
		name += ".csv"
	}
	if ext := strings.ToLower(filepath.Ext(name)); ext == ".txt" || ext == ".csv" {
		if rows := plainAddresses(string(b)); rows != nil {
			return limitSites(client.SitesDraft{Sheets: []string{}, Rows: rows})
		}
		name = strings.TrimSuffix(name, filepath.Ext(name)) + ".csv"
	}
	tables, err := connector.ReadTables(name, b)
	if err != nil {
		return none, client.Problemf(http.StatusBadRequest, "The list could not be read: %v", err)
	}
	tables = slices.DeleteFunc(tables, func(t connector.Table) bool { return len(t.Columns) == 0 })
	if len(tables) == 0 {
		return none, client.Problemf(http.StatusBadRequest, "There is no website address in the list.")
	}
	draft := client.SitesDraft{Sheets: []string{}, Rows: []client.SiteRow{}}
	t := tables[0]
	for _, one := range tables {
		draft.Sheets = append(draft.Sheets, one.Name)
		if one.Name == sheet {
			t = one
		}
	}
	draft.Sheet = t.Name
	rows, cols := t.Rows, siteColumnsOf(t.Columns)
	if slices.ContainsFunc(t.Columns, isAddress) { // the first row is a website, not the columns' names
		rows = append([][]string{t.Columns}, t.Rows...)
		cols = guessSiteColumns(rows)
	}
	if cols.address < 0 {
		return none, client.Problemf(http.StatusBadRequest,
			"No column of the list has website addresses. Call it Address, or give only the addresses, one on each line.")
	}
	for _, r := range rows {
		cell := func(i int) string {
			if i < 0 || i >= len(r) {
				return ""
			}
			return strings.TrimSpace(r[i])
		}
		row := client.SiteRow{N: len(draft.Rows) + 1, Address: cell(cols.address), Name: cell(cols.name), Client: cell(cols.client), Email: cell(cols.email)}
		if row.Address == "" && row.Name == "" && row.Client == "" {
			continue
		}
		draft.Rows = append(draft.Rows, row)
	}
	if t.Cut {
		return none, tooManySites(len(draft.Rows))
	}
	return limitSites(draft)
}

func tooManySites(n int) error {
	return client.Problemf(http.StatusBadRequest, "There are %d websites in the list. Add at most %d at once.", n, maxSites)
}

func limitSites(d client.SitesDraft) (client.SitesDraft, error) {
	switch {
	case len(d.Rows) > maxSites:
		return client.SitesDraft{}, tooManySites(len(d.Rows))
	case len(d.Rows) == 0:
		return client.SitesDraft{}, client.Problemf(http.StatusBadRequest, "There is no website address in the list.")
	}
	return d, nil
}

func isAddress(s string) bool {
	if strings.Contains(s, "@") {
		return false
	}
	_, err := connector.WebsiteAddress(s)
	return err == nil
}

// plainAddresses are the rows of a text that is nothing but website addresses, on lines or
// separated by commas or spaces, or nil when the text holds anything else. One word that is not
// an address does not make a list something else: it is a row to correct.
func plainAddresses(text string) []client.SiteRow {
	words := strings.FieldsFunc(strings.TrimPrefix(text, "\ufeff"), func(r rune) bool { return strings.ContainsRune(" \t\r\n,;\"", r) })
	var rows []client.SiteRow
	good := 0
	for _, w := range words {
		if isAddress(w) {
			good++
		}
		rows = append(rows, client.SiteRow{N: len(rows) + 1, Address: w})
	}
	// Any line with an address and more is a table, which has columns.
	for line := range strings.Lines(text) {
		cells := strings.FieldsFunc(line, func(r rune) bool { return strings.ContainsRune("\t,;", r) })
		some, all := false, true
		for _, c := range cells {
			if c = strings.TrimSpace(c); c == "" {
				continue
			}
			for w := range strings.FieldsSeq(c) {
				ok := isAddress(strings.Trim(w, `"`))
				some, all = some || ok, all && ok
			}
		}
		if some && !all {
			return nil
		}
	}
	if good == 0 || !isAddress(words[0]) {
		return nil
	}
	return rows
}

func siteColumnsOf(columns []string) siteColumns {
	c := siteColumns{-1, -1, -1, -1}
	for i, name := range columns {
		name = tasks.FoldColumn(name)
		for _, w := range []struct {
			words []string
			to    *int
		}{{addressWords, &c.address}, {clientWords, &c.client}, {clientEmailWords, &c.email}, {siteNameWords, &c.name}} {
			if *w.to < 0 && slices.Contains(w.words, name) {
				*w.to = i
				break
			}
		}
	}
	return c
}

// guessSiteColumns finds the columns of rows without names from what is in them.
func guessSiteColumns(rows [][]string) siteColumns {
	c := siteColumns{-1, -1, -1, -1}
	var left []int
	for i, cell := range rows[0] {
		switch cell = strings.TrimSpace(cell); {
		case c.address < 0 && isAddress(cell):
			c.address = i
		case c.email < 0 && strings.Contains(cell, "@"):
			c.email = i
		case cell != "":
			left = append(left, i)
		}
	}
	switch {
	case len(left) >= 2:
		c.name, c.client = left[0], left[1]
	case len(left) == 1:
		// A column that repeats itself says who the websites are for.
		seen := map[string]bool{}
		c.name = left[0]
		for _, r := range rows {
			if left[0] >= len(r) {
				continue
			}
			v := strings.ToLower(strings.TrimSpace(r[left[0]]))
			if v != "" && seen[v] {
				c.name, c.client = -1, left[0]
				break
			}
			seen[v] = true
		}
	}
	return c
}

// bareAddress is an address as two are compared: without the scheme, www. and the last slash.
func bareAddress(a string) string {
	if _, rest, ok := strings.Cut(a, "://"); ok {
		a = rest
	}
	return strings.TrimPrefix(strings.ToLower(strings.TrimRight(a, "/")), "www.")
}

var (
	notNameChars = regexp.MustCompile(`[^a-z0-9_-]+`)
	ipv4         = regexp.MustCompile(`^\d{1,3}(\.\d{1,3}){3}$`)
)

// siteSystemName is a free name for a website's system: the one asked for, or one made from the
// address.
func siteSystemName(want, address string, taken map[string]bool) string {
	base := want
	if base == "" {
		host, path, _ := strings.Cut(bareAddress(address), "/")
		host, port, _ := strings.Cut(host, ":")
		switch {
		case host == "localhost" || ipv4.MatchString(host) || strings.HasPrefix(host, "["):
			base = "website"
		default:
			base = strings.Trim(host+"-"+port+"-"+path, "-/")
		}
	}
	base = strings.ToLower(values.ASCIIFold(base))
	base = strings.TrimLeft(notNameChars.ReplaceAllString(base, "-"), "-_")
	base = cmp.Or(strings.TrimRight(base[:min(len(base), 57)], "-"), "website")
	name := base
	for n := 2; taken[name]; n++ {
		name = fmt.Sprintf("%s-%d", base, n)
	}
	return name
}

// checkSites says of each row whether its website can be added, and gives it its system's name.
func checkSites(lang string, d local.Data, rows []client.SiteRow) []client.SiteRow {
	taken, watched, seen := map[string]bool{}, map[string]string{}, map[string]bool{}
	for _, c := range d.Connections {
		taken[c.Name] = true
		if c.Connector == websiteKey {
			for _, a := range connector.WebsiteAddresses(c.Config) {
				watched[bareAddress(a)] = c.Name
			}
		}
	}
	out := make([]client.SiteRow, 0, len(rows))
	for i, r := range rows {
		r.N, r.State, r.Why = cmp.Or(r.N, i+1), client.SiteReady, ""
		r.Client = strings.Join(strings.Fields(r.Client), " ")
		r.Email = strings.TrimSpace(r.Email)
		wrong := func(format string, a ...any) { r.State, r.Why = client.SiteWrong, i18n.T(lang, format, a...) }
		address, err := connector.WebsiteAddress(r.Address)
		bare := bareAddress(address)
		switch {
		case r.Address == "":
			wrong("There is no address.")
		case err != nil || strings.Contains(r.Address, "@"):
			wrong("%q is not a website address.", r.Address)
		case watched[bare] != "":
			r.Address, r.State, r.Why = address, client.SiteExists, i18n.T(lang, "%s checks it already.", watched[bare])
		case seen[bare]:
			r.Address, r.State, r.Why = address, client.SiteTwice, i18n.T(lang, "It is in the list twice.")
		case r.Client != "" && !local.ValidClientName(r.Client):
			wrong("A client's name has 1 to %d characters.", local.MaxClientName)
		case r.Email != "" && !isEmail(r.Email):
			wrong("%q is not an email address.", r.Email)
		default:
			r.Address, seen[bare] = address, true
			r.Name = siteSystemName(r.Name, address, taken)
			taken[r.Name] = true
		}
		out = append(out, r)
	}
	return out
}

func isEmail(a string) bool {
	p, err := mail.ParseAddress(a)
	return err == nil && p.Address == a
}

func (o *nodeOps) AddSites(ctx context.Context, req client.SitesRequest) (client.SitesAdded, error) {
	if len(req.Rows) > maxSites {
		return client.SitesAdded{}, tooManySites(len(req.Rows))
	}
	store, d, err := o.open()
	if err != nil {
		return client.SitesAdded{}, err
	}
	ic, err := loadImportContext(o.directory)
	if err != nil {
		return client.SitesAdded{}, err
	}
	for i := range req.Rows {
		req.Rows[i].Client = cmp.Or(strings.TrimSpace(req.Rows[i].Client), req.Client)
	}
	known := knownConnectors(o.directory, nil)
	res := client.SitesAdded{Added: []string{}, Clients: []string{}, Left: []client.SiteRow{}}
	var first string
	err = store.Change(func(now *local.Data) error {
		d = *now
		var base *local.Connection
		for _, r := range checkSites(i18n.From(ctx), d, req.Rows) {
			if r.State != client.SiteReady {
				res.Left = append(res.Left, r)
				continue
			}
			if base == nil { // what the owner's locks allow is the same for all of them
				c, _, err := o.buildConnection(store, d, ic, client.ConnectionEdit{New: true, Name: r.Name, Connector: websiteKey,
					Set: map[string]any{"addresses": r.Address}})
				if err != nil {
					return err
				}
				base = &c
			}
			c := *base
			c.ID, c.Name, c.Config = local.NewID(), r.Name, maps.Clone(base.Config)
			c.Config["addresses"] = r.Address
			c.Created = time.Now().UTC()
			c.Updated = c.Created
			if r.Client != "" {
				k, ok := d.ClientByName(r.Client)
				var err error
				if !ok {
					k, err = d.AddClient(r.Client, []string{r.Email})
					res.Clients = append(res.Clients, k.Name)
				} else if r.Email != "" && (len(k.Emails) == 0 || slices.Contains(res.Clients, k.Name)) {
					k, err = d.SetClient(k.ID, k.Name, append(slices.Clone(k.Emails), r.Email))
				}
				if err != nil {
					return err
				}
				c.Client = k.ID
			}
			d.Connections = append(d.Connections, c)
			applyRecommended(&d, c, known)
			res.Added = append(res.Added, c.Name)
			first = cmp.Or(first, c.ID)
		}
		if len(res.Added) == 0 {
			return errNoSites
		}
		*now = d
		return nil
	})
	if errors.Is(err, errNoSites) {
		return client.SitesAdded{}, client.Problemf(http.StatusBadRequest, "None of these websites can be added.")
	}
	if err != nil {
		return client.SitesAdded{}, clientProblem(err)
	}
	// One routine covers every website, so asking for the first of them is enough.
	if err := o.tellDown(first); err != nil {
		o.log.Warn("the check that tells when a website is down could not be turned on", "error", err)
	}
	return res, nil
}

var errNoSites = errors.New("no website can be added")
