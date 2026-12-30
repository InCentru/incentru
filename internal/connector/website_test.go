// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/when"
)

func TestWebsiteWords(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	for got, want := range map[string]string{
		when.Seconds(420 * time.Millisecond).English():                        "0.4 seconds",
		when.Seconds(time.Second).English():                                   "1 second",
		when.Seconds(2500 * time.Millisecond).English():                       "2.5 seconds",
		when.Date(now.AddDate(0, 0, 3), now).English():                        "20 December",
		when.Date(time.Date(2027, 3, 3, 0, 0, 0, 0, time.UTC), now).English(): "3 March 2027",
		when.Days(0).English():                                                "today",
		when.Days(1).English():                                                "tomorrow",
		when.Days(76).English():                                               "in 76 days",
		when.Days(-3).English():                                               "3 days ago",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	if n := when.DaysUntil(time.Date(2027, 3, 3, 0, 0, 0, 0, time.UTC), now); n != 76 {
		t.Errorf("daysUntil = %d", n)
	}
}

func TestWebsiteAddresses(t *testing.T) {
	ss, err := sites(map[string]any{"addresses": "example.org\nhttps://shop.example.org/en/, http://old.example.org"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := siteNames(ss); got != "example.org, shop.example.org/en, http://old.example.org" {
		t.Errorf("names = %q", got)
	}
	if ss[0].URL.String() != "https://example.org/" {
		t.Errorf("url = %s", ss[0].URL)
	}
	one, err := sites(map[string]any{"addresses": []any{"example.org", "shop.example.org"}}, map[string]any{"address": "https://shop.example.org"})
	if err != nil || len(one) != 1 || one[0].Name != "shop.example.org" {
		t.Errorf("one = %v, %v", one, err)
	}
	if _, err := sites(map[string]any{"addresses": "example.org"}, map[string]any{"address": "other.example"}); err == nil {
		t.Error("an address outside the connection was accepted")
	}
	for addresses, want := range map[string]string{
		"https://shop.example.org:8443/en/\nexample.org": "shop.example.org:8443",
		"https://user:pass@example.org/":                 "example.org",
		"":                                               "",
	} {
		if got := WebsiteHost(map[string]any{"addresses": addresses}); got != want {
			t.Errorf("host of %q = %q, want %q", addresses, got, want)
		}
	}
	if _, err := parseAddress("ftp://example.org"); err == nil {
		t.Error("ftp was accepted")
	}
}

func testWebsite(t *testing.T, ts *httptest.Server) Website {
	w := Website{Dir: t.TempDir(), Dial: loopbackOnly}
	if ts != nil && ts.TLS != nil {
		pool := x509.NewCertPool()
		pool.AddCert(ts.Certificate())
		w.RootCAs = pool
	}
	return w
}

func says(out map[string]any) string {
	var b []string
	for _, s := range out["says"].([]any) {
		b = append(b, s.(string))
	}
	return strings.Join(b, " | ")
}

func TestWebsiteStatusCertificateAndTest(t *testing.T) {
	ts := httptest.NewTLSServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(rw, "<p>hello</p>")
	}))
	defer ts.Close()
	plain := httptest.NewServer(http.RedirectHandler(ts.URL+"/", http.StatusMovedPermanently))
	defer plain.Close()
	stay := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {}))
	defer stay.Close()
	w := testWebsite(t, ts)
	conn := map[string]any{"addresses": ts.URL + "\n" + plain.URL + "\n" + stay.URL}
	ctx := context.Background()

	out, err := w.Invoke(ctx, Call{Action: "status", Connection: conn})
	if err != nil {
		t.Fatal(err)
	}
	rows := out["sites"].([]any)
	first := rows[0].(map[string]any)
	if first["up"] != true || first["status"] != float64(200) {
		t.Errorf("status = %v", first)
	}
	if got := says(out); !strings.Contains(got, " answers in ") ||
		!strings.Contains(got, stay.URL+"/ does not move visitors to https") ||
		strings.Contains(got, plain.URL+"/ does not move") {
		t.Errorf("says = %s", got)
	}

	out, err = w.Invoke(ctx, Call{Action: "certificate", Connection: conn, Input: map[string]any{"address": ts.URL}})
	if err != nil {
		t.Fatal(err)
	}
	c := out["certificates"].([]any)[0].(map[string]any)
	if c["trusted"] != true || c["covers_host"] != true || c["issuer"] == "" {
		t.Errorf("certificate = %v", c)
	}
	if !strings.Contains(says(out), "The certificate for 127.0.0.1 runs out on ") {
		t.Errorf("says = %s", says(out))
	}

	res, err := w.Test(ctx, map[string]any{"addresses": ts.URL})
	if err != nil {
		t.Fatal(err)
	}
	if len(res["checks"].([]any)) != 2 || res["counts"].(map[string]any)["sites"] != 1 {
		t.Errorf("test = %v", res)
	}
	var cert struct {
		Title    string   `json:"title"`
		TitleMsg i18n.Msg `json:"title_msg"`
	}
	if b, _ := json.Marshal(res["checks"].([]any)[1]); json.Unmarshal(b, &cert) != nil ||
		cert.TitleMsg.English() != cert.Title ||
		!strings.HasPrefix(cert.TitleMsg.In("ro", nil), "Certificatul pentru 127.0.0.1 expiră pe ") {
		t.Errorf("certificate check = %s, in Romanian %q", b, cert.TitleMsg.In("ro", nil))
	}
	stay.Close()
	if _, err := w.Test(ctx, map[string]any{"addresses": stay.URL}); err == nil {
		t.Error("a site that does not answer passed the test")
	}
}

// loopbackOnly dials the test servers and nothing else.
func loopbackOnly(ctx context.Context, network, address string) (net.Conn, error) {
	host, _, _ := net.SplitHostPort(address)
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return nil, fmt.Errorf("not dialled in tests: %s", address)
	}
	return (&net.Dialer{}).DialContext(ctx, network, address)
}

type fakeResolver struct {
	txt    []string
	txtErr error
}

func (fakeResolver) LookupHost(context.Context, string) ([]string, error) {
	return []string{"192.0.2.10", "2001:db8::10"}, nil
}
func (fakeResolver) LookupCNAME(_ context.Context, h string) (string, error) { return h + ".", nil }
func (fakeResolver) LookupMX(context.Context, string) ([]*net.MX, error) {
	return []*net.MX{{Host: "mail.example.org.", Pref: 10}}, nil
}
func (f fakeResolver) LookupTXT(context.Context, string) ([]string, error) { return f.txt, f.txtErr }
func (fakeResolver) LookupNS(context.Context, string) ([]*net.NS, error) {
	return []*net.NS{{Host: "ns1.example.org."}}, nil
}
func (fakeResolver) LookupCAA(context.Context, string) ([]string, error) {
	return []string{`0 issue "ca.example.net"`}, nil
}

func TestWebsiteDNSAndItsWatch(t *testing.T) {
	r := &fakeResolver{txt: []string{"v=spf1 -all"}}
	w := Website{Dir: t.TempDir(), Resolver: r}
	conn := map[string]any{"addresses": "www.example.org"}
	ctx := context.Background()
	out, err := w.Invoke(ctx, Call{Action: "dns", Connection: conn})
	if err != nil {
		t.Fatal(err)
	}
	if n := len(out["records"].([]any)); n != 6 {
		t.Errorf("%d records: %v", n, out["records"])
	}
	if says(out) != "www.example.org has 6 DNS records" {
		t.Errorf("says = %s", says(out))
	}
	out, _ = w.Invoke(ctx, Call{Action: "watch_dns_changed", Connection: conn})
	if out["found"] != false || !strings.Contains(says(out), "now remembers the 6 DNS records") {
		t.Errorf("first watch = %v", out)
	}
	r.txt = []string{"v=spf1 include:mail.example.org -all"}
	out, _ = w.Invoke(ctx, Call{Action: "dns", Connection: conn})
	if !strings.Contains(says(out), "1 added and 1 removed since the last check") {
		t.Errorf("says = %s", says(out))
	}
	out, _ = w.Invoke(ctx, Call{Action: "watch_dns_changed", Connection: conn})
	if out["count"] != 2 || !strings.Contains(says(out), "New TXT record for example.org") {
		t.Errorf("second watch = %v", out)
	}
	out, _ = w.Invoke(ctx, Call{Action: "watch_dns_changed", Connection: conn})
	if out["found"] != false {
		t.Errorf("third watch = %v", out)
	}
	r.txtErr = &net.DNSError{Err: "server misbehaving", Name: "example.org", IsTemporary: true}
	out, _ = w.Invoke(ctx, Call{Action: "watch_dns_changed", Connection: conn})
	if out["found"] != false || !strings.Contains(says(out), "The TXT records of www.example.org could not be read") {
		t.Errorf("watch with a failed question = %v", out)
	}
	r.txtErr = nil
	out, _ = w.Invoke(ctx, Call{Action: "watch_dns_changed", Connection: conn})
	if out["found"] != false {
		t.Errorf("watch after a failed question = %v", out)
	}
}

func TestWebsiteCAAQuery(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	go func() {
		buf := make([]byte, 512)
		n, addr, err := pc.ReadFrom(buf)
		if err != nil {
			return
		}
		var p dnsmessage.Parser
		h, _ := p.Start(buf[:n])
		q, _ := p.Question()
		b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: h.ID, Response: true})
		_ = b.StartQuestions()
		_ = b.Question(q)
		_ = b.StartAnswers()
		tag, value := "issue", "ca.example.net"
		data := append([]byte{0, byte(len(tag))}, tag+value...)
		_ = b.UnknownResource(dnsmessage.ResourceHeader{Name: q.Name, Type: q.Type, Class: q.Class, TTL: 60},
			dnsmessage.UnknownResource{Type: q.Type, Data: data})
		msg, _ := b.Finish()
		_, _ = pc.WriteTo(msg, addr)
	}()
	recs, err := caaQuery(context.Background(), (&net.Dialer{}).DialContext, pc.LocalAddr().String(), "example.org")
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 || recs[0] != `0 issue "ca.example.net"` {
		t.Errorf("records = %v", recs)
	}
}

func TestWebsiteDomainOverRDAP(t *testing.T) {
	var rdap *httptest.Server
	rdap = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/dns.json":
			fmt.Fprintf(rw, `{"services":[[["org"],["%s/rdap/"]]]}`, rdap.URL)
		case "/rdap/domain/example.org":
			fmt.Fprint(rw, `{"events":[{"eventAction":"registration","eventDate":"2001-05-01T00:00:00Z"},
				{"eventAction":"expiration","eventDate":"2027-03-03T00:00:00Z"}],
				"entities":[{"roles":["registrar"],"vcardArray":["vcard",[["version",{},"text","4.0"],["fn",{},"text","Example Registrar"]]]}]}`)
		default:
			http.NotFound(rw, r)
		}
	}))
	defer rdap.Close()
	now := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	w := Website{Bootstrap: rdap.URL + "/dns.json", Now: func() time.Time { return now }, Dir: t.TempDir(), Dial: loopbackOnly}
	conn := map[string]any{"addresses": "shop.example.org, example.org, example.zz"}
	out, err := w.Invoke(context.Background(), Call{Action: "domain", Connection: conn})
	if err != nil {
		t.Fatal(err)
	}
	if got := says(out); got != "example.org is registered until 3 March 2027, with Example Registrar (in 76 days) | The registry for .zz does not publish expiry dates" {
		t.Errorf("says = %s", got)
	}
	out, _ = w.Invoke(context.Background(), Call{Action: "watch_expiring", Connection: conn, Input: map[string]any{"days": 90}})
	if out["count"] != 1 {
		t.Errorf("watch = %v", out)
	}
}

func TestWebsiteBrokenLinksKeepToRobots(t *testing.T) {
	var private, extra bool
	outside := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gone" {
			rw.WriteHeader(http.StatusGone)
		}
	}))
	defer outside.Close()
	site := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			fmt.Fprint(rw, "User-agent: *\nDisallow: /private\n")
		case "/":
			rw.Header().Set("Content-Type", "text/html")
			fmt.Fprintf(rw, `<a href="/about">About</a><a href="/missing">x</a><a href="/private/x">p</a>
				<img src="/logo.png"><a href="%s/ok">o</a><a href="%s/gone">g</a><a href="mailto:a@example.org">m</a>`, outside.URL, outside.URL)
		case "/about", "/logo.png":
			rw.Header().Set("Content-Type", "text/html")
			fmt.Fprint(rw, `<a href="/">home</a>`)
			if extra {
				fmt.Fprint(rw, `<a href="/moved">moved</a>`)
			}
		case "/private/x":
			private = true
		default:
			http.NotFound(rw, r)
		}
	}))
	defer site.Close()
	w := testWebsite(t, nil)
	conn := map[string]any{"addresses": site.URL}
	out, err := w.Invoke(context.Background(), Call{Action: "broken_links", Connection: conn})
	if err != nil {
		t.Fatal(err)
	}
	if private {
		t.Error("a page robots.txt keeps out was read")
	}
	broken := out["broken"].([]any)
	if len(broken) != 2 || out["pages_checked"] != 4 {
		t.Fatalf("broken = %v, pages = %v", broken, out["pages_checked"])
	}
	var b map[string]any
	for _, e := range broken {
		if e.(map[string]any)["url"] == site.URL+"/missing" {
			b = e.(map[string]any)
		}
	}
	if b == nil || b["status"] != float64(404) || b["found_on"] != site.URL+"/" {
		t.Errorf("first = %v", b)
	}
	if !strings.Contains(says(out), "Checked 4 pages of http://127.0.0.1") || !strings.Contains(says(out), "2 broken links") {
		t.Errorf("says = %s", says(out))
	}
	out, _ = w.Invoke(context.Background(), Call{Action: "watch_new_broken_links", Connection: conn})
	if out["found"] != false || !strings.Contains(says(out), "now remembers the 2 broken links") {
		t.Errorf("first watch = %v", out)
	}
	extra = true
	out, _ = w.Invoke(context.Background(), Call{Action: "watch_new_broken_links", Connection: conn})
	if out["count"] != 1 || !strings.Contains(says(out), site.URL+"/moved") {
		t.Errorf("second watch = %v", out)
	}
	out, _ = w.Invoke(context.Background(), Call{Action: "watch_new_broken_links", Connection: conn})
	if out["found"] != false {
		t.Errorf("third watch = %v", out)
	}
}

func TestRobotsRules(t *testing.T) {
	r := parseRobots([]byte("User-agent: other\nDisallow: /\n\nUser-agent: *\nDisallow: /a\nAllow: /a/open\nDisallow: /*.pdf$\nCrawl-delay: 30\n"))
	for path, want := range map[string]bool{"/": true, "/a/x": false, "/a/open/1": true, "/f.pdf": false, "/f.pdf?x": true} {
		u, _ := http.NewRequest("GET", "http://example.org"+path, nil)
		if got := r.allowed(u.URL); got != want {
			t.Errorf("%s: got %v", path, got)
		}
	}
	if r.delay != maxCrawlDelay {
		t.Errorf("delay = %v", r.delay)
	}
}

func TestWebsitePageChangesAndDown(t *testing.T) {
	text := "Prices: 10"
	ts := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/down" {
			rw.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintf(rw, "<html><script>var t=%d</script><p>%s</p></html>", time.Now().UnixNano(), text)
	}))
	defer ts.Close()
	w := testWebsite(t, nil)
	conn := map[string]any{"addresses": ts.URL + "/down", "pages": ts.URL + "/prices"}
	ctx := context.Background()
	out, _ := w.Invoke(ctx, Call{Action: "page_changes", Connection: conn})
	if !strings.Contains(says(out), "incentru now remembers this page") {
		t.Errorf("first = %s", says(out))
	}
	out, _ = w.Invoke(ctx, Call{Action: "page_changes", Connection: conn})
	if !strings.Contains(says(out), "has not changed since") {
		t.Errorf("second = %s", says(out))
	}
	text = "Prices: 12"
	out, _ = w.Invoke(ctx, Call{Action: "page_changes", Connection: conn})
	if !strings.Contains(says(out), "/prices changed since ") {
		t.Errorf("third = %s", says(out))
	}
	out, _ = w.Invoke(ctx, Call{Action: "watch_down", Connection: conn})
	if out["count"] != 1 || !strings.Contains(says(out), "answers with an error (503)") {
		t.Errorf("down = %v", out)
	}
}

func TestWebsiteWordsInEachLanguage(t *testing.T) {
	now := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	march := time.Date(2026, 3, 3, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		m      i18n.Msg
		en, ro string
	}{
		{when.Date(march, now), "3 March", "3 martie"},
		{when.Date(march.AddDate(1, 0, 0), now), "3 March 2027", "3 martie 2027"},
		{when.Days(76), "in 76 days", "peste 76 de zile"},
		{when.Days(-3), "3 days ago", "acum 3 zile"},
		{when.Days(1), "tomorrow", "mâine"},
		{when.Seconds(400 * time.Millisecond), "0.4 seconds", "0.4 secunde"},
	} {
		if en, ro := c.m.English(), c.m.In("ro", nil); en != c.en || ro != c.ro {
			t.Errorf("%+v: %q, %q", c.m, en, ro)
		}
	}
}

// The website tasks a person runs in the app show what each check found, also when a site does not
// answer, its domain is unknown or it has no broken links.
func TestWebsiteTasksShowWhatTheyFound(t *testing.T) {
	slow := false
	ts := httptest.NewTLSServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			fmt.Fprint(rw, `<a href="/about">About</a><a href="/missing">x</a>`)
		case "/about":
			fmt.Fprint(rw, `<a href="/">Home</a>`)
		default:
			http.NotFound(rw, r)
		}
	}))
	defer ts.Close()
	w := testWebsite(t, ts)
	name := strings.TrimPrefix(ts.URL, "https://")
	conn := map[string]any{"addresses": ts.URL + " https://127.0.0.1:1"}
	expires := ts.Certificate().NotAfter.UTC().Format("2006-01-02")
	left := fmt.Sprint(when.DaysUntil(ts.Certificate().NotAfter, w.now()))
	for _, task := range w.Module().Tasks {
		if task.Family != "website" {
			t.Errorf("%s is grouped under %q, not with the website's tasks", task.Key, task.Family)
		}
	}
	show := func(action string) (rows [][]string) {
		t.Helper()
		for _, task := range w.Module().Tasks {
			for _, st := range task.Steps {
				if st.Action != action || st.Show == nil {
					continue
				}
				in := map[string]any{}
				for k, e := range st.Input {
					v, err := EvalTask(e, map[string]any{})
					if err != nil {
						t.Fatal(err)
					}
					in[k] = v
				}
				if slow {
					w.Pause, in["max_seconds"] = 700*time.Millisecond, 1
				}
				out, err := w.Invoke(context.Background(), Call{Action: action, Connection: conn, Input: in})
				if err != nil {
					t.Fatal(err)
				}
				vars := map[string]any{"out": plain(out)}
				list, err := EvalTask(st.Show.Rows, vars)
				if err != nil {
					t.Fatal(err)
				}
				for _, r := range list.([]any) {
					vars["row"] = r
					var row []string
					for _, c := range st.Show.Columns {
						v, err := EvalTask(c.Value, vars)
						if err != nil {
							t.Fatalf("%s, %s: %v", action, c.Label, err)
						}
						row = append(row, fmt.Sprint(v))
					}
					rows = append(rows, row)
				}
				return rows
			}
		}
		t.Fatalf("no task shows %s", action)
		return nil
	}
	for action, want := range map[string]string{
		"status":       "[[" + name + " ✓ 0.1 200] [127.0.0.1:1 ✗ – –]]",
		"certificate":  "[[" + name + " " + expires + " " + left + " ✓] [127.0.0.1:1 – – –]]",
		"domain":       "[[127.0.0.1 – – –]]",
		"broken_links": "[[" + name + " " + ts.URL + "/missing " + ts.URL + "/ 404 3 ✓] [127.0.0.1:1 – – – 1 ✓]]",
	} {
		if got := fmt.Sprint(show(action)); got != want {
			t.Errorf("%s shows\n%s, want\n%s", action, got, want)
		}
	}
	slow = true
	start := time.Now()
	out, err := w.Invoke(context.Background(), Call{Action: "broken_links", Connection: map[string]any{"addresses": "https://127.0.0.1:1"}})
	if err != nil || !strings.Contains(says(out), "could not be read, so its links were not checked") || strings.Contains(says(out), "no broken links") {
		t.Errorf("a site that does not answer: %v %s", err, says(out))
	}
	if got := fmt.Sprint(show("broken_links")); !strings.Contains(got, "✗") || time.Since(start) > 5*time.Second {
		t.Errorf("a check cut short shows %s after %s", got, time.Since(start))
	}
}

// A link that never answers, or never finishes its answer, doesn't make the search for broken links
// outlast its limit. When the limit cuts it short it says nothing: neither that the link is broken nor
// that it works.
func TestWebsiteBrokenLinksKeepToTheirTime(t *testing.T) {
	slow := func(rw http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			rw.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		rw.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/endless" {
			fmt.Fprint(rw, "<p>The start of a page")
			rw.(http.Flusher).Flush()
		}
		<-r.Context().Done()
	}
	other := httptest.NewTLSServer(http.HandlerFunc(slow))
	t.Cleanup(other.Close)
	for name, link := range map[string]string{
		"no answer":                        "/silent",
		"half an answer":                   "/endless",
		"half an answer from another site": other.URL + "/endless",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ts := httptest.NewTLSServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/":
					rw.Header().Set("Content-Type", "text/html")
					fmt.Fprintf(rw, `<a href="%s">Slow</a>`, link)
				case link:
					slow(rw, r)
				default:
					http.NotFound(rw, r)
				}
			}))
			defer ts.Close()
			w := testWebsite(t, ts)
			start := time.Now()
			out, err := w.Invoke(context.Background(), Call{Action: "broken_links",
				Connection: map[string]any{"addresses": ts.URL}, Input: map[string]any{"max_seconds": 1}})
			if err != nil {
				t.Fatal(err)
			}
			if took := time.Since(start); took > 5*time.Second {
				t.Errorf("took %s with a limit of 1 second", took)
			}
			got := plain(out).(map[string]any)
			site := got["sites"].([]any)[0].(map[string]any)
			if len(got["broken"].([]any)) != 0 || site["stopped"] != true ||
				fmt.Sprint(site["pages_checked"], site["links_checked"]) != "1 1" {
				t.Errorf("got %v", got)
			}
		})
	}
}
