// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/go-ldap/ldap/v3"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// Changing who is in a group, many at a time. People and groups are named by DN, login, email
// address or name; every name must stand for exactly one entry before anything changes. Entries
// that come and go are changed together, so that a group is never empty in between.

const (
	// membersAtOnce is how many members one request to the directory changes. More take several,
	// which are taken back when one of them fails.
	membersAtOnce = 1000
	// maxMemberChanges is how many members one call may change.
	maxMemberChanges = 10_000
	// namesRead is for how many of the entries that go their names are read. The rest are called
	// what their DN calls them.
	namesRead = 100
	// namesSaid is how many names an error lists.
	namesSaid = 50
)

// entryInput is an input that names an entry.
func entryInput(in map[string]any, key string) (string, error) {
	if s, ok := in[key].(string); ok && strings.TrimSpace(s) != "" {
		return strings.TrimSpace(s), nil
	}
	return "", invalidf("%q is required: a DN, a login, an email address or a name", key)
}

// theEntry is an entry that a text names.
type theEntry struct {
	dn, name, uid, mainGroup string
}

func entryIs(e *ldap.Entry) theEntry {
	return theEntry{dn: e.DN, name: nameOf(e), uid: e.GetEqualFoldAttributeValue("uid"), mainGroup: e.GetEqualFoldAttributeValue("primaryGroupID")}
}

// findOne is the DN of the entry a text names, of one kind when kind is not empty.
func (d theDirectory) findOne(c *ldap.Conn, conn map[string]any, text, key, kind string) (string, error) {
	if isDN(text) {
		return text, nil
	}
	got, unknown, unclear, err := d.find(c, conn, []string{text}, kind)
	switch {
	case err != nil:
		return "", err
	case len(unknown) > 0:
		e := Errorf(agentv2.ErrorCode_ERROR_CODE_NOT_FOUND, "%q: nothing in the directory has the login, email address or name %q", key, text)
		e.NoSideEffects = true
		return "", e
	case len(unclear) > 0:
		return "", invalidf("%q: more than one entry in the directory is called %q; give its login or its DN", key, text)
	}
	return got[0].dn, nil
}

// find is the entries that texts name, in their order: each a DN, or a login, an email address or
// a name. A login comes before an address, and an address before a name. unknown are the texts that
// name nothing, and unclear those that name more than one entry.
func (d theDirectory) find(c *ldap.Conn, conn map[string]any, texts []string, kind string) (got []theEntry, unknown, unclear []string, err error) {
	attrs := []string{"objectClass", "cn", "displayName", "uid", "sAMAccountName", "userPrincipalName", "mail", "primaryGroupID"}
	fold := func(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
	var dns, names []string
	for _, t := range texts {
		if isDN(t) {
			dns = append(dns, t)
		} else {
			names = append(names, t)
		}
	}
	byDN, err := d.readByDN(c, dns, attrs...)
	if err != nil {
		return nil, nil, nil, err
	}
	base := d.base
	if own := str(conn["base_dn"]); own != "" {
		base = own
	}
	// What counts as the name of an entry, the surest first.
	by := [][]string{{"uid"}, {"mail"}, {"cn", "displayName"}}
	of := anyClass(append(slices.Clone(personClassIs), groupClasses...)...)
	if d.ad {
		by[0], by[1] = []string{"sAMAccountName"}, []string{"userPrincipalName", "mail"}
	}
	if kind == kindGroup {
		of = anyClass(groupClasses...)
	}
	// The entries a name can stand for, by how sure it is.
	type matches [3]map[string]*ldap.Entry
	found := map[string]*matches{}
	look := func(batch []string) (cut bool, err error) {
		var f strings.Builder
		for _, n := range batch {
			for _, rank := range by {
				for _, a := range rank {
					f.WriteString("(" + a + "=" + ldap.EscapeFilter(n) + ")")
				}
			}
		}
		all := everyEntry(c, base, "(&"+of+"(|"+f.String()+"))", attrs...)
		for {
			e, err := all.next()
			if err != nil || e == nil {
				return all.cut, err
			}
			if d.isCopy(e.DN) {
				continue
			}
			for i, rank := range by {
				for _, a := range rank {
					for _, v := range e.GetEqualFoldAttributeValues(a) {
						if m := found[fold(v)]; m != nil {
							if m[i] == nil {
								m[i] = map[string]*ldap.Entry{}
							}
							m[i][normDN(e.DN)] = e
						}
					}
				}
			}
		}
	}
	for _, n := range names {
		found[fold(n)] = &matches{}
	}
	for batch := range slices.Chunk(names, dnBatch) {
		cut, err := look(batch)
		if err != nil {
			return nil, nil, nil, err
		}
		if !cut {
			continue
		}
		// The directory gives fewer entries at once than this many names have.
		for _, n := range batch {
			if cut, err = look([]string{n}); err != nil {
				return nil, nil, nil, err
			}
			if cut {
				unclear = append(unclear, n)
			}
		}
	}
	for _, t := range texts {
		if isDN(t) {
			if e := byDN[normDN(t)]; e != nil {
				got = append(got, entryIs(e))
			} else {
				unknown = append(unknown, t)
			}
			continue
		}
		if slices.Contains(unclear, t) {
			continue
		}
		m, is := found[fold(t)], false
		for _, rank := range m {
			if len(rank) == 1 {
				for _, e := range rank {
					got = append(got, entryIs(e))
				}
			}
			if len(rank) > 1 {
				unclear = append(unclear, t)
			}
			if is = len(rank) > 0; is {
				break
			}
		}
		if !is {
			unknown = append(unknown, t)
		}
	}
	return got, unknown, unclear, nil
}

// --- comparing ----------------------------------------------------------------------------------

// aMember is a member that comes or goes: value is how the group lists it.
type aMember struct{ value, dn, name string }

// memberChange is what a call would change about a group.
type memberChange struct {
	dn, name, attr   string
	joins, leaves    []aMember
	stays            int
	unknown, unclear []string
	// needsOne says the directory refuses the group with nobody in it.
	needsOne bool
}

// memberNames is an input that lists people and groups. Empty entries and those given
// twice are left out.
func memberNames(conn, in map[string]any, key string) ([]string, error) {
	list, ok := strings_(in[key])
	if !ok {
		return nil, invalidf("%q must be a list of people and groups", key)
	}
	var out []string
	seen := map[string]bool{}
	for _, t := range list {
		if t = strings.TrimSpace(t); t == "" || seen[t] {
			continue
		}
		seen[t] = true
		if isDN(t) {
			if err := boundary(conn, t, key); err != nil {
				return nil, err
			}
		}
		out = append(out, t)
	}
	return out, nil
}

// membersInput is the checked input of a call that changes or compares members. exact says it
// gives everybody who is in the group.
type membersInput struct {
	group                string
	exact                bool
	members, add, remove []string
}

func readMembersInput(conn, in map[string]any) (m membersInput, err error) {
	if m.group, err = entryInput(in, "group_dn"); err != nil {
		return m, err
	}
	if isDN(m.group) {
		if err = boundary(conn, m.group, "group_dn"); err != nil {
			return m, err
		}
	}
	m.exact = in["members"] != nil
	if m.members, err = memberNames(conn, in, "members"); err != nil {
		return m, err
	}
	if m.add, err = memberNames(conn, in, "add"); err != nil {
		return m, err
	}
	if m.remove, err = memberNames(conn, in, "remove"); err != nil {
		return m, err
	}
	if m.exact && len(m.add)+len(m.remove) > 0 {
		return m, invalidf("give 'members' for everybody who is in the group, or 'add' and 'remove', not both")
	}
	if !m.exact && len(m.add)+len(m.remove) == 0 {
		return m, invalidf("say who comes in 'add' or who goes in 'remove'")
	}
	return m, nil
}

// theGroup is a group with everybody it lists.
type theGroup struct {
	entry *ldap.Entry
	attr  string
	// now are the members as the group lists them, by key.
	now      map[string]string
	needsOne bool
}

// key is a member's place in now: a DN in one form, or the login as it is.
func (g *theGroup) key(value string) string {
	if g.attr == "memberUid" {
		return value
	}
	return normDN(value)
}

func (d theDirectory) readGroup(c *ldap.Conn, conn map[string]any, group string) (*theGroup, error) {
	dn, err := d.findOne(c, conn, group, "group_dn", kindGroup)
	if err != nil {
		return nil, err
	}
	if err := boundary(conn, dn, "group_dn"); err != nil {
		return nil, err
	}
	e := completeEntry(c, dn, append([]string{"objectClass", "cn", "displayName", "objectSid"}, memberAttrs...)...)
	if e == nil {
		err := Errorf(agentv2.ErrorCode_ERROR_CODE_NOT_FOUND, "the group %q is not in the directory, or not all of it can be read", group)
		err.NoSideEffects = true
		return nil, err
	}
	if kindOf(e) != kindGroup {
		return nil, invalidf("%q is not a group", group)
	}
	classes := e.GetEqualFoldAttributeValues("objectClass")
	g := &theGroup{entry: e, attr: "member", now: map[string]string{}}
	if !d.ad {
		g.attr = memberAttr(classes)
		// 389 Directory Server and FreeIPA, which is built on it, allow a group with nobody in it.
		g.needsOne = !d.is389 && (g.attr == "member" && hasFold(classes, "groupOfNames") || g.attr == "uniqueMember")
	}
	for _, v := range e.GetEqualFoldAttributeValues(g.attr) {
		g.now[g.key(v)] = v
	}
	return g, nil
}

func mainGroupErr(n string) *Error {
	return invalidf("%s has this group as the main group in Active Directory, so it can't be taken out: "+
		"give the account another main group first", n)
}

// compare works out who comes and who goes.
func (d theDirectory) compare(c *ldap.Conn, conn map[string]any, m membersInput) (*memberChange, error) {
	g, err := d.readGroup(c, conn, m.group)
	if err != nil {
		return nil, err
	}
	out := &memberChange{dn: g.entry.DN, name: nameOf(g.entry), attr: g.attr, needsOne: g.needsOne}
	rid := ""
	if d.ad {
		rid = domainRID(g.entry)
	}
	// want is the members texts name, by key. Who the group lists already needs no search.
	want := func(texts []string, going bool) (map[string]aMember, []string, error) {
		got, order := map[string]aMember{}, []string{}
		put := func(m aMember) {
			key := g.key(m.value)
			if _, twice := got[key]; !twice {
				order = append(order, key)
			}
			got[key] = m
		}
		var ask []string
		for _, t := range texts {
			if g.attr == "memberUid" {
				if _, in := g.now[t]; in {
					put(aMember{value: t, name: t})
					continue
				}
			} else if isDN(t) {
				if v, in := g.now[normDN(t)]; in {
					put(aMember{value: v, dn: v, name: firstValue(v)})
					continue
				}
			}
			ask = append(ask, t)
		}
		found, unknown, unclear, err := d.find(c, conn, ask, "")
		if err != nil {
			return nil, nil, err
		}
		out.unknown, out.unclear = append(out.unknown, unknown...), append(out.unclear, unclear...)
		for _, e := range found {
			if err := boundary(conn, e.dn, "a member"); err != nil {
				return nil, nil, err
			}
			m := aMember{value: e.dn, dn: e.dn, name: e.name}
			if g.attr == "memberUid" {
				if e.uid == "" {
					return nil, nil, invalidf("the group lists its members by login, and %s has none", e.name)
				}
				m.value = e.uid
			}
			if rid != "" && e.mainGroup == rid {
				if going {
					return nil, nil, mainGroupErr(e.name)
				}
				if m.value = g.now[normDN(e.dn)]; m.value == "" {
					// In the group by the account, and not listed by the group.
					m.value = e.dn
					g.now[normDN(e.dn)] = e.dn
				}
			}
			put(m)
		}
		return got, order, nil
	}
	if !m.exact {
		coming, order, err := want(m.add, false)
		if err != nil {
			return nil, err
		}
		going, goingOrder, err := want(m.remove, true)
		if err != nil {
			return nil, err
		}
		for _, key := range order {
			if _, both := going[key]; both {
				return nil, invalidf("%s is in both 'add' and 'remove'", coming[key].name)
			}
			if _, in := g.now[key]; !in {
				out.joins = append(out.joins, coming[key])
			}
		}
		for _, key := range goingOrder {
			if v, in := g.now[key]; in {
				m := going[key]
				m.value = v
				out.leaves = append(out.leaves, m)
			}
		}
	} else {
		members, order, err := want(m.members, false)
		if err != nil {
			return nil, err
		}
		if rid != "" && len(out.unknown)+len(out.unclear) == 0 {
			fixed := everyEntry(c, d.base, "(primaryGroupID="+rid+")", "objectClass", "cn", "displayName")
			for {
				e, err := fixed.next()
				if err != nil {
					return nil, err
				}
				if e == nil {
					break
				}
				if _, stays := members[normDN(e.DN)]; !stays {
					return nil, mainGroupErr(nameOf(e))
				}
			}
		}
		for _, key := range order {
			if _, in := g.now[key]; !in {
				out.joins = append(out.joins, members[key])
			}
		}
		for key, v := range g.now {
			if _, stays := members[key]; stays {
				continue
			}
			m := aMember{value: v, dn: v, name: firstValue(v)}
			if g.attr == "memberUid" {
				m.dn, m.name = "", v
			} else if err := boundary(conn, v, "a member who would go"); err != nil {
				return nil, err
			}
			out.leaves = append(out.leaves, m)
		}
		slices.SortFunc(out.leaves, func(a, b aMember) int { return strings.Compare(a.value, b.value) })
	}
	out.stays = len(g.now) - len(out.leaves)
	if g.attr == "memberUid" {
		return out, nil
	}
	var dns []string
	for _, m := range out.leaves[:min(namesRead, len(out.leaves))] {
		dns = append(dns, m.value)
	}
	named, err := d.readByDN(c, dns, "objectClass", "cn", "displayName")
	if err != nil {
		return nil, err
	}
	for i, m := range out.leaves[:len(dns)] {
		if e := named[normDN(m.value)]; e != nil {
			out.leaves[i].name = nameOf(e)
		}
	}
	return out, nil
}

func (l LDAP) compareMembers(ctx context.Context, conn, in map[string]any) (map[string]any, error) {
	m, err := readMembersInput(conn, in)
	if err != nil {
		return nil, err
	}
	c, err := l.open(ctx, conn)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	d, err := aboutDirectory(c, conn)
	if err != nil {
		return nil, err
	}
	diff, err := d.compare(c, conn, m)
	if err != nil {
		return nil, err
	}
	rows := func(of []aMember) []any {
		out := make([]any, len(of))
		for i, m := range of {
			out[i] = map[string]any{"dn": m.dn, "name": m.name}
		}
		return out
	}
	return map[string]any{"group_dn": diff.dn, "name": diff.name, "joins": rows(diff.joins), "leaves": rows(diff.leaves), "stays": diff.stays,
		"unknown": anyList(diff.unknown), "unclear": anyList(diff.unclear)}, nil
}

func anyList(of []string) []any {
	out := make([]any, len(of))
	for i, s := range of {
		out[i] = s
	}
	return out
}

func valuesOf(of []aMember) []string {
	out := make([]string, len(of))
	for i, m := range of {
		out[i] = m.value
	}
	return out
}

// --- changing -----------------------------------------------------------------------------------

// said lists names in an error.
func said(names []string) string {
	if n := len(names) - namesSaid; n > 0 {
		return strings.Join(names[:namesSaid], ", ") + fmt.Sprintf(" and %d more", n)
	}
	return strings.Join(names, ", ")
}

// refuse says why a change can't be made as asked, before anything changes.
func (m *memberChange) refuse(allowEmpty bool) error {
	var why []string
	if len(m.unknown) > 0 {
		why = append(why, "not in the directory: "+said(m.unknown))
	}
	if len(m.unclear) > 0 {
		why = append(why, "the name of more than one entry, so give the login or the DN: "+said(m.unclear))
	}
	if len(why) > 0 {
		return invalidf("nothing was changed. %s", strings.Join(why, "; "))
	}
	if n := len(m.joins) + len(m.leaves); n > maxMemberChanges {
		return invalidf("this changes %d members, and one call may change %d: do it in parts with 'add' and 'remove'", n, maxMemberChanges)
	}
	if len(m.leaves) > 0 && m.stays+len(m.joins) == 0 {
		if m.needsOne {
			return invalidf("this directory doesn't allow a group with nobody in it: keep at least one member, or delete the group")
		}
		if !allowEmpty {
			return invalidf("this would leave nobody in the group: set 'allow_empty' if that is meant")
		}
	}
	return nil
}

func (l LDAP) changeMembers(ctx context.Context, conn, in map[string]any, exact bool) (map[string]any, error) {
	if exact {
		if in["members"] == nil {
			return nil, invalidf("'members' is required: everybody who is to be in the group")
		}
		in = map[string]any{"group_dn": in["group_dn"], "members": in["members"], "allow_empty": in["allow_empty"]}
	} else {
		// Who goes is named one by one, so an empty group is meant.
		in = map[string]any{"group_dn": in["group_dn"], "add": in["add"], "remove": in["remove"], "allow_empty": true}
	}
	m, err := readMembersInput(conn, in)
	if err != nil {
		return nil, err
	}
	if exact && len(m.members) == 0 && !boolOr(in["allow_empty"], false) {
		return nil, invalidf("this would leave nobody in the group: set 'allow_empty' if that is meant")
	}
	c, err := l.open(ctx, conn)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	d, err := aboutDirectory(c, conn)
	if err != nil {
		return nil, err
	}
	for again := true; ; again = false {
		diff, err := d.compare(c, conn, m)
		if err != nil {
			return nil, err
		}
		if err := diff.refuse(boolOr(in["allow_empty"], false)); err != nil {
			return nil, err
		}
		joined, left := valuesOf(diff.joins), valuesOf(diff.leaves)
		changedMeanwhile, err := writeMembers(c, diff.dn, diff.attr, joined, left)
		if changedMeanwhile && again {
			continue
		}
		if err != nil {
			return nil, err
		}
		return map[string]any{"group_dn": diff.dn, "joined": anyList(joined), "left": anyList(left), "stays": diff.stays,
			"changed": len(joined)+len(left) > 0}, nil
	}
}

// memberStep is one request to the directory.
type memberStep struct{ add, remove []string }

func (s memberStep) request(group, attr string) *ldap.ModifyRequest {
	req := ldap.NewModifyRequest(group, nil)
	if len(s.add) > 0 {
		req.Add(attr, s.add)
	}
	if len(s.remove) > 0 {
		req.Delete(attr, s.remove)
	}
	return req
}

// memberSteps are the requests for a change: a single one when it fits, else first those who come.
func memberSteps(add, remove []string) []memberStep {
	if len(add)+len(remove) == 0 {
		return nil
	}
	if len(add)+len(remove) <= membersAtOnce {
		return []memberStep{{add, remove}}
	}
	var out []memberStep
	for some := range slices.Chunk(add, membersAtOnce) {
		out = append(out, memberStep{add: some})
	}
	for some := range slices.Chunk(remove, membersAtOnce) {
		out = append(out, memberStep{remove: some})
	}
	return out
}

// ldapModifier is the part of a directory connection that changes entries.
type ldapModifier interface {
	Modify(*ldap.ModifyRequest) error
}

// writeMembers makes a change to a group. When a request fails, those before it are taken back.
// meanwhile says that it failed because the group is no longer as it was read, and nothing of the
// change is left.
func writeMembers(c ldapModifier, group, attr string, add, remove []string) (meanwhile bool, err error) {
	var done []memberStep
	for _, step := range memberSteps(add, remove) {
		failed := c.Modify(step.request(group, attr))
		if failed == nil {
			done = append(done, step)
			continue
		}
		e := ldapError("group membership change", failed)
		for len(done) > 0 {
			last := done[len(done)-1]
			if back := c.Modify(memberStep{last.remove, last.add}.request(group, attr)); back != nil {
				var came, went []string
				for _, s := range done {
					came, went = append(came, s.add...), append(went, s.remove...)
				}
				e.NoSideEffects = false
				e.Message += ". Part of the change was made and could not be taken back"
				if len(came) > 0 {
					e.Message += fmt.Sprintf(". %d joined: %s", len(came), said(came))
				}
				if len(went) > 0 {
					e.Message += fmt.Sprintf(". %d left: %s", len(went), said(went))
				}
				return false, e
			}
			done = done[:len(done)-1]
		}
		// A lost connection leaves it open whether the directory made the change.
		e.NoSideEffects = !ldap.IsErrorAnyOf(failed, ldap.ErrorNetwork, ldap.LDAPResultTimeout)
		return ldap.IsErrorAnyOf(failed, ldap.LDAPResultAttributeOrValueExists, ldap.LDAPResultEntryAlreadyExists,
			ldap.LDAPResultNoSuchAttribute, ldap.LDAPResultUnwillingToPerform), e
	}
	return false, nil
}

// restoreMembers undoes a change of members: who joined goes and who left comes back. Whoever
// joined or left since then stays as they are.
func (l LDAP) restoreMembers(ctx context.Context, conn, in map[string]any) (map[string]any, error) {
	group, err := writeDN(conn, in, "group_dn")
	if err != nil {
		return nil, err
	}
	joined, err := memberNames(conn, in, "joined")
	if err != nil {
		return nil, err
	}
	left, err := memberNames(conn, in, "left")
	if err != nil {
		return nil, err
	}
	c, err := l.open(ctx, conn)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	d, err := aboutDirectory(c, conn)
	if err != nil {
		return nil, err
	}
	for again := true; ; again = false {
		g, err := d.readGroup(c, conn, group)
		if err != nil {
			return nil, err
		}
		var add, remove, gone []string
		for _, v := range joined {
			if now, in := g.now[g.key(v)]; in {
				remove = append(remove, now)
			}
		}
		for _, v := range left {
			if _, in := g.now[g.key(v)]; !in {
				add = append(add, v)
			}
		}
		if g.attr != "memberUid" {
			there, err := d.readByDN(c, add, "1.1")
			if err != nil {
				return nil, err
			}
			add = slices.DeleteFunc(add, func(v string) bool {
				if there[normDN(v)] != nil {
					return false
				}
				gone = append(gone, v)
				return true
			})
		}
		if g.needsOne && len(remove) > 0 && len(g.now)+len(add) == len(remove) {
			return nil, invalidf("this directory doesn't allow a group with nobody in it, and nobody who left can come back")
		}
		changedMeanwhile, err := writeMembers(c, group, g.attr, add, remove)
		if changedMeanwhile && again {
			continue
		}
		if err != nil {
			return nil, err
		}
		return map[string]any{"group_dn": group, "joined": anyList(add), "left": anyList(remove), "missing": anyList(gone),
			"changed": len(add)+len(remove) > 0}, nil
	}
}
