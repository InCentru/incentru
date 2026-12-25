// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/copies"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/routines"
)

// runningFor is how long after its last text the running copy is continued. A text made safe
// later starts a new one.
const runningFor = 12 * time.Hour

// maxClipKinds is how many kinds of detail a notification counts one by one.
const maxClipKinds = 3

// running is the newest copy that texts made safe from the menu or a shortcut continue, or nil.
func running(list []*copies.Copy) *copies.Copy {
	for _, c := range list {
		if c.Running {
			return c
		}
	}
	return nil
}

// ClipSafe replaces people's details in a text the person copied. Texts copied one after the
// other continue one copy, so a person keeps the same stand-in through a conversation.
func (o *nodeOps) ClipSafe(ctx context.Context, text string) (client.Clip, error) {
	if strings.TrimSpace(text) == "" {
		return client.Clip{}, client.Problemf(http.StatusBadRequest, "What you copied has no text, so nothing was replaced.")
	}
	o.clipMu.Lock()
	defer o.clipMu.Unlock()
	cs, err := o.textState(true)
	if err != nil {
		return client.Clip{}, err
	}
	list, err := cs.store.List()
	if err != nil {
		return client.Clip{}, err
	}
	now := time.Now().UTC()
	c := running(list)
	if c == nil || now.Sub(c.Made) >= runningFor {
		c = &copies.Copy{Kind: copies.KindText, Title: firstLine(text), Running: true}
	}
	m := copies.NewMasker(cs.settings, copies.NewScanner(cs.words))
	m.Table = copies.TableOf(c)
	m.Table.Reserve(c.Foreign)
	safe := cs.safe(m, text)
	for _, tok := range copies.Stands(text) {
		if _, ours := c.Table[tok]; !ours && !slices.Contains(c.Foreign, tok) {
			c.Foreign = append(c.Foreign, tok)
		}
	}
	c.Table, c.Text, c.Made = m.Map(), safe, now
	c.Replaced = copies.Count(slices.Collect(maps.Keys(c.Table))...)
	replaced, leftOut := newStands(text, safe)
	if len(replaced) > 0 || len(c.Foreign) > 0 {
		if err := cs.store.Save(c); err != nil {
			return client.Clip{}, err
		}
	}
	return client.Clip{Text: safe, Title: clipTitle(ctx, replaced, leftOut), Changed: safe != text,
		Body: i18n.Tc(ctx, "A name incentru doesn't know stays in the text. Read it before you send it.")}, nil
}

// newStands counts, by kind, the different stand-ins safe holds that text did not hold in that
// place, and the values left out of it.
func newStands(text, safe string) (replaced map[string]int, leftOut int) {
	replaced = map[string]int{}
	for _, tok := range masking.Tokens(safe) {
		if strings.Count(safe, tok) > strings.Count(text, tok) {
			replaced[masking.KindOf(tok)]++
		}
	}
	return replaced, strings.Count(safe, copies.LeftOut) - strings.Count(text, copies.LeftOut)
}

// clipTitle says what was replaced in a text, such as "3 names and 2 email addresses replaced".
func clipTitle(ctx context.Context, replaced map[string]int, leftOut int) string {
	left := ""
	if leftOut > 0 {
		left = i18n.Nc(ctx, leftOut, "%d password or key left out", "%d passwords or keys left out", leftOut)
	}
	all := counts(ctx, replaced, 0)
	if len(all) == 0 {
		if left != "" {
			return left
		}
		return i18n.Tc(ctx, "No names or details found")
	}
	if len(all) > maxClipKinds {
		rest := 0
		for _, c := range all[maxClipKinds-1:] {
			rest += c.Count
		}
		all = append(all[:maxClipKinds-1:maxClipKinds-1], counts(ctx, map[string]int{"value": rest}, 0)...)
	}
	words := all[0].Words
	for i, c := range all[1:] {
		if i == len(all)-2 {
			words = i18n.Tc(ctx, "%s and %s", words, c.Words)
		} else {
			words += ", " + c.Words
		}
	}
	title := i18n.Tc(ctx, "%s replaced", words)
	if left != "" {
		title += ", " + left
	}
	return title
}

// ClipBack puts the names back in a text the person copied, such as an AI chat's answer: from
// the copy that holds all its stand-ins, or else from the running copy.
func (o *nodeOps) ClipBack(ctx context.Context, text string) (client.Clip, error) {
	if strings.TrimSpace(text) == "" {
		return client.Clip{}, client.Problemf(http.StatusBadRequest, "What you copied has no text, so nothing was replaced.")
	}
	none := client.Clip{Text: text, Title: i18n.Tc(ctx, "No names to put back"),
		Body: i18n.Tc(ctx, "What you copied has no stand-ins from your copies, such as [name 1].")}
	stands := copies.Stands(text)
	if len(stands) == 0 || !hasLocalKey(o.directory) {
		return none, nil
	}
	o.clipMu.Lock()
	defer o.clipMu.Unlock()
	cs, err := o.copyState(false)
	if err != nil {
		return client.Clip{}, err
	}
	list, err := cs.store.List()
	if err != nil {
		return client.Clip{}, err
	}
	c := copies.Match(list, stands)
	if c == nil {
		c = running(list)
	}
	if c == nil {
		return none, nil
	}
	back, filled, unknown := copies.NamesBack(text, c.Table)
	if filled == 0 {
		return none, nil
	}
	out := client.Clip{Text: back, Changed: true,
		Title: i18n.Nc(ctx, filled, "Names put back in %d place", "Names put back in %d places", filled)}
	if n := len(unknown); n > 0 {
		out.Body = i18n.Nc(ctx, n, "%d stand-in is not from your copies, and stays.", "%d stand-ins are not from your copies, and stay.", n)
	}
	return out, nil
}

// standIns returns values with people's details and the owner's own words replaced.
func (o *nodeOps) standIns(st *index.Store, values []any) ([]any, error) {
	_, data, err := o.open()
	if err != nil {
		return nil, err
	}
	masked, _ := routines.StandIns(st, func() []copies.Word { return copies.OwnWords(data) })(values).([]any)
	if len(masked) != len(values) {
		return nil, errors.New("the names could not be replaced")
	}
	return masked, nil
}

func (o *nodeOps) OwnWords(context.Context) (client.OwnWords, error) {
	_, data, err := o.open()
	if err != nil {
		return client.OwnWords{}, err
	}
	return client.OwnWords{Words: orEmpty(data.OwnWords), Clients: len(data.Clients)}, nil
}

func (o *nodeOps) SetOwnWords(ctx context.Context, words []string) (client.OwnWords, error) {
	clean, err := local.CleanOwnWords(words)
	var bad local.OwnWordError
	switch {
	case errors.As(err, &bad) && bad.Long:
		return client.OwnWords{}, client.Problemf(http.StatusBadRequest, "%q is too long. A word or name has at most %d characters.",
			client.CleanText(bad.Word), local.MaxOwnWord)
	case errors.As(err, &bad):
		return client.OwnWords{}, client.Problemf(http.StatusBadRequest, "%q is too short. A word or name has at least %d characters.",
			bad.Word, local.MinOwnWord)
	case errors.Is(err, local.ErrOwnWords):
		return client.OwnWords{}, client.Problemf(http.StatusBadRequest, "The list is too long. Keep at most %d words and names.", local.MaxOwnWords)
	case err != nil:
		return client.OwnWords{}, err
	}
	store, _, err := o.open()
	if err != nil {
		return client.OwnWords{}, err
	}
	if err := store.Change(func(d *local.Data) error { d.OwnWords = clean; return nil }); err != nil {
		return client.OwnWords{}, err
	}
	return o.OwnWords(ctx)
}

func (o *nodeOps) Shortcuts(context.Context) (client.ShortcutsView, error) {
	_, data, err := o.open()
	if err != nil {
		return client.ShortcutsView{}, err
	}
	o.shortcutsMu.Lock()
	defer o.shortcutsMu.Unlock()
	return client.ShortcutsView{Shortcuts: data.Settings.Shortcut(runtime.GOOS), ShortcutState: o.shortcuts}, nil
}

func (o *nodeOps) SetShortcuts(ctx context.Context, s local.Shortcuts) (client.ShortcutsView, error) {
	if !o.desktop() {
		return client.ShortcutsView{}, client.Problemf(http.StatusConflict, "Shortcuts need the incentru app on this computer.")
	}
	s = local.Settings{Shortcuts: &s}.Shortcut(runtime.GOOS)
	safe, err1 := local.ParseKeys(s.Safe)
	back, err2 := local.ParseKeys(s.Back)
	switch {
	case err1 != nil || err2 != nil:
		return client.ShortcutsView{}, client.Problemf(http.StatusBadRequest, "Hold two of the keys such as Ctrl, Alt and Shift, and press a letter or a digit.")
	case safe == back:
		return client.ShortcutsView{}, client.Problemf(http.StatusBadRequest, "The two shortcuts need different keys.")
	}
	s.Safe, s.Back = safe.String(), back.String()
	store, _, err := o.open()
	if err != nil {
		return client.ShortcutsView{}, err
	}
	if err := store.Change(func(d *local.Data) error { d.Settings.Shortcuts = &s; return nil }); err != nil {
		return client.ShortcutsView{}, err
	}
	// The app asks the system for them again, and then says what came of it.
	if err := o.ReportShortcuts(ctx, client.ShortcutState{}); err != nil {
		return client.ShortcutsView{}, err
	}
	return o.Shortcuts(ctx)
}

func (o *nodeOps) ReportShortcuts(_ context.Context, s client.ShortcutState) error {
	o.shortcutsMu.Lock()
	defer o.shortcutsMu.Unlock()
	o.shortcuts = s
	return nil
}
