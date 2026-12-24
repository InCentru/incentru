// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package demo

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBusySize(t *testing.T) {
	d := NewDirectory("p")
	d.AddBusy()
	dns, persons, members := map[string]bool{}, 0, 0
	for _, e := range d.entries {
		if dns[normDN(e.dn)] {
			t.Errorf("two entries are called %s", e.dn)
		}
		dns[normDN(e.dn)] = true
		if e.get("uid") != nil {
			persons++
		}
		if m := e.get("member"); m != nil && !strings.HasPrefix(e.dn, "cn=administrators,") {
			members += len(m.values)
		}
	}
	if persons != 300 || members != 300 {
		t.Errorf("%d people, %d in a department; want 300 of each", persons, members)
	}

	a := NewAPI("k")
	a.AddBusy()
	open := 0
	for i, tk := range a.tickets {
		if tk.ID != i+1 {
			t.Fatalf("ticket %d has the id %d", i+1, tk.ID)
		}
		if uid, _, _ := strings.Cut(tk.Requester, "@"); !dns[normDN(personDN(uid))] {
			t.Errorf("ticket %d is from %s, who is not in the directory", tk.ID, tk.Requester)
		}
		if tk.Status == "open" {
			open++
		}
	}
	if len(a.tickets) != 600 || open != 60 {
		t.Errorf("%d tickets, %d open; want 600 and 60", len(a.tickets), open)
	}

	s := NewSite("a", "k", "s")
	s.AddBusy()
	recent, spam, ids := 0, 0, map[int]bool{}
	for _, u := range s.wp.users {
		if ids[u.ID] {
			t.Errorf("two website accounts have the id %d", u.ID)
		}
		ids[u.ID] = true
		if s.now.Sub(u.Registered) < days(30) {
			recent++
			if strings.ContainsAny(u.Username, "0123456789") || strings.HasPrefix(u.Username, "seo-") {
				spam++
			}
		}
	}
	if recent != 80 || spam != 60 {
		t.Errorf("%d sign-ups in 30 days, %d spam; want 80 and 60", recent, spam)
	}
	week := 0
	ids = map[int]bool{}
	for _, o := range s.shop.orders {
		if ids[o.ID] {
			t.Errorf("two orders have the id %d", o.ID)
		}
		ids[o.ID] = true
		if o.Created.After(s.now) {
			t.Errorf("order %d is from the future", o.ID)
		}
		if s.now.Sub(o.Created) < 7*24*time.Hour {
			week++
		}
	}
	if week < 38 || week > 44 {
		t.Errorf("%d orders in the last week, want about 40", week)
	}
}

func TestFields(t *testing.T) {
	s := NewSite("a", "k", "s")
	get := func(path, user, pass string) string {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.SetBasicAuth(user, pass)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Header().Get("X-WP-Total") == "" && strings.Contains(path, "per_page") {
			t.Errorf("%s lost its paging headers", path)
		}
		return strings.TrimSpace(w.Body.String())
	}
	if got := get("/wp-json/wp/v2/users?per_page=1&_fields=id,roles", SiteUser, "a"); got != `[{"id":1,"roles":["administrator"]}]` {
		t.Errorf("a list with _fields: %s", got)
	}
	if got := get("/wp-json/wp/v2/pages/3?_fields=title.raw,slug", SiteUser, "a"); got != `{"slug":"about-us","title":{"raw":"About us"}}` {
		t.Errorf("one item with a part of a field: %s", got)
	}
	// As on a real site, nothing is kept inside a list.
	if got := get("/wp-json/wc/v3/orders/1001?_fields=id,billing.email,line_items.name", "k", "s"); got != `{"billing":{"email":"clara.weiss@example.net"},"id":1001,"line_items":[]}` {
		t.Errorf("one order: %s", got)
	}
	var e map[string]any
	if json.Unmarshal([]byte(get("/wp-json/wp/v2/pages/999?_fields=id", SiteUser, "a")), &e) != nil || e["code"] != "rest_post_invalid_id" {
		t.Errorf("an error is cut: %v", e)
	}
}
