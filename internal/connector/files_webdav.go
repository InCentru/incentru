// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"context"
	"crypto/tls"
	"encoding/xml"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// webdavStore is a folder on a WebDAV server, such as Nextcloud's or a storage box's.
type webdavStore struct {
	client   *http.Client
	base     *url.URL
	user     string
	password string
}

func (f Files) openWebDAV(_ context.Context, u *url.URL, conn map[string]any) (fileStore, error) {
	dial := f.Dial
	if dial == nil {
		dial = (&net.Dialer{Timeout: filesTimeout}).DialContext
	}
	base := *u
	base.User, base.RawQuery, base.Fragment = nil, "", ""
	if !strings.HasSuffix(base.Path, "/") {
		base.Path += "/"
		base.RawPath = ""
	}
	user := strings.TrimSpace(str(conn["username"]))
	if user == "" && u.User != nil {
		user = u.User.Username()
	}
	return &webdavStore{
		client: &http.Client{Timeout: 5 * time.Minute, Transport: &http.Transport{
			DialContext:         dial,
			TLSClientConfig:     &tls.Config{RootCAs: f.RootCAs, MinVersion: tls.VersionTLS12},
			TLSHandshakeTimeout: filesTimeout,
			Proxy:               nil,
		}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		base: &base, user: user, password: str(conn["password"]),
	}, nil
}

// at is the address of p, a path relative to the base; folders end in /.
func (w *webdavStore) at(p string, folder bool) string {
	u := *w.base
	u.Path = path.Join(w.base.Path, p)
	if folder && !strings.HasSuffix(u.Path, "/") {
		u.Path += "/"
	}
	u.RawPath = ""
	return u.String()
}

func (w *webdavStore) do(ctx context.Context, method, target string, body io.Reader, size int64, header map[string]string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, err
	}
	if size >= 0 && body != nil {
		req.ContentLength = size
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	if w.user != "" || w.password != "" {
		req.SetBasicAuth(w.user, w.password)
	}
	resp, err := w.client.Do(req)
	if err != nil {
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_UNREACHABLE,
			Message: fmt.Sprintf("can't reach the WebDAV server %s: %v", w.base.Host, unwrapURLError(err))}
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		resp.Body.Close()
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMISSION_DENIED, NoSideEffects: method == "PROPFIND" || method == http.MethodGet,
			Message: "the WebDAV server refused the user name or password"}
	case resp.StatusCode == http.StatusNotFound:
		resp.Body.Close()
		return nil, os.ErrNotExist
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		resp.Body.Close()
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMANENT, NoSideEffects: method == "PROPFIND",
			Message: "the address is not a WebDAV folder: the server sends visitors elsewhere. For Nextcloud, copy the WebDAV address from Files, Settings"}
	case resp.StatusCode >= 400:
		resp.Body.Close()
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMANENT,
			Message: fmt.Sprintf("the WebDAV server answered %s", resp.Status)}
	}
	return resp, nil
}

func unwrapURLError(err error) error {
	if ue, ok := err.(*url.Error); ok {
		return ue.Err
	}
	return err
}

const propfindBody = `<?xml version="1.0" encoding="utf-8"?><d:propfind xmlns:d="DAV:"><d:prop>` +
	`<d:resourcetype/><d:getcontentlength/><d:getlastmodified/></d:prop></d:propfind>`

type davMultistatus struct {
	Responses []struct {
		Href     string `xml:"href"`
		Propstat []struct {
			Status string `xml:"status"`
			Prop   struct {
				Type struct {
					Collection *struct{} `xml:"collection"`
				} `xml:"resourcetype"`
				Length   string `xml:"getcontentlength"`
				Modified string `xml:"getlastmodified"`
			} `xml:"prop"`
		} `xml:"propstat"`
	} `xml:"response"`
}

func (w *webdavStore) List(ctx context.Context, dir string) ([]fileEntry, error) {
	target := w.at(dir, true)
	resp, err := w.do(ctx, "PROPFIND", target, strings.NewReader(propfindBody), int64(len(propfindBody)),
		map[string]string{"Depth": "1", "Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusMultiStatus {
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMANENT, NoSideEffects: true,
			Message: "the address is not a WebDAV folder. For Nextcloud, copy the WebDAV address from Files, Settings"}
	}
	var ms davMultistatus
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(&ms); err != nil {
		return nil, &Error{Code: agentv2.ErrorCode_ERROR_CODE_PERMANENT, NoSideEffects: true,
			Message: "the WebDAV server's answer can't be read"}
	}
	self, _ := url.Parse(target)
	var out []fileEntry
	for _, r := range ms.Responses {
		h, err := url.Parse(r.Href)
		if err != nil {
			continue
		}
		hp := strings.TrimSuffix(h.Path, "/")
		if hp == strings.TrimSuffix(self.Path, "/") {
			continue // the folder itself
		}
		rel := strings.TrimPrefix(hp, strings.TrimSuffix(w.base.Path, "/")+"/")
		if rel == hp || rel == "" {
			continue
		}
		e := fileEntry{Path: rel}
		for _, ps := range r.Propstat {
			if !strings.Contains(ps.Status, " 200") {
				continue
			}
			e.Folder = ps.Prop.Type.Collection != nil
			e.Size, _ = strconv.ParseInt(strings.TrimSpace(ps.Prop.Length), 10, 64)
			if t, err := http.ParseTime(strings.TrimSpace(ps.Prop.Modified)); err == nil {
				e.Modified = t
			}
		}
		if e.Folder {
			e.Size = 0
		}
		out = append(out, e)
	}
	return out, nil
}

func (w *webdavStore) Get(ctx context.Context, p string) (io.ReadCloser, error) {
	resp, err := w.do(ctx, http.MethodGet, w.at(p, false), nil, -1, nil)
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

func (w *webdavStore) Put(ctx context.Context, p string, r io.Reader, size int64) error {
	if dir := path.Dir(p); dir != "." {
		if _, err := w.List(ctx, dir); err != nil {
			resp, err := w.do(ctx, "MKCOL", w.at(dir, true), nil, -1, nil)
			if err != nil {
				return err
			}
			resp.Body.Close()
		}
	}
	resp, err := w.do(ctx, http.MethodPut, w.at(p, false), r, size, nil)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

func (w *webdavStore) Close() error {
	w.client.CloseIdleConnections()
	return nil
}
