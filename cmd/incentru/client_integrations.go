// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/integrations"
	"github.com/InCentru/incentru/internal/marketplace"
	"github.com/InCentru/incentru/internal/update"
)

// integrationsNote says what picks up a change of integrations.
const integrationsNote = "AI tools that are open see the change after they restart."

// The install failures, in words for someone who has never seen the error behind them.
const (
	installUnreachable = "The marketplace can't be reached. Check this computer's internet connection and try again."
	installNotVerified = "This download did not pass incentru's safety checks, so nothing was installed. Try again later; if it keeps happening, report it."
	installNeedsNewer  = "This integration needs a newer incentru. Update incentru on the This machine page first."
	installFailed      = "This integration could not be installed, so nothing was changed."
)

func (o *nodeOps) Integrations(ctx context.Context, refresh bool) (client.IntegrationsView, error) {
	src := marketSource(o.directory, o.getenv)
	var v client.IntegrationsView
	var ix *marketplace.Index
	if !refresh {
		ix, _ = src.Cached()
		v.Cached = ix != nil
	}
	if ix == nil {
		var st integrations.IndexState
		var err error
		ix, st, err = src.Index(ctx)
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
			v.Entries = append(v.Entries, integrationEntry(ix, e, installed, bundled))
		}
	}
	for key, in := range installed {
		if seen[key] {
			continue
		}
		m := connector.ModuleOf(in.Connector)
		v.Entries = append(v.Entries, client.IntegrationEntry{Key: key, Name: m.Name, Category: m.Category,
			Description: m.Description, Publisher: m.Publisher, Installed: in.Version, Source: in.Source})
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

func integrationEntry(ix *marketplace.Index, e *marketplace.IndexEntry, installed map[string]integrations.Installed, bundled *connector.Registry) client.IntegrationEntry {
	out := client.IntegrationEntry{Key: e.Key, Name: e.Name, Category: e.Category, Description: e.Description, Publisher: e.Publisher,
		Page: "https://marketplace.incentru.com/" + url.PathEscape(e.Key) + "/"}
	if e.Logo != "" && connector.CheckLogo([]byte(e.Logo)) == nil {
		out.Logo = "/api/integrations/" + url.PathEscape(e.Key) + "/logo"
	}
	if r, _, note, err := integrations.Pick(ix, e.Key, ""); err == nil {
		out.Latest, out.LatestNote = r.Version, note
		out.System, out.Tested = r.Compatibility.System, integrations.Tested(r)
	} else {
		out.LatestNote = err.Error()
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
	current := ""
	if b, ok := bundled.Get(e.Key); ok {
		out.Bundled = b.Manifest().Version
		current = out.Bundled
	}
	if in, ok := installed[e.Key]; ok {
		out.Installed, out.Source = in.Version, in.Source
		current = in.Version
		if in.Source != connector.SourceMarketplace {
			current = "" // installed from a folder: nothing to offer over it
		}
		if _, ir, ok := ix.Find(e.Key, in.Version); ok && ir.Withdrawn != nil {
			out.Withdrawn = ir.Withdrawn.Reason
		}
	}
	if current != "" && update.Newer(out.Latest, current) {
		out.Update = out.Latest
	}
	return out
}

func (o *nodeOps) InstallIntegration(ctx context.Context, key, version string) (client.IntegrationResult, error) {
	if !integrations.ValidKey(key) {
		return client.IntegrationResult{}, client.Problemf(http.StatusBadRequest, "%q is not an integration key", key)
	}
	res, err := integrations.Install(ctx, marketSource(o.directory, o.getenv), integrations.Dir(o.directory), key, version)
	if err != nil {
		msg := installFailed
		switch {
		case errors.Is(err, integrations.ErrUnreachable):
			msg = installUnreachable
		case errors.Is(err, integrations.ErrNotVerified):
			msg = installNotVerified
		case errors.Is(err, integrations.ErrNeedsNewer):
			msg = installNeedsNewer
		}
		return client.IntegrationResult{}, &client.Problem{Status: http.StatusConflict, Message: msg, Detail: err.Error()}
	}
	name := firstNonEmpty(res.Name, key)
	msg := fmt.Sprintf("%s is installed and checked. %s", name, integrationsNote)
	if res.Unchanged {
		msg = fmt.Sprintf("%s %s is already installed.", name, res.Version)
	}
	if res.Note != "" {
		msg += " " + sentence(res.Note)
	}
	return client.IntegrationResult{Result: res, Message: msg}, nil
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
	return nil, client.Problemf(http.StatusNotFound, "no such logo")
}

func (o *nodeOps) RemoveIntegration(ctx context.Context, key string) (client.IntegrationResult, error) {
	dir := integrations.Dir(o.directory)
	in, ok := integrations.Read(dir, key)
	if !ok {
		return client.IntegrationResult{}, client.Problemf(http.StatusNotFound, "%s is not installed", key)
	}
	b, ships := connector.Builtin().Get(key)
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
				"%s is still used by the connections %s. Remove those connections first.", key, strings.Join(using, ", "))
		}
	}
	name := key
	if l, _ := installedByKey(o.directory); l[key].Connector != nil {
		if m := connector.ModuleOf(l[key].Connector); m != nil {
			name = firstNonEmpty(m.Name, key)
		}
	}
	if err := integrations.Remove(dir, key); err != nil {
		return client.IntegrationResult{}, err
	}
	res := client.IntegrationResult{Result: integrations.Result{Key: key, Previous: in.Version}}
	res.Message = fmt.Sprintf("%s is removed. %s", name, integrationsNote)
	if ships && in.Source == connector.SourceMarketplace {
		res.Replaces = b.Manifest().Version
		res.Message = fmt.Sprintf("%s %s is removed, and the version that comes with incentru (%s) is used again. %s",
			name, in.Version, b.Manifest().Version, integrationsNote)
	}
	return res, nil
}

// releases returns a lookup of the marketplace release of a connector as this machine has it:
// the release of one installed from the marketplace, or for one that ships with incentru, the
// release with the same version and digest in the index kept on this machine. It reads what is
// installed and the kept index once.
func releases(directory string, getenv func(string) string) func(key string) *marketplace.Release {
	installed, _ := installedByKey(directory)
	ix, _ := marketSource(directory, getenv).Cached()
	bundled := connector.Builtin()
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
