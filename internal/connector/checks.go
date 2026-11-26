// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"strings"

	"github.com/go-ldap/ldap/v3"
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
