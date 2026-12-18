// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/InCentru/incentru/contract"
	"io"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/demo"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/integrations"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
)

const demoUsage = `Usage: incentru demo [options]

Start Example Org's sample systems on this machine: an LDAP directory, a helpdesk API and a
website with an online shop, all invented. They are added as the local connections
demo-directory, demo-api, demo-website, demo-wordpress and demo-shop, with fresh credentials
encrypted on this machine, and run until you stop this command (Ctrl-C). No account is needed and
none of the demo's data leaves the machine. The InCentru Client (run "incentru") starts and stops
the same demo with a button.

The website runs WordPress with a WooCommerce shop. demo-wordpress and demo-shop reach it through
the wordpress and woocommerce integrations; when those are not installed, the demo downloads them
from the marketplace first (only the integrations are downloaded; nothing is sent). Without them,
it starts without those two connections.

When the sample WebAssembly connectors in examples/wasm are installed (incentru integrations
install --dev), the demo also adds demo-helpdesk-go and demo-helpdesk-rust, which reach the same
helpdesk through them.

Then connect your AI tool with "incentru setup <tool>", and ask it: who in Example Org
has no manager?

Options:
`

// The demo's connection names.
const (
	demoDirectoryName = "demo-directory"
	demoAPIName       = "demo-api"
	demoSiteName      = "demo-website"
	demoWordPressName = "demo-wordpress"
	demoShopName      = "demo-shop"
)

// demoSiteIntegrations are the marketplace integrations that reach the demo website's WordPress and
// shop, by connector key, with the connection the demo adds for each.
var demoSiteIntegrations = [][2]string{{"wordpress", demoWordPressName}, {"woocommerce", demoShopName}}

// demoMissingIntegrations says what the demo leaves out when the integrations for its website could
// not be installed. It is written in English and shown in the Client's language.
var demoMissingIntegrations = i18n.T(i18n.English, "The WordPress and shop parts of Example Org need their integrations, and they couldn't be downloaded. The website checks, staff directory and helpdesk work without them.")

// demoAddresses are where the sample systems listen.
type demoAddresses struct{ directory, api, site string }

// demoInstall installs a marketplace integration by key.
type demoInstall func(ctx context.Context, key string) error

// marketInstall installs integrations from the marketplace into the state directory.
func marketInstall(directory string, getenv func(string) string) demoInstall {
	return func(ctx context.Context, key string) error {
		_, err := integrations.Install(ctx, marketSource(directory, getenv), integrations.Dir(directory), key, "")
		return err
	}
}

// demoNames are the demo connections in data, in the order the demo adds them.
func demoNames(data local.Data) []string {
	all := []string{demoDirectoryName, demoAPIName, demoSiteName}
	for _, si := range demoSiteIntegrations {
		all = append(all, si[1])
	}
	for _, ck := range slices.Sorted(maps.Keys(demoSamples)) {
		all = append(all, demoSamples[ck])
	}
	var out []string
	for _, n := range all {
		if data.Find(n) >= 0 {
			out = append(out, n)
		}
	}
	return out
}

// demoSamples are the sample WebAssembly connectors for the demo helpdesk, by connector key, and
// the connections the demo adds for those installed (incentru integrations install --dev).
var demoSamples = map[string]string{
	"example_helpdesk_go":   "demo-helpdesk-go",
	"example_helpdesk_rust": "demo-helpdesk-rust",
}

// demoSystems are the running sample systems and the connections that reach them.
type demoSystems struct {
	directoryAddress, apiAddress, siteAddress string
	directory                                 *demo.Directory
	api                                       *demo.API
	site                                      *demo.Site
	errs                                      chan error
	// notice says, in plain words, what the demo left out, if anything.
	notice string
}

// startDemo starts the sample systems on the addresses given and points the demo connections at
// them, with credentials made for this run. Each line of log is a request a system received. The
// website's WordPress and shop are reached through marketplace integrations: install fetches those
// not installed yet (nil leaves them out), and the demo starts without them when they can't be had.
func startDemo(ctx context.Context, store *local.Store, directory, locksFile string, getenv func(string) string,
	addrs demoAddresses, install demoInstall, log func(string)) (*demoSystems, error) {
	password, key := randomSecret(), randomSecret()
	appPassword, consumerKey, consumerSecret := wpAppPassword(), "ck_"+randomHex(20), "cs_"+randomHex(20)
	var mu sync.Mutex
	logf := func(format string, a ...any) {
		mu.Lock()
		defer mu.Unlock()
		log(fmt.Sprintf(format, a...))
	}
	dir := demo.NewDirectory(password)
	dir.Log = logf
	api := demo.NewAPI(key)
	api.Log = logf
	site := demo.NewSite(appPassword, consumerKey, consumerSecret)
	site.Log = logf

	s := &demoSystems{directory: dir, api: api, site: site, errs: make(chan error, 3)}
	var err error
	if s.directoryAddress, err = dir.ListenAndServe(ctx, addrs.directory, s.errs); err != nil {
		return nil, fmt.Errorf("%w (choose another with --directory-address)", err)
	}
	if s.apiAddress, err = api.ListenAndServe(ctx, addrs.api, s.errs); err != nil {
		return nil, fmt.Errorf("%w (choose another with --api-address)", err)
	}
	if s.siteAddress, err = site.ListenAndServe(ctx, addrs.site, s.errs); err != nil {
		return nil, fmt.Errorf("%w (choose another with --site-address)", err)
	}
	siteURL := "https://" + s.siteAddress

	data, err := store.Load()
	if err != nil {
		return nil, err
	}
	conns := []demoConnection{
		{demoDirectoryName, "ldap", demo.DirectoryDescription, fieldChanges{
			plain: map[string]any{"uri": "ldap://" + s.directoryAddress, "bind_dn": demo.AdminDN,
				"base_dn": demo.BaseDN, "directory_type": "openldap"},
			secrets: []secretValue{{"bind_password", password}}}},
		{demoAPIName, "http", demo.APIDescription, fieldChanges{
			plain:   map[string]any{"base_url": "http://" + s.apiAddress, "auth_type": "api_key"},
			secrets: []secretValue{{"api_key", key}}}},
		{demoSiteName, "website", demo.SiteDescription, fieldChanges{
			plain: map[string]any{"addresses": siteURL, "link_limit": 20, "pages": siteURL + "/delivery/",
				"ca_cert": site.CertPEM()}}},
	}
	helpdesks := []string{demoAPIName}
	known := knownConnectors(directory, nil)
	for _, ck := range slices.Sorted(maps.Keys(demoSamples)) {
		if src := known.Source(ck); src != "" && src != connector.SourceBundled {
			conns = append(conns, demoConnection{demoSamples[ck], ck, demo.APIDescription, fieldChanges{
				plain:   map[string]any{"base_url": "http://" + s.apiAddress},
				secrets: []secretValue{{"api_key", key}}}})
			helpdesks = append(helpdesks, demoSamples[ck])
		}
	}
	missing := false
	for _, si := range demoSiteIntegrations {
		if known.Source(si[0]) == "" && install != nil {
			ictx, cancel := context.WithTimeout(ctx, 30*time.Second)
			if err := install(ictx, si[0]); err == nil {
				known = knownConnectors(directory, nil)
			}
			cancel()
		}
		if known.Source(si[0]) == "" {
			missing = true
			continue
		}
		ch := fieldChanges{plain: map[string]any{"base_url": siteURL, "ca_cert": site.CertPEM()}}
		if si[0] == "wordpress" {
			ch.plain["username"] = demo.SiteUser
			ch.secrets = []secretValue{{"app_password", appPassword}}
		} else {
			ch.secrets = []secretValue{{"consumer_key", consumerKey}, {"consumer_secret", consumerSecret}}
		}
		conns = append(conns, demoConnection{si[1], si[0], demo.SiteDescription, ch})
	}
	if missing {
		s.notice = demoMissingIntegrations
	}
	ic, err := loadImportContext(directory)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	for _, want := range conns {
		var c local.Connection
		i := data.Find(want.name)
		if i >= 0 {
			c = data.Connections[i]
			if c.Connector != want.connector {
				return nil, fmt.Errorf("a local connection called %s exists already and is not the demo's; "+
					"remove it first (incentru connection remove %s)", want.name, want.name)
			}
			if err := ic.refuseImported(c); err != nil {
				return nil, err
			}
			c.Config = cloneConfig(c.Config)
			c.Updated = now
		} else if c, err = newConnection(directory, locksFile, getenv, data, want.connector, want.name, now); err != nil {
			return nil, err
		}
		if err := applyChanges(store, &c, want.ch); err != nil {
			return nil, err
		}
		c.Description = want.about
		if want.name == demoAPIName {
			// The generic http connector cannot know the helpdesk's tickets; the connection says how
			// to list them, so Find and a person's page show them.
			c.Index = &local.IndexSettings{Spec: demoHelpdeskIndex}
		}
		if (slices.Contains(helpdesks, want.name) || want.name == demoWordPressName || want.name == demoShopName) &&
			c.OutsideContent == nil {
			// Helpdesk tickets are written by the people who raise them, and the website's comments,
			// order notes and reviews by its visitors and customers.
			c.OutsideContent = new(true)
		}
		if i >= 0 {
			data.Connections[i] = c
		} else {
			data.Connections = append(data.Connections, c)
			applyRecommended(&data, c, known)
		}
	}
	// The directory may send emails and names to the helpdesks, so a ticket can be opened for a
	// person found there and a note can name them; every other value stays in the system it
	// came from.
	from := data.Connections[data.Find(demoDirectoryName)].ID
	if data.Settings.Masking == nil {
		data.Settings.Masking = &local.Masking{Level: masking.Masked}
	}
	for _, name := range helpdesks {
		to := data.Connections[data.Find(name)].ID
		for _, kind := range []string{"email", "name"} {
			if !data.FlowAllowed(from, to, kind) {
				if err := data.AllowFlow(from, to, []string{kind}); err != nil {
					return nil, err
				}
			}
		}
		// The helpdesk's help articles are sample text written for readers, so they go to the model
		// with names hidden, as "incentru settings masking --articles demo-api" sets.
		for _, f := range articleFields {
			if !slices.ContainsFunc(data.Settings.Masking.Exceptions, func(e local.Exception) bool { return e.ConnectionID == to && e.Field == f }) {
				data.Settings.Masking.Exceptions = append(data.Settings.Masking.Exceptions, local.Exception{Field: f, Rule: masking.Record, ConnectionID: to})
			}
		}
	}
	if err := store.Save(data); err != nil {
		return nil, err
	}
	return s, nil
}

// removeDemoConnections removes the demo connections and saves the store, and says how many
// there were. A demo connection brought into an organisation stays.
func removeDemoConnections(store *local.Store, data local.Data, directory string) (int, error) {
	ic, err := loadImportContext(directory)
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, name := range demoNames(data) {
		if i := data.Find(name); i >= 0 {
			if err := ic.refuseImported(data.Connections[i]); err != nil {
				return 0, err
			}
			removeConnection(&data, i)
			removed++
		}
	}
	return removed, store.Save(data)
}

// demoConnection is a connection the demo adds.
type demoConnection struct {
	name, connector, about string
	ch                     fieldChanges
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// wpAppPassword makes a password in the form WordPress gives application passwords: six groups of
// four letters and digits.
func wpAppPassword() string {
	const chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, 24)
	rand.Read(b)
	groups := make([]string, 6)
	for i := range b {
		b[i] = chars[int(b[i])%len(chars)]
	}
	for i := range groups {
		groups[i] = string(b[i*4 : i*4+4])
	}
	return strings.Join(groups, " ")
}

func randomSecret() string {
	b := make([]byte, 24)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func runDemo(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	l := newLocalFlags("demo", stderr)
	l.flags.Usage = func() {
		fmt.Fprint(l.flags.Output(), demoUsage)
		l.flags.PrintDefaults()
	}
	directoryAddress := l.flags.String("directory-address", "127.0.0.1:10389", "where the sample LDAP directory listens")
	apiAddress := l.flags.String("api-address", "127.0.0.1:10080", "where the sample helpdesk API listens")
	siteAddress := l.flags.String("site-address", "127.0.0.1:10443", "where the sample website and shop listen (HTTPS)")
	remove := l.flags.Bool("remove", false, "remove the demo connections and stop")
	positional, code, ok := l.parse(args)
	if !ok {
		return code
	}
	if len(positional) > 0 {
		return complain(stderr, 2, "demo takes no arguments, only options")
	}
	store, data, directory, err := l.open(getenv)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}

	if *remove {
		removed, err := removeDemoConnections(store, data, directory)
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		fmt.Fprintf(stdout, "removed %d demo connections\n", removed)
		return 0
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s, err := startDemo(ctx, store, directory, *l.locksFile, getenv,
		demoAddresses{*directoryAddress, *apiAddress, *siteAddress}, marketInstall(directory, getenv), func(line string) {
			fmt.Fprintf(stdout, "%s  %s\n", time.Now().Format("15:04:05"), line)
		})
	if err != nil {
		var u usageError
		if errors.As(err, &u) {
			return complain(stderr, 2, "%v", err)
		}
		return complain(stderr, 1, "%v", err)
	}

	data, err = store.Load()
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	quiet := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	for _, name := range demoNames(data) {
		c := data.Connections[data.Find(name)]
		if _, err := testConnection(ctx, directory, *l.locksFile, getenv, store, data, c, quiet); err != nil {
			return complain(stderr, 1, "the demo connection %s %v", name, err)
		}
	}

	shop := "  " + s.notice + "\n"
	if s.notice == "" {
		shop = fmt.Sprintf("  %-15s its WordPress (pages, posts, comments, plugins)\n  %-15s its online shop (orders, products, refunds)\n",
			demoWordPressName, demoShopName)
	}
	fmt.Fprintf(stdout, `Example Org's sample systems are running on this machine, with invented people:
  %-15s an LDAP directory at ldap://%s
  %-15s a helpdesk API at http://%s
  %-15s a website at https://%s
%sTheir credentials are encrypted in %s; the model never sees them.

Connect your AI tool once, in another terminal:
  incentru setup <tool> --write
with cursor, claude-code, claude-desktop, vscode, codex, gemini or lm-studio ("incentru setup"
lists them). For any other MCP client, add a server called incentru that runs "incentru mcp".

Then ask it:
  Who in Example Org has no manager?
  Set Jonas Berg's manager to Omar Haddad, and open a helpdesk ticket for Daniel Mensah's access review.
  Find everyone with an open helpdesk ticket but no manager, suggest a manager from the same
  department and show me the plan; once I approve, set the managers and add a note to each
  ticket saying who now owns it.
  When does Example Org's certificate run out?
  Which comments on Example Org's website look like spam?
  Which shop orders are waiting to ship?
  An order asks for a refund for a broken mug: refund it and add a note.
  How did the shop do this month compared with last month?

The model sees placeholders such as [name 1] and [email 2], never the people, and incentru fills
them in only on the system they came from: %s may send emails and names to %s ("incentru
connection show %s"), and every other value stays where it is. The helpdesk's help articles
are sample text, so they go to the model as written, names hidden ("incentru settings"). What
each system really receives is printed below. Stop with Ctrl-C; "incentru demo --remove" removes the demo connections.

`, demoDirectoryName, s.directoryAddress, demoAPIName, s.apiAddress, demoSiteName, s.siteAddress, shop, directory,
		demoDirectoryName, demoAPIName, demoDirectoryName)

	select {
	case <-ctx.Done():
		fmt.Fprintln(stdout, "\nstopped; run incentru demo again to bring the sample systems back")
		return 0
	case err := <-s.errs:
		return complain(stderr, 1, "the demo stopped: %v", err)
	}
}

// demoHelpdeskIndex lists the demo helpdesk's tickets for the index. Its labels are written in
// English and shown in the Client's language.
var demoHelpdeskIndex = &contract.Index{Kinds: []contract.IndexKind{{
	Kind: "ticket", Label: i18n.T(i18n.English, "Tickets"), Action: "request",
	Input: map[string]string{"path": "'/tickets'"},
	Rows:  "get(out, 'json.tickets', [])",
	Fields: map[string]string{"id": "row.id", "title": "row.subject", "state": "row.status",
		"open": "row.status == 'open'", "created": "row.created"},
	Facts: []contract.IndexFact{{Label: i18n.T(i18n.English, "Assigned to"), Value: "get(row, 'assignee_email')"}},
	Links: []contract.IndexLink{{Label: i18n.T(i18n.English, "Requester"), Kind: "person", Value: "row.requester_email"}},
}}}
