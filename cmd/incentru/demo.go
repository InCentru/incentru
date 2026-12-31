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
	"github.com/InCentru/incentru/internal/routines"
)

const demoUsage = `Usage: incentru demo [options]

Start Example Org's sample systems on this machine: an LDAP directory, a helpdesk, an equipment
list, a chat, shared files, an office suite and a website with an online shop, all invented. They
are added as the local connections staff-directory, helpdesk, devices, chat, shared-files,
office-suite, website, website-admin and shop, with fresh credentials encrypted on this machine,
and run until you stop this command (Ctrl-C). No account is needed and none of the demo's data
leaves the machine. The InCentru Client (run "incentru") starts and stops the same demo with a
button.

The helpdesk answers like Zendesk, the equipment list like Snipe-IT and the chat like Mattermost,
and incentru reaches them through the integrations for those. The office suite, with the
directory's people again, is reached over SCIM.

The website runs WordPress with a WooCommerce shop. website-admin and shop reach it through
the wordpress and woocommerce integrations, which come with incentru.

When the sample WebAssembly connectors in examples/wasm are installed (incentru integrations
install --dev), the demo also adds helpdesk-go and helpdesk-rust, which reach the same
helpdesk through them.

A name you already use for something else is never taken over: the demo's connection gets the
next free name (helpdesk-2, for example).

Then connect your AI tool with "incentru setup <tool>", and ask it: who in Example Org
has no manager?

Options:
`

// The demo's connection names.
const (
	demoDirectoryName = "staff-directory"
	demoAPIName       = "helpdesk"
	demoDevicesName   = "devices"
	demoChatName      = "chat"
	demoFilesName     = "shared-files"
	demoSuiteName     = "office-suite"
	demoSiteName      = "website"
	demoWordPressName = "website-admin"
	demoShopName      = "shop"
)

// demoRole is one sample system the demo reaches: the role it has, the connection name it gets by
// default, and the name and connector an earlier version gave it. A machine where the demo already
// ran keeps its connections' names, so their settings, history and AI tool permissions stay valid.
type demoRole struct{ role, name, earlier, earlierConnector string }

// demoRoles are the demo's roles in the order the demo adds them.
var demoRoles = []demoRole{
	{"directory", demoDirectoryName, "demo-directory", "ldap"},
	{"helpdesk", demoAPIName, "demo-api", "http"},
	{"devices", demoDevicesName, "", ""},
	{"chat", demoChatName, "", ""},
	{"files", demoFilesName, "", ""},
	{"suite", demoSuiteName, "", ""},
	{"website", demoSiteName, "demo-website", "website"},
	{"wordpress", demoWordPressName, "demo-wordpress", "wordpress"},
	{"shop", demoShopName, "demo-shop", "woocommerce"},
	{"helpdesk-go", "helpdesk-go", "demo-helpdesk-go", "example_helpdesk_go"},
	{"helpdesk-rust", "helpdesk-rust", "demo-helpdesk-rust", "example_helpdesk_rust"},
}

// demoRoleFor is the role with the key given.
func demoRoleFor(role string) demoRole {
	for _, r := range demoRoles {
		if r.role == role {
			return r
		}
	}
	panic("unknown demo role " + role)
}

// demoName is the name of the connection that has the role in data: the one the demo added for it,
// else one an earlier version added, else the role's own name when it is free, else the next free
// name after it.
func demoName(data local.Data, role string) string {
	r := demoRoleFor(role)
	if c, ok := demoConnectionFor(data, r); ok {
		return c.Name
	}
	return freeName(data, r.name)
}

// demoConnectionFor is the connection in data that is the demo's for the role.
func demoConnectionFor(data local.Data, r demoRole) (local.Connection, bool) {
	for _, c := range data.Connections {
		if c.Demo == r.role {
			return c, true
		}
	}
	for _, c := range data.Connections {
		if c.Demo == "" && r.earlier != "" && c.Name == r.earlier && c.Connector == r.earlierConnector {
			return c, true
		}
	}
	return local.Connection{}, false
}

// demoSiteIntegrations are the marketplace integrations that reach the demo website's WordPress and
// shop, by connector key, with the role of the connection the demo adds for each.
var demoSiteIntegrations = [][2]string{{"wordpress", "wordpress"}, {"woocommerce", "shop"}}

// demoMissingIntegrations says what the demo leaves out when the integrations for its website could
// not be installed. It is written in English and shown in the Client's language.
var demoMissingIntegrations = i18n.T(i18n.English, "The WordPress and shop parts of Example Org need their integrations, and they couldn't be downloaded. Its other systems work without them.")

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
	var out []string
	for _, r := range demoRoles {
		if c, ok := demoConnectionFor(data, r); ok {
			out = append(out, c.Name)
		}
	}
	return out
}

// demoSamples are the sample WebAssembly connectors for the demo helpdesk, by connector key, with
// the role of the connection the demo adds for those installed (incentru integrations install --dev).
var demoSamples = map[string]string{
	"example_helpdesk_go":   "helpdesk-go",
	"example_helpdesk_rust": "helpdesk-rust",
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
// website's WordPress and shop are reached through the wordpress and woocommerce integrations:
// install fetches one this build does not have (nil leaves both out), and the demo starts without
// them when they can't be had.
func startDemo(ctx context.Context, store *local.Store, directory, locksFile string, getenv func(string) string,
	addrs demoAddresses, install demoInstall, log func(string)) (*demoSystems, error) {
	return startDemoSize(ctx, store, directory, locksFile, getenv, addrs, false, install, log)
}

// startDemoSize is startDemo with the sample systems in their normal size or, when busy is set, with
// hundreds of people, tickets and orders.
func startDemoSize(ctx context.Context, store *local.Store, directory, locksFile string, getenv func(string) string,
	addrs demoAddresses, busy bool, install demoInstall, log func(string)) (*demoSystems, error) {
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
	api.Devices.Key, api.Chat.Key, api.Files.Key, api.Suite.Key = randomSecret(), randomSecret(), randomSecret(), randomSecret()
	api.Log, api.Devices.Log, api.Chat.Log, api.Files.Log, api.Suite.Log = logf, logf, logf, logf, logf
	site := demo.NewSite(appPassword, consumerKey, consumerSecret)
	site.Log = logf
	if busy {
		dir.AddBusy()
		api.AddBusy()
		site.AddBusy()
	}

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
	apiURL, siteURL := "http://"+s.apiAddress, "https://"+s.siteAddress

	data, err := store.Load()
	if err != nil {
		return nil, err
	}
	conns := []demoConnection{
		{"directory", demoName(data, "directory"), "ldap", demo.DirectoryDescription, fieldChanges{
			plain: map[string]any{"uri": "ldap://" + s.directoryAddress, "bind_dn": demo.AdminDN,
				"base_dn": demo.BaseDN, "directory_type": "openldap"},
			secrets: []secretValue{{"bind_password", password}}}},
		{"helpdesk", demoName(data, "helpdesk"), "zendesk", demo.HelpdeskDescription, fieldChanges{
			plain:   map[string]any{"base_url": apiURL, "email": demo.HelpdeskUser},
			secrets: []secretValue{{"api_token", key}}}},
		{"devices", demoName(data, "devices"), "snipe_it", demo.DevicesDescription, fieldChanges{
			plain:   map[string]any{"base_url": apiURL + "/devices"},
			secrets: []secretValue{{"api_key", api.Devices.Key}}}},
		{"chat", demoName(data, "chat"), "mattermost", demo.ChatDescription, fieldChanges{
			plain:   map[string]any{"base_url": apiURL + "/chat", "announcement_channel": demo.AnnouncementChannel},
			secrets: []secretValue{{"access_token", api.Chat.Key}}}},
		{"files", demoName(data, "files"), "files", demo.FilesDescription, fieldChanges{
			plain:   map[string]any{"address": apiURL + "/files", "username": demo.FilesUser, "backup_folder": "backups"},
			secrets: []secretValue{{"password", api.Files.Key}}}},
		{"suite", demoName(data, "suite"), "scim", demo.SuiteDescription, fieldChanges{
			plain:   map[string]any{"base_url": apiURL + "/suite/scim/v2"},
			secrets: []secretValue{{"token", api.Suite.Key}}}},
		{"website", demoName(data, "website"), "website", demo.SiteDescription, fieldChanges{
			plain: map[string]any{"addresses": siteURL, "link_limit": 20, "pages": siteURL + "/delivery/",
				"ca_cert": site.CertPEM()}}},
	}
	helpdesks := []string{demoName(data, "helpdesk")}
	known := knownConnectors(directory, nil)
	for _, ck := range slices.Sorted(maps.Keys(demoSamples)) {
		if src := known.Source(ck); src != "" && src != connector.SourceBundled {
			conns = append(conns, demoConnection{demoSamples[ck], demoName(data, demoSamples[ck]), ck, demo.APIDescription, fieldChanges{
				plain:   map[string]any{"base_url": apiURL},
				secrets: []secretValue{{"api_key", key}}}})
			helpdesks = append(helpdesks, demoName(data, demoSamples[ck]))
		}
	}
	missing := false
	for _, si := range demoSiteIntegrations {
		if install == nil {
			missing = true
			continue
		}
		if known.Source(si[0]) == "" {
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
		conns = append(conns, demoConnection{si[1], demoName(data, si[1]), si[0], demo.SiteDescription, ch})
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
			if err := ic.refuseImported(c); err != nil {
				return nil, err
			}
			c.Config = cloneConfig(c.Config)
			c.Updated = now
			if c.Connector != want.connector {
				// An earlier version reached this system in another way. The connection keeps its name,
				// its flows and its other settings, and gets the settings of the new connector.
				c.Connector, c.Config, c.Classes = want.connector, nil, nil
				if c.Index != nil {
					c.Index = &local.IndexSettings{Off: c.Index.Off, Limit: c.Index.Limit}
				}
			}
		} else if c, err = newConnection(directory, locksFile, getenv, data, want.connector, want.name, now); err != nil {
			return nil, err
		}
		if err := applyChanges(store, &c, want.ch); err != nil {
			return nil, err
		}
		c.Description = want.about
		c.Demo = want.role
		if (slices.Contains(helpdesks, want.name) || slices.Contains([]string{"chat", "wordpress", "shop"}, want.role)) &&
			c.OutsideContent == nil {
			// Helpdesk tickets and chat messages are written by the people who send them, and the
			// website's comments, order notes and reviews by its visitors and customers.
			c.OutsideContent = new(true)
		}
		if i >= 0 {
			data.Connections[i] = c
		} else {
			data.Connections = append(data.Connections, c)
		}
	}
	// The directory may send emails and names to the helpdesks, the equipment list, the chat and the
	// office suite, so a ticket can be opened for a person found there, a laptop handed to them, a
	// message can name them and their other account can be looked up; every other value stays in the
	// system it came from.
	from := data.Connections[data.Find(demoName(data, "directory"))].ID
	for _, name := range append(slices.Clone(helpdesks), demoName(data, "devices"), demoName(data, "chat"), demoName(data, "suite")) {
		to := data.Connections[data.Find(name)].ID
		for _, kind := range []string{"email", "name"} {
			if !data.FlowAllowed(from, to, kind) {
				if err := data.AllowFlow(from, to, []string{kind}); err != nil {
					return nil, err
				}
			}
		}
	}
	if err := store.Save(data); err != nil {
		return nil, err
	}
	if err := chooseDemoMainList(directory, data); err != nil {
		return nil, err
	}
	return s, nil
}

// chooseDemoMainList makes the demo's directory the main list of people. The directory and the
// office suite both keep them, so neither would be taken by itself. A choice already made stays,
// and nothing is chosen on a machine that has connections besides the demo's.
func chooseDemoMainList(directory string, data local.Data) error {
	if slices.ContainsFunc(data.Connections, func(c local.Connection) bool { return c.Demo == "" }) {
		return nil
	}
	st, err := openIndex(directory)
	if err != nil {
		return err
	}
	kept, err := st.Access()
	if err != nil || kept.Main != "" {
		return err
	}
	return st.SetMain(data.Connections[data.Find(demoName(data, "directory"))].ID)
}

// removeDemoConnections removes the demo connections and saves the store, and says how many
// there were. A demo connection brought into an organisation stays.
func removeDemoConnections(store *local.Store, data local.Data, directory string) (int, error) {
	ic, err := loadImportContext(directory)
	if err != nil {
		return 0, err
	}
	var gone []string
	for _, name := range demoNames(data) {
		if i := data.Find(name); i >= 0 {
			if err := ic.refuseImported(data.Connections[i]); err != nil {
				return 0, err
			}
			gone = append(gone, removeConnection(&data, i).ID)
		}
	}
	if err := store.Save(data); err != nil {
		return len(gone), err
	}
	for _, id := range gone {
		if err := routines.ForgetSystem(directory, id); err != nil {
			return len(gone), err
		}
	}
	return len(gone), nil
}

// demoConnection is a connection the demo adds.
type demoConnection struct {
	role, name, connector, about string
	ch                           fieldChanges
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
	apiAddress := l.flags.String("api-address", "127.0.0.1:10080", "where the sample helpdesk, equipment list, chat, shared files and office suite listen")
	siteAddress := l.flags.String("site-address", "127.0.0.1:10443", "where the sample website and shop listen (HTTPS)")
	size := l.flags.String("size", "normal", "how much the sample systems hold: normal, or busy for hundreds of people, tickets and orders")
	remove := l.flags.Bool("remove", false, "remove the demo connections and stop")
	positional, code, ok := l.parse(args)
	if !ok {
		return code
	}
	if len(positional) > 0 {
		return complain(stderr, 2, "demo takes no arguments, only options")
	}
	if *size != "normal" && *size != "busy" {
		return complain(stderr, 2, "--size is normal or busy")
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
	s, err := startDemoSize(ctx, store, directory, *l.locksFile, getenv,
		demoAddresses{*directoryAddress, *apiAddress, *siteAddress}, *size == "busy", marketInstall(directory, getenv), func(line string) {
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

	dirName, apiName, siteName := demoName(data, "directory"), demoName(data, "helpdesk"), demoName(data, "website")
	shop := "  " + s.notice + "\n"
	if s.notice == "" {
		shop = fmt.Sprintf("  %-15s its WordPress (pages, posts, comments, plugins)\n  %-15s its online shop (orders, products, refunds)\n",
			demoName(data, "wordpress"), demoName(data, "shop"))
	}
	fmt.Fprintf(stdout, `Example Org's sample systems are running on this machine, with invented people:
  %-15s an LDAP directory at ldap://%s
  %-15s a helpdesk at http://%s
  %-15s an equipment list: laptops, screens and licences
  %-15s a chat that announcements go to
  %-15s shared files, with the backups
  %-15s an office suite, with accounts and groups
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
  Give Jonas Berg a spare laptop.
  Mei Chen is leaving and Hana Sato takes over: what has to happen? Show me before you do it.
  Post in Town Square that the office is closed on Friday.
  When does Example Org's certificate run out?
  Which comments on Example Org's website look like spam?
  Which shop orders are waiting to ship?
  An order asks for a refund for a broken mug: refund it and add a note.
  How did the shop do this month compared with last month?

The model sees placeholders such as [name 1] and [email 2], never the people, and incentru fills
them in only on the system they came from: %s may send emails and names to
%s, %s, %s and %s ("incentru connection show %s"),
and every other value stays where it is. On a new installation every value is hidden from the model:
"incentru settings suggestions" lists plain fields worth showing it, such as a ticket's status.
What each system really receives is printed below.
Stop with Ctrl-C; "incentru demo --remove" removes the demo connections.

`, dirName, s.directoryAddress, apiName, s.apiAddress, demoName(data, "devices"), demoName(data, "chat"), demoName(data, "files"),
		demoName(data, "suite"), siteName, s.siteAddress, shop, directory,
		dirName, apiName, demoName(data, "devices"), demoName(data, "chat"), demoName(data, "suite"), dirName)

	select {
	case <-ctx.Done():
		fmt.Fprintln(stdout, "\nstopped; run incentru demo again to bring the sample systems back")
		return 0
	case err := <-s.errs:
		return complain(stderr, 1, "the demo stopped: %v", err)
	}
}
