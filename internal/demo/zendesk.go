// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package demo

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// HelpdeskUser is the agent whose API token the demo connection signs in to the helpdesk with.
const HelpdeskUser = "hana.sato@example.org"

// The helpdesk's groups.
const (
	groupSupport = 2001
	groupOffice  = 2002
)

var helpdeskGroups = []map[string]any{
	{"id": groupSupport, "name": "Support", "description": "Computers, accounts and access", "deleted": false},
	{"id": groupOffice, "name": "Office", "description": "Doors, desks and meeting rooms", "deleted": false},
}

// helpdeskUser is an account in the helpdesk: an agent, or someone who raises tickets.
type helpdeskUser struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Email     string `json:"email"`
	Role      string `json:"role"` // admin, agent or end-user
	Suspended bool   `json:"suspended"`
	Active    bool   `json:"active"`
	Created   string `json:"created_at"`
	Updated   string `json:"updated_at"`
	LastLogin string `json:"last_login_at"`
	TwoStep   bool   `json:"two_factor_auth_enabled"`
}

// rating is what someone thought of the help they got with a ticket.
type rating struct {
	ID       int       `json:"id"`
	Ticket   int       `json:"ticket_id"`
	Score    string    `json:"score"` // good or bad
	Comment  string    `json:"comment"`
	Reason   string    `json:"reason,omitempty"`
	Assignee int       `json:"assignee_id"`
	Group    int       `json:"group_id"`
	Created  time.Time `json:"created_at"`
}

// membership says that an agent is in a group.
type membership struct {
	ID    int `json:"id"`
	User  int `json:"user_id"`
	Group int `json:"group_id"`
}

var helpdeskViews = []struct {
	id           int
	title, query string
}{
	{3001, "Unsolved tickets", "type:ticket status<solved"},
	{3002, "Unassigned tickets", "type:ticket status<solved assignee:none"},
	{3003, "Recently solved tickets", "type:ticket status:solved"},
}

var helpdeskMacros = []struct {
	id                    int
	title, reply, setting string
}{
	{4001, "Ask for more details", "Could you tell us what you see on the screen, and since when?", "pending"},
	{4002, "Solved by restarting", "A restart fixed this. Please tell us if it happens again.", "solved"},
}

// seedHelpdesk adds the helpdesk's accounts, groups and ratings.
func (a *API) seedHelpdesk() {
	for i, p := range people {
		role := "end-user"
		switch p.uid {
		case "hana.sato", noSecondStep:
			role = "admin"
		case "mei.chen", "daniel.mensah":
			role = "agent"
		}
		u := a.addUser(p.given+" "+p.family, Email(p.uid), role, a.now.Add(-days(400-10*i)))
		u.TwoStep = role != "end-user" && p.uid != noSecondStep
		if p.uid == unusedAgent {
			u.LastLogin = a.now.Add(-days(130)).Format(time.RFC3339)
		}
		if role != "end-user" && p.uid != noSecondStep {
			a.members = append(a.members, membership{5001 + i, u.ID, groupSupport})
		}
	}
	week := lastWeek(a.now)
	hana := a.userByEmail(HelpdeskUser).ID
	for i, r := range []rating{
		{Ticket: 9, Score: "good", Comment: "Quick, thank you", Created: week.Add(-days(4))},
		{Ticket: 4, Score: "good", Comment: "It has not dropped since", Created: week.Add(days(2))},
		{Ticket: 10, Score: "bad", Comment: "The display went black again the next day", Reason: "The issue was not resolved",
			Created: a.now.Add(-50 * time.Hour)},
	} {
		r.ID, r.Assignee, r.Group = 8001+i, hana, groupSupport
		a.ratings = append(a.ratings, r)
	}
}

func (a *API) addUser(name, email, role string, created time.Time) *helpdeskUser {
	stamp := created.Format(time.RFC3339)
	u := &helpdeskUser{ID: 1001 + len(a.users), Name: name, Email: email, Role: role, Active: true, Created: stamp, Updated: stamp,
		LastLogin: a.now.Add(-days(1 + len(a.users)%5)).Format(time.RFC3339)}
	a.users = append(a.users, u)
	return u
}

func (a *API) userByEmail(email string) *helpdeskUser {
	for _, u := range a.users {
		if email != "" && strings.EqualFold(u.Email, email) {
			return u
		}
	}
	return nil
}

func (a *API) userByID(id int) *helpdeskUser {
	for _, u := range a.users {
		if u.ID == id {
			return u
		}
	}
	return nil
}

// userFor is the account with the email. Someone who writes to the helpdesk for the first time gets
// one.
func (a *API) userFor(email, name string) *helpdeskUser {
	if u := a.userByEmail(email); u != nil {
		return u
	}
	if name == "" {
		name, _, _ = strings.Cut(email, "@")
	}
	return a.addUser(name, email, "end-user", time.Now().UTC())
}

// zendeskTicket is the ticket as Zendesk shows it.
func (a *API) zendeskTicket(t *Ticket) map[string]any {
	out := map[string]any{"id": t.ID, "subject": t.Subject, "description": t.Note, "status": t.state, "priority": t.priority,
		"type": "incident", "requester_id": a.userFor(t.Requester, "").ID, "assignee_id": nil, "group_id": t.group,
		"tags": append([]string{}, t.tags...), "created_at": t.Created, "updated_at": t.updated.Format(time.RFC3339)}
	if t.Note == "" {
		out["description"] = t.Subject
	}
	if t.Assignee != "" {
		out["assignee_id"] = a.userFor(t.Assignee, "").ID
	}
	return out
}

func (a *API) zendeskArticle(r *http.Request, art Article) map[string]any {
	stamp := a.now.Add(-days(30 * art.ID)).Format(time.RFC3339)
	body := "<p>" + strings.ReplaceAll(html.EscapeString(art.Text), "\n", "<br>") + "</p>"
	snippet, _, _ := strings.Cut(art.Text, ". ")
	return map[string]any{"id": art.ID, "title": art.Title, "body": body, "snippet": html.EscapeString(snippet),
		"html_url": articleURL(r, art.ID), "section_id": 6001, "author_id": a.userByEmail(HelpdeskUser).ID,
		"draft": false, "locale": "en-us", "created_at": stamp, "updated_at": stamp}
}

// zendeskError is an answer other than success.
type zendeskError struct {
	status            int
	code, description string
}

func (e *zendeskError) Error() string { return e.description }

var zendeskNotFound = &zendeskError{http.StatusNotFound, "RecordNotFound", "Not found"}

// serveZendesk answers under /api/v2 as Zendesk does, for the requests its integration makes.
func (a *API) serveZendesk(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	user, token, _ := r.BasicAuth()
	if a.Key == "" || user != HelpdeskUser+"/token" || subtle.ConstantTimeCompare([]byte(token), []byte(a.Key)) != 1 {
		a.reply(w, http.StatusUnauthorized, map[string]string{"error": "Couldn't authenticate you"})
		return
	}
	var in map[string]any
	if r.Method == http.MethodPost || r.Method == http.MethodPut {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
			a.reply(w, http.StatusBadRequest, map[string]string{"error": "InvalidJSON", "description": "Send a JSON object"})
			return
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	out, err := a.zendesk(r, strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v2"), "/"), "/"), in)
	if err != nil {
		a.reply(w, err.status, map[string]string{"error": err.code, "description": err.description})
		return
	}
	if out == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	status := http.StatusOK
	if r.Method == http.MethodPost && len(out) == 1 && out["job_status"] == nil {
		status = http.StatusCreated
	}
	a.reply(w, status, out)
}

// zendesk answers one request; path is what follows /api/v2. The caller holds the lock.
func (a *API) zendesk(r *http.Request, path []string, in map[string]any) (map[string]any, *zendeskError) {
	q := r.URL.Query()
	id := 0
	if len(path) > 1 {
		id, _ = strconv.Atoi(path[1])
	}
	// The path with the numbers left out names the request.
	shape := make([]string, len(path))
	for i, p := range path {
		if _, err := strconv.Atoi(p); err == nil {
			p = "#"
		}
		shape[i] = p
	}
	switch key := r.Method + " " + strings.Join(shape, "/"); key {
	case "GET users/me":
		return map[string]any{"user": a.userByEmail(HelpdeskUser)}, nil
	case "GET users":
		roles := append(q["role[]"], q["role"]...)
		users := []*helpdeskUser{}
		for _, u := range a.users {
			if len(roles) == 0 || slices.Contains(roles, u.Role) {
				users = append(users, u)
			}
		}
		a.log("helpdesk: listed %d accounts", len(users))
		return cursorPage(q, "users", users), nil
	case "GET users/search":
		want := strings.ToLower(strings.Trim(strings.TrimPrefix(q.Get("query"), "email:"), `"`))
		users := []*helpdeskUser{}
		for _, u := range a.users {
			if want != "" && (strings.EqualFold(u.Email, want) || !strings.Contains(want, "@") &&
				strings.Contains(strings.ToLower(u.Name+" "+u.Email), want)) {
				users = append(users, u)
			}
		}
		return map[string]any{"users": users, "count": len(users), "next_page": nil}, nil
	case "POST users":
		u := object(in["user"])
		name, email, role := str(u["name"]), str(u["email"]), str(u["role"])
		if name == "" || a.userByEmail(email) != nil {
			return nil, &zendeskError{http.StatusUnprocessableEntity, "RecordInvalid", "Email: " + email + " is already being used by another user"}
		}
		if role == "" {
			role = "end-user"
		}
		a.log("helpdesk: added %s <%s> as %s", name, email, role)
		return map[string]any{"user": a.addUser(name, email, role, time.Now().UTC())}, nil
	case "PUT users/#", "DELETE users/#", "GET users/#":
		u := a.userByID(id)
		if u == nil {
			return nil, zendeskNotFound
		}
		if r.Method == http.MethodDelete {
			// The people who raised or hold a ticket are looked up by address, so a deleted
			// account that has tickets stays, without access.
			u.Active, u.Suspended = false, true
			a.log("helpdesk: deleted the account of %s", u.Email)
		}
		if s, ok := object(in["user"])["suspended"].(bool); ok {
			u.Suspended = s
			a.log("helpdesk: %s", map[bool]string{true: "suspended ", false: "let back in "}[s]+u.Email)
		}
		if r.Method != http.MethodGet {
			u.Updated = time.Now().UTC().Format(time.RFC3339)
		}
		return map[string]any{"user": u}, nil
	case "GET users/#/group_memberships":
		ms := []membership{}
		for _, m := range a.members {
			if m.User == id {
				ms = append(ms, m)
			}
		}
		groups := slices.DeleteFunc(slices.Clone(helpdeskGroups), func(g map[string]any) bool {
			return !slices.ContainsFunc(ms, func(m membership) bool { return g["id"] == m.Group })
		})
		return map[string]any{"group_memberships": ms, "groups": groups, "count": len(ms), "next_page": nil}, nil
	case "POST group_memberships":
		m := object(in["group_membership"])
		uid, gid := number(m["user_id"]), number(m["group_id"])
		u := a.userByID(uid)
		if u == nil || u.Role == "end-user" || !slices.ContainsFunc(helpdeskGroups, func(g map[string]any) bool { return g["id"] == gid }) {
			return nil, &zendeskError{http.StatusUnprocessableEntity, "RecordInvalid", "Only an agent can be in a group"}
		}
		if slices.ContainsFunc(a.members, func(m membership) bool { return m.User == uid && m.Group == gid }) {
			return nil, &zendeskError{http.StatusUnprocessableEntity, "RecordInvalid", "User has already been taken"}
		}
		a.nextID++
		a.members = append(a.members, membership{a.nextID, uid, gid})
		a.log("helpdesk: added %s to a group", u.Email)
		return map[string]any{"group_membership": a.members[len(a.members)-1]}, nil
	case "DELETE group_memberships/#", "DELETE users/#/group_memberships/#":
		mid, _ := strconv.Atoi(path[len(path)-1])
		n := len(a.members)
		a.members = slices.DeleteFunc(a.members, func(m membership) bool { return m.ID == mid })
		if len(a.members) == n {
			return nil, zendeskNotFound
		}
		a.log("helpdesk: took someone out of a group")
		return nil, nil
	case "GET groups":
		return numberedPage(r, "groups", helpdeskGroups), nil
	case "GET groups/#":
		for _, g := range helpdeskGroups {
			if g["id"] == id {
				return map[string]any{"group": g}, nil
			}
		}
		return nil, zendeskNotFound
	case "GET groups/#/users":
		users := []*helpdeskUser{}
		for _, m := range a.members {
			if m.Group == id {
				users = append(users, a.userByID(m.User))
			}
		}
		return cursorPage(q, "users", users), nil
	case "GET search", "GET search/count":
		found, err := a.searchTickets(q.Get("query"))
		if err != nil {
			return nil, err
		}
		if len(path) == 2 {
			return map[string]any{"count": len(found)}, nil
		}
		slices.SortStableFunc(found, func(x, y *Ticket) int {
			c := x.updated.Compare(y.updated)
			if q.Get("sort_by") == "created_at" {
				c = strings.Compare(x.Created, y.Created)
			}
			if q.Get("sort_order") != "asc" {
				c = -c
			}
			return c
		})
		a.log("helpdesk: found %d tickets", len(found))
		return numberedPage(r, "results", a.zendeskTickets(found)), nil
	case "GET views/active":
		views := []map[string]any{}
		for _, v := range helpdeskViews {
			views = append(views, map[string]any{"id": v.id, "title": v.title, "description": nil, "active": true})
		}
		return numberedPage(r, "views", views), nil
	case "GET views/#/tickets":
		for _, v := range helpdeskViews {
			if v.id == id {
				found, err := a.searchTickets(v.query)
				return numberedPage(r, "tickets", a.zendeskTickets(found)), err
			}
		}
		return nil, zendeskNotFound
	case "GET macros/active":
		macros := []map[string]any{}
		for _, m := range helpdeskMacros {
			macros = append(macros, map[string]any{"id": m.id, "title": m.title, "description": nil, "active": true, "actions": []map[string]any{
				{"field": "status", "value": m.setting}, {"field": "comment_value", "value": m.reply}}})
		}
		return numberedPage(r, "macros", macros), nil
	case "GET satisfaction_ratings":
		since, _ := strconv.ParseInt(q.Get("start_time"), 10, 64)
		found := []rating{}
		for _, x := range a.ratings {
			if x.Created.Unix() >= since && (q.Get("score") == "" || q.Get("score") == "received" || strings.HasPrefix(q.Get("score"), x.Score)) {
				found = append(found, x)
			}
		}
		slices.SortStableFunc(found, func(x, y rating) int { return y.Created.Compare(x.Created) })
		return numberedPage(r, "satisfaction_ratings", found), nil
	case "GET help_center/articles", "GET help_center/articles/search":
		found := []map[string]any{}
		for _, art := range a.findArticles(r, q.Get("query")) {
			found = append(found, a.zendeskArticle(r, art))
		}
		a.log("helpdesk: found %d help articles", len(found))
		if len(path) == 2 {
			return cursorPage(q, "articles", found), nil
		}
		return numberedPage(r, "results", found), nil
	case "GET help_center/articles/#", "DELETE help_center/articles/#":
		n, _ := strconv.Atoi(path[2])
		i := slices.IndexFunc(a.articles, func(x Article) bool { return x.ID == n })
		if i < 0 {
			return nil, zendeskNotFound
		}
		if r.Method == http.MethodDelete {
			a.log("helpdesk: archived the article %q", a.articles[i].Title)
			a.articles = slices.Delete(a.articles, i, i+1)
			return nil, nil
		}
		return map[string]any{"article": a.zendeskArticle(r, a.articles[i])}, nil
	default:
		if path[0] == "job_statuses" && len(path) == 2 && a.jobs[path[1]] != nil {
			return map[string]any{"job_status": a.jobs[path[1]]}, nil
		}
		if path[0] == "tickets" {
			return a.zendeskTicketRequest(r, key, id, in)
		}
		return nil, &zendeskError{http.StatusNotFound, "InvalidEndpoint", "Not found"}
	}
}

func (a *API) zendeskTickets(found []*Ticket) []map[string]any {
	out := []map[string]any{}
	for _, t := range found {
		out = append(out, a.zendeskTicket(t))
	}
	return out
}

// zendeskTicketRequest answers the requests about tickets.
func (a *API) zendeskTicketRequest(r *http.Request, key string, id int, in map[string]any) (map[string]any, *zendeskError) {
	q := r.URL.Query()
	var t *Ticket
	if strings.Contains(key, " tickets/#") {
		if t = a.ticket(id); t == nil {
			return nil, zendeskNotFound
		}
	}
	switch key {
	case "GET tickets":
		all := []*Ticket{}
		for i := range a.tickets {
			all = append(all, &a.tickets[i])
		}
		a.log("helpdesk: listed %d tickets", len(all))
		return cursorPage(q, "tickets", a.zendeskTickets(all)), nil
	case "POST tickets":
		want := object(in["ticket"])
		body, from := str(object(want["comment"])["body"]), object(want["requester"])
		if body == "" {
			return nil, &zendeskError{http.StatusUnprocessableEntity, "RecordInvalid", "Description: cannot be blank"}
		}
		email := str(from["email"])
		if email == "" {
			email = HelpdeskUser
		}
		a.userFor(email, str(from["name"]))
		subject := str(want["subject"])
		if subject == "" {
			subject, _, _ = strings.Cut(body, "\n")
		}
		t = a.open(subject, email)
		t.Note = body
		delete(want, "comment")
		if err := a.changeTicket(t, want); err != nil {
			a.tickets = a.tickets[:len(a.tickets)-1]
			return nil, err
		}
		a.log("helpdesk: opened ticket %d for %s: %q", t.ID, t.Requester, t.Subject)
		return map[string]any{"ticket": a.zendeskTicket(t)}, nil
	case "GET tickets/#":
		users := []*helpdeskUser{a.userFor(t.Requester, "")}
		if t.Assignee != "" {
			users = append(users, a.userFor(t.Assignee, ""))
		}
		return map[string]any{"ticket": a.zendeskTicket(t), "users": users}, nil
	case "PUT tickets/#":
		if err := a.changeTicket(t, object(in["ticket"])); err != nil {
			return nil, err
		}
		return map[string]any{"ticket": a.zendeskTicket(t)}, nil
	case "GET tickets/show_many":
		found := []*Ticket{}
		for _, n := range ticketIDs(q.Get("ids")) {
			if t := a.ticket(n); t != nil {
				found = append(found, t)
			}
		}
		return map[string]any{"tickets": a.zendeskTickets(found), "count": len(found)}, nil
	case "PUT tickets/update_many":
		return a.job(ticketIDs(q.Get("ids")), func(t *Ticket) error {
			if err := a.changeTicket(t, object(in["ticket"])); err != nil {
				return err
			}
			return nil
		}), nil
	case "POST tickets/#/merge":
		if t.state == "closed" {
			return nil, &zendeskError{http.StatusUnprocessableEntity, "RecordInvalid", "Ticket " + strconv.Itoa(id) + " is closed"}
		}
		ids := []int{}
		list, _ := in["ids"].([]any)
		for _, n := range list {
			ids = append(ids, number(n))
		}
		return a.job(ids, func(from *Ticket) error {
			if from.state == "closed" {
				return fmt.Errorf("ticket %d is closed", from.ID)
			}
			now := time.Now().UTC()
			from.setState("closed", now)
			from.updated, t.updated = now, now
			a.log("helpdesk: merged ticket %d into ticket %d", from.ID, t.ID)
			return nil
		}), nil
	case "GET tickets/#/macros/#/apply":
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		for _, m := range helpdeskMacros {
			if strconv.Itoa(m.id) == parts[len(parts)-2] {
				return map[string]any{"result": map[string]any{"ticket": map[string]any{"status": m.setting},
					"comment": map[string]any{"body": m.reply, "public": true}}}, nil
			}
		}
		return nil, zendeskNotFound
	}
	return nil, &zendeskError{http.StatusNotFound, "InvalidEndpoint", "Not found"}
}

func (a *API) ticket(id int) *Ticket {
	for i := range a.tickets {
		if a.tickets[i].ID == id {
			return &a.tickets[i]
		}
	}
	return nil
}

func ticketIDs(list string) []int {
	var out []int
	for s := range strings.SplitSeq(list, ",") {
		if n, err := strconv.Atoi(s); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// job does a change to several tickets. Zendesk does it in the background; here it is finished
// before the answer.
func (a *API) job(ids []int, change func(*Ticket) error) map[string]any {
	results := []map[string]any{}
	for _, id := range ids {
		res := map[string]any{"id": id, "success": true}
		err := error(zendeskNotFound)
		if t := a.ticket(id); t != nil {
			err = change(t)
		}
		if err != nil {
			res["success"], res["error"] = false, err.Error()
		}
		results = append(results, res)
	}
	a.nextID++
	id := fmt.Sprintf("job-%d", a.nextID)
	a.jobs[id] = map[string]any{"id": id, "total": len(ids), "progress": len(ids), "status": "completed",
		"message": "Completed at " + time.Now().UTC().Format("2006-01-02 15:04:05 -0700"), "results": results}
	return map[string]any{"job_status": a.jobs[id]}
}

var (
	ticketStates     = []string{"new", "open", "pending", "hold", "solved", "closed"}
	ticketPriorities = []string{"low", "normal", "high", "urgent"}
)

// changeTicket makes the changes in want, all or none.
func (a *API) changeTicket(t *Ticket, want map[string]any) *zendeskError {
	invalid := func(text string) *zendeskError {
		return &zendeskError{http.StatusUnprocessableEntity, "RecordInvalid", text}
	}
	if t.state == "closed" {
		return invalid(fmt.Sprintf("Status: closed prevents ticket %d from being changed", t.ID))
	}
	status, priority, group := str(want["status"]), str(want["priority"]), number(want["group_id"])
	if status != "" && !slices.Contains(ticketStates, status) || priority != "" && !slices.Contains(ticketPriorities, priority) {
		return invalid("Status or priority: is not a known value")
	}
	var assignee *helpdeskUser
	if n := number(want["assignee_id"]); n != 0 {
		if assignee = a.userByID(n); assignee == nil || assignee.Role == "end-user" || assignee.Suspended {
			return invalid("Assignee: is not an agent")
		}
	}
	var shown []string
	now := time.Now().UTC()
	if assignee != nil {
		t.setAssignee(assignee.Email)
		shown = append(shown, "assignee "+assignee.Email)
	}
	if group != 0 {
		t.group = group
		shown = append(shown, "group "+strconv.Itoa(group))
	}
	if status != "" {
		t.setState(status, now)
		shown = append(shown, "status "+status)
	}
	if priority != "" {
		t.priority = priority
		shown = append(shown, "priority "+priority)
	}
	if body := str(object(want["comment"])["body"]); body != "" {
		kind := "reply"
		if object(want["comment"])["public"] == false {
			kind = "internal note"
		}
		shown = append(shown, fmt.Sprintf("%s %q", kind, body))
	}
	for _, key := range []string{"tags", "additional_tags", "remove_tags"} {
		list, ok := want[key].([]any)
		if !ok {
			continue
		}
		for _, v := range list {
			tag := strings.ToLower(str(v))
			t.tags = slices.DeleteFunc(t.tags, func(x string) bool { return x == tag })
			if key != "remove_tags" {
				t.tags = append(t.tags, tag)
			}
		}
		shown = append(shown, "tags "+strings.Join(t.tags, " "))
	}
	t.updated = now
	if len(shown) > 0 {
		a.log("helpdesk: changed ticket %d: %s", t.ID, strings.Join(shown, ", "))
	}
	return nil
}

var (
	searchPart = regexp.MustCompile(`(?:[^\s"]|"[^"]*")+`)
	searchTerm = regexp.MustCompile(`^([a-z_]+)(<=|>=|:|<|>)(.*)$`)
)

// searchTickets is the tickets that match every part of a Zendesk search: status, assignee,
// requester, group, tags, created, updated and solved, and words in the subject or description.
func (a *API) searchTickets(query string) ([]*Ticket, *zendeskError) {
	var tests []func(*Ticket) bool
	now := time.Now().UTC()
	for _, part := range searchPart.FindAllString(query, -1) {
		m := searchTerm.FindStringSubmatch(part)
		if m == nil {
			word := strings.ToLower(strings.ReplaceAll(part, `"`, ""))
			tests = append(tests, func(t *Ticket) bool { return strings.Contains(strings.ToLower(t.Subject+"\n"+t.Note), word) })
			continue
		}
		op, value := m[2], strings.ReplaceAll(m[3], `"`, "")
		person := func(email string) bool {
			if value == "none" {
				return email == ""
			}
			u := a.userByEmail(email)
			return strings.EqualFold(email, value) || u != nil && (strings.EqualFold(u.Name, value) || strconv.Itoa(u.ID) == value)
		}
		switch m[1] {
		case "type":
			tests = append(tests, func(*Ticket) bool { return value == "ticket" })
		case "status":
			want := slices.Index(ticketStates, value)
			tests = append(tests, func(t *Ticket) bool { return compares(slices.Index(ticketStates, t.state)-want, op) })
		case "priority":
			want := slices.Index(ticketPriorities, value)
			tests = append(tests, func(t *Ticket) bool { return compares(slices.Index(ticketPriorities, t.priority)-want, op) })
		case "assignee":
			tests = append(tests, func(t *Ticket) bool { return person(t.Assignee) })
		case "requester":
			tests = append(tests, func(t *Ticket) bool { return person(t.Requester) })
		case "tags":
			tests = append(tests, func(t *Ticket) bool { return slices.Contains(t.tags, strings.ToLower(value)) })
		case "group":
			group := 0
			for _, g := range helpdeskGroups {
				if strings.EqualFold(str(g["name"]), value) {
					group = g["id"].(int)
				}
			}
			tests = append(tests, func(t *Ticket) bool { return t.group == group })
		case "created", "updated", "solved":
			test, err := timeTest(op, value, now)
			if err != nil {
				return nil, err
			}
			tests = append(tests, func(t *Ticket) bool {
				at := map[string]time.Time{"updated": t.updated, "solved": t.solved}[m[1]]
				if m[1] == "created" {
					at, _ = time.Parse(time.RFC3339, t.Created)
				}
				return !at.IsZero() && test(at)
			})
		default:
			return nil, &zendeskError{http.StatusUnprocessableEntity, "invalid", "Invalid search: this helpdesk does not know " + m[1]}
		}
	}
	found := []*Ticket{}
	for i := range a.tickets {
		if !slices.ContainsFunc(tests, func(test func(*Ticket) bool) bool { return !test(&a.tickets[i]) }) {
			found = append(found, &a.tickets[i])
		}
	}
	return found, nil
}

var searchAge = regexp.MustCompile(`^([0-9]+)(hours?|days?|weeks?)$`)

// timeTest is the test for a date such as 2026-12-01, of which the whole day counts, or an age such
// as 3days.
func timeTest(op, value string, now time.Time) (func(time.Time) bool, *zendeskError) {
	if m := searchAge.FindStringSubmatch(value); m != nil {
		n, _ := strconv.Atoi(m[1])
		unit := map[string]time.Duration{"hour": time.Hour, "day": 24 * time.Hour, "week": 7 * 24 * time.Hour}[strings.TrimSuffix(m[2], "s")]
		limit := now.Add(-time.Duration(n) * unit)
		return func(at time.Time) bool { return compares(at.Compare(limit), op) }, nil
	}
	day, err := time.Parse(time.DateOnly, value)
	if err != nil {
		return nil, &zendeskError{http.StatusUnprocessableEntity, "invalid", "Invalid search: " + value + " is not a date"}
	}
	return func(at time.Time) bool { return compares(at.UTC().Truncate(24*time.Hour).Compare(day), op) }, nil
}

// compares says whether a comparison that came out as c (negative, zero or positive) meets op.
func compares(c int, op string) bool {
	switch op {
	case "<":
		return c < 0
	case "<=":
		return c <= 0
	case ">":
		return c > 0
	case ">=":
		return c >= 0
	}
	return c == 0
}

// cursorPage is one page of a list, with a cursor for the next: page[size] and page[after].
func cursorPage[T any](q url.Values, key string, all []T) map[string]any {
	size, err := strconv.Atoi(q.Get("page[size]"))
	if err != nil || size < 1 || size > 100 {
		size = 100
	}
	from, _ := strconv.Atoi(q.Get("page[after]"))
	from = min(max(from, 0), len(all))
	to := min(from+size, len(all))
	return map[string]any{key: append([]T{}, all[from:to]...),
		"meta": map[string]any{"has_more": to < len(all), "after_cursor": strconv.Itoa(to)}}
}

// numberedPage is one page of a list, with the address of the next: page and per_page.
func numberedPage[T any](r *http.Request, key string, all []T) map[string]any {
	q := r.URL.Query()
	size, err := strconv.Atoi(q.Get("per_page"))
	if err != nil || size < 1 || size > 100 {
		size = 100
	}
	page, _ := strconv.Atoi(q.Get("page"))
	page = min(max(page, 1), len(all)/size+1)
	from, to := (page-1)*size, min(page*size, len(all))
	out := map[string]any{key: append([]T{}, all[from:to]...), "count": len(all), "next_page": nil}
	if to < len(all) {
		q.Set("page", strconv.Itoa(page+1))
		out["next_page"] = "http://" + r.Host + r.URL.Path + "?" + q.Encode()
	}
	return out
}

// object and number read a value from a decoded JSON body, or nothing when it is of another kind.
func object(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func number(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case string:
		i, _ := strconv.Atoi(n)
		return i
	}
	return 0
}
