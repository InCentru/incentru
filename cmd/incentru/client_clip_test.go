// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
)

// clipOps is a Client on an empty state directory: no system, no key.
func clipOps(t *testing.T) *nodeOps {
	t.Helper()
	return &nodeOps{directory: filepath.Join(t.TempDir(), "state"), explicitDir: true, getenv: func(string) string { return "" }, log: quietLog()}
}

func clipSafe(t *testing.T, o *nodeOps, text string) client.Clip {
	t.Helper()
	c, err := o.ClipSafe(context.Background(), text)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCopiedTextsKeepOneStandInPerPerson(t *testing.T) {
	o, ctx := clipOps(t), context.Background()
	if _, err := o.SetOwnWords(ctx, []string{"Mei Chen", "Jonas Weber", "Blue Heron"}); err != nil {
		t.Fatal(err)
	}
	first := clipSafe(t, o, "Mei\u00ad Chen called about Blue Heron, mei@example.org")
	if first.Text != "[name 1] called about [name 2], [email 1]" || first.Title != "2 names and 1 email address replaced" || !first.Changed {
		t.Fatalf("first: %+v", first)
	}
	// The chat's text holds stand-ins: the known person keeps theirs, a new one gets a new number.
	second := clipSafe(t, o, "[name 2] is late, says Mei Chen. Ask Jonas Weber.")
	if second.Text != "[name 2] is late, says [name 1]. Ask [name 3]." || second.Title != "2 names replaced" {
		t.Fatalf("second: %+v", second)
	}
	back, err := o.ClipBack(ctx, "Dear [Name 1], \\[name 3\\] and [email 1] and [name 8]")
	if err != nil || back.Text != "Dear Mei Chen, Jonas Weber and mei@example.org and [name 8]" || back.Title != "Names put back in 3 places" ||
		back.Body != "1 stand-in is not from your copies, and stays." {
		t.Fatalf("back: %v %+v", err, back)
	}
	list, err := o.Copies(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("copies: %v %+v", err, list)
	}
	// After a pause the next text starts a new copy.
	cs, err := o.copyState(false)
	if err != nil {
		t.Fatal(err)
	}
	c, err := cs.store.Load(list[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	c.Made = c.Made.Add(-13 * time.Hour)
	if err := cs.store.Save(c); err != nil {
		t.Fatal(err)
	}
	if later := clipSafe(t, o, "Jonas Weber"); later.Text != "[name 1]" {
		t.Fatalf("later: %+v", later)
	}
}

func TestStandInsOfAnotherCopyAreNeverReused(t *testing.T) {
	o, ctx := clipOps(t), context.Background()
	if _, err := o.SetOwnWords(ctx, []string{"Mei Chen", "Jonas Weber"}); err != nil {
		t.Fatal(err)
	}
	if got := clipSafe(t, o, "[name 1] waits"); got.Changed || got.Title != "No names or details found" {
		t.Fatalf("nothing to replace: %+v", got)
	}
	if got := clipSafe(t, o, "Mei Chen"); got.Text != "[name 2]" {
		t.Fatalf("got %+v", got)
	}
	page, err := o.SafeText(ctx, "[name 4] and Jonas Weber")
	if err != nil || page.Text != "[name 4] and [name 5]" {
		t.Fatalf("on the page: %v %+v", err, page)
	}
}

func TestClipBackWithoutStandInsChangesNothing(t *testing.T) {
	o, ctx := clipOps(t), context.Background()
	if list, err := o.Copies(ctx); err != nil || len(list) != 0 {
		t.Fatalf("copies on a new computer: %v %+v", err, list)
	}
	if b, err := o.NamesBack(ctx, client.NamesBackAsk{Text: "Hello [name 1]"}); err != nil || b.Text != "Hello [name 1]" || len(b.Unknown) != 1 {
		t.Fatalf("names back on a new computer: %v %+v", err, b)
	}
	for _, text := range []string{"Hello", "Hello [name 1]"} {
		if c, err := o.ClipBack(ctx, text); err != nil || c.Changed || c.Text != text || c.Title != "No names to put back" {
			t.Fatalf("%q: %v %+v", text, err, c)
		}
	}
	if _, err := o.ClipSafe(ctx, " \n"); err == nil {
		t.Fatal("a text of spaces was taken")
	}
}

func TestClipTitles(t *testing.T) {
	en, ro := context.Background(), i18n.WithLang(context.Background(), "ro")
	for _, c := range []struct {
		replaced map[string]int
		left     int
		en, ro   string
	}{
		{nil, 0, "No names or details found", "Niciun nume și niciun detaliu găsit"},
		{map[string]int{"name": 1}, 0, "1 name replaced", "Înlocuit: 1 nume"},
		{nil, 1, "1 password or key left out", "1 parolă sau cheie lăsată deoparte"},
		{map[string]int{"name": 3, "email": 2}, 2, "3 names and 2 email addresses replaced, 2 passwords or keys left out",
			"Înlocuit: 3 nume și 2 adrese de email, 2 parole sau chei lăsate deoparte"},
		{map[string]int{"name": 21, "email": 2, "phone": 1, "id": 4}, 0, "21 names, 2 email addresses and 5 other details replaced", ""},
	} {
		if got := clipTitle(en, c.replaced, c.left); got != c.en {
			t.Errorf("got %q, want %q", got, c.en)
		}
		if got := clipTitle(ro, c.replaced, c.left); c.ro != "" && got != c.ro {
			t.Errorf("got %q, want %q", got, c.ro)
		}
	}
	// A notification cuts longer text off.
	most := map[string]int{"name": 1000, "email": 1000, "phone": 1000, "id": 1000, "group": 1000}
	for _, ctx := range []context.Context{en, ro} {
		o := clipOps(t)
		c, err := o.ClipSafe(ctx, "x")
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range []string{clipTitle(ctx, most, 1000), c.Body} {
			if utf8.RuneCountInString(s) > client.MaxText {
				t.Errorf("too long: %q", s)
			}
		}
	}
}

func TestOwnWordsAreCheckedAndCountTheClients(t *testing.T) {
	o, ctx := clipOps(t), context.Background()
	if _, err := o.SetOwnWords(ctx, []string{"x"}); err == nil {
		t.Fatal("one letter was taken")
	}
	store, _, err := o.open()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Change(func(d *local.Data) error { _, err := d.AddClient("Example Org", nil); return err }); err != nil {
		t.Fatal(err)
	}
	w, err := o.SetOwnWords(ctx, []string{" Blue  Heron ", "blue heron"})
	if err != nil || !slices.Equal(w.Words, []string{"Blue Heron"}) || w.Clients != 1 {
		t.Fatalf("got %+v, %v", w, err)
	}
	if c := clipSafe(t, o, "Example Org, Blue Heron"); c.Text != "[name 1], [name 2]" && c.Text != "[name 2], [name 1]" {
		t.Fatalf("got %+v", c)
	}
}

func TestASetupFileCarriesTheOwnWords(t *testing.T) {
	o, ctx := clipOps(t), context.Background()
	if _, err := o.SetOwnWords(ctx, []string{"Blue Heron", "Mei Chen"}); err != nil {
		t.Fatal(err)
	}
	p, err := collectSetup(o.directory)
	if err != nil {
		t.Fatal(err)
	}
	other := clipOps(t)
	if _, err := other.SetOwnWords(ctx, []string{"mei chen", "Jonas"}); err != nil {
		t.Fatal(err)
	}
	if _, err := applySetup(ctx, other.directory, p, false, false, nil); err != nil {
		t.Fatal(err)
	}
	if w, err := other.OwnWords(ctx); err != nil || !slices.Equal(w.Words, []string{"mei chen", "Jonas", "Blue Heron"}) {
		t.Fatalf("got %+v, %v", w, err)
	}
}

func TestShortcutsAreCheckedAndOffAtFirst(t *testing.T) {
	o, ctx := clipOps(t), context.Background()
	if v, err := o.Shortcuts(ctx); err != nil || v.On || v.Shortcuts.Safe == "" {
		t.Fatalf("got %+v, %v", v, err)
	}
	if _, err := o.SetShortcuts(ctx, local.Shortcuts{On: true}); err == nil {
		t.Fatal("shortcuts without the app")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := client.WriteDesktop(o.directory, client.Desktop{Tray: exe}); err != nil {
		t.Fatal(err)
	}
	o.getenv = func(name string) string { return map[string]string{"INCENTRU_TRAY": "1"}[name] }
	for _, bad := range []local.Shortcuts{{On: true, Safe: "Ctrl+C"}, {On: true, Safe: "Ctrl+Alt+Shift+X", Back: "Shift+Alt+Ctrl+X"}} {
		if _, err := o.SetShortcuts(ctx, bad); err == nil {
			t.Fatalf("%+v was taken", bad)
		}
	}
	v, err := o.SetShortcuts(ctx, local.Shortcuts{On: true, Safe: "alt+ctrl+f5"})
	if err != nil || !v.On || v.Shortcuts.Safe != "Ctrl+Alt+F5" || v.State != "" {
		t.Fatalf("got %+v, %v", v, err)
	}
	if err := o.ReportShortcuts(ctx, client.ShortcutState{State: client.ShortcutsTaken}); err != nil {
		t.Fatal(err)
	}
	if v, _ = o.Shortcuts(ctx); v.State != client.ShortcutsTaken {
		t.Fatalf("got %+v", v)
	}
}

func TestValuesShownWithoutNamesLeaveOutOwnWords(t *testing.T) {
	o := clipOps(t)
	if _, err := o.SetOwnWords(context.Background(), []string{"Blue Heron"}); err != nil {
		t.Fatal(err)
	}
	got, err := o.standIns(nil, []any{"Backup of Blue Heron", "Orders"})
	if err != nil || len(got) != 2 || got[0] != "Backup of [name 1]" || got[1] != "Orders" {
		t.Fatalf("got %v %v", got, err)
	}
}
