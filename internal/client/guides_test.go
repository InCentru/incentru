// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGuidesRouteListsGuidesThatExist(t *testing.T) {
	h := newHarness(t)
	w := h.do("GET", "/api/guides", "", map[string]string{"Authorization": "Bearer " + h.session()})
	var got []Guide
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil {
		t.Fatalf("guides: %d %s", w.Code, w.Body.String())
	}
	if len(got) != 4 {
		t.Fatalf("got %d guides, want 4", len(got))
	}
	for _, g := range got {
		if g.Key == "" || g.Title == "" || g.Summary == "" || !strings.HasPrefix(g.URL, guideBase) {
			t.Errorf("incomplete guide: %+v", g)
		}
		file := filepath.Join("..", "..", "docs", "guides", strings.TrimPrefix(g.URL, guideBase))
		if _, err := os.Stat(file); err != nil {
			t.Errorf("%s links to a file that does not exist: %v", g.Key, err)
		}
		for _, text := range []string{g.Title, g.Summary} {
			if m := internalWords.FindString(text); m != "" {
				t.Errorf("%s shows %q", g.Key, m)
			}
		}
	}
}
