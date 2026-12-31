// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/go-ldap/ldap/v3"
)

func TestFactsAreTheSameInEveryTypeOfDirectory(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	const (
		lastLogon = "134111520000000000" // 2025-12-25T16:00:00Z
		earlier   = "133801632000000000" // 2025-01-01T00:00:00Z
		never     = "9223372036854775807"
	)
	type facts map[string]any
	for _, c := range []struct {
		name string
		raw  map[string]string
		want facts // the facts that are known
	}{
		{"an entry that says nothing", map[string]string{"cn": "Ann"}, facts{}},

		{"Active Directory", map[string]string{"userAccountControl": "512", "lastLogonTimestamp": lastLogon, "pwdLastSet": earlier,
			"accountExpires": lastLogon, "whenCreated": "20200102030405.0Z", "msDS-User-Account-Control-Computed": "0"},
			facts{"last_sign_in": "2025-12-25T16:00:00Z", "turned_off": false, "locked_out": false, "pw_changed": "2025-01-01T00:00:00Z",
				"pw_must_change": false, "end_date": "2025-12-25T16:00:00Z", "created_at": "2020-01-02T03:04:05Z"}},
		{"Active Directory: this server saw a newer sign-in", map[string]string{"userAccountControl": "512", "lastLogonTimestamp": earlier, "lastLogon": lastLogon},
			facts{"last_sign_in": "2025-12-25T16:00:00Z", "turned_off": false, "locked_out": false}},
		{"Active Directory: this server saw an older sign-in", map[string]string{"userAccountControl": "512", "lastLogonTimestamp": lastLogon, "lastLogon": earlier},
			facts{"last_sign_in": "2025-12-25T16:00:00Z", "turned_off": false, "locked_out": false}},
		{"Active Directory: only this server's sign-in is known", map[string]string{"userAccountControl": "512", "lastLogon": earlier},
			facts{"turned_off": false, "locked_out": false}},
		{"Active Directory: never signed in, no end, off, password must change", map[string]string{"userAccountControl": "514", "lastLogonTimestamp": "0",
			"lastLogon": "0", "pwdLastSet": "0", "accountExpires": never, "lockoutTime": "0"},
			facts{"turned_off": true, "locked_out": false, "pw_must_change": true}},
		{"Active Directory: an end date of 0 is none", map[string]string{"userAccountControl": "512", "accountExpires": "0"},
			facts{"turned_off": false, "locked_out": false}},
		{"Active Directory: a password that never runs out", map[string]string{"userAccountControl": "66048", "pwdLastSet": "0"},
			facts{"turned_off": false, "locked_out": false}},
		{"Active Directory: a lock that may have run out", map[string]string{"userAccountControl": "512", "lockoutTime": lastLogon},
			facts{"turned_off": false}},
		{"Active Directory: locked, and the password is too old", map[string]string{"userAccountControl": "512", "lockoutTime": lastLogon,
			"msDS-User-Account-Control-Computed": "8388624"},
			facts{"turned_off": false, "locked_out": true, "pw_must_change": true}},
		{"Active Directory: the flags may not be read", map[string]string{"lastLogonTimestamp": lastLogon, "pwdLastSet": "0"},
			facts{"last_sign_in": "2025-12-25T16:00:00Z"}},
		{"Active Directory: values nobody can read", map[string]string{"userAccountControl": "x", "lastLogonTimestamp": "soon", "pwdLastSet": "-5", "whenCreated": "20201301000000Z"},
			facts{}},
		{"Active Directory: Unix attributes don't count", map[string]string{"userAccountControl": "512", "lastLogonTimestamp": "0", "shadowLastChange": "100", "shadowExpire": "100"},
			facts{"turned_off": false, "locked_out": false}},

		{"OpenLDAP", map[string]string{"pwdChangedTime": "20260101080000Z", "authTimestamp": "20260301080000Z", "createTimestamp": "20200101080000Z", "pwdEndTime": "20270101000000Z"},
			facts{"last_sign_in": "2026-03-01T08:00:00Z", "turned_off": false, "locked_out": false, "pw_changed": "2026-01-01T08:00:00Z",
				"pw_must_change": false, "end_date": "2027-01-01T00:00:00Z", "created_at": "2020-01-01T08:00:00Z"}},
		{"OpenLDAP: both sign-in attributes, the newer counts", map[string]string{"pwdLastSuccess": "20260701080000.123456Z", "authTimestamp": "20210301080000Z"},
			facts{"last_sign_in": "2026-07-01T08:00:00Z"}},
		{"OpenLDAP: locked with no end is turned off", map[string]string{"pwdAccountLockedTime": "000001010000Z", "pwdReset": "TRUE"},
			facts{"turned_off": true, "locked_out": false, "pw_must_change": true}},
		{"OpenLDAP: locked for a while", map[string]string{"pwdAccountLockedTime": "20261229110000Z"},
			facts{"turned_off": false, "locked_out": true}},

		{"389 Directory Server", map[string]string{"nsUniqueId": "a-b", "lastLoginTime": "20260301080000Z", "pwdUpdateTime": "20260101080000Z"},
			facts{"last_sign_in": "2026-03-01T08:00:00Z", "turned_off": false, "locked_out": false, "pw_changed": "2026-01-01T08:00:00Z"}},
		{"389 Directory Server: off and locked", map[string]string{"nsUniqueId": "a-b", "nsAccountLock": "true", "accountUnlockTime": "20261229130000Z", "passwordExpirationTime": "20270101000000Z"},
			facts{"turned_off": true, "locked_out": true, "pw_must_change": false, "pw_ends": "2027-01-01T00:00:00Z"}},
		{"389 Directory Server: a lock that has run out", map[string]string{"nsUniqueId": "a-b", "accountUnlockTime": "20261229110000Z", "passwordExpirationTime": "19700101000000Z"},
			facts{"turned_off": false, "locked_out": false, "pw_must_change": true}},
		{"389 Directory Server: locked until an administrator unlocks", map[string]string{"nsUniqueId": "a-b", "accountUnlockTime": "19700101000000Z"},
			facts{"turned_off": false, "locked_out": true}},

		{"FreeIPA: an old sign-in on one server says nothing", map[string]string{"nsUniqueId": "a-b", "krbPrincipalName": "ann@EXAMPLE.ORG", "krbLastSuccessfulAuth": "20200101080000Z",
			"lastLoginTime": "20200101080000Z", "accountUnlockTime": "19700101000000Z", "krbLastPwdChange": "20260101080000Z", "krbPasswordExpiration": "20260401080000Z", "krbPrincipalExpiration": "20270101000000Z"},
			facts{"turned_off": false, "pw_changed": "2026-01-01T08:00:00Z", "pw_must_change": true, "pw_ends": "2026-04-01T08:00:00Z", "end_date": "2027-01-01T00:00:00Z"}},
		{"FreeIPA: known by its kind of entry", map[string]string{"nsUniqueId": "a-b", "objectClass": "ipaObject", "lastLoginTime": "20200101080000Z", "nsAccountLock": "TRUE"},
			facts{"turned_off": true}},

		{"a plain directory", map[string]string{"shadowLastChange": "20000", "shadowExpire": "20454", "createTimestamp": "202001010800+0200"},
			facts{"pw_changed": "2024-10-04T00:00:00Z", "end_date": "2026-01-01T00:00:00Z", "created_at": "2020-01-01T06:00:00Z"}},
		{"a plain directory: how long a password lasts", map[string]string{"shadowLastChange": "20000", "shadowMax": "90"},
			facts{"pw_changed": "2024-10-04T00:00:00Z", "pw_ends": "2025-01-02T00:00:00Z"}},
		{"a plain directory: a password with no end", map[string]string{"shadowLastChange": "20000", "shadowMax": "99999"},
			facts{"pw_changed": "2024-10-04T00:00:00Z"}},
		{"OpenLDAP: the policy says how long a password lasts", map[string]string{"pwdChangedTime": "20260101080000Z", "pwdMaxAge": "864000"},
			facts{"turned_off": false, "locked_out": false, "pw_must_change": false, "pw_changed": "2026-01-01T08:00:00Z", "pw_ends": "2026-01-11T08:00:00Z"}},
		{"Active Directory: when the password ends", map[string]string{"userAccountControl": "512", "msDS-UserPasswordExpiryTimeComputed": lastLogon},
			facts{"turned_off": false, "locked_out": false, "pw_ends": "2025-12-25T16:00:00Z"}},
		{"Active Directory: a password that never ends", map[string]string{"userAccountControl": "512", "msDS-UserPasswordExpiryTimeComputed": never},
			facts{"turned_off": false, "locked_out": false}},
		{"a plain directory: no days", map[string]string{"shadowLastChange": "0", "shadowExpire": "-1", "authTimestamp": "19700101000000Z"}, facts{}},
		{"times with no zone and dates that don't exist", map[string]string{"authTimestamp": "20260101080000", "pwdLastSuccess": "20260230080000Z", "createTimestamp": "2020-01-01"}, facts{}},
	} {
		raw := map[string][]string{}
		for k, v := range c.raw {
			raw[k] = []string{v}
		}
		got := factsOf(ldap.NewEntry("uid=ann", raw), now)
		if names := slices.Sorted(maps.Keys(got)); len(names) != len(ldapFacts) {
			t.Errorf("%s: gives %v", c.name, names)
		}
		for _, f := range ldapFactNames() {
			if got[f] != c.want[f] {
				t.Errorf("%s: %s is %v, want %v", c.name, f, got[f], c.want[f])
			}
		}
	}
}

func TestTheModuleNamesEveryFact(t *testing.T) {
	a := builtinModule("ldap").Actions["search"]
	items, _ := a.InputProperty("facts")["items"].(map[string]any)
	enum, _ := strings_(items["enum"])
	if !slices.Equal(enum, ldapFactNames()) {
		t.Errorf("the input takes %v, the table has %v", enum, ldapFactNames())
	}
	labels, _ := a.InputProperty("facts")["x-options"].(map[string]any)
	for _, f := range ldapFacts {
		if labels[f.name] != f.title {
			t.Errorf("%s is %q in the module and %q in the table", f.name, labels[f.name], f.title)
		}
	}
}
