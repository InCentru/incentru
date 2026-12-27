// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package demo holds the sample systems `incentru demo` starts for Example Org, a company with
// invented people: an LDAP directory, a helpdesk HTTP API and a WordPress website with a
// WooCommerce shop, all held in memory.
package demo

import (
	"strings"
	"time"
)

// BaseDN is the demo directory's naming context.
const BaseDN = "dc=example,dc=org"

// AdminDN is the account the demo connection binds as.
const AdminDN = "cn=admin," + BaseDN

// PeopleDN is where the people are.
const PeopleDN = "ou=people," + BaseDN

type person struct {
	uid, given, family, title, department, manager, phone, note string
}

// people are Example Org's staff. Three have no manager: the chief executive, a new starter and
// a contractor, so "who has no manager?" has an answer worth checking.
var people = []person{
	{"lena.hartmann", "Lena", "Hartmann", "Chief Executive", "Management", "", "+1 555 0100", ""},
	{"omar.haddad", "Omar", "Haddad", "Head of Engineering", "Engineering", "lena.hartmann", "+1 555 0101", ""},
	{"priya.nair", "Priya", "Nair", "Head of Sales", "Sales", "lena.hartmann", "+1 555 0102", ""},
	{"sofia.lindqvist", "Sofia", "Lindqvist", "People Lead", "People", "lena.hartmann", "+1 555 0103", ""},
	{"tomas.rivera", "Tomas", "Rivera", "Software Engineer", "Engineering", "omar.haddad", "+1 555 0110", ""},
	{"mei.chen", "Mei", "Chen", "Software Engineer", "Engineering", "omar.haddad", "+1 555 0111", ""},
	{"jonas.berg", "Jonas", "Berg", "Software Engineer", "Engineering", "", "+1 555 0112", "Started this week"},
	{"hana.sato", "Hana", "Sato", "Support Engineer", "Engineering", "omar.haddad", "+1 555 0113", ""},
	{"amara.okafor", "Amara", "Okafor", "Account Executive", "Sales", "priya.nair", "+1 555 0120", ""},
	{"felix.novak", "Felix", "Novak", "Account Executive", "Sales", "priya.nair", "+1 555 0121", ""},
	{"daniel.mensah", "Daniel", "Mensah", "Support Specialist", "Sales", "", "+1 555 0122", "Contractor"},
	{"ines.duarte", "Ines", "Duarte", "Recruiter", "People", "sofia.lindqvist", "+1 555 0130", ""},
}

// lockedOut typed a wrong password too many times on a new phone, so there is an account to unlock.
const lockedOut = "priya.nair"

// DirectoryDescription says what the directory offers, for the demo connection's description.
const DirectoryDescription = `Example Org's staff directory (LDAP), base ` + BaseDN + `.
People are inetOrgPerson entries under ` + PeopleDN + ` with the attributes uid, cn,
givenName, sn, displayName, mail, title, departmentNumber (the department's name, such as
Engineering), manager (the DN of the person's manager; absent when they have none),
telephoneNumber and description. Departments are also groups under ou=groups,` + BaseDN + `;
administrators is the group with administrator rights.
People without a manager: (&(objectClass=inetOrgPerson)(!(manager=*))).
People in a department: (&(objectClass=inetOrgPerson)(departmentNumber=Engineering)).`

// Email is the address of the person with uid.
func Email(uid string) string { return uid + "@example.org" }

func personDN(uid string) string { return "uid=" + uid + "," + PeopleDN }

// NewDirectory returns the demo directory, filled with Example Org, whose administrator binds
// with password.
func NewDirectory(password string) *Directory {
	d := &Directory{BindDN: AdminDN, Password: password}
	d.Add(BaseDN, "objectClass", "top", "objectClass", "dcObject", "objectClass", "organization",
		"dc", "example", "o", "Example Org")
	d.Add(AdminDN, "objectClass", "organizationalRole", "cn", "admin")
	d.Add(PeopleDN, "objectClass", "organizationalUnit", "ou", "people")
	d.Add("ou=groups,"+BaseDN, "objectClass", "organizationalUnit", "ou", "groups")
	departments := map[string][]string{}
	var order []string
	for _, p := range people {
		attrs := []string{"objectClass", "top", "objectClass", "person", "objectClass", "organizationalPerson",
			"objectClass", "inetOrgPerson", "uid", p.uid, "cn", p.given + " " + p.family, "givenName", p.given,
			"sn", p.family, "displayName", p.given + " " + p.family, "mail", Email(p.uid), "title", p.title,
			"departmentNumber", p.department, "telephoneNumber", p.phone}
		if p.manager != "" {
			attrs = append(attrs, "manager", personDN(p.manager))
		}
		if p.note != "" {
			attrs = append(attrs, "description", p.note)
		}
		if p.uid == lockedOut {
			attrs = append(attrs, "pwdAccountLockedTime", time.Now().Add(-20*time.Minute).UTC().Format("20060102150405Z"))
		}
		d.Add(personDN(p.uid), attrs...)
		if _, ok := departments[p.department]; !ok {
			order = append(order, p.department)
		}
		departments[p.department] = append(departments[p.department], personDN(p.uid))
	}
	for _, dep := range order {
		attrs := []string{"objectClass", "top", "objectClass", "groupOfNames", "cn", strings.ToLower(dep)}
		for _, m := range departments[dep] {
			attrs = append(attrs, "member", m)
		}
		d.Add("cn="+strings.ToLower(dep)+",ou=groups,"+BaseDN, attrs...)
	}
	d.Add("cn=administrators,ou=groups,"+BaseDN, "objectClass", "top", "objectClass", "groupOfNames",
		"cn", "administrators", "member", personDN("omar.haddad"))
	return d
}
