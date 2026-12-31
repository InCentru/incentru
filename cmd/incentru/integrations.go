// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/doing"
	"github.com/InCentru/incentru/internal/integrations"
	"github.com/InCentru/incentru/internal/marketplace"
)

const integrationsUsage = `Usage: incentru integrations <command> [options]

Integrations are connectors installed on this machine, beside those that ship with incentru: a
WebAssembly module or a declarative module. They come from the marketplace, where every release
is signed; incentru checks the signature and every file when it installs one and every time it
loads it, and refuses one that does not match. A module installed from a folder with --dev is
not verified, and incentru shows it as such wherever it lists connectors.

Updates are offered, never applied by themselves. When incentru itself brings a newer version of
an integration than the one installed, it uses the newer one. A version installed by its number
(<key>@<version>) stays until you choose another. A running node picks up a change when it restarts.

Commands:
  search [<words>]               Search the marketplace
  install <key>[@<version>]      Install the latest release of an integration, or the version
  install <file>.tar.gz          Install a release from its files, with <file>.release.json and
                                 <file>.release.json.sig beside it, without the network
  install --dev <dir>            Check the module in <dir>, one you are writing, and install it
  update [<key> | --all]         Show the updates on offer; with a key install that one, with
                                 --all install every one shown
  list                           List the installed integrations, which version is used, and the
                                 actions you added
  remove <key>                   Remove an installed integration
  remove-action <key> <action>   Remove an action you added to an integration
  offer <key> <action>           Show the file that offers an action you added to everybody,
                                 without your details, and the page to send it from. incentru
                                 sends nothing itself. --text <text>=<words> is your wording of
                                 a text of it, and --out <file> writes the file
  save <connection> <folder>     Save the actions you added to a connection of the integration
                                 http as an integration of their own, in a new folder. It holds
                                 no address and no sign-in

Options:
`

// integrationKeys are the marketplace keys integrations must be signed with.
var integrationKeys = marketplace.TrustedKeys

// knownConnectors are the connectors this machine has: those that ship with incentru, those
// installed from the marketplace, and those installed from a folder. Of an integration that both
// ships and is installed from the marketplace, integrations.Use says which copy is used. An
// installed one that does not load or verify, or one from a folder with the key of another, is
// left out and logged. The actions the user added stand beside an integration's own.
func knownConnectors(directory string, log *slog.Logger) *connector.Registry {
	installed, errs := integrations.Load(integrations.Dir(directory), integrationKeys)
	bundled := connector.Builtin()
	used := usedHere(directory, installed, bundled)
	var verified, dev []connector.Connector
	for _, in := range used {
		if in.Source == connector.SourceMarketplace {
			verified = append(verified, in.Connector)
		} else {
			dev = append(dev, in.Connector)
		}
	}
	reg, refused := bundled.WithVerified(verified...).With(dev...)
	reg = withOwnActions(directory, reg.KeepIn(directory), log)
	if log != nil {
		for _, err := range append(errs, refused...) {
			log.Warn("an installed integration is left out", "problem", err)
		}
		// The index kept on this machine, without the network: a node starts as quickly offline.
		if ix := keptIndex(directory); ix != nil {
			for _, w := range withdrawnInstalled(used, ix) {
				warnWithdrawn(log, w, "incentru integrations update "+w.Key)
			}
		}
	}
	return reg
}

// usedHere leaves out of installed the marketplace integrations whose copy that ships with
// incentru is used instead. It reads no network.
func usedHere(directory string, installed []integrations.Installed, bundled *connector.Registry) []integrations.Installed {
	withdrawn := func(key, version string) bool {
		return integrations.WithdrawnIn(keptIndex(directory))(key, version)
	}
	var out []integrations.Installed
	for _, in := range installed {
		if b, ships := bundled.Get(in.Key); ships && in.Source == connector.SourceMarketplace {
			if used, _ := integrations.Use(in, b.Manifest().Version, withdrawn); !used {
				continue
			}
		}
		out = append(out, in)
	}
	return out
}

// keptIndexes holds, by state directory, the index last read there with its file, so it is read and
// verified again only after it changed.
var keptIndexes sync.Map

type indexFile struct {
	info os.FileInfo
	ix   *marketplace.Index
}

// keptIndex is the verified marketplace index kept on this machine, or nil when there is none.
// Callers must not change it.
func keptIndex(directory string) *marketplace.Index {
	src := integrations.Source{CacheDir: integrations.CacheDir(directory), Keys: integrationKeys}
	info, err := os.Stat(filepath.Join(src.CacheDir, "index.json"))
	if err != nil {
		return nil
	}
	if v, ok := keptIndexes.Load(directory); ok {
		if f := v.(indexFile); os.SameFile(f.info, info) && f.info.ModTime().Equal(info.ModTime()) && f.info.Size() == info.Size() {
			return f.ix
		}
	}
	ix, err := src.Cached()
	if err != nil || ix == nil {
		return nil
	}
	keptIndexes.Store(directory, indexFile{info, ix})
	return ix
}

// standing says how the integration key stands on this machine, going by ix, which may be nil.
func standing(ix *marketplace.Index, key string, installed map[string]integrations.Installed, bundled *connector.Registry) integrations.Standing {
	ships := ""
	if b, ok := bundled.Get(key); ok {
		ships = b.Manifest().Version
	}
	if in, ok := installed[key]; ok {
		return integrations.Stand(ix, key, &in, ships)
	}
	return integrations.Stand(ix, key, nil, ships)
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

// warnWithdrawn logs that w was withdrawn and what to do next, once per version in a process.
func warnWithdrawn(log *slog.Logger, w withdrawn, next string) {
	if _, done := warnedWithdrawn.LoadOrStore(w.Key+"@"+w.Version, true); done {
		return
	}
	log.Warn("an installed integration was withdrawn", "integration", w.Key, "version", w.Version, "reason", w.Reason,
		"next", next)
}

// watchWithdrawn checks the marketplace index once a day while the node runs, and warns about
// each installed integration whose version was withdrawn, once per version. It leaves out one
// whose copy that ships with incentru is used already. A node with nothing installed from the
// marketplace makes no requests.
func watchWithdrawn(ctx context.Context, directory string, getenv func(string) string, log *slog.Logger) {
	fromMarket := func() []integrations.Installed {
		installed, _ := integrations.Load(integrations.Dir(directory), integrationKeys)
		return slices.DeleteFunc(installed, func(in integrations.Installed) bool { return in.Source != connector.SourceMarketplace })
	}
	if len(fromMarket()) == 0 {
		return
	}
	bundled := connector.Builtin()
	running := map[string]bool{}
	for _, in := range usedHere(directory, fromMarket(), bundled) {
		running[in.Key+"@"+in.Version] = true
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
			next := "incentru integrations update " + w.Key
			if _, ships := bundled.Get(w.Key); ships {
				if !running[w.Key+"@"+w.Version] {
					continue
				}
				next = "restart incentru: it then uses the version that ships with it"
			}
			warnWithdrawn(log, w, next)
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
	all := l.flags.Bool("all", false, "update every integration that has an update on offer")
	var texts repeated
	out := ""
	if args[0] == "offer" {
		l.flags.Var(&texts, "text", "your wording of a text, as text=words (repeatable)")
		l.flags.StringVar(&out, "out", "", "write the file here")
	}
	key := l.flags.String("key", "", "save: the integration's key (made from its name when left out)")
	name := l.flags.String("name", "", "save: the integration's name (the connection's when left out)")
	actions := l.flags.String("actions", "", "save: the added actions to save, with commas between them (all when left out)")
	l.flags.Usage = func() {
		fmt.Fprint(l.flags.Output(), integrationsUsage)
		l.flags.PrintDefaults()
	}
	switch args[0] {
	case "help", "-h", "--help":
		l.flags.SetOutput(stdout)
		l.flags.Usage()
		return 0
	case "search", "list", "install", "update", "remove", "remove-action", "save", "offer":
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
	case "offer":
		if len(positional) != 2 {
			return complain(stderr, 2, "usage: incentru integrations offer <integration> <action>")
		}
		o := &nodeOps{directory: directory, locksFile: *l.locksFile, getenv: getenv, log: quietLog()}
		return o.printOffer(stdout, stderr, texts, out, func(said map[string]string) (client.Offer, error) {
			return o.offerAction(ctx, positional[0], positional[1], said)
		})
	case "save":
		if len(positional) != 2 {
			return complain(stderr, 2, "usage: incentru integrations save <connection> <folder> [--key <key>] [--name <name>] [--actions <action>,…]")
		}
		return integrationsSave(l, getenv, positional[0], positional[1], *key, *name, *actions, stdout, stderr)
	case "remove-action":
		if len(positional) != 2 {
			return complain(stderr, 2, "usage: incentru integrations remove-action <integration> <action>")
		}
		return integrationsRemoveAction(directory, positional[0], positional[1], stdout, stderr)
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
		if s := standing(ix, e.Key, installed, bundled); s.ShipsUsed {
			here = s.Current + " (ships with incentru)"
		} else if s.Current != "" {
			here = s.Current
			if s.Dev {
				here += " (from a folder)"
			}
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

// restartNote says what picks up a change of integrations.
const restartNote = "Restart a running node to use it; AI tools use it the next time they start incentru."

func reportInstall(res integrations.Result, stdout io.Writer) {
	if reportInstalled(res, stdout) {
		fmt.Fprintln(stdout, " "+restartNote)
	}
}

// reportInstalled says what an install did. It reports whether that changed what is used, and then
// leaves the line open.
func reportInstalled(res integrations.Result, stdout io.Writer) bool {
	if res.Note != "" {
		fmt.Fprintln(stdout, sentence(res.Note))
	}
	kept := ""
	if res.Chosen {
		kept = " It stays until you choose another version."
	}
	if res.Unchanged {
		fmt.Fprintf(stdout, "%s %s is already installed.%s", res.Key, res.Version, kept)
		if res.Behind != "" {
			fmt.Fprintf(stdout, " It is not used: the %s %s that ships with incentru is newer.", res.Key, res.Behind)
		}
		if !res.Switched {
			fmt.Fprintln(stdout)
		}
		return res.Switched
	}
	fmt.Fprintf(stdout, "Installed %s %s from the marketplace, verified (signed by key %s).", res.Key, res.Version, res.KeyID)
	if res.Previous != "" {
		fmt.Fprintf(stdout, " It replaces %s %s.", res.Key, res.Previous)
	}
	if res.Behind != "" {
		fmt.Fprintf(stdout, " It is not used: the %s %s that ships with incentru is newer.\n", res.Key, res.Behind)
		return false
	}
	if res.Previous == "" && res.Replaces != "" {
		fmt.Fprintf(stdout, " It takes the place of the %s %s that ships with incentru.", res.Key, res.Replaces)
	}
	fmt.Fprint(stdout, kept)
	return true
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

// updatesOn lists how the integrations on this machine stand that have an update on offer, and those
// with something newer that updating everything leaves as they are.
func updatesOn(ix *marketplace.Index, installed map[string]integrations.Installed) (updates, stay []integrations.Standing) {
	bundled := connector.Builtin()
	for _, e := range ix.Integrations {
		s := standing(ix, e.Key, installed, bundled)
		switch {
		case s.Updates():
			updates = append(updates, s)
		case s.Current != "" && (s.Offered != "" || s.NeedsNewer != "" || s.Withdrawn != ""):
			stay = append(stay, s)
		}
	}
	return updates, stay
}

// stays says why updating everything leaves s as it is, and what can be done.
func stays(s integrations.Standing) string {
	switch {
	case s.Offered != "" && s.Withdrawn != "":
		return fmt.Sprintf("%s stays at %s, the version you asked for, but it was withdrawn: %s. %s is out: incentru integrations update %s",
			s.Key, s.Current, strings.TrimSuffix(s.Withdrawn, "."), s.Offered, s.Key)
	case s.Offered != "":
		return fmt.Sprintf("%s stays at %s, the version you asked for. %s is out: incentru integrations update %s", s.Key, s.Current, s.Offered, s.Key)
	case s.NeedsNewer != "":
		return fmt.Sprintf("%s stays at %s: %s needs a newer incentru (incentru update)", s.Key, s.Current, s.NeedsNewer)
	}
	return fmt.Sprintf("%s %s was withdrawn, and there is no newer version: %s", s.Key, s.Current, s.Withdrawn)
}

func integrationsUpdate(ctx context.Context, l localFlags, getenv func(string) string, directory string, keys []string, all bool, stdout, stderr io.Writer) int {
	ctx, job := doing.Start(ctx, directory, doing.Work{Kind: doing.Integrations})
	defer job.End()

	src := marketSource(directory, getenv)
	ix, err := marketIndex(ctx, src, stderr)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	installed, _ := installedByKey(directory)
	if len(keys) == 1 {
		if in, ok := installed[keys[0]]; ok && in.Source != connector.SourceMarketplace {
			return complain(stderr, 1, "%s is installed from a folder, not the marketplace", keys[0])
		}
		name := keys[0]
		if e, ok := integrations.Entry(ix, name); ok {
			name = firstNonEmpty(e.Name, name)
		}
		job.Step(name, "", 1, 1)
		res, err := integrations.InstallNewest(ctx, src, ix, integrations.Dir(directory), keys[0])
		if err != nil {
			return complain(stderr, 1, "%s: %v", keys[0], err)
		}
		reportInstall(res, stdout)
		warnLocked(l, getenv, directory, keys[0], stderr)
		return 0
	}
	list, stay := updatesOn(ix, installed)
	code := 0
	switch {
	case len(list) == 0 && len(stay) == 0:
		fmt.Fprintln(stdout, "Everything installed is up to date.")
	case len(list) == 0:
		fmt.Fprintln(stdout, "There is nothing to update.")
	case all:
		code = updateAll(ctx, l, getenv, directory, src, ix, list, stdout, stderr)
	default:
		showOffers(list, stdout)
	}
	for _, s := range stay {
		fmt.Fprintln(stdout, stays(s))
	}
	return code
}

func showOffers(list []integrations.Standing, stdout io.Writer) {
	fmt.Fprintf(stdout, "%-24s %-10s %-10s %s\n", "KEY", "INSTALLED", "OFFERED", "NOTE")
	for _, s := range list {
		note := ""
		if s.Withdrawn != "" {
			note = "withdrawn: " + s.Withdrawn
		} else if s.ShipsUsed {
			note = "ships with incentru"
		}
		fmt.Fprintf(stdout, "%-24s %-10s %-10s %s\n", s.Key, s.Current, s.Offered, note)
	}
	fmt.Fprintln(stdout, "\nNothing was changed. Install an update with: incentru integrations update <key> (or --all)")
}

// updateAll installs the update on offer of every integration in list, one after another. One that
// fails does not stop the others.
func updateAll(ctx context.Context, l localFlags, getenv func(string) string, directory string, src *integrations.Source, ix *marketplace.Index, list []integrations.Standing, stdout, stderr io.Writer) int {
	code, changed := 0, false
	for i, s := range list {
		doing.Current(ctx).Step(s.Name, "", i+1, len(list))
		res, err := integrations.InstallNewest(ctx, src, ix, integrations.Dir(directory), s.Key)
		if err != nil {
			code = complain(stderr, 1, "%s: %v", s.Key, err)
			continue
		}
		if reportInstalled(res, stdout) {
			fmt.Fprintln(stdout)
			changed = true
		}
		warnLocked(l, getenv, directory, s.Key, stderr)
	}
	if changed {
		fmt.Fprintln(stdout, strings.Replace(restartNote, " it;", " them;", 1))
	}
	return code
}

// listStatus says in the list whether an installed integration is verified, whether it is used and
// why, and what is on offer.
func listStatus(in integrations.Installed, s integrations.Standing, ix *marketplace.Index) string {
	if in.Source != connector.SourceMarketplace {
		status := "not verified"
		if in.Info.From != "" {
			status += ", from " + in.Info.From
		}
		if s.ShipsUsed {
			status += "; left out: a connector that ships with incentru has its key"
		}
		return status
	}
	status := "verified"
	if reason := cmp.Or(s.SetAside, s.Withdrawn); reason != "" && integrations.WithdrawnIn(ix)(in.Key, in.Version) {
		status = "withdrawn: " + reason
	}
	switch {
	case s.ShipsUsed && s.Why == integrations.WhyNewer:
		status += "; not used: the " + s.Bundled + " that ships with incentru is newer"
	case s.ShipsUsed:
		status += "; not used: the " + s.Bundled + " that ships with incentru is used instead"
	case s.Chosen && s.Bundled != "":
		status += "; used instead of the " + s.Bundled + " that ships with incentru, because you asked for this version"
	case s.Chosen:
		status += "; stays, because you asked for this version"
	case s.Why == integrations.WhyNewer:
		status += "; used: newer than the " + s.Bundled + " that ships with incentru"
	case s.Bundled != "":
		status += "; used: the same version as the one that ships with incentru"
	}
	if s.Offered != "" {
		status += "; update " + s.Offered + " on offer"
	}
	return status
}

func integrationsList(directory string, getenv func(string) string, stdout, stderr io.Writer) int {
	defer listOwnActions(directory, stdout, stderr)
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
		status := listStatus(in, standing(ix, in.Key, map[string]integrations.Installed{in.Key: in}, bundled), ix)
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
	bundled := connector.Builtin()
	b, ships := bundled.Get(key)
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
	installed, _ := installedByKey(directory)
	unused := standing(keptIndex(directory), key, installed, bundled).ShipsUsed
	if err := integrations.Remove(dir, key); err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if ships && in.Source == connector.SourceMarketplace && !unused {
		fmt.Fprintf(stdout, "Removed %s %s. The %s %s that ships with incentru is used again.\n", key, in.Version, key, b.Manifest().Version)
		return 0
	}
	fmt.Fprintf(stdout, "Removed %s.\n", key)
	return 0
}
