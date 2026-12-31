package connector

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/go-ldap/ldap/v3"
)

// Active Directory refuses some values with errors nobody can read ("00000057: LdapErr:
// DSID-0C090D8A ..."). These are AD's own system limits, the same in every directory, so the
// connector checks them first and says plainly what is wrong.

// adMaxLen is the longest value AD accepts for an attribute (its schema rangeUpper), in characters.
var adMaxLen = map[string]int{
	"cn":                         64,
	"ou":                         64,
	"givenname":                  64,
	"sn":                         64,
	"initials":                   6,
	"displayname":                256,
	"description":                1024,
	"mail":                       256,
	"title":                      128,
	"department":                 64,
	"company":                    64,
	"physicaldeliveryofficename": 128,
	"telephonenumber":            64,
	"userprincipalname":          1024,
	"samaccountname":             256,
}

// adSAMForbidden are the characters sAMAccountName may not contain.
const adSAMForbidden = `"/\[]:;|=,+*?<>`

// adPrecheck finds values Active Directory will refuse, without contacting it. It returns one
// plain sentence per problem; nothing for other directories.
func adPrecheck(call Call) []string {
	if !isAD(call.Connection) {
		return nil
	}
	in := call.Input
	switch call.Action {
	case "add":
		classes, _ := strings_(in["object_class"])
		attrs, _ := in["attributes"].(map[string]any)
		return adProblems(str(in["dn"]), classes, attrs)
	case "modify":
		changes, _ := in["changes"].(map[string]any)
		attrs := map[string]any{}
		for name, c := range changes {
			if spec, _ := c.(map[string]any); spec != nil && str(spec["op"]) != "delete" {
				attrs[name] = spec["values"]
			}
		}
		return adProblems("", nil, attrs)
	case "clone":
		overrides, _ := in["overrides"].(map[string]any)
		return adProblems(str(in["new_dn"]), nil, overrides)
	case "create_person":
		p, err := personInput(call.Connection, in)
		if err != nil {
			return nil // the action reports it itself
		}
		attrs := map[string]any{"givenName": p.first, "sn": p.last, "sAMAccountName": p.login, "mail": p.email}
		return adProblems("CN="+ldap.EscapeDN(p.name), []string{"user"}, attrs)
	case "create_group":
		name, err := newName(in, "name")
		if err != nil {
			return nil // the action reports it itself
		}
		return adProblems("CN="+ldap.EscapeDN(name), []string{"group"}, map[string]any{"sAMAccountName": name, "description": in["description"]})
	case "create_folder", "rename_folder":
		name, _ := newName(in, "name")
		return adProblems("", nil, map[string]any{"ou": name, "description": in["description"]})
	}
	return nil
}

// adProblems checks a new entry's DN and attribute values. classes may be nil when unknown; the
// 20-character logon name limit is then checked only once the entry's class is known.
func adProblems(dn string, classes []string, attrs map[string]any) []string {
	var out []string
	if name, val, ok := strings.Cut(rdnOf(strings.TrimSpace(dn)), "="); ok &&
		strings.EqualFold(strings.TrimSpace(name), "cn") {
		if n := utf8.RuneCountInString(strings.TrimSpace(val)); n > adMaxLen["cn"] {
			out = append(out, fmt.Sprintf("Active Directory allows at most %d characters in the "+
				"name (CN) of an entry; the DN %q has %d.", adMaxLen["cn"], dn, n))
		}
	}
	has := func(c string) bool {
		return slices.ContainsFunc(classes, func(x string) bool { return strings.EqualFold(x, c) })
	}
	samMax := adMaxLen["samaccountname"]
	switch {
	case has("computer"):
		samMax = 16 // 15 characters and the trailing $
	case has("user") || has("inetOrgPerson") || has("person"):
		samMax = 20
	}
	for _, name := range sortedKeys(attrs) {
		vals, ok := strings_(attrs[name])
		if !ok {
			continue // the action reports the wrong shape itself
		}
		key := strings.ToLower(name)
		for _, v := range vals {
			n := utf8.RuneCountInString(v)
			if key == "samaccountname" {
				out = append(out, samProblems(v, samMax, has("computer"))...)
				continue
			}
			if limit, ok := adMaxLen[key]; ok && n > limit {
				out = append(out, fmt.Sprintf("Active Directory allows at most %d characters in %s; "+
					"%q has %d.", limit, name, v, n))
			}
		}
	}
	return out
}

func samProblems(v string, limit int, computer bool) []string {
	var out []string
	if n := utf8.RuneCountInString(v); n > limit {
		what := "sAMAccountName (the pre-Windows 2000 logon name)"
		switch {
		case computer:
			what += " of a computer, counting the trailing $"
		case limit == 20:
			what += " of a user"
		}
		out = append(out, fmt.Sprintf("Active Directory allows at most %d characters in %s; %q has %d. "+
			"Shorten it.", limit, what, v, n))
	}
	var bad []string
	for _, r := range v {
		if r < 0x20 || strings.ContainsRune(adSAMForbidden, r) {
			s := string(r)
			if r < 0x20 {
				s = fmt.Sprintf("U+%04X", r)
			}
			if !slices.Contains(bad, s) {
				bad = append(bad, s)
			}
		}
	}
	if len(bad) > 0 {
		out = append(out, fmt.Sprintf("sAMAccountName %q contains %s, which Active Directory does not "+
			"allow (not allowed: %s).", v, strings.Join(bad, " "), strings.Join(strings.Split(adSAMForbidden, ""), " ")))
	}
	if strings.HasSuffix(v, ".") || (v != "" && strings.Trim(v, ". ") == "") {
		out = append(out, fmt.Sprintf("sAMAccountName %q cannot end with a period or be only spaces "+
			"and periods in Active Directory.", v))
	}
	return out
}

// adRefusal turns the precheck's problems into the error a run returns.
func adRefusal(problems []string) error {
	if len(problems) == 0 {
		return nil
	}
	return invalidf("%s", strings.Join(problems, " "))
}

// adCloneProblems checks a clone's overrides once the source's classes are known; adPrecheck
// covered the rest.
func adCloneProblems(conn map[string]any, classes []string, overrides map[string]any) []string {
	if !isAD(conn) || len(classes) == 0 {
		return nil
	}
	var out []string
	for _, p := range adProblems("", classes, overrides) {
		if !slices.Contains(adProblems("", nil, overrides), p) {
			out = append(out, p)
		}
	}
	return out
}
