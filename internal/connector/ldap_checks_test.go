// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/go-ldap/ldap/v3"
)

// fakeDirectory answers the checks' searches: base reads from entries, subtree searches from
// subtree (by filter, answered in one page), and fails filters listed in fail.
type fakeDirectory struct {
	entries map[string]map[string][]string
	subtree map[string][]string
	fail    map[string]bool
}

func (f fakeDirectory) Search(req *ldap.SearchRequest) (*ldap.SearchResult, error) {
	if f.fail[req.Filter] {
		return nil, errors.New("refused")
	}
	res := &ldap.SearchResult{}
	if req.Scope == ldap.ScopeBaseObject {
		attrs, ok := f.entries[strings.ToLower(req.BaseDN)]
		if !ok {
			return res, nil
		}
		e := &ldap.Entry{DN: req.BaseDN}
		for _, want := range req.Attributes {
			if vals, ok := attrs[want]; ok {
				e.Attributes = append(e.Attributes, &ldap.EntryAttribute{Name: want, Values: vals, ByteValues: bytesOf(vals)})
			}
		}
		res.Entries = []*ldap.Entry{e}
		return res, nil
	}
	dns := f.subtree[req.Filter]
	if req.SizeLimit > 0 && len(dns) > req.SizeLimit {
		dns = dns[:req.SizeLimit]
	}
	for _, dn := range dns {
		res.Entries = append(res.Entries, &ldap.Entry{DN: dn})
	}
	return res, nil
}

func bytesOf(vals []string) [][]byte {
	out := make([][]byte, len(vals))
	for i, v := range vals {
		out[i] = []byte(v)
	}
	return out
}

func many(n int, format string) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = format
	}
	return out
}

const (
	testBase  = "DC=corp,DC=example"
	testBind  = "CN=svc-incentru,OU=Service,DC=corp,DC=example"
	testStaff = "OU=Staff,DC=corp,DC=example"
	testAnn   = "CN=Ann Lee,OU=Staff,DC=corp,DC=example"
	testTeam  = "CN=Team,OU=Groups,DC=corp,DC=example"
)

var adConn = map[string]any{"uri": "ldaps://dc01.corp.example", "bind_dn": testBind,
	"bind_password": "a-secret-password", "directory_type": "active_directory"}

func adDirectory(userAttrs, groupAttrs, childClasses []string) fakeDirectory {
	userFilter := "(&(objectCategory=person)(objectClass=user)(!(distinguishedName=" + ldap.EscapeFilter(testBind) + ")))"
	return fakeDirectory{
		entries: map[string]map[string][]string{
			"":                         {"defaultNamingContext": {testBase}, "supportedCapabilities": {adCapability}},
			strings.ToLower(testBase):  {},
			strings.ToLower(testStaff): {"allowedChildClassesEffective": childClasses},
			strings.ToLower(testAnn):   {"allowedAttributesEffective": userAttrs},
			strings.ToLower(testTeam):  {"allowedAttributesEffective": groupAttrs},
		},
		subtree: map[string][]string{
			adCounts[0].filter: many(214, "x"),
			adCounts[1].filter: append([]string{testTeam}, many(37, "x")...),
			adCounts[2].filter: many(12, "x"),
			"(|(objectClass=organizationalUnit)(distinguishedName=" + ldap.EscapeFilter("CN=Users,"+testBase) + "))": {testStaff},
			userFilter: {testAnn},
		},
	}
}

func checkByKey(t *testing.T, checks []any, key string) map[string]any {
	t.Helper()
	for _, c := range checks {
		if m := c.(map[string]any); m["key"] == key {
			return m
		}
	}
	t.Fatalf("no %s check in %v", key, checks)
	return nil
}

func TestADChecksWithAllRights(t *testing.T) {
	dir := adDirectory([]string{"userAccountControl", "lockoutTime", "unicodePwd"}, []string{"member"}, []string{"user", "group"})
	checks, counts, capped := ldapChecks(dir, adConn)
	reach := checkByKey(t, checks, "reach")
	if reach["detail"] != "dc01.corp.example, over an encrypted connection" {
		t.Fatalf("reach: %v", reach)
	}
	if checkByKey(t, checks, "sign_in")["title"] != "Signed in as svc-incentru" {
		t.Fatalf("sign_in: %v", checks)
	}
	if c := checkByKey(t, checks, "allow.create"); c["ok"] != true || c["title"] != "Can create accounts in Staff" {
		t.Fatalf("create: %v", c)
	}
	for _, key := range []string{"allow.accounts", "allow.unlock", "allow.password", "allow.groups"} {
		if c := checkByKey(t, checks, key); c["ok"] != true || c["fix"] != nil {
			t.Fatalf("%s: %v", key, c)
		}
	}
	if counts["people"] != 214 || counts["groups"] != 38 || counts["folders"] != 12 || capped != nil {
		t.Fatalf("counts: %v %v", counts, capped)
	}
	raw, _ := json.Marshal(checks)
	if strings.Contains(string(raw), "a-secret-password") {
		t.Fatal("the bind password is in the checks")
	}
}

func TestADChecksWithoutRights(t *testing.T) {
	dir := adDirectory(nil, nil, nil)
	checks, _, _ := ldapChecks(dir, adConn)
	if c := checkByKey(t, checks, "allow.create"); c["ok"] != false || !strings.Contains(c["fix"].(string), "svc-incentru") {
		t.Fatalf("create: %v", c)
	}
	acc := checkByKey(t, checks, "allow.accounts")
	if acc["ok"] != false || acc["title"] != "Can't enable or disable accounts" ||
		acc["fix"] != `Ask whoever manages the directory to delegate "Create, delete, and manage user accounts" on Staff to svc-incentru.` {
		t.Fatalf("accounts: %v", acc)
	}
	// The security descriptor is not readable, so the password right is unknown, not refused.
	if pw := checkByKey(t, checks, "allow.password"); pw["ok"] != nil || pw["fix"] != nil {
		t.Fatalf("password: %v", pw)
	}
	if g := checkByKey(t, checks, "allow.groups"); g["ok"] != false || !strings.Contains(g["fix"].(string), "on Groups to") {
		t.Fatalf("groups: %v", g)
	}
}

func TestADPasswordRightFromTheDACL(t *testing.T) {
	dir := adDirectory(nil, nil, nil)
	bind := sidBytes(21, 1, 2, 3, 1104)
	helpdesk := sidBytes(21, 1, 2, 3, 1105)
	dir.entries[strings.ToLower(testAnn)]["nTSecurityDescriptor"] = []string{string(securityDescriptor(
		objectACE(aceAllowedObject, rightControlAccess, &guidResetPassword, helpdesk)))}
	dir.entries[strings.ToLower(testBind)] = map[string][]string{
		"objectSid": {string(bind)}, "tokenGroups": {string(helpdesk)}}
	checks, _, _ := ldapChecks(dir, adConn)
	if pw := checkByKey(t, checks, "allow.password"); pw["ok"] != true {
		t.Fatalf("password: %v", pw)
	}
}

func TestLDAPChecksOnAPlainDirectory(t *testing.T) {
	dir := fakeDirectory{
		entries: map[string]map[string][]string{"": {"namingContexts": {"dc=example,dc=org"}}},
		subtree: map[string][]string{ldapCounts[0].filter: many(countCap+5, "x"), ldapCounts[2].filter: {"x"}},
		fail:    map[string]bool{ldapCounts[1].filter: true},
	}
	conn := map[string]any{"uri": "ldap://ldap.example.org", "bind_dn": "cn=admin,dc=example,dc=org", "bind_password": "pw"}
	checks, counts, capped := ldapChecks(dir, conn)
	if checkByKey(t, checks, "reach")["detail"] != "ldap.example.org, without encryption" {
		t.Fatalf("reach: %v", checks)
	}
	for _, key := range []string{"allow.create", "allow.accounts", "allow.password", "allow.groups"} {
		if c := checkByKey(t, checks, key); c["ok"] != nil || c["detail"] == nil {
			t.Fatalf("%s: %v", key, c)
		}
	}
	if counts["people"] != countCap || len(capped) != 1 || capped[0] != "people" {
		t.Fatalf("capped count: %v %v", counts, capped)
	}
	if _, ok := counts["groups"]; ok || counts["folders"] != 1 {
		t.Fatalf("a failed count was reported: %v", counts)
	}
}

func TestAccountName(t *testing.T) {
	for in, want := range map[string]string{testBind: "svc-incentru", "svc@corp.example": "svc@corp.example", `CORP\svc`: `CORP\svc`} {
		if got := accountName(in); got != want {
			t.Errorf("accountName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestProbeTitles(t *testing.T) {
	no := probe("allow.x", boolp(false), "yes", "no", "unsure", "fix it", "a")
	unsure := probe("allow.x", nil, "yes", "no", "unsure", "fix it")
	if no["title"] != "no" || no["fix"] != "fix it" || no["actions"].([]any)[0] != "a" {
		t.Fatalf("false probe: %v", no)
	}
	if unsure["ok"] != nil || unsure["title"] != "unsure" || unsure["fix"] != nil || unsure["actions"] != nil {
		t.Fatalf("unknown probe: %v", unsure)
	}
}

func TestSomeoneIsNotAMemberOnlyWhenTheGroupSaysSo(t *testing.T) {
	filter := "(member=" + ldap.EscapeFilter(testAnn) + ")"
	for name, c := range map[string]struct {
		dir  ldapReader
		want bool
	}{
		"not a member":        {fakeDirectory{}, true},
		"still a member":      {fakeDirectory{entries: map[string]map[string][]string{strings.ToLower(testTeam): {}}}, false},
		"the read is refused": {fakeDirectory{fail: map[string]bool{filter: true}}, false},
	} {
		if got := notMember(c.dir, testTeam, "member", testAnn); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
