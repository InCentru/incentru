// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/i18n"
)

func TestGuidesRouteListsGuidesThatExist(t *testing.T) {
	h := newHarness(t)
	w := h.do("GET", "/api/guides", "", map[string]string{"Authorization": "Bearer " + h.session()})
	var got []Guide
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil {
		t.Fatalf("guides: %d %s", w.Code, w.Body.String())
	}
	if len(got) != 8 {
		t.Fatalf("got %d guides, want 8", len(got))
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

func TestEachQuickStartTileHasOneGuide(t *testing.T) {
	count := map[string]int{}
	for _, g := range guides(context.Background()) {
		for _, kind := range g.Kinds {
			count[kind]++
		}
	}
	for _, kind := range []string{"site", "shop", "google", "microsoft", "help"} {
		if count[kind] != 1 {
			t.Errorf("%s has %d guides, want 1", kind, count[kind])
		}
		delete(count, kind)
	}
	if len(count) > 0 {
		t.Errorf("guides for tiles without one planned: %v", count)
	}
}

func TestOnlyThePrivacyGuideIsAboutAI(t *testing.T) {
	ai := regexp.MustCompile(`\bAI\b`)
	for _, g := range guides(context.Background()) {
		if got, want := ai.MatchString(g.Title+" "+g.Summary), g.Key == "choose-what-your-ai-sees"; got != want {
			t.Errorf("%s mentions AI: %v, want %v", g.Key, got, want)
		}
	}
}

func TestGuidesAreWrittenInTheRequestLanguage(t *testing.T) {
	got := guides(i18n.WithLang(context.Background(), "ro"))
	if got[0].Title == guides(context.Background())[0].Title {
		t.Fatalf("the guide's title was not translated: %q", got[0].Title)
	}
}
