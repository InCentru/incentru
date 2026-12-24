// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package demo

import (
	"fmt"
	"html"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

type wpUser struct {
	ID         int
	Username   string
	Name       string
	Email      string
	Roles      []string
	Registered time.Time
}

type wpPost struct {
	ID       int
	Type     string // post or page
	Status   string // publish, draft, future, pending, private or trash
	Slug     string
	Title    string
	Content  string
	Excerpt  string
	Author   int
	Date     time.Time
	Modified time.Time
}

type wpComment struct {
	ID          int
	Post        int
	AuthorName  string
	AuthorEmail string
	AuthorIP    string
	Content     string
	Date        time.Time
	Status      string // hold, approved, spam or trash
}

type wpMedia struct {
	ID    int
	Title string
	File  string
	Mime  string
	Size  int
	Post  int
	Date  time.Time
}

type wpPlugin struct {
	Plugin, Name, Version, Status, RequiresWP, RequiresPHP, Author, Description string
}

type wpTheme struct {
	Stylesheet, Name, Version, Status, RequiresWP, RequiresPHP, Author string
}

type wpData struct {
	users    []*wpUser
	posts    []*wpPost
	comments []*wpComment
	media    []*wpMedia
	plugins  []*wpPlugin
	themes   []*wpTheme
	health   map[string]string // test name: status
	nextID   int
}

func days(n int) time.Duration { return time.Duration(n) * 24 * time.Hour }

// seedWordPress fills the website with invented content: staff accounts, one of them of an editor
// who is no longer in the directory, a few suspicious sign-ups from the last week, pages and posts, comments waiting for moderation (some of them
// spam), files nothing uses, plugins and themes.
func seedWordPress(now time.Time) wpData {
	d := wpData{nextID: 200}
	at := func(daysAgo, hour int) time.Time {
		t := now.Add(-days(daysAgo))
		return time.Date(t.Year(), t.Month(), t.Day(), hour, 0, 0, 0, time.UTC)
	}
	staff := []struct {
		uid, role string
		ago       int
	}{
		{"lena.hartmann", "administrator", 900}, {"priya.nair", "editor", 610},
		{"ines.duarte", "editor", 420}, {"mei.chen", "author", 300}, {FormerUser, "editor", 760},
	}
	for i, st := range staff {
		name := formerName
		for _, p := range people {
			if p.uid == st.uid {
				name = p.given + " " + p.family
			}
		}
		username := strings.ReplaceAll(st.uid, ".", "-")
		if i == 0 {
			username = SiteUser
		}
		d.users = append(d.users, &wpUser{ID: i + 1, Username: username, Name: name, Email: Email(st.uid),
			Roles: []string{st.role}, Registered: at(st.ago, 9)})
	}
	subscribers := []struct {
		username, name, email string
		ago                   int
	}{
		{"clara.weiss", "Clara Weiss", "clara.weiss@example.net", 240},
		{"martin.kovac", "Martin Kovac", "martin.kovac@example.com", 150},
		{"aiko.tanaka", "Aiko Tanaka", "aiko.tanaka@example.net", 75},
		{"best-deals-4471", "best-deals-4471", "best.deals.4471@example.net", 6},
		{"seo-rank-fast", "SEO Rank Fast", "rank.fast.seo@example.com", 4},
		{"crypto-win-88", "crypto-win-88", "crypto.win.88@example.net", 2},
		{"xx-promo-2207", "xx promo", "promo2207@example.com", 1},
	}
	for i, u := range subscribers {
		d.users = append(d.users, &wpUser{ID: 10 + i, Username: u.username, Name: u.name, Email: u.email,
			Roles: []string{"subscriber"}, Registered: at(u.ago, 3+i)})
	}

	page := func(id int, status, slug, title, content string, ago int) *wpPost {
		return &wpPost{ID: id, Type: "page", Status: status, Slug: slug, Title: title, Content: content,
			Author: 1, Date: at(ago, 10), Modified: at(ago/2, 11)}
	}
	post := func(id int, status, slug, title, excerpt, content string, ago, author int) *wpPost {
		return &wpPost{ID: id, Type: "post", Status: status, Slug: slug, Title: title, Excerpt: excerpt,
			Content: content, Author: author, Date: at(ago, 8), Modified: at(max(ago, 0), 9)}
	}
	d.posts = []*wpPost{
		page(2, "publish", "home", "Home", "<p>Notebooks, mugs and bags, made in small batches.</p>", 400),
		page(3, "publish", "about-us", "About us",
			"<p>Example Org is a small workshop making paper goods and kitchenware. Twelve of us design, make and pack everything.</p>", 400),
		page(4, "publish", "contact", "Contact",
			"<p>Write to hello@example.org or call +1 555 0100, Monday to Friday, 9:00 to 17:00.</p>", 400),
		page(5, "publish", "shop", "Shop", "<p>Everything we make, sent within two working days.</p>", 380),
		page(6, "publish", "delivery", "Delivery and returns",
			"<p>We send orders within two working days. Delivery costs €4.90 and is free over €50.</p>\n<p>You can return anything within 30 days. Write to us and we will send a label.</p>", 380),
		page(7, "draft", "winter-opening-hours", "Winter opening hours",
			"<p>Between Christmas and New Year the workshop is closed. Orders placed then are sent from 2 January.</p>", 3),
		post(20, "publish", "new-enamel-mugs", "Our new enamel mugs are here",
			"Light, tough and made for the garden.",
			"<p>Light, tough and made for the garden. The new enamel mugs come in three colours.</p>", 55, 3),
		post(21, "publish", "how-we-pack-orders", "How we pack your orders",
			"Paper tape, no plastic, and a note from whoever packed it.",
			"<p>Paper tape, no plastic, and a handwritten note from whoever packed your order.</p>", 40, 2),
		post(22, "publish", "dot-grid-ideas", "Five ways to use a dot grid notebook", "",
			"<p>Plans, sketches, habit trackers, recipes and lists: a dot grid page takes them all.</p>", 21, 4),
		post(23, "publish", "holiday-delivery-dates", "Holiday delivery dates",
			"Order by the 18th for delivery before the holidays.",
			"<p>Order by the 18th for delivery before the holidays. We will be back on 2 January.</p>", 6, 2),
		post(24, "draft", "spring-catalogue-preview", "Spring catalogue preview", "",
			"<p>A first look at what we are making for spring.</p>", 2, 3),
		{ID: 25, Type: "post", Status: "future", Slug: "new-year-new-notebooks", Title: "New year, new notebooks",
			Content: "<p>Our 2027 notebooks arrive in January.</p>", Author: 2, Date: at(-5, 9), Modified: at(1, 9)},
	}

	comment := func(id, post int, name, email, ip, content string, ago int, status string) *wpComment {
		return &wpComment{ID: id, Post: post, AuthorName: name, AuthorEmail: email, AuthorIP: ip,
			Content: content, Date: at(ago, 12+id%8), Status: status}
	}
	d.comments = []*wpComment{
		comment(1, 20, "Clara Weiss", "clara.weiss@example.net", "192.0.2.10", "Love the green one. Do they go in the dishwasher?", 50, "approved"),
		comment(2, 20, "Mei Chen", Email("mei.chen"), "192.0.2.20", "Yes, they do, on the top shelf.", 49, "approved"),
		comment(3, 21, "Martin Kovac", "martin.kovac@example.com", "198.51.100.7", "The note in my parcel made my day.", 35, "approved"),
		comment(4, 22, "Aiko Tanaka", "aiko.tanaka@example.net", "203.0.113.42", "I use mine for garden plans. Great paper.", 18, "approved"),
		comment(5, 23, "Noah Fischer", "noah.fischer@example.com", "198.51.100.23", "Will an order on the 19th still arrive in time?", 2, "hold"),
		comment(6, 22, "Grace Owusu", "grace.owusu@example.net", "203.0.113.8", "Do you sell refills for the A5 notebook?", 1, "hold"),
		comment(7, 20, "Best Deals", "best.deals.4471@example.net", "198.51.100.200",
			"Cheap watches and bags!!! Best prices online, visit https://deals.example.net/now", 3, "hold"),
		comment(8, 21, "SEO Expert", "rank.fast.seo@example.com", "198.51.100.201",
			"Great post. I can bring your site to the first page of search results in 7 days, see https://seo.example.com", 2, "hold"),
		comment(9, 22, "winner", "crypto.win.88@example.net", "198.51.100.202",
			"Congratulations, you have been selected! Claim your prize at https://prize.example.net", 1, "hold"),
		comment(10, 23, "promo", "promo2207@example.com", "198.51.100.203", "Buy followers cheap https://promo.example.com", 8, "spam"),
	}

	file := func(id int, title, name, mime string, size, post, ago int) *wpMedia {
		return &wpMedia{ID: id, Title: title, File: name, Mime: mime, Size: size, Post: post, Date: at(ago, 14)}
	}
	d.media = []*wpMedia{
		file(40, "Enamel mugs", "enamel-mugs.jpg", "image/jpeg", 412_330, 20, 55),
		file(41, "Packing table", "packing-table.jpg", "image/jpeg", 655_120, 21, 40),
		file(42, "Dot grid notebook", "dot-grid-notebook.jpg", "image/jpeg", 380_904, 22, 21),
		file(43, "Delivery map", "delivery-map.png", "image/png", 220_416, 6, 380),
		file(44, "Old summer banner", "summer-banner-old.png", "image/png", 2_310_552, 0, 210),
		file(45, "Workshop tour", "workshop-tour.mp4", "video/mp4", 14_680_064, 0, 90),
	}

	d.plugins = []*wpPlugin{
		{"woocommerce/woocommerce", "WooCommerce", "9.4.2", "active", "6.5", "7.4", "Automattic", "An online shop for WordPress."},
		{"example-forms/example-forms", "Example Forms", "3.1.0", "active", "6.0", "7.4", "Example Plugins", "Contact forms."},
		{"simple-backup/simple-backup", "Simple Backup", "2.4.1", "active", "5.9", "7.4", "Example Plugins", "Nightly backups of the site."},
		{"spam-shield/spam-shield", "Spam Shield", "5.0.3", "active", "6.2", "7.4", "Example Plugins", "Catches spam comments."},
		{"image-squeeze/image-squeeze", "Image Squeeze", "1.8.0", "active", "6.1", "7.4", "Example Plugins", "Makes uploaded images smaller."},
		{"old-slider/old-slider", "Old Slider", "1.2.0", "inactive", "4.9", "5.6", "Example Plugins", "A picture carousel for the home page."},
	}
	d.themes = []*wpTheme{
		{"example-theme", "Example Theme", "2.3.0", "active", "6.3", "7.4", "Example Org"},
		{"plain-paper", "Plain Paper", "1.0.4", "inactive", "5.8", "7.2", "Example Themes"},
	}
	d.health = map[string]string{
		"background-updates": "critical", "loopback-requests": "good", "https-status": "recommended",
		"dotorg-communication": "good", "authorization-header": "good", "page-cache": "good",
	}
	return d
}

var healthLabels = map[string]map[string]string{
	"background-updates": {"good": "Background updates are working",
		"critical": "Background updates are not working as expected"},
	"loopback-requests":    {"good": "Your site can perform loopback requests"},
	"https-status":         {"recommended": "Your website does not use HTTPS everywhere"},
	"dotorg-communication": {"good": "Can communicate with WordPress.org"},
	"authorization-header": {"good": "The Authorization header is working as expected"},
	"page-cache":           {"good": "Page cache is detected and the server response time is good"},
}

func (u *wpUser) show(base string) any {
	return map[string]any{"id": u.ID, "username": u.Username, "name": u.Name, "email": u.Email,
		"slug": u.Username, "roles": u.Roles, "link": base + "/author/" + u.Username + "/",
		"registered_date": u.Registered.Format("2006-01-02T15:04:05+00:00")}
}

func (p *wpPost) link(base string) string {
	if p.Status != "publish" {
		key := "p"
		if p.Type == "page" {
			key = "page_id"
		}
		return fmt.Sprintf("%s/?%s=%d", base, key, p.ID)
	}
	if p.Slug == "home" {
		return base + "/"
	}
	return base + "/" + p.Slug + "/"
}

func (p *wpPost) show(base string) any {
	return map[string]any{"id": p.ID, "type": p.Type, "status": p.Status, "slug": p.Slug,
		"date": wpDate(p.Date), "date_gmt": wpDate(p.Date), "modified": wpDate(p.Modified),
		"modified_gmt": wpDate(p.Modified), "link": p.link(base), "author": p.Author,
		"title":   map[string]any{"raw": p.Title, "rendered": html.EscapeString(p.Title)},
		"content": map[string]any{"raw": p.Content, "rendered": p.Content},
		"excerpt": map[string]any{"raw": p.Excerpt, "rendered": "<p>" + html.EscapeString(p.Excerpt) + "</p>"}}
}

func (c *wpComment) show(base string) any {
	return map[string]any{"id": c.ID, "post": c.Post, "author_name": c.AuthorName, "author_email": c.AuthorEmail,
		"author_ip": c.AuthorIP, "date": wpDate(c.Date), "date_gmt": wpDate(c.Date), "status": c.Status,
		"link":    fmt.Sprintf("%s/?p=%d#comment-%d", base, c.Post, c.ID),
		"content": map[string]any{"raw": c.Content, "rendered": "<p>" + html.EscapeString(c.Content) + "</p>"}}
}

func (m *wpMedia) show(base string) any {
	url := fmt.Sprintf("%s/wp-content/uploads/%s/%s", base, m.Date.Format("2006/01"), m.File)
	return map[string]any{"id": m.ID, "date": wpDate(m.Date), "date_gmt": wpDate(m.Date),
		"modified": wpDate(m.Date), "modified_gmt": wpDate(m.Date), "post": m.Post, "source_url": url,
		"mime_type": m.Mime, "media_type": strings.Split(m.Mime, "/")[0], "link": url,
		"title":         map[string]any{"raw": m.Title, "rendered": html.EscapeString(m.Title)},
		"media_details": map[string]any{"filesize": m.Size}}
}

func (p *wpPlugin) show() any {
	return map[string]any{"plugin": p.Plugin, "name": p.Name, "version": p.Version, "status": p.Status,
		"requires_wp": p.RequiresWP, "requires_php": p.RequiresPHP, "author": p.Author, "network_only": false,
		"description": map[string]any{"raw": p.Description, "rendered": p.Description}}
}

func (t *wpTheme) show() any {
	return map[string]any{"stylesheet": t.Stylesheet, "template": t.Stylesheet, "version": t.Version,
		"status": t.Status, "requires_wp": t.RequiresWP, "requires_php": t.RequiresPHP,
		"name":   map[string]any{"raw": t.Name, "rendered": t.Name},
		"author": map[string]any{"raw": t.Author, "rendered": t.Author}}
}

// serveWordPress answers the WordPress REST API, path being what follows /wp-json.
func (s *Site) serveWordPress(w http.ResponseWriter, r *http.Request, path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	base := siteURL(r)
	q := r.URL.Query()
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 4 && parts[0] == "wp-site-health" && parts[2] == "tests" && r.Method == http.MethodGet {
		status, ok := s.wp.health[parts[3]]
		if !ok {
			wpError(w, http.StatusNotFound, "rest_no_route", "No route was found matching the URL and request method.")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"label": healthLabels[parts[3]][status], "status": status,
			"test": strings.ReplaceAll(parts[3], "-", "_")})
		return
	}
	if len(parts) < 3 {
		noRoute(w)
		return
	}
	rest := parts[3:]
	switch parts[2] {
	case "users":
		s.wpUsers(w, r, base, rest)
	case "posts", "pages":
		s.wpPosts(w, r, base, strings.TrimSuffix(parts[2], "s"), rest)
	case "comments":
		s.wpComments(w, r, base, rest)
	case "media":
		s.wpMedia(w, r, base, rest)
	case "plugins":
		s.wpPlugins(w, r, strings.Join(rest, "/"))
	case "themes":
		if r.Method != http.MethodGet || len(rest) > 0 {
			noRoute(w)
			return
		}
		out := []any{}
		for _, t := range s.wp.themes {
			if allowed(statusList(q.Get("status")), t.Status) {
				out = append(out, t.show())
			}
		}
		writeJSON(w, http.StatusOK, out)
	default:
		noRoute(w)
	}
}

func noRoute(w http.ResponseWriter) {
	wpError(w, http.StatusNotFound, "rest_no_route", "No route was found matching the URL and request method.")
}

func (s *Site) wpUsers(w http.ResponseWriter, r *http.Request, base string, rest []string) {
	q := r.URL.Query()
	if len(rest) == 0 {
		switch r.Method {
		case http.MethodGet:
			var list []*wpUser
			for _, u := range s.wp.users {
				if roles := q.Get("roles"); roles != "" && !slices.ContainsFunc(strings.Split(roles, ","), func(role string) bool { return slices.Contains(u.Roles, role) }) {
					continue
				}
				if sq := strings.Trim(q.Get("search"), "*"); sq != "" && !contains(u.Username+" "+u.Name+" "+u.Email, sq) {
					continue
				}
				list = append(list, u)
			}
			if q.Get("orderby") == "registered_date" {
				slices.SortStableFunc(list, func(a, b *wpUser) int { return a.Registered.Compare(b.Registered) })
				if q.Get("order") != "asc" {
					slices.Reverse(list)
				}
			}
			writePage(w, r, list, func(u *wpUser) any { return u.show(base) })
		case http.MethodPost:
			body, err := readBody(r)
			if err != nil {
				wpError(w, http.StatusBadRequest, "rest_invalid_json", "The request body is not valid JSON.")
				return
			}
			username, email := str(body["username"]), str(body["email"])
			if username == "" || email == "" {
				wpError(w, http.StatusBadRequest, "rest_missing_callback_param", "Missing parameter(s): username, email")
				return
			}
			for _, u := range s.wp.users {
				if strings.EqualFold(u.Username, username) || strings.EqualFold(u.Email, email) {
					wpError(w, http.StatusBadRequest, "existing_user_login", "Sorry, that username or email address already exists!")
					return
				}
			}
			roles := []string{"subscriber"}
			if list, ok := body["roles"].([]any); ok && len(list) > 0 {
				roles = []string{str(list[0])}
			}
			name := str(body["name"])
			if name == "" {
				name = username
			}
			s.wp.nextID++
			u := &wpUser{ID: s.wp.nextID, Username: username, Name: name, Email: email, Roles: roles, Registered: time.Now().UTC()}
			s.wp.users = append(s.wp.users, u)
			s.log("website: added the user %s (%s) as %s", username, email, roles[0])
			writeJSON(w, http.StatusCreated, u.show(base))
		default:
			noRoute(w)
		}
		return
	}
	var u *wpUser
	if rest[0] == "me" {
		u = s.wp.users[0]
	} else if id, err := strconv.Atoi(rest[0]); err == nil {
		for _, x := range s.wp.users {
			if x.ID == id {
				u = x
			}
		}
	}
	if u == nil || len(rest) > 1 {
		wpError(w, http.StatusNotFound, "rest_user_invalid_id", "Invalid user ID.")
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, u.show(base))
	case http.MethodPost, http.MethodPut:
		body, err := readBody(r)
		if err != nil {
			wpError(w, http.StatusBadRequest, "rest_invalid_json", "The request body is not valid JSON.")
			return
		}
		if list, ok := body["roles"].([]any); ok && len(list) > 0 {
			u.Roles = []string{str(list[0])}
			s.log("website: %s is now %s", u.Username, u.Roles[0])
		}
		if _, ok := body["password"]; ok {
			s.log("website: set a new password for %s", u.Username)
		}
		if v, ok := body["email"]; ok {
			u.Email = str(v)
			s.log("website: %s's email is now %s", u.Username, u.Email)
		}
		writeJSON(w, http.StatusOK, u.show(base))
	case http.MethodDelete:
		if u == s.wp.users[0] {
			wpError(w, http.StatusBadRequest, "rest_user_invalid_reassign", "You cannot delete your own account here.")
			return
		}
		previous := u.show(base)
		reassign, _ := strconv.Atoi(r.URL.Query().Get("reassign"))
		for i := 0; i < len(s.wp.posts); i++ {
			if p := s.wp.posts[i]; p.Author == u.ID {
				if reassign > 0 {
					p.Author = reassign
				} else {
					s.wp.posts = slices.Delete(s.wp.posts, i, i+1)
					i--
				}
			}
		}
		s.wp.users = slices.DeleteFunc(s.wp.users, func(x *wpUser) bool { return x == u })
		s.log("website: removed the user %s", u.Username)
		writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "previous": previous})
	default:
		noRoute(w)
	}
}

func (s *Site) wpPosts(w http.ResponseWriter, r *http.Request, base, kind string, rest []string) {
	q := r.URL.Query()
	if len(rest) == 0 {
		switch r.Method {
		case http.MethodGet:
			statuses := statusList(q.Get("status"))
			if q.Get("status") == "" {
				statuses = []string{"publish"}
			}
			modified, hasModified := parseWPDate(q.Get("modified_after"))
			after, hasAfter := parseWPDate(q.Get("after"))
			before, hasBefore := parseWPDate(q.Get("before"))
			var list []*wpPost
			for _, p := range s.wp.posts {
				if p.Type != kind || (statuses == nil && p.Status == "trash") || !allowed(statuses, p.Status) {
					continue
				}
				if sq := q.Get("search"); sq != "" && !contains(p.Title+" "+p.Content, sq) {
					continue
				}
				if (hasModified && !p.Modified.After(modified)) || (hasAfter && !p.Date.After(after)) ||
					(hasBefore && !p.Date.Before(before)) {
					continue
				}
				list = append(list, p)
			}
			slices.SortStableFunc(list, func(a, b *wpPost) int { return b.Date.Compare(a.Date) })
			writePage(w, r, list, func(p *wpPost) any { return p.show(base) })
		case http.MethodPost:
			body, err := readBody(r)
			if err != nil {
				wpError(w, http.StatusBadRequest, "rest_invalid_json", "The request body is not valid JSON.")
				return
			}
			now := time.Now().UTC().Truncate(time.Second)
			s.wp.nextID++
			p := &wpPost{ID: s.wp.nextID, Type: kind, Status: "draft", Author: 1, Date: now, Modified: now}
			s.applyPost(p, body)
			if p.Slug == "" {
				p.Slug = slugOf(p.Title, p.ID)
			}
			s.wp.posts = append(s.wp.posts, p)
			s.log("website: added the %s %q as %s", kind, p.Title, p.Status)
			writeJSON(w, http.StatusCreated, p.show(base))
		default:
			noRoute(w)
		}
		return
	}
	var p *wpPost
	if id, err := strconv.Atoi(rest[0]); err == nil && len(rest) == 1 {
		for _, x := range s.wp.posts {
			if x.ID == id && x.Type == kind {
				p = x
			}
		}
	}
	if p == nil {
		wpError(w, http.StatusNotFound, "rest_post_invalid_id", "Invalid post ID.")
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, p.show(base))
	case http.MethodPost, http.MethodPut:
		body, err := readBody(r)
		if err != nil {
			wpError(w, http.StatusBadRequest, "rest_invalid_json", "The request body is not valid JSON.")
			return
		}
		s.applyPost(p, body)
		p.Modified = time.Now().UTC().Truncate(time.Second)
		s.log("website: changed the %s %q (%s)", kind, p.Title, p.Status)
		writeJSON(w, http.StatusOK, p.show(base))
	case http.MethodDelete:
		previous := p.show(base)
		if boolOf(q.Get("force")) {
			s.wp.posts = slices.DeleteFunc(s.wp.posts, func(x *wpPost) bool { return x == p })
		} else {
			p.Status = "trash"
		}
		s.log("website: deleted the %s %q", kind, p.Title)
		writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "previous": previous})
	default:
		noRoute(w)
	}
}

func (s *Site) applyPost(p *wpPost, body map[string]any) {
	text := func(v any) string {
		if m, ok := v.(map[string]any); ok {
			return str(m["raw"])
		}
		return str(v)
	}
	if v, ok := body["title"]; ok {
		p.Title = text(v)
	}
	if v, ok := body["content"]; ok {
		p.Content = text(v)
	}
	if v, ok := body["excerpt"]; ok {
		p.Excerpt = text(v)
	}
	if v, ok := body["slug"]; ok && str(v) != "" {
		p.Slug = str(v)
	}
	if v, ok := body["status"]; ok && str(v) != "" {
		p.Status = str(v)
	}
	if t, ok := parseWPDate(str(body["date"])); ok {
		p.Date = t
	}
	if p.Status == "publish" && p.Slug == "" {
		p.Slug = slugOf(p.Title, p.ID)
	}
}

func slugOf(title string, id int) string {
	var b strings.Builder
	for _, r := range strings.ToLower(title) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	if slug := strings.Trim(b.String(), "-"); slug != "" {
		return slug
	}
	return strconv.Itoa(id)
}

func (s *Site) wpComments(w http.ResponseWriter, r *http.Request, base string, rest []string) {
	q := r.URL.Query()
	if len(rest) == 0 {
		if r.Method != http.MethodGet {
			noRoute(w)
			return
		}
		status := q.Get("status")
		if status == "" {
			status = "approve"
		}
		after, hasAfter := parseWPDate(q.Get("after"))
		before, hasBefore := parseWPDate(q.Get("before"))
		post, _ := strconv.Atoi(q.Get("post"))
		var list []*wpComment
		for _, c := range s.wp.comments {
			switch status {
			case "all":
				if c.Status != "hold" && c.Status != "approved" {
					continue
				}
			case "approve", "approved":
				if c.Status != "approved" {
					continue
				}
			default:
				if c.Status != status {
					continue
				}
			}
			if (hasAfter && !c.Date.After(after)) || (hasBefore && !c.Date.Before(before)) || (post > 0 && c.Post != post) {
				continue
			}
			if sq := q.Get("search"); sq != "" && !contains(c.AuthorName+" "+c.AuthorEmail+" "+c.Content, sq) {
				continue
			}
			list = append(list, c)
		}
		slices.SortStableFunc(list, func(a, b *wpComment) int { return b.Date.Compare(a.Date) })
		writePage(w, r, list, func(c *wpComment) any { return c.show(base) })
		return
	}
	var c *wpComment
	if id, err := strconv.Atoi(rest[0]); err == nil && len(rest) == 1 {
		for _, x := range s.wp.comments {
			if x.ID == id {
				c = x
			}
		}
	}
	if c == nil {
		wpError(w, http.StatusNotFound, "rest_comment_invalid_id", "Invalid comment ID.")
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, c.show(base))
	case http.MethodPost, http.MethodPut:
		body, err := readBody(r)
		if err != nil {
			wpError(w, http.StatusBadRequest, "rest_invalid_json", "The request body is not valid JSON.")
			return
		}
		switch str(body["status"]) {
		case "approve", "approved", "1":
			c.Status = "approved"
		case "hold", "0":
			c.Status = "hold"
		case "spam":
			c.Status = "spam"
		case "trash":
			c.Status = "trash"
		}
		if v, ok := body["content"]; ok {
			c.Content = str(v)
		}
		s.log("website: comment %d by %s is now %s", c.ID, c.AuthorName, c.Status)
		writeJSON(w, http.StatusOK, c.show(base))
	case http.MethodDelete:
		previous := c.show(base)
		if boolOf(q.Get("force")) {
			s.wp.comments = slices.DeleteFunc(s.wp.comments, func(x *wpComment) bool { return x == c })
			s.log("website: deleted comment %d by %s", c.ID, c.AuthorName)
		} else {
			c.Status = "trash"
			s.log("website: moved comment %d by %s to the bin", c.ID, c.AuthorName)
		}
		writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "previous": previous})
	default:
		noRoute(w)
	}
}

func (s *Site) wpMedia(w http.ResponseWriter, r *http.Request, base string, rest []string) {
	q := r.URL.Query()
	if len(rest) == 0 {
		if r.Method != http.MethodGet {
			noRoute(w)
			return
		}
		after, hasAfter := parseWPDate(q.Get("modified_after"))
		var list []*wpMedia
		for _, m := range s.wp.media {
			if parent := q.Get("parent"); parent != "" && strconv.Itoa(m.Post) != parent {
				continue
			}
			if mt := q.Get("media_type"); mt != "" && !strings.HasPrefix(m.Mime, mt+"/") {
				continue
			}
			if hasAfter && !m.Date.After(after) {
				continue
			}
			list = append(list, m)
		}
		slices.SortStableFunc(list, func(a, b *wpMedia) int { return b.Date.Compare(a.Date) })
		writePage(w, r, list, func(m *wpMedia) any { return m.show(base) })
		return
	}
	var m *wpMedia
	if id, err := strconv.Atoi(rest[0]); err == nil && len(rest) == 1 {
		for _, x := range s.wp.media {
			if x.ID == id {
				m = x
			}
		}
	}
	if m == nil {
		wpError(w, http.StatusNotFound, "rest_post_invalid_id", "Invalid post ID.")
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, m.show(base))
	case http.MethodDelete:
		previous := m.show(base)
		s.wp.media = slices.DeleteFunc(s.wp.media, func(x *wpMedia) bool { return x == m })
		s.log("website: deleted the file %s", m.File)
		writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "previous": previous})
	default:
		noRoute(w)
	}
}

func (s *Site) wpPlugins(w http.ResponseWriter, r *http.Request, id string) {
	if id == "" {
		if r.Method != http.MethodGet {
			noRoute(w)
			return
		}
		out := []any{}
		for _, p := range s.wp.plugins {
			if allowed(statusList(r.URL.Query().Get("status")), p.Status) {
				out = append(out, p.show())
			}
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	var p *wpPlugin
	for _, x := range s.wp.plugins {
		if x.Plugin == id {
			p = x
		}
	}
	if p == nil {
		wpError(w, http.StatusNotFound, "rest_plugin_not_found", "Plugin not found.")
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, p.show())
	case http.MethodPost, http.MethodPut:
		body, err := readBody(r)
		if err != nil {
			wpError(w, http.StatusBadRequest, "rest_invalid_json", "The request body is not valid JSON.")
			return
		}
		if st := str(body["status"]); st == "active" || st == "inactive" {
			p.Status = st
			s.log("website: the plugin %s is now %s", p.Name, st)
		}
		writeJSON(w, http.StatusOK, p.show())
	default:
		noRoute(w)
	}
}
