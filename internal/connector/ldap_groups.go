// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"cmp"
	"context"
	"encoding/binary"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-ldap/ldap/v3"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// Who is in a group and which groups somebody is in, directly and through other groups. Active
// Directory follows groups in groups by a rule of its own; in other directories the groups are
// read one after the other. Either way each entry is given once, with the shortest way to it, and
// only groups and names stay in memory while the rest is read in parts.

const (
	// dnBatch is how many entries one search asks for by name.
	dnBatch = 50
	// partRows is how many rows one part of a list has at most, and partTime about how long a part
	// may take once it has any.
	partRows = 500
	partTime = 20 * time.Second
	// inChain is Active Directory's rule that follows a link through every entry on the way.
	inChain = ":1.2.840.113556.1.4.1941:"
)

// The kinds of entry a group can have as a member.
const (
	kindPerson = "person"
	kindGroup  = "group"
	kindOther  = "other"
)

var (
	groupClasses  = []string{"group", "groupOfNames", "groupOfUniqueNames", "groupOfMembers", "posixGroup"}
	personClassIs = []string{"person", "inetOrgPerson", "posixAccount", "user", "contact"}
	memberAttrs   = []string{"member", "uniqueMember", "memberUid"}
	// aboutMember are the attributes a member is described with.
	aboutMember = append([]string{"objectClass", "cn", "displayName", "uid", "sAMAccountName", "mail"}, factAttributes([]string{factTurnedOff})...)
)

// anyClass is a filter for entries with any of the object classes.
func anyClass(classes ...string) string {
	return "(|(objectClass=" + strings.Join(classes, ")(objectClass=") + "))"
}

// normDN is a DN in the form two DNs are compared in.
func normDN(dn string) string {
	d, err := ldap.ParseDN(dn)
	if err != nil {
		return strings.ToLower(strings.TrimSpace(dn))
	}
	return strings.ToLower(d.String())
}

// isDN says a text is a DN rather than a login, an address or a name.
func isDN(text string) bool {
	d, err := ldap.ParseDN(text)
	return err == nil && len(d.RDNs) > 0
}

func kindOf(e *ldap.Entry) string {
	classes := e.GetEqualFoldAttributeValues("objectClass")
	has := func(of []string) bool {
		return slices.ContainsFunc(of, func(c string) bool { return hasFold(classes, c) })
	}
	switch {
	case has(groupClasses):
		return kindGroup
	case hasFold(classes, "computer"):
		return kindOther
	case has(personClassIs):
		return kindPerson
	}
	return kindOther
}

// nameOf is what a person calls an entry.
func nameOf(e *ldap.Entry) string {
	shown, cn := e.GetEqualFoldAttributeValue("displayName"), e.GetEqualFoldAttributeValue("cn")
	if kindOf(e) == kindGroup {
		shown, cn = cn, shown
	}
	return cmp.Or(strings.TrimSpace(shown), strings.TrimSpace(cn), firstValue(e.DN))
}

// firstValue is the value of the first RDN: "Ann Example" for "cn=Ann Example,ou=people".
func firstValue(dn string) string {
	d, err := ldap.ParseDN(dn)
	if err != nil || len(d.RDNs) == 0 || len(d.RDNs[0].Attributes) == 0 {
		return dn
	}
	return d.RDNs[0].Attributes[0].Value
}

func loginOf(e *ldap.Entry) string {
	return cmp.Or(e.GetEqualFoldAttributeValue("sAMAccountName"), e.GetEqualFoldAttributeValue("uid"))
}

// theDirectory is what the directory says about itself: where all its entries are, and which type
// it is.
type theDirectory struct {
	base      string
	ad, is389 bool
}

// isCopy says an entry is one of the copies of its accounts and groups that FreeIPA shows to old
// programs, next to the entries themselves.
func (d theDirectory) isCopy(dn string) bool {
	return d.is389 && strings.HasSuffix(normDN(dn), ",cn=compat,"+normDN(d.base))
}

func aboutDirectory(c ldapReader, conn map[string]any) (theDirectory, error) {
	root := readEntry(c, "", "defaultNamingContext", "namingContexts", "supportedCapabilities", "vendorName")
	d := theDirectory{base: cmp.Or(wholeDirectory(root), str(conn["base_dn"])), ad: isAD(conn)}
	if root != nil {
		d.ad = d.ad || slices.Contains(root.GetEqualFoldAttributeValues("supportedCapabilities"), adCapability)
		d.is389 = strings.EqualFold(root.GetEqualFoldAttributeValue("vendorName"), "389 Project")
	}
	// A directory of several trees names the first one, which need not be the connection's.
	if own := str(conn["base_dn"]); own != "" && boundary(map[string]any{"base_dn": d.base}, own, "base_dn") != nil {
		d.base = own
	}
	if d.base == "" {
		return d, invalidf("the directory doesn't say where its entries are: set where to search on the connection, such as dc=example,dc=org")
	}
	return d, nil
}

// readByDN reads the entries with these DNs, by normDN. One the directory doesn't have, or doesn't
// show, is missing.
func (d theDirectory) readByDN(c ldapReader, dns []string, attrs ...string) (map[string]*ldap.Entry, error) {
	got := make(map[string]*ldap.Entry, len(dns))
	attr := "entryDN"
	if d.ad {
		attr = "distinguishedName"
	}
	for batch := range slices.Chunk(dns, dnBatch) {
		if len(batch) > 1 {
			var f strings.Builder
			for _, dn := range batch {
				f.WriteString("(" + attr + "=" + ldap.EscapeFilter(dn) + ")")
			}
			// Not every directory finds entries this way: what is missing is read by itself below.
			res, err := c.Search(ldap.NewSearchRequest(d.base, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 0, 0, false,
				"(|"+f.String()+")", attrs, nil))
			if ldap.IsErrorWithCode(err, ldap.ErrorNetwork) {
				return nil, ldapError("search", err)
			}
			if res != nil {
				for _, e := range res.Entries {
					got[normDN(e.DN)] = e
				}
			}
		}
		for _, dn := range batch {
			key := normDN(dn)
			if got[key] != nil {
				continue
			}
			res, err := c.Search(ldap.NewSearchRequest(dn, ldap.ScopeBaseObject, ldap.NeverDerefAliases, 0, 0, false, "(objectClass=*)", attrs, nil))
			switch {
			case err == nil && len(res.Entries) > 0:
				got[key] = res.Entries[0]
			case err != nil && !ldap.IsErrorAnyOf(err, ldap.LDAPResultNoSuchObject, ldap.LDAPResultInvalidDNSyntax,
				ldap.LDAPResultInsufficientAccessRights, ldap.LDAPResultReferral):
				return nil, ldapError("search", err)
			}
		}
	}
	return got, nil
}

// everyEntry is a search for all entries a filter matches, read a page at a time.
func everyEntry(c *ldap.Conn, base, filter string, attrs ...string) *dirSearch {
	s := &dirSearch{holding: holding{c: c}, paging: ldap.NewControlPaging(partRows)}
	s.req = ldap.NewSearchRequest(base, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 0, 0, false, filter, attrs, []ldap.Control{s.paging})
	return s
}

// next gives the next entry with all its values, nil at the end.
func (s *dirSearch) next() (*ldap.Entry, error) {
	var got *ldap.Entry
	err := s.take(1, 0, func(e *ldap.Entry) error {
		got = e
		return readRest(s.c, e, joinRanges(e))
	})
	return got, err
}

// --- lists read in parts ------------------------------------------------------------------------

// listing is a list that is worked out as it is read.
type listing struct {
	holding
	key   string // the list's name in the answer
	ready []any  // rows not given yet
	// step reads on and adds to ready; it sets end once there is no more.
	step func() error
	end  bool
	cut  bool // the directory gave only a part
	// says is what the answer has besides the rows of the part.
	says map[string]any
}

func (s *listing) add(row map[string]any) { s.ready = append(s.ready, row) }

// listPart gives a part of the list with the key: the next one of a list that is being read, else
// the first one of the list begin makes.
func (l LDAP) listPart(ctx context.Context, conn, in map[string]any, key string, begin func(*listing) error) (map[string]any, error) {
	page, ok := in["page"].(string)
	if in["page"] != nil && !ok {
		return nil, invalidf("'page' must be text: empty for the first page, then the 'next' of the page before")
	}
	var s *listing
	if page != "" && !l.inputOnly {
		if s = takeHeld(&held, page, connOf(conn), func(s *listing) bool { return s.key == key }); s == nil {
			return nil, invalidf("this page is no longer there to read: start again with an empty 'page'")
		}
		s.c.SetTimeout(ldapTimeout(ctx))
	} else {
		c, err := l.open(ctx, conn)
		if err != nil {
			return nil, err
		}
		s = &listing{holding: holding{c: c, of: connOf(conn)}, key: key}
		if err := begin(s); err != nil {
			_ = c.Close()
			return nil, err
		}
	}
	keep := false
	defer func() {
		if !keep {
			_ = s.c.Close()
		}
	}()
	until := time.Now().Add(partTime)
	if deadline, ok := ctx.Deadline(); ok {
		until = earliestTime(until, time.Now().Add(time.Until(deadline)/2))
	}
	for len(s.ready) < partRows && !s.end && time.Now().Before(until) {
		if err := s.step(); err != nil {
			return nil, err
		}
	}
	n := min(partRows, len(s.ready))
	rows := append([]any{}, s.ready[:n]...)
	s.ready = slices.Clone(s.ready[n:])
	left := len(s.ready) > 0 || !s.end
	out := map[string]any{key: rows, "count": n, "more": left || s.cut}
	maps.Copy(out, s.says)
	if left {
		keep, out["next"] = true, held.hold(s)
	}
	return out, nil
}

// --- the members of a group ---------------------------------------------------------------------

// inGroup is a group met on the way to a member.
type inGroup struct {
	dn, name string
	in       []string // the groups it is in, by normDN
	way      []string // the names of the groups between the one asked about and this one
	reached  bool
	entry    *ldap.Entry
}

// onward is the way through g to what is in it.
func (g *inGroup) onward() []string { return append(slices.Clone(g.way), g.name) }

func wayOf(names []string) []any {
	out := make([]any, len(names))
	for i, n := range names {
		out[i] = n
	}
	return out
}

func boolOr(v any, def bool) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return def
}

// memberRow describes a member. e is nil for one the directory has no entry of.
func memberRow(dn string, e *ldap.Entry, way []string, direct bool) map[string]any {
	row := map[string]any{"dn": dn, "name": firstValue(dn), "login": "", "email": "", "kind": kindOther,
		"direct": direct, "way": wayOf(way), "turned_off": nil}
	if e != nil {
		kind := kindOf(e)
		row["dn"], row["name"], row["login"], row["kind"] = e.DN, nameOf(e), loginOf(e), kind
		row["email"] = e.GetEqualFoldAttributeValue("mail")
		if kind == kindPerson {
			row["turned_off"] = factsOf(e, time.Now())[factTurnedOff]
		}
	}
	return row
}

func (l LDAP) listMembers(ctx context.Context, conn, in map[string]any) (map[string]any, error) {
	group, err := entryInput(in, "group_dn")
	if err != nil {
		return nil, err
	}
	nested, onlyPeople := boolOr(in["nested"], true), boolOr(in["only_people"], false)
	return l.listPart(ctx, conn, in, "members", func(s *listing) error {
		d, err := aboutDirectory(s.c, conn)
		if err != nil {
			return err
		}
		dn, err := d.findOne(s.c, conn, group, "group_dn", kindGroup)
		if err != nil {
			return err
		}
		root := completeEntry(s.c, dn, append([]string{"objectClass", "cn", "displayName", "objectSid"}, memberAttrs...)...)
		if root == nil {
			return Errorf(agentv2.ErrorCode_ERROR_CODE_NOT_FOUND, "the group %q is not in the directory, or not all of it can be read", group)
		}
		if kindOf(root) != kindGroup {
			return invalidf("%q is not a group", group)
		}
		if d.ad {
			return d.membersByRule(s, root, nested, onlyPeople)
		}
		d.membersByReading(s, root, nested, onlyPeople)
		return nil
	})
}

// domainRID is the number of a group in its domain, which accounts name their main group by; ""
// for a group no account can have as its main one.
func domainRID(e *ldap.Entry) string {
	sid := e.GetEqualFoldRawAttributeValue("objectSid")
	if len(sid) != 28 || binary.LittleEndian.Uint32(sid[8:]) != 21 {
		return ""
	}
	return strconv.FormatUint(uint64(binary.LittleEndian.Uint32(sid[24:])), 10)
}

// membersByRule lists the members in Active Directory: first the groups inside the group, then
// everybody in any of them. An account's main group is on the account and not among the group's
// members.
func (d theDirectory) membersByRule(s *listing, root *ldap.Entry, nested, onlyPeople bool) error {
	top := &inGroup{dn: root.DN, reached: true, entry: root}
	groups, byRID := map[string]*inGroup{normDN(root.DN): top}, map[string]*inGroup{}
	is, member := ldap.EscapeFilter(root.DN), "(memberOf="
	if nested {
		member = "(memberOf" + inChain + "="
		all := everyEntry(s.c, d.base, "(&(objectClass=group)"+member+is+"))", append([]string{"memberOf", "objectSid"}, aboutMember...)...)
		for {
			e, err := all.next()
			if err != nil {
				return err
			}
			if e == nil {
				break
			}
			key := normDN(e.DN)
			if groups[key] != nil {
				continue // the group asked about, in a loop
			}
			g := &inGroup{dn: e.DN, name: nameOf(e), entry: e}
			for _, of := range e.GetEqualFoldAttributeValues("memberOf") {
				g.in = append(g.in, normDN(of))
			}
			groups[key] = g
		}
		s.cut = all.cut
		inside := map[string][]string{}
		for _, key := range slices.Sorted(maps.Keys(groups)) {
			for _, of := range groups[key].in {
				inside[of] = append(inside[of], key)
			}
		}
		for queue := []string{normDN(root.DN)}; len(queue) > 0; queue = queue[1:] {
			from := groups[queue[0]]
			for _, key := range inside[queue[0]] {
				if g := groups[key]; !g.reached {
					g.reached = true
					if from != top {
						g.way = from.onward()
					}
					queue = append(queue, key)
					if !onlyPeople {
						s.add(memberRow(g.dn, g.entry, g.way, from == top))
					}
				}
			}
		}
		for _, key := range slices.Sorted(maps.Keys(groups)) {
			if g := groups[key]; !g.reached && !onlyPeople {
				s.add(memberRow(g.dn, g.entry, nil, false))
			}
		}
	}
	var who strings.Builder
	who.WriteString(member + is + ")")
	for _, key := range slices.Sorted(maps.Keys(groups)) {
		g := groups[key]
		if rid := domainRID(g.entry); rid != "" {
			byRID[rid] = g
			who.WriteString("(primaryGroupID=" + rid + ")")
		}
		g.entry = nil
	}
	filter := "(|" + who.String() + ")"
	switch {
	case onlyPeople:
		filter = "(&(objectCategory=person)" + filter + ")"
	case nested:
		filter = "(&(!(objectClass=group))" + filter + ")"
	}
	people := everyEntry(s.c, d.base, filter, append([]string{"memberOf", "primaryGroupID"}, aboutMember...)...)
	s.step = func() error {
		e, err := people.next()
		if err != nil {
			return err
		}
		if e == nil {
			s.end, s.cut = true, s.cut || people.cut
			return nil
		}
		if normDN(e.DN) == normDN(root.DN) {
			return nil
		}
		var via *inGroup
		try := func(g *inGroup) {
			if g != nil && g.reached && (via == nil || via != top && (g == top || len(g.way) < len(via.way))) {
				via = g
			}
		}
		for _, of := range e.GetEqualFoldAttributeValues("memberOf") {
			try(groups[normDN(of)])
		}
		try(byRID[e.GetEqualFoldAttributeValue("primaryGroupID")])
		var way []string
		if via != nil && via != top {
			way = via.onward()
		}
		s.add(memberRow(e.DN, e, way, via == top || !nested))
		return nil
	}
	return nil
}

// membersByReading lists the members in the order the groups are met, those of the group itself
// first.
func (d theDirectory) membersByReading(s *listing, root *ldap.Entry, nested, onlyPeople bool) {
	type ref struct{ dn, login string }
	members := func(e *ldap.Entry) []ref {
		var out []ref
		for _, a := range memberAttrs {
			for _, v := range e.GetEqualFoldAttributeValues(a) {
				if a == "memberUid" {
					out = append(out, ref{login: v})
				} else {
					out = append(out, ref{dn: v})
				}
			}
		}
		return out
	}
	seen := map[string]bool{normDN(root.DN): true}
	var queue []*inGroup
	now, refs := &inGroup{dn: root.DN}, members(root)
	direct := true
	s.step = func() error {
		if len(refs) == 0 {
			if len(queue) == 0 {
				s.end = true
				return nil
			}
			now, queue, direct = queue[0], queue[1:], false
			e := completeEntry(s.c, now.dn, memberAttrs...)
			if e == nil {
				return Errorf(agentv2.ErrorCode_ERROR_CODE_PERMANENT, "the group %q could not be read in full", now.name)
			}
			refs = members(e)
			return nil
		}
		n := min(dnBatch, len(refs))
		batch := refs[:n]
		refs = refs[n:]
		var dns, logins []string
		for _, r := range batch {
			key := normDN(r.dn)
			if r.dn == "" {
				key = "login " + r.login
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			if r.dn != "" {
				dns = append(dns, r.dn)
			} else {
				logins = append(logins, r.login)
			}
		}
		var way []string
		if !direct {
			way = now.onward()
		}
		give := func(dn string, e *ldap.Entry) {
			if e != nil && kindOf(e) == kindGroup && nested {
				queue = append(queue, &inGroup{dn: e.DN, name: nameOf(e), way: way})
			}
			row := memberRow(dn, e, way, direct)
			if !onlyPeople || row["kind"] == kindPerson {
				s.add(row)
			}
		}
		entries, err := d.readByDN(s.c, dns, aboutMember...)
		if err != nil {
			return err
		}
		for _, dn := range dns {
			give(dn, entries[normDN(dn)])
		}
		if len(logins) == 0 {
			return nil
		}
		byLogin, err := d.readByLogin(s.c, logins, aboutMember...)
		if err != nil {
			return err
		}
		for _, login := range logins {
			e := byLogin[login]
			if e == nil {
				row := memberRow("", nil, way, direct)
				row["name"], row["login"] = login, login
				if !onlyPeople {
					s.add(row)
				}
				continue
			}
			if key := normDN(e.DN); !seen[key] {
				seen[key] = true
				give(e.DN, e)
			}
		}
		return nil
	}
}

// readByLogin reads the accounts with these logins, by login.
func (d theDirectory) readByLogin(c *ldap.Conn, logins []string, attrs ...string) (map[string]*ldap.Entry, error) {
	got := map[string]*ldap.Entry{}
	for batch := range slices.Chunk(logins, dnBatch) {
		var f strings.Builder
		for _, l := range batch {
			f.WriteString("(uid=" + ldap.EscapeFilter(l) + ")")
		}
		all := everyEntry(c, d.base, "(&"+anyClass(personClassIs...)+"(|"+f.String()+"))", attrs...)
		for {
			e, err := all.next()
			if err != nil {
				return nil, err
			}
			if e == nil {
				break
			}
			for _, uid := range e.GetEqualFoldAttributeValues("uid") {
				if got[uid] == nil && !d.isCopy(e.DN) {
					got[uid] = e
				}
			}
		}
	}
	return got, nil
}

// --- the groups somebody is in ------------------------------------------------------------------

func groupRow(e *ldap.Entry, way []string, direct bool) map[string]any {
	return map[string]any{"dn": e.DN, "name": nameOf(e), "description": e.GetEqualFoldAttributeValue("description"),
		"direct": direct, "way": wayOf(way)}
}

func (l LDAP) listGroupsOf(ctx context.Context, conn, in map[string]any) (map[string]any, error) {
	who, err := entryInput(in, "dn")
	if err != nil {
		return nil, err
	}
	nested := boolOr(in["nested"], true)
	return l.listPart(ctx, conn, in, "groups", func(s *listing) error {
		d, err := aboutDirectory(s.c, conn)
		if err != nil {
			return err
		}
		dn, err := d.findOne(s.c, conn, who, "dn", "")
		if err != nil {
			return err
		}
		e := completeEntry(s.c, dn, "objectClass", "uid", "memberOf", "primaryGroupID", "objectSid")
		if e == nil {
			return Errorf(agentv2.ErrorCode_ERROR_CODE_NOT_FOUND, "%q is not in the directory, or not all of it can be read", who)
		}
		if d.ad {
			return d.groupsByRule(s, e, nested)
		}
		d.groupsByReading(s, e, nested)
		return nil
	})
}

// mainGroup is a filter for the group an account in Active Directory has as its main one, "" when
// it has none.
func mainGroup(e *ldap.Entry) string {
	sid := e.GetEqualFoldRawAttributeValue("objectSid")
	rid, err := strconv.ParseUint(e.GetEqualFoldAttributeValue("primaryGroupID"), 10, 32)
	if err != nil || len(sid) != 28 {
		return ""
	}
	sid = binary.LittleEndian.AppendUint32(slices.Clone(sid[:24]), uint32(rid))
	var f strings.Builder
	for _, b := range sid {
		fmt.Fprintf(&f, "\\%02x", b)
	}
	return "(objectSid=" + f.String() + ")"
}

// groupsByRule lists the groups in Active Directory. They are few enough to keep, so that each
// comes with the shortest way to it.
func (d theDirectory) groupsByRule(s *listing, who *ldap.Entry, nested bool) error {
	rule, main, mainKey := "(member=", mainGroup(who), ""
	if nested {
		rule = "(member" + inChain + "="
	}
	of := rule + ldap.EscapeFilter(who.DN) + ")"
	if main != "" {
		dns, err := findDNs(s.c, d.base, main, 1)
		if err != nil {
			return ldapError("search", err)
		}
		of += main
		if len(dns) > 0 {
			mainKey = normDN(dns[0])
			if nested {
				of += rule + ldap.EscapeFilter(dns[0]) + ")"
			}
		}
	}
	groups := map[string]*inGroup{}
	all := everyEntry(s.c, d.base, "(&(objectClass=group)(|"+of+"))", "objectClass", "cn", "displayName", "description", "memberOf")
	for {
		e, err := all.next()
		if err != nil {
			return err
		}
		if e == nil {
			break
		}
		if key := normDN(e.DN); key != normDN(who.DN) {
			groups[key] = &inGroup{dn: e.DN, name: nameOf(e), entry: e}
		}
	}
	var queue []*inGroup
	reach := func(key string, way []string, direct bool) {
		if g := groups[key]; g != nil && !g.reached {
			g.reached, g.way = true, way
			queue = append(queue, g)
			s.add(groupRow(g.entry, way, direct))
		}
	}
	reach(mainKey, nil, true)
	for _, dn := range who.GetEqualFoldAttributeValues("memberOf") {
		reach(normDN(dn), nil, true)
	}
	for ; len(queue) > 0; queue = queue[1:] {
		for _, dn := range queue[0].entry.GetEqualFoldAttributeValues("memberOf") {
			reach(normDN(dn), queue[0].onward(), false)
		}
	}
	// The way is on entries an account may not be allowed to read.
	for _, key := range slices.Sorted(maps.Keys(groups)) {
		if g := groups[key]; !g.reached {
			s.add(groupRow(g.entry, nil, !nested))
		}
	}
	s.end, s.cut = true, all.cut
	return nil
}

// groupsByReading lists the groups that name the entry, then the groups that name those.
func (d theDirectory) groupsByReading(s *listing, who *ldap.Entry, nested bool) {
	seen := map[string]bool{normDN(who.DN): true}
	queue, direct := []*inGroup{{dn: who.DN}}, true
	logins := who.GetEqualFoldAttributeValues("uid")
	s.step = func() error {
		if len(queue) == 0 {
			s.end = true
			return nil
		}
		now := queue[0]
		queue = queue[1:]
		v := ldap.EscapeFilter(now.dn)
		of := "(member=" + v + ")(uniqueMember=" + v + ")"
		var way []string
		if direct {
			for _, login := range logins {
				of += "(memberUid=" + ldap.EscapeFilter(login) + ")"
			}
		} else {
			way = now.onward()
		}
		all := everyEntry(s.c, d.base, "(&"+anyClass(groupClasses...)+"(|"+of+"))", "objectClass", "cn", "displayName", "description")
		for {
			e, err := all.next()
			if err != nil {
				return err
			}
			if e == nil {
				break
			}
			key := normDN(e.DN)
			if seen[key] || d.isCopy(e.DN) {
				continue
			}
			seen[key] = true
			s.add(groupRow(e, way, direct))
			if nested {
				queue = append(queue, &inGroup{dn: e.DN, name: nameOf(e), way: way})
			}
		}
		s.cut, direct = s.cut || all.cut, false
		return nil
	}
}
