// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/secrets"
)

// The view-query vectors are vendored from the control plane's
// contracts/conformance/view-query.json; change the rules there and copy the file again.
func TestViewQueryVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/view-query.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Cases []struct {
			Name  string
			Blob  json.RawMessage
			Query struct {
				Path    string
				Columns []string
				Sort    *struct {
					Key  string
					Desc bool
				}
				Offset, Limit int
				Filter        *string
			}
			MaxBytes int `json:"max_bytes"`
			Expected struct {
				Columns   []string
				Rows      json.RawMessage
				Matched   int
				Total     int
				Truncated bool
			}
		}
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Cases) != 22 {
		t.Fatalf("%d cases, want 22", len(file.Cases))
	}
	for _, c := range file.Cases {
		t.Run(c.Name, func(t *testing.T) {
			q := viewQuery{Path: c.Query.Path, Columns: c.Query.Columns, Offset: c.Query.Offset,
				Limit: c.Query.Limit, Filter: c.Query.Filter}
			if c.Query.Sort != nil {
				q.SortKey, q.SortDesc = c.Query.Sort.Key, c.Query.Sort.Desc
			}
			maxBytes := maxViewPageBytes
			if c.MaxBytes > 0 {
				maxBytes = c.MaxBytes
			}
			got, err := queryBlob(c.Blob, q, maxBytes)
			if err != nil {
				t.Fatal(err)
			}
			e := c.Expected
			if strings.Join(got.Columns, "\x00") != strings.Join(e.Columns, "\x00") ||
				got.Matched != e.Matched || got.Total != e.Total || got.Truncated != e.Truncated {
				t.Fatalf("got columns %q matched %d total %d truncated %v, want %q %d %d %v",
					got.Columns, got.Matched, got.Total, got.Truncated, e.Columns, e.Matched, e.Total, e.Truncated)
			}
			want, err := decodeOrdered(e.Rows)
			if err != nil {
				t.Fatal(err)
			}
			gotRows, _ := compactJSON(got.Rows)
			wantRows, _ := compactJSON(want)
			if string(gotRows) != string(wantRows) {
				t.Fatalf("rows\n got %s\nwant %s", gotRows, wantRows)
			}
		})
	}
}

func TestViewQuerySealsThePageForTheDevice(t *testing.T) {
	v := loadViewVectors(t)
	c := v.Valid[0] // A approves member C
	a := viewNode(t, c, true, Config{})
	k := a.runDataKey()
	device, priv := v.holder(t, "C")
	spki, err := a.state.EncryptionPublicKey()
	if err != nil {
		t.Fatal(err)
	}
	filter, err := secrets.Seal(spki, "ADA", secrets.ViewFilterSealInfo)
	if err != nil {
		t.Fatal(err)
	}
	const nonce = "AAAAAAAAAAAAAAAAAAAAAA"
	blob := `{"rows":[{"name":"Ada","password":"ada-secret","age":36},{"name":"bob","password":"x","age":41},{"name":"Adam","password":"y","age":9}]}`
	a.onAssign(viewTask("t_q", &agentv2.View{User: "3", Device: device, Approval: c.Approval.proto(),
		Sealed: map[string]*agentv2.SealedData{"out": sealed(t, k, blob)},
		Query: &agentv2.ViewQuery{Nonce: nonce, Path: "rows", SortKey: "age", Limit: 10,
			SealedFilter: []byte(filter)}}))
	ok := result(t, a, "t_q").GetSucceeded()
	var out struct{ Device, Query, Sealed string }
	if err := json.Unmarshal(ok.GetOutputJson(), &out); err != nil || out.Device != device || out.Query != nonce {
		t.Fatalf("output %s: %v", ok.GetOutputJson(), err)
	}
	page, err := secrets.Unseal(priv, out.Sealed, secrets.ViewQueryInfo(device, nonce))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"query":{"nonce":"AAAAAAAAAAAAAAAAAAAAAA","path":"rows","columns":[],"sort":{"key":"age","desc":false},"offset":0,"limit":10,"filter":"ADA"},` +
		`"columns":["name","password","age"],"rows":[{"name":"Adam","password":"🔒 •••","age":9},{"name":"Ada","password":"🔒 •••","age":36}],"matched":2,"total":3,"truncated":false}`
	if page != want {
		t.Fatalf("page\n got %s\nwant %s", page, want)
	}
}

func TestViewQueryRefusals(t *testing.T) {
	v := loadViewVectors(t)
	c := v.Valid[0]
	a := viewNode(t, c, true, Config{})
	k := a.runDataKey()
	device, _ := v.holder(t, "C")
	spki, _ := a.state.EncryptionPublicKey()
	wrongInfo, _ := secrets.Seal(spki, "ada", secrets.SealInfo)
	one := func() map[string]*agentv2.SealedData {
		return map[string]*agentv2.SealedData{"out": sealed(t, k, `[{"name":"Ada"}]`)}
	}
	good := func() *agentv2.ViewQuery { return &agentv2.ViewQuery{Nonce: "AAAAAAAAAAAAAAAAAAAAAA", Limit: 10} }
	for name, tc := range map[string]struct {
		sealed map[string]*agentv2.SealedData
		query  func(q *agentv2.ViewQuery)
		code   agentv2.ErrorCode
	}{
		"two blobs":         {blobs(t, k, 2), func(*agentv2.ViewQuery) {}, agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT},
		"bad nonce":         {one(), func(q *agentv2.ViewQuery) { q.Nonce = "short" }, agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT},
		"limit 0":           {one(), func(q *agentv2.ViewQuery) { q.Limit = 0 }, agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT},
		"limit 101":         {one(), func(q *agentv2.ViewQuery) { q.Limit = 101 }, agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT},
		"secret sort key":   {one(), func(q *agentv2.ViewQuery) { q.SortKey = "password" }, agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT},
		"secret path":       {one(), func(q *agentv2.ViewQuery) { q.Path = "a.token[0]" }, agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT},
		"filter wrong info": {one(), func(q *agentv2.ViewQuery) { q.SealedFilter = []byte(wrongInfo) }, agentv2.ErrorCode_ERROR_CODE_PERMANENT},
	} {
		t.Run(name, func(t *testing.T) {
			q := good()
			tc.query(q)
			a.onAssign(viewTask("t_"+name, &agentv2.View{User: "3", Device: device, Approval: c.Approval.proto(),
				Sealed: tc.sealed, Query: q}))
			f := result(t, a, "t_"+name).GetFailed()
			if f.GetError().GetCode() != tc.code || !f.GetNoSideEffects() || strings.Contains(f.GetError().GetMessage(), "ada") {
				t.Fatalf("got %v, want %v", f, tc.code)
			}
		})
	}
}
