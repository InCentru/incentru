// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/doing"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/integrations"
	"github.com/InCentru/incentru/internal/marketplace"
)

// integrationsNote says what picks up a change of integrations.
var integrationsNote = i18n.T(i18n.English, "AI tools that are open see the change after they restart.")

// The install failures, in words for someone who has never seen the error behind them.
var (
	installUnreachable = i18n.T(i18n.English, "The marketplace can't be reached. Check this computer's internet connection and try again.")
	installNotVerified = i18n.T(i18n.English, "This download did not pass incentru's safety checks, so nothing was installed. Try again later; if it keeps happening, report it.")
	installNeedsNewer  = i18n.T(i18n.English, "This integration needs a newer incentru. Update incentru under Settings, or wait for its next version if you have the newest.")
	installFailed      = i18n.T(i18n.English, "This integration could not be installed, so nothing was changed.")
)

// indexKept is how long the app uses the marketplace index kept on this machine before it fetches
// it again, and refreshWait how long that may take while there is a kept one to show instead.
const (
	indexKept   = 24 * time.Hour
	refreshWait = 10 * time.Second
)

// Integrations lists the marketplace's integrations and what is installed. It uses the index kept
// on this machine while that is less than a day old, unless refresh asks for a new one.
func (o *nodeOps) Integrations(ctx context.Context, refresh bool) (client.IntegrationsView, error) {
	src := marketSource(o.directory, o.getenv)
	var v client.IntegrationsView
	var ix *marketplace.Index
	if !refresh {
		ix, _ = src.Cached()
		v.Cached = ix != nil
	}
	if ix == nil || time.Since(src.KeptAt()) > indexKept {
		var st integrations.IndexState
		var err error
		fetch := ctx
		if ix != nil {
			var cancel context.CancelFunc
			fetch, cancel = context.WithTimeout(ctx, refreshWait)
			defer cancel()
		}
		ix, st, err = src.Index(fetch)
		if err != nil {
			v.Problem = err.Error()
		}
		v.Cached, v.Problem = st.Cached, firstNonEmpty(v.Problem, st.Problem)
	}
	installed, errs := installedByKey(o.directory)
	bundled := connector.Builtin()
	seen := map[string]bool{}
	if ix != nil {
		v.Serial, v.Generated = ix.Serial, ix.Generated
		for i := range ix.Integrations {
			e := &ix.Integrations[i]
			seen[e.Key] = true
			v.Entries = append(v.Entries, integrationEntry(ix, e, installed, bundled, i18n.From(ctx)))
		}
	}
	for key, in := range installed {
		if seen[key] {
			continue
		}
		m := connector.ModuleOf(in.Connector)
		v.Entries = append(v.Entries, client.IntegrationEntry{Key: key, Name: m.Name, Category: m.Category,
			Description: m.T(i18n.From(ctx), m.Description), Publisher: m.Publisher, Installed: in.Version, Source: in.Source,
			Current: standing(ix, key, installed, bundled).Current})
	}
	for _, err := range errs {
		var le *integrations.LoadError
		if errors.As(err, &le) {
			v.Entries = append(v.Entries, client.IntegrationEntry{Key: le.Key, Name: le.Key, Problem: le.Error()})
		}
	}
	if v.Entries == nil {
		v.Entries = []client.IntegrationEntry{}
	}
	return v, nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func integrationEntry(ix *marketplace.Index, e *marketplace.IndexEntry, installed map[string]integrations.Installed, bundled *connector.Registry, lang string) client.IntegrationEntry {
	out := client.IntegrationEntry{Key: e.Key, Name: e.Name, Category: e.Category, Description: cmp.Or(e.Descriptions[lang], e.Description), Publisher: e.Publisher,
		Page: "https://marketplace.incentru.com/" + url.PathEscape(e.Key) + "/"}
	if e.Logo != "" && connector.CheckLogo([]byte(e.Logo)) == nil {
		out.Logo = "/api/integrations/" + url.PathEscape(e.Key) + "/logo"
	}
	if r, _, note, err := integrations.Pick(ix, e.Key, ""); err == nil {
		out.Latest, out.LatestNote = r.Version, note
		out.System, out.Tested = r.Compatibility.System, integrations.Tested(r)
	} else {
		out.LatestNote, out.NeedsNewer = err.Error(), errors.Is(err, integrations.ErrNeedsNewer)
	}
	for _, rel := range integrations.Releases(e) {
		ir := client.IntegrationRelease{Version: rel.Version}
		if r, _, ok := ix.Find(e.Key, rel.Version); ok {
			ir.Released = r.Released
		}
		if rel.Withdrawn != nil {
			ir.Withdrawn = rel.Withdrawn.Reason
		}
		out.Releases = append(out.Releases, ir)
	}
	s := standing(ix, e.Key, installed, bundled)
	out.Bundled, out.Installed, out.Current = s.Bundled, s.Installed, s.Current
	if in, ok := installed[e.Key]; ok {
		out.Source = in.Source
	}
	out.Update, out.Withdrawn, out.Chosen, out.Why = s.Offered, s.Withdrawn, s.Chosen, whyUsed(lang, s)
	return out
}

// whyUsed says in a sentence which version of an integration is used and why, or nothing when
// there was nothing to choose between.
func whyUsed(lang string, s integrations.Standing) string {
	switch {
	case s.Dev:
	case s.ShipsUsed && s.SetAside != "":
		return i18n.T(lang, "Version %s, which comes with incentru, is used. Version %s was withdrawn by its maker: %s", s.Bundled, s.Installed, s.SetAside)
	case s.ShipsUsed && s.Installed != "":
		return i18n.T(lang, "Version %s, which comes with incentru, is used, because it is newer than version %s from the marketplace.", s.Bundled, s.Installed)
	case s.Chosen:
		return i18n.T(lang, "Version %s is used because it was chosen by its number. It stays until you update it.", s.Current)
	case s.Why == integrations.WhyNewer:
		return i18n.T(lang, "Version %s from the marketplace is used, because it is newer than version %s, which comes with incentru.", s.Installed, s.Bundled)
	}
	return ""
}

func (o *nodeOps) InstallIntegration(ctx context.Context, key, version string) (client.IntegrationResult, error) {
	if !integrations.ValidKey(key) {
		return client.IntegrationResult{}, client.Problemf(http.StatusBadRequest, "%q is not a known integration.", key)
	}
	ctx, job := doing.Start(ctx, o.directory, doing.Work{Kind: doing.Install, System: o.integrationName(key)})
	defer job.End()
	o.installMu.Lock()
	res, err := integrations.Install(ctx, marketSource(o.directory, o.getenv), integrations.Dir(o.directory), key, version)
	o.installMu.Unlock()
	if err != nil {
		return client.IntegrationResult{}, &client.Problem{Status: http.StatusConflict, Message: i18n.Tc(ctx, installProblem(err)), Detail: err.Error()}
	}
	name := firstNonEmpty(res.Name, key)
	msg := i18n.Tc(ctx, "%s is installed and checked.", name) + " " + i18n.Tc(ctx, integrationsNote)
	if res.Unchanged {
		msg = i18n.Tc(ctx, "%s %s is already installed.", name, res.Version)
	}
	if res.Note != "" {
		msg += " " + sentence(res.Note)
	}
	return client.IntegrationResult{Result: res, Message: msg}, nil
}

// integrationName is what the marketplace calls key, or key when it isn't known yet.
func (o *nodeOps) integrationName(key string) string {
	if ix, _ := marketSource(o.directory, o.getenv).Cached(); ix != nil {
		if e, ok := integrations.Entry(ix, key); ok {
			return firstNonEmpty(e.Name, key)
		}
	}
	return key
}

// installProblem is why an install failed, in words for the app.
func installProblem(err error) string {
	switch {
	case errors.Is(err, integrations.ErrUnreachable):
		return installUnreachable
	case errors.Is(err, integrations.ErrNotVerified):
		return installNotVerified
	case errors.Is(err, integrations.ErrNeedsNewer):
		return installNeedsNewer
	}
	return installFailed
}

func (o *nodeOps) IntegrationLogo(_ context.Context, key string) ([]byte, error) {
	ix, _ := marketSource(o.directory, o.getenv).Cached()
	if ix != nil {
		if e, ok := integrations.Entry(ix, key); ok && e.Logo != "" {
			if svg := []byte(e.Logo); connector.CheckLogo(svg) == nil {
				return svg, nil
			}
		}
	}
	return nil, client.Problemf(http.StatusNotFound, "There is no such logo.")
}

func (o *nodeOps) RemoveIntegration(ctx context.Context, key string) (client.IntegrationResult, error) {
	dir := integrations.Dir(o.directory)
	in, ok := integrations.Read(dir, key)
	if !ok {
		return client.IntegrationResult{}, client.Problemf(http.StatusNotFound, "%s is not installed.", key)
	}
	bundled := connector.Builtin()
	b, ships := bundled.Get(key)
	if !ships {
		_, data, err := o.open()
		if err != nil {
			return client.IntegrationResult{}, err
		}
		var using []string
		for _, c := range data.Connections {
			if c.Connector == key {
				using = append(using, c.Name)
			}
		}
		if len(using) > 0 {
			return client.IntegrationResult{}, client.Problemf(http.StatusConflict,
				"%s is still used by the systems %s. Remove those systems first.", key, strings.Join(using, ", "))
		}
	}
	name := key
	installed, _ := installedByKey(o.directory)
	if installed[key].Connector != nil {
		if m := connector.ModuleOf(installed[key].Connector); m != nil {
			name = firstNonEmpty(m.Name, key)
		}
	}
	unused := standing(keptIndex(o.directory), key, installed, bundled).ShipsUsed
	o.installMu.Lock()
	err := integrations.Remove(dir, key)
	o.installMu.Unlock()
	if err != nil {
		return client.IntegrationResult{}, err
	}
	res := client.IntegrationResult{Result: integrations.Result{Key: key, Previous: in.Version}}
	res.Message = i18n.Tc(ctx, "%s is removed.", name) + " " + i18n.Tc(ctx, integrationsNote)
	if ships && in.Source == connector.SourceMarketplace && !unused {
		res.Replaces = b.Manifest().Version
		res.Message = i18n.Tc(ctx, "%s %s is removed, and the version that comes with incentru (%s) is used again.",
			name, in.Version, b.Manifest().Version) + " " + i18n.Tc(ctx, integrationsNote)
	}
	return res, nil
}

// releases returns a lookup of the marketplace release of a connector as this machine has it:
// the release of one installed from the marketplace, or for one that ships with incentru, the
// release with the same version and digest in the index kept on this machine. It reads what is
// installed and the kept index once.
func releases(directory string, getenv func(string) string) func(key string) *marketplace.Release {
	all, _ := installedByKey(directory)
	ix, _ := marketSource(directory, getenv).Cached()
	bundled := connector.Builtin()
	installed := map[string]integrations.Installed{}
	for _, in := range usedHere(directory, slices.Collect(maps.Values(all)), bundled) {
		installed[in.Key] = in
	}
	return func(key string) *marketplace.Release {
		if in, ok := installed[key]; ok {
			return in.Release
		}
		c, ok := bundled.Get(key)
		if !ok || ix == nil {
			return nil
		}
		r, _, ok := ix.Find(key, c.Manifest().Version)
		if !ok || r.Digest != integrations.Digest(c) {
			return nil
		}
		return r
	}
}

// testCompatibility reads the system version a connection test reported, in its output's
// system_version, and compares it with the versions the connector's release was tested against.
// It returns nil when the test reported no version.
func testCompatibility(directory string, getenv func(string) string, key string, out []byte) *integrations.Match {
	var v struct {
		SystemVersion string `json:"system_version"`
	}
	if json.Unmarshal(out, &v) != nil || strings.TrimSpace(v.SystemVersion) == "" {
		return nil
	}
	r := releases(directory, getenv)(key)
	if r == nil {
		return &integrations.Match{Version: v.SystemVersion, How: "none"}
	}
	m := integrations.Compare(r, v.SystemVersion)
	return &m
}

// compatibilityLine says in a sentence how the system's version compares with the tested ones.
func compatibilityLine(m *integrations.Match) string {
	switch {
	case m == nil:
		return ""
	case m.Release == "":
		return "System version: " + m.Version
	case len(m.All) == 0:
		return fmt.Sprintf("System version: %s; release %s lists no tests against a live system", m.Version, m.Release)
	case m.How == "exact":
		return fmt.Sprintf("System version: %s; release %s was tested with %s %s (%s)", m.Version, m.Release, m.System, m.Tested, m.Result)
	case m.How == "none":
		return fmt.Sprintf("System version: %s; not among the versions release %s was tested with (%s)", m.Version, m.Release, strings.Join(m.All, ", "))
	}
	return fmt.Sprintf("System version: %s; release %s was tested with %s %s (%s), the closest version", m.Version, m.Release, m.System, m.Tested, m.Result)
}
