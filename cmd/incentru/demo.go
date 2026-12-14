// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"github.com/InCentru/incentru/contract"
	"io"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/demo"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
)

const demoUsage = `Usage: incentru demo [options]

Start Example Org's sample systems on this machine: an LDAP directory and a helpdesk API, with
invented people. They are added as the local connections demo-directory and demo-api, with fresh
credentials encrypted on this machine, and run until you stop this command (Ctrl-C). No account is
needed and nothing leaves the machine. The InCentru Client (run "incentru") starts and stops
the same demo with a button.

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
)

// demoSamples are the sample WebAssembly connectors for the demo helpdesk, by connector key, and
// the connections the demo adds for those installed (incentru integrations install --dev).
var demoSamples = map[string]string{
	"example_helpdesk_go":   "demo-helpdesk-go",
	"example_helpdesk_rust": "demo-helpdesk-rust",
}

// demoSystems are the running sample systems and the connections that reach them.
type demoSystems struct {
	directoryAddress, apiAddress string
	directory                    *demo.Directory
	api                          *demo.API
	errs                         chan error
}

// startDemo starts the sample systems on the addresses given and points the demo connections at
// them, with credentials made for this run. Each line of log is a request a system received.
func startDemo(ctx context.Context, store *local.Store, directory, locksFile string, getenv func(string) string,
	directoryAddress, apiAddress string, log func(string)) (*demoSystems, error) {
	password, key := randomSecret(), randomSecret()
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

	s := &demoSystems{directory: dir, api: api, errs: make(chan error, 2)}
	var err error
	if s.directoryAddress, err = dir.ListenAndServe(ctx, directoryAddress, s.errs); err != nil {
		return nil, fmt.Errorf("%w (choose another with --directory-address)", err)
	}
	if s.apiAddress, err = api.ListenAndServe(ctx, apiAddress, s.errs); err != nil {
		return nil, fmt.Errorf("%w (choose another with --api-address)", err)
	}

	data, err := store.Load()
	if err != nil {
		return nil, err
	}
	conns := []struct {
		name, connector, about string
		ch                     fieldChanges
	}{
		{demoDirectoryName, "ldap", demo.DirectoryDescription, fieldChanges{
			plain: map[string]any{"uri": "ldap://" + s.directoryAddress, "bind_dn": demo.AdminDN,
				"base_dn": demo.BaseDN, "directory_type": "openldap"},
			secrets: []secretValue{{"bind_password", password}}}},
		{demoAPIName, "http", demo.APIDescription, fieldChanges{
			plain:   map[string]any{"base_url": "http://" + s.apiAddress, "auth_type": "api_key"},
			secrets: []secretValue{{"api_key", key}}}},
	}
	helpdesks := []string{demoAPIName}
	known := knownConnectors(directory, nil)
	for _, ck := range slices.Sorted(maps.Keys(demoSamples)) {
		if src := known.Source(ck); src != "" && src != connector.SourceBundled {
			conns = append(conns, struct {
				name, connector, about string
				ch                     fieldChanges
			}{demoSamples[ck], ck, demo.APIDescription, fieldChanges{
				plain:   map[string]any{"base_url": "http://" + s.apiAddress},
				secrets: []secretValue{{"api_key", key}}}})
			helpdesks = append(helpdesks, demoSamples[ck])
		}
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
		if slices.Contains(helpdesks, want.name) && c.OutsideContent == nil {
			// Helpdesk tickets are written by the people who raise them.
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
	names := []string{demoDirectoryName, demoAPIName}
	for _, ck := range slices.Sorted(maps.Keys(demoSamples)) {
		names = append(names, demoSamples[ck])
	}
	for _, name := range names {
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
	s, err := startDemo(ctx, store, directory, *l.locksFile, getenv, *directoryAddress, *apiAddress, func(line string) {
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
	for _, name := range []string{demoDirectoryName, demoAPIName} {
		c := data.Connections[data.Find(name)]
		if _, err := testConnection(ctx, directory, *l.locksFile, getenv, store, data, c, quiet); err != nil {
			return complain(stderr, 1, "the demo connection %s %v", name, err)
		}
	}

	fmt.Fprintf(stdout, `Example Org's sample systems are running on this machine, with invented people:
  %-15s an LDAP directory at ldap://%s
  %-15s a helpdesk API at http://%s
Their credentials are encrypted in %s; the model never sees them.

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

The model sees placeholders such as [name 1] and [email 2], never the people, and incentru fills
them in only on the system they came from: %s may send emails and names to %s ("incentru
connection show %s"), and every other value stays where it is. The helpdesk's help articles
are sample text, so they go to the model as written, names hidden ("incentru settings"). What
each system really receives is printed below. Stop with Ctrl-C; "incentru demo --remove" removes the demo connections.

`, demoDirectoryName, s.directoryAddress, demoAPIName, s.apiAddress, directory,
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
