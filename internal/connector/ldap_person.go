// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-ldap/ldap/v3"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// create_person makes a person's account: the entry, its first password and, where the directory
// can ask for it, a new password at the first sign-in. With a colleague (like_dn) the account
// goes in the same place and gets the same department, company, manager and address, never their
// groups, title, phone numbers or administrator rights.

// personClasses are the object classes a new person may get, whatever a colleague has.
var personClasses = set("top", "person", "organizationalperson", "inetorgperson", "user", "posixaccount", "shadowaccount")

// samePlace are the attributes a new person gets from a colleague: where they work. Those of
// the first list are in every directory's schema for people, the others in Active Directory's.
var (
	samePlace = []string{"departmentNumber", "o", "ou", "manager", "street", "postalAddress", "postalCode", "l", "st",
		"physicalDeliveryOfficeName", "preferredLanguage"}
	samePlaceAD = []string{"department", "departmentNumber", "company", "division", "manager", "streetAddress", "postalCode",
		"l", "st", "c", "co", "countryCode", "physicalDeliveryOfficeName"}
)

const (
	// Active Directory userAccountControl NORMAL_ACCOUNT.
	uacNormal = 0x200
	// The people looked at to find where most of them are.
	placeSample = 1000
	// cleanupTime is how long removing a half-made account may take.
	cleanupTime = 15 * time.Second
)

// newPerson is the checked input of create_person.
type newPerson struct {
	first, last, name, login, email, password string
	like, parent                              string
}

func personInput(conn, in map[string]any) (newPerson, error) {
	text := func(k string) string { return strings.Join(strings.Fields(str(in[k])), " ") }
	p := newPerson{first: text("first_name"), last: text("last_name"), login: strings.TrimSpace(str(in["login"])),
		email: strings.TrimSpace(str(in["email"])), password: str(in["password"]),
		like: strings.TrimSpace(str(in["like_dn"])), parent: strings.TrimSpace(str(in["parent_dn"]))}
	for _, x := range []struct{ key, value string }{{"first_name", p.first}, {"login", p.login}, {"password", p.password}} {
		if x.value == "" {
			return p, invalidf("%q is required and must be a non-empty string", x.key)
		}
	}
	p.name = strings.TrimSpace(p.first + " " + p.last)
	for key, dn := range map[string]string{"like_dn": p.like, "parent_dn": p.parent} {
		if dn != "" {
			if err := boundary(conn, dn, key); err != nil {
				return p, err
			}
		}
	}
	if isAD(conn) {
		_, secure, err := ldapAddress(conn)
		if err != nil {
			return p, err
		}
		if on, _ := conn["start_tls"].(bool); !secure && !on {
			return p, invalidf("Active Directory sets passwords only over an encrypted connection; use an ldaps:// uri or set start_tls")
		}
	}
	return p, nil
}

func (l LDAP) createPerson(ctx context.Context, conn, in map[string]any) (map[string]any, error) {
	p, err := personInput(conn, in)
	if err != nil {
		return nil, err
	}
	c, err := l.open(ctx, conn)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	base, err := searchBase(c, conn, nil)
	if err != nil {
		return nil, err
	}

	if err := unused(c, conn, base, p); err != nil {
		return nil, err
	}
	var like *ldap.Entry
	if p.like != "" {
		if like = readEntry(c, p.like, "*"); like == nil {
			e := Errorf(agentv2.ErrorCode_ERROR_CODE_NOT_FOUND, "no such entry: %s", p.like)
			e.NoSideEffects = true
			return nil, e
		}
	}
	parent := p.parent
	if parent == "" && like != nil {
		parent = parentDN(like.DN)
	}
	if parent == "" {
		if parent, err = busiestPlace(c, conn, base); err != nil {
			return nil, err
		}
	}
	// The entry a new one is shaped after: the colleague, else anyone in the same place.
	shape := like
	if shape == nil {
		if res, err := c.Search(ldap.NewSearchRequest(parent, ldap.ScopeSingleLevel, ldap.NeverDerefAliases, 1, 0, false,
			peopleFilter(conn), []string{"*"}, nil)); usable(res, err) && len(res.Entries) > 0 {
			shape = res.Entries[0]
		}
	}
	attrs, classes, err := personEntry(c, conn, base, p, like, shape)
	if err != nil {
		return nil, err
	}

	dn, err := addPerson(c, conn, parent, namingAttr(conn, shape), p, classes, attrs)
	if err != nil {
		return nil, err
	}
	mustChange, err := firstPassword(c, conn, base, dn, p.password)
	if err != nil {
		return nil, l.unmake(ctx, conn, c, dn, err)
	}
	return map[string]any{"dn": dn, "login": p.login, "created": true, "must_change": mustChange}, nil
}

func peopleFilter(conn map[string]any) string {
	if isAD(conn) {
		return "(&(objectCategory=person)(objectClass=user)(!(isCriticalSystemObject=TRUE)))"
	}
	return "(|(objectClass=inetOrgPerson)(objectClass=posixAccount))"
}

func loginAttr(conn map[string]any) string {
	if isAD(conn) {
		return "sAMAccountName"
	}
	return "uid"
}

// unused refuses a login or an address another entry has.
func unused(c ldapReader, conn map[string]any, base string, p newPerson) error {
	for _, x := range []struct{ attr, value, what string }{{loginAttr(conn), p.login, "login"}, {"mail", p.email, "email address"}} {
		if x.value == "" {
			continue
		}
		res, err := c.Search(ldap.NewSearchRequest(base, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 1, 0, false,
			"("+x.attr+"="+ldap.EscapeFilter(x.value)+")", []string{"1.1"}, nil))
		if !usable(res, err) {
			return ldapError("search", err)
		}
		if len(res.Entries) > 0 {
			e := Errorf(agentv2.ErrorCode_ERROR_CODE_CONFLICT, "the %s %q is already taken in the directory", x.what, x.value)
			e.NoSideEffects = true
			return e
		}
	}
	return nil
}

// parentDN is the DN without its first RDN, "" for a DN of one RDN.
func parentDN(dn string) string {
	return strings.TrimSpace(strings.TrimPrefix(dn[len(rdnOf(dn)):], ","))
}

// busiestPlace is the container most people of the directory are in.
func busiestPlace(c ldapReader, conn map[string]any, base string) (string, error) {
	res, err := c.Search(ldap.NewSearchRequest(base, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, placeSample, 0, false,
		peopleFilter(conn), []string{"1.1"}, nil))
	if !usable(res, err) {
		return "", ldapError("search", err)
	}
	count, written := map[string]int{}, map[string]string{}
	for _, e := range res.Entries {
		dn := parentDN(e.DN)
		if boundary(conn, dn, "parent_dn") != nil {
			continue
		}
		key := strings.ToLower(dn)
		count[key]++
		written[key] = dn
	}
	if len(count) == 0 {
		return "", invalidf("the directory has no people yet, so say where the account goes with parent_dn")
	}
	places := slices.SortedFunc(maps.Keys(count), func(a, b string) int {
		return cmp.Or(count[b]-count[a], strings.Compare(a, b))
	})
	return written[places[0]], nil
}

// namingAttr is the attribute people's DNs start with, uid or cn.
func namingAttr(conn map[string]any, shape *ldap.Entry) string {
	if shape != nil && !isAD(conn) {
		if name, _, ok := strings.Cut(rdnOf(shape.DN), "="); ok && strings.EqualFold(strings.TrimSpace(name), "uid") {
			return "uid"
		}
	}
	return "cn"
}

// personEntry is the new entry's attributes and object classes.
func personEntry(c *ldap.Conn, conn map[string]any, base string, p newPerson, like, shape *ldap.Entry) (map[string][]string, []string, error) {
	attrs := map[string][]string{"givenName": {p.first}, "sn": {cmp.Or(p.last, p.first)}, "displayName": {p.name}}
	if p.email != "" {
		attrs["mail"] = []string{p.email}
	}
	copied := samePlace
	classes := []string{"top", "person", "organizationalPerson", "inetOrgPerson"}
	if isAD(conn) {
		copied = samePlaceAD
		classes = []string{"top", "person", "organizationalPerson", "user"}
		attrs["sAMAccountName"] = []string{p.login}
		attrs["userPrincipalName"] = []string{principalName(p, like, base)}
	} else {
		attrs["uid"] = []string{p.login}
	}
	if like != nil {
		for _, name := range copied {
			if vals := like.GetEqualFoldAttributeValues(name); len(vals) > 0 {
				attrs[name] = vals
			}
		}
	}
	if shape == nil {
		return attrs, classes, nil
	}
	has := func(class string) bool { return hasFold(shape.GetEqualFoldAttributeValues("objectClass"), class) }
	if isAD(conn) {
		if has("inetOrgPerson") {
			classes = append(classes, "inetOrgPerson")
		}
		return attrs, classes, nil
	}
	if !has("posixAccount") {
		return attrs, classes, nil
	}
	gid := shape.GetEqualFoldAttributeValue("gidNumber")
	if adminGID(c, base, gid) {
		// Its first group gives administrator rights, which are never copied.
		return attrs, classes, nil
	}
	uid, err := nextNumber(c, base, "uidNumber", "user", shape.GetEqualFoldAttributeValue("uidNumber"))
	if err != nil {
		return nil, nil, err
	}
	home := cmp.Or(shape.GetEqualFoldAttributeValue("homeDirectory"), "/home/x")
	attrs["uidNumber"], attrs["gidNumber"] = []string{uid}, []string{gid}
	attrs["homeDirectory"] = []string{path.Join(path.Dir(home), strings.ReplaceAll(p.login, "/", "-"))}
	if sh := shape.GetEqualFoldAttributeValue("loginShell"); sh != "" {
		attrs["loginShell"] = []string{sh}
	}
	classes = append(classes, "posixAccount")
	if has("shadowAccount") {
		classes = append(classes, "shadowAccount")
	}
	return attrs, classes, nil
}

// principalName is the name an Active Directory account signs in with: the address where the
// colleague's is their address, else the login at the colleague's or the directory's domain.
func principalName(p newPerson, like *ldap.Entry, base string) string {
	if like != nil {
		upn := like.GetEqualFoldAttributeValue("userPrincipalName")
		if p.email != "" && upn != "" && strings.EqualFold(upn, like.GetEqualFoldAttributeValue("mail")) {
			return p.email
		}
		if _, domain, ok := strings.Cut(upn, "@"); ok && domain != "" {
			return p.login + "@" + domain
		}
	}
	var domain []string
	if dn, err := ldap.ParseDN(base); err == nil {
		for _, r := range dn.RDNs {
			for _, a := range r.Attributes {
				if strings.EqualFold(a.Type, "dc") {
					domain = append(domain, a.Value)
				}
			}
		}
	}
	return p.login + "@" + strings.Join(domain, ".")
}

// adminGID says the group with the number gives administrator rights, or cannot be told not to.
func adminGID(c ldapReader, base, gid string) bool {
	if n, err := strconv.Atoi(gid); err != nil || n <= 0 {
		return true
	}
	res, err := c.Search(ldap.NewSearchRequest(base, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 0, 0, false,
		"(&(objectClass=posixGroup)(gidNumber="+ldap.EscapeFilter(gid)+"))", []string{"cn"}, nil))
	if !usable(res, err) {
		return true
	}
	return slices.ContainsFunc(res.Entries, func(e *ldap.Entry) bool {
		return slices.ContainsFunc(e.GetEqualFoldAttributeValues("cn"), AdminName)
	})
}

// nextNumber is the number after the highest user or group number in the directory, which attr holds. The numbers systems keep
// for nobody, 65533 to 65535, and those above 31 bits do not count.
func nextNumber(c *ldap.Conn, base, attr, of, like string) (string, error) {
	res, err := c.SearchWithPaging(ldap.NewSearchRequest(base, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 0, 0, false,
		"("+attr+"=*)", []string{attr}, nil), 500)
	if err != nil {
		e := ldapError("search for a free "+of+" number", err)
		e.NoSideEffects = true
		return "", e
	}
	near, _ := strconv.Atoi(like)
	high := 999
	for _, e := range res.Entries {
		n, err := strconv.Atoi(e.GetEqualFoldAttributeValue(attr))
		if err != nil || n >= 65533 && n <= 65535 || n >= 1<<31-2 || n > 65535 && near < 65533 {
			continue
		}
		high = max(high, n)
	}
	if high++; high >= 65533 && high <= 65535 {
		high = 65536
	}
	return strconv.Itoa(high), nil
}

// addPerson adds the entry, turned off on Active Directory, and returns its DN. Where another
// person has the name, the login is added to it.
func addPerson(c *ldap.Conn, conn map[string]any, parent, naming string, p newPerson, classes []string, attrs map[string][]string) (string, error) {
	names := []string{p.name, p.name + " (" + p.login + ")"}
	if naming == "uid" {
		names = names[:1]
	}
	for i, name := range names {
		rdn := name
		if naming == "uid" {
			rdn = p.login
		}
		dn := naming + "=" + ldap.EscapeDN(rdn) + "," + parent
		if isAD(conn) {
			dn = "CN=" + ldap.EscapeDN(rdn) + "," + parent
		}
		if err := boundary(conn, dn, "the new account's DN"); err != nil {
			return "", err
		}
		req := ldap.NewAddRequest(dn, nil)
		req.Attribute("objectClass", classes)
		req.Attribute("cn", []string{name})
		for _, k := range slices.Sorted(maps.Keys(attrs)) {
			req.Attribute(k, attrs[k])
		}
		if isAD(conn) {
			req.Attribute("userAccountControl", []string{strconv.Itoa(uacNormal | uacAccountDisable)})
		}
		err := c.Add(req)
		if err == nil {
			return dn, nil
		}
		if i == len(names)-1 || !ldap.IsErrorWithCode(err, ldap.LDAPResultEntryAlreadyExists) {
			return "", ldapError("add", err)
		}
	}
	return "", nil // not reached: names has at least one
}

// firstPassword sets the password of a new account and asks for another at the first sign-in.
// It says whether the directory will.
func firstPassword(c *ldap.Conn, conn map[string]any, base, dn, password string) (bool, error) {
	if err := setEntryPassword(c, conn, dn, password); err != nil {
		return false, err
	}
	if isAD(conn) {
		req := ldap.NewModifyRequest(dn, nil)
		req.Replace("pwdLastSet", []string{"0"})
		req.Replace("userAccountControl", []string{strconv.Itoa(uacNormal)})
		if err := c.Modify(req); err != nil {
			return false, ldapError("turn on", err)
		}
		return true, nil
	}
	req := ldap.NewModifyRequest(dn, nil)
	req.Replace("pwdReset", []string{"TRUE"})
	if c.Modify(req) != nil {
		return false, nil // no password policy: the person changes it themselves
	}
	// The directory asks only where its policy says so.
	res, err := c.Search(ldap.NewSearchRequest(base, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 1, 0, false,
		"(&(objectClass=pwdPolicy)(pwdMustChange=TRUE))", []string{"1.1"}, nil))
	return usable(res, err) && len(res.Entries) > 0, nil
}

// unmake removes an account whose password could not be set, so that a failed create leaves
// nothing behind, and returns the error to report for why.
func (l LDAP) unmake(ctx context.Context, conn map[string]any, c *ldap.Conn, dn string, why error) error {
	e, ok := why.(*Error)
	if !ok {
		e = Errorf(agentv2.ErrorCode_ERROR_CODE_PERMANENT, "%v", why)
	}
	c.SetTimeout(cleanupTime)
	err := c.Del(ldap.NewDelRequest(dn, nil))
	if err != nil && !ldap.IsErrorWithCode(err, ldap.LDAPResultNoSuchObject) {
		// The connection may be what failed: once more on a new one, even when time is up.
		fresh, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTime)
		defer cancel()
		var again *ldap.Conn
		if again, err = l.open(fresh, conn); err == nil {
			defer again.Close()
			err = again.Del(ldap.NewDelRequest(dn, nil))
		}
	}
	if err != nil && !ldap.IsErrorWithCode(err, ldap.LDAPResultNoSuchObject) {
		e.NoSideEffects = false
		e.Message = fmt.Sprintf("%s. The half-made account %s could not be removed: delete it in the directory", e.Message, dn)
		return e
	}
	e.NoSideEffects = true
	e.Message += ". No account was made"
	return e
}

// groupAttr is the attribute the group lists its members in, and what it lists member as: the
// DN, or the login in a group of login names.
func groupAttr(c ldapReader, conn map[string]any, group, member string) (attr, as string) {
	if isAD(conn) {
		return "member", member
	}
	g := readEntry(c, group, "objectClass")
	if g == nil {
		return "member", member
	}
	attr = memberAttr(g.GetEqualFoldAttributeValues("objectClass"))
	if attr == "memberUid" {
		if e := readEntry(c, member, "uid"); e != nil && e.GetEqualFoldAttributeValue("uid") != "" {
			return attr, e.GetEqualFoldAttributeValue("uid")
		}
		if name, val, ok := strings.Cut(rdnOf(member), "="); ok && strings.EqualFold(strings.TrimSpace(name), "uid") {
			return attr, strings.TrimSpace(val)
		}
		return "member", member
	}
	return attr, member
}

// memberAttr is the attribute a group with these object classes lists its members in.
func memberAttr(classes []string) string {
	switch {
	case hasFold(classes, "groupOfNames"), hasFold(classes, "groupOfMembers"):
		return "member"
	case hasFold(classes, "groupOfUniqueNames"):
		return "uniqueMember"
	case hasFold(classes, "posixGroup"):
		return "memberUid"
	}
	return "member"
}
