// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/net/html"
)

const (
	// defaultLinkPages is how many pages of a site are read for broken links when nothing is set.
	defaultLinkPages = 50
	maxLinkPages     = 500
	// maxOutsideLinks is how many links to other sites one run checks.
	maxOutsideLinks = 200
	// crawlBudget is the longest one site's crawl may take.
	crawlBudget = 5 * time.Minute
	// maxCrawlDelay caps the pause a robots.txt may ask for.
	maxCrawlDelay = 10 * time.Second
)

// robots holds the rules of a robots.txt that apply to incentru.
type robots struct {
	rules []robotsRule
	delay time.Duration
}

type robotsRule struct {
	allow   bool
	pattern string
}

// parseRobots reads the group for "incentru" when there is one, otherwise the group for "*".
func parseRobots(body []byte) robots { return parseRobotsFor(body, "incentru") }

// parseRobotsFor reads the group for agent, in lower case, when there is one, otherwise the group
// for "*". A group for a longer name, such as Googlebot-Image, is not googlebot's.
func parseRobotsFor(body []byte, agent string) robots {
	type group struct {
		agents []string
		r      robots
	}
	var groups []*group
	var cur *group
	inAgents := false
	sc := bufio.NewScanner(bytes.NewReader(body))
	for sc.Scan() {
		line := sc.Text()
		if i := strings.Index(line, "#"); i >= 0 {
			line = line[:i]
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		switch k {
		case "user-agent":
			if cur == nil || !inAgents {
				cur = &group{}
				groups = append(groups, cur)
			}
			cur.agents = append(cur.agents, strings.ToLower(v))
			inAgents = true
		case "allow", "disallow":
			inAgents = false
			if cur == nil || v == "" {
				continue
			}
			cur.r.rules = append(cur.r.rules, robotsRule{allow: k == "allow", pattern: v})
		case "crawl-delay":
			inAgents = false
			if cur == nil {
				continue
			}
			if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 {
				cur.r.delay = min(time.Duration(f*float64(time.Second)), maxCrawlDelay)
			}
		}
	}
	var star *robots
	for _, g := range groups {
		for _, a := range g.agents {
			if name, _, _ := strings.Cut(a, "/"); strings.TrimSpace(name) == agent || agent == "incentru" && strings.Contains(a, agent) {
				return g.r
			}
			if a == "*" && star == nil {
				star = &g.r
			}
		}
	}
	if star != nil {
		return *star
	}
	return robots{}
}

// allowed applies the longest matching rule to the path and query of u; Allow wins a tie.
func (r robots) allowed(u *url.URL) bool {
	p := u.EscapedPath()
	if p == "" {
		p = "/"
	}
	if u.RawQuery != "" {
		p += "?" + u.RawQuery
	}
	best, allow := -1, true
	for _, rule := range r.rules {
		if robotsMatch(rule.pattern, p) {
			n := len(rule.pattern)
			if n > best || (n == best && rule.allow) {
				best, allow = n, rule.allow
			}
		}
	}
	return allow
}

// robotsMatch matches a robots.txt path pattern, where * is any text and a final $ ends the path.
func robotsMatch(pattern, path string) bool {
	end := strings.HasSuffix(pattern, "$")
	parts := strings.Split(strings.TrimSuffix(pattern, "$"), "*")
	for i, p := range parts {
		parts[i] = regexp.QuoteMeta(p)
	}
	expr := "^" + strings.Join(parts, ".*")
	if end {
		expr += "$"
	}
	re, err := regexp.Compile(expr)
	return err == nil && re.MatchString(path)
}

// pageLink is an address a page links to; clicked says people can click on it.
type pageLink struct {
	*url.URL
	clicked bool
}

// notPages are the kinds of link element that name a server or a service, not something to open.
var notPages = []string{"preconnect", "dns-prefetch", "search", "pingback", "edituri", "profile", "https://api.w.org/"}

// pageLinks are the addresses a page links to (a, link, img and script), resolved against base.
func pageLinks(body []byte, base *url.URL) []pageLink {
	var out []pageLink
	seen := map[string]int{}
	z := html.NewTokenizer(bytes.NewReader(body))
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			return out
		}
		if tt != html.StartTagToken && tt != html.SelfClosingTagToken {
			continue
		}
		name, hasAttr := z.TagName()
		tag, want := string(name), ""
		switch tag {
		case "a", "link":
			want = "href"
		case "img", "script":
			want = "src"
		case "base":
			for hasAttr {
				var k, v []byte
				k, v, hasAttr = z.TagAttr()
				if string(k) == "href" {
					if b, err := base.Parse(string(v)); err == nil {
						base = b
					}
				}
			}
			continue
		}
		address, service := "", false
		for want != "" && hasAttr {
			var k, v []byte
			k, v, hasAttr = z.TagAttr()
			switch string(k) {
			case want:
				address = strings.TrimSpace(string(v))
			case "rel":
				service = tag == "link" && slices.ContainsFunc(strings.Fields(strings.ToLower(string(v))), func(r string) bool {
					return slices.Contains(notPages, r)
				})
			}
		}
		if address == "" || service {
			continue
		}
		u, err := base.Parse(address)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			continue
		}
		u.Fragment = ""
		if i, ok := seen[u.String()]; ok {
			out[i].clicked = out[i].clicked || tag == "a"
			continue
		}
		seen[u.String()] = len(out)
		out = append(out, pageLink{u, tag == "a"})
	}
}

func isHTML(resp *http.Response) bool {
	mt, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	return mt == "text/html" || mt == "application/xhtml+xml"
}

type brokenLink struct {
	URL     string `json:"url"`
	Status  int    `json:"status,omitempty"`
	FoundOn string `json:"found_on"`
	// Site is the website's address, as the connection names it.
	Site string `json:"site,omitempty"`
	// err is why the link gave no answer.
	err error
}

// certain says the link surely leads nowhere: it answered so, its site's name does not exist, or
// nothing answers there. No answer in time may only be a slow network.
func (b brokenLink) certain() bool {
	var dns *net.DNSError
	return b.err == nil || errors.Is(b.err, syscall.ECONNREFUSED) || errors.As(b.err, &dns) && dns.IsNotFound
}

type siteLinks struct {
	Address      string       `json:"address"`
	Broken       []brokenLink `json:"broken"`
	PagesChecked int          `json:"pages_checked"`
	LinksChecked int          `json:"links_checked"`
	Stopped      bool         `json:"stopped,omitempty"`
	// Blocked is true when the site's robots.txt asks visitors like incentru not to read its
	// address at all.
	Blocked bool     `json:"blocked_by_robots,omitempty"`
	New     []string `json:"new"`
	Says    []string `json:"says"`
	// complete is true when the crawl read the site's address and was not stopped early.
	complete bool
	// robotsTxt is the site's robots.txt, when it has one.
	robotsTxt []byte
}

// crawlLimits say how much of a site a crawl reads, and until when.
type crawlLimits struct {
	pages, outside int
	deadline       time.Time
	// visit, when set, is given each page read: its answer and its text.
	visit func(resp *http.Response, body []byte)
}

func brokenStatus(code int) bool {
	return code == http.StatusNotFound || code == http.StatusGone || code >= 500
}

// crawl reads up to lim.pages pages of the site, one at a time and at least Pause apart (or the
// robots.txt Crawl-delay), never a page robots.txt keeps out, and checks the links they hold.
// It stops at the deadline, and a request that is cut short then says nothing about its link, also when
// part of an answer arrived. Links to other sites are checked with HEAD, at most lim.outside of them.
func (w Website) crawl(ctx context.Context, s site, lim crawlLimits) siteLinks {
	ctx, cancel := context.WithDeadline(ctx, lim.deadline)
	defer cancel()
	res := siteLinks{Address: s.Name, Broken: []brokenLink{}}
	c := w.client(true)
	pause := w.Pause
	var rb robots
	root := *s.URL
	root.Path, root.RawQuery = "/robots.txt", ""
	if resp, body, err := w.fetch(ctx, c, http.MethodGet, root.String()); err == nil && resp.StatusCode == http.StatusOK {
		rb, res.robotsTxt = parseRobots(body), body
		if rb.delay > pause {
			pause = rb.delay
		}
	}
	if !rb.allowed(s.URL) {
		res.Blocked = true
		return res
	}
	last := time.Now()
	wait := func() bool {
		if d := pause - time.Since(last); d > 0 {
			select {
			case <-ctx.Done():
				return false
			case <-time.After(d):
			}
		}
		last = time.Now()
		return ctx.Err() == nil
	}
	foundOn := map[string]string{}
	// The pages people can click to are read before what pages load, such as pictures and scripts.
	queue := []*url.URL{s.URL}
	var parts []*url.URL
	foundOn[s.URL.String()] = s.URL.String()
	var outside []*url.URL
	for res.PagesChecked < lim.pages {
		if len(queue) == 0 {
			queue, parts = parts, nil
		}
		if len(queue) == 0 {
			break
		}
		u := queue[0]
		queue = queue[1:]
		if !wait() {
			res.Stopped = true
			break
		}
		resp, body, err := w.fetch(ctx, c, http.MethodGet, u.String())
		if ctx.Err() != nil {
			res.Stopped = true
			break
		}
		res.PagesChecked++
		if err != nil || brokenStatus(resp.StatusCode) {
			b := brokenLink{URL: u.String(), FoundOn: foundOn[u.String()], err: err}
			if err == nil {
				b.Status = resp.StatusCode
			}
			if u != s.URL {
				res.Broken = append(res.Broken, b)
			}
			continue
		}
		if u == s.URL {
			res.complete = true
		}
		if !isHTML(resp) || !sameSite(resp.Request.URL, s.URL) {
			continue
		}
		if lim.visit != nil && resp.StatusCode < http.StatusBadRequest {
			lim.visit(resp, body)
		}
		for _, l := range pageLinks(body, resp.Request.URL) {
			key := l.String()
			if _, ok := foundOn[key]; ok {
				if l.clicked {
					// A page loaded it earlier, and this one links to it.
					if i := slices.IndexFunc(parts, func(p *url.URL) bool { return p.String() == key }); i >= 0 {
						queue = append(queue, parts[i])
						parts = slices.Delete(parts, i, i+1)
					}
				}
				continue
			}
			foundOn[key] = u.String()
			switch {
			case !sameSite(l.URL, s.URL):
				outside = append(outside, l.URL)
			case !rb.allowed(l.URL):
			case l.clicked:
				queue = append(queue, l.URL)
			default:
				parts = append(parts, l.URL)
			}
		}
	}
	res.LinksChecked = res.PagesChecked
	outside = outside[:min(len(outside), lim.outside)]
	head := w.client(true)
	for _, l := range outside {
		code, err := w.linkStatus(ctx, head, l.String())
		if ctx.Err() != nil {
			res.Stopped = true
			break
		}
		var refused *EgressRefused
		if errors.As(err, &refused) {
			// The owner's list of allowed hosts leaves it out, which says nothing about the link.
			continue
		}
		res.LinksChecked++
		if err != nil || brokenStatus(code) {
			res.Broken = append(res.Broken, brokenLink{URL: l.String(), Status: code, FoundOn: foundOn[l.String()], err: err})
		}
	}
	if res.Stopped {
		res.complete = false
	}
	slices.SortFunc(res.Broken, func(a, b brokenLink) int { return strings.Compare(a.URL, b.URL) })
	return res
}

// linkStatus asks for a link with HEAD, and with GET when that gives an error: some sites answer
// HEAD with one for pages that open well.
func (w Website) linkStatus(ctx context.Context, c *http.Client, u string) (int, error) {
	resp, _, err := w.fetch(ctx, c, http.MethodHead, u)
	if err == nil && resp.StatusCode != http.StatusMethodNotAllowed && !brokenStatus(resp.StatusCode) {
		return resp.StatusCode, nil
	}
	resp, _, err = w.fetch(ctx, c, http.MethodGet, u)
	if err != nil {
		return 0, err
	}
	return resp.StatusCode, nil
}

func linkLimit(conn, in map[string]any) int {
	n := num(in["limit"], 0)
	if n <= 0 {
		n = num(conn["link_limit"], defaultLinkPages)
	}
	if n <= 0 {
		n = defaultLinkPages
	}
	return min(n, maxLinkPages)
}

// links crawls each site and marks the broken links that the broken-link watch has not seen.
func (w Website) links(ctx context.Context, conn, in map[string]any, ss []site) []siteLinks {
	limit := linkLimit(conn, in)
	// max_seconds is for all the sites together; without it each site has its own limit.
	most := time.Duration(num(in["max_seconds"], 0)) * time.Second
	end := time.Now().Add(most)
	var out []siteLinks
	for i, s := range ss {
		deadline := time.Now().Add(crawlBudget)
		if most > 0 {
			// Each site gets an equal part of what is left, so the last one is read too.
			if part := time.Until(end) / time.Duration(len(ss)-i); part < crawlBudget {
				deadline = time.Now().Add(part)
			}
		}
		r := w.crawl(ctx, s, crawlLimits{pages: limit, outside: maxOutsideLinks, deadline: deadline})
		mem := w.recall(s.Name)
		r.New = []string{}
		for _, b := range r.Broken {
			if !slices.Contains(mem.Broken, b.URL) {
				r.New = append(r.New, b.URL)
			}
		}
		say := fmt.Sprintf("Checked %s of %s: %s", plural(r.PagesChecked, "page", "pages"), s.Name,
			plural(len(r.Broken), "broken link", "broken links"))
		if len(r.Broken) == 0 {
			say = fmt.Sprintf("Checked %s of %s: no broken links", plural(r.PagesChecked, "page", "pages"), s.Name)
		}
		if !r.complete && !r.Stopped {
			say = fmt.Sprintf("%s could not be read, so its links were not checked", s.Name)
		}
		if r.Blocked {
			say = fmt.Sprintf("The robots.txt of %s asks visitors like incentru not to read it, so no pages were checked", s.Name)
		}
		if r.Stopped {
			say += " (stopped early, because it took too long)"
		}
		r.Says = []string{say}
		out = append(out, r)
	}
	return out
}

func (w Website) brokenLinksAction(ctx context.Context, conn, in map[string]any, ss []site) map[string]any {
	rs := w.links(ctx, conn, in, ss)
	var says []string
	var broken []brokenLink
	var newer []string
	pages, links := 0, 0
	for _, r := range rs {
		says = append(says, r.Says...)
		for _, b := range r.Broken {
			b.Site = r.Address
			broken = append(broken, b)
		}
		newer = append(newer, r.New...)
		pages += r.PagesChecked
		links += r.LinksChecked
	}
	if broken == nil {
		broken = []brokenLink{}
	}
	if newer == nil {
		newer = []string{}
	}
	return map[string]any{"sites": plain(rs), "broken": plain(broken), "new": plain(newer),
		"pages_checked": pages, "links_checked": links, "says": plain(says)}
}
