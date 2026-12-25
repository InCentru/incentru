// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
)

type clipTestOps struct{ appOps }

func (clipTestOps) Language(context.Context) string { return "ro" }

func (clipTestOps) ClipSafe(ctx context.Context, text string) (Clip, error) {
	return Clip{Text: strings.ReplaceAll(text, "Ana", "[name 1]"), Title: i18n.Tc(ctx, "Make what I copied safe"), Changed: true}, nil
}

func (clipTestOps) ClipBack(context.Context, string) (Clip, error) {
	return Clip{}, Problemf(http.StatusBadRequest, "What you copied has no text, so nothing was replaced.")
}

func (clipTestOps) Shortcuts(context.Context) (ShortcutsView, error) {
	return ShortcutsView{Shortcuts: local.Shortcuts{On: true, Safe: "Ctrl+Alt+Shift+C"}, ShortcutState: ShortcutState{State: ShortcutsTaken}}, nil
}

func (clipTestOps) ReportShortcuts(context.Context, ShortcutState) error { return nil }

func TestClipRoutesNeedTheLaunchKey(t *testing.T) {
	h := newAppHarnessWith(t, clipTestOps{})
	key := map[string]string{"Authorization": "Bearer " + h.s.Key(), "Content-Type": "application/json"}
	session := map[string]string{"Authorization": "Bearer " + h.session(), "Content-Type": "application/json"}
	for path, body := range map[string]string{
		"/api/app/copy-safe": `{"text":"Ana"}`, "/api/app/names-back": `{"text":"[name 1]"}`, "/api/app/shortcuts": `{"state":"on"}`,
	} {
		if w := h.do("POST", path, body, session); w.Code != 401 {
			t.Errorf("%s with a session: %d", path, w.Code)
		}
		if allows(ScopeDevice, "POST", path) {
			t.Errorf("a paired app may ask for %s", path)
		}
	}
	if allows(ScopeDevice, "PUT", "/api/machine/shortcuts") {
		t.Error("a paired app may change this computer's shortcuts")
	}
	// The answers are in the owner's language, whatever the request says.
	w := h.do("POST", "/api/app/copy-safe", `{"text":"Ana called"}`, key)
	var c Clip
	if json.Unmarshal(w.Body.Bytes(), &c) != nil || w.Code != 200 || c.Text != "[name 1] called" || c.Title != "Fă sigur ce am copiat" {
		t.Fatalf("copy-safe: %d %s", w.Code, w.Body)
	}
	if w := h.do("POST", "/api/app/names-back", `{"text":""}`, key); w.Code != 400 || !strings.Contains(w.Body.String(), "nu conține text") {
		t.Fatalf("names-back: %d %s", w.Code, w.Body)
	}
	if w := h.do("POST", "/api/app/copy-safe", `{"text":"`+strings.Repeat("a", MaxCopyText+1)+`"}`, key); w.Code != 413 {
		t.Fatalf("too long: %d", w.Code)
	}
	if w := h.do("POST", "/api/app/shortcuts", `{"state":"broken"}`, key); w.Code != 400 {
		t.Fatalf("a state that is none: %d", w.Code)
	}
	if w := h.do("POST", "/api/app/shortcuts", `{"state":"on"}`, key); w.Code != 200 {
		t.Fatalf("shortcuts: %d %s", w.Code, w.Body)
	}
	var st AppState
	if w := h.do("GET", "/api/app", "", key); json.Unmarshal(w.Body.Bytes(), &st) != nil || !st.Shortcuts.On ||
		st.Shortcuts.Shortcuts.Safe != "Ctrl+Alt+Shift+C" || st.Shortcuts.State != ShortcutsTaken || st.Labels["safe"] == "" {
		t.Fatalf("app: %+v", st)
	}
}

func (fakeOps) Shortcuts(context.Context) (ShortcutsView, error) { return ShortcutsView{}, nil }
