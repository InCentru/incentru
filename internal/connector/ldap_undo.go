// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/go-ldap/ldap/v3"
)

// completeEntry refuses a partial list of members, including an unfinished range
// in Active Directory. Replacing a group with just the first range loses members.
func completeEntry(c ldapReader, dn string, attrs ...string) *ldap.Entry {
	e := readEntry(c, dn, attrs...)
	if e == nil {
		return nil
	}
	next := joinRanges(e)
	if err := readRest(c, e, next); err != nil || len(next) != 0 {
		return nil
	}
	return e
}

// movingAttrs are left out when an entry is compared. A sign-in moves some of them, and the rest
// move with every write, also when that write was undone, or differ between the servers of one
// directory. Lower case.
var movingAttrs = set("entrycsn", "modifytimestamp", "modifiersname", "whenchanged", "whencreated", "usnchanged", "usncreated",
	"dscorepropagationdata", "lastlogon", "lastlogoff", "lastlogontimestamp", "logoncount", "badpwdcount",
	"badpasswordtime", "lockouttime", "msds-lastsuccessfulinteractivelogontime",
	"msds-lastfailedinteractivelogontime", "msds-failedinteractivelogoncount",
	"msds-failedinteractivelogoncountatlastsuccessfullogon", "krblastsuccessfulauth", "krblastfailedauth",
	"krbloginfailedcount")

// entryState keeps one digest per readable attribute so an undo can name what
// differs without saving the whole entry. LDAP values have no particular order.
// Ask too for what "*" leaves out: the entry's own id, which tells it from a new
// entry with the same name, when its password was set, and its groups.
func entryState(c ldapReader, dn string) map[string]string {
	e := completeEntry(c, dn, "*", "entryUUID", "objectGUID", "nsUniqueId", "pwdChangedTime", "memberOf")
	if e == nil {
		return nil
	}
	state := map[string]string{}
	for _, a := range e.Attributes {
		if LDAPCredential(a.Name) || movingAttrs[strings.ToLower(a.Name)] {
			continue
		}
		slices.SortFunc(a.ByteValues, bytes.Compare)
		raw, _ := json.Marshal(a.ByteValues)
		state[strings.ToLower(a.Name)] = fmt.Sprintf("%x", sha256.Sum256(raw))[:32]
	}
	if state["objectclass"] == "" {
		return nil
	}
	return state
}

// stateText writes a state as one text, "cn=1f...,mail=a0...". As one text it is hidden as a
// whole; under the names of the attributes each digest would pass for that attribute's value.
func stateText(state map[string]string) string {
	parts := make([]string, 0, len(state))
	for k, v := range state {
		parts = append(parts, k+"="+v)
	}
	slices.Sort(parts)
	return strings.Join(parts, ",")
}

func parseState(text string) (map[string]string, error) {
	state := map[string]string{}
	for part := range strings.SplitSeq(text, ",") {
		k, v, ok := strings.Cut(part, "=")
		if !ok || k == "" || v == "" {
			return nil, invalidf("the entry's state after the change is required, as the change gave it in 'after'")
		}
		state[k] = v
	}
	return state, nil
}

// Without after the task cannot build an undo. A failed read must never turn
// a successful write into a failure or allow an unconditional delete.
func recordEntry(c ldapReader, dn string, out map[string]any) {
	if state := entryState(c, dn); state != nil {
		out["after"] = stateText(state)
	}
}

// openForUndo checks the entry on the connection that will write it.
func (l LDAP) openForUndo(ctx context.Context, conn map[string]any, dn string, expected any) (*ldap.Conn, error) {
	want, err := parseState(str(expected))
	if err != nil {
		return nil, err
	}
	c, err := l.open(ctx, conn)
	if err != nil {
		return nil, err
	}
	if err := checkEntry(c, dn, want); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func checkEntry(c ldapReader, dn string, want map[string]string) error {
	now := entryState(c, dn)
	if now == nil {
		return &Error{Code: agentv2.ErrorCode_ERROR_CODE_CONFLICT, NoSideEffects: true,
			Message: "cannot undo the change because the entry is missing or could not be read in full"}
	}
	var different []string
	for k, v := range want {
		if now[k] != v {
			different = append(different, k)
		}
	}
	for k := range now {
		if _, ok := want[k]; !ok {
			different = append(different, k)
		}
	}
	if len(different) > 0 {
		slices.Sort(different)
		return &Error{Code: agentv2.ErrorCode_ERROR_CODE_CONFLICT, NoSideEffects: true,
			Message: "cannot undo the change because these attributes differ now", Detail: strings.Join(different, ", ")}
	}
	return nil
}

func (l LDAP) restore(ctx context.Context, conn, in map[string]any) (map[string]any, error) {
	dn, err := writeDN(conn, in, "dn")
	if err != nil {
		return nil, err
	}
	before, _ := in["before"].(map[string]any)
	if len(before) == 0 {
		return nil, invalidf("the previous attribute values are required")
	}
	req := ldap.NewModifyRequest(dn, nil)
	for _, name := range sortedKeys(before) {
		if LDAPCredential(name) {
			return nil, invalidf("password attributes cannot be restored")
		}
		switch before[name].(type) {
		case []any, []string:
		default:
			return nil, invalidf("the previous values of %q must be a list", name)
		}
		vals, _ := strings_(before[name])
		// Replace with no values removes an attribute that was absent.
		req.Replace(name, vals)
	}
	c, err := l.openForUndo(ctx, conn, dn, in["if_unchanged"])
	if err != nil {
		return nil, err
	}
	defer c.Close()
	if err := c.Modify(req); err != nil {
		return nil, ldapError("restore", err)
	}
	return map[string]any{"dn": dn, "restored": true}, nil
}
