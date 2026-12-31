// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/go-ldap/ldap/v3"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// Making, describing and deleting groups. A new group is of the kind the directory's other groups
// are, and goes where most of them are. A deleted group or folder is given back with all its
// details, so that put_back can make it again.

// groupSample is how many groups are looked at to see what groups are like here.
const groupSample = 500

// adScopes are the numbers of Active Directory's group scopes in groupType, and adSecurity the bit
// of a group that can be given rights.
var adScopes = map[string]int32{"": 2, "global": 2, "domain_local": 4, "universal": 8}

const adSecurity = -1 << 31

// newName is a name in the input, on one line.
func newName(in map[string]any, key string) (string, error) {
	name := strings.Join(strings.Fields(str(in[key])), " ")
	if name == "" {
		return "", invalidf("%q is required", key)
	}
	return name, nil
}

// placeInput is the folder an input names, "" when it names none. A DN has to be inside the
// connection's boundary.
func placeInput(conn, in map[string]any, key string) (string, error) {
	place := strings.TrimSpace(str(in[key]))
	if place != "" && isDN(place) {
		return place, boundary(conn, place, key)
	}
	return place, nil
}

// ipaGroupClasses are the object classes of a group of people in FreeIPA. It gives such a group its
// number and its id by itself when they are written as ipaNumber and ipaNewID.
var ipaGroupClasses = []string{"groupOfNames", "nestedGroup", "ipaUserGroup", "ipaObject", "posixGroup"}

const (
	ipaNumber = "-1"
	ipaNewID  = "autogenerate"
)

// likeOthers is what a new group has to be like the other groups: their object classes and where
// most of them are. place is "" when there are none. near is the number of a group there, "" when
// they have none.
func (d theDirectory) likeOthers(c ldapReader, conn map[string]any) (classes []string, place, near string, err error) {
	sample := func(filter string) (*ldap.SearchResult, error) {
		res, err := c.Search(ldap.NewSearchRequest(d.within(conn), ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, groupSample, 0, false,
			filter, []string{"objectClass", "gidNumber"}, nil))
		if !usable(res, err) {
			return nil, ldapError("search", err)
		}
		return res, nil
	}
	var res *ldap.SearchResult
	ipa := false
	if d.ad {
		res, err = sample("(&(objectClass=group)(!(isCriticalSystemObject=TRUE)))")
	} else {
		// FreeIPA keeps its own roles and permissions as groups too, more of them than groups of people.
		if d.is389 {
			res, err = sample("(objectClass=ipaUserGroup)")
			ipa = err == nil && len(res.Entries) > 0
		}
		if !ipa {
			res, err = sample(anyClass(groupClasses...))
		}
	}
	if err != nil {
		return nil, "", "", err
	}
	kinds, places, written, numbers := map[string]int{}, map[string]int{}, map[string]string{}, map[string]string{}
	for _, e := range res.Entries {
		var has []string
		for _, class := range groupClasses {
			if hasFold(e.GetEqualFoldAttributeValues("objectClass"), class) {
				has = append(has, class)
			}
		}
		kinds[strings.Join(has, " ")]++
		at := parentDN(e.DN)
		places[normDN(at)]++
		written[normDN(at)] = at
		numbers[normDN(at)] = cmp.Or(numbers[normDN(at)], e.GetEqualFoldAttributeValue("gidNumber"))
	}
	most := func(count map[string]int) string {
		if len(count) == 0 {
			return ""
		}
		return slices.SortedFunc(maps.Keys(count), func(a, b string) int {
			return cmp.Or(count[b]-count[a], strings.Compare(a, b))
		})[0]
	}
	at := most(places)
	if ipa {
		return ipaGroupClasses, written[at], "", nil
	}
	return strings.Fields(most(kinds)), written[at], numbers[at], nil
}

func (l LDAP) createGroup(ctx context.Context, conn, in map[string]any) (map[string]any, error) {
	name, err := newName(in, "name")
	if err != nil {
		return nil, err
	}
	place, err := placeInput(conn, in, "parent_dn")
	if err != nil {
		return nil, err
	}
	scope, ok := adScopes[str(in["scope"])]
	if !ok {
		return nil, invalidf("'scope' is global, domain_local or universal")
	}
	kind := cmp.Or(str(in["kind"]), "security")
	if kind != "security" && kind != "mail" {
		return nil, invalidf("'kind' is security or mail")
	}
	names, err := memberNames(conn, in, "members")
	if err != nil {
		return nil, err
	}
	if len(names) > maxMemberChanges {
		return nil, invalidf("a new group can get %d members at once; add the others afterwards", maxMemberChanges)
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
	if kind == "mail" && !d.ad {
		return nil, invalidf("only Active Directory has groups that are for mail alone: leave 'kind' out")
	}
	classes, usual, near, err := d.likeOthers(c, conn)
	if err != nil {
		return nil, err
	}
	switch {
	case place != "":
		if place, err = d.findFolder(c, conn, place, "parent_dn"); err != nil {
			return nil, err
		}
	case usual != "":
		place = usual
	case d.ad:
		place = "CN=Users," + d.base
	default:
		return nil, invalidf("the directory has no groups yet, so say where the group goes with 'parent_dn'")
	}
	dn := "cn=" + ldap.EscapeDN(name) + "," + place
	if err := boundary(conn, dn, "parent_dn"); err != nil {
		return nil, err
	}
	same, err := c.Search(ldap.NewSearchRequest(d.within(conn), ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 1, 0, false,
		"(&"+anyClass(groupClasses...)+"(cn="+ldap.EscapeFilter(name)+"))", []string{"1.1"}, nil))
	if usable(same, err) && len(same.Entries) > 0 {
		e := Errorf(agentv2.ErrorCode_ERROR_CODE_CONFLICT, "there is a group called %q already: %s", name, same.Entries[0].DN)
		e.NoSideEffects = true
		return nil, e
	}
	got, unknown, unclear, err := d.find(c, conn, names, "")
	if err != nil {
		return nil, err
	}
	if err := (&memberChange{unknown: unknown, unclear: unclear}).refuse(true); err != nil {
		return nil, err
	}
	for _, m := range got {
		if err := boundary(conn, m.dn, "members"); err != nil {
			return nil, err
		}
	}

	attrs := map[string][]string{"cn": {name}}
	if text := strings.TrimSpace(str(in["description"])); text != "" {
		attrs["description"] = []string{text}
	}
	if d.ad {
		classes = []string{"group"}
		attrs["sAMAccountName"] = []string{name}
		if kind == "security" {
			scope |= adSecurity
		}
		attrs["groupType"] = []string{strconv.Itoa(int(scope))}
	} else if len(classes) == 0 {
		classes = []string{"groupOfNames"}
	}
	switch {
	case hasFold(classes, "ipaObject"):
		attrs["ipaUniqueID"], attrs["gidNumber"] = []string{ipaNewID}, []string{ipaNumber}
	case hasFold(classes, "posixGroup"):
		free, err := nextNumber(c, d.base, "gidNumber", "group", near)
		if err != nil {
			return nil, err
		}
		attrs["gidNumber"] = []string{free}
	}
	attr := memberAttr(classes)
	var members []string
	for _, m := range got {
		v := m.dn
		if attr == "memberUid" {
			if v = m.uid; v == "" {
				return nil, invalidf("%s has no login, and groups here list logins", m.dn)
			}
		}
		if !slices.Contains(members, v) {
			members = append(members, v)
		}
	}
	if len(members) == 0 && !d.is389 && needsMember(classes) {
		return nil, invalidf("this directory doesn't allow a group with nobody in it: give at least one of the members")
	}
	if err := addEntry(c, dn, append([]string{"top"}, classes...), attrs, attr, members); err != nil {
		return nil, err
	}
	out := map[string]any{"dn": dn, "name": name, "created": true, "members": len(members)}
	recordEntry(c, dn, out)
	return out, nil
}

// needsMember says a group with these object classes can't be empty where the directory keeps to
// the standard.
func needsMember(classes []string) bool {
	return hasFold(classes, "groupOfNames") || hasFold(classes, "groupOfUniqueNames")
}

// addEntry makes an entry. A group with many members gets them in several requests, and is deleted
// again when one fails.
func addEntry(c *ldap.Conn, dn string, classes []string, attrs map[string][]string, attr string, members []string) error {
	req := ldap.NewAddRequest(dn, nil)
	req.Attribute("objectClass", classes)
	for _, name := range slices.Sorted(maps.Keys(attrs)) {
		if len(attrs[name]) > 0 {
			req.Attribute(name, attrs[name])
		}
	}
	first := members[:min(membersAtOnce, len(members))]
	if len(first) > 0 {
		req.Attribute(attr, first)
	}
	if err := c.Add(req); err != nil {
		return ldapError("add", err)
	}
	if rest := members[len(first):]; len(rest) > 0 {
		if _, err := writeMembers(c, dn, attr, rest, nil); err != nil {
			if c.Del(ldap.NewDelRequest(dn, nil)) != nil {
				return Errorf(agentv2.ErrorCode_ERROR_CODE_PERMANENT, "%v. The new entry is there with only some of its members: %s", err, dn)
			}
			return err
		}
	}
	return nil
}

func (l LDAP) updateGroup(ctx context.Context, conn, in map[string]any) (map[string]any, error) {
	group, err := entryInput(in, "group_dn")
	if err != nil {
		return nil, err
	}
	text, ok := in["description"].(string)
	if !ok {
		return nil, invalidf("'description' is required; empty takes it away")
	}
	if isDN(group) {
		if err := boundary(conn, group, "group_dn"); err != nil {
			return nil, err
		}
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
	g, err := d.readGroup(c, conn, group)
	if err != nil {
		return nil, err
	}
	values := []any{}
	if text = strings.TrimSpace(text); text != "" {
		values = append(values, text)
	}
	out, err := l.modify(ctx, conn, map[string]any{"dn": g.entry.DN,
		"changes": map[string]any{"description": map[string]any{"op": "replace", "values": values}}})
	if err != nil {
		return nil, err
	}
	out["name"] = nameOf(g.entry)
	return out, nil
}

// --- deleting, and putting back -----------------------------------------------------------------

// savedOf is what an entry holds that can be written again, and the names of the attributes that hold
// something else, such as a picture or a password.
func (d theDirectory) savedOf(e *ldap.Entry) (attrs, not map[string]any) {
	attrs, not = map[string]any{}, map[string]any{}
	for _, a := range e.Attributes {
		low := strings.ToLower(a.Name)
		switch {
		case LDAPCredential(a.Name):
			not[a.Name] = true
			continue
		case low != "objectclass" && (cloneSkip[low] || cloneSkipAD[low] && d.ad || movingAttrs[low]) || len(a.ByteValues) == 0:
			continue
		}
		if slices.ContainsFunc(a.ByteValues, func(v []byte) bool { return !utf8.Valid(v) }) {
			not[a.Name] = true
			continue
		}
		attrs[a.Name] = anyList(a.Values)
	}
	return attrs, not
}

// groupsWith are the groups that list the entry themselves.
func (d theDirectory) groupsWith(c *ldap.Conn, e *ldap.Entry) ([]string, error) {
	if d.ad {
		return e.GetEqualFoldAttributeValues("memberOf"), nil
	}
	is := ldap.EscapeFilter(e.DN)
	var out []string
	for all := everyEntry(c, d.base, "(|(member="+is+")(uniqueMember="+is+"))", "1.1"); ; {
		g, err := all.next()
		if err != nil {
			return nil, err
		}
		if g == nil {
			return out, nil
		}
		out = append(out, g.DN)
	}
}

// deleteEntry deletes a group (key group_dn) or an empty folder (key dn).
func (l LDAP) deleteEntry(ctx context.Context, conn, in map[string]any, key string) (map[string]any, error) {
	text, err := entryInput(in, key)
	if err != nil {
		return nil, err
	}
	if isDN(text) {
		if err := boundary(conn, text, key); err != nil {
			return nil, err
		}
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
	var dn, name string
	members := 0
	if key == "group_dn" {
		g, err := d.readGroup(c, conn, text)
		if err != nil {
			return nil, err
		}
		dn, name, members = g.entry.DN, nameOf(g.entry), len(g.now)
		if members > 0 && !boolOr(in["with_members"], false) {
			return nil, invalidf("%q has %d members: set 'with_members' to delete it anyway. The members themselves stay", name, members)
		}
	} else {
		if dn, err = d.findFolder(c, conn, text, key); err != nil {
			return nil, err
		}
		if err := d.ownFolder(c, conn, dn); err != nil {
			return nil, err
		}
		under, err := c.Search(ldap.NewSearchRequest(dn, ldap.ScopeSingleLevel, ldap.NeverDerefAliases, 1, 0, false, "(objectClass=*)", []string{"1.1"}, nil))
		if !usable(under, err) {
			return nil, ldapError("search", err)
		}
		if name = firstValue(dn); len(under.Entries) > 0 {
			return nil, notEmpty(name)
		}
	}
	e := completeEntry(c, dn, "*", "objectGUID", "memberOf")
	if e == nil {
		return nil, invalidf("not all of %q can be read, so it could not be put back: nothing was deleted", name)
	}
	parents, err := d.groupsWith(c, e)
	if err != nil {
		return nil, err
	}
	attrs, not := d.savedOf(e)
	if err := c.Del(ldap.NewDelRequest(dn, nil)); err != nil {
		if ldap.IsErrorWithCode(err, ldap.LDAPResultNotAllowedOnNonLeaf) {
			return nil, notEmpty(name)
		}
		return nil, ldapError("delete", err)
	}
	if !d.ad {
		// Not every directory takes a deleted entry out of its groups.
		for _, g := range parents {
			if boundary(conn, g, key) == nil {
				attr, as := groupAttr(c, conn, g, dn)
				_, _ = writeMembers(c, g, attr, nil, []string{as})
			}
		}
	}
	out := map[string]any{"dn": dn, "name": name, "deleted": true, "id": guidText(e.GetRawAttributeValue("objectGUID")),
		"before": map[string]any{"attributes": attrs, "groups": anyList(parents)}, "not_kept": not}
	if key == "group_dn" {
		out["members"] = members
	}
	return out, nil
}

func notEmpty(name string) error {
	return invalidf("the folder %q is not empty: move or delete what is in it first", name)
}

// putBack makes a deleted group or folder again. Active Directory gives back the removed entry
// itself, which keeps the rights it was given; elsewhere the entry is a new one.
func (l LDAP) putBack(ctx context.Context, conn, in map[string]any) (map[string]any, error) {
	dn, err := writeDN(conn, in, "dn")
	if err != nil {
		return nil, err
	}
	before, _ := in["before"].(map[string]any)
	saved, _ := before["attributes"].(map[string]any)
	attrs := map[string][]string{}
	for name, v := range saved {
		vals, ok := strings_(v)
		if !ok || LDAPCredential(name) {
			return nil, invalidf("the previous values of %q can't be put back", name)
		}
		attrs[name] = vals
	}
	take := func(name string) (vals []string) {
		for k := range attrs {
			if strings.EqualFold(k, name) {
				vals = attrs[k]
				delete(attrs, k)
			}
		}
		return vals
	}
	classes := take("objectClass")
	if len(classes) == 0 {
		return nil, invalidf("'before' is required, as the deletion gave it")
	}
	if hasFold(classes, "ipaObject") && len(take("ipaUniqueID")) > 0 {
		attrs["ipaUniqueID"] = []string{ipaNewID} // FreeIPA lets nobody choose it
	}
	groups, _ := strings_(before["groups"])
	c, err := l.open(ctx, conn)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	d, err := aboutDirectory(c, conn)
	if err != nil {
		return nil, err
	}
	attr := "member"
	if !d.ad {
		attr = memberAttr(classes)
	}
	members, missing := take(attr), []string{}
	if attr != "memberUid" {
		there, err := d.readByDN(c, members, "1.1")
		if err != nil {
			return nil, err
		}
		members = slices.DeleteFunc(members, func(v string) bool {
			if there[normDN(v)] != nil {
				return false
			}
			missing = append(missing, v)
			return true
		})
	}
	var lost []string // attributes that could not be written
	same := false
	if id := str(in["id"]); d.ad && id != "" {
		if e, err := d.deletedEntry(c, id); err == nil {
			if err := revive(c, e, dn); err != nil {
				return nil, err
			}
			same = true
		}
	}
	if same {
		now := completeEntry(c, dn, "*")
		for _, name := range slices.Sorted(maps.Keys(attrs)) {
			if now != nil && slices.Equal(now.GetEqualFoldAttributeValues(name), attrs[name]) || strings.HasPrefix(strings.ToLower(rdnOf(dn)), strings.ToLower(name)+"=") {
				continue
			}
			req := ldap.NewModifyRequest(dn, nil)
			req.Replace(name, attrs[name])
			if c.Modify(req) != nil {
				lost = append(lost, name)
			}
		}
		if now != nil {
			has := map[string]bool{}
			for _, v := range now.GetEqualFoldAttributeValues(attr) {
				has[normDN(v)] = true
			}
			members = slices.DeleteFunc(members, func(v string) bool { return has[normDN(v)] })
		}
		if _, err := writeMembers(c, dn, attr, members, nil); err != nil {
			missing = append(missing, members...)
		}
	} else {
		if len(members) == 0 && !d.ad && !d.is389 && needsMember(classes) {
			return nil, invalidf("this directory doesn't allow a group with nobody in it, and nobody who was in it is there any more")
		}
		if err := addEntry(c, dn, classes, attrs, attr, members); err != nil {
			return nil, err
		}
	}
	for _, g := range groups {
		if boundary(conn, g, "before") != nil {
			missing = append(missing, g)
			continue
		}
		to, as := groupAttr(c, conn, g, dn)
		req := ldap.NewModifyRequest(g, nil)
		req.Add(to, []string{as})
		if err := c.Modify(req); err != nil && !ldap.IsErrorAnyOf(err, ldap.LDAPResultAttributeOrValueExists, ldap.LDAPResultEntryAlreadyExists) {
			missing = append(missing, g)
		}
	}
	return map[string]any{"dn": dn, "created": true, "same_entry": same, "missing": anyList(missing), "not_kept": asKeys(lost)}, nil
}

// guidText writes an Active Directory id the way its tools do; "" for anything else.
func guidText(b []byte) string {
	if len(b) != 16 {
		return ""
	}
	return fmt.Sprintf("%02x%02x%02x%02x-%02x%02x-%02x%02x-%x-%x", b[3], b[2], b[1], b[0], b[5], b[4], b[7], b[6], b[8:10], b[10:])
}
