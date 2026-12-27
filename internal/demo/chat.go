// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package demo

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ChatDescription says what the chat holds, for the demo connection's description.
const ChatDescription = `Example Org's chat, which answers like Mattermost: one team with a few channels that the people in
the company directory talk in. Announcements go to the channel Town Square.`

// AnnouncementChannel is the id of Town Square, the channel everybody is in, and ChatTeam the id of
// the chat's one team.
var (
	AnnouncementChannel = chatID("channel town-square")
	ChatTeam            = chatID("team example-org")
)

// Chat is Example Org's chat: one team, its channels and who is in them. It answers under /chat as
// Mattermost does. Messages are logged, not kept.
type Chat struct {
	// Key is the access token callers send as a bearer token. Without one nobody gets in.
	Key string
	// Log is told about each change, with the values received.
	Log func(format string, a ...any)

	mu       sync.Mutex
	now      time.Time
	users    []*chatUser
	channels []*chatChannel
	outside  map[string]bool // the ids of people who are not in the team
	posts    int
}

type chatUser struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Email    string `json:"email"`
	First    string `json:"first_name"`
	Last     string `json:"last_name"`
	Roles    string `json:"roles"`
	Created  int64  `json:"create_at"`
	Updated  int64  `json:"update_at"`
	Deleted  int64  `json:"delete_at"`
	TwoStep  bool   `json:"mfa_active,omitempty"` // left out when off, as Mattermost does
}

type chatChannel struct {
	ID       string `json:"id"`
	Team     string `json:"team_id"`
	TeamName string `json:"team_display_name"`
	Type     string `json:"type"` // O for open, P for private
	Name     string `json:"name"`
	Title    string `json:"display_name"`
	Header   string `json:"header"`
	Purpose  string `json:"purpose"`
	Created  int64  `json:"create_at"`
	Updated  int64  `json:"update_at"`
	Deleted  int64  `json:"delete_at"`
	LastPost int64  `json:"last_post_at"`

	members []string
}

// chatID makes an id in Mattermost's form, 26 letters and digits, the same for the same text every
// time.
func chatID(text string) string {
	sum := sha256.Sum256([]byte(text))
	return strings.ToLower(base32.StdEncoding.EncodeToString(sum[:]))[:26]
}

var chatTeam = map[string]any{"id": ChatTeam, "name": "example-org", "display_name": "Example Org", "type": "I", "delete_at": 0}

// NewChat returns the chat as it is at now. Nothing has been posted in one of its channels for months.
func NewChat(now time.Time) *Chat {
	c := &Chat{now: now, outside: map[string]bool{}}
	for i, p := range people {
		c.addUser(p.uid, p.given, p.family, now.Add(-days(400-10*i))).TwoStep = true
	}
	off := c.user(contractEnded)
	off.Deleted = now.Add(-days(12)).UnixMilli()
	off.Updated = off.Deleted
	c.user("hana.sato").Roles += " system_admin"
	for _, ch := range []struct {
		name, title, kind, purpose, department string
		quiet                                  time.Duration // since the last message
	}{
		{"town-square", "Town Square", "O", "News for everybody", "", 20 * time.Hour},
		{"engineering", "Engineering", "O", "Building and running things", "Engineering", 2 * time.Hour},
		{"sales", "Sales", "O", "Customers and orders", "Sales", 5 * time.Hour},
		{"summer-party", "Summer party", "O", "Planning the summer party", "People", days(170)},
		{"management", "Management", "P", "", "Management", days(3)},
	} {
		made := now.Add(-days(380)).UnixMilli()
		out := &chatChannel{ID: chatID("channel " + ch.name), Team: ChatTeam, TeamName: "Example Org", Type: ch.kind,
			Name: ch.name, Title: ch.title, Purpose: ch.purpose, Created: made, Updated: made, LastPost: now.Add(-ch.quiet).UnixMilli()}
		for i, p := range people {
			if ch.department == "" || ch.department == p.department {
				out.members = append(out.members, c.users[i].ID)
			}
		}
		c.channels = append(c.channels, out)
	}
	return c
}

func (c *Chat) addUser(username, first, last string, created time.Time) *chatUser {
	u := &chatUser{ID: chatID("user " + username), Username: username, Email: Email(username), First: first, Last: last,
		Roles: "system_user", Created: created.UnixMilli(), Updated: created.UnixMilli()}
	c.users = append(c.users, u)
	return u
}

// addBusy adds the busy directory's people, all of them in Town Square.
func (c *Chat) addBusy() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range busyPeople - len(people) {
		given, family := busyName(i)
		u := c.addUser(busyUID(i), given, family, c.now.Add(-days(100+i)))
		u.TwoStep = true
		c.channels[0].members = append(c.channels[0].members, u.ID)
	}
}

// user is the account with the id, user name or email address.
func (c *Chat) user(key string) *chatUser {
	for _, u := range c.users {
		if u.ID == key || u.Username == key || strings.EqualFold(u.Email, key) {
			return u
		}
	}
	return nil
}

func (c *Chat) log(format string, v ...any) {
	if c.Log != nil {
		c.Log(format, v...)
	}
}

// chatPage is the part of a list that page and per_page ask for.
func chatPage[T any](r *http.Request, all []T) []T {
	size, err := strconv.Atoi(r.URL.Query().Get("per_page"))
	if err != nil || size < 1 || size > 200 {
		size = 200
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	from := min(max(page, 0)*size, len(all))
	return append([]T{}, all[from:min(from+size, len(all))]...)
}

func (c *Chat) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if c.Key == "" || subtle.ConstantTimeCompare([]byte(token), []byte(c.Key)) != 1 {
		c.refuse(w, http.StatusUnauthorized, "api.context.session_expired.app_error", "Invalid or expired session, please login again.")
		return
	}
	var body any
	if r.Method == http.MethodPost || r.Method == http.MethodPut {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil && r.ContentLength > 0 {
			c.refuse(w, http.StatusBadRequest, "api.context.invalid_body_param.app_error", "Send JSON.")
			return
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	path := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/chat/api/v4"), "/"), "/")
	switch path[0] {
	case "users":
		c.serveUsers(w, r, path[1:], body)
	case "teams":
		c.serveTeams(w, r, path[1:], object(body))
	case "channels":
		c.serveChannels(w, r, path[1:], object(body))
	case "posts":
		in := object(body)
		ch := c.channel(str(in["channel_id"]))
		if r.Method != http.MethodPost || ch == nil || ch.Deleted > 0 || str(in["message"]) == "" {
			c.refuse(w, http.StatusBadRequest, "api.post.create_post.app_error", "A message needs a text and a channel that is not archived.")
			return
		}
		now := time.Now().UnixMilli()
		ch.LastPost = now
		c.posts++
		c.log("chat: posted in %s: %q", ch.Title, str(in["message"]))
		writeJSON(w, http.StatusCreated, map[string]any{"id": chatID(fmt.Sprintf("post %d %d", c.posts, now)), "create_at": now,
			"user_id": c.user("hana.sato").ID, "channel_id": ch.ID, "root_id": str(in["root_id"]), "message": in["message"], "type": ""})
	default:
		c.missing(w)
	}
}

func (c *Chat) refuse(w http.ResponseWriter, status int, id, text string) {
	writeJSON(w, status, map[string]any{"id": id, "message": text, "status_code": status})
}

func (c *Chat) missing(w http.ResponseWriter) {
	c.refuse(w, http.StatusNotFound, "api.context.404.app_error", "Sorry, we could not find that.")
}

func (c *Chat) ok(w http.ResponseWriter) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "OK"})
}

func (c *Chat) serveUsers(w http.ResponseWriter, r *http.Request, path []string, body any) {
	switch {
	case len(path) == 0 && r.Method == http.MethodGet:
		c.log("chat: listed %d people", len(c.users))
		writeJSON(w, http.StatusOK, chatPage(r, c.users))
		return
	case len(path) == 0 && r.Method == http.MethodPost:
		in := object(body)
		username := strings.ToLower(str(in["username"]))
		if username == "" || str(in["password"]) == "" || c.user(username) != nil || c.user(str(in["email"])) != nil {
			c.refuse(w, http.StatusBadRequest, "app.user.save.username_exists.app_error", "An account with that username or email address already exists.")
			return
		}
		u := c.addUser(username, str(in["first_name"]), str(in["last_name"]), time.Now())
		u.Email = str(in["email"])
		c.outside[u.ID] = true
		c.log("chat: added %s", username)
		writeJSON(w, http.StatusCreated, u)
		return
	case len(path) == 1 && path[0] == "ids" && r.Method == http.MethodPost:
		ids, _ := body.([]any)
		found := []*chatUser{}
		for _, u := range c.users {
			if slices.Contains(ids, any(u.ID)) {
				found = append(found, u)
			}
		}
		writeJSON(w, http.StatusOK, found)
		return
	case len(path) == 0:
		c.missing(w)
		return
	}
	key, rest := path[0], path[1:]
	if (key == "email" || key == "username") && len(rest) == 1 {
		key, rest = rest[0], nil
	} else if key == "me" {
		key = "hana.sato"
	}
	u := c.user(key)
	if u == nil {
		c.missing(w)
		return
	}
	switch what := r.Method + " " + strings.Join(rest, "/"); {
	case what == "GET ":
		writeJSON(w, http.StatusOK, u)
	case what == "DELETE ", what == "PUT active":
		on := object(body)["active"] == true
		u.Updated, u.Deleted = time.Now().UnixMilli(), 0
		if !on {
			u.Deleted = u.Updated
		}
		c.log("chat: turned %s the account of %s", map[bool]string{true: "on", false: "off"}[on], u.Username)
		c.ok(w)
	case what == "GET teams":
		teams := []any{}
		if !c.outside[u.ID] {
			teams = append(teams, chatTeam)
		}
		writeJSON(w, http.StatusOK, teams)
	case r.Method == http.MethodGet && len(rest) == 3 && rest[0] == "teams" && rest[2] == "channels":
		in := []*chatChannel{}
		for _, ch := range c.channels {
			if ch.Deleted == 0 && slices.Contains(ch.members, u.ID) {
				in = append(in, ch)
			}
		}
		writeJSON(w, http.StatusOK, in)
	default:
		c.missing(w)
	}
}

func (c *Chat) serveTeams(w http.ResponseWriter, r *http.Request, path []string, in map[string]any) {
	if len(path) < 2 || path[0] != ChatTeam {
		c.missing(w)
		return
	}
	switch {
	case path[1] == "channels" && r.Method == http.MethodGet:
		archived := len(path) == 3 && path[2] == "deleted"
		found := []*chatChannel{}
		for _, ch := range c.channels {
			if ch.Type == "O" && (ch.Deleted > 0) == archived {
				found = append(found, ch)
			}
		}
		c.log("chat: listed %d channels", len(found))
		writeJSON(w, http.StatusOK, chatPage(r, found))
	case path[1] == "members":
		id := str(in["user_id"])
		if len(path) == 3 {
			id = path[2]
		}
		u := c.user(id)
		if u == nil || r.Method != http.MethodPost && c.outside[u.ID] {
			c.missing(w)
			return
		}
		switch r.Method {
		case http.MethodPost:
			delete(c.outside, u.ID)
			c.log("chat: added %s to the team", u.Username)
		case http.MethodDelete:
			c.outside[u.ID] = true
			for _, ch := range c.channels {
				ch.members = slices.DeleteFunc(ch.members, func(m string) bool { return m == u.ID })
			}
			c.log("chat: took %s out of the team", u.Username)
		}
		writeJSON(w, http.StatusOK, map[string]any{"team_id": path[0], "user_id": u.ID, "roles": "team_user", "delete_at": 0})
	default:
		c.missing(w)
	}
}

func (c *Chat) channel(id string) *chatChannel {
	for _, ch := range c.channels {
		if ch.ID == id {
			return ch
		}
	}
	return nil
}

func (c *Chat) serveChannels(w http.ResponseWriter, r *http.Request, path []string, in map[string]any) {
	if len(path) == 0 {
		found := []*chatChannel{}
		for _, ch := range c.channels {
			if ch.Deleted == 0 || r.URL.Query().Get("include_deleted") == "true" {
				found = append(found, ch)
			}
		}
		writeJSON(w, http.StatusOK, chatPage(r, found))
		return
	}
	ch := c.channel(path[0])
	if ch == nil {
		c.missing(w)
		return
	}
	now := time.Now().UnixMilli()
	member := func(id string) map[string]any {
		return map[string]any{"channel_id": ch.ID, "user_id": id, "roles": "channel_user", "scheme_admin": false}
	}
	switch what := r.Method + " " + strings.Join(path[1:], "/"); {
	case what == "GET ":
		writeJSON(w, http.StatusOK, ch)
	case what == "DELETE ":
		switch {
		case ch.Name == "town-square":
			c.refuse(w, http.StatusBadRequest, "api.channel.delete_channel.cannot.app_error", "Unable to delete the default channel town-square.")
		case ch.Deleted > 0:
			c.refuse(w, http.StatusBadRequest, "api.channel.delete_channel.deleted.app_error", "The channel has been archived or deleted.")
		default:
			ch.Deleted, ch.Updated = now, now
			c.log("chat: archived %s", ch.Title)
			c.ok(w)
		}
	case what == "POST restore":
		if ch.Deleted == 0 {
			c.refuse(w, http.StatusBadRequest, "api.channel.restore_channel.restored.app_error", "Unable to unarchive channel. The channel is not archived.")
			return
		}
		ch.Deleted, ch.Updated = 0, now
		c.log("chat: brought back %s", ch.Title)
		writeJSON(w, http.StatusOK, ch)
	case what == "PUT patch":
		if v, ok := in["header"].(string); ok {
			ch.Header = v
		}
		if v, ok := in["purpose"].(string); ok {
			ch.Purpose = v
		}
		ch.Updated = now
		c.log("chat: changed the topic of %s", ch.Title)
		writeJSON(w, http.StatusOK, ch)
	case what == "GET members":
		ms := []map[string]any{}
		for _, id := range chatPage(r, ch.members) {
			ms = append(ms, member(id))
		}
		writeJSON(w, http.StatusOK, ms)
	case what == "POST members":
		u := c.user(str(in["user_id"]))
		if u == nil || c.outside[u.ID] {
			c.missing(w)
			return
		}
		if !slices.Contains(ch.members, u.ID) {
			ch.members = append(ch.members, u.ID)
		}
		c.log("chat: added %s to %s", u.Username, ch.Title)
		writeJSON(w, http.StatusCreated, member(u.ID))
	case r.Method == http.MethodDelete && len(path) == 3 && path[1] == "members":
		if !slices.Contains(ch.members, path[2]) {
			c.missing(w)
			return
		}
		ch.members = slices.DeleteFunc(ch.members, func(m string) bool { return m == path[2] })
		c.log("chat: took %s out of %s", c.user(path[2]).Username, ch.Title)
		c.ok(w)
	default:
		c.missing(w)
	}
}
