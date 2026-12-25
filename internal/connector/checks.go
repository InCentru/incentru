// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"strings"

	"github.com/go-ldap/ldap/v3"

	"github.com/InCentru/incentru/internal/i18n"
)

// A connection test may report checks: plain-word statements about what the connection can do,
// each true, false or unknown (nil). Outputs are built from maps and slices only, so the agent can
// scrub resolved secrets from them before they leave the machine.

// check is a passed check with an optional detail line.
func check(key, title, detail string) map[string]any {
	c := map[string]any{"key": key, "ok": true, "title": title}
	if detail != "" {
		c["detail"] = detail
	}
	return c
}

// probe is a permission check. The title is yes, no or unsure by ok; fix is kept only when ok is
// false. actions are the connector's own action keys the check gates.
func probe(key string, ok *bool, yes, no, unsure, fix string, actions ...string) map[string]any {
	c := map[string]any{"key": key}
	switch {
	case ok == nil:
		c["ok"], c["title"] = nil, unsure
	case *ok:
		c["ok"], c["title"] = true, yes
	default:
		c["ok"], c["title"] = false, no
		if fix != "" {
			c["fix"] = fix
		}
	}
	if len(actions) > 0 {
		as := make([]any, len(actions))
		for i, a := range actions {
			as[i] = a
		}
		c["actions"] = as
	}
	return c
}

// checkMsg is check with texts any language can be made from: title and detail are in English,
// and title_msg and detail_msg keep them translatable.
func checkMsg(key string, title, detail i18n.Msg) map[string]any {
	return withMsgs(check(key, title.English(), detail.English()), title, detail)
}

// probeMsg is probe with texts any language can be made from, as checkMsg.
func probeMsg(key string, ok *bool, yes, no, unsure, fix i18n.Msg, actions ...string) map[string]any {
	c := probe(key, ok, yes.English(), no.English(), unsure.English(), fix.English(), actions...)
	title := unsure
	switch {
	case ok == nil:
	case *ok:
		title = yes
	default:
		title = no
		if fix.English() != "" {
			c["fix_msg"] = plain(fix)
		}
	}
	return withMsgs(c, title, i18n.Msg{})
}

// withMsgs adds the translatable forms of a check's title and detail, each when it says something.
func withMsgs(c map[string]any, title, detail i18n.Msg) map[string]any {
	if title.English() != "" {
		c["title_msg"] = plain(title)
	}
	if detail.English() != "" {
		c["detail_msg"] = plain(detail)
	}
	return c
}

// withDetail sets a check's detail line, in English and in its translatable form.
func withDetail(c map[string]any, detail i18n.Msg) map[string]any {
	c["detail"] = detail.English()
	return withMsgs(c, i18n.Msg{}, detail)
}

// withChecks adds checks to a test output, and counts when there are any.
func withChecks(out map[string]any, checks []any, counts map[string]any) map[string]any {
	out["checks"] = checks
	if len(counts) > 0 {
		out["counts"] = counts
	}
	return out
}

// accountName is the short name of a bind identity: the first RDN value of a DN
// ("cn=svc-incentru,ou=Staff,..." gives "svc-incentru"), otherwise the identity as given.
func accountName(bindDN string) string {
	if strings.Contains(bindDN, "=") {
		if dn, err := ldap.ParseDN(bindDN); err == nil && len(dn.RDNs) > 0 && len(dn.RDNs[0].Attributes) > 0 {
			return dn.RDNs[0].Attributes[0].Value
		}
	}
	return bindDN
}

func boolp(b bool) *bool { return &b }
