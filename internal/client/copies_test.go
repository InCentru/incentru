// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func (fakeOps) PreviewCopy(_ context.Context, src CopySource) (CopyPreview, error) {
	if src.Person == "" {
		return CopyPreview{}, Problemf(http.StatusBadRequest, "Say what to make a copy of.")
	}
	return CopyPreview{Title: "Person [name 1]", Replaced: []CopyCount{{Kind: "name", Count: 2, Words: "2 names"}}}, nil
}

func (fakeOps) SaveCopy(_ context.Context, save CopySave) (CopyFile, error) {
	return CopyFile{Copy: "abcdefgh", Name: "person-without-names-2026-01-31." + save.Format, Type: "text/csv", Data: "TmFtZQ=="}, nil
}

func (fakeOps) Copies(context.Context) ([]CopySummary, error) {
	return []CopySummary{{ID: "abcdefgh", Title: "Ana Popescu", Kind: "page"}}, nil
}

func (fakeOps) ForgetCopy(context.Context, string) error { return nil }

func (fakeOps) SafeText(_ context.Context, text string) (SafeText, error) {
	return SafeText{Copy: "abcdefgh", Text: strings.ReplaceAll(text, "Ana", "[name 1]")}, nil
}

func (fakeOps) NamesBack(_ context.Context, ask NamesBackAsk) (NamesBack, error) {
	return NamesBack{Copy: "abcdefgh", Text: strings.ReplaceAll(ask.Text, "[name 1]", "Ana"), Filled: 1}, nil
}

func (fakeOps) OpenCopy(_ context.Context, ask CopyOpenAsk) (CopyOpened, error) {
	return CopyOpened{Copy: "abcdefgh", Sections: []CopyTable{{Columns: []string{"Name"}, Rows: [][]string{{"Ana"}}}}}, nil
}

func TestCopyRoutes(t *testing.T) {
	h := newHarness(t)
	header := map[string]string{"Authorization": "Bearer " + h.session(), "Content-Type": "application/json"}
	var p CopyPreview
	w := h.do("POST", "/api/copies/preview", `{"source":{"person":"p1"}}`, header)
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &p) != nil || p.Replaced[0].Words != "2 names" {
		t.Fatalf("preview: %d %s", w.Code, w.Body)
	}
	var f CopyFile
	w = h.do("POST", "/api/copies", `{"source":{"person":"p1"},"format":"csv"}`, header)
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &f) != nil || f.Name != "person-without-names-2026-01-31.csv" {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	var list []CopySummary
	w = h.do("GET", "/api/copies", "", header)
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &list) != nil || len(list) != 1 {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	if w := h.do("DELETE", "/api/copies/abcdefgh", "", header); w.Code != http.StatusOK {
		t.Fatalf("forget: %d %s", w.Code, w.Body)
	}
	var st SafeText
	w = h.do("POST", "/api/copies/text", `{"text":"Ana wrote"}`, header)
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &st) != nil || st.Text != "[name 1] wrote" {
		t.Fatalf("text: %d %s", w.Code, w.Body)
	}
	var nb NamesBack
	w = h.do("POST", "/api/copies/names-back", `{"text":"Thanks [name 1]"}`, header)
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &nb) != nil || nb.Text != "Thanks Ana" {
		t.Fatalf("names back: %d %s", w.Code, w.Body)
	}
	var o CopyOpened
	w = h.do("POST", "/api/copies/open", `{"name":"a.csv","data":"TmFtZQ=="}`, header)
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &o) != nil || o.Sections[0].Rows[0][0] != "Ana" {
		t.Fatalf("open: %d %s", w.Code, w.Body)
	}
}
