// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/internal/checkup"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// How much of a site a check-up reads. It is the same every time, so that one check-up can be
// compared with the next.
const (
	checkUpPages   = 25
	checkUpOutside = 30
	// checkUpCrawl is the longest its pages and links take, and checkUpSite the whole site.
	checkUpCrawl = 45 * time.Second
	checkUpSite  = 58 * time.Second
	// checkUpAll is the longest all sites of a connection take, checkUpParallel of them at once.
	checkUpAll      = 5 * time.Minute
	checkUpParallel = 4
	checkUpDomain   = 15 * time.Second
	// slowSeconds is how long a site may take to answer before it is called slow.
	slowSeconds = 3
)

// CheckUp checks websites from their addresses, in the form a connection has them, and tells what
// to fix. progress, when it is set, is given what was found so far each time a check ends.
func (w Website) CheckUp(ctx context.Context, conn map[string]any, progress func(checkup.Result)) (checkup.Result, error) {
	w, err := w.withCA(conn)
	if err != nil {
		return checkup.Result{}, err
	}
	ss, err := sites(conn, nil)
	if err != nil {
		return checkup.Result{}, err
	}
	return w.checkUp(ctx, ss, false, progress)
}

func (w Website) checkUpAction(ctx context.Context, ss []site) (map[string]any, error) {
	r, err := w.checkUp(ctx, ss, true, checkup.Progress(ctx))
	if err != nil {
		return nil, err
	}
	now := w.now()
	findings := []any{}
	says := []any{r.Summary().English()}
	for _, f := range r.Findings {
		title, means, do := checkup.Words(f, now)
		m := plainMap(f)
		m["title"], m["means"], m["do"] = title.English(), means.English(), do.English()
		findings = append(findings, m)
		if f.Group != checkup.Fine {
			says = append(says, f.Site+": "+title.English())
		}
	}
	skipped := []any{}
	for _, s := range r.Skipped {
		m := plainMap(s)
		m["title"] = checkup.SkipWords(s).English()
		skipped = append(skipped, m)
	}
	checked := plain(r.Checked)
	if checked == nil {
		checked = []any{}
	}
	return map[string]any{"findings": findings, "skipped": skipped, "checked": checked,
		"pages_checked": r.Pages, "complete": r.Complete, "says": says}, nil
}

// checkUp checks sites side by side, those on one host one after another. count adds what it saw
// to the sites' uptime.
func (w Website) checkUp(ctx context.Context, ss []site, count bool, progress func(checkup.Result)) (checkup.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, checkUpAll)
	defer cancel()
	// Each site's part is kept apart, so the findings stay in the order of the sites.
	parts := make([]checkup.Result, len(ss))
	var mu sync.Mutex
	sum := func() checkup.Result {
		all := checkup.Result{Complete: true}
		for _, p := range parts {
			all.Merge(p)
		}
		all.Sort()
		return all
	}
	hosts := map[string][]int{}
	var order []string
	domains := map[string]bool{}
	first := make([]string, len(ss))
	for i, s := range ss {
		parts[i].Complete = true
		h := strings.ToLower(s.host())
		if hosts[h] == nil {
			order = append(order, h)
		}
		hosts[h] = append(hosts[h], i)
		if d := ownDomain(h); d != "" && !domains[d] {
			domains[d], first[i] = true, d
		}
	}
	offline := make([]bool, len(ss))
	sem := make(chan struct{}, checkUpParallel)
	var wg sync.WaitGroup
	for _, h := range order {
		sem <- struct{}{}
		wg.Go(func() {
			defer func() { <-sem }()
			for _, i := range hosts[h] {
				if ctx.Err() != nil {
					mu.Lock()
					parts[i].Complete = false
					parts[i].Skipped = append(parts[i].Skipped, checkup.Skip{Key: "site", Site: ss[i].Name, Why: checkup.WhyTime})
					mu.Unlock()
					continue
				}
				offline[i] = w.checkSite(ctx, ss[i], first[i], count, func(r checkup.Result) {
					mu.Lock()
					defer mu.Unlock()
					parts[i].Merge(r)
					if progress != nil {
						progress(sum())
					}
				})
			}
		})
	}
	wg.Wait()
	if errors.Is(ctx.Err(), context.Canceled) {
		return checkup.Result{}, ctx.Err()
	}
	if !slices.Contains(offline, false) {
		return checkup.Result{}, &Error{Code: agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, NoSideEffects: true,
			Message: "this computer seems to be offline, so nothing could be checked"}
	}
	for i := range parts {
		if offline[i] {
			parts[i].Complete = false
			parts[i].Skipped = append(parts[i].Skipped, checkup.Skip{Key: "site", Site: ss[i].Name, Why: checkup.WhyNoAnswer})
		}
	}
	return sum(), nil
}

// checkSite checks one site and gives add each part as it is ready. domain is the domain to check
// with it, or "". offline says the site gave no sign of life and neither did the internet.
func (w Website) checkSite(ctx context.Context, s site, domain string, count bool, add func(checkup.Result)) (offline bool) {
	ctx, cancel := context.WithTimeout(ctx, checkUpSite)
	defer cancel()
	var wg sync.WaitGroup
	defer wg.Wait()

	st := w.status(ctx, s)
	var locked *EgressRefused
	if errors.As(st.err, &locked) {
		add(checkup.Result{Complete: true, Skipped: []checkup.Skip{{Key: "site", Site: s.Name, Why: checkup.WhyLocked}}})
		return false
	}
	if !st.Up && !isCertError(st.err) {
		// Asked once more, so a short hiccup is not told as an outage.
		select {
		case <-ctx.Done():
		case <-time.After(w.Again):
			st = w.status(ctx, s)
		}
	}
	if ctx.Err() != nil {
		add(checkup.Result{Skipped: []checkup.Skip{{Key: "site", Site: s.Name, Why: checkup.WhyTime}}})
		return false
	}
	if !st.reached() && !isCertError(st.err) && !w.online(ctx) {
		return true
	}
	if count {
		w.noteCheck(s, st)
	}
	// An address typed without a scheme is taken as https, and some sites only have http.
	if !st.Answered && !isCertError(st.err) && s.URL.Scheme == "https" && s.URL.Port() == "" {
		u := *s.URL
		u.Scheme = "http"
		if p := w.status(ctx, site{Name: s.Name, URL: &u}); p.Answered {
			st = p
		}
	}

	if domain != "" {
		wg.Go(func() { add(w.registration(ctx, domain)) })
		wg.Go(func() { add(w.mail(ctx, domain)) })
	}
	res := checkup.Result{Complete: true}
	found := func(key, group, who string, values map[string]string) {
		res.Findings = append(res.Findings, checkup.Finding{Key: key, Site: s.Name, Group: group, Who: who, Values: values})
	}
	challenged := st.final != nil && st.final.Header.Get("Cf-Mitigated") == "challenge"
	why := ""
	switch {
	case isCertError(st.err):
		why = checkup.WhyCertificate
	case challenged || st.Answered && st.Up && st.Status >= http.StatusBadRequest && st.Status != http.StatusNotFound:
		// A site that turns programs away may well open for people.
		why = checkup.WhyRefused
	case !st.Up:
		values := map[string]string{}
		if st.Status > 0 {
			values["status"] = strconv.Itoa(st.Status)
		}
		who := checkup.Hosting
		var dns *net.DNSError
		if errors.As(st.err, &dns) && dns.IsNotFound {
			who, values["why"] = checkup.DomainPerson, "name"
		}
		found("down", checkup.FixNow, who, values)
		res.Done("answers", s.Name)
		why = checkup.WhyDown
	case st.Status == http.StatusNotFound:
		found("not_found", checkup.FixNow, checkup.WebsitePerson, nil)
		res.Done("answers", s.Name)
		why = checkup.WhyNoPage
	default:
		values := map[string]string{"seconds": strconv.FormatFloat(max(st.Seconds, 0.1), 'f', 1, 64)}
		if st.Seconds > slowSeconds {
			found("slow", checkup.WorthDoing, checkup.Hosting, values)
		} else {
			found("answers", checkup.Fine, "", values)
		}
		res.Done("answers", s.Name)
	}
	add(res)

	if st.Answered || isCertError(st.err) {
		wg.Go(func() { add(w.protection(ctx, s, st)) })
	}
	if why == "" && !sameOwner(st.final.Request.URL.Hostname(), s.host()) {
		why = checkup.WhyElsewhere
	}
	if why != "" {
		add(checkup.Result{Complete: true, Skipped: []checkup.Skip{{Key: "pages", Site: s.Name, Why: why}}})
		return false
	}
	add(w.pages(ctx, s, st))
	return false
}

// sameOwner says two hosts are one, or belong to one registered domain, such as example.org and
// www.example.org.
func sameOwner(a, b string) bool {
	return strings.EqualFold(a, b) || Registrable(a) != "" && Registrable(a) == Registrable(b)
}

// registration tells until when the domain is registered.
func (w Website) registration(ctx context.Context, domain string) checkup.Result {
	ctx, cancel := context.WithTimeout(ctx, checkUpDomain)
	defer cancel()
	d := w.domain(ctx, domain)
	if d.Expires.IsZero() {
		why := checkup.WhyNoAnswer
		if d.Known || d.silent {
			why = checkup.WhyNotSaid
		}
		return checkup.Result{Complete: true, Skipped: []checkup.Skip{{Key: "domain", Site: domain, Why: why}}}
	}
	f := checkup.Finding{Key: "domain_soon", Site: domain, Group: checkup.FixNow, Who: checkup.DomainPerson,
		Values: map[string]string{"domain": domain, "expires": d.Expires.Format(time.RFC3339), "registrar": d.Registrar}}
	switch {
	case d.DaysLeft > 60:
		f.Key, f.Group, f.Who = "domain_ok", checkup.Fine, ""
	case d.DaysLeft > 30:
		f.Group = checkup.WorthDoing
	}
	r := checkup.Result{Complete: true, Findings: []checkup.Finding{f}}
	r.Done("domain", domain)
	return r
}

// timedOut says there was no answer in time.
func timedOut(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// protection tells about the site's certificate, and whether visitors are led to https.
func (w Website) protection(ctx context.Context, s site, st siteStatus) checkup.Result {
	r := checkup.Result{Complete: true}
	c := w.certificate(ctx, s)
	if ctx.Err() != nil || !c.Found && timedOut(c.err) {
		// No answer in time may only be a slow network, so it does not say that https is missing.
		r.Skipped = append(r.Skipped, checkup.Skip{Key: "certificate", Site: s.Name, Why: checkup.WhyNoAnswer})
		return r
	}
	f := checkup.Finding{Site: s.Name, Group: checkup.FixNow, Who: checkup.Hosting,
		Values: map[string]string{"host": s.host()}}
	if c.Found {
		f.Values["expires"] = c.Expires.Format(time.RFC3339)
	}
	good := c.Found && c.Trusted && c.NameMatches && c.Expires.After(w.now())
	onlyHTTP := st.Answered && st.final.Request.URL.Scheme == "http"
	switch {
	case onlyHTTP && !good:
		f.Key = "no_https"
	case !c.Found:
		return r
	case !c.Expires.After(w.now()):
		f.Key, f.Values["why"] = "cert_bad", "expired"
	case !c.NameMatches:
		f.Key, f.Values["why"] = "cert_bad", "name"
	case !c.Trusted:
		f.Key, f.Values["why"] = "cert_bad", "untrusted"
	default:
		// A certificate made for a few days is renewed a few days before its end.
		life := int(c.Expires.Sub(c.ValidFrom).Hours() / 24)
		f.Key = "cert_soon"
		switch {
		case c.DaysLeft > min(21, life/3):
			f.Key, f.Group, f.Who = "cert_ok", checkup.Fine, ""
		case c.DaysLeft > min(14, life/4):
			f.Group = checkup.WorthDoing
		}
	}
	r.Findings = append(r.Findings, f)
	r.Done("certificate", s.Name)
	if st.plain && f.Key != "no_https" {
		h := checkup.Finding{Key: "http_moves", Site: s.Name, Group: checkup.Fine}
		if !st.HTTPSRedirect {
			h.Key, h.Group, h.Who = "http_stays", checkup.WorthDoing, checkup.Hosting
		}
		r.Findings = append(r.Findings, h)
		r.Done("http", s.Name)
	}
	return r
}

// pages reads the site's pages once, and tells what is on them and which of their links are
// broken. It leaves alone what the watches remember of the site.
func (w Website) pages(ctx context.Context, s site, st siteStatus) checkup.Result {
	type page struct {
		url, path string
		pageFacts
	}
	var pages []page
	seen := map[string]bool{}
	visit := func(resp *http.Response, body []byte) {
		u := *resp.Request.URL
		u.Fragment = ""
		if !seen[u.String()] {
			seen[u.String()] = true
			pages = append(pages, page{u.String(), pagePath(&u), readPage(resp, body)})
		}
	}
	r := checkup.Result{Complete: true}
	if !isHTML(st.final) {
		return r
	}
	visit(st.final, st.body)
	// The site is read where its address leads, such as www.example.org for example.org.
	at := *st.final.Request.URL
	at.Fragment = ""
	links := w.crawl(ctx, site{Name: s.Name, URL: &at}, crawlLimits{pages: checkUpPages, outside: checkUpOutside,
		deadline: time.Now().Add(checkUpCrawl), visit: visit})
	r.Pages, r.Complete = len(pages), links.complete || links.Blocked
	add := func(key, group, who string, values map[string]string, items []checkup.Item) {
		f := checkup.Finding{Key: key, Site: s.Name, Group: group, Who: who, Values: values}
		f.Set(items)
		r.Findings = append(r.Findings, f)
	}

	front := pages[0]
	now := w.now()
	switch {
	case front.NoIndex:
		add("hidden", checkup.FixNow, checkup.WebsitePerson, map[string]string{"how": "page"}, nil)
	case !parseRobotsFor(links.robotsTxt, "googlebot").allowed(&at):
		add("hidden", checkup.FixNow, checkup.WebsitePerson, map[string]string{"how": "robots"}, nil)
	default:
		add("visible", checkup.Fine, "", nil, nil)
	}
	r.Done("hidden", s.Name)
	if v, released, old := oldWordPress(front.Generator, now); old {
		add("wordpress_old", checkup.WorthDoing, checkup.WebsitePerson,
			map[string]string{"version": v, "released": released.Format(time.RFC3339)}, nil)
	}
	if v, ended, old := oldPHP(strings.Join(st.final.Header.Values("X-Powered-By"), " "), now); old {
		group := checkup.WorthDoing
		// A version such as 8.1.2-1ubuntu2.14 is repaired by the system it came with, for longer.
		if ended.AddDate(1, 0, 0).Before(now) && !strings.Contains(v, "-") {
			group = checkup.FixNow
		}
		add("php_old", group, checkup.Hosting, map[string]string{"version": v, "ended": ended.Format(time.RFC3339)}, nil)
	}
	r.Done("first_page", s.Name)

	var hidden, noTitle, noDescription, mixed []checkup.Item
	for i, p := range pages {
		item := checkup.Item{Title: p.path, URL: p.url}
		if p.NoIndex {
			// A page search engines do not show needs no title and description for them.
			if i > 0 {
				hidden = append(hidden, item)
			}
		} else {
			if p.Title == "" {
				noTitle = append(noTitle, item)
			}
			if p.Description == "" {
				noDescription = append(noDescription, item)
			}
		}
		if len(p.Unprotected) > 0 {
			mixed = append(mixed, checkup.Item{Title: p.path + " → " + p.Unprotected[0], URL: p.url})
		}
	}
	for _, x := range []struct {
		key   string
		items []checkup.Item
	}{{"mixed", mixed}, {"no_title", noTitle}, {"no_description", noDescription}, {"hidden_pages", hidden}} {
		if len(x.items) > 0 {
			add(x.key, checkup.WorthDoing, checkup.WebsitePerson, nil, x.items)
		}
	}
	if len(noTitle)+len(noDescription) == 0 && !front.NoIndex {
		add("titles_ok", checkup.Fine, "", nil, nil)
	}

	if links.Blocked {
		r.Skipped = append(r.Skipped, checkup.Skip{Key: "more_pages", Site: s.Name, Why: checkup.WhyRobots})
		return r
	}
	var broken []checkup.Item
	unsure := false
	for _, b := range links.Broken {
		if !b.certain() {
			unsure = true
			continue
		}
		// Another site that answers with an error may only be turning programs away.
		if u, err := at.Parse(b.URL); err == nil && !sameSite(u, &at) && b.Status >= 500 {
			continue
		}
		broken = append(broken, checkup.Item{Title: b.URL, URL: b.URL, FoundOn: b.FoundOn, Status: b.Status})
	}
	if len(broken) > 0 {
		add("broken_links", checkup.WorthDoing, checkup.WebsitePerson, nil, broken)
	} else if links.PagesChecked > 0 {
		add("links_ok", checkup.Fine, "", map[string]string{"pages": fmt.Sprint(links.PagesChecked)}, nil)
	}
	if links.complete {
		r.Done("pages", s.Name)
		if !unsure {
			r.Done("broken_links", s.Name)
		}
	} else {
		r.Skipped = append(r.Skipped, checkup.Skip{Key: "more_pages", Site: s.Name, Why: checkup.WhyTime})
	}
	return r
}
