// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

func TestRequestsSendFormRawAndMultipartBodies(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ct := r.Header.Get("Content-Type")
		if strings.HasPrefix(ct, "multipart/form-data") {
			mr, err := r.MultipartReader()
			if err != nil {
				t.Error(err)
				return
			}
			for p, err := mr.NextPart(); err == nil; p, err = mr.NextPart() {
				data, _ := io.ReadAll(p)
				got = append(got, p.FormName()+"|"+p.FileName()+"|"+p.Header.Get("Content-Type")+"|"+string(data))
			}
		} else {
			raw, _ := io.ReadAll(r.Body)
			got = append(got, ct+"|"+string(raw))
		}
		writeJSON(w, map[string]any{})
	}))
	defer srv.Close()
	d := lang2(t, srv, ``, `{"method":"POST","path":"'/form'","form":{"grant":"'x y'","tags":"['a', 'b']","none":"null"}},
		{"method":"POST","path":"'/raw'","body":"'<a>' + input.v + '</a>'","content_type":"application/xml"},
		{"method":"POST","path":"'/up'","multipart":[{"name":"note","value":"input.v"},
			{"name":"file","value":"base64.encode(b'hello')","filename":"'h.txt'","encoding":"base64","content_type":"text/plain"}]}`, "{}")
	mustGo(t, d, srv, map[string]any{"v": "1"})
	want := []string{"application/x-www-form-urlencoded|grant=x+y&tags=a&tags=b", "application/xml|<a>1</a>",
		"note|||1", "file|h.txt|text/plain|hello"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got\n%s", strings.Join(got, "\n"))
	}
}

func TestXMLResponsesBecomeObjects(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/xml")
		switch r.URL.Path {
		case "/api/fault":
			w.WriteHeader(http.StatusInternalServerError)
			io.WriteString(w, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><s:Fault>
				<faultcode>s:Client</faultcode><faultstring>No such user</faultstring></s:Fault></s:Body></s:Envelope>`)
		case "/api/one":
			io.WriteString(w, `<users><user id="1">Ann</user></users>`)
		default:
			io.WriteString(w, `<?xml version="1.0"?><ns:users xmlns:ns="urn:x" count="2">
				<ns:user id="1"><name>Ann</name><role>admin</role><role>dev</role></ns:user>
				<ns:user id="2"><name>Bo</name></ns:user></ns:users>`)
		}
	}))
	defer srv.Close()
	d := lang2(t, srv, `"error_message":"get(body, 'Envelope.Body.Fault.faultstring', '')",`,
		`{"name":"x","method":"GET","path":"'/many'","response":"xml"},{"name":"y","method":"GET","path":"'/one'","response":"xml"}`,
		"{'count': r.x.body.users['@count'], 'names': r.x.body.users.user.map(u, u.name), 'roles': asList(r.x.body.users.user[0].role), "+
			"'bo': asList(get(r.x.body.users.user[1], 'role')), 'one': asList(r.y.body.users.user).map(u, u['#text'] + u['@id'])}")
	out := mustGo(t, d, srv, nil)
	if got := asJSON(out); got != `{"bo":[],"count":"2","names":["Ann","Bo"],"one":["Ann1"],"roles":["admin","dev"]}` {
		t.Fatalf("out: %s", got)
	}
	d = lang2(t, srv, `"error_message":"get(body, 'Envelope.Body.Fault.faultstring', '')",`, `{"name":"x","method":"GET","path":"'/fault'","response":"xml"}`, "{}")
	_, err := goAction(d, srv, nil)
	if e, ok := err.(*Error); !ok || e.Code != agentv2.ErrorCode_ERROR_CODE_TRANSIENT || !strings.Contains(e.Detail, "No such user") {
		t.Fatalf("fault: %#v", err)
	}
}

func TestParseRefusesTwoBodies(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	raw := `{"key":"t","name":"T","kind":"declarative","language":2,"base_url":"conn.base","actions":{"go":{"requests":[
		{"method":"POST","path":"'/x'","json":"{}","form":{"a":"'b'"}}]}}}`
	if _, err := NewDeclarative([]byte(raw)); err == nil || !strings.Contains(err.Error(), "give one") {
		t.Fatalf("err: %v", err)
	}
}

func TestAfterChecksGiveTheirErrorCode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusPreconditionFailed)
	}))
	defer srv.Close()
	d := lang2(t, srv, "",
		`{"name":"x","method":"POST","path":"'/users'","ok_status":[412],"after":[{"if":"r.x.status == 412","error":"'The user exists'","code":"conflict"}]}`, "{}")
	_, err := goAction(d, srv, nil)
	if e, ok := err.(*Error); !ok || e.Code != agentv2.ErrorCode_ERROR_CODE_CONFLICT || !strings.Contains(e.Detail, "The user exists") {
		t.Fatalf("err: %#v", err)
	}
}

func TestRequireTakesNonEmptyStringsAndNumbers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"path":"`+r.URL.Path+`"}`)
	}))
	defer srv.Close()
	d, err := NewDeclarative([]byte(`{"key":"t","name":"T","kind":"declarative","language":1,"base_url":"conn.base",` +
		`"actions":{"go":{"require":["n"],"requests":[{"name":"x","path":"'/issues/' + seg(input.n)"}],"output":"{'path': r.x.body.path}"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	d.client = func(clientTLS, time.Duration) (*http.Client, error) { return srv.Client(), nil }
	for _, n := range []any{42.0, " 42 "} {
		out, err := goAction(d, srv, map[string]any{"n": n})
		if err != nil || out["path"] != "/issues/42" {
			t.Errorf("%#v: %v %v", n, out, err)
		}
	}
	for _, n := range []any{nil, " ", true} {
		_, err := goAction(d, srv, map[string]any{"n": n})
		if e, ok := err.(*Error); !ok || e.Code != agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT {
			t.Errorf("%#v: %v", n, err)
		}
	}
}
