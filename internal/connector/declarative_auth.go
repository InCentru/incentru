// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// signFunc authenticates one request; body is the request's body.
type signFunc func(h *http.Request, body []byte) error

func noSign(*http.Request, []byte) error { return nil }

// signer is the current way to authenticate a request.
func (r *declRun) signer() signFunc {
	r.authMu.Lock()
	defer r.authMu.Unlock()
	return r.auth
}

// renew authenticates again after a 401, unless another request already did since gen.
func (r *declRun) renew(ctx context.Context, gen int64) error {
	r.authMu.Lock()
	defer r.authMu.Unlock()
	if r.authGen.Load() != gen {
		return nil
	}
	if err := r.reauth(ctx); err != nil {
		return err
	}
	r.authGen.Add(1)
	return nil
}

// authenticate applies the first auth rule whose when holds. It sets r.auth, and r.reauth for the
// rules that can sign in again after a 401.
func (r *declRun) authenticate(ctx context.Context) error {
	r.auth = noSign
	for _, a := range r.d.m.Auth {
		if a.When != "" {
			ok, err := r.eval(a.When, nil)
			if err != nil {
				return r.d.manifestError(err)
			}
			if ok != true {
				continue
			}
		}
		switch a.Type {
		case "error":
			msg, _ := r.evalString(a.Error)
			return invalidf("%s", msg)
		case "header":
			v, err := r.evalString(a.Value)
			if err != nil {
				return r.d.manifestError(err)
			}
			r.auth = func(h *http.Request, _ []byte) error { h.Header.Set(a.Header, v); return nil }
		case "query":
			v, err := r.evalString(a.Value)
			if err != nil {
				return r.d.manifestError(err)
			}
			param := url.QueryEscape(a.Param)
			r.auth = func(h *http.Request, _ []byte) error {
				if h.URL.RawQuery != "" {
					h.URL.RawQuery += "&"
				}
				h.URL.RawQuery += param + "=" + url.QueryEscape(v)
				return nil
			}
		case "basic":
			user, err1 := r.evalString(a.Username)
			pass, err2 := r.evalString(a.Password)
			if err := errors.Join(err1, err2); err != nil {
				return r.d.manifestError(err)
			}
			r.auth = func(h *http.Request, _ []byte) error { h.SetBasicAuth(user, pass); return nil }
		case "oauth2_client_credentials", "oauth2_password", "jwt_bearer", "oauth2_refresh_token":
			bearer := func(ctx context.Context, fresh bool) error {
				token, err := r.token(ctx, a, fresh)
				if err != nil {
					return err
				}
				// Claims are read by concurrent requests, so only the first sign-in sets them.
				if r.test && !fresh {
					r.claims = tokenClaims(token)
				}
				r.auth = func(h *http.Request, _ []byte) error { h.Header.Set("Authorization", "Bearer "+token); return nil }
				return nil
			}
			if err := bearer(ctx, false); err != nil {
				return err
			}
			r.reauth = func(ctx context.Context) error { return bearer(ctx, true) }
		case "hmac":
			sign, err := r.hmacSigner(a)
			if err != nil {
				return err
			}
			r.auth = sign
		case "aws_sigv4":
			sign, err := r.sigv4Signer(a)
			if err != nil {
				return err
			}
			r.auth = sign
		case "session":
			login := func(ctx context.Context, fresh bool) error {
				sign, err := r.session(ctx, a, fresh)
				if err != nil {
					return err
				}
				r.auth = sign
				return nil
			}
			if err := login(ctx, false); err != nil {
				return err
			}
			r.reauth = func(ctx context.Context) error { return login(ctx, true) }
		default:
			return r.d.manifestError(fmt.Errorf("unknown auth type %q", a.Type))
		}
		return nil
	}
	return nil
}

// signInWith signs in for one request, with the request's sign_in_with laid over v. The run it
// returns signs that request, and signs in again for it after a 401.
func (r *declRun) signInWith(ctx context.Context, req DeclReq, scope map[string]any) (*declRun, error) {
	vars := maps.Clone(r.vars)
	for k, expr := range req.SignInWith {
		v, err := r.eval(expr, scope)
		if err != nil {
			return nil, r.d.manifestError(err)
		}
		vars[k] = v
	}
	s := &declRun{d: r.d, conn: r.conn, input: r.input, vars: vars, resps: r.resps, call: r.call,
		client: r.client, base: r.base, cert: r.cert, key: r.key, claims: r.claims, requests: r.requests}
	return s, s.authenticate(ctx)
}

// refusedStatus says whether a sign-in answered with status was refused, rather than not dealt
// with, as when the target is busy.
func refusedStatus(status int) bool {
	return status == 400 || status == 401 || status == 403 || status == 422
}

// refusedSignIn is the result of a request whose own sign-in err says was refused: the sign-in's
// answer, with status 401 whatever the sign-in answered with, so that it never reads as a success.
// nil when err says anything else.
func refusedSignIn(err error) map[string]any {
	var e *Error
	if !errors.As(err, &e) || e.refused == nil {
		return nil
	}
	return map[string]any{"status": float64(http.StatusUnauthorized), "headers": e.refused["headers"],
		"body": e.refused["body"], "sign_in_refused": true}
}

// --- HMAC ---------------------------------------------------------------------------------------

// reqVar is what req reads in an hmac rule's expressions.
func reqVar(h *http.Request, body []byte) map[string]any {
	var nonce [16]byte
	_, _ = rand.Read(nonce[:])
	headers := map[string]any{}
	for k, v := range h.Header {
		headers[strings.ToLower(k)] = strings.Join(v, ", ")
	}
	return map[string]any{"method": h.Method, "path": h.URL.EscapedPath(), "query": h.URL.RawQuery,
		"body": string(body), "timestamp": strconv.FormatInt(time.Now().Unix(), 10),
		"nonce": hex.EncodeToString(nonce[:]), "headers": headers, "host": h.URL.Host}
}

func (r *declRun) hmacSigner(a DeclAuth) (signFunc, error) {
	var newHash func() hash.Hash
	switch a.Algorithm {
	case "", "sha256":
		newHash = sha256.New
	case "sha1":
		newHash = sha1.New
	case "sha512":
		newHash = sha512.New
	default:
		return nil, r.d.manifestError(fmt.Errorf("unknown hmac algorithm %q", a.Algorithm))
	}
	raw, err := r.evalString(a.Key)
	if err != nil {
		return nil, r.d.manifestError(err)
	}
	key := []byte(raw)
	switch a.KeyEncoding {
	case "base64":
		key, err = base64.StdEncoding.DecodeString(strings.TrimSpace(raw))
	case "hex":
		key, err = hex.DecodeString(strings.TrimSpace(raw))
	case "", "raw":
	default:
		return nil, r.d.manifestError(fmt.Errorf("unknown key_encoding %q", a.KeyEncoding))
	}
	if err != nil {
		return nil, invalidf("the connection's %s signing key is not %s", r.d.m.Name, a.KeyEncoding)
	}
	return func(h *http.Request, body []byte) error {
		req := reqVar(h, body)
		scope := map[string]any{"req": req}
		for _, k := range slices.Sorted(mapKeys(a.Headers)) {
			v, err := r.evalStringIn(a.Headers[k], scope)
			if err != nil {
				return r.d.manifestError(err)
			}
			h.Header.Set(k, v)
		}
		msg, err := r.evalStringIn(a.Message, scope)
		if err != nil {
			return r.d.manifestError(err)
		}
		mac := hmac.New(newHash, key)
		mac.Write([]byte(msg))
		sum := mac.Sum(nil)
		scope["sig"] = map[string]any{"hex": hex.EncodeToString(sum), "base64": base64.StdEncoding.EncodeToString(sum)}
		v, err := r.evalStringIn(a.Value, scope)
		if err != nil {
			return r.d.manifestError(err)
		}
		h.Header.Set(a.Header, v)
		return nil
	}, nil
}

func mapKeys(m map[string]string) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// --- AWS Signature Version 4 --------------------------------------------------------------------

type awsCreds struct {
	id, secret, session, region, service string
}

func (r *declRun) sigv4Signer(a DeclAuth) (signFunc, error) {
	var c awsCreds
	for _, f := range []struct {
		expr string
		out  *string
	}{{a.AccessKeyID, &c.id}, {a.SecretAccessKey, &c.secret}, {a.SessionToken, &c.session}, {a.Region, &c.region}, {a.Service, &c.service}} {
		if f.expr == "" {
			continue
		}
		v, err := r.evalString(f.expr)
		if err != nil {
			return nil, r.d.manifestError(err)
		}
		*f.out = v
	}
	if c.id == "" || c.secret == "" || c.region == "" || c.service == "" {
		return nil, invalidf("the connection does not give %s's access key, secret key, region and service", r.d.m.Name)
	}
	return func(h *http.Request, body []byte) error {
		sigv4(h, body, c, time.Now().UTC())
		return nil
	}, nil
}

// sigv4 signs h with AWS Signature Version 4, signing the Host header and every X-Amz- header.
func sigv4(h *http.Request, body []byte, c awsCreds, now time.Time) {
	stamp := now.Format("20060102T150405Z")
	day := stamp[:8]
	h.Header.Set("X-Amz-Date", stamp)
	if c.session != "" {
		h.Header.Set("X-Amz-Security-Token", c.session)
	}
	payload := sha256.Sum256(body)
	payloadHex := hex.EncodeToString(payload[:])
	if c.service == "s3" {
		h.Header.Set("X-Amz-Content-Sha256", payloadHex)
	}
	host := h.Host
	if host == "" {
		host = h.URL.Host
	}
	headers := map[string]string{"host": host}
	for k, v := range h.Header {
		if lk := strings.ToLower(k); strings.HasPrefix(lk, "x-amz-") {
			headers[lk] = strings.Join(v, ",")
		}
	}
	names := make([]string, 0, len(headers))
	for k := range headers {
		names = append(names, k)
	}
	sort.Strings(names)
	var canonHeaders strings.Builder
	for _, k := range names {
		canonHeaders.WriteString(k + ":" + strings.Join(strings.Fields(headers[k]), " ") + "\n")
	}
	signed := strings.Join(names, ";")

	path := h.URL.EscapedPath()
	if path == "" {
		path = "/"
	}
	if c.service != "s3" { // every service but S3 signs the path encoded once more
		segs := strings.Split(path, "/")
		for i, s := range segs {
			segs[i] = awsEscape(s)
		}
		path = strings.Join(segs, "/")
	}
	q, _ := url.ParseQuery(h.URL.RawQuery)
	var pairs []string
	for k, vs := range q {
		for _, v := range vs {
			pairs = append(pairs, awsEscape(k)+"="+awsEscape(v))
		}
	}
	sort.Strings(pairs)
	canonical := strings.Join([]string{h.Method, path, strings.Join(pairs, "&"), canonHeaders.String(), signed, payloadHex}, "\n")
	scope := day + "/" + c.region + "/" + c.service + "/aws4_request"
	sum := sha256.Sum256([]byte(canonical))
	toSign := "AWS4-HMAC-SHA256\n" + stamp + "\n" + scope + "\n" + hex.EncodeToString(sum[:])
	key := []byte("AWS4" + c.secret)
	for _, part := range []string{day, c.region, c.service, "aws4_request"} {
		key = hmacSHA256(key, part)
	}
	sig := hex.EncodeToString(hmacSHA256(key, toSign))
	h.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+c.id+"/"+scope+", SignedHeaders="+signed+", Signature="+sig)
}

func hmacSHA256(key []byte, msg string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(msg))
	return m.Sum(nil)
}

// awsEscape percent-encodes everything but RFC 3986's unreserved characters.
func awsEscape(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.IndexByte("-_.~", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// --- sessions -----------------------------------------------------------------------------------

type cachedSession struct {
	token   string
	cookies []*http.Cookie
	expires time.Time
}

var sessionCache sync.Map // signInKey of the base URL and the login request → cachedSession

// session signs in with the rule's login request, or reuses a session that has not expired, and
// returns how to authenticate with it. fresh drops a cached session first.
func (r *declRun) session(ctx context.Context, a DeclAuth, fresh bool) (signFunc, error) {
	if a.Login == nil {
		return nil, r.d.manifestError(errors.New("a session auth rule needs a login request"))
	}
	login := *a.Login
	if login.Method == "" {
		login.Method = http.MethodPost
	}
	b, err := r.build(login, nil)
	if err != nil {
		return nil, err
	}
	parts := []string{r.base.String(), b.method, b.url.String(), string(b.body)}
	for _, k := range slices.Sorted(maps.Keys(b.headers)) {
		parts = append(parts, k, b.headers.Get(k))
	}
	key := r.signInKey(parts...)
	if fresh {
		sessionCache.Delete(key)
	}
	s, ok := sessionCache.Load(key)
	if !ok || !time.Now().Before(s.(cachedSession).expires) {
		parsed, resp, err := r.do(ctx, b, login.Response, nil)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode >= 300 {
			e := httpError(resp.StatusCode, resp.Header, r.d.m.Name+" sign-in failed: HTTP "+strconv.Itoa(resp.StatusCode))
			if resp.StatusCode == 400 || resp.StatusCode == 401 || resp.StatusCode == 403 {
				e.Code = agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED
			}
			if refusedStatus(resp.StatusCode) {
				e.refused = parsed
			}
			e.NoSideEffects = true
			return nil, e
		}
		var cs cachedSession
		if a.Token != "" {
			if cs.token, err = r.evalStringIn(a.Token, map[string]any{"resp": parsed}); err != nil {
				return nil, r.d.manifestError(err)
			}
			if cs.token == "" {
				e := Errorf(agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED, "%s sign-in returned no session token", r.d.m.Name)
				e.refused = parsed
				return nil, e
			}
		}
		if a.Cookie {
			cs.cookies = resp.Cookies()
		}
		life := defaultSessionS
		if a.ExpiresS != "" {
			if v, err := r.eval(a.ExpiresS, map[string]any{"resp": parsed}); err == nil {
				if f, ok := toFloat(v); ok && f > 0 {
					life = f
				}
			}
		}
		life -= min(30, life/4) // renewed early, as tokens are
		cs.expires = time.Now().Add(time.Duration(life * float64(time.Second)))
		sessionCache.Store(key, cs)
		s = cs
	}
	cs := s.(cachedSession)
	header, value := a.Header, ""
	if cs.token != "" {
		if header == "" {
			header = "Authorization"
		}
		value = "Bearer " + cs.token
		if a.Value != "" {
			if value, err = r.evalStringIn(a.Value, map[string]any{"session": map[string]any{"token": cs.token}}); err != nil {
				return nil, r.d.manifestError(err)
			}
		}
	}
	return func(h *http.Request, _ []byte) error {
		for _, c := range cs.cookies {
			h.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value})
		}
		if header != "" && value != "" {
			h.Header.Set(header, value)
		}
		return nil
	}, nil
}
