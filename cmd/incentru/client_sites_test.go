// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/client"
)

func readText(t *testing.T, ops *nodeOps, text string) []client.SiteRow {
	t.Helper()
	d, err := ops.ReadSites(context.Background(), client.SitesFile{Text: text})
	if err != nil {
		t.Fatal(err)
	}
	return d.Rows
}

func siteLine(r client.SiteRow) string {
	return strings.Join([]string{r.Address, r.Name, r.Client, r.Email, r.State}, "|")
}

func TestAListOfWebsitesIsReadWithAndWithoutColumns(t *testing.T) {
	ops := testOps(t, nil)
	for name, c := range map[string]struct {
		text string
		want []string
	}{
		"only addresses": {"example.org\nhttps://www.example.com/, shop.example.net", []string{
			"example.org|example-org|||ready", "www.example.com|example-com|||ready", "shop.example.net|shop-example-net|||ready"}},
		"a word that is no address": {"example.org\nexample\n", []string{"example.org|example-org|||ready", "example||||wrong"}},
		"columns": {"Client;Website;E-mail;Name\nExample Org;example.org;ana@example.org;Main site\n;example.com;;\n", []string{
			"example.org|main-site|Example Org|ana@example.org|ready", "example.com|example-com|||ready"}},
		"one column with a title": {"Website\nexample.org\n", []string{"example.org|example-org|||ready"}},
		"no titles, clients repeat": {"example.org,Example Org\nexample.com,Example Org\n", []string{
			"example.org|example-org|Example Org||ready", "example.com|example-com|Example Org||ready"}},
		"twice":                {"example.org\nhttps://www.example.org/\n", []string{"example.org|example-org|||ready", "www.example.org||||twice"}},
		"not an email address": {"Address,Client,Email\nexample.org,Example Org,ana\n", []string{"example.org||Example Org|ana|wrong"}},
	} {
		t.Run(name, func(t *testing.T) {
			var got []string
			for _, r := range readText(t, ops, c.text) {
				got = append(got, siteLine(r))
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("got  %q\nwant %q", got, c.want)
			}
		})
	}
	var many strings.Builder
	for i := range maxSites + 1 {
		fmt.Fprintf(&many, "site%d.example.org\n", i)
	}
	if _, err := ops.ReadSites(context.Background(), client.SitesFile{Text: many.String()}); err == nil || !strings.Contains(err.Error(), "at most 500") {
		t.Errorf("501 websites: %v", err)
	}
	if _, err := ops.ReadSites(context.Background(), client.SitesFile{Text: "Name,Client\nMain,Example Org\n"}); err == nil {
		t.Error("a list without addresses was taken")
	}
}

func TestWebsitesAreAddedAtOnceUnderTheirClients(t *testing.T) {
	ctx := context.Background()
	ops := testOps(t, nil)
	if _, err := ops.AddClient(ctx, client.CustomerEdit{Name: "Example Org"}); err != nil {
		t.Fatal(err)
	}
	rows := readText(t, ops, "Address,Client,Email\nexample.org,example org,ana@example.org\nexample.com,Sample Shop,dan@example.com\nexample.net,,\nbad,,\n")
	got, err := ops.AddSites(ctx, client.SitesRequest{Rows: rows, Client: "Sample Shop"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Added) != 3 || !slices.Equal(got.Clients, []string{"Sample Shop"}) || len(got.Left) != 1 {
		t.Fatalf("added %+v", got)
	}
	clients, err := ops.Clients(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if s := fmt.Sprint(clients[0].Name, clients[0].Emails, clients[0].Systems, clients[1].Name, clients[1].Emails, clients[1].Systems); s !=
		"Example Org[ana@example.org] [example-org]Sample Shop[dan@example.com] [example-com example-net]" {
		t.Errorf("clients: %s", s)
	}
	conns, err := ops.Connections(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, c := range conns {
		ids[c.ID] = true
		if c.Connector != websiteKey || c.Client == "" || c.Config["addresses"] != c.Host {
			t.Errorf("%+v", c)
		}
	}
	if len(ids) != 3 {
		t.Errorf("%d ids for 3 systems", len(ids))
	}
	items, err := ops.Routines(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(items); n != 1 {
		t.Errorf("%d routines, want the one that tells when a website is down", n)
	}
	if rows = readText(t, ops, "http://example.org\n"); rows[0].State != client.SiteExists || !strings.Contains(rows[0].Why, "example-org") {
		t.Errorf("a website that is there: %+v", rows[0])
	}
	if _, err := ops.AddSites(ctx, client.SitesRequest{Rows: rows}); err == nil {
		t.Error("a website that is there was added again")
	}
	// Removing a client leaves its systems.
	if err := ops.RemoveClient(ctx, clients[1].ID); err != nil {
		t.Fatal(err)
	}
	if conns, _ = ops.Connections(ctx); len(conns) != 3 || conns[1].Client != "" {
		t.Errorf("after removing the client: %+v", conns)
	}
	none := ""
	v, err := ops.SaveConnection(ctx, client.ConnectionEdit{Name: "example-org", Client: &none})
	if err != nil || v.Client != "" {
		t.Errorf("taking a system out: %+v, %v", v, err)
	}
}

func TestClientsMoveInASetupFile(t *testing.T) {
	ctx := context.Background()
	a, b := testOps(t, nil), testOps(t, nil)
	if _, err := a.AddSites(ctx, client.SitesRequest{Rows: []client.SiteRow{
		{Address: "example.org", Client: "Example Org", Email: "ana@example.org"}, {Address: "example.com", Client: "Sample Shop"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddClient(ctx, client.CustomerEdit{Name: "sample shop"}); err != nil {
		t.Fatal(err)
	}
	p, err := collectSetup(a.directory)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := applySetup(ctx, b.directory, p, false, false, nil); err != nil {
		t.Fatal(err)
	}
	clients, err := b.Clients(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if s := fmt.Sprint(clients); len(clients) != 2 || clients[0].Emails[0] != "ana@example.org" ||
		!slices.Equal(clients[1].Systems, []string{"example-com"}) || clients[1].Name != "sample shop" {
		t.Errorf("clients after the import: %s", s)
	}
}

func TestClientsFromTheCommandLine(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	getenv := func(string) string { return "" }
	do := func(want int, args ...string) string {
		t.Helper()
		var out, errs bytes.Buffer
		if code := run(context.Background(), append(args, "--state-dir", dir), &out, &errs, getenv); code != want {
			t.Fatalf("%v: exit %d, %s%s", args, code, &out, &errs)
		}
		return out.String() + errs.String()
	}
	list := filepath.Join(t.TempDir(), "sites.csv")
	if err := os.WriteFile(list, []byte("Address,Client\nexample.org,Example Org\nexample.com,\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	do(2, "connection", "add-many", list)
	if out := do(0, "connection", "add-many", list, "--client", "Sample Shop", "--yes"); !strings.Contains(out, "added 2; new clients: Example Org, Sample Shop") {
		t.Error(out)
	}
	do(0, "clients", "set", "Sample Shop", "--email", "dan@example.com", "--system", "example-org", "--name", "Shop")
	if out := do(0, "clients", "list"); !strings.Contains(out, "Shop         2        dan@example.com") {
		t.Error(out)
	}
	do(0, "connection", "set", "example-org", "--client", "Example Org")
	if out := do(0, "connection", "list", "--client", "example org"); !strings.Contains(out, "example-org") || strings.Contains(out, "example-com") {
		t.Error(out)
	}
	do(1, "clients", "remove", "Nobody")
	do(0, "clients", "remove", "Shop")
}
