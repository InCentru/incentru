// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"encoding/hex"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/go-ldap/ldap/v3"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// Deleted entries. Active Directory keeps what was deleted for some months. With its recycle bin
// turned on an entry comes back whole, and without it the entry keeps little more than its name and
// its id. Other directories keep nothing.

const kindFolder = "folder"

// onlyAD says why another directory has no deleted entries.
const onlyAD = "Only Active Directory keeps what was deleted."

var aboutDeleted = []string{"objectClass", "cn", "ou", "name", "displayName", "sAMAccountName", "mail", "objectGUID", "isRecycled",
	"lastKnownParent", "msDS-LastKnownRDN", "whenChanged"}

// deletedMark is between the name of a deleted entry and its id.
const deletedMark = "\nDEL:"

// deletedEntries is a search for the deleted entries a filter matches.
func (d theDirectory) deletedEntries(c *ldap.Conn, filter string) *dirSearch {
	s := everyEntry(c, "CN=Deleted Objects,"+d.base, "(&(isDeleted=TRUE)(!(cn=Deleted Objects))"+filter+")", aboutDeleted...)
	s.req.Controls = append(s.req.Controls, ldap.NewControlMicrosoftShowDeleted())
	return s
}

// recycleBin says whether deleted entries keep all their details.
func recycleBin(c ldapReader) bool {
	root := readEntry(c, "", "configurationNamingContext")
	if root == nil {
		return false
	}
	e := readEntry(c, "CN=Partitions,"+root.GetEqualFoldAttributeValue("configurationNamingContext"), "msDS-EnabledFeature")
	return e != nil && slices.ContainsFunc(e.GetEqualFoldAttributeValues("msDS-EnabledFeature"), func(v string) bool {
		return strings.HasPrefix(strings.ToLower(v), "cn=recycle bin feature,")
	})
}

// nameBefore is what a deleted entry was called.
func nameBefore(e *ldap.Entry) string {
	if v := e.GetEqualFoldAttributeValue("msDS-LastKnownRDN"); v != "" {
		return v
	}
	name, _, _ := strings.Cut(firstValue(e.DN), deletedMark)
	return name
}

// wasIn is the folder a deleted entry was in, and whether that is still there.
func wasIn(e *ldap.Entry) (dn string, there bool) {
	dn = e.GetEqualFoldAttributeValue("lastKnownParent")
	return dn, dn != "" && !strings.Contains(strings.ToLower(dn), "\\0adel:")
}

func (l LDAP) listDeleted(ctx context.Context, conn, in map[string]any) (map[string]any, error) {
	query, id := strings.TrimSpace(str(in["query"])), strings.TrimSpace(str(in["id"]))
	filter := ""
	if id != "" {
		var err error
		if filter, err = guidFilter(id); err != nil {
			return nil, err
		}
	}
	return l.listPart(ctx, conn, in, "deleted", func(s *listing) error {
		d, err := aboutDirectory(s.c, conn)
		if err != nil {
			return err
		}
		s.says = map[string]any{"is_kept": d.ad}
		if !d.ad {
			s.end, s.says["why_not"] = true, onlyAD
			return nil
		}
		if query != "" {
			is := "=*" + ldap.EscapeFilter(query) + "*)"
			filter += "(|(name" + is + "(sAMAccountName" + is + "(displayName" + is + ")"
		}
		all, whole := d.deletedEntries(s.c, filter), recycleBin(s.c)
		s.says["keeps_all"] = whole
		s.step = func() error {
			err := all.take(partRows, 0, func(e *ldap.Entry) error {
				from, _ := wasIn(e)
				if whole && strings.EqualFold(e.GetEqualFoldAttributeValue("isRecycled"), "true") || from != "" && boundary(conn, from, "dn") != nil {
					return nil // it can't come back, or was outside what this connection looks at
				}
				kind := kindOf(e)
				if isFolder(e) {
					kind = kindFolder
				}
				s.add(map[string]any{"dn": e.DN, "id": guidText(e.GetEqualFoldRawAttributeValue("objectGUID")), "name": nameBefore(e),
					"login": loginOf(e), "kind": kind, "was_in": from,
					"deleted_at": asDate(generalizedTime(e.GetEqualFoldAttributeValue("whenChanged")))})
				return nil
			})
			if err != nil && len(s.ready) == 0 {
				s.end, s.says["is_kept"] = true, false
				s.says["why_not"] = "The sign-in account may not see what was deleted. An administrator can allow it on the folder Deleted Objects."
				return nil
			}
			s.end, s.cut = !all.left(), all.cut
			return err
		}
		return nil
	})
}

var guidForm = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

// guidFilter finds an entry by its id, as guidText writes it.
func guidFilter(id string) (string, error) {
	if !guidForm.MatchString(id) {
		return "", invalidf("'id' is the id a list of deleted entries gives, such as 6f9619ff-8b86-d011-b42d-00c04fc964ff")
	}
	b, _ := hex.DecodeString(strings.ReplaceAll(id, "-", ""))
	slices.Reverse(b[0:4])
	slices.Reverse(b[4:6])
	slices.Reverse(b[6:8])
	var is strings.Builder
	for _, x := range b {
		is.WriteString("\\" + hex.EncodeToString([]byte{x}))
	}
	return "(objectGUID=" + is.String() + ")", nil
}

// deletedEntry is the deleted entry with an id.
func (d theDirectory) deletedEntry(c *ldap.Conn, id string) (*ldap.Entry, error) {
	filter, err := guidFilter(id)
	if err != nil {
		return nil, err
	}
	var got *ldap.Entry
	err = d.deletedEntries(c, filter).take(1, 0, func(e *ldap.Entry) error {
		got = e
		return nil
	})
	if err == nil && got == nil {
		e := Errorf(agentv2.ErrorCode_ERROR_CODE_NOT_FOUND, "nothing deleted has the id %s any more", id)
		e.NoSideEffects = true
		return nil, e
	}
	return got, err
}

// revive gives a deleted entry back under a DN.
func revive(c *ldap.Conn, e *ldap.Entry, dn string) error {
	req := ldap.NewModifyRequest(e.DN, []ldap.Control{ldap.NewControlMicrosoftShowDeleted()})
	req.Delete("isDeleted", nil)
	req.Replace("distinguishedName", []string{dn})
	if err := c.Modify(req); err != nil {
		return ldapError("restore", err)
	}
	return nil
}

func (l LDAP) restoreDeleted(ctx context.Context, conn, in map[string]any) (map[string]any, error) {
	id := strings.TrimSpace(str(in["id"]))
	if !guidForm.MatchString(id) {
		return nil, invalidf("'id' is required: the id a list of deleted entries gives")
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
	if !d.ad {
		return nil, invalidf("this directory doesn't keep what was deleted, only Active Directory does")
	}
	e, err := d.deletedEntry(c, id)
	if err != nil {
		return nil, err
	}
	name := nameBefore(e)
	from, there := wasIn(e)
	if from != "" {
		if err := boundary(conn, from, "the folder it was in"); err != nil {
			return nil, err
		}
	}
	if place == "" {
		if place = from; !there {
			return nil, invalidf("the folder %q was in is gone too: say where it goes with 'parent_dn'", name)
		}
	} else if !isDN(place) {
		if place, err = d.findFolder(c, conn, place, "parent_dn"); err != nil {
			return nil, err
		}
	}
	attr, _, _ := strings.Cut(rdnOf(e.DN), "=")
	dn := attr + "=" + ldap.EscapeDN(name) + "," + place
	if err := boundary(conn, dn, "parent_dn"); err != nil {
		return nil, err
	}
	whole := recycleBin(c)
	if err := revive(c, e, dn); err != nil {
		return nil, err
	}
	out := map[string]any{"dn": dn, "name": name, "created": true, "keeps_all": whole, "turned_off": nil, "not_back": map[string]any{}}
	now := readEntry(c, dn, append([]string{"objectClass"}, factAttributes([]string{factTurnedOff})...)...)
	if now != nil && kindOf(now) == kindPerson {
		out["turned_off"] = factsOf(now, time.Now())[factTurnedOff]
	}
	if !whole {
		switch {
		case now != nil && kindOf(now) == kindGroup:
			out["not_back"] = asKeys([]string{"members", "groups", "details"})
		case now != nil && isFolder(now):
			out["not_back"] = asKeys([]string{"details"})
		default:
			out["not_back"] = asKeys([]string{"password", "groups", "details"})
		}
	}
	recordEntry(c, dn, out)
	return out, nil
}
