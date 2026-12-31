// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package demo

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// SuiteDescription says what the office suite holds, for the demo connection's description.
const SuiteDescription = `Example Org's office suite, where the accounts and groups for mail and documents are
managed over SCIM. Its people are those of the company directory, with one group per department.`

// The SCIM schemas the office suite speaks.
const (
	scimUser       = "urn:ietf:params:scim:schemas:core:2.0:User"
	scimGroup      = "urn:ietf:params:scim:schemas:core:2.0:Group"
	scimEnterprise = "urn:ietf:params:scim:schemas:extension:enterprise:2.0:User"
	scimList       = "urn:ietf:params:scim:api:messages:2.0:ListResponse"
	scimPatch      = "urn:ietf:params:scim:api:messages:2.0:PatchOp"
	scimError      = "urn:ietf:params:scim:api:messages:2.0:Error"
)

// The office suite differs from the directory in one person, so that comparing the two systems
// finds something: it still has movedUID in movedDepartment, and not in that person's group.
const (
	movedUID        = "felix.novak"
	movedDepartment = "Marketing"
)

// Suite is Example Org's office suite: the accounts of the directory's people and a group for each
// department, managed over SCIM 2.0 under /suite/scim/v2. It is for the demo only.
type Suite struct {
	// Key is the bearer token callers send. Without one nobody gets in.
	Key string
	// Log is told about each change, with the values received.
	Log func(format string, a ...any)

	mu         sync.Mutex
	users      []*suiteUser
	groups     []*suiteGroup
	nextUserID int
}

type suiteUser struct {
	id, userName, externalID, given, family, display, email, title, department string

	active            bool
	created, modified time.Time
}

type suiteGroup struct {
	id, name string
	members  []string // user ids
	modified time.Time
}

// NewSuite returns the office suite with the directory's people, their accounts made before now.
func NewSuite(now time.Time) *Suite {
	s := &Suite{nextUserID: 1}
	for i, p := range people {
		department := p.department
		if p.uid == movedUID {
			department = movedDepartment
		}
		u := s.add(p.uid, p.given, p.family, p.title, department, now.Add(-days(400-10*i)))
		if department == p.department {
			s.join(p.department, u, u.created)
		}
	}
	return s
}

// add puts an account for one of the company's people in the suite. The caller holds the lock,
// or nothing else reaches the suite yet.
func (s *Suite) add(uid, given, family, title, department string, at time.Time) *suiteUser {
	u := &suiteUser{id: s.newUserID(), userName: uid, given: given, family: family, display: given + " " + family,
		email: Email(uid), title: title, department: department, active: true, created: at, modified: at}
	s.users = append(s.users, u)
	return u
}

func (s *Suite) newUserID() string {
	id := "u-" + strconv.Itoa(s.nextUserID)
	s.nextUserID++
	return id
}

// join adds the user to the department's group, which has the name it has in the directory.
func (s *Suite) join(department string, u *suiteUser, at time.Time) {
	name := strings.ToLower(department)
	i := slices.IndexFunc(s.groups, func(g *suiteGroup) bool { return g.name == name })
	if i < 0 {
		i = len(s.groups)
		s.groups = append(s.groups, &suiteGroup{id: "g-" + strconv.Itoa(i+1), name: name, modified: at})
	}
	s.groups[i].members = append(s.groups[i].members, u.id)
}

// addBusy adds the busy size's people.
func (s *Suite) addBusy(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range busyPeople - len(people) {
		p := busyPerson(i)
		at := now.Add(-days(100 + i))
		s.join(p.department, s.add(p.uid, p.given, p.family, p.title, p.department, at), at)
	}
}

func (s *Suite) log(format string, a ...any) {
	if s.Log != nil {
		s.Log(format, a...)
	}
}

func (s *Suite) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if s.Key == "" || subtle.ConstantTimeCompare([]byte(token), []byte(s.Key)) != 1 {
		scimFail(w, http.StatusUnauthorized, "", "send the bearer token")
		return
	}
	path, ok := strings.CutPrefix(r.URL.Path, "/suite/scim/v2/")
	if !ok {
		scimFail(w, http.StatusNotFound, "", "the SCIM address ends in /suite/scim/v2")
		return
	}
	var body map[string]any
	if r.Method == http.MethodPost || r.Method == http.MethodPatch {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
			scimFail(w, http.StatusBadRequest, "invalidSyntax", "send a JSON object")
			return
		}
	}
	kind, id, _ := strings.Cut(strings.TrimSuffix(path, "/"), "/")
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case kind == "Users" && id == "" && r.Method == http.MethodGet:
		s.listUsers(w, r)
	case kind == "Users" && id == "" && r.Method == http.MethodPost:
		s.createUser(w, body)
	case kind == "Users" && id != "":
		s.oneUser(w, r.Method, id, body)
	case kind == "Groups" && id == "" && r.Method == http.MethodGet:
		s.listGroups(w, r)
	case kind == "Groups" && id != "":
		s.oneGroup(w, r, id, body)
	case kind == "Schemas" && id == "" && r.Method == http.MethodGet:
		scimReply(w, http.StatusOK, suiteSchemas)
	default:
		scimFail(w, http.StatusNotFound, "", "no such resource")
	}
}

func scimReply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/scim+json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func scimFail(w http.ResponseWriter, status int, scimType, detail string) {
	body := map[string]any{"schemas": []string{scimError}, "status": strconv.Itoa(status), "detail": detail}
	if scimType != "" {
		body["scimType"] = scimType
	}
	scimReply(w, status, body)
}

func scimMeta(resource string, created, modified time.Time) map[string]any {
	m := map[string]any{"resourceType": resource, "lastModified": modified.UTC().Format(time.RFC3339Nano)}
	if !created.IsZero() {
		m["created"] = created.UTC().Format(time.RFC3339Nano)
	}
	return m
}

// userResource is the account as SCIM writes it, with the groups that have it.
func (s *Suite) userResource(u *suiteUser) map[string]any {
	groups := []map[string]any{}
	for _, g := range s.groups {
		if slices.Contains(g.members, u.id) {
			groups = append(groups, map[string]any{"value": g.id, "display": g.name})
		}
	}
	out := map[string]any{"schemas": []string{scimUser}, "id": u.id, "userName": u.userName,
		"displayName": u.display, "name": map[string]any{"givenName": u.given, "familyName": u.family},
		"active": u.active, "groups": groups, "meta": scimMeta("User", u.created, u.modified)}
	if u.email != "" {
		out["emails"] = []map[string]any{{"value": u.email, "type": "work", "primary": true}}
	}
	if u.externalID != "" {
		out["externalId"] = u.externalID
	}
	if u.title != "" {
		out["title"] = u.title
	}
	if u.department != "" {
		out["schemas"] = []string{scimUser, scimEnterprise}
		out[scimEnterprise] = map[string]any{"department": u.department}
	}
	return out
}

func groupResource(g *suiteGroup, members bool) map[string]any {
	out := map[string]any{"schemas": []string{scimGroup}, "id": g.id, "displayName": g.name,
		"meta": scimMeta("Group", time.Time{}, g.modified)}
	if members {
		list := []map[string]any{}
		for _, id := range g.members {
			list = append(list, map[string]any{"value": id})
		}
		out["members"] = list
	}
	return out
}

// scimClause is one comparison of a filter, and the "or" that leads to the next.
var scimClause = regexp.MustCompile(`^\s*([A-Za-z.]+)\s+(?i:(eq|co))\s+("(?:[^"\\]|\\.)*")(\s+(?i:or)\s+|\s*$)`)

// scimFilter reads a filter of "eq" and "co" comparisons joined by "or", comparing without regard
// to case. values gives a resource's values of an attribute, named in lower case, and ok false for
// an attribute it cannot be filtered by.
func scimFilter(filter string, attributes []string) (func(values func(string) []string) bool, error) {
	type clause struct{ attribute, op, value string }
	var clauses []clause
	for rest, more := filter, filter != ""; more; {
		m := scimClause.FindStringSubmatch(rest)
		if m == nil {
			return nil, errors.New("this filter is not supported")
		}
		c := clause{attribute: strings.ToLower(m[1]), op: strings.ToLower(m[2])}
		if !slices.Contains(attributes, c.attribute) || json.Unmarshal([]byte(m[3]), &c.value) != nil {
			return nil, errors.New("this filter is not supported")
		}
		clauses = append(clauses, c)
		rest = rest[len(m[0]):]
		more = strings.TrimSpace(m[4]) != ""
	}
	return func(values func(string) []string) bool {
		return len(clauses) == 0 || slices.ContainsFunc(clauses, func(c clause) bool {
			return slices.ContainsFunc(values(c.attribute), func(v string) bool {
				if c.op == "eq" {
					return strings.EqualFold(v, c.value)
				}
				return strings.Contains(strings.ToLower(v), strings.ToLower(c.value))
			})
		})
	}, nil
}

// scimPage answers with the part of all that startIndex (from 1) and count ask for.
func scimPage(w http.ResponseWriter, r *http.Request, all []map[string]any) {
	start, err := strconv.Atoi(r.URL.Query().Get("startIndex"))
	if err != nil || start < 1 {
		start = 1
	}
	count, err := strconv.Atoi(r.URL.Query().Get("count"))
	if err != nil || count > 200 {
		count = 200
	}
	from := min(start-1, len(all))
	page := all[from : from+min(max(count, 0), len(all)-from)]
	scimReply(w, http.StatusOK, map[string]any{"schemas": []string{scimList}, "totalResults": len(all),
		"startIndex": start, "itemsPerPage": len(page), "Resources": page})
}

func (s *Suite) listUsers(w http.ResponseWriter, r *http.Request) {
	filter := r.URL.Query().Get("filter")
	match, err := scimFilter(filter, []string{"username", "displayname", "emails.value"})
	if err != nil {
		scimFail(w, http.StatusBadRequest, "invalidFilter", err.Error())
		return
	}
	found := []map[string]any{}
	for _, u := range s.users {
		if match(func(attribute string) []string {
			switch attribute {
			case "username":
				return []string{u.userName}
			case "displayname":
				return []string{u.display}
			}
			return []string{u.email}
		}) {
			found = append(found, s.userResource(u))
		}
	}
	if filter != "" {
		s.log("office suite: searched the accounts for %s: %d found", filter, len(found))
	}
	scimPage(w, r, found)
}

func (s *Suite) listGroups(w http.ResponseWriter, r *http.Request) {
	match, err := scimFilter(r.URL.Query().Get("filter"), []string{"displayname"})
	if err != nil {
		scimFail(w, http.StatusBadRequest, "invalidFilter", err.Error())
		return
	}
	members := r.URL.Query().Get("excludedAttributes") != "members"
	found := []map[string]any{}
	for _, g := range s.groups {
		if match(func(string) []string { return []string{g.name} }) {
			found = append(found, groupResource(g, members))
		}
	}
	scimPage(w, r, found)
}

func (s *Suite) createUser(w http.ResponseWriter, body map[string]any) {
	str := func(m map[string]any, key string) string {
		v, _ := m[key].(string)
		return v
	}
	u := &suiteUser{userName: str(body, "userName"), externalID: str(body, "externalId"),
		display: str(body, "displayName"), title: str(body, "title"), active: true}
	if u.userName == "" {
		scimFail(w, http.StatusBadRequest, "invalidValue", "an account needs a userName")
		return
	}
	if slices.ContainsFunc(s.users, func(x *suiteUser) bool { return strings.EqualFold(x.userName, u.userName) }) {
		scimFail(w, http.StatusConflict, "uniqueness", "an account has that userName already")
		return
	}
	name, _ := body["name"].(map[string]any)
	u.given, u.family = str(name, "givenName"), str(name, "familyName")
	if emails, _ := body["emails"].([]any); len(emails) > 0 {
		first, _ := emails[0].(map[string]any)
		u.email = str(first, "value")
	}
	extension, _ := body[scimEnterprise].(map[string]any)
	u.department = str(extension, "department")
	if active, ok := body["active"].(bool); ok {
		u.active = active
	}
	u.id, u.created = s.newUserID(), time.Now()
	u.modified = u.created
	s.users = append(s.users, u)
	s.log("office suite: added the account %s (%s)", u.userName, u.email)
	scimReply(w, http.StatusCreated, s.userResource(u))
}

func (s *Suite) oneUser(w http.ResponseWriter, method, id string, body map[string]any) {
	i := slices.IndexFunc(s.users, func(u *suiteUser) bool { return u.id == id })
	if i < 0 {
		scimFail(w, http.StatusNotFound, "", "no such user")
		return
	}
	u := s.users[i]
	switch method {
	case http.MethodGet:
	case http.MethodDelete:
		s.users = slices.Delete(s.users, i, i+1)
		for _, g := range s.groups {
			if slices.Contains(g.members, id) {
				g.members = slices.DeleteFunc(g.members, func(m string) bool { return m == id })
				g.modified = time.Now()
			}
		}
		s.log("office suite: deleted the account %s", u.userName)
		w.WriteHeader(http.StatusNoContent)
		return
	case http.MethodPatch:
		// All operations are made on a copy, so a request that is refused changes nothing.
		changed := *u
		var shown []string
		for _, op := range patchOperations(body) {
			said, err := changed.patch(op)
			if err != nil {
				scimFail(w, http.StatusBadRequest, "invalidValue", err.Error())
				return
			}
			shown = append(shown, said...)
		}
		if len(shown) == 0 {
			scimFail(w, http.StatusBadRequest, "invalidSyntax", "send a PatchOp with Operations")
			return
		}
		changed.modified = time.Now()
		*u = changed
		s.log("office suite: changed %s: %s", u.userName, strings.Join(shown, ", "))
	default:
		scimFail(w, http.StatusMethodNotAllowed, "", "use GET, PATCH or DELETE")
		return
	}
	scimReply(w, http.StatusOK, s.userResource(u))
}

type patchOperation struct {
	op, path string
	value    any
}

// patchOperations are the operations of a PatchOp message, or none when body is not one.
func patchOperations(body map[string]any) []patchOperation {
	schemas, _ := body["schemas"].([]any)
	if !slices.Contains(schemas, any(scimPatch)) {
		return nil
	}
	list, _ := body["Operations"].([]any)
	var out []patchOperation
	for _, item := range list {
		m, _ := item.(map[string]any)
		op, _ := m["op"].(string)
		path, _ := m["path"].(string)
		out = append(out, patchOperation{strings.ToLower(op), path, m["value"]})
	}
	return out
}

// patch makes one operation on the account and says what it did. A value without a path is an
// object of attributes, and the enterprise extension may be given whole or attribute by attribute.
func (u *suiteUser) patch(o patchOperation) ([]string, error) {
	if o.op != "add" && o.op != "replace" && o.op != "remove" {
		return nil, errors.New("an operation is add, replace or remove")
	}
	if o.path == "" || strings.EqualFold(o.path, scimEnterprise) {
		object, ok := o.value.(map[string]any)
		if !ok {
			if o.path != "" && o.op == "remove" {
				u.department = ""
				return []string{"removed the department"}, nil
			}
			return nil, errors.New("give an object of attributes")
		}
		prefix := ""
		if o.path != "" {
			prefix = scimEnterprise + ":"
		}
		var shown []string
		for key, value := range object {
			said, err := u.patch(patchOperation{o.op, prefix + key, value})
			if err != nil {
				return nil, err
			}
			shown = append(shown, said...)
		}
		slices.Sort(shown)
		return shown, nil
	}
	if strings.EqualFold(o.path, "active") {
		active, ok := o.value.(bool)
		if !ok || o.op == "remove" {
			return nil, errors.New("active is true or false")
		}
		u.active = active
		return []string{fmt.Sprintf("set active to %t", active)}, nil
	}
	var field *string
	var name string
	switch {
	case strings.EqualFold(o.path, "title"):
		field, name = &u.title, "title"
	case strings.EqualFold(o.path, scimEnterprise+":department"):
		field, name = &u.department, "department"
	default:
		return nil, fmt.Errorf("%s cannot be changed", o.path)
	}
	if o.op == "remove" {
		*field = ""
		return []string{"removed the " + name}, nil
	}
	value, ok := o.value.(string)
	if !ok {
		return nil, fmt.Errorf("the %s is text", name)
	}
	*field = value
	return []string{fmt.Sprintf("set the %s to %q", name, value)}, nil
}

// memberFilter is the path that removes one member of a group.
var memberFilter = regexp.MustCompile(`^members\[value eq "([^"\\]*)"\]$`)

func (s *Suite) oneGroup(w http.ResponseWriter, r *http.Request, id string, body map[string]any) {
	i := slices.IndexFunc(s.groups, func(g *suiteGroup) bool { return g.id == id })
	if i < 0 {
		scimFail(w, http.StatusNotFound, "", "no such group")
		return
	}
	g := s.groups[i]
	switch r.Method {
	case http.MethodGet:
		scimReply(w, http.StatusOK, groupResource(g, r.URL.Query().Get("excludedAttributes") != "members"))
		return
	case http.MethodPatch:
	default:
		scimFail(w, http.StatusMethodNotAllowed, "", "use GET or PATCH")
		return
	}
	members := slices.Clone(g.members)
	var shown []string
	for _, o := range patchOperations(body) {
		var ids []string
		values, _ := o.value.([]any)
		for _, v := range values {
			m, _ := v.(map[string]any)
			member, _ := m["value"].(string)
			ids = append(ids, member)
		}
		if m := memberFilter.FindStringSubmatch(o.path); m != nil && o.op == "remove" {
			ids = []string{m[1]}
		} else if o.path != "members" || len(ids) == 0 {
			scimFail(w, http.StatusBadRequest, "invalidPath", "add or remove members")
			return
		}
		for _, member := range ids {
			u := slices.IndexFunc(s.users, func(u *suiteUser) bool { return u.id == member })
			switch {
			case o.op == "add" && u >= 0:
				if !slices.Contains(members, member) {
					members = append(members, member)
				}
				shown = append(shown, "added "+s.users[u].userName)
			case o.op == "remove":
				members = slices.DeleteFunc(members, func(m string) bool { return m == member })
				if u >= 0 {
					shown = append(shown, "removed "+s.users[u].userName)
				}
			default:
				scimFail(w, http.StatusBadRequest, "invalidValue", "only existing users can be added")
				return
			}
		}
	}
	g.members, g.modified = members, time.Now()
	s.log("office suite: changed the group %s: %s", g.name, strings.Join(shown, ", "))
	w.WriteHeader(http.StatusNoContent)
}

// suiteSchemas describes the attributes of an account.
var suiteSchemas = map[string]any{"schemas": []string{scimList}, "totalResults": 2, "Resources": []map[string]any{
	{"id": scimUser, "name": "User", "attributes": []map[string]any{
		{"name": "userName", "type": "string"},
		{"name": "displayName", "type": "string"},
		{"name": "name", "type": "complex", "subAttributes": []map[string]any{
			{"name": "givenName", "type": "string"}, {"name": "familyName", "type": "string"}}},
		{"name": "emails", "type": "complex"},
		{"name": "title", "type": "string"},
		{"name": "active", "type": "boolean"},
	}},
	{"id": scimEnterprise, "name": "EnterpriseUser", "attributes": []map[string]any{{"name": "department", "type": "string"}}},
}}
