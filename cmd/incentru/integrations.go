// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/integrations"
	"github.com/InCentru/incentru/internal/marketplace"
	"github.com/InCentru/incentru/internal/update"
)

const integrationsUsage = `Usage: incentru integrations <command> [options]

Integrations are connectors installed on this machine, beside those that ship with incentru: a
WebAssembly module or a declarative module. They come from the marketplace, where every release
is signed; incentru checks the signature and every file when it installs one and every time it
loads it, and refuses one that does not match. A module installed from a folder with --dev is
not verified, and incentru shows it as such wherever it lists connectors.

An installed version stays until you install another: updates are offered, never applied by
themselves. A running node picks up a change when it restarts.

Commands:
  search [<words>]               Search the marketplace
  install <key>[@<version>]      Install the latest release of an integration, or the version
  install <file>.tar.gz          Install a release from its files, with <file>.release.json and
                                 <file>.release.json.sig beside it, without the network
  install --dev <dir>            Check the module in <dir>, one you are writing, and install it
  update [<key> | --all]         Show the updates on offer; with a key or --all, install them
  list                           List the installed integrations
  remove <key>                   Remove an installed integration

Options:
`

// integrationKeys are the marketplace keys integrations must be signed with.
var integrationKeys = marketplace.TrustedKeys

// knownConnectors are the connectors this machine has: those that ship with incentru, those
// installed from the marketplace, which take the place of a bundled one with the same key, and
// those installed from a folder. An installed one that does not load or verify, or one from a
// folder with the key of another, is left out and logged.
func knownConnectors(directory string, log *slog.Logger) *connector.Registry {
	installed, errs := integrations.Load(integrations.Dir(directory), integrationKeys)
	var verified, dev []connector.Connector
	for _, in := range installed {
		if in.Source == connector.SourceMarketplace {
			verified = append(verified, in.Connector)
		} else {
			dev = append(dev, in.Connector)
		}
	}
	reg, refused := connector.Builtin().WithVerified(verified...).With(dev...)
	reg = reg.KeepIn(directory)
	if log != nil {
		for _, err := range append(errs, refused...) {
			log.Warn("an installed integration is left out", "problem", err)
		}
		// The index kept on this machine, without the network: a node starts as quickly offline.
		src := integrations.Source{CacheDir: integrations.CacheDir(directory), Keys: integrationKeys}
		if ix, err := src.Cached(); err == nil && ix != nil {
			for _, w := range withdrawnInstalled(installed, ix) {
				warnWithdrawn(log, w)
			}
		}
	}
	return reg
}

// withdrawn is an installed integration whose installed version the marketplace withdrew.
type withdrawn struct{ Key, Name, Version, Reason string }

// withdrawnInstalled lists the integrations installed from the marketplace whose installed
// version ix marks withdrawn, by key.
func withdrawnInstalled(installed []integrations.Installed, ix *marketplace.Index) []withdrawn {
	var out []withdrawn
	for _, in := range installed {
		if in.Source != connector.SourceMarketplace {
			continue
		}
		if _, ir, ok := ix.Find(in.Key, in.Version); ok && ir.Withdrawn != nil {
			name := in.Key
			if in.Release != nil && in.Release.Name != "" {
				name = in.Release.Name
			}
			out = append(out, withdrawn{Key: in.Key, Name: name, Version: in.Version, Reason: ir.Withdrawn.Reason})
		}
	}
	slices.SortFunc(out, func(a, b withdrawn) int { return strings.Compare(a.Key, b.Key) })
	return out
}

// warnedWithdrawn holds the key@version of each withdrawn integration this process warned about.
var warnedWithdrawn sync.Map

// warnWithdrawn logs that w was withdrawn, once per version in a process.
func warnWithdrawn(log *slog.Logger, w withdrawn) {
	if _, done := warnedWithdrawn.LoadOrStore(w.Key+"@"+w.Version, true); done {
		return
	}
	log.Warn("an installed integration was withdrawn", "integration", w.Key, "version", w.Version, "reason", w.Reason,
		"next", "incentru integrations update "+w.Key)
}

// watchWithdrawn checks the marketplace index once a day while the node runs, and warns about
// each installed integration whose version was withdrawn, once per version. A node with nothing
// installed from the marketplace makes no requests.
func watchWithdrawn(ctx context.Context, directory string, getenv func(string) string, log *slog.Logger) {
	fromMarket := func() []integrations.Installed {
		installed, _ := integrations.Load(integrations.Dir(directory), integrationKeys)
		return slices.DeleteFunc(installed, func(in integrations.Installed) bool { return in.Source != connector.SourceMarketplace })
	}
	if len(fromMarket()) == 0 {
		return
	}
	wait := time.Minute
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = 24 * time.Hour
		ix, state, err := marketSource(directory, getenv).Index(ctx)
		if err != nil {
			log.Debug("the marketplace index cannot be read", "problem", err)
			continue
		}
		if state.Problem != "" {
			log.Debug("the marketplace index kept on this machine is used", "problem", state.Problem)
		}
		for _, w := range withdrawnInstalled(fromMarket(), ix) {
			warnWithdrawn(log, w)
		}
	}
}

// marketSource reads the marketplace, keeping its index in the state directory.
func marketSource(directory string, getenv func(string) string) *integrations.Source {
	return &integrations.Source{HTTP: &http.Client{Timeout: 2 * time.Minute}, URL: integrations.URL(getenv),
		CacheDir: integrations.CacheDir(directory), Keys: integrationKeys}
}

func runIntegrations(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, integrationsUsage)
		return 2
	}
	l := newLocalFlags("integrations "+args[0], stderr)
	dev := l.flags.Bool("dev", false, "install a module you are writing, from its directory")
	all := l.flags.Bool("all", false, "update every integration installed from the marketplace")
	l.flags.Usage = func() {
		fmt.Fprint(l.flags.Output(), integrationsUsage)
		l.flags.PrintDefaults()
	}
	switch args[0] {
	case "help", "-h", "--help":
		l.flags.SetOutput(stdout)
		l.flags.Usage()
		return 0
	case "search", "list", "install", "update", "remove":
	default:
		fmt.Fprintf(stderr, "incentru integrations: unknown command %q\n\n%s", args[0], integrationsUsage)
		return 2
	}
	positional, code, ok := l.parse(args[1:])
	if !ok {
		return code
	}
	directory := stateDir(*l.dir, getenv)
	ctx := context.Background()
	switch args[0] {
	case "search":
		return integrationsSearch(ctx, directory, getenv, positional, stdout, stderr)
	case "list":
		if len(positional) > 0 {
			return complain(stderr, 2, "integrations list takes no arguments")
		}
		return integrationsList(directory, getenv, stdout, stderr)
	case "install":
		if len(positional) != 1 {
			return complain(stderr, 2, "usage: incentru integrations install <key>[@<version>] | <file>.tar.gz | --dev <dir>")
		}
		return integrationsInstall(ctx, l, getenv, directory, positional[0], *dev, stdout, stderr)
	case "update":
		if len(positional) > 1 || (*all && len(positional) > 0) {
			return complain(stderr, 2, "usage: incentru integrations update [<key> | --all]")
		}
		return integrationsUpdate(ctx, l, getenv, directory, positional, *all, stdout, stderr)
	default:
		if len(positional) != 1 {
			return complain(stderr, 2, "usage: incentru integrations remove <key>")
		}
		return integrationsRemove(l, getenv, directory, positional[0], stdout, stderr)
	}
}

// marketIndex fetches the marketplace index, saying on stderr when it is the copy kept on this
// machine.
func marketIndex(ctx context.Context, src *integrations.Source, stderr io.Writer) (*marketplace.Index, error) {
	ix, st, err := src.Index(ctx)
	if err != nil {
		return nil, err
	}
	if st.Cached {
		fmt.Fprintf(stderr, "Using the marketplace index kept on this machine, published %s: %s\n", ix.Generated, st.Problem)
	} else if st.Problem != "" {
		fmt.Fprintln(stderr, st.Problem)
	}
	return ix, nil
}

// installedByKey are the integrations that load, by key.
func installedByKey(directory string) (map[string]integrations.Installed, []error) {
	list, errs := integrations.Load(integrations.Dir(directory), integrationKeys)
	out := map[string]integrations.Installed{}
	for _, in := range list {
		out[in.Key] = in
	}
	return out, errs
}

func integrationsSearch(ctx context.Context, directory string, getenv func(string) string, words []string, stdout, stderr io.Writer) int {
	ix, err := marketIndex(ctx, marketSource(directory, getenv), stderr)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	installed, _ := installedByKey(directory)
	bundled := connector.Builtin()
	var found []marketplace.IndexEntry
	for _, e := range ix.Integrations {
		text := strings.ToLower(strings.Join([]string{e.Key, e.Name, e.Category, e.Description, e.Publisher}, " "))
		if !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, strings.ToLower(w)) }) {
			found = append(found, e)
		}
	}
	if len(found) == 0 {
		fmt.Fprintln(stdout, "No integration in the marketplace matches.")
		return 0
	}
	fmt.Fprintf(stdout, "%-24s %-24s %-14s %-10s %s\n", "KEY", "NAME", "CATEGORY", "LATEST", "INSTALLED")
	for _, e := range found {
		here := "-"
		if in, ok := installed[e.Key]; ok {
			here = in.Version
			if in.Source == connector.SourceDev {
				here += " (from a folder)"
			}
		} else if b, ok := bundled.Get(e.Key); ok {
			here = b.Manifest().Version + " (ships with incentru)"
		}
		latest := e.Latest
		if latest == "" {
			latest = "withdrawn"
		}
		fmt.Fprintf(stdout, "%-24s %-24s %-14s %-10s %s\n", e.Key, e.Name, e.Category, latest, here)
	}
	if len(words) == 1 && len(found) >= 1 {
		e, ok := integrations.Entry(ix, words[0])
		if !ok {
			return 0
		}
		fmt.Fprintf(stdout, "\n%s: %s\n", e.Name, e.Description)
		for _, rel := range integrations.Releases(e) {
			line := "  " + rel.Version
			if rel.Withdrawn != nil {
				line += " withdrawn: " + rel.Withdrawn.Reason
			} else if r, _, ok := ix.Find(e.Key, rel.Version); ok {
				if err := integrations.Runnable(r); err != nil {
					line += " needs a newer incentru"
				} else if tested := integrations.Tested(r); len(tested) > 0 {
					line += " tested with " + r.Compatibility.System + " " + strings.Join(tested, ", ")
				}
			}
			fmt.Fprintln(stdout, line)
		}
	}
	return 0
}

func integrationsInstall(ctx context.Context, l localFlags, getenv func(string) string, directory, arg string, dev bool, stdout, stderr io.Writer) int {
	dir := integrations.Dir(directory)
	if dev {
		res, problems, err := integrations.InstallDev(dir, arg)
		for _, p := range problems {
			fmt.Fprintf(stdout, "%s: %s\n", arg, p)
		}
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		fmt.Fprintf(stdout, "Installed %s %s from %s. It is not verified. Restart a running node to use it.\n",
			res.Key, res.Version, arg)
		warnLocked(l, getenv, directory, res.Key, stderr)
		return 0
	}
	src := marketSource(directory, getenv)
	var res integrations.Result
	var err error
	if strings.HasSuffix(arg, ".tar.gz") {
		ix, _ := src.Cached()
		res, err = integrations.InstallFile(dir, arg, integrationKeys, ix)
	} else {
		key, version, _ := strings.Cut(arg, "@")
		if !integrations.ValidKey(key) {
			return complain(stderr, 2, "%q is not an integration key", key)
		}
		res, err = integrations.Install(ctx, src, dir, key, version)
	}
	if err != nil {
		return complain(stderr, 1, "%v; nothing was installed", err)
	}
	reportInstall(res, stdout)
	warnLocked(l, getenv, directory, res.Key, stderr)
	return 0
}

func reportInstall(res integrations.Result, stdout io.Writer) {
	if res.Note != "" {
		fmt.Fprintln(stdout, sentence(res.Note))
	}
	if res.Unchanged {
		fmt.Fprintf(stdout, "%s %s is already installed.\n", res.Key, res.Version)
		return
	}
	fmt.Fprintf(stdout, "Installed %s %s from the marketplace, verified (signed by key %s).", res.Key, res.Version, res.KeyID)
	switch {
	case res.Previous != "":
		fmt.Fprintf(stdout, " It replaces %s %s.", res.Key, res.Previous)
	case res.Replaces != "":
		fmt.Fprintf(stdout, " It takes the place of the %s %s that ships with incentru.", res.Key, res.Replaces)
	}
	fmt.Fprintln(stdout, " Restart a running node to use it; AI tools use it the next time they start incentru.")
}

func sentence(s string) string {
	if s == "" {
		return s
	}
	s = strings.ToUpper(s[:1]) + s[1:]
	if !strings.HasSuffix(s, ".") {
		s += "."
	}
	return s
}

// warnLocked says when the owner's connectors lock leaves key out.
func warnLocked(l localFlags, getenv func(string) string, directory, key string, stderr io.Writer) {
	lk, err := ownerLocks(*l.locksFile, directory, getenv)
	if err == nil && lk.Connectors != nil && !slices.Contains(*lk.Connectors, key) {
		fmt.Fprintf(stderr, "The owner's connectors lock does not allow %s, so incentru does not use it until the lock lists it.\n", key)
	}
}

// offer is an update on offer.
type offer struct {
	key, from, to, note string
}

// offers lists the updates on offer for the integrations installed from the marketplace and for
// the connectors that ship with incentru, and the problems with what is installed.
func offers(ix *marketplace.Index, installed map[string]integrations.Installed) []offer {
	bundled := connector.Builtin()
	var out []offer
	for _, e := range ix.Integrations {
		from, note := "", ""
		if in, ok := installed[e.Key]; ok {
			if in.Source != connector.SourceMarketplace {
				continue
			}
			from = in.Version
			if _, ir, ok := ix.Find(e.Key, in.Version); ok && ir.Withdrawn != nil {
				note = "withdrawn: " + ir.Withdrawn.Reason
			}
		} else if b, ok := bundled.Get(e.Key); ok {
			from, note = b.Manifest().Version, "ships with incentru"
		} else {
			continue
		}
		r, _, _, err := integrations.Pick(ix, e.Key, "")
		if err == nil && update.Newer(r.Version, from) {
			out = append(out, offer{e.Key, from, r.Version, note})
		} else if strings.HasPrefix(note, "withdrawn") {
			out = append(out, offer{e.Key, from, "", note})
		}
	}
	return out
}

func integrationsUpdate(ctx context.Context, l localFlags, getenv func(string) string, directory string, keys []string, all bool, stdout, stderr io.Writer) int {
	src := marketSource(directory, getenv)
	ix, err := marketIndex(ctx, src, stderr)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	installed, _ := installedByKey(directory)
	if len(keys) == 0 && !all {
		list := offers(ix, installed)
		if len(list) == 0 {
			fmt.Fprintln(stdout, "Everything installed is up to date.")
			return 0
		}
		fmt.Fprintf(stdout, "%-24s %-10s %-10s %s\n", "KEY", "INSTALLED", "OFFERED", "NOTE")
		for _, o := range list {
			to := o.to
			if to == "" {
				to = "-"
			}
			fmt.Fprintf(stdout, "%-24s %-10s %-10s %s\n", o.key, o.from, to, o.note)
		}
		fmt.Fprintln(stdout, "\nNothing was changed. Install an update with: incentru integrations update <key> (or --all)")
		return 0
	}
	if all {
		for _, o := range offers(ix, installed) {
			if _, ok := installed[o.key]; ok && o.to != "" {
				keys = append(keys, o.key)
			}
		}
		if len(keys) == 0 {
			fmt.Fprintln(stdout, "Everything installed from the marketplace is up to date.")
			return 0
		}
	}
	code := 0
	for _, key := range keys {
		if in, ok := installed[key]; ok && in.Source != connector.SourceMarketplace {
			code = complain(stderr, 1, "%s is installed from a folder, not the marketplace", key)
			continue
		}
		res, err := integrations.Install(ctx, src, integrations.Dir(directory), key, "")
		if err != nil {
			code = complain(stderr, 1, "%s: %v", key, err)
			continue
		}
		reportInstall(res, stdout)
		warnLocked(l, getenv, directory, key, stderr)
	}
	return code
}

func integrationsList(directory string, getenv func(string) string, stdout, stderr io.Writer) int {
	list, errs := integrations.Load(integrations.Dir(directory), integrationKeys)
	// Only the index kept on this machine: listing never uses the network.
	ix, _ := marketSource(directory, getenv).Cached()
	if len(list) == 0 && len(errs) == 0 {
		fmt.Fprintln(stdout, "No integrations are installed.")
		return 0
	}
	bundled := connector.Builtin()
	fmt.Fprintf(stdout, "%-24s %-24s %-11s %-8s %-11s %s\n", "KEY", "NAME", "KIND", "VERSION", "SOURCE", "STATUS")
	for _, in := range list {
		m := connector.ModuleOf(in.Connector)
		status := "verified"
		if in.Source != connector.SourceMarketplace {
			status = "not verified, from " + in.Info.From
			if in.Info.From == "" {
				status = "not verified"
			}
			if _, ships := bundled.Get(in.Key); ships {
				status += "; left out: a connector that ships with incentru has its key"
			}
		} else if ix != nil {
			if _, ir, ok := ix.Find(in.Key, in.Version); ok && ir.Withdrawn != nil {
				status = "withdrawn: " + ir.Withdrawn.Reason
			} else if r, _, _, err := integrations.Pick(ix, in.Key, ""); err == nil && update.Newer(r.Version, in.Version) {
				status = "verified, update " + r.Version + " on offer"
			}
		}
		if b, ok := bundled.Get(in.Key); ok && in.Source == connector.SourceMarketplace {
			status += "; in place of the bundled " + b.Manifest().Version
		}
		fmt.Fprintf(stdout, "%-24s %-24s %-11s %-8s %-11s %s\n", in.Key, m.Name, m.TheKind(), in.Version, in.Source, status)
	}
	for _, err := range errs {
		var le *integrations.LoadError
		if errors.As(err, &le) {
			fmt.Fprintf(stdout, "%-24s %-24s %-11s %-8s %-11s %s\n", le.Key, "-", "-", "-", "-", "left out: it does not load (see below)")
		}
		fmt.Fprintf(stderr, "%v\n", err)
	}
	return 0
}

func integrationsRemove(l localFlags, getenv func(string) string, directory, key string, stdout, stderr io.Writer) int {
	if !integrations.ValidKey(key) {
		return complain(stderr, 2, "%q is not a connector key", key)
	}
	dir := integrations.Dir(directory)
	in, ok := integrations.Read(dir, key)
	if !ok {
		return complain(stderr, 1, "no integration %s is installed", key)
	}
	b, ships := connector.Builtin().Get(key)
	if !ships {
		_, data, _, err := l.open(getenv)
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		var using []string
		for _, c := range data.Connections {
			if c.Connector == key {
				using = append(using, c.Name)
			}
		}
		if len(using) > 0 {
			slices.Sort(using)
			return complain(stderr, 1, "the connections %s use %s: remove them first (incentru connection remove <name>)",
				strings.Join(using, ", "), key)
		}
	}
	if err := integrations.Remove(dir, key); err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if ships && in.Source == connector.SourceMarketplace {
		fmt.Fprintf(stdout, "Removed %s %s. The %s %s that ships with incentru is used again.\n", key, in.Version, key, b.Manifest().Version)
		return 0
	}
	fmt.Fprintf(stdout, "Removed %s.\n", key)
	return 0
}
