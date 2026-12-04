// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-ldap/ldap/v3"
)

// Why the directory's schema makes an attribute a credential.
const (
	whyConfidential = "the directory marks it confidential"
	whyBinary       = "the directory stores it as binary data"
	whyPassword     = "the directory stores it as a password"
)

// Attribute syntaxes that hold secret material.
const (
	adOctetString   = "2.5.5.10"                      // Active Directory: String(Octet)
	rfcOctetString  = "1.3.6.1.4.1.1466.115.121.1.40" // RFC 4517 Octet String
	rfcAuthPassword = "1.3.6.1.4.1.4203.1.1.2"        // RFC 3112 authPassword
	adConfidential  = 0x80                            // searchFlags: readable only with a right granted for it
)

// notSecretBinary names binary attributes that hold no secret: ids, pictures, certificates and
// access rules. Every other binary attribute is taken as secret material.
var notSecretBinary = regexp.MustCompile(`(?i)guid|photo|certificate|^objectsid$|sidhistory|^logonhours$|securitydescriptor`)

// FieldClasses reads which attributes the directory's schema holds secret material in: on Active
// Directory and Samba, attributes marked confidential and binary attributes; on other directories,
// attribute types whose syntax is a password or binary data.
func (l LDAP) FieldClasses(ctx context.Context, conn map[string]any) (map[string]FieldClass, error) {
	c, err := l.open(ctx, conn)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	root, err := c.Search(ldap.NewSearchRequest("", ldap.ScopeBaseObject, ldap.NeverDerefAliases, 1, 0,
		false, "(objectClass=*)", []string{"schemaNamingContext", "subschemaSubentry"}, nil))
	if err != nil || len(root.Entries) == 0 {
		return nil, ldapError("read the root DSE", err)
	}
	if nc := root.Entries[0].GetAttributeValue("schemaNamingContext"); nc != "" {
		res, err := c.SearchWithPaging(ldap.NewSearchRequest(nc, ldap.ScopeSingleLevel, ldap.NeverDerefAliases, 0, 0, false,
			"(&(objectClass=attributeSchema)(|(searchFlags:1.2.840.113556.1.4.803:=128)(attributeSyntax=2.5.5.10)))",
			[]string{"lDAPDisplayName", "searchFlags", "attributeSyntax"}, nil), 500)
		if err != nil {
			return nil, ldapError("read the schema", err)
		}
		attrs := make([]adAttribute, 0, len(res.Entries))
		for _, e := range res.Entries {
			flags, _ := strconv.ParseInt(e.GetAttributeValue("searchFlags"), 10, 64)
			attrs = append(attrs, adAttribute{e.GetAttributeValue("lDAPDisplayName"), flags, e.GetAttributeValue("attributeSyntax")})
		}
		return adFieldClasses(attrs), nil
	}
	sub := root.Entries[0].GetAttributeValue("subschemaSubentry")
	if sub == "" {
		return map[string]FieldClass{}, nil
	}
	res, err := c.Search(ldap.NewSearchRequest(sub, ldap.ScopeBaseObject, ldap.NeverDerefAliases, 1, 0, false,
		"(objectClass=subschema)", []string{"attributeTypes"}, nil))
	if err != nil || len(res.Entries) == 0 {
		return nil, ldapError("read the schema", err)
	}
	return attributeTypeClasses(res.Entries[0].GetAttributeValues("attributeTypes")), nil
}

// adAttribute is an Active Directory attributeSchema entry.
type adAttribute struct {
	name   string
	flags  int64
	syntax string
}

// adFieldClasses returns the attributes that hold secret material: the confidential ones and the
// binary ones but for notSecretBinary.
func adFieldClasses(attrs []adAttribute) map[string]FieldClass {
	out := map[string]FieldClass{}
	for _, a := range attrs {
		name := strings.ToLower(strings.TrimSpace(a.name))
		switch {
		case name == "":
		case a.flags&adConfidential != 0:
			out[name] = FieldClass{Class: "credential", Why: whyConfidential}
		case a.syntax == adOctetString && !notSecretBinary.MatchString(name):
			out[name] = FieldClass{Class: "credential", Why: whyBinary}
		}
	}
	return out
}

var (
	typeNames  = regexp.MustCompile(`\bNAME\s+(?:'([^']+)'|\(([^)]*)\))`)
	typeSyntax = regexp.MustCompile(`\bSYNTAX\s+'?([0-9.]+)`)
)

// attributeTypeClasses returns, of RFC 4512 attribute type definitions, the attributes whose
// syntax is a password or binary data, but for notSecretBinary. Every name of a type is listed.
func attributeTypeClasses(defs []string) map[string]FieldClass {
	out := map[string]FieldClass{}
	for _, d := range defs {
		m := typeSyntax.FindStringSubmatch(d)
		if m == nil {
			continue
		}
		var why string
		switch m[1] {
		case rfcAuthPassword:
			why = whyPassword
		case rfcOctetString:
			why = whyBinary
		default:
			continue
		}
		for _, name := range attributeTypeNames(d) {
			if why == whyBinary && notSecretBinary.MatchString(name) {
				continue
			}
			out[name] = FieldClass{Class: "credential", Why: why}
		}
	}
	return out
}

// attributeTypeNames returns the lower-case names of an attribute type definition.
func attributeTypeNames(def string) []string {
	m := typeNames.FindStringSubmatch(def)
	if m == nil {
		return nil
	}
	if m[1] != "" {
		return []string{strings.ToLower(m[1])}
	}
	var out []string
	for _, n := range strings.Fields(m[2]) {
		if n = strings.ToLower(strings.Trim(n, "'")); n != "" {
			out = append(out, n)
		}
	}
	return out
}
