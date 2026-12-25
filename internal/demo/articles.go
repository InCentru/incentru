// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package demo

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Article is a help article of Example Org's helpdesk, written for the people it serves.
type Article struct {
	ID    int    `json:"article_id"`
	Title string `json:"article_title"`
	Text  string `json:"article_text,omitempty"`
	URL   string `json:"article_url"`
}

var articles = []Article{
	{ID: 1, Title: "Set an alternative email for two-factor sign-in", Text: `Sign-in codes are sent to the alternative email on your account. ` +
		`If no code arrives, the account most likely has no alternative email set.

For the helpdesk:
- Look up the person's directory entry and check whether it has an alternative email.
- If it has none, ask the person for a private address they can reach, and add it to the entry.
- Ask them to sign in again; a new code is sent to that address within a minute.

Never send a code to an address the person did not give you themselves.`},
	{ID: 2, Title: "Reset your password", Text: `Open the sign-in page and choose "Forgot password". ` +
		`A reset link is sent to your work email and works for one hour. If your account is locked, the helpdesk can unlock it after checking who you are.`},
	{ID: 3, Title: "Connect to the VPN", Text: `Install the VPN app from the software portal and sign in with your work account. ` +
		`If the connection drops every hour, update the app; the helpdesk can check the office router if it keeps happening.`},
	{ID: 4, Title: "Request access to a shared dashboard", Text: `Ask the dashboard's owner for access, or open a helpdesk ticket naming the dashboard. ` +
		`Access is given to the person's directory group, so it follows them when they change teams.`},
}

// articleURL is where a person reads the article on the helpdesk.
func articleURL(r *http.Request, id int) string {
	return "http://" + r.Host + "/articles/" + strconv.Itoa(id)
}

// searchArticles lists the articles that hold any of the words searched for, the best match
// first, without their text; with no words it lists them all.
func (a *API) searchArticles(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	out := a.findArticles(r, r.URL.Query().Get("search"))
	a.mu.Unlock()
	for i := range out {
		out[i].Text = ""
	}
	a.log("helpdesk: found %d help articles", len(out))
	a.reply(w, http.StatusOK, map[string]any{"articles": out})
}

// findArticles is the articles that hold any of the words in text, the best match first. The
// caller holds the lock.
func (a *API) findArticles(r *http.Request, text string) []Article {
	words := strings.FieldsFunc(strings.ToLower(text), func(c rune) bool {
		return !unicode.IsLetter(c) && !unicode.IsDigit(c)
	})
	type hit struct {
		Article
		score int
	}
	var hits []hit
	for _, art := range a.articles {
		body := strings.ToLower(art.Title + " " + art.Text)
		score := 0
		for _, word := range words {
			if len(word) > 2 && strings.Contains(body, word) {
				score++
			}
		}
		if score > 0 || len(words) == 0 {
			hits = append(hits, hit{Article{ID: art.ID, Title: art.Title, Text: art.Text, URL: articleURL(r, art.ID)}, score})
		}
	}
	slices.SortStableFunc(hits, func(x, y hit) int { return y.score - x.score })
	out := []Article{}
	for _, h := range hits {
		out = append(out, h.Article)
	}
	return out
}

func (a *API) getArticle(w http.ResponseWriter, r *http.Request, id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	n, _ := strconv.Atoi(id)
	i := slices.IndexFunc(a.articles, func(x Article) bool { return x.ID == n })
	if i < 0 {
		a.fail(w, http.StatusNotFound, "no such article")
		return
	}
	art := a.articles[i]
	art.URL = articleURL(r, art.ID)
	a.reply(w, http.StatusOK, art)
}
