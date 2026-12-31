// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"strings"

	"github.com/go-ldap/ldap/v3"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// Folders are the organizational units and containers of a directory. Renaming one changes the DN
// of everything in it. Some directories follow that wherever a DN is written down, and in the
// others it is done here.

// folderClasses are the object classes of the entries that count as folders.
var folderClasses = []string{"organizationalUnit", "container", "nsContainer"}

// linkAttrs hold the DN of another entry.
var linkAttrs = []string{"member", "uniqueMember", "owner", "manager", "secretary", "seeAlso"}

// findFolder is the DN of the folder a text names: a DN, or the folder's name.
func (d theDirectory) findFolder(c ldapReader, conn map[string]any, text, key string) (string, error) {
	base, scope, filter := text, ldap.ScopeBaseObject, "(objectClass=*)"
	if !isDN(text) {
		is := ldap.EscapeFilter(text)
		base, scope, filter = d.within(conn), ldap.ScopeWholeSubtree, "(&"+anyClass(folderClasses...)+"(|(ou="+is+")(cn="+is+")))"
	}
	res, err := c.Search(ldap.NewSearchRequest(base, scope, ldap.NeverDerefAliases, 2, 0, false, filter, []string{"objectClass"}, nil))
	if !usable(res, err) && !ldap.IsErrorWithCode(err, ldap.LDAPResultNoSuchObject) {
		return "", ldapError("search", err)
	}
	switch {
	case res == nil || len(res.Entries) == 0:
		e := Errorf(agentv2.ErrorCode_ERROR_CODE_NOT_FOUND, "%q: there is no folder %q in the directory", key, text)
		e.NoSideEffects = true
		return "", e
	case len(res.Entries) > 1:
		return "", invalidf("%q: more than one folder is called %q; give its DN", key, text)
	}
	dn := res.Entries[0].DN
	return dn, boundary(conn, dn, key)
}

// ownFolder refuses what is not a folder and the folders the connection itself needs.
func (d theDirectory) ownFolder(c ldapReader, conn map[string]any, dn string) error {
	e, err := readOne(c, dn, "objectClass")
	if err != nil {
		return err
	}
	if !isFolder(e) {
		return invalidf("%q is not a folder", dn)
	}
	folder, err := ldap.ParseDN(dn)
	if err != nil {
		return invalidf("%q is not a valid DN: %v", dn, err)
	}
	holds := func(key string) bool {
		at, err := ldap.ParseDN(str(conn[key]))
		return err == nil && len(at.RDNs) > 0 && (folder.EqualFold(at) || folder.AncestorOfFold(at))
	}
	if holds("base_dn") {
		return invalidf("%q can't be changed here, because this connection looks for everything in it", dn)
	}
	if holds("bind_dn") {
		return invalidf("%q can't be changed here, because the account this connection signs in with is in it", dn)
	}
	return nil
}

func isFolder(e *ldap.Entry) bool {
	for _, class := range folderClasses {
		if hasFold(e.GetEqualFoldAttributeValues("objectClass"), class) {
			return true
		}
	}
	return false
}

func (l LDAP) createFolder(ctx context.Context, conn, in map[string]any) (map[string]any, error) {
	name, err := newName(in, "name")
	if err != nil {
		return nil, err
	}
	place, err := placeInput(conn, in, "parent_dn")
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
	if place == "" {
		place = d.within(conn)
	} else if !isDN(place) {
		if place, err = d.findFolder(c, conn, place, "parent_dn"); err != nil {
			return nil, err
		}
	}
	dn := "ou=" + ldap.EscapeDN(name) + "," + place
	attrs := map[string][]string{"ou": {name}}
	if text := strings.TrimSpace(str(in["description"])); text != "" {
		attrs["description"] = []string{text}
	}
	if err := addEntry(c, dn, []string{"top", "organizationalUnit"}, attrs, "", nil); err != nil {
		return nil, err
	}
	out := map[string]any{"dn": dn, "name": name, "created": true}
	recordEntry(c, dn, out)
	return out, nil
}

func (l LDAP) renameFolder(ctx context.Context, conn, in map[string]any) (map[string]any, error) {
	text, err := entryInput(in, "dn")
	if err != nil {
		return nil, err
	}
	if isDN(text) {
		if err := boundary(conn, text, "dn"); err != nil {
			return nil, err
		}
	}
	name, err := newName(in, "name")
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
	dn, err := d.findFolder(c, conn, text, "dn")
	if err != nil {
		return nil, err
	}
	if err := d.ownFolder(c, conn, dn); err != nil {
		return nil, err
	}
	attr, _, _ := strings.Cut(rdnOf(dn), "=")
	old, rdn := firstValue(dn), strings.TrimSpace(attr)+"="+ldap.EscapeDN(name)
	if old == name {
		return nil, invalidf("the folder is called %q already", name)
	}
	newDN := rdn + "," + parentDN(dn)
	if err := c.ModifyDN(ldap.NewModifyDNRequest(dn, rdn, true, "")); err != nil {
		if ldap.IsErrorWithCode(err, ldap.LDAPResultEntryAlreadyExists) {
			e := Errorf(agentv2.ErrorCode_ERROR_CODE_CONFLICT, "there is something called %q in the same place already", name)
			e.NoSideEffects = true
			return nil, e
		}
		return nil, ldapError("rename", err)
	}
	out := map[string]any{"dn": dn, "new_dn": newDN, "old_name": old, "name": name, "moved": true, "links_fixed": 0, "links_left": 0}
	if !d.ad && normDN(dn) != normDN(newDN) { // which follows a new name everywhere by itself
		fixed, left, whole := d.followRename(c, conn, dn, newDN)
		out["links_fixed"], out["links_left"], out["all_checked"] = fixed, left, whole
	} else {
		out["all_checked"] = true
	}
	return out, nil
}

// followRename writes the new DN wherever an entry still names one under the old. fixed and left
// are the entries where that worked and where it didn't, and whole says that all were looked at. The
// folder has its new name by now, so nothing here is an error.
func (d theDirectory) followRename(c *ldap.Conn, conn map[string]any, oldDN, newDN string) (fixed, left int, whole bool) {
	old, err := ldap.ParseDN(oldDN)
	if err != nil {
		return 0, 0, false
	}
	stale := func(e *ldap.Entry) map[string][2][]string {
		out := map[string][2][]string{}
		for _, attr := range linkAttrs {
			var was, is []string
			for _, v := range e.GetEqualFoldAttributeValues(attr) {
				at, err := ldap.ParseDN(v)
				if err != nil || !old.AncestorOfFold(at) && !old.EqualFold(at) {
					continue
				}
				to := newDN
				if own := at.RDNs[:len(at.RDNs)-len(old.RDNs)]; len(own) > 0 {
					to = (&ldap.DN{RDNs: own}).String() + "," + newDN
				}
				was, is = append(was, v), append(is, to)
			}
			if len(was) > 0 {
				out[attr] = [2][]string{was, is}
			}
		}
		return out
	}
	swap := func(e *ldap.Entry) bool {
		for attr, v := range stale(e) {
			for i := 0; i < len(v[0]); i += membersAtOnce / 2 {
				end := min(i+membersAtOnce/2, len(v[0]))
				if c.Modify(memberStep{add: v[1][i:end], remove: v[0][i:end]}.request(e.DN, attr)) != nil {
					return false
				}
			}
		}
		return true
	}
	all := everyEntry(c, d.base, "(|("+strings.Join(linkAttrs, "=*)(")+"=*))", linkAttrs...)
	for {
		e, err := all.next()
		if err != nil {
			return fixed, left, false
		}
		if e == nil {
			return fixed, left, !all.cut
		}
		if len(stale(e)) == 0 {
			continue
		}
		done := boundary(conn, e.DN, "dn") == nil && swap(e)
		if !done {
			// The directory may have done it itself in the meantime.
			now := completeEntry(c, e.DN, linkAttrs...)
			done = now != nil && len(stale(now)) == 0
		}
		if done {
			fixed++
		} else {
			left++
		}
	}
}
