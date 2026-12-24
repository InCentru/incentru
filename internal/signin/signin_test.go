// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package signin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
)

const back = "http://127.0.0.1:4100/signed-in"

// site serves handler under any host name: the client dials every address to it, http and https
// alike.
func site(t *testing.T, handler http.HandlerFunc) *http.Client {
	t.Helper()
	plain := httptest.NewServer(handler)
	t.Cleanup(plain.Close)
	secure := httptest.NewTLSServer(handler)
	t.Cleanup(secure.Close)
	c := secure.Client()
	tr := c.Transport.(*http.Transport).Clone()
	tr.TLSClientConfig.InsecureSkipVerify = true
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, plain.Listener.Addr().String())
	}
	tr.DialTLSContext = nil
	dial := tr.DialContext
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if strings.HasSuffix(addr, ":443") || strings.HasSuffix(addr, ":8443") {
			return (&net.Dialer{}).DialContext(ctx, network, secure.Listener.Addr().String())
		}
		return dial(ctx, network, addr)
	}
	return &http.Client{Transport: tr}
}

type wp struct {
	auth string // the "authentication" of the API index
	home string
}

func (s wp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/wp-json/", "/blog/wp-json/":
		fmt.Fprintf(w, `{"name":"Example","namespaces":["oembed/1.0","wp/v2"],"authentication":%s}`, s.auth)
	case "/", "/blog/":
		fmt.Fprint(w, s.home)
	default:
		http.NotFound(w, r)
	}
}

func offers(page string) string {
	return `{"application-passwords":{"endpoints":{"authorization":"` + page + `"}}}`
}

func generator(v string) string {
	return `<html><head><meta name="viewport" content="width=device-width"><meta name="generator" content="WordPress ` + v + `"></head></html>`
}

func TestWordPressAsksOnItsOwnPage(t *testing.T) {
	for name, c := range map[string]struct {
		address, page, home string
		wantAddress, site   string
	}{
		"a site":           {"https://example.org", "https://example.org/wp-admin/authorize-application.php", generator("7.2"), "https://example.org", "https://example.org"},
		"no scheme":        {"example.org/", "https://example.org/wp-admin/authorize-application.php", generator("7.0.1"), "https://example.org", "https://example.org"},
		"in a folder":      {"https://example.org/blog/", "https://example.org/blog/wp-admin/authorize-application.php", "", "https://example.org/blog", "https://example.org/blog"},
		"hidden version":   {"https://example.org", "https://www.example.org/wp-admin/authorize-application.php", "<html></html>", "https://example.org", "https://www.example.org"},
		"http at home":     {"http://192.168.1.20:8080", "http://192.168.1.20:8080/wp-admin/authorize-application.php", generator("8.0"), "http://192.168.1.20:8080", "http://192.168.1.20:8080"},
		"http, sends to s": {"http://nas.local", "https://nas.local/wp-admin/authorize-application.php", "", "http://nas.local", "https://nas.local"},
	} {
		got, err := Start(t.Context(), site(t, wp{offers(c.page), c.home}.ServeHTTP), contract.SignInWordPress, c.address, back, "st&te")
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		u, _ := url.Parse(got.URL)
		q := u.Query()
		u.RawQuery = ""
		if u.String() != c.page || got.Address != c.wantAddress || got.Site != c.site {
			t.Errorf("%s: %+v", name, got)
		}
		if q.Get("app_name") != "incentru" || q.Get("app_id") != appID || q.Get("success_url") != back+"?state=st%26te" ||
			q.Get("reject_url") != back+"?error=access_denied&state=st%26te" {
			t.Errorf("%s: %v", name, q)
		}
	}
}

func TestWordPressThatCannotDoItSaysSo(t *testing.T) {
	const page = "https://example.org/wp-admin/authorize-application.php"
	for name, c := range map[string]struct {
		address string
		serve   http.HandlerFunc
		want    string
	}{
		"turned off, as PHP writes it": {"https://example.org", wp{`[]`, generator("7.2")}.ServeHTTP, "turned off"},
		"turned off":                   {"https://example.org", wp{`{}`, generator("7.2")}.ServeHTTP, "turned off"},
		"too old":                      {"https://example.org", wp{offers(page), generator("6.9.1")}.ServeHTTP, "older WordPress"},
		"another site's page":          {"https://example.org", wp{offers("https://example.net/wp-admin/authorize-application.php"), ""}.ServeHTTP, "another address"},
		"another port's page":          {"https://example.org", wp{offers("https://example.org:8443/wp-admin/authorize-application.php"), ""}.ServeHTTP, "another address"},
		"a page without encryption":    {"https://example.org", wp{offers("http://example.org/wp-admin/authorize-application.php"), ""}.ServeHTTP, "another address"},
		"a script for a page":          {"https://example.org", wp{offers("javascript:alert(1)"), ""}.ServeHTTP, "another address"},
		"http in public":               {"http://example.org", wp{offers("http://example.org/wp-admin/authorize-application.php"), ""}.ServeHTTP, "not encrypted"},
		"http in public, turned off":   {"http://example.org", wp{`[]`, ""}.ServeHTTP, "not encrypted"},
		"API closed":                   {"https://example.org", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(401) }, "API closed"},
		"not WordPress":                {"https://example.org", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "<html>hello</html>") }, "No WordPress API"},
	} {
		_, err := Start(t.Context(), site(t, c.serve), contract.SignInWordPress, c.address, back, "s")
		var e *Error
		if !errors.As(err, &e) || !e.ByHand || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestStartFollowsOnlyTheSiteItself(t *testing.T) {
	const page = "https://www.example.org/wp-admin/authorize-application.php"
	to := func(where string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.TLS == nil || !strings.HasPrefix(r.Host, "www.") {
				w.Header().Set("Location", where+r.URL.Path)
				w.WriteHeader(http.StatusMovedPermanently)
				return
			}
			wp{offers(page), ""}.ServeHTTP(w, r)
		}
	}
	got, err := Start(t.Context(), site(t, to("https://www.example.org")), contract.SignInWordPress, "http://example.org", back, "s")
	if err != nil || got.Address != "https://www.example.org" {
		t.Fatalf("to the site's own www address: %+v %v", got, err)
	}
	for name, where := range map[string]string{
		"another site":        "https://example.net",
		"a look-alike":        "https://example.org.example.net",
		"a loop":              "https://example.org",
		"without encryption":  "http://www.example.org",
		"another port's site": "https://www.example.org:8443",
	} {
		if got, err := Start(t.Context(), site(t, to(where)), contract.SignInWordPress, "https://example.org", back, "s"); err == nil {
			t.Errorf("%s: %+v", name, got)
		}
	}
	for _, address := range []string{"", "https://", "ftp://example.org", "https://user:pass@example.org"} {
		if _, err := Start(t.Context(), http.DefaultClient, contract.SignInWordPress, address, back, "s"); err == nil {
			t.Errorf("address %q was taken", address)
		}
	}
}

func TestCheckSite(t *testing.T) {
	for answered, good := range map[string]bool{
		"https://example.org":          true,
		"https://WWW.example.org/blog": true,
		"http://example.org":           false,
		"https://example.net":          false,
		"https://example.org:8443":     false,
		"":                             false,
		"%":                            false,
	} {
		if err := CheckSite("https://example.org", answered); (err == nil) != good {
			t.Errorf("%q: %v", answered, err)
		}
	}
}

// nextcloud is a Nextcloud that calls itself self and gives a password after waits questions.
func nextcloud(self string, waits int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.UserAgent() != "incentru" {
			http.Error(w, "", http.StatusBadRequest)
			return
		}
		switch strings.TrimPrefix(r.URL.Path, "/cloud") {
		case "/index.php/login/v2":
			_ = json.NewEncoder(w).Encode(map[string]any{"login": self + "/index.php/login/v2/flow/abc",
				"poll": map[string]string{"token": "t0ken", "endpoint": self + "/login/v2/poll"}})
		case "/login/v2/poll":
			if r.PostFormValue("token") != "t0ken" || waits != 0 {
				waits--
				http.NotFound(w, r)
				return
			}
			waits = -1
			_ = json.NewEncoder(w).Encode(map[string]string{"server": self, "loginName": "ana", "appPassword": "app-secret"})
		default:
			http.NotFound(w, r)
		}
	}
}

func TestNextcloudGivesThePasswordOnce(t *testing.T) {
	// Behind a proxy, a Nextcloud often calls itself http.
	for _, self := range []string{"https://cloud.example.org", "http://cloud.example.org", "http://cloud.example.org:8080"} {
		c := site(t, nextcloud(self, 1))
		got, err := Start(t.Context(), c, contract.SignInNextcloud, "https://cloud.example.org/", back, "s")
		if err != nil {
			t.Fatalf("%s: %v", self, err)
		}
		if got.URL != "https://cloud.example.org/index.php/login/v2/flow/abc" || got.Poll.Endpoint != "https://cloud.example.org/login/v2/poll" ||
			got.Address != "https://cloud.example.org" {
			t.Fatalf("%s: %+v", self, got)
		}
		if _, waiting, err := Ask(t.Context(), c, got.Poll); err != nil || !waiting {
			t.Fatalf("before the approval: %v %v", waiting, err)
		}
		if a, waiting, err := Ask(t.Context(), c, got.Poll); err != nil || waiting || a != (Answer{"ana", "app-secret"}) {
			t.Fatalf("after the approval: %+v %v %v", a, waiting, err)
		}
		if _, waiting, err := Ask(t.Context(), c, got.Poll); err != nil || !waiting {
			t.Fatalf("a second time: %v %v", waiting, err)
		}
	}
	got, err := Start(t.Context(), site(t, nextcloud("https://example.org/cloud", 0)), contract.SignInNextcloud, "https://example.org/cloud", back, "s")
	if err != nil || got.Address != "https://example.org/cloud" || got.Poll.Endpoint != "https://example.org/cloud/login/v2/poll" {
		t.Fatalf("in a folder: %+v %v", got, err)
	}
}

func TestNextcloudOnAnotherAddressIsRefused(t *testing.T) {
	for name, c := range map[string]struct {
		address string
		serve   http.HandlerFunc
		want    string
		byHand  bool
	}{
		"another host":   {"https://cloud.example.org", nextcloud("https://files.example.org", 0), "calls itself files.example.org", false},
		"no login flow":  {"https://cloud.example.org", http.NotFound, "No Nextcloud", true},
		"http in public": {"http://cloud.example.org", nextcloud("http://cloud.example.org", 0), "not encrypted", true},
	} {
		_, err := Start(t.Context(), site(t, c.serve), contract.SignInNextcloud, c.address, back, "s")
		var e *Error
		if !errors.As(err, &e) || e.ByHand != c.byHand || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// The answer of a poll is about the same Nextcloud too, and a poll that is sent elsewhere
	// does not take the token there.
	asked := 0
	c := site(t, func(w http.ResponseWriter, r *http.Request) {
		asked++
		if r.URL.Path == "/away" {
			http.Redirect(w, r, "https://example.net/poll", http.StatusTemporaryRedirect)
			return
		}
		fmt.Fprint(w, `{"server":"https://example.net","loginName":"ana","appPassword":"app-secret"}`)
	})
	for _, path := range []string{"/other", "/away"} {
		if a, waiting, err := Ask(t.Context(), c, Poll{Endpoint: "https://cloud.example.org" + path, Token: "t"}); err == nil || waiting || a != (Answer{}) {
			t.Errorf("%s: %+v %v %v", path, a, waiting, err)
		}
	}
	if asked != 2 {
		t.Fatalf("the redirect was followed: %d requests", asked)
	}
}

func TestErrorsNameNoSecret(t *testing.T) {
	c := &http.Client{Transport: refuse{}}
	_, waiting, err := Ask(t.Context(), c, Poll{Endpoint: "https://cloud.example.org/poll", Token: "t0ken"})
	if !waiting || err != nil {
		t.Fatalf("a Nextcloud that cannot be reached for a moment: %v %v", waiting, err)
	}
	_, err = Start(t.Context(), c, contract.SignInWordPress, "https://example.org", back, "st4te")
	if err == nil || strings.Contains(err.Error(), "wp-json") || strings.Contains(err.Error(), "st4te") {
		t.Fatalf("error: %v", err)
	}
}

type refuse struct{}

func (refuse) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("connection refused")
}
