// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/InCentru/incentru/contract"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// Limits on what one operation may do, whatever its manifest says.
const (
	// maxRunRequests is the most HTTP requests one operation sends, pages, items and retries
	// included.
	maxRunRequests  = 5000
	defaultMaxPages = 100
	defaultForEach  = 100
	defaultParallel = 4
	defaultRetries  = 3
	defaultBackoffS = 1.0
	defaultMaxWaitS = 60.0
	defaultSessionS = 600.0
)

// built is one HTTP request, ready to send.
type built struct {
	method      string
	path        string // as the manifest gave it, for messages
	url         *url.URL
	body        []byte
	contentType string
	headers     http.Header
}

// send runs one request of an operation and keeps its result in r.resps under its name: once, for
// each item of for_each, and through its pages.
func (r *declRun) send(ctx context.Context, req DeclReq, i int) error {
	name := req.Name
	if name == "" {
		name = "r" + strconv.Itoa(i)
	}
	if r.own != nil {
		ctx = context.WithValue(ctx, requestName{}, name)
	}
	if req.ForEach != "" {
		res, err := r.loop(ctx, req)
		if err != nil {
			return err
		}
		r.resps[name] = res
		return r.check(req.After, true)
	}
	if skip, err := r.skipped(req, nil); err != nil || skip {
		return err
	}
	res, _, err := r.fetch(ctx, req, nil)
	if err != nil || res == nil {
		return err
	}
	r.resps[name] = res
	return r.check(req.After, true)
}

// requestName is the key a request of an added action has its name under in its context.
type requestName struct{}

// noted tells what notes the run's answers of one, when something does.
func (r *declRun) noted(ctx context.Context, req DeclReq, parsed map[string]any) {
	if r.own == nil || r.own.forms == nil {
		return
	}
	name, _ := ctx.Value(requestName{}).(string)
	r.own.forms.saw(name, req.ForEach != "", parsed)
}

// skipped says the request's when does not hold.
func (r *declRun) skipped(req DeclReq, scope map[string]any) (bool, error) {
	if req.When == "" {
		return false, nil
	}
	ok, err := r.eval(req.When, scope)
	if err != nil {
		return false, r.d.manifestError(err)
	}
	return ok != true, nil
}

// fetch sends the request once with scope bound, through its pages when it paginates. It returns
// the result to keep, nil when an optional request could not be sent, and ok false when an
// optional request's response is a failure. The result of a request with sign_in_with says in
// sign_in_refused whether its own sign-in was refused; an optional one is kept when it was.
func (r *declRun) fetch(ctx context.Context, req DeclReq, scope map[string]any) (map[string]any, bool, error) {
	if req.SignInWith == nil {
		res, ok, err := r.fetchAs(ctx, req, scope, r.module())
		if r.own != nil && res != nil {
			res = r.own.hide(res) // a next page's address comes from a header
		}
		return res, ok, err
	}
	if r.own != nil {
		return nil, false, invalidf("an added action signs in as its connection does, and one of its requests asks for another sign-in")
	}
	by, err := r.signInWith(ctx, req, scope)
	if err != nil {
		if req.Optional {
			if res := refusedSignIn(err); res != nil {
				return res, true, nil
			}
			if !brokenSignIn(err) {
				return nil, false, nil
			}
		}
		return nil, false, err
	}
	res, ok, err := r.fetchAs(ctx, req, scope, by)
	if err != nil && req.Optional {
		if res := refusedSignIn(err); res != nil { // signing in again after a 401
			return res, true, nil
		}
	}
	if res != nil {
		res["sign_in_refused"] = false
	}
	return res, ok, err
}

// brokenSignIn says the sign-in failed before the target could answer it, because of the module or
// of a value in the connection, such as a key that cannot be read. That is no answer about one
// request, so it fails the operation even when the request is optional.
func brokenSignIn(err error) bool {
	var e *Error
	return !errors.As(err, &e) || e.Code == agentv2.ErrorCode_ERROR_CODE_AGENT ||
		e.Code == agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT
}

// fetchAs is fetch with the sign-in of by.
func (r *declRun) fetchAs(ctx context.Context, req DeclReq, scope map[string]any, by *declRun) (map[string]any, bool, error) {
	if req.Paginate != nil {
		return r.paginate(ctx, req, scope, by)
	}
	b, err := r.build(req, scope)
	if err != nil {
		return nil, false, err
	}
	parsed, resp, err := r.do(ctx, b, req.Response, by)
	if err != nil {
		if req.Optional && resp == nil {
			return nil, false, nil
		}
		return nil, false, err
	}
	r.noted(ctx, req, parsed)
	if err := r.judge(req, b, parsed, resp); err != nil {
		if req.Optional {
			return parsed, false, nil
		}
		return nil, false, err
	}
	return parsed, true, nil
}

// loop sends the request once for each item of for_each, a few at a time. The result lists, in
// the items' order, {item, status, headers, body} for each item sent and answered.
func (r *declRun) loop(ctx context.Context, req DeclReq) ([]any, error) {
	v, err := r.eval(req.ForEach, nil)
	if err != nil {
		return nil, r.d.manifestError(err)
	}
	var items []any
	switch x := v.(type) {
	case nil:
	case []any:
		items = x
	default:
		return nil, r.d.manifestError(fmt.Errorf("for_each of request %q is not a list", req.Name))
	}
	limit := req.MaxItems
	if limit == 0 {
		limit = defaultForEach
	}
	items = items[:min(len(items), limit, contract.MaxForEachItems)]
	parallel := req.Concurrency
	if parallel == 0 {
		parallel = defaultParallel
	}
	parallel = min(parallel, contract.MaxConcurrency)

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make([]map[string]any, len(items))
	var (
		wg       sync.WaitGroup
		once     sync.Once
		firstErr error
		slots    = make(chan struct{}, parallel)
		stopped  bool
	)
	for i, item := range items {
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
		}
		if ctx.Err() != nil {
			stopped = true
			break
		}
		wg.Add(1)
		go func() {
			defer func() { <-slots; wg.Done() }()
			scope := map[string]any{"item": item, "index": int64(i)}
			skip, err := r.skipped(req, scope)
			if err == nil && !skip {
				var res map[string]any
				var ok bool
				res, ok, err = r.fetch(ctx, req, scope)
				if err == nil && ok {
					res["item"] = item
					results[i] = res
				}
			}
			if err != nil {
				once.Do(func() { firstErr = err; cancel() })
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	if stopped {
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_TIMEOUT,
			Message: fmt.Sprintf("%s: request %s stopped: %v", r.d.m.Name, req.Name, ctx.Err())}
	}
	out := []any{}
	for _, res := range results {
		if res != nil {
			out = append(out, res)
		}
	}
	return out, nil
}

// paginate fetches the request's pages. The result is the last page's {status, headers, body},
// with items (every page's, cut to the limit), pages, more (more items are there to fetch) and next
// (where to continue from, or null).
func (r *declRun) paginate(ctx context.Context, req DeclReq, scope map[string]any, by *declRun) (map[string]any, bool, error) {
	p := req.Paginate
	intOf := func(expr string, def int) (int, error) {
		if expr == "" {
			return def, nil
		}
		v, err := r.eval(expr, scope)
		if err != nil {
			return 0, r.d.manifestError(err)
		}
		if v == nil {
			return def, nil
		}
		f, ok := toFloat(v)
		if !ok {
			return 0, r.d.manifestError(fmt.Errorf("paginate of request %q: %q is not a number", req.Name, expr))
		}
		return int(f), nil
	}
	size, err := intOf(p.Size, 0)
	if err != nil {
		return nil, false, err
	}
	limit, err := intOf(p.Limit, contract.DefaultPageLimit)
	if err != nil {
		return nil, false, err
	}
	if limit <= 0 || limit > contract.MaxItemsLimit {
		limit = min(max(limit, 1), contract.MaxItemsLimit)
	}
	maxPages := p.MaxPages
	if maxPages == 0 {
		maxPages = defaultMaxPages
	}
	start := 0
	if p.Type == "page" {
		start = 1
	}
	if p.Start != nil {
		start = *p.Start
	}
	number, offset := start, start
	var cursor any
	var nextURL *url.URL
	all := []any{}
	var last map[string]any
	pages := 0
	for {
		asked := size
		if size > 0 && (p.Type == "offset" || p.Type == "cursor") {
			asked = min(size, limit-len(all)) // the last page asks for what is left
		}
		var askedV any
		if asked > 0 {
			askedV = int64(asked)
		}
		pageScope := map[string]any{"page": map[string]any{"index": int64(pages), "number": int64(number),
			"offset": int64(offset), "cursor": cursor, "size": askedV}}
		for k, v := range scope {
			pageScope[k] = v
		}
		b, err := r.build(req, pageScope)
		if err != nil {
			return nil, false, err
		}
		if nextURL != nil {
			b.url = nextURL
		}
		parsed, resp, err := r.do(ctx, b, req.Response, by)
		if err != nil {
			if req.Optional && resp == nil {
				return nil, false, nil
			}
			return nil, false, err
		}
		if pages == 0 {
			r.noted(ctx, req, parsed)
		}
		if err := r.judge(req, b, parsed, resp); err != nil {
			if req.Optional {
				return parsed, false, nil
			}
			return nil, false, err
		}
		last = parsed
		pages++
		v, err := r.eval(p.Items, map[string]any{"resp": parsed})
		if err != nil {
			return nil, false, r.d.manifestError(err)
		}
		var items []any
		switch x := v.(type) {
		case nil:
		case []any:
			items = x
		default:
			return nil, false, r.d.manifestError(fmt.Errorf("paginate items of request %q is not a list", req.Name))
		}
		all = append(all, items...)

		// Where the next page starts; nil ends.
		var next any
		switch p.Type {
		case "page":
			if len(items) > 0 && (size == 0 || len(items) >= size) {
				next = int64(number + 1)
			}
		case "offset":
			if len(items) > 0 && (asked == 0 || len(items) >= asked) {
				next = int64(offset + len(items))
			}
		case "cursor", "next_url":
			c, err := r.eval(p.Next, map[string]any{"resp": parsed})
			if err != nil {
				return nil, false, r.d.manifestError(err)
			}
			if c != nil && c != "" && len(items) > 0 {
				next = c
			}
		case "link":
			if m := linkNextRe.FindStringSubmatch(resp.Header.Get("Link")); m != nil && len(items) > 0 {
				next = m[1]
			}
		}
		if p.StopIf != "" && next != nil {
			stop, err := r.eval(p.StopIf, map[string]any{"resp": parsed})
			if err != nil {
				return nil, false, r.d.manifestError(err)
			}
			if stop == true {
				next = nil
			}
		}
		if next != nil && (p.Type == "next_url" || p.Type == "link") {
			s, _ := next.(string)
			u, err := r.onAPI(b.url, s)
			if err != nil {
				return nil, false, err
			}
			next, nextURL = u.String(), u
		}
		more := next != nil
		if over := len(all) - limit; over > 0 {
			all, more = all[:limit], true
			if p.Type == "offset" { // continue from the first item cut
				next = int64(offset + len(items) - over)
			}
		}
		if next == nil || len(all) >= limit || pages >= min(maxPages, contract.MaxPagesLimit) {
			res := map[string]any{"status": last["status"], "headers": last["headers"], "body": last["body"],
				"items": all, "pages": float64(pages), "more": more, "next": nil}
			if more {
				res["next"] = next
			}
			return res, true, nil
		}
		switch p.Type {
		case "page":
			number++
		case "offset":
			offset += len(items)
		case "cursor":
			cursor = next
		}
	}
}

// onAPI resolves a next page's URL against the page's own and refuses one that leaves the API:
// another scheme, host or port, or a path outside the base URL's.
func (r *declRun) onAPI(from *url.URL, ref string) (*url.URL, error) {
	leave := Errorf(agentv2.ErrorCode_ERROR_CODE_PERMANENT, "the next page would leave the %s API", r.d.m.Name)
	p, err := url.Parse(ref)
	if err != nil {
		return nil, leave
	}
	if slices.ContainsFunc(strings.Split(p.EscapedPath(), "/"), func(s string) bool {
		u, err := url.PathUnescape(s)
		return err != nil || u == "." || u == ".."
	}) {
		return nil, leave
	}
	u := from.ResolveReference(p)
	if r.own != nil {
		u.RawQuery = r.own.withoutHidden(u.Query())
	}
	u.Fragment, u.RawFragment = "", ""
	base := strings.TrimSuffix(r.base.Path, "/")
	if u.Scheme != r.base.Scheme || u.Host != r.base.Host || u.User != nil ||
		(u.Path != base && !strings.HasPrefix(u.Path, base+"/")) {
		return nil, leave
	}
	return u, nil
}

// build evaluates a request's path, query, headers and body with scope bound.
func (r *declRun) build(req DeclReq, scope map[string]any) (*built, error) {
	path, err := r.evalStringIn(req.Path, scope)
	if err != nil {
		return nil, r.d.manifestError(err)
	}
	if r.own != nil {
		if err := r.own.allows(req, path); err != nil {
			return nil, err
		}
	}
	target, err := r.scoped(path)
	if err != nil {
		return nil, err
	}
	q := target.Query()
	if err := r.values(req.Query, scope, q); err != nil {
		return nil, err
	}
	target.RawQuery = encodeQuery(q)
	b := &built{method: strings.ToUpper(req.Method), path: path, url: target, headers: http.Header{}}
	switch {
	case req.JSON != "":
		v, err := r.eval(req.JSON, scope)
		if err != nil {
			return nil, r.d.manifestError(err)
		}
		if v, err = r.fillValue(v); err != nil {
			return nil, err
		}
		if b.body, err = json.Marshal(v); err != nil {
			return nil, r.d.manifestError(err)
		}
		b.contentType = "application/json"
	case req.Form != nil:
		form := url.Values{}
		if err := r.values(req.Form, scope, form); err != nil {
			return nil, err
		}
		b.body, b.contentType = []byte(encodeQuery(form)), "application/x-www-form-urlencoded"
	case req.Body != "":
		s, err := r.evalStringIn(req.Body, scope)
		if err != nil {
			return nil, r.d.manifestError(err)
		}
		if s, err = r.fillText(s); err != nil {
			return nil, err
		}
		b.body, b.contentType = []byte(s), req.ContentType
	case req.Multipart != nil:
		if b.body, b.contentType, err = r.multipartBody(req.Multipart, scope); err != nil {
			return nil, err
		}
	}
	for k, expr := range r.d.m.Headers {
		v, err := r.module().evalStringIn(expr, scope)
		if err != nil {
			return nil, r.d.manifestError(err)
		}
		if v != "" {
			b.headers.Set(k, v)
		}
	}
	for k, expr := range req.Headers {
		v, err := r.evalStringIn(expr, scope)
		if err != nil {
			return nil, r.d.manifestError(err)
		}
		if v, err = r.fillText(v); err != nil {
			return nil, err
		}
		if v != "" {
			b.headers.Set(k, v)
		}
	}
	return b, nil
}

// values evaluates query or form values into q: null and empty values are left out, a list
// repeats the key.
func (r *declRun) values(exprs map[string]string, scope map[string]any, q url.Values) error {
	for _, k := range slices.Sorted(func(yield func(string) bool) {
		for k := range exprs {
			if !yield(k) {
				return
			}
		}
	}) {
		v, err := r.eval(exprs[k], scope)
		if err != nil {
			return r.d.manifestError(err)
		}
		values := []any{v}
		if list, ok := v.([]any); ok {
			values = list
		}
		for _, x := range values {
			if x == nil || x == "" {
				continue
			}
			s, err := r.fillText(scalarText(x))
			if err != nil {
				return err
			}
			q.Add(k, s)
		}
	}
	return nil
}

func (r *declRun) multipartBody(parts []contract.Part, scope map[string]any) ([]byte, string, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, p := range parts {
		value, err := r.evalStringIn(p.Value, scope)
		if err != nil {
			return nil, "", r.d.manifestError(err)
		}
		if value, err = r.fillText(value); err != nil {
			return nil, "", err
		}
		data := []byte(value)
		if p.Encoding == "base64" {
			if data, err = base64.StdEncoding.DecodeString(value); err != nil {
				return nil, "", invalidf("the %s part is not base64", p.Name)
			}
		}
		filename := ""
		if p.Filename != "" {
			if filename, err = r.evalStringIn(p.Filename, scope); err != nil {
				return nil, "", r.d.manifestError(err)
			}
		}
		h := textproto.MIMEHeader{}
		disposition := `form-data; name="` + quoteEscaper.Replace(p.Name) + `"`
		if filename != "" {
			disposition += `; filename="` + quoteEscaper.Replace(filename) + `"`
		}
		h.Set("Content-Disposition", disposition)
		switch {
		case p.ContentType != "":
			h.Set("Content-Type", p.ContentType)
		case filename != "":
			h.Set("Content-Type", "application/octet-stream")
		}
		pw, err := w.CreatePart(h)
		if err != nil {
			return nil, "", r.d.manifestError(err)
		}
		_, _ = pw.Write(data)
	}
	if err := w.Close(); err != nil {
		return nil, "", r.d.manifestError(err)
	}
	return buf.Bytes(), w.FormDataContentType(), nil
}

var quoteEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\r", "", "\n", "")

// do sends b, with the sign-in of by unless by is nil, and reads the response. It tries again as the
// module's retry says, and once more after authenticating again when the target answers 401. A
// failure to send returns a nil response.
func (r *declRun) do(ctx context.Context, b *built, format string, by *declRun) (map[string]any, *http.Response, error) {
	retry := r.d.m.Retry
	reauthed := false
	for attempt := 0; ; attempt++ {
		if r.requests.Add(1) > maxRunRequests {
			return nil, nil, Errorf(agentv2.ErrorCode_ERROR_CODE_PERMANENT,
				"the operation would send more than %d requests to %s", maxRunRequests, r.d.m.Name)
		}
		var body io.Reader
		if b.body != nil {
			body = bytes.NewReader(b.body)
		}
		hr, err := http.NewRequestWithContext(ctx, b.method, b.url.String(), body)
		if err != nil {
			return nil, nil, r.d.manifestError(err)
		}
		hr.Header.Set("Accept", accept(format))
		hr.Header.Set("User-Agent", "incentru")
		if b.contentType != "" {
			hr.Header.Set("Content-Type", b.contentType)
		}
		for k, v := range b.headers {
			hr.Header[k] = v
		}
		var gen int64
		if by != nil {
			gen = by.authGen.Load()
			if err := by.signer()(hr, b.body); err != nil {
				return nil, nil, err
			}
		}
		resp, err := r.client.Do(hr)
		if err != nil {
			code := agentv2.ErrorCode_ERROR_CODE_UNREACHABLE
			if errors.Is(err, context.DeadlineExceeded) {
				code = agentv2.ErrorCode_ERROR_CODE_TIMEOUT
			}
			return nil, nil, &Error{Code: code, Message: fmt.Sprintf("%s %s %s failed: %v", r.d.m.Name, b.method, b.path, unwrap(err))}
		}
		parsed, err := readResponse(resp, format)
		if err != nil {
			return nil, resp, err
		}
		if r.own != nil {
			parsed = r.own.answer(parsed)
		}
		if by != nil && resp.StatusCode == http.StatusUnauthorized && !reauthed && by.reauth != nil {
			reauthed = true
			if err := by.renew(ctx, gen); err != nil {
				return nil, resp, err
			}
			attempt--
			continue
		}
		if retry == nil || !slices.Contains(retryStatus(retry), resp.StatusCode) {
			return parsed, resp, nil
		}
		tries := defaultRetries
		if retry.MaxRetries != nil {
			tries = *retry.MaxRetries
		}
		if attempt >= min(tries, contract.MaxRetriesLimit) {
			return parsed, resp, nil
		}
		wait := r.retryWait(retry, parsed, resp.Header, attempt)
		limit := defaultMaxWaitS
		if retry.MaxWaitS != nil {
			limit = min(*retry.MaxWaitS, contract.MaxRetryWaitS)
		}
		deadline, has := ctx.Deadline()
		if wait > time.Duration(limit*float64(time.Second)) || (has && time.Now().Add(wait).After(deadline)) {
			e := httpError(resp.StatusCode, resp.Header, fmt.Sprintf("%s %s %s failed: HTTP %d, and %s asks to wait %s",
				r.d.m.Name, b.method, b.path, resp.StatusCode, r.d.m.Name, wait.Round(time.Second)))
			e.Code, e.RetryAfter = agentv2.ErrorCode_ERROR_CODE_RATE_LIMITED, wait
			return nil, resp, e
		}
		if err := r.d.sleep(ctx, wait); err != nil {
			return nil, resp, &Error{Code: agentv2.ErrorCode_ERROR_CODE_TIMEOUT,
				Message: fmt.Sprintf("%s %s %s failed: %v", r.d.m.Name, b.method, b.path, err)}
		}
	}
}

func accept(format string) string {
	switch format {
	case "xml":
		return "application/xml, text/xml;q=0.9, */*;q=0.1"
	case "text":
		return "*/*"
	}
	return "application/json"
}

func retryStatus(rt *contract.Retry) []int {
	if len(rt.Status) > 0 {
		return rt.Status
	}
	return []int{http.StatusTooManyRequests, http.StatusServiceUnavailable}
}

// retryWait is how long to wait before trying again: what the module's wait_s reads from the
// response, else the Retry-After header, else a backoff doubled on each try, with jitter.
func (r *declRun) retryWait(rt *contract.Retry, parsed map[string]any, h http.Header, attempt int) time.Duration {
	if rt.WaitS != "" {
		if v, err := r.module().eval(rt.WaitS, map[string]any{"resp": parsed}); err == nil {
			if f, ok := toFloat(v); ok && f >= 0 {
				return time.Duration(f * float64(time.Second))
			}
		}
	}
	if d, ok := retryAfter(h); ok {
		return d
	}
	backoff := defaultBackoffS
	if rt.BackoffS != nil {
		backoff = *rt.BackoffS
	}
	d := backoff * float64(int(1)<<attempt)
	d += d * 0.25 * rand.Float64()
	return time.Duration(d * float64(time.Second))
}

// retryAfter reads a Retry-After header in seconds or as an HTTP date.
func retryAfter(h http.Header) (time.Duration, bool) {
	v := strings.TrimSpace(h.Get("Retry-After"))
	if v == "" {
		return 0, false
	}
	if s, err := strconv.Atoi(v); err == nil && s >= 0 {
		return time.Duration(s) * time.Second, true
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(time.Until(t), 0), true
	}
	return 0, false
}

// judge says whether a response fails the request: a status that is not a success and not one the
// request allows.
func (r *declRun) judge(req DeclReq, b *built, parsed map[string]any, resp *http.Response) error {
	status := resp.StatusCode
	if status < 300 || slices.Contains(req.OK, status) {
		return nil
	}
	if req.OKIf != "" {
		if ok, err := r.eval(req.OKIf, map[string]any{"resp": parsed}); err == nil && ok == true {
			return nil
		}
	}
	detail := ""
	if r.d.m.ErrorMessage != "" {
		if v, err := r.module().eval(r.d.m.ErrorMessage, map[string]any{"body": parsed["body"]}); err == nil {
			if s, ok := v.(string); ok {
				detail = s
			}
		}
	}
	msg := fmt.Sprintf("%s %s %s failed", r.d.m.Name, b.method, b.path)
	if detail == "" {
		return httpError(status, resp.Header, msg+": HTTP "+strconv.Itoa(status))
	}
	e := httpError(status, resp.Header, msg)
	e.Detail = KeepDetail(detail)
	return e
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
