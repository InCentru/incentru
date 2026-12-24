// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/checkup"
)

// zone answers TXT and MX questions by name; a name in failing gives an error.
type zone struct {
	fakeResolver
	records map[string][]string
	mx      []*net.MX
	failing string
}

func (z zone) LookupTXT(_ context.Context, name string) ([]string, error) {
	if name == z.failing {
		return nil, &net.DNSError{Err: "server misbehaving", Name: name, IsTemporary: true}
	}
	if r, ok := z.records[name]; ok {
		return r, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}

func (z zone) LookupMX(context.Context, string) ([]*net.MX, error) { return z.mx, nil }

func find(r checkup.Result, key string) *checkup.Finding {
	for i := range r.Findings {
		if r.Findings[i].Key == key {
			return &r.Findings[i]
		}
	}
	return nil
}

func skippedFor(r checkup.Result, key string) string {
	for _, s := range r.Skipped {
		if s.Key == key {
			return s.Why
		}
	}
	return ""
}

func TestCheckUpFindsWhatToFix(t *testing.T) {
	mux := http.NewServeMux()
	page := func(path, head, body string) {
		mux.HandleFunc(path, func(rw http.ResponseWriter, r *http.Request) {
			if path == "/{$}" {
				rw.Header().Set("X-Powered-By", "PHP/7.4.3")
			}
			rw.Header().Set("Content-Type", "text/html")
			fmt.Fprintf(rw, "<html><head>%s</head><body>%s</body></html>", head, body)
		})
	}
	page("/{$}", `<title>Home</title><meta name="description" content="Mugs"><meta name="generator" content="WordPress 6.4.2">`,
		`<svg><title>Logo</title></svg><a href="/a">a</a> <a href="/b">b</a> <a href="/gone">gone</a> <a href="http://example.net/">out</a>`)
	page("/a", "", `<svg><title>Logo</title></svg><img src="http://example.net/a.png">`)
	page("/b", `<title>B</title><meta name="robots" content="noindex, follow">`, "")
	ts := httptest.NewTLSServer(mux)
	defer ts.Close()
	w := testWebsite(t, ts)
	w.Now = func() time.Time { return time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC) }
	conn := map[string]any{"addresses": ts.URL}
	steps := 0
	r, err := w.CheckUp(context.Background(), conn, func(checkup.Result) { steps++ })
	if err != nil {
		t.Fatal(err)
	}
	for key, group := range map[string]string{
		"answers": checkup.Fine, "visible": checkup.Fine, "php_old": checkup.FixNow, "wordpress_old": checkup.WorthDoing,
		"no_title": checkup.WorthDoing, "no_description": checkup.WorthDoing, "hidden_pages": checkup.WorthDoing,
		"mixed": checkup.WorthDoing, "broken_links": checkup.WorthDoing,
	} {
		if f := find(r, key); f == nil || f.Group != group {
			t.Errorf("%s = %+v, want it in %s", key, f, group)
		}
	}
	if f := find(r, "mixed"); f != nil && (f.Count != 1 || !strings.HasSuffix(f.Items[0].URL, "/a")) {
		t.Errorf("a plain http link counts as unprotected content: %+v", f)
	}
	if f := find(r, "no_title"); f != nil && f.Count != 1 {
		t.Errorf("a hidden page or a drawing's title counts: %+v", f)
	}
	if steps < 3 || r.Pages != 3 || !r.Complete {
		t.Errorf("%d steps, %d pages, complete %v", steps, r.Pages, r.Complete)
	}
	if mem := w.recall(ts.URL); mem.BrokenSeen || mem.DNSSeen {
		t.Errorf("the check-up moved what the watches remember: %+v", mem)
	}

	out, err := w.Invoke(context.Background(), Call{Action: "check_up", Connection: conn})
	if err != nil {
		t.Fatal(err)
	}
	back, err := checkup.FromOutput(out)
	if err != nil || len(back.Findings) != len(r.Findings) || len(back.Checked) != len(r.Checked) {
		t.Errorf("from the action = %+v, %v", back, err)
	}
	if !strings.Contains(says(out), "link leads nowhere") {
		t.Errorf("says = %s", says(out))
	}
}

func TestCheckUpKeepsOutWhenAsked(t *testing.T) {
	var pages atomic.Int32
	ts := httptest.NewTLSServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			fmt.Fprint(rw, "User-agent: *\nDisallow: /\n")
			return
		}
		pages.Add(1)
		rw.Header().Set("Content-Type", "text/html")
		fmt.Fprint(rw, `<title>Home</title><a href="/a">a</a>`)
	}))
	defer ts.Close()
	r, err := testWebsite(t, ts).CheckUp(context.Background(), map[string]any{"addresses": ts.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if f := find(r, "hidden"); f == nil || f.Values["how"] != "robots" {
		t.Errorf("hidden = %+v", f)
	}
	if skippedFor(r, "more_pages") != checkup.WhyRobots || find(r, "links_ok") != nil || pages.Load() != 1 {
		t.Errorf("skipped = %v, %d pages read", r.Skipped, pages.Load())
	}
}

func TestCheckUpOfASiteThatIsDown(t *testing.T) {
	ts := httptest.NewTLSServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) { rw.WriteHeader(502) }))
	defer ts.Close()
	r, err := testWebsite(t, ts).CheckUp(context.Background(), map[string]any{"addresses": ts.URL}, nil)
	if err != nil || find(r, "down") == nil || skippedFor(r, "pages") != checkup.WhyDown || find(r, "visible") != nil {
		t.Errorf("result = %+v, %v", r, err)
	}
	// A site that turns programs away is not said to be down, nor fine.
	no := httptest.NewTLSServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) { rw.WriteHeader(403) }))
	defer no.Close()
	r, err = testWebsite(t, no).CheckUp(context.Background(), map[string]any{"addresses": no.URL}, nil)
	if err != nil || find(r, "down") != nil || find(r, "answers") != nil || skippedFor(r, "pages") != checkup.WhyRefused {
		t.Errorf("result = %+v, %v", r, err)
	}
}

func TestCheckUpReadsPagesBeforeTheirParts(t *testing.T) {
	ts := httptest.NewTLSServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			fmt.Fprint(rw, "User-agent: Googlebot-Image\nDisallow: /\n")
		case "/fonts":
			rw.WriteHeader(404)
		default:
			rw.Header().Set("Content-Type", "text/html")
			fmt.Fprint(rw, `<title>Mugs</title><meta name="description" content="Mugs"><link rel="dns-prefetch" href="/fonts">`)
			for i := range checkUpPages + 5 {
				fmt.Fprintf(rw, `<img src="/%d.png">`, i)
			}
			fmt.Fprint(rw, `<img data-src="/lazy.png"><a href="/a">a</a> <a href="/b">b</a>`)
		}
	}))
	defer ts.Close()
	w := testWebsite(t, ts)
	ss, err := sites(map[string]any{"addresses": ts.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var read []string
	links := w.crawl(context.Background(), ss[0], crawlLimits{pages: 3, deadline: time.Now().Add(time.Minute),
		visit: func(r *http.Response, _ []byte) { read = append(read, r.Request.URL.Path) }})
	if strings.Join(read, " ") != "/ /a /b" && strings.Join(read, " ") != " /a /b" || len(links.Broken) != 0 {
		t.Errorf("read %q, broken %+v", read, links.Broken)
	}
	if !parseRobotsFor(links.robotsTxt, "googlebot").allowed(ss[0].URL) {
		t.Error("a rule for Googlebot-Image hides the website")
	}
	if parseRobotsFor([]byte("User-agent: Googlebot/2.1\nDisallow: /"), "googlebot").allowed(ss[0].URL) {
		t.Error("a rule for Googlebot is not read")
	}
	late := brokenLink{err: &url.Error{Op: "Get", Err: context.DeadlineExceeded}}
	gone := brokenLink{err: &url.Error{Op: "Get", Err: &net.DNSError{Err: "no such host", IsNotFound: true}}}
	if late.certain() || !gone.certain() || !(brokenLink{Status: 404}).certain() {
		t.Error("only a link that surely leads nowhere is certain")
	}
}

func TestCheckUpMail(t *testing.T) {
	google := []*net.MX{{Host: "aspmx.l.google.com.", Pref: 1}}
	own := []*net.MX{{Host: "mail.example.org.", Pref: 1}}
	const d, p, k = "example.org", "_dmarc.example.org", "google._domainkey.example.org"
	for name, c := range map[string]struct {
		z          zone
		key, spf   string
		dmarc      string
		skip, dkim string
	}{
		"nothing": {zone{mx: own}, "mail_open", "missing", "missing", "", checkup.WhyOutside},
		"open":    {zone{mx: own, records: map[string][]string{d: {"v=spf1 +all"}, p: {"v=DMARC1; p=reject"}}}, "mail_open", "open", "ok", "", checkup.WhyOutside},
		"watching": {zone{mx: own, records: map[string][]string{d: {"other", "v=spf1 mx ~all"}, p: {"v=DMARC1;P=None"}}},
			"mail_part", "ok", "watch", "", checkup.WhyOutside},
		"two": {zone{mx: own, records: map[string][]string{d: {"v=spf1 mx -all", "v=spf1 a -all"}, p: {"v=DMARC1; p=reject"}}},
			"mail_part", "two", "ok", "", checkup.WhyOutside},
		"redirect": {zone{mx: google, records: map[string][]string{d: {"v=spf1 redirect=_spf.example.net"}, "_spf.example.net": {"v=spf1 mx -all"},
			p: {"v=DMARC1; p=quarantine"}, k: {"v=DKIM1; k=rsa; p=MIGf"}}}, "mail_ok", "ok", "ok", "", ""},
		"failed question": {zone{mx: own, failing: p, records: map[string][]string{d: {"v=spf1 mx -all"}}}, "", "", "", checkup.WhyNoAnswer, ""},
	} {
		r := Website{Resolver: c.z}.mail(context.Background(), d)
		if got := skippedFor(r, "mail"); got != c.skip {
			t.Errorf("%s: skipped = %q", name, got)
		}
		if got := skippedFor(r, "dkim"); got != c.dkim {
			t.Errorf("%s: dkim skipped = %q", name, got)
		}
		if c.key == "" {
			if len(r.Findings)+len(r.Checked) > 0 {
				t.Errorf("%s: a failed question gave %+v", name, r)
			}
			continue
		}
		if f := find(r, c.key); f == nil || f.Values["spf"] != c.spf || f.Values["dmarc"] != c.dmarc {
			t.Errorf("%s: %+v", name, r.Findings)
		}
	}
	r := Website{Resolver: zone{mx: google, records: map[string][]string{d: {"v=spf1 -all"}}}}.mail(context.Background(), d)
	if find(r, "dkim_missing") == nil {
		t.Errorf("no word about the missing signature: %+v", r)
	}
	if ownDomain("shop.example.org") != d || ownDomain("me.github.io") != "" || ownDomain("192.0.2.1") != "" {
		t.Error("ownDomain is wrong")
	}
}

func TestCheckUpOfANameThatDoesNotExist(t *testing.T) {
	w := Website{Dir: t.TempDir(), Dial: func(_ context.Context, _, addr string) (net.Conn, error) {
		if !strings.HasPrefix(addr, "exmple.org:") {
			return nil, &EgressRefused{}
		}
		return nil, &net.DNSError{Err: "no such host", Name: "exmple.org", IsNotFound: true}
	}, Resolver: noNames{}}
	r := w.mail(context.Background(), "exmple.org")
	if len(r.Findings) > 0 || skippedFor(r, "mail") != checkup.WhyNoAnswer {
		t.Errorf("mail of a name nobody registered = %+v", r)
	}
	w.checkSite(context.Background(), site{Name: "exmple.org", URL: &url.URL{Scheme: "https", Host: "exmple.org"}}, "", false,
		func(p checkup.Result) { r.Merge(p) })
	if f := find(r, "down"); f == nil || f.Values["why"] != "name" {
		t.Errorf("down = %+v", f)
	}
}

func TestLinkThatOnlyRefusesHead(t *testing.T) {
	ts := httptest.NewTLSServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			rw.WriteHeader(404)
		}
	}))
	defer ts.Close()
	w := testWebsite(t, ts)
	if code, err := w.linkStatus(context.Background(), w.client(true), ts.URL); code != 200 || err != nil {
		t.Errorf("status = %d, %v", code, err)
	}
}

// noNames answers that no name exists.
type noNames struct{ zone }

func (noNames) LookupNS(_ context.Context, name string) ([]*net.NS, error) {
	return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}

func TestReadPageAndVersions(t *testing.T) {
	u, _ := url.Parse("https://example.org/a")
	resp := func(tag string) *http.Response {
		return &http.Response{Header: http.Header{"X-Robots-Tag": {tag}}, Request: &http.Request{URL: u}}
	}
	for tag, want := range map[string]bool{"noindex, nofollow": true, "googlebot: noindex": true, "otherbot: noindex": false,
		"max-snippet: 20, noindex": true, "nofollow": false} {
		if got := readPage(resp(tag), nil).NoIndex; got != want {
			t.Errorf("%q hides = %v", tag, got)
		}
	}
	f := readPage(resp(""), []byte(`<a href="http://a.example/">x</a><form action="http://a.example/send"></form><link rel="canonical" href="http://a.example/">`))
	if len(f.Unprotected) != 1 {
		t.Errorf("unprotected = %v", f.Unprotected)
	}
	now := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	if _, _, old := oldWordPress("WordPress 7.1.5", now); old {
		t.Error("7.1.5 is called old")
	}
	if _, _, old := oldWordPress("WordPress 9.9", now); old {
		t.Error("a version newer than the table is called old")
	}
	if v, _, old := oldPHP("PHP/8.1.2-1ubuntu2", now); !old || v != "8.1.2-1ubuntu2" {
		t.Errorf("PHP %q, old %v", v, old)
	}
	if _, _, old := oldPHP("PHP/8.2.1", now); old {
		t.Error("PHP 8.2 is called old while it is repaired")
	}
}

func TestCheckUpOffline(t *testing.T) {
	w := Website{Dir: t.TempDir(), Bootstrap: "https://192.0.2.1/", Dial: func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("network is unreachable")
	}, Resolver: zone{}}
	if _, err := w.CheckUp(context.Background(), map[string]any{"addresses": "example.org"}, nil); err == nil {
		t.Error("an offline computer called the site down")
	}
}
