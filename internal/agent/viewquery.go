// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/InCentru/incentru/internal/connector"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
	"github.com/InCentru/incentru/internal/secrets"
)

// The limits of a View query (contracts/member-trust.md "Querying one blob for a device").
const (
	// maxViewQueryBytes is the ciphertext of the one blob a query opens: a View must fit one
	// 4 MiB stream message.
	maxViewQueryBytes = 4<<20 - 64<<10
	// maxViewPageBytes bounds the compact JSON of the rows of a page.
	maxViewPageBytes   = 1 << 20
	maxViewQueryLimit  = 100
	maxViewColumns     = 64
	maxViewColumnChars = 128
	maxViewPathChars   = 512
	maxViewFilterChars = 256
)

var (
	viewQueryNonce = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)
	viewPathIndex  = regexp.MustCompile(`\[(\d+)\]`)
)

// viewQuery is what queryBlob needs of a ViewQuery, with the filter already opened.
type viewQuery struct {
	Path     string
	Columns  []string
	SortKey  string
	SortDesc bool
	Offset   int
	Limit    int
	Filter   *string
}

// viewQueryEcho is the query as the answer echoes it, for the browser to check.
type viewQueryEcho struct {
	Nonce   string   `json:"nonce"`
	Path    string   `json:"path"`
	Columns []string `json:"columns"`
	Sort    any      `json:"sort"`
	Offset  int      `json:"offset"`
	Limit   int      `json:"limit"`
	Filter  *string  `json:"filter"`
}

// queryPage is the answer to a query, before it is sealed.
type queryPage struct {
	Columns   []string
	Rows      []any
	Matched   int
	Total     int
	Truncated bool
}

// runViewQuery answers a View with a query: it opens the one blob, filters, sorts and pages the
// rows inside it, and seals only the page for the device. Neither its errors nor its log carry
// the filter, a path value or a cell.
func (a *Agent) runViewQuery(taskID string, v *agentv2.View) (map[string]any, error) {
	q := v.GetQuery()
	sealed := v.GetSealed()
	if len(sealed) != 1 {
		return nil, invalid("a View with a query opens exactly one blob, not %d", len(sealed))
	}
	var blobID string
	var blob *agentv2.SealedData
	for id, d := range sealed {
		blobID, blob = id, d
	}
	query := viewQuery{Path: q.GetPath(), Columns: q.GetColumns(), SortKey: q.GetSortKey(),
		SortDesc: q.GetSortDesc(), Offset: int(q.GetOffset()), Limit: int(q.GetLimit())}
	switch {
	case !viewBlobID.MatchString(blobID):
		return nil, invalid("a View's blob ids are 1 to 64 characters of letters, digits, '_' and '-'")
	case blob == nil:
		return nil, invalid("the blob %s is empty", blobID)
	case len(blob.GetCiphertext()) > maxViewQueryBytes:
		return nil, invalid("a query opens at most %d bytes of ciphertext, not %d", maxViewQueryBytes, len(blob.GetCiphertext()))
	case !viewQueryNonce.MatchString(q.GetNonce()):
		return nil, invalid("a query's nonce is 22 characters of base64url")
	}
	if err := checkViewQuery(query); err != nil {
		return nil, err
	}

	device, approvedBy, err := a.viewDevice(v.GetUser(), v.GetDevice(), v.GetApproval())
	if err != nil {
		return nil, permanent("%s", err)
	}
	k := a.runDataKey()
	if k == nil {
		return nil, permanent("this node no longer holds the org key")
	}
	if f := q.GetSealedFilter(); len(f) > 0 {
		a.mu.Lock()
		state := a.state
		a.mu.Unlock()
		private, err := state.EncryptionPrivateKey()
		if err != nil {
			return nil, connector.Errorf(agentv2.ErrorCode_ERROR_CODE_AGENT, "the node's encryption key is unusable")
		}
		text, err := secrets.Unseal(private, string(f), secrets.ViewFilterSealInfo)
		if err != nil {
			return nil, permanent("the filter was not sealed to this node's key")
		}
		if n := utf8.RuneCountInString(text); !utf8.ValidString(text) || n < 1 || n > maxViewFilterChars {
			return nil, invalid("a query's filter is 1 to %d characters of UTF-8", maxViewFilterChars)
		}
		query.Filter = &text
	}
	plain, err := rundata.Open(k, blob)
	if err != nil {
		return nil, permanent("the blob %s does not open under the org key", blobID)
	}
	page, err := queryBlob(plain, query, maxViewPageBytes)
	if err != nil {
		return nil, err
	}

	var sort any
	if query.SortKey != "" {
		sort = struct {
			Key  string `json:"key"`
			Desc bool   `json:"desc"`
		}{query.SortKey, query.SortDesc}
	}
	answer, err := compactJSON(struct {
		Query     viewQueryEcho `json:"query"`
		Columns   []string      `json:"columns"`
		Rows      []any         `json:"rows"`
		Matched   int           `json:"matched"`
		Total     int           `json:"total"`
		Truncated bool          `json:"truncated"`
	}{
		Query:   viewQueryEcho{q.GetNonce(), query.Path, append([]string{}, query.Columns...), sort, query.Offset, query.Limit, query.Filter},
		Columns: page.Columns, Rows: page.Rows, Matched: page.Matched, Total: page.Total, Truncated: page.Truncated,
	})
	if err != nil {
		return nil, connector.Errorf(agentv2.ErrorCode_ERROR_CODE_AGENT, "the page cannot be encoded")
	}
	s, err := secrets.Seal(device.EncryptionKey, string(answer), secrets.ViewQueryInfo(device.ID, q.GetNonce()))
	if err != nil {
		e := connector.Errorf(agentv2.ErrorCode_ERROR_CODE_AGENT, "the device's encryption key cannot be used")
		e.NoSideEffects = true
		return nil, e
	}
	a.log.Info("queried run data for a device", "task_id", taskID, "user", device.User, "device", device.ID,
		"approved_by", approvedBy, "total", page.Total, "matched", page.Matched, "rows", len(page.Rows),
		"truncated", page.Truncated, "filtered", query.Filter != nil)
	return map[string]any{"device": device.ID, "query": q.GetNonce(), "sealed": s}, nil
}

// checkViewQuery refuses a query outside the limits, or one that sorts on or walks through a
// secret-named key.
func checkViewQuery(q viewQuery) error {
	switch {
	case q.Limit < 1 || q.Limit > maxViewQueryLimit:
		return invalid("a query's limit is 1 to %d, not %d", maxViewQueryLimit, q.Limit)
	case utf8.RuneCountInString(q.Path) > maxViewPathChars:
		return invalid("a query's path is at most %d characters", maxViewPathChars)
	case len(q.Columns) > maxViewColumns:
		return invalid("a query shows at most %d columns, not %d", maxViewColumns, len(q.Columns))
	case utf8.RuneCountInString(q.SortKey) > maxViewColumnChars:
		return invalid("a query's sort key is at most %d characters", maxViewColumnChars)
	case q.SortKey != "" && secrets.IsSecretKey(q.SortKey):
		return invalid("a query does not sort on a secret-named key")
	}
	for _, c := range q.Columns {
		if n := utf8.RuneCountInString(c); n < 1 || n > maxViewColumnChars {
			return invalid("a query's column keys are 1 to %d characters", maxViewColumnChars)
		}
	}
	for _, seg := range viewPathSegments(q.Path) {
		if secrets.IsSecretKey(seg) {
			return invalid("a query's path does not go through a secret-named key")
		}
	}
	return nil
}

// queryBlob filters, sorts and pages the rows inside an opened blob: mask, path, project,
// filter, sort, page, in that order. It needs no cryptography, so the conformance vectors
// (contracts/conformance/view-query.json) test it directly.
func queryBlob(plain []byte, q viewQuery, maxBytes int) (queryPage, error) {
	if err := checkViewQuery(q); err != nil {
		return queryPage{}, err
	}
	root, err := decodeOrdered(plain)
	if err != nil {
		return queryPage{}, permanent("the blob is not JSON")
	}
	root = maskSecrets(root)

	var rows []any
	if list, ok := walkViewPath(root, viewPathSegments(q.Path)).([]any); ok {
		rows = list
	}
	columns := q.Columns
	if len(columns) == 0 {
		columns = []string{"value"}
		if len(rows) > 0 {
			if o, ok := rows[0].(*ordObj); ok {
				columns = slices.Clone(o.keys)
			}
		}
	}
	page := queryPage{Columns: columns, Total: len(rows), Rows: []any{}}

	type row struct {
		projected *ordObj
		sortValue any
	}
	var matching []row
	needle := ""
	if q.Filter != nil {
		needle = strings.ToLower(*q.Filter)
	}
	for _, r := range rows {
		p := projectRow(r, columns)
		if q.Filter != nil && !rowMatches(p, needle) {
			continue
		}
		var sv any
		if q.SortKey != "" {
			sv = projectRow(r, []string{q.SortKey}).vals[q.SortKey]
		}
		matching = append(matching, row{p, sv})
	}
	page.Matched = len(matching)

	if q.SortKey != "" {
		numeric := true
		for _, r := range matching {
			switch r.sortValue.(type) {
			case json.Number, nil:
			default:
				numeric = false
			}
		}
		compare := func(a, b row) int {
			if numeric {
				switch {
				case a.sortValue == nil && b.sortValue == nil:
					return 0
				case a.sortValue == nil:
					return -1
				case b.sortValue == nil:
					return 1
				}
				x, _ := a.sortValue.(json.Number).Float64()
				y, _ := b.sortValue.(json.Number).Float64()
				return cmp.Compare(x, y)
			}
			x, _ := cellText(a.sortValue)
			y, _ := cellText(b.sortValue)
			return strings.Compare(strings.ToLower(x), strings.ToLower(y))
		}
		if q.SortDesc {
			slices.SortStableFunc(matching, func(a, b row) int { return compare(b, a) })
		} else {
			slices.SortStableFunc(matching, compare)
		}
	}

	if q.Offset < len(matching) {
		matching = matching[q.Offset:]
		if len(matching) > q.Limit {
			matching = matching[:q.Limit]
		}
		size := 2 // the brackets of the array
		for i, r := range matching {
			b, err := compactJSON(r.projected)
			if err != nil {
				return queryPage{}, permanent("the blob cannot be encoded")
			}
			if i > 0 {
				size++ // the comma
			}
			size += len(b)
			if size > maxBytes {
				page.Truncated = true
				break
			}
			page.Rows = append(page.Rows, r.projected)
		}
	}
	return page, nil
}

// viewPathSegments splits a display path: `[n]` is the same as `.n`, empty segments are dropped.
func viewPathSegments(path string) []string {
	return slices.DeleteFunc(strings.Split(viewPathIndex.ReplaceAllString(path, ".$1"), "."),
		func(s string) bool { return s == "" })
}

// walkViewPath follows segments: an object takes the key, a list the index (negative counts
// from the end), anything else gives nothing.
func walkViewPath(v any, segs []string) any {
	for _, seg := range segs {
		switch x := v.(type) {
		case *ordObj:
			v = x.vals[seg]
		case []any:
			i, err := strconv.Atoi(seg)
			if err != nil {
				return nil
			}
			if i < 0 {
				i += len(x)
			}
			if i < 0 || i >= len(x) {
				return nil
			}
			v = x[i]
		default:
			return nil
		}
	}
	return v
}

// projectRow gives an object row each column's value or null, and any other row as `value`.
func projectRow(r any, columns []string) *ordObj {
	o, ok := r.(*ordObj)
	if !ok {
		return &ordObj{keys: []string{"value"}, vals: map[string]any{"value": r}}
	}
	p := &ordObj{keys: make([]string, 0, len(columns)), vals: make(map[string]any, len(columns))}
	for _, c := range columns {
		if _, dup := p.vals[c]; !dup {
			p.keys = append(p.keys, c)
		}
		p.vals[c] = o.vals[c]
	}
	return p
}

// rowMatches reports whether needle is a substring of the lower-cased text of a cell of a
// column that isn't secret-named.
func rowMatches(p *ordObj, needle string) bool {
	for _, k := range p.keys {
		if secrets.IsSecretKey(k) {
			continue
		}
		if t, ok := cellText(p.vals[k]); ok && strings.Contains(strings.ToLower(t), needle) {
			return true
		}
	}
	return false
}

// cellText is a cell's text: a string itself, a number its shortest round-trip decimal, a
// boolean its name. Null, objects and lists have none (ok false, text empty).
func cellText(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case json.Number:
		f, err := x.Float64()
		if err != nil {
			return x.String(), true
		}
		return strconv.FormatFloat(f, 'f', -1, 64), true
	case bool:
		return strconv.FormatBool(x), true
	}
	return "", false
}

// maskSecrets replaces the value of every secret-named key, at every depth.
func maskSecrets(v any) any {
	switch x := v.(type) {
	case *ordObj:
		for _, k := range x.keys {
			if secrets.IsSecretKey(k) {
				x.vals[k] = secrets.SecretMask
			} else {
				x.vals[k] = maskSecrets(x.vals[k])
			}
		}
	case []any:
		for i := range x {
			x[i] = maskSecrets(x[i])
		}
	}
	return v
}

// ordObj is a JSON object that keeps the order of its keys, which Go maps lose: default columns
// are the first row's keys in the blob's order, and rows are written in column order.
type ordObj struct {
	keys []string
	vals map[string]any
}

// MarshalJSON writes the members in key order, without escaping `<`, `>` or `&`.
func (o *ordObj) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range o.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		kb, err := compactJSON(k)
		if err != nil {
			return nil, err
		}
		vb, err := compactJSON(o.vals[k])
		if err != nil {
			return nil, err
		}
		b.Write(kb)
		b.WriteByte(':')
		b.Write(vb)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// compactJSON encodes v compactly without escaping `<`, `>` or `&`.
func compactJSON(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

// decodeOrdered decodes one JSON value, objects as *ordObj and numbers as json.Number. A
// duplicate key keeps its first position and its last value.
func decodeOrdered(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := decodeValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("trailing data after the JSON value")
	}
	return v, nil
}

func decodeValue(dec *json.Decoder) (any, error) {
	t, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch d := t.(type) {
	case json.Delim:
		switch d {
		case '{':
			o := &ordObj{vals: map[string]any{}}
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				k, _ := kt.(string)
				v, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				if _, dup := o.vals[k]; !dup {
					o.keys = append(o.keys, k)
				}
				o.vals[k] = v
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return o, nil
		case '[':
			list := []any{}
			for dec.More() {
				v, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				list = append(list, v)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return list, nil
		}
		return nil, errors.New("unexpected delimiter")
	}
	return t, nil
}
