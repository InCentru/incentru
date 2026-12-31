// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/demo"
)

const base = "dc=example,dc=org"

// serve starts a directory with nobody but the people given, and says how to connect to it.
func serve(t *testing.T, add func(d *demo.Directory)) (*demo.Directory, map[string]any) {
	t.Helper()
	d := &demo.Directory{BindDN: "cn=admin," + base, Password: "pw"}
	d.Add(base, "objectClass", "domain")
	add(d)
	at, err := d.ListenAndServe(t.Context(), "127.0.0.1:0", make(chan error, 1))
	if err != nil {
		t.Fatal(err)
	}
	return d, map[string]any{"uri": "ldap://" + at, "bind_dn": d.BindDN, "bind_password": "pw", "base_dn": base}
}

func search(t *testing.T, conn, in map[string]any) map[string]any {
	t.Helper()
	out, err := connector.NewLDAP().Invoke(context.Background(), connector.Call{Action: "search", Input: in, Connection: conn})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func row(out map[string]any, i int) map[string]any { return out["rows"].([]any)[i].(map[string]any) }

func TestSearchGivesFactsByName(t *testing.T) {
	_, conn := serve(t, func(d *demo.Directory) {
		d.Add("uid=ann,"+base, "objectClass", "person", "uid", "ann", "authTimestamp", "20260101080000Z", "pwdChangedTime", "20250101080000Z")
		d.Add("uid=ben,"+base, "objectClass", "person", "uid", "ben")
	})
	facts := []any{"last_sign_in", "turned_off", "end_date"}

	out := search(t, conn, map[string]any{"filter": "(uid=*)", "facts": facts, "attributes": []any{"uid"}})
	ann, ben := row(out, 0), row(out, 1)
	if len(ann) != 5 || ann["uid"] != "ann" || ann["last_sign_in"] != "2026-01-01T08:00:00Z" || ann["turned_off"] != false || ann["end_date"] != nil {
		t.Errorf("ann: %v", ann)
	}
	if v, there := ben["last_sign_in"]; len(ben) != 5 || !there || v != nil || ben["turned_off"] != nil {
		t.Errorf("ben: %v", ben)
	}
	entry := out["entries"].([]any)[0].(map[string]any)
	if got := entry["facts"].(map[string]any); len(got) != 3 || got["last_sign_in"] != "2026-01-01T08:00:00Z" || len(entry["attributes"].(map[string]any)) != 1 {
		t.Errorf("entry: %v", entry)
	}
	if not := out["not_kept"].(map[string]any); len(not) != 1 || not["end_date"] != true {
		t.Errorf("not kept: %v", not)
	}

	// Without attributes it gives them all, and still no raw value a fact stands for.
	all := row(search(t, conn, map[string]any{"filter": "(uid=ann)", "facts": facts}), 0)
	if all["objectClass"] == nil || all["uid"] != "ann" || all["authTimestamp"] != nil || all["pwdChangedTime"] != nil {
		t.Errorf("all attributes: %v", all)
	}
	// An attribute asked for by name stays.
	if raw := row(search(t, conn, map[string]any{"filter": "(uid=ann)", "facts": facts, "attributes": []any{"AuthTimestamp"}}), 0); raw["authTimestamp"] != "20260101080000Z" || raw["pwdChangedTime"] != nil {
		t.Errorf("by name: %v", raw)
	}
	// Ben alone has none, and the directory still keeps the last sign-in.
	if not := search(t, conn, map[string]any{"filter": "(uid=ben)", "facts": []any{"last_sign_in"}})["not_kept"].(map[string]any); len(not) != 0 {
		t.Errorf("not kept, for ben alone: %v", not)
	}
	// Without facts the answer is as it always was.
	if out := search(t, conn, map[string]any{"filter": "(uid=ann)", "attributes": []any{"uid"}}); len(row(out, 0)) != 2 || out["not_kept"] != nil {
		t.Errorf("no facts: %v", out)
	}
	_, err := connector.NewLDAP().Invoke(context.Background(), connector.Call{Action: "search", Input: map[string]any{"filter": "(uid=ann)", "facts": []any{"LastLogonDate"}}, Connection: conn})
	if err == nil || !strings.Contains(err.Error(), "last_sign_in") {
		t.Errorf("an unknown fact: %v", err)
	}
}

func TestSearchGivesFactsOnEveryPage(t *testing.T) {
	_, conn := serve(t, func(d *demo.Directory) {
		for _, uid := range []string{"ann", "ben", "cy"} {
			d.Add("uid="+uid+","+base, "objectClass", "person", "uid", uid, "authTimestamp", "20260101080000Z")
		}
	})
	page := any("")
	for n := 0; page != nil; n++ {
		out := search(t, conn, map[string]any{"filter": "(uid=*)", "facts": []any{"last_sign_in"}, "size_limit": 1, "page": page})
		if out["count"] != 1 || row(out, 0)["last_sign_in"] != "2026-01-01T08:00:00Z" || row(out, 0)["authTimestamp"] != nil {
			t.Fatalf("page %d: %v", n, out)
		}
		if page = out["next"]; page == nil && n != 2 {
			t.Fatalf("%d pages", n+1)
		}
	}
}

func TestADirectoryThatKeepsNoLastSignIn(t *testing.T) {
	_, conn := serve(t, func(d *demo.Directory) {
		d.Add("uid=ann,"+base, "objectClass", "person", "uid", "ann", "pwdChangedTime", "20250101080000Z")
	})
	out := search(t, conn, map[string]any{"filter": "(uid=*)", "facts": []any{"last_sign_in", "turned_off"}})
	if row(out, 0)["last_sign_in"] != nil || fmt.Sprint(out["not_kept"]) != "map[last_sign_in:true]" {
		t.Errorf("got %v", out)
	}
	_, ipa := serve(t, func(d *demo.Directory) {
		d.Add("uid=ann,"+base, "objectClass", "person", "uid", "ann", "krbPrincipalName", "ann@EXAMPLE.ORG", "krbLastSuccessfulAuth", "20200101080000Z", "lastLoginTime", "20200101080000Z")
	})
	out = search(t, ipa, map[string]any{"filter": "(uid=*)", "facts": []any{"last_sign_in", "turned_off"}})
	if row(out, 0)["last_sign_in"] != nil || fmt.Sprint(out["not_kept"]) != "map[last_sign_in:true]" {
		t.Errorf("FreeIPA: %v", out)
	}
	about, err := connector.NewLDAP().Discover(context.Background(), ipa)
	if f := about["facts"].(map[string]any)["last_sign_in"].(map[string]any); err != nil || f["is_kept"] != false || !strings.Contains(f["why_not"].(string), "each server") {
		t.Errorf("FreeIPA: %v, %v", f, err)
	}
}

func TestDiscoverSaysWhichFactsADirectoryKeeps(t *testing.T) {
	_, conn := serve(t, func(d *demo.Directory) {
		d.Add("uid=ann,"+base, "objectClass", "person", "uid", "ann", "cn", "Ann Example", "badgeNumber", "4711", "userPassword", "secret-1",
			"authTimestamp", "20260101080000Z", "pwdChangedTime", "20250101080000Z")
	})
	out, err := connector.NewLDAP().Discover(context.Background(), conn)
	if err != nil {
		t.Fatal(err)
	}
	facts := out["facts"].(map[string]any)
	signIn, end := facts["last_sign_in"].(map[string]any), facts["end_date"].(map[string]any)
	if len(facts) != 8 || signIn["is_kept"] != true || fmt.Sprint(signIn["read_from"]) != "map[authTimestamp:true]" || signIn["how_exact"] == nil {
		t.Errorf("last sign-in: %v", signIn)
	}
	if end["is_kept"] != false || !strings.HasPrefix(end["why_not"].(string), "This directory does not keep an account's end date") {
		t.Errorf("end date: %v", end)
	}
	if fmt.Sprint(out["attributes_in_use"]) != "map[authTimestamp:true badgeNumber:true cn:true objectClass:true pwdChangedTime:true uid:true]" {
		t.Errorf("attributes: %v", out["attributes_in_use"])
	}
	raw, _ := json.Marshal(out)
	for _, value := range []string{"Ann", "4711", "20260101", "secret"} {
		if strings.Contains(string(raw), value) {
			t.Errorf("discover gives the value %q: %s", value, raw)
		}
	}
}

func TestLDAPAccountLockUsesTheDirectoryAttribute(t *testing.T) {
	for _, tt := range []struct {
		name, marker, value, attribute, locked string
	}{
		{"389 Directory Server", "nsuniqueid", "a-b", "nsAccountLock", "true"},
		{"FreeIPA", "nsUniqueId", "a-b", "nsAccountLock", "true"},
		{"OpenLDAP", "pwdChangedTime", "20260101080000Z", "pwdAccountLockedTime", "000001010000Z"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dn := "uid=ann," + base
			_, conn := serve(t, func(d *demo.Directory) {
				class := "person"
				if tt.name == "FreeIPA" {
					class = "ipaObject"
				}
				d.Add(dn, "objectClass", class, "uid", "ann", tt.marker, tt.value)
			})
			for _, action := range []string{"disable", "enable", "enable", "disable"} {
				out, err := connector.NewLDAP().Invoke(t.Context(), connector.Call{
					Action: action, Connection: conn, Input: map[string]any{"dn": dn},
				})
				enabled := action == "enable"
				if err != nil || out["enabled"] != enabled {
					t.Fatalf("%s: %v, %v", action, out, err)
				}
				got := row(search(t, conn, map[string]any{
					"filter": "(uid=ann)", "facts": []any{"turned_off"},
					"attributes": []any{"nsAccountLock", "pwdAccountLockedTime"},
				}), 0)
				var lock any
				if !enabled {
					lock = tt.locked
				}
				if got["turned_off"] != !enabled || got[tt.attribute] != lock {
					t.Fatalf("%s: %v", action, got)
				}
			}
		})
	}
}

func TestLDAPUnlockByDirectory(t *testing.T) {
	for _, tt := range []struct {
		name     string
		attrs    []string
		kerberos bool
	}{
		{"389", []string{"nsUniqueId", "a-b", "accountUnlockTime", "19700101000000Z", "passwordRetryCount", "5"}, false},
		{"389 retry count only", []string{"nsUniqueId", "a-b", "passwordRetryCount", "1"}, false},
		{"OpenLDAP", []string{"pwdAccountLockedTime", "20261229110000Z"}, false},
		{"FreeIPA", []string{"nsUniqueId", "a-b", "ipaUniqueID", "abc", "krbLoginFailedCount", "6"}, true},
		{"FreeIPA with the lock of 389", []string{"nsUniqueId", "a-b", "objectClass", "krbPrincipalAux", "accountUnlockTime", "19700101000000Z"}, true},
		{"Kerberos on OpenLDAP", []string{"krbLoginFailedCount", "5", "pwdAccountLockedTime", "20261229110000Z"}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dn := "uid=ann," + base
			_, conn := serve(t, func(d *demo.Directory) {
				d.Add(dn, append([]string{"uid", "ann", "objectClass", "person", "nsAccountLock", "true"}, tt.attrs...)...)
			})
			for range 2 {
				out, err := connector.NewLDAP().Invoke(t.Context(), connector.Call{
					Action: "unlock", Connection: conn, Input: map[string]any{"dn": dn},
				})
				if err != nil || out["ok"] != true {
					t.Fatalf("unlock: %v, %v", out, err)
				}
			}
			got := row(search(t, conn, map[string]any{"filter": "(uid=ann)", "attributes": []any{
				"accountUnlockTime", "passwordRetryCount", "pwdAccountLockedTime", "nsAccountLock", "krbLoginFailedCount", "krbLastAdminUnlock",
			}}), 0)
			if got["accountUnlockTime"] != nil || got["passwordRetryCount"] != nil || got["pwdAccountLockedTime"] != nil {
				t.Errorf("still locked: %v", got)
			}
			if got["nsAccountLock"] != "true" {
				t.Errorf("unlocking turned the account on: %v", got)
			}
			if tt.kerberos != (got["krbLoginFailedCount"] == "0") || tt.kerberos != (got["krbLastAdminUnlock"] != nil) {
				t.Errorf("Kerberos attributes: %v", got)
			}
		})
	}
}
