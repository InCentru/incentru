// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/extras"
)

// keepTicketAction adds the example action to the plain HTTP integration in directory.
func keepTicketAction(t *testing.T, directory, key string) []byte {
	t.Helper()
	raw, err := json.Marshal(closeTicketAction()["action"])
	if err != nil {
		t.Fatal(err)
	}
	if err := (extras.Store{Dir: directory}).Save("http", key, raw); err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestOwnActionsListedAndRemoved(t *testing.T) {
	dir := t.TempDir()
	keepTicketAction(t, dir, "close_ticket")
	if err := os.WriteFile(filepath.Join(dir, "extras", "http", "broken.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	listOwnActions(dir, &out, &errs)
	if !strings.Contains(out.String(), "not checked by incentru") || !strings.Contains(out.String(), "Close a ticket") {
		t.Errorf("listed: %s", out.String())
	}
	if !strings.Contains(errs.String(), "left out") || !strings.Contains(errs.String(), "broken") {
		t.Errorf("the broken file isn't named: %s", errs.String())
	}
	if m := withOwnActions(dir, knownConnectors(dir, nil), nil).Module("http"); m.Actions["own_close_ticket"] == nil {
		t.Error("a broken file keeps the other action from being used")
	}
	for _, key := range []string{"../../state", "Close"} {
		if code := integrationsRemoveAction(dir, "http", key, &out, &errs); code != 2 {
			t.Errorf("remove-action %q: exit %d", key, code)
		}
	}
	if code := integrationsRemoveAction(dir, "http", "own_close_ticket", &out, &errs); code != 0 {
		t.Errorf("remove-action: exit %d: %s", code, errs.String())
	}
	if code := integrationsRemoveAction(dir, "http", "close_ticket", &out, &errs); code != 1 {
		t.Errorf("removed twice: exit %d", code)
	}
}

func TestOwnActionsOnAnEnrolledComputer(t *testing.T) {
	dir := enrolledDir(t)
	raw := keepTicketAction(t, dir, "close_ticket")
	if m := withOwnActions(dir, knownConnectors(dir, nil), nil).Module("http"); m.Actions["own_close_ticket"] != nil {
		t.Error("an enrolled computer uses an added action")
	}
	added, _, left := importActions(dir, []setupAction{{"http", "other", raw}}, map[string]bool{"http": true}, false)
	if len(added) != 0 || len(left) != 1 {
		t.Errorf("an enrolled computer took an action: added %v, left out %v", added, left)
	}
}

func TestImportActions(t *testing.T) {
	dir := t.TempDir()
	raw := keepTicketAction(t, dir, "close_ticket")
	needed := map[string]bool{"http": true, "../http": true}
	list := []setupAction{{"http", "close_ticket", raw}, {"http", "close_again", raw}, {"unused", "close_ticket", raw},
		{"http", "broken", []byte("{")}, {"http", "../escape", raw}, {"../http", "close_ticket", raw}}
	for _, preview := range []bool{true, false} {
		added, kept, left := importActions(dir, list, needed, preview)
		if !slices.Equal(added, []string{"Close a ticket (http)"}) || len(kept) != 1 || len(left) != 3 {
			t.Errorf("preview %v: added %v, kept %v, left out %v", preview, added, kept, left)
		}
		if _, err := (extras.Store{Dir: dir}).Get("http", "close_again"); (err == nil) == preview {
			t.Errorf("preview %v: %v", preview, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "extras", "escape.json")); err == nil {
		t.Error("an action was written outside its integration's folder")
	}
}
