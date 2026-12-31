// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package demo

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func suiteCall(t *testing.T, a *API, method, path, body string, status int) map[string]any {
	t.Helper()
	r := httptest.NewRequest(method, "/suite/scim/v2"+path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+a.Suite.Key)
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if w.Code != status {
		t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
	}
	var out map[string]any
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func newSuiteAPI() *API {
	a := NewAPI("k")
	a.Suite.Key = "token"
	return a
}

// The suite agrees with the directory about everybody, but for one person's department and group.
func TestSuiteDiffersFromTheDirectoryInOnePerson(t *testing.T) {
	a := newSuiteAPI()
	d := NewDirectory("p")
	d.AddBusy()
	a.AddBusy()
	var differ []string
	users := map[string]string{} // uid by id
	seen := 0
	for start := 1; start <= busyPeople; start += 200 {
		page := suiteCall(t, a, http.MethodGet, "/Users?count=200&startIndex="+strconv.Itoa(start), "", http.StatusOK)
		for _, item := range page["Resources"].([]any) {
			u := item.(map[string]any)
			uid := u["userName"].(string)
			users[u["id"].(string)] = uid
			seen++
			i := d.find(personDN(uid))
			if i < 0 {
				t.Fatalf("%s is not in the directory", uid)
			}
			e := d.entries[i]
			email := u["emails"].([]any)[0].(map[string]any)["value"]
			department := u[scimEnterprise].(map[string]any)["department"]
			if u["displayName"] != e.get("displayName").values[0] || email != e.get("mail").values[0] ||
				u["title"] != e.get("title").values[0] || u["active"] != true {
				t.Errorf("%s: %v", uid, u)
			}
			if department != e.get("departmentNumber").values[0] {
				differ = append(differ, uid+" "+department.(string))
			}
		}
	}
	if seen != busyPeople || !slices.Equal(differ, []string{"felix.novak Marketing"}) {
		t.Errorf("%d people, other departments: %v", seen, differ)
	}

	groups := suiteCall(t, a, http.MethodGet, "/Groups", "", http.StatusOK)["Resources"].([]any)
	if len(groups) != 4 {
		t.Fatalf("%d groups", len(groups))
	}
	for _, item := range groups {
		g := item.(map[string]any)
		name := g["displayName"].(string)
		var here, there []string
		for _, m := range g["members"].([]any) {
			here = append(here, personDN(users[m.(map[string]any)["value"].(string)]))
		}
		for _, dn := range d.entries[d.find("cn="+name+",ou=groups,"+BaseDN)].get("member").values {
			if name != "sales" || dn != personDN("felix.novak") {
				there = append(there, dn)
			}
		}
		slices.Sort(here)
		slices.Sort(there)
		if !slices.Equal(here, there) {
			t.Errorf("%s: %v, the directory: %v", name, here, there)
		}
	}
}

func TestSuiteListsFiltersAndChanges(t *testing.T) {
	a := newSuiteAPI()
	find := func(path, filter string, total float64) []any {
		t.Helper()
		out := suiteCall(t, a, http.MethodGet, path+"?count=2&filter="+url.QueryEscape(filter), "", http.StatusOK)
		if out["totalResults"] != total {
			t.Fatalf("%s: %v found, want %v", filter, out["totalResults"], total)
		}
		return out["Resources"].([]any)
	}
	felix := find("/Users", `userName eq "Felix.Novak"`, 1)[0].(map[string]any)
	find("/Users", `emails.value eq "felix.novak@example.org"`, 1)
	find("/Users", `displayName co "nova" or userName co "nova" or emails.value co "nova"`, 1)
	if page := find("/Users", `emails.value co "@example.org"`, 12); len(page) != 2 {
		t.Errorf("a page of %d", len(page))
	}
	sales := find("/Groups", `displayName eq "sales"`, 1)[0].(map[string]any)["id"].(string)
	find("/Groups", `displayName co "ing"`, 1)
	suiteCall(t, a, http.MethodGet, "/Users?filter=title+pr", "", http.StatusBadRequest)

	id := felix["id"].(string)
	department := func(u map[string]any) any {
		extension, _ := u[scimEnterprise].(map[string]any)
		return extension["department"]
	}
	modified := func(u map[string]any) any { return u["meta"].(map[string]any)["lastModified"] }
	patch := func(operation string) map[string]any {
		t.Helper()
		return suiteCall(t, a, http.MethodPatch, "/Users/"+id,
			`{"schemas":["`+scimPatch+`"],"Operations":[`+operation+`]}`, http.StatusOK)
	}
	before := modified(felix)
	for _, operation := range []string{
		`{"op":"replace","path":"` + scimEnterprise + `:department","value":"Sales"}`,
		`{"op":"add","value":{"` + scimEnterprise + `":{"department":"Sales"}}}`,
		`{"op":"replace","value":{"` + scimEnterprise + `:department":"Sales"}}`,
		`{"op":"replace","path":"` + scimEnterprise + `","value":{"department":"Sales"}}`,
	} {
		patch(`{"op":"remove","path":"` + scimEnterprise + `:department"}`)
		if u := patch(operation); department(u) != "Sales" || modified(u) == before {
			t.Errorf("%s: %v", operation, u)
		}
	}
	if u := patch(`{"op":"replace","path":"title","value":"Lead"},{"op":"replace","path":"active","value":false}`); u["title"] != "Lead" || u["active"] != false {
		t.Errorf("changed: %v", u)
	}

	suiteCall(t, a, http.MethodPatch, "/Groups/"+sales,
		`{"schemas":["`+scimPatch+`"],"Operations":[{"op":"add","path":"members","value":[{"value":"`+id+`"}]}]}`, http.StatusNoContent)
	groups := func() []any {
		return suiteCall(t, a, http.MethodGet, "/Users/"+id, "", http.StatusOK)["groups"].([]any)
	}
	if g := groups(); len(g) != 1 || g[0].(map[string]any)["display"] != "sales" {
		t.Errorf("groups: %v", g)
	}
	suiteCall(t, a, http.MethodPatch, "/Groups/"+sales,
		`{"schemas":["`+scimPatch+`"],"Operations":[{"op":"remove","path":"members[value eq \"`+id+`\"]"}]}`, http.StatusNoContent)
	if g := groups(); len(g) != 0 {
		t.Errorf("groups after removal: %v", g)
	}

	made := suiteCall(t, a, http.MethodPost, "/Users", `{"userName":"ana.pop","active":true}`, http.StatusCreated)
	suiteCall(t, a, http.MethodPost, "/Users", `{"userName":"ana.pop"}`, http.StatusConflict)
	suiteCall(t, a, http.MethodDelete, "/Users/"+made["id"].(string), "", http.StatusNoContent)
	suiteCall(t, a, http.MethodGet, "/Users/"+made["id"].(string), "", http.StatusNotFound)
}
