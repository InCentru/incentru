// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/demo"
	"github.com/InCentru/incentru/internal/i18n"
)

const staffDN = "ou=staff," + demo.BaseDN

// photo is a picture of 6 KB.
var photo = "\xff\xd8\xff\xe0" + strings.Repeat("\x9c\x01", 3070)

// staffDirectory serves a directory of n invented people, every twentieth with
// a photo, and returns ops with the connection "staff" to it.
func staffDirectory(t *testing.T, n int, password string) *nodeOps {
	t.Helper()
	d := demo.NewDirectory("right")
	d.Add(staffDN, "objectClass", "organizationalUnit", "ou", "staff")
	for i := range n {
		attrs := []string{"objectClass", "inetOrgPerson", "cn", fmt.Sprintf("Person %d", i), "sn", "Example",
			"mail", fmt.Sprintf("p%d@example.org", i), "uid", fmt.Sprintf("p%d", i)}
		if i%20 == 3 {
			attrs = append(attrs, "jpegPhoto", photo)
		}
		d.Add(fmt.Sprintf("uid=p%d,%s", i, staffDN), attrs...)
	}
	address, err := d.ListenAndServe(t.Context(), "127.0.0.1:0", make(chan error, 1))
	if err != nil {
		t.Fatal(err)
	}
	return directoryAt(t, address, password)
}

func directoryAt(t *testing.T, address, password string) *nodeOps {
	t.Helper()
	ops := testOps(t, nil)
	if _, err := ops.SaveConnection(t.Context(), client.ConnectionEdit{New: true, Name: "staff", Connector: "ldap",
		Set:     map[string]any{"uri": "ldap://" + address, "bind_dn": demo.AdminDN, "base_dn": staffDN, "directory_type": "openldap"},
		Secrets: map[string]string{"bind_password": password}}); err != nil {
		t.Fatal(err)
	}
	return ops
}

func TestSampleReadsAPersonOfALargeDirectory(t *testing.T) {
	ops := staffDirectory(t, 30_000, "right")
	v, err := ops.Sample(t.Context(), "staff")
	if err != nil || v.Problem != "" || !v.People || len(v.Records) != sampleFew {
		t.Fatalf("%d records, people %v, %q %q %v", len(v.Records), v.People, v.Problem, v.Details, err)
	}
	if v.TookMS >= 1000 {
		t.Errorf("it took %d ms", v.TookMS)
	}
	// The one with a photo has the most to show. It is whole, and the photo is only described.
	first := v.Records[0]
	if first["cn"] != "Person 3" || first["sn"] != "Example" || fmt.Sprint(first["jpegPhoto"]) != "map[not_text:a photo, 6 KB]" {
		t.Fatalf("first: %v", first)
	}
	p, err := ops.MaskingPreview(t.Context(), client.MaskingEdit{Level: "real", Connection: "staff", Record: first})
	if err != nil || p.Masked["cn"] != "Person 3" || p.Masked["jpegPhoto"] != nil || p.Example["jpegPhoto"] == nil {
		t.Fatalf("preview: %v %v", p.Masked, err)
	}
}

func TestSampleOfASystemWithoutPeople(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "<title>Example Org</title>") }))
	defer site.Close()
	ops := testOps(t, nil)
	if _, err := ops.SaveConnection(t.Context(), client.ConnectionEdit{New: true, Name: "site", Connector: "website",
		Set: map[string]any{"addresses": site.URL}}); err != nil {
		t.Fatal(err)
	}
	v, err := ops.Sample(t.Context(), "site")
	if err != nil || v.People || v.Problem != "" || len(v.Records) != 1 || v.Records[0]["address"] == nil {
		t.Fatalf("%+v %v", v, err)
	}
}

func TestSampleSaysWhyThereIsNoRecord(t *testing.T) {
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = silent.Close() })
	for _, c := range []struct {
		name   string
		ops    *nodeOps
		en, ro string
	}{
		{"empty", staffDirectory(t, 0, "right"), "staff has no people yet", "staff nu are încă persoane"},
		{"refused", staffDirectory(t, 1, "wrong"), "staff did not accept the sign-in", "staff nu a acceptat autentificarea"},
		{"silent", directoryAt(t, silent.Addr().String(), "right"), "staff did not answer in 1 second", "staff nu a răspuns într-o secundă"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.ops.sampleTime = time.Second
			for lang, want := range map[string]string{"en": c.en, "ro": c.ro} {
				v, err := c.ops.Sample(i18n.WithLang(context.Background(), lang), "staff")
				if err != nil || v.Problem != want || v.Advice == "" || len(v.Records) != 0 {
					t.Errorf("%s: %q %q %q %v", lang, v.Problem, v.Advice, v.Details, err)
				}
			}
		})
	}
}

func TestSampleAsksForFewer(t *testing.T) {
	whole := func(p map[string]any) map[string]any {
		p["type"] = "integer"
		return p
	}
	schema := map[string]any{"properties": map[string]any{"max": whole(map[string]any{"minimum": 10.0}), "first": whole(map[string]any{}),
		"page": whole(map[string]any{}), "fields": map[string]any{"type": "string"}, "table": map[string]any{"type": "string"}},
		"required": []any{"table"}}
	kind := &contract.IndexKind{Kind: "person", Action: "list", Rows: "out.people", Next: &contract.IndexNext{Input: "page", Value: "get(out, 'next')"},
		Input:  map[string]string{"max": "1000", "page": "1", "fields": "'name'", "table": "'people'"},
		Fields: map[string]string{"id": "row.id", "title": "row.name", "off": "row.off"}}
	few := sampleList(kind, schema, sampleFew)
	if got := fmt.Sprint(few.Input); got != "map[max:10 table:'people']" || kind.Input["max"] != "1000" {
		t.Fatalf("input: %s, and the index's own %v", got, kind.Input)
	}

	// The first page holds nobody; on the second, somebody who left comes after everybody else.
	calls := 0
	got, err := readFew(t.Context(), few, nil, connector.IndexRead(func(_ context.Context, _ string, in map[string]any) (map[string]any, error) {
		if calls++; calls == 1 {
			return map[string]any{"people": []any{}, "next": "2"}, nil
		}
		return map[string]any{"next": "3", "people": []any{
			map[string]any{"id": "1", "name": "Gone", "off": true, "phone": "1", "room": "2"},
			map[string]any{"id": "2", "name": "Here", "off": false}}}, nil
	}))
	if err != nil || calls != 2 || len(got) != 2 || got[0]["name"] != "Here" {
		t.Fatalf("%d calls: %v %v", calls, got, err)
	}
}

func TestSampleAsksForOneWhenTheAnswerIsTooLarge(t *testing.T) {
	var asked []string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := 5
		fmt.Sscan(r.URL.Query().Get("per_page"), &n)
		asked = append(asked, fmt.Sprint(n))
		time.Sleep(time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, "[")
		for i := range n {
			if i > 0 {
				fmt.Fprint(w, ",")
			}
			fmt.Fprintf(w, `{"id":"%d","username":"p%d","roles":"system_user","delete_at":0,"nickname":%q}`, i, i, strings.Repeat("long ", 200_000))
		}
		fmt.Fprint(w, "]")
	}))
	defer api.Close()
	ops := testOps(t, nil)
	if _, err := ops.SaveConnection(t.Context(), client.ConnectionEdit{New: true, Name: "staff", Connector: "mattermost",
		Set: map[string]any{"base_url": api.URL}, Secrets: map[string]string{"access_token": "example-token"}}); err != nil {
		t.Fatal(err)
	}
	v, err := ops.Sample(t.Context(), "staff")
	if err != nil || len(v.Records) != 1 {
		t.Fatalf("asked for %v: %d records, %q %q %v", asked, len(v.Records), v.Problem, v.Details, err)
	}
}
