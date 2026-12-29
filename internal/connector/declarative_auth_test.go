// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"io"
	"log"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

func TestAPIKeyInTheQuery(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"uri": r.URL.RequestURI()})
	}))
	defer srv.Close()
	d := lang2(t, srv, `"auth":[{"type":"query","param":"api_key","value":"'k&1'"}],`,
		`{"name":"x","method":"GET","path":"'/x'","query":{"a":"'b'"}},{"name":"y","method":"GET","path":"'/y'"}`, "{'x': r.x.body.uri, 'y': r.y.body.uri}")
	if out := mustGo(t, d, srv, nil); out["x"] != "/api/x?a=b&api_key=k%261" || out["y"] != "/api/y?api_key=k%261" {
		t.Fatalf("out: %v", out)
	}
}

func TestHMACSignsEachRequest(t *testing.T) {
	key := []byte("s3cret")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		msg := r.Method + "\n" + r.URL.EscapedPath() + "\n" + r.URL.RawQuery + "\n" + r.Header.Get("X-Timestamp") + "\n" + string(body)
		m := hmac.New(sha256.New, key)
		m.Write([]byte(msg))
		if r.Header.Get("X-Signature") != "v1="+hex.EncodeToString(m.Sum(nil)) || r.Header.Get("X-Timestamp") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		writeJSON(w, map[string]any{"ok": true})
	}))
	defer srv.Close()
	d := lang2(t, srv, `"auth":[{"type":"hmac","key":"'czNjcmV0'","key_encoding":"base64","headers":{"X-Timestamp":"req.timestamp"},
		"message":"req.method + '\\n' + req.path + '\\n' + req.query + '\\n' + req.timestamp + '\\n' + req.body",
		"header":"X-Signature","value":"'v1=' + sig.hex"}],`,
		`{"name":"x","method":"POST","path":"'/x'","query":{"q":"'a b'"},"json":"{'n': 1}"}`, "{'ok': r.x.body.ok}")
	if out := mustGo(t, d, srv, nil); out["ok"] != true {
		t.Fatalf("out: %v", out)
	}
}

func TestSigV4MatchesAWSTestVectors(t *testing.T) {
	c := awsCreds{id: "AKIDEXAMPLE", secret: "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY", region: "us-east-1", service: "service"}
	at := time.Date(2015, 8, 30, 12, 36, 0, 0, time.UTC)
	for _, v := range []struct{ method, url, sig string }{
		{"GET", "https://example.amazonaws.com/", "5fa00fa31553b73ebf1942676e86291e8372ff2a2260956d9b8aae1d763fbf31"},
		{"POST", "https://example.amazonaws.com/", "5da7c1a2acd57cee7505fc6676e4e544621c30862966e37dddb68e92efbe5d6b"},
		{"GET", "https://example.amazonaws.com/?Param2=value2&Param1=value1", "b97d918cfa904a5beff61c982a1b6f458b799221646efd99d3219ec94cdf2500"},
	} {
		h, _ := http.NewRequest(v.method, v.url, nil)
		sigv4(h, nil, c, at)
		want := "AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/20150830/us-east-1/service/aws4_request, SignedHeaders=host;x-amz-date, Signature=" + v.sig
		if got := h.Header.Get("Authorization"); got != want {
			t.Errorf("%s %s:\n got %s\nwant %s", v.method, v.url, got, want)
		}
	}
}

func TestSigV4SignsRequestsWithASessionToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a := r.Header.Get("Authorization")
		ok := strings.HasPrefix(a, "AWS4-HMAC-SHA256 Credential=AKID/") && strings.Contains(a, "/eu-west-1/execute-api/aws4_request") &&
			strings.Contains(a, "SignedHeaders=host;x-amz-date;x-amz-security-token,") && r.Header.Get("X-Amz-Security-Token") == "tok"
		writeJSON(w, map[string]any{"ok": ok})
	}))
	defer srv.Close()
	d := lang2(t, srv, `"auth":[{"type":"aws_sigv4","access_key_id":"'AKID'","secret_access_key":"'sk'","session_token":"'tok'","region":"'eu-west-1'","service":"'execute-api'"}],`,
		`{"name":"x","method":"GET","path":"'/x'"}`, "{'ok': r.x.body.ok}")
	if out := mustGo(t, d, srv, nil); out["ok"] != true {
		t.Fatalf("out: %v", out)
	}
}

func TestRefreshTokenGrantKeepsARotatedToken(t *testing.T) {
	var grants []string
	var access atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			_ = r.ParseForm()
			grants = append(grants, r.Form.Get("grant_type")+":"+r.Form.Get("refresh_token"))
			n := access.Add(1)
			writeJSON(w, map[string]any{"access_token": "at" + scalarText(float64(n)), "refresh_token": "rt" + scalarText(float64(n)), "expires_in": 3600})
			return
		}
		if r.Header.Get("Authorization") != "Bearer at"+scalarText(float64(access.Load())) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		writeJSON(w, map[string]any{"ok": true})
	}))
	defer srv.Close()
	d := lang2(t, srv, `"auth":[{"type":"oauth2_refresh_token","token_url":"conn.base + '/token'","client_id":"'c'","refresh_token":"'rt0'"}],`,
		`{"name":"x","method":"GET","path":"'/x'"}`, "{'ok': r.x.body.ok}")
	mustGo(t, d, srv, nil)
	mustGo(t, d, srv, nil) // the cached token
	access.Add(1)          // the target revokes the access token: a 401, then a refresh with the rotated token
	mustGo(t, d, srv, nil)
	if got := strings.Join(grants, ","); got != "refresh_token:rt0,refresh_token:rt1" {
		t.Fatalf("grants: %s", got)
	}
}

// rotatingTarget is a fake API whose token endpoint rotates the refresh token on every grant:
// grant n returns at<n> and rt<n>. Only the latest access token opens /api/x.
type rotatingTarget struct {
	srv    *httptest.Server
	client string // its own: replaced tokens are kept by endpoint and client, and a port can come back
	mu     sync.Mutex
	grants []string
	access atomic.Int64
}

var rotatingTargets atomic.Int64

func newRotatingTarget(t *testing.T, delay time.Duration) *rotatingTarget {
	rt := &rotatingTarget{client: "rotating" + strconv.FormatInt(rotatingTargets.Add(1), 10)}
	rt.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			_ = r.ParseForm()
			time.Sleep(delay)
			rt.mu.Lock()
			rt.grants = append(rt.grants, r.Form.Get("refresh_token"))
			rt.mu.Unlock()
			n := rt.access.Add(1)
			writeJSON(w, map[string]any{"access_token": "at" + scalarText(float64(n)), "refresh_token": "rt" + scalarText(float64(n)), "expires_in": 3600})
			return
		}
		if r.Header.Get("Authorization") != "Bearer at"+scalarText(float64(rt.access.Load())) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		writeJSON(w, map[string]any{"ok": true})
	}))
	t.Cleanup(rt.srv.Close)
	return rt
}

func (rt *rotatingTarget) sent() string {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return strings.Join(rt.grants, ",")
}

// run runs the action on a connection that gives refreshToken, with keep told of rotations.
func (rt *rotatingTarget) run(t *testing.T, refreshToken string, keep RotationFunc) {
	t.Helper()
	d := lang2(t, rt.srv, `"auth":[{"type":"oauth2_refresh_token","token_url":"conn.base + '/token'","client_id":"conn.client","refresh_token":"conn.refresh_token"}],`,
		`{"name":"x","method":"GET","path":"'/x'"}`, "{'ok': r.x.body.ok}")
	ctx := context.Background()
	if keep != nil {
		ctx = WithRotation(ctx, keep)
	}
	out, err := d.Invoke(ctx, Call{Action: "go", Connection: map[string]any{"base": rt.srv.URL, "client": rt.client, "refresh_token": refreshToken}})
	if err != nil || out["ok"] != true {
		t.Fatalf("out %v, err %v", out, err)
	}
}

func TestARotatedRefreshTokenIsHandedOnAndItsAccessTokenReused(t *testing.T) {
	rt := newRotatingTarget(t, 0)
	var kept []string
	keep := func(replaced []string, next string) { kept = append(kept, strings.Join(replaced, "|")+">"+next) }
	rt.run(t, "rt0", keep)
	// The connection now gives the rotated token: the access token it was traded with is reused.
	rt.run(t, "rt1", keep)
	// The target revokes the access token: a refresh with the latest token, from either one.
	rt.access.Add(1)
	rt.run(t, "rt1", keep)
	rt.run(t, "rt0", keep)
	if got := rt.sent(); got != "rt0,rt1" {
		t.Fatalf("refresh tokens sent: %s", got)
	}
	if got := strings.Join(kept, ","); got != "rt0>rt1,rt1>rt3" {
		t.Fatalf("rotations: %s", got)
	}
	// A connection that still gives the first token, after both rotations, names it and the
	// token sent in its place.
	rt.access.Add(1)
	rt.run(t, "rt0", keep)
	if got := kept[len(kept)-1]; got != "rt0|rt3>rt5" {
		t.Fatalf("rotation from an earlier token: %s", got)
	}
}

func TestRunsRefreshOneAtATime(t *testing.T) {
	rt := newRotatingTarget(t, 50*time.Millisecond)
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rt.run(t, "rt0", nil)
		}()
	}
	wg.Wait()
	if got := rt.sent(); got != "rt0" {
		t.Fatalf("refresh tokens sent: %s", got)
	}
}

func TestSessionLoginIsReusedAndRenewedAfterA401(t *testing.T) {
	var logins atomic.Int64
	var valid atomic.Value
	valid.Store("")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/login":
			_ = r.ParseForm()
			if r.Form.Get("user") != "ann" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			n := logins.Add(1)
			sid := "s" + scalarText(float64(n))
			valid.Store(sid)
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: sid})
			writeJSON(w, map[string]any{"token": sid, "ttl": 900})
		case "/api/always":
			w.WriteHeader(http.StatusUnauthorized)
		default:
			c, _ := r.Cookie("sid")
			if c == nil || c.Value != valid.Load() || r.Header.Get("X-Session") != "S "+c.Value {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			writeJSON(w, map[string]any{"ok": true})
		}
	}))
	defer srv.Close()
	top := `"auth":[{"type":"session","login":{"path":"'/login'","form":{"user":"input.user"}},"token":"resp.body.token","cookie":true,
		"header":"X-Session","value":"'S ' + session.token","expires_s":"resp.body.ttl"}],`
	d := lang2(t, srv, top, `{"name":"x","method":"GET","path":"'/x'"}`, "{'ok': r.x.body.ok}")
	user := map[string]any{"user": "ann"}
	mustGo(t, d, srv, user)
	mustGo(t, d, srv, user)
	if logins.Load() != 1 {
		t.Fatalf("logins: %d", logins.Load())
	}
	valid.Store("") // the session ends on the target's side
	mustGo(t, d, srv, user)
	if logins.Load() != 2 {
		t.Fatalf("logins after a 401: %d", logins.Load())
	}
	// A second 401 in a row fails.
	d = lang2(t, srv, top, `{"name":"x","method":"GET","path":"'/always'"}`, "{}")
	_, err := goAction(d, srv, user)
	if e, ok := err.(*Error); !ok || e.Code != agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED || logins.Load() != 3 {
		t.Fatalf("a request still refused after signing in again: %v, %d logins", err, logins.Load())
	}
	_, err = goAction(d, srv, map[string]any{"user": "bo"})
	if e, ok := err.(*Error); !ok || e.Code != agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED || !strings.Contains(e.Message, "sign-in failed") {
		t.Fatalf("bad login: %v", err)
	}
}

// Two connections to one server that differ only in what `top` sends of conn.who each get their own
// session, and one the server doesn't know is refused while the others' sessions last.
func TestSessionIsNotSharedBetweenConnections(t *testing.T) {
	for name, top := range map[string]string{
		"login header": `"auth":[{"type":"session","login":{"method":"GET","path":"'/login'",
			"headers":{"Authorization":"'user_token ' + conn.who"}},"token":"resp.body.token"}],`,
		"module header": `"headers":{"Authorization":"'user_token ' + conn.who"},
			"auth":[{"type":"session","login":{"method":"GET","path":"'/login'"},"token":"resp.body.token","header":"X-Session"}],`,
	} {
		t.Run(name, func(t *testing.T) {
			var logins atomic.Int64
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/login" {
					who := strings.TrimPrefix(r.Header.Get("Authorization"), "user_token ")
					if who != "ann" && who != "bo" {
						w.WriteHeader(http.StatusUnauthorized)
						return
					}
					logins.Add(1)
					writeJSON(w, map[string]any{"token": "session-of-" + who})
					return
				}
				session := r.Header.Get("X-Session")
				if session == "" {
					session = r.Header.Get("Authorization")
				}
				writeJSON(w, map[string]any{"who": strings.TrimPrefix(session, "Bearer session-of-")})
			}))
			defer srv.Close()
			d := lang2(t, srv, top, `{"name":"x","method":"GET","path":"'/x'"}`, "{'who': r.x.body.who}")
			run := func(who string) (map[string]any, error) {
				return d.Invoke(t.Context(), Call{Action: "go", Connection: map[string]any{"base": srv.URL, "who": who}})
			}
			for _, who := range []string{"ann", "bo", "ann", "bo"} {
				if out, err := run(who); err != nil || out["who"] != who {
					t.Fatalf("%s's connection worked as %v: %v", who, out["who"], err)
				}
			}
			if logins.Load() != 2 {
				t.Fatalf("logins: %d", logins.Load())
			}
			_, err := run("nobody")
			if e, ok := err.(*Error); !ok || e.Code != agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED {
				t.Fatalf("a wrong token: %v", err)
			}
		})
	}
}

func TestSignInIsNotSharedBetweenClientCertificates(t *testing.T) {
	for name, auth := range map[string]string{
		"session": `{"type":"session","login":{"path":"'/login'"},"token":"resp.body.access_token"}`,
		"oauth2":  `{"type":"oauth2_client_credentials","token_url":"conn.base + '/api/login'","client_id":"'c'"}`,
	} {
		t.Run(name, func(t *testing.T) {
			var logins atomic.Int64
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/login" {
					logins.Add(1)
				}
				writeJSON(w, map[string]any{"access_token": "t"})
			}))
			defer srv.Close()
			d := lang2(t, srv, `"client_cert":"conn.cert","client_key":"conn.key","auth":[`+auth+`],`,
				`{"name":"x","method":"GET","path":"'/x'"}`, "{}")
			for _, cert := range []string{"one", "two", "one", "two"} {
				conn := map[string]any{"base": srv.URL, "cert": cert, "key": "key of " + cert}
				if _, err := d.Invoke(t.Context(), Call{Action: "go", Connection: conn}); err != nil {
					t.Fatal(err)
				}
			}
			if logins.Load() != 2 {
				t.Fatalf("logins: %d", logins.Load())
			}
		})
	}
}

func TestOAuth2TokenIsRenewedOnceAfterA401(t *testing.T) {
	var tokens atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			n := tokens.Add(1)
			writeJSON(w, map[string]any{"access_token": "t" + scalarText(float64(n)), "expires_in": 3600})
			return
		}
		if r.Header.Get("Authorization") != "Bearer t2" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		writeJSON(w, map[string]any{"ok": true})
	}))
	defer srv.Close()
	d := lang2(t, srv, `"auth":[{"type":"oauth2_client_credentials","token_url":"conn.base + '/token'","client_id":"'c'","client_secret":"'s'"}],`,
		`{"name":"x","method":"GET","path":"'/x'"}`, "{'ok': r.x.body.ok}")
	if out := mustGo(t, d, srv, nil); out["ok"] != true || tokens.Load() != 2 {
		t.Fatalf("out %v after %d tokens", out, tokens.Load())
	}
}

func TestClientCertificate(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "client"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
	der, _ := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	cert, _ := x509.ParseCertificate(der)
	keyDER, _ := x509.MarshalPKCS8PrivateKey(key)
	certPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	keyPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}))

	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"cn": r.TLS.PeerCertificates[0].Subject.CommonName})
	}))
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	srv.TLS = &tls.Config{ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool}
	srv.Config.ErrorLog = log.New(io.Discard, "", 0) // the refused handshake below
	srv.StartTLS()
	defer srv.Close()
	caPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))

	conn := map[string]any{"base": srv.URL, "ca": caPEM, "cert": certPEM, "key": keyPEM}
	d := lang2(t, srv, `"ca_cert":"conn.ca","client_cert":"conn.cert","client_key":"conn.key",`, `{"name":"x","method":"GET","path":"'/x'"}`, "{'cn': r.x.body.cn}")
	d.client = guardedClient
	out, err := d.Invoke(t.Context(), Call{Action: "go", Connection: conn})
	if err != nil || out["cn"] != "client" {
		t.Fatalf("with the certificate: %v %v", out, err)
	}
	conn["cert"], conn["key"] = "", ""
	if _, err := d.Invoke(t.Context(), Call{Action: "go", Connection: conn}); err == nil {
		t.Fatal("the target took a request without a client certificate")
	}
}
