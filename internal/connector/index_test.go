// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
)

func TestBundledIndexSectionsCompile(t *testing.T) {
	for _, key := range []string{"ldap", "scim"} {
		m := builtinModule(key)
		if m == nil || m.Index == nil || len(m.Index.Kinds) != 2 {
			t.Fatalf("%s: no index section", key)
		}
		if err := CheckIndex(m.Index); err != nil {
			t.Errorf("%s: %v", key, err)
		}
	}
}

func TestListIndexMapsRowsPageByPage(t *testing.T) {
	l := &builtinModule("scim").Index.Kinds[0]
	pages := map[string]map[string]any{
		"": {"users": []any{map[string]any{"user_id": "u1", "user_name": "ada", "display_name": "Ada Example",
			"email": "ada@example.org", "emails": []any{"ada@example.org"}, "active": true, "groups": []any{"Finance"}}},
			"next_start_index": 2.0},
		"2": {"users": []any{map[string]any{"user_id": "u2", "user_name": "bo", "display_name": "Bo Example",
			"email": "bo@example.org", "active": false}}},
	}
	var calls int
	read := func(_ context.Context, action string, in map[string]any) (map[string]any, error) {
		calls++
		if action != "list_users" || in["count"] != float64(200) {
			t.Fatalf("read %s %v", action, in)
		}
		return pages[indexText(in["start_index"])], nil
	}
	var rows []map[string]any
	_, err := ListIndex(context.Background(), l, map[string]any{"base_url": "https://scim.example.org"}, time.Time{}, read,
		func(page []IndexRow) bool {
			for _, r := range page {
				rows = append(rows, r.Fields)
			}
			return true
		})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || len(rows) != 2 {
		t.Fatalf("calls %d, rows %v", calls, rows)
	}
	if rows[0]["email"] != "ada@example.org" || rows[0]["login"] != "ada" || rows[0]["off"] != false || rows[1]["off"] != true {
		t.Fatalf("rows: %v", rows)
	}
}

func TestLDAPIndexReadsActiveDirectoryFlags(t *testing.T) {
	l := &builtinModule("ldap").Index.Kinds[0]
	row := map[string]any{"dn": "CN=Ada,DC=example,DC=org", "attributes": map[string]any{
		"displayName": []any{"Ada Example"}, "mail": []any{"ada@example.org"}, "sAMAccountName": []any{"ada"},
		"userAccountControl": []any{"514"}, "department": []any{"Finance"}, "adminCount": []any{"1"}, "lastLogonTimestamp": []any{"133800000000000000"}}}
	r, err := MapIndexRow(l, map[string]any{"directory_type": "active_directory"}, row)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Facts) != 1 || r.Facts[0].Label != "Department" || r.Facts[0].Text != "Finance" {
		t.Fatalf("facts: %+v", r.Facts)
	}
	got := r.Fields
	if got["off"] != true || got["admin"] != true || got["login"] != "ada" || got["last_sign_in"] != float64(1735526400) {
		t.Fatalf("got %v", got)
	}
}

func TestListIndexPagesThroughAnEmptyPage(t *testing.T) {
	k := &contract.IndexKind{Kind: "issue", Label: "Issues", Action: "list", Rows: "out.rows",
		Fields: map[string]string{"id": "row.id", "title": "row.id"},
		Next:   &contract.IndexNext{Input: "page", Value: "has(out.next) ? out.next : null"}}
	pages := map[string]map[string]any{
		"":  {"rows": []any{map[string]any{"id": "1"}}, "next": "b"},
		"b": {"rows": []any{}, "next": "c"},
		"c": {"rows": []any{map[string]any{"id": "3"}}},
	}
	read := func(_ context.Context, _ string, in map[string]any) (map[string]any, error) {
		return pages[indexText(in["page"])], nil
	}
	n := 0
	_, err := ListIndex(context.Background(), k, nil, time.Time{}, read, func(page []IndexRow) bool { n += len(page); return true })
	if err != nil || n != 2 {
		t.Fatalf("rows %d, err %v", n, err)
	}
}

func TestListIndexSaysWhetherTheListWasReadWhole(t *testing.T) {
	next := &contract.IndexNext{Input: "page", Value: "get(out, 'next')"}
	for name, c := range map[string]struct {
		next    *contract.IndexNext
		partial string
		pages   map[string]map[string]any
		stop    bool
		whole   bool
	}{
		"one page":                 {nil, "", map[string]map[string]any{"": {}}, false, true},
		"one page of more":         {nil, "", map[string]map[string]any{"": {"more": true}}, false, false},
		"every page":               {next, "", map[string]map[string]any{"": {"more": true, "next": "b"}, "b": {"more": false}}, false, true},
		"more after the last page": {next, "", map[string]map[string]any{"": {"next": "b"}, "b": {"more": true}}, false, false},
		"a page that is partial":   {next, "get(out, 'cut') == true", map[string]map[string]any{"": {"next": "b", "cut": true}, "b": {}}, false, false},
		"no page that is partial":  {next, "get(out, 'cut') == true", map[string]map[string]any{"": {"next": "b"}, "b": {}}, false, true},
		"stopped":                  {nil, "", map[string]map[string]any{"": {}}, true, false},
	} {
		k := &contract.IndexKind{Kind: "issue", Label: "Issues", Action: "list", Rows: "get(out, 'rows', [])", Next: c.next, Partial: c.partial,
			Fields: map[string]string{"id": "row.id", "title": "row.id"}}
		whole, err := ListIndex(context.Background(), k, nil, time.Time{}, func(_ context.Context, _ string, in map[string]any) (map[string]any, error) {
			return c.pages[indexText(in["page"])], nil
		}, func([]IndexRow) bool { return !c.stop })
		if err != nil || whole != c.whole {
			t.Errorf("%s: whole %v, err %v", name, whole, err)
		}
	}
}

func TestDNSRecordsArePartialWhenSomeCouldNotBeRead(t *testing.T) {
	k := indexEntry(builtinModule("website"), "DNS records")
	for _, unread := range [][]string{nil, {"MX"}} {
		out := map[string]any{"records": []any{}, "sites": plain([]siteDNS{{Address: "example.org", Unread: unread}})}
		whole, err := ListIndex(context.Background(), k, nil, time.Time{},
			func(context.Context, string, map[string]any) (map[string]any, error) { return out, nil },
			func([]IndexRow) bool { return true })
		if err != nil || whole != (unread == nil) {
			t.Errorf("could not read %v: whole %v, err %v", unread, whole, err)
		}
	}
}
