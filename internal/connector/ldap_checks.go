// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"cmp"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/go-ldap/ldap/v3"

	"github.com/InCentru/incentru/internal/i18n"
)

// The checks an LDAP connection test reports after a successful bind. They only read: counts by
// paged search, and on Active Directory the constructed attributes that say what the bound
// account may change (allowedChildClassesEffective, allowedAttributesEffective) and, for password
// resets, the DACL of a sample account. A probe that fails says "couldn't tell"; it never fails
// the test.

// ldapReader is the part of a directory connection the checks use.
type ldapReader interface {
	Search(*ldap.SearchRequest) (*ldap.SearchResult, error)
}

const (
	// countTime is how long a test counts for, all kinds together. A count that is not done by then
	// stops after the page it is on; the output then names its kind in counts_capped.
	countTime = 4 * time.Second
	// probeOUs is how many containers the create check reads.
	probeOUs = 20
	// The Active Directory capability in the rootDSE's supportedCapabilities.
	adCapability = "1.2.840.113556.1.4.800"
	// The LDAP_SERVER_SD_FLAGS control; asking for the DACL only lets an ordinary account read it.
	controlSDFlags = "1.2.840.113556.1.4.801"
)

type countQuery struct{ kind, filter string }

var (
	adCounts = []countQuery{
		{"people", "(&(objectCategory=person)(objectClass=user))"},
		{"groups", "(objectClass=group)"},
		{"folders", "(|(objectClass=organizationalUnit)(objectClass=container))"},
	}
	ldapCounts = []countQuery{
		{"people", "(|(objectClass=person)(objectClass=posixAccount))"},
		{"groups", "(|(objectClass=groupOfNames)(objectClass=groupOfUniqueNames)(objectClass=posixGroup)(objectClass=group))"},
		{"folders", "(|(objectClass=organizationalUnit)(objectClass=organization))"},
	}
)

// ldapChecks builds the checks and counts for a bound connection. says is whether the directory
// itself says that it is Active Directory.
func ldapChecks(c ldapReader, conn map[string]any) (checks []any, counts map[string]any, capped []any, says bool) {
	account := accountName(str(conn["bind_dn"]))
	checks = []any{reachCheck(conn), checkMsg("sign_in", i18n.F("Signed in as %s", i18n.V(account)), i18n.Msg{})}

	root := readEntry(c, "", "defaultNamingContext", "namingContexts", "supportedCapabilities")
	says = root != nil && hasFold(root.GetAttributeValues("supportedCapabilities"), adCapability)
	base := cmp.Or(str(conn["base_dn"]), wholeDirectory(root))
	if base == "" {
		return checks, nil, nil, says
	}
	ad := isAD(conn) || says

	counts = map[string]any{}
	queries := ldapCounts
	if ad {
		queries = adCounts
	}
	until := time.Now().Add(countTime)
	for _, q := range queries {
		n, over, err := countEntries(c, base, q.filter, until)
		if err != nil {
			continue
		}
		counts[q.kind] = n
		if over {
			capped = append(capped, q.kind)
		}
	}

	if !ad {
		why := i18n.F("This directory doesn't say what an account may change.")
		var none i18n.Msg
		for _, p := range []map[string]any{
			probeMsg("allow.create", nil, none, none, i18n.F("Couldn't tell whether it can create accounts"), none, "add", "clone"),
			probeMsg("allow.accounts", nil, none, none, i18n.F("Couldn't tell whether it can enable and disable accounts"), none, "enable", "disable"),
			probeMsg("allow.password", nil, none, none, i18n.F("Couldn't tell whether it can reset passwords"), none, "set_password"),
			probeMsg("allow.groups", nil, none, none, i18n.F("Couldn't tell whether it can change group members"), none, "group_add_member", "group_remove_member",
				"set_group_members", "change_group_members"),
		} {
			checks = append(checks, withDetail(p, why))
		}
		return checks, counts, capped, says
	}
	return append(checks, adProbes(c, conn, base, account)...), counts, capped, says
}

// reachCheck says which directory was reached and whether the connection is encrypted.
func reachCheck(conn map[string]any) map[string]any {
	address, secure, _ := ldapAddress(conn)
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		host = address
	}
	enc := i18n.F("%s, without encryption", i18n.V(host))
	if on, _ := conn["start_tls"].(bool); secure || on {
		enc = i18n.F("%s, over an encrypted connection", i18n.V(host))
	}
	return checkMsg("reach", i18n.F("Reached the directory"), enc)
}

// countEntries counts the entries under base matching filter, a page at a time. over says that it
// stopped at until, with more to count.
func countEntries(c ldapReader, base, filter string, until time.Time) (n int, over bool, err error) {
	paging := ldap.NewControlPaging(1000)
	req := ldap.NewSearchRequest(base, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 0, 0, false,
		filter, []string{"1.1"}, []ldap.Control{paging})
	for {
		res, err := c.Search(req)
		if !usable(res, err) {
			return 0, false, err
		}
		n += len(res.Entries)
		if err != nil {
			return n, true, nil // the directory stopped at a limit of its own
		}
		ctl, _ := ldap.FindControl(res.Controls, ldap.ControlTypePaging).(*ldap.ControlPaging)
		if ctl == nil || len(ctl.Cookie) == 0 {
			return n, false, nil
		}
		paging.SetCookie(ctl.Cookie)
		if !time.Now().Before(until) {
			// A page size of zero with the cookie tells the server to drop the rest.
			paging.PagingSize = 0
			_, _ = c.Search(req)
			return n, true, nil
		}
	}
}

// readEntry reads one entry by DN with a base-scope search; nil when it cannot be read.
func readEntry(c ldapReader, dn string, attrs ...string) *ldap.Entry {
	return readEntryWith(c, dn, nil, attrs...)
}

func readEntryWith(c ldapReader, dn string, controls []ldap.Control, attrs ...string) *ldap.Entry {
	res, err := c.Search(ldap.NewSearchRequest(dn, ldap.ScopeBaseObject, ldap.NeverDerefAliases, 0, 0, false,
		"(objectClass=*)", attrs, controls))
	if err != nil || len(res.Entries) == 0 {
		return nil
	}
	return res.Entries[0]
}

// findDNs lists up to limit DNs under base matching filter.
func findDNs(c ldapReader, base, filter string, limit int) ([]string, error) {
	res, err := c.Search(ldap.NewSearchRequest(base, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, limit, 0, false,
		filter, []string{"1.1"}, nil))
	if !usable(res, err) {
		if err == nil {
			err = fmt.Errorf("no result")
		}
		return nil, err
	}
	var dns []string
	for _, e := range res.Entries {
		dns = append(dns, e.DN)
	}
	return dns, nil
}

func hasFold(vals []string, want string) bool {
	for _, v := range vals {
		if strings.EqualFold(v, want) {
			return true
		}
	}
	return false
}

// parentOf is the DN without its first RDN.
func parentOf(dn string) string {
	if _, rest, ok := strings.Cut(dn, ","); ok {
		return rest
	}
	return dn
}

// adProbes says what the bound account may do on Active Directory.
func adProbes(c ldapReader, conn map[string]any, base, account string) []any {
	bindDN := str(conn["bind_dn"])
	ask := func(right, place string) string {
		return fmt.Sprintf("Ask whoever manages the directory to delegate %q on %s to %s.", right, place, account)
	}
	const manage = "Create, delete, and manage user accounts"
	var out []any

	// Create: allowedChildClassesEffective on the base and on the first containers under it.
	var where []string
	read := false
	targets := []string{base}
	if dns, err := findDNs(c, base, fmt.Sprintf("(|(objectClass=organizationalUnit)(distinguishedName=%s))",
		ldap.EscapeFilter("CN=Users,"+base)), probeOUs); err == nil {
		targets = append(targets, dns...)
	}
	for _, dn := range targets {
		e := readEntry(c, dn, "allowedChildClassesEffective")
		if e == nil {
			continue
		}
		read = true
		if hasFold(e.GetAttributeValues("allowedChildClassesEffective"), "user") {
			where = append(where, dn)
		}
	}
	var canCreate *bool
	var yes i18n.Msg
	if read {
		canCreate = boolp(len(where) > 0)
	}
	if len(where) > 0 {
		yes = i18n.F("Can create accounts in %s", i18n.V(friendlyPath(where[0])))
		if len(where) > 1 {
			yes = i18n.F("Can create accounts in %s and %s", i18n.V(friendlyPath(where[0])),
				i18n.P(len(where)-1, "%d more place", "%d more places"))
		}
	}
	out = append(out, probeMsg("allow.create", canCreate, yes, i18n.F("Can't create accounts"),
		i18n.F("Couldn't tell whether it can create accounts"),
		i18n.V(ask(manage, "the folder new people go in")), "add", "clone"))

	// Accounts, unlock and password: a sample account other than the bound one.
	userFilter := fmt.Sprintf("(&(objectCategory=person)(objectClass=user)(!(distinguishedName=%s)))", ldap.EscapeFilter(bindDN))
	users, _ := findDNs(c, base, userFilter, 1)
	var attrs []string
	var sample *ldap.Entry
	place := friendlyPath(base)
	if len(users) > 0 {
		place = friendlyPath(parentOf(users[0]))
		if sample = readEntry(c, users[0], "allowedAttributesEffective"); sample != nil {
			attrs = sample.GetAttributeValues("allowedAttributesEffective")
		}
	}
	userProbe := func(key, attr string, yes, no, unsure i18n.Msg, right string, actions ...string) map[string]any {
		var ok *bool
		if sample != nil {
			ok = boolp(hasFold(attrs, attr))
		}
		p := probeMsg(key, ok, yes, no, unsure, i18n.V(ask(right, place)), actions...)
		if len(users) == 0 {
			p = withDetail(p, i18n.F("There are no accounts under %s to check against.", i18n.V(friendlyPath(base))))
		}
		return p
	}
	out = append(out,
		userProbe("allow.accounts", "userAccountControl", i18n.F("Can enable and disable accounts"),
			i18n.F("Can't enable or disable accounts"), i18n.F("Couldn't tell whether it can enable and disable accounts"),
			manage, "enable", "disable"),
		userProbe("allow.unlock", "lockoutTime", i18n.F("Can unlock accounts"), i18n.F("Can't unlock accounts"),
			i18n.F("Couldn't tell whether it can unlock accounts"), manage, "unlock"))

	const reset = "Reset user passwords and force password change at next logon"
	pw := userProbe("allow.password", "unicodePwd", i18n.F("Can reset passwords"), i18n.F("Can't reset passwords"),
		i18n.F("Couldn't tell whether it can reset passwords"), reset, "set_password")
	if pw["ok"] == false {
		// No write access to the attribute: the right is usually the Reset Password extended right.
		var ok *bool
		if v, err := resetRight(c, conn, base, users[0]); err == nil {
			ok = boolp(v)
		}
		pw = probeMsg("allow.password", ok, i18n.F("Can reset passwords"), i18n.F("Can't reset passwords"),
			i18n.F("Couldn't tell whether it can reset passwords"), i18n.V(ask(reset, place)), "set_password")
	}
	out = append(out, pw)

	// Groups: write access to member on a sample group.
	var canGroups *bool
	groupPlace := friendlyPath(base)
	if groups, _ := findDNs(c, base, "(objectClass=group)", 1); len(groups) > 0 {
		groupPlace = friendlyPath(parentOf(groups[0]))
		if e := readEntry(c, groups[0], "allowedAttributesEffective"); e != nil {
			canGroups = boolp(hasFold(e.GetAttributeValues("allowedAttributesEffective"), "member"))
		}
	}
	out = append(out, probeMsg("allow.groups", canGroups, i18n.F("Can change group members"), i18n.F("Can't change group members"),
		i18n.F("Couldn't tell whether it can change group members"),
		i18n.V(ask("Modify the membership of a group", groupPlace)), "group_add_member", "group_remove_member",
		"set_group_members", "change_group_members"))
	return out
}

// resetRight checks the Reset Password extended right on target for the bound account and its
// groups.
func resetRight(c ldapReader, conn map[string]any, base, target string) (bool, error) {
	sdFlags := &ldap.ControlString{ControlType: controlSDFlags,
		ControlValue: string([]byte{0x30, 0x03, 0x02, 0x01, 0x04})} // SEQUENCE { INTEGER 4 }: the DACL
	e := readEntryWith(c, target, []ldap.Control{sdFlags}, "nTSecurityDescriptor")
	if e == nil {
		return false, fmt.Errorf("the security descriptor is not readable")
	}
	sd := e.GetRawAttributeValue("nTSecurityDescriptor")
	if len(sd) == 0 {
		return false, fmt.Errorf("the security descriptor is not readable")
	}
	sids, err := ownSIDs(c, conn, base)
	if err != nil {
		return false, err
	}
	return canResetPassword(sd, sids)
}

// ownSIDs are the bound account's SID, its groups' SIDs (tokenGroups) and the well-known SIDs
// every signed-in account has.
func ownSIDs(c ldapReader, conn map[string]any, base string) (map[string]bool, error) {
	bindDN := str(conn["bind_dn"])
	dn := bindDN
	if !strings.Contains(bindDN, "=") {
		filter := "(userPrincipalName=" + ldap.EscapeFilter(bindDN) + ")"
		if _, sam, ok := strings.Cut(bindDN, `\`); ok {
			filter = "(sAMAccountName=" + ldap.EscapeFilter(sam) + ")"
		}
		dns, err := findDNs(c, base, filter, 1)
		if err != nil || len(dns) == 0 {
			return nil, fmt.Errorf("the bound account was not found")
		}
		dn = dns[0]
	}
	e := readEntry(c, dn, "objectSid", "tokenGroups")
	if e == nil {
		return nil, fmt.Errorf("the bound account is not readable")
	}
	groups := e.GetRawAttributeValues("tokenGroups")
	if len(groups) == 0 {
		return nil, fmt.Errorf("the bound account's groups are not readable")
	}
	sids := map[string]bool{"S-1-1-0": true, "S-1-5-11": true}
	for _, raw := range append(groups, e.GetRawAttributeValue("objectSid")) {
		if s, _, err := sidString(raw); err == nil {
			sids[s] = true
		}
	}
	return sids, nil
}
