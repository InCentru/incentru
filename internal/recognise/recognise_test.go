// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package recognise

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
)

// web is a small internet: what each scheme://host answers. It notes every page asked for.
type web struct {
	sites map[string]http.HandlerFunc
	mu    sync.Mutex
	asked []string
	*http.Client
}

func newWeb(t *testing.T, sites map[string]http.HandlerFunc) *web {
	t.Helper()
	w := &web{sites: sites}
	serve := func(scheme string) http.HandlerFunc {
		return func(rw http.ResponseWriter, r *http.Request) {
			w.mu.Lock()
			w.asked = append(w.asked, scheme+"://"+r.Host+r.URL.RequestURI())
			w.mu.Unlock()
			if r.Method != http.MethodGet || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
				t.Errorf("asked with %s %v", r.Method, r.Header)
			}
			w.sites[scheme+"://"+r.Host](rw, r)
		}
	}
	plain, secure := httptest.NewServer(serve("http")), httptest.NewTLSServer(serve("https"))
	t.Cleanup(plain.Close)
	t.Cleanup(secure.Close)
	tr := &http.Transport{TLSClientConfig: secure.Client().Transport.(*http.Transport).TLSClientConfig.Clone()}
	tr.TLSClientConfig.InsecureSkipVerify = true
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, _ := net.SplitHostPort(addr)
		scheme, to := "http", plain
		if port == "443" {
			scheme, to = "https", secure
		}
		if sites[scheme+"://"+host] == nil {
			return nil, errors.New("connection refused")
		}
		return (&net.Dialer{}).DialContext(ctx, network, to.Listener.Addr().String())
	}
	w.Client = &http.Client{Transport: tr}
	return w
}

func pages(p map[string]string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, ok := p[r.URL.Path]
		if to, moved := strings.CutPrefix(body, "-> "); moved {
			w.Header().Set("Location", to)
			w.WriteHeader(http.StatusFound)
			return
		}
		if !ok {
			w.WriteHeader(http.StatusNotFound)
		}
		w.Header()["X-Seen"] = []string{"a", "b"}
		fmt.Fprint(w, body)
	}
}

func rules(t *testing.T) []Rule {
	t.Helper()
	var out []Rule
	for _, x := range []struct {
		key string
		r   contract.Recognise
	}{
		{"woocommerce", contract.Recognise{Is: "a WooCommerce shop", With: "a shop", On: "wordpress",
			Home: "text.contains('/plugins/woocommerce/')", Path: "/wp-json/?_fields=namespaces", If: "'wc/v3' in get(body, 'namespaces', [])"}},
		{"wordpress", contract.Recognise{Is: "a WordPress site", Home: "text.contains('/wp-content/')",
			Path: "/wp-json/?_fields=namespaces", If: "'wp/v2' in get(body, 'namespaces', [])"}},
		{"nextcloud", contract.Recognise{Is: "a Nextcloud", Path: "/status.php", If: "get(body, 'productname', '') == 'Nextcloud'"}},
		{"helpdesk", contract.Recognise{Is: "a helpdesk", Home: "host.endsWith('.helpdesk.example')",
			Set: map[string]string{"subdomain": "host.split('.')[0]", "seen": "headers['x-seen']", "gone": "headers['not-there']"}}},
	} {
		r, err := connector.NewRecogniser(x.r)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, Rule{x.key, r})
	}
	return out
}

func keys(f Found) []string {
	out := []string{}
	for _, s := range f.Systems {
		out = append(out, s.Key)
	}
	return out
}

func TestLookSaysWhatIsThere(t *testing.T) {
	const wp, shop = `{"namespaces":["wp/v2"]}`, `{"namespaces":["wp/v2","wc/v3"]}`
	const theme = `<link href="/wp-content/themes/x.css">`
	for name, c := range map[string]struct {
		typed   string
		sites   map[string]map[string]string
		address string
		moved   bool
		want    []string
		asked   int
	}{
		"WordPress": {"example.org", map[string]map[string]string{"https://example.org": {"/": theme, "/wp-json/": wp}},
			"https://example.org", false, []string{"wordpress"}, 2},
		"with a shop on its home page": {"https://example.org/", map[string]map[string]string{"https://example.org": {"/": theme + `<script src="/wp-content/plugins/woocommerce/a.js">`}},
			"https://example.org", false, []string{"wordpress", "woocommerce"}, 1},
		"with a shop further in": {"example.org", map[string]map[string]string{"https://example.org": {"/": theme, "/wp-json/": shop}},
			"https://example.org", false, []string{"wordpress", "woocommerce"}, 2},
		"that shows nothing at home": {"example.org", map[string]map[string]string{"https://example.org": {"/": "hello", "/wp-json/": shop}},
			"https://example.org", false, []string{"wordpress", "woocommerce"}, 3},
		"moved to www": {"example.org", map[string]map[string]string{"https://example.org": {"/": "-> https://www.example.org/"}, "https://www.example.org": {"/": theme, "/wp-json/": wp}},
			"https://www.example.org", true, []string{"wordpress"}, 3},
		"without https": {"example.org", map[string]map[string]string{"http://example.org": {"/": theme, "/wp-json/": wp}},
			"http://example.org", false, []string{"wordpress"}, 2},
		"in a folder": {"example.org/blog/", map[string]map[string]string{"https://example.org": {"/blog/": theme, "/blog/wp-json/": wp}},
			"https://example.org/blog", false, []string{"wordpress"}, 2},
		"a page of it": {"example.org/about/us.html?x=1#y", map[string]map[string]string{"https://example.org": {"/": theme, "/about/": theme, "/wp-json/": wp}},
			"https://example.org/about", false, []string{"wordpress"}, 3},
		"Nextcloud": {"cloud.example.org", map[string]map[string]string{"https://cloud.example.org": {"/": "-> /index.php/login", "/index.php/login": "Log in", "/status.php": `{"productname":"Nextcloud"}`}},
			"https://cloud.example.org", false, []string{"nextcloud"}, 4},
		"Nextcloud in a folder": {"example.org/cloud", map[string]map[string]string{"https://example.org": {"/": "hello", "/cloud/": "-> /cloud/index.php/login", "/cloud/index.php/login": "Log in", "/cloud/status.php": `{"productname":"Nextcloud"}`}},
			"https://example.org/cloud", false, []string{"nextcloud"}, 5},
		"nothing known": {"example.org", map[string]map[string]string{"https://example.org": {"/": "hello"}},
			"https://example.org", false, []string{}, 3},
	} {
		sites := map[string]http.HandlerFunc{}
		for k, p := range c.sites {
			sites[k] = pages(p)
		}
		w := newWeb(t, sites)
		got, err := Look(t.Context(), w.Client, c.typed, rules(t))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got.Address != c.address || got.Moved != c.moved || !slices.Equal(keys(got), c.want) || len(w.asked) != c.asked {
			t.Errorf("%s: %+v, asked %v", name, got, w.asked)
		}
	}
}

func TestLookFillsTheForm(t *testing.T) {
	w := newWeb(t, map[string]http.HandlerFunc{"https://acme.helpdesk.example": pages(map[string]string{"/": "hello"}),
		"https://example.org": pages(map[string]string{"/": "/wp-content/", "/shop/": "/wp-content/", "/wp-json/": `{"namespaces":["wp/v2"]}`})})
	got, err := Look(t.Context(), w.Client, "acme.helpdesk.example", rules(t))
	if err != nil || len(got.Systems) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	if s := got.Systems[0].Set; len(s) != 2 || s["subdomain"] != "acme" || s["seen"] != "a, b" {
		t.Fatalf("set: %v", s)
	}
	// Typed from a page of the site, the system is at the top.
	if got, err = Look(t.Context(), w.Client, "example.org/shop/", rules(t)); err != nil || got.Systems[0].Set["base_url"] != "https://example.org" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestLookStaysWithinItsLimits(t *testing.T) {
	big := strings.Repeat("x", maxPage) + "/wp-content/"
	w := newWeb(t, map[string]http.HandlerFunc{
		"https://big.example.org":  func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, big) },
		"https://slow.example.org": func(w http.ResponseWriter, r *http.Request) { endless(w, r) },
		"https://many.example.org": pages(map[string]string{"/": "hello"}),
	})
	if got, err := Look(t.Context(), w.Client, "big.example.org", rules(t)); err != nil || len(got.Systems) != 0 {
		t.Errorf("read past the limit: %+v %v", got, err)
	}

	var many []Rule
	for i := range 40 {
		r, err := connector.NewRecogniser(contract.Recognise{Is: "x", Path: fmt.Sprintf("/p%d", i%30), If: "status == 200"})
		if err != nil {
			t.Fatal(err)
		}
		many = append(many, Rule{fmt.Sprint("k", i), r})
	}
	w.asked = nil
	if _, err := Look(t.Context(), w.Client, "many.example.org", many); err != nil || len(w.asked) != maxPages {
		t.Errorf("asked %d pages: %v", len(w.asked), err)
	}

	// A page that never ends is read until its time is up, and what came still counts.
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if got, err := Look(ctx, w.Client, "slow.example.org", rules(t)); err != nil || !slices.Equal(keys(got), []string{"wordpress"}) {
		t.Errorf("an endless page: %+v %v", got, err)
	}
}

func endless(w http.ResponseWriter, r *http.Request) {
	for r.Context().Err() == nil {
		fmt.Fprint(w, "/wp-content/")
		w.(http.Flusher).Flush()
		time.Sleep(20 * time.Millisecond)
	}
}

func TestLookGoesNowhereElse(t *testing.T) {
	inside := false
	w := newWeb(t, map[string]http.HandlerFunc{
		"https://example.org":   pages(map[string]string{"/": "-> http://127.0.0.1/admin"}),
		"https://example.net":   pages(map[string]string{"/": "-> http://localhost/"}),
		"http://127.0.0.1":      func(http.ResponseWriter, *http.Request) { inside = true },
		"http://localhost":      func(http.ResponseWriter, *http.Request) { inside = true },
		"https://loop.example":  pages(map[string]string{"/": "-> /"}),
		"https://other.example": pages(map[string]string{"/": "hello", "/wp-json/": "-> https://www.example.com/wp-json/", "/status.php": "-> ftp://x/"}),
		"https://www.example.com": func(http.ResponseWriter, *http.Request) {
			t.Error("a page of another site was read")
		},
	})
	for typed, want := range map[string]string{
		"example.org": "your own network", "example.net": "your own network", "loop.example": "without end",
		"nowhere.example": "does not answer", "": "Type the address", "ftp://example.org": "Type the address",
		"https://me:secret@example.org": "Type the address", "two words": "Type the address",
	} {
		_, err := Look(t.Context(), w.Client, typed, rules(t))
		var e *Error
		if !errors.As(err, &e) || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", typed, err)
		}
	}
	if inside {
		t.Error("a site sent incentru to an address on the local network")
	}
	if got, err := Look(t.Context(), w.Client, "other.example", rules(t)); err != nil || len(got.Systems) != 0 {
		t.Errorf("%+v %v", got, err)
	}
}

// from is a connection that says it reached another address.
type from struct {
	net.Conn
	addr net.Addr
}

func (f from) RemoteAddr() net.Addr { return f.addr }

func TestLookFollowsNoNameIntoTheLocalNetwork(t *testing.T) {
	w := newWeb(t, map[string]http.HandlerFunc{
		"https://example.org":        pages(map[string]string{"/": "-> https://inside.example.net/"}),
		"https://wiki.example.org":   pages(map[string]string{"/": "-> https://inside.example.net/"}),
		"https://blog.example.org":   pages(map[string]string{"/": "/wp-content/"}),
		"https://inside.example.net": pages(map[string]string{"/": "/wp-content/"}),
	})
	at := map[string]string{"example.org": "93.184.215.14", "blog.example.org": "93.184.215.14", "wiki.example.org": "10.0.0.8", "inside.example.net": "10.0.0.7"}
	tr := w.Client.Transport.(*http.Transport)
	dial := tr.DialContext
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		c, err := dial(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		host, _, _ := net.SplitHostPort(addr)
		return from{c, &net.TCPAddr{IP: net.ParseIP(at[host]), Port: 443}}, nil
	}
	_, err := Look(t.Context(), w.Client, "example.org", rules(t))
	if err == nil || !strings.Contains(err.Error(), "your own network") || len(w.asked) != 1 {
		t.Fatalf("%v, asked %v", err, w.asked)
	}
	// A site that is on the local network itself may send to another there.
	if got, err := Look(t.Context(), w.Client, "wiki.example.org", rules(t)); err != nil || got.Address != "https://inside.example.net" {
		t.Fatalf("%+v %v", got, err)
	}
	// What is asked after the look goes nowhere else either, when the name leads elsewhere by then.
	got, err := Look(t.Context(), w.Client, "blog.example.org", rules(t))
	if err != nil {
		t.Fatal(err)
	}
	at["blog.example.org"] = "10.0.0.7"
	if resp, err := got.Client.Get("https://blog.example.org/wp-json/"); err == nil {
		resp.Body.Close()
		t.Fatal("the site led into the local network after the look")
	}
}

type refused struct{ asked int }

func (r *refused) RoundTrip(req *http.Request) (*http.Response, error) {
	r.asked++
	return nil, &connector.EgressRefused{Host: req.URL.Hostname()}
}

func TestLookKeepsToTheOwnersLocks(t *testing.T) {
	r := &refused{}
	_, err := Look(t.Context(), &http.Client{Transport: r}, "example.org", rules(t))
	if err == nil || !strings.Contains(err.Error(), "does not let incentru reach example.org") || r.asked != 1 {
		t.Fatalf("%v, asked %d times", err, r.asked)
	}
}
