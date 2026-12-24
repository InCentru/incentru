// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/when"
)

// ianaBootstrap is IANA's list of the RDAP service of each top-level domain (RFC 9224).
const ianaBootstrap = "https://data.iana.org/rdap/dns.json"

// bootstrapCache keeps each bootstrap file for a day.
var bootstrapCache = struct {
	sync.Mutex
	files map[string]bootstrapFile
}{files: map[string]bootstrapFile{}}

type bootstrapFile struct {
	fetched  time.Time
	services map[string]string // top-level domain (or longer suffix) → RDAP base address
}

func (w Website) rdapServices(ctx context.Context) (map[string]string, error) {
	src := w.Bootstrap
	if src == "" {
		src = ianaBootstrap
	}
	bootstrapCache.Lock()
	f, ok := bootstrapCache.files[src]
	bootstrapCache.Unlock()
	if ok && time.Since(f.fetched) < 24*time.Hour {
		return f.services, nil
	}
	resp, body, err := w.fetch(ctx, w.client(true), http.MethodGet, src)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the RDAP list answered %d", resp.StatusCode)
	}
	var doc struct {
		Services [][][]string `json:"services"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, err
	}
	services := map[string]string{}
	for _, s := range doc.Services {
		if len(s) < 2 || len(s[1]) == 0 {
			continue
		}
		base := s[1][0]
		for _, u := range s[1] {
			if strings.HasPrefix(u, "https://") {
				base = u
				break
			}
		}
		for _, tld := range s[0] {
			services[strings.ToLower(tld)] = base
		}
	}
	bootstrapCache.Lock()
	bootstrapCache.files[src] = bootstrapFile{fetched: time.Now(), services: services}
	bootstrapCache.Unlock()
	return services, nil
}

type domainInfo struct {
	Domain     string    `json:"domain"`
	Known      bool      `json:"known"`
	Registrar  string    `json:"registrar,omitempty"`
	Registered time.Time `json:"registered,omitzero"`
	Changed    time.Time `json:"last_changed,omitzero"`
	Expires    time.Time `json:"expires,omitzero"`
	DaysLeft   int       `json:"days_left,omitempty"`
	Says       []string  `json:"says"`
	// words says when the registration runs out, in a form any language can be made from.
	words i18n.Msg
	// silent says the registry publishes no dates at all.
	silent bool
}

// domain reads the registration of host's domain from its registry over RDAP. A registry with no
// RDAP service, or one that does not answer, gives known false and says so.
func (w Website) domain(ctx context.Context, host string) domainInfo {
	name := registrable(host)
	if name == "" {
		return domainInfo{Domain: host, Says: []string{host + " is not a registered domain name"}}
	}
	d := domainInfo{Domain: name}
	tld := name[strings.LastIndex(name, ".")+1:]
	services, err := w.rdapServices(ctx)
	if err != nil {
		d.Says = []string{"The list of domain registries could not be read, so the registration of " + name + " is unknown"}
		return d
	}
	base := ""
	for suffix := name; suffix != ""; {
		if b, ok := services[suffix]; ok {
			base = b
			break
		}
		i := strings.Index(suffix, ".")
		if i < 0 {
			break
		}
		suffix = suffix[i+1:]
	}
	if base == "" {
		d.silent = true
		d.Says = []string{"The registry for ." + tld + " does not publish expiry dates"}
		return d
	}
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"domain/"+name, nil)
	if err != nil {
		d.Says = []string{"The registry for ." + tld + " could not be asked about " + name}
		return d
	}
	req.Header.Set("Accept", "application/rdap+json")
	req.Header.Set("User-Agent", websiteUserAgent())
	resp, err := w.client(true).Do(req)
	if err != nil {
		d.Says = []string{"The registry for ." + tld + " did not answer about " + name}
		return d
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		d.Says = []string{"The registry for ." + tld + " does not know " + name}
		return d
	}
	var doc rdapDomain
	if resp.StatusCode != http.StatusOK || json.NewDecoder(http.MaxBytesReader(nil, resp.Body, websiteBodyLimit)).Decode(&doc) != nil {
		d.Says = []string{"The registry for ." + tld + " did not answer about " + name}
		return d
	}
	d.Known = true
	for _, e := range doc.Events {
		t, err := time.Parse(time.RFC3339, e.Date)
		if err != nil {
			continue
		}
		switch e.Action {
		case "expiration":
			d.Expires = t.UTC()
		case "registration":
			d.Registered = t.UTC()
		case "last changed":
			d.Changed = t.UTC()
		}
	}
	for _, e := range doc.Entities {
		for _, r := range e.Roles {
			if r == "registrar" {
				d.Registrar = vcardName(e.VCard)
			}
		}
	}
	now := w.now()
	with := ""
	if d.Registrar != "" {
		with = ", with " + d.Registrar
	}
	if d.Expires.IsZero() {
		d.Says = []string{name + " is registered" + with + "; the registry does not say until when"}
		return d
	}
	d.DaysLeft = when.DaysUntil(d.Expires, now)
	if d.DaysLeft < 0 {
		d.words = i18n.F("The registration of %s ran out on %s", i18n.V(name), when.Date(d.Expires, now))
		d.Says = []string{fmt.Sprintf("The registration of %s ran out on %s%s", name, d.Expires.Format("2 January 2006"), with)}
	} else {
		d.words = i18n.F("%s is registered until %s (%s)", i18n.V(name), when.Date(d.Expires, now), when.Days(d.DaysLeft))
		d.Says = []string{fmt.Sprintf("%s is registered until %s%s (%s)", name, d.Expires.Format("2 January 2006"), with, when.Days(d.DaysLeft).English())}
	}
	return d
}

type rdapDomain struct {
	Events []struct {
		Action string `json:"eventAction"`
		Date   string `json:"eventDate"`
	} `json:"events"`
	Entities []struct {
		Roles []string        `json:"roles"`
		VCard json.RawMessage `json:"vcardArray"`
	} `json:"entities"`
}

// vcardName is the fn (formatted name) of a jCard: ["vcard", [["fn", {}, "text", "Name"], ...]].
func vcardName(raw json.RawMessage) string {
	var card []any
	if json.Unmarshal(raw, &card) != nil || len(card) < 2 {
		return ""
	}
	props, _ := card[1].([]any)
	for _, p := range props {
		prop, _ := p.([]any)
		if len(prop) >= 4 && prop[0] == "fn" {
			if s, ok := prop[3].(string); ok {
				return s
			}
		}
	}
	return ""
}
