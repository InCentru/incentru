// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/html"
)

// visibleText is the text a visitor sees on a page: no scripts or styles, spaces collapsed.
func visibleText(body []byte) string {
	var b strings.Builder
	skip := 0
	z := html.NewTokenizer(bytes.NewReader(body))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return strings.Join(strings.Fields(b.String()), " ")
		case html.StartTagToken:
			if n, _ := z.TagName(); hiddenTag(string(n)) {
				skip++
			}
		case html.EndTagToken:
			if n, _ := z.TagName(); hiddenTag(string(n)) && skip > 0 {
				skip--
			}
		case html.TextToken:
			if skip == 0 {
				b.Write(z.Text())
				b.WriteByte(' ')
			}
		}
	}
}

func hiddenTag(name string) bool {
	return name == "script" || name == "style" || name == "noscript" || name == "template"
}

type pageChange struct {
	URL        string    `json:"url"`
	Changed    bool      `json:"changed"`
	FirstCheck bool      `json:"first_check"`
	Since      time.Time `json:"since,omitzero"`
	Checked    bool      `json:"checked"`
}

// pageChanges fetches each watched page, compares the fingerprint of its visible text with the
// one remembered, and remembers the new one.
func (w Website) pageChanges(ctx context.Context, conn, in map[string]any) (map[string]any, error) {
	list := addressList(in["pages"])
	if len(list) == 0 {
		list = addressList(conn["pages"])
	}
	if len(list) == 0 {
		return map[string]any{"pages": []any{}, "says": []any{"No pages are chosen to watch for changes"}}, nil
	}
	now := w.now()
	var rows []pageChange
	var says []string
	for _, p := range list {
		s, err := parseAddress(p)
		if err != nil {
			return nil, err
		}
		u := s.URL.String()
		row := pageChange{URL: u}
		resp, body, err := w.fetch(ctx, w.client(true), http.MethodGet, u)
		if err != nil || resp.StatusCode >= 400 {
			says = append(says, u+" could not be read")
			rows = append(rows, row)
			continue
		}
		row.Checked = true
		sum := sha256.Sum256([]byte(visibleText(body)))
		hash := hex.EncodeToString(sum[:])
		key := "page " + u
		mem := w.recall(key)
		switch {
		case mem.Page == nil:
			row.FirstCheck = true
			mem.Page = &pageMark{Hash: hash, Since: now}
			says = append(says, u+": incentru now remembers this page and will tell you when it changes")
		case mem.Page.Hash != hash:
			row.Changed, row.Since = true, mem.Page.Since
			says = append(says, fmt.Sprintf("%s changed since %s", u, dateWords(mem.Page.Since, now)))
			mem.Page = &pageMark{Hash: hash, Since: now}
		default:
			row.Since = mem.Page.Since
			says = append(says, fmt.Sprintf("%s has not changed since %s", u, dateWords(mem.Page.Since, now)))
		}
		if err := w.remember(key, mem); err != nil {
			return nil, fmt.Errorf("cannot remember the page: %w", err)
		}
		rows = append(rows, row)
	}
	return map[string]any{"pages": plain(rows), "says": plain(says)}, nil
}

// watchResult is the output every watch gives: whether it found anything, how many, the items
// and the words.
func watchResult(items []any, says []string, none string) map[string]any {
	if items == nil {
		items = []any{}
	}
	if len(says) == 0 {
		says = []string{none}
	}
	return map[string]any{"found": len(items) > 0, "count": len(items), "items": items, "says": plain(says)}
}

func (w Website) watchDown(ctx context.Context, ss []site) map[string]any {
	var items []any
	var says []string
	for _, s := range ss {
		st := w.status(ctx, s)
		w.noteCheck(s, st)
		if !st.Up {
			items = append(items, plain(st))
			says = append(says, st.Says[0])
		}
	}
	return watchResult(items, says, "Every website answers")
}

func (w Website) watchExpiring(ctx context.Context, in map[string]any, ss []site) map[string]any {
	days := num(in["days"], 30)
	var items []any
	var says []string
	seen := map[string]bool{}
	for _, s := range ss {
		c := w.certificate(ctx, s)
		if c.Found && (c.DaysLeft <= days || !c.Trusted || !c.NameMatches) {
			item := plainMap(c)
			item["what"] = "certificate"
			items = append(items, item)
			says = append(says, c.Says...)
		}
		d := w.domain(ctx, s.host())
		if seen[d.Domain] {
			continue
		}
		seen[d.Domain] = true
		if d.Known && !d.Expires.IsZero() && d.DaysLeft <= days {
			item := plainMap(d)
			item["what"] = "domain"
			items = append(items, item)
			says = append(says, d.Says...)
		}
	}
	return watchResult(items, says, fmt.Sprintf("No certificate or domain runs out in the next %d days", days))
}

func (w Website) watchDNSChanged(ctx context.Context, ss []site) (map[string]any, error) {
	var items []any
	var says []string
	for _, s := range ss {
		recs, unread := w.records(ctx, s)
		mem := w.recall(s.Name)
		if mem.DNSSeen {
			recs = keepUnread(mem.DNS, recs, unread)
		}
		if len(unread) > 0 {
			says = append(says, fmt.Sprintf("The %s records of %s could not be read", strings.Join(unread, ", "), s.host()))
		}
		if !mem.DNSSeen {
			says = append(says, fmt.Sprintf("incentru now remembers the %s of %s",
				plural(len(recs), "DNS record", "DNS records"), s.host()))
		} else {
			ch := diffRecords(mem.DNS, recs)
			for _, r := range ch.Added {
				items = append(items, map[string]any{"address": s.Name, "change": "added", "type": r.Type, "host": r.Name, "value": r.Value})
				says = append(says, fmt.Sprintf("New %s record for %s: %s", r.Type, r.Name, r.Value))
			}
			for _, r := range ch.Removed {
				items = append(items, map[string]any{"address": s.Name, "change": "removed", "type": r.Type, "host": r.Name, "value": r.Value})
				says = append(says, fmt.Sprintf("The %s record %s of %s is gone", r.Type, r.Value, r.Name))
			}
		}
		mem.DNSSeen, mem.DNS = true, recs
		if err := w.remember(s.Name, mem); err != nil {
			return nil, fmt.Errorf("cannot remember the DNS records: %w", err)
		}
	}
	if len(items) == 0 && len(says) == 0 {
		says = []string{"No DNS record changed since the last check"}
	}
	out := watchResult(items, says, "")
	return out, nil
}

func (w Website) watchNewBrokenLinks(ctx context.Context, conn, in map[string]any, ss []site) (map[string]any, error) {
	var items []any
	var says []string
	for i, r := range w.links(ctx, conn, in, ss) {
		s := ss[i]
		mem := w.recall(s.Name)
		if !mem.BrokenSeen {
			says = append(says, fmt.Sprintf("incentru now remembers the %s of %s",
				plural(len(r.Broken), "broken link", "broken links"), s.Name))
		}
		for _, b := range r.Broken {
			if mem.BrokenSeen && !slices.Contains(mem.Broken, b.URL) {
				items = append(items, plain(b))
				says = append(says, fmt.Sprintf("New broken link on %s: %s", b.FoundOn, b.URL))
			}
		}
		// A crawl that did not read the whole site keeps what was remembered, so the links it did
		// not reach this time are not reported again as new.
		if !r.complete {
			for _, b := range r.Broken {
				if !slices.Contains(mem.Broken, b.URL) {
					mem.Broken = append(mem.Broken, b.URL)
				}
			}
		} else {
			mem.Broken = nil
			for _, b := range r.Broken {
				mem.Broken = append(mem.Broken, b.URL)
			}
		}
		mem.BrokenSeen = true
		if err := w.remember(s.Name, mem); err != nil {
			return nil, fmt.Errorf("cannot remember the broken links: %w", err)
		}
	}
	return watchResult(items, says, "No new broken links"), nil
}
