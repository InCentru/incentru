// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/InCentru/incentru/internal/agent"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/reveal"
)

// maxSuggestions is the most corrections a session review suggests.
const maxSuggestions = 5

// Plain-word reasons a correction cannot be made.
var (
	whyCredential  = i18n.T(i18n.English, "Passwords and keys are never shared.")
	whyFloor       = i18n.T(i18n.English, "Your organisation keeps this hidden.")
	whyEverySystem = i18n.T(i18n.English, "This is hidden on every system. Change it for every system instead.")
)

// fieldInfo is what the settings say of a field on a connection.
type fieldInfo struct {
	class, description string
	rule, by           string
	allowed            []string
}

// fieldInfos reads what the settings say of the fields of each connection named in want, by
// connection id and lower-case field name.
func (o *nodeOps) fieldInfos(data local.Data, floor string, want map[string]bool) map[string]map[string]fieldInfo {
	s := masking.Default(floor)
	if data.Settings.Masking != nil {
		s = masking.From(data.Settings.Masking.Proto(), floor)
	}
	out := map[string]map[string]fieldInfo{}
	_, registry, err := nodeLocks(o.directory, o.locksFile, o.getenv)
	for _, c := range data.Connections {
		if !want[c.ID] {
			continue
		}
		out[c.ID] = map[string]fieldInfo{}
		if err != nil {
			continue
		}
		for _, row := range agent.Catalogue(i18n.English, o.directory, registry, c.ID, c.Connector, connectionSchema(c), s) {
			out[c.ID][strings.ToLower(row.Field)] = fieldInfo{class: string(row.Class.Class),
				description: row.Description, rule: row.Rule, by: row.RuleBy, allowed: row.Rules}
		}
	}
	return out
}

// infoFor is what the settings say of field on connection id; a field the catalogue does not
// list gets what the settings alone say of it.
func infoFor(infos map[string]map[string]fieldInfo, s masking.Settings, id, field string) fieldInfo {
	name := strings.ToLower(strings.TrimSpace(field))
	if fi, ok := infos[id][name]; ok {
		return fi
	}
	rule, by, allowed := s.RuleChoices(name, id)
	return fieldInfo{class: string(s.Class(name, id).Class), rule: rule, by: by, allowed: allowed}
}

// nowWords maps a rule to what the Client says the AI gets.
func nowWords(rule string) string {
	switch rule {
	case masking.Real:
		return "shared"
	case masking.Record:
		return "names-hidden"
	case masking.Summary:
		return "summary"
	case masking.Never:
		return "never"
	case masking.Hints:
		return "hints"
	}
	return "hidden"
}

// shareRule is the rule "Fine to share" sets: free text keeps its record's names hidden.
func shareRule(class string) string {
	if class == string(masking.FreeText) {
		return masking.Record
	}
	return masking.Real
}

// choices says which corrections are open for a field on one connection and on every one.
func choices(lang string, fi fieldInfo) (hide, share, hideAll, shareAll client.Choice) {
	blocked := ""
	switch fi.by {
	case masking.ByCredential:
		blocked = i18n.T(lang, whyCredential)
	case masking.ByFloor:
		blocked = i18n.T(lang, whyFloor)
	}
	one := func(rule string) client.Choice {
		if slices.Contains(fi.allowed, rule) {
			return client.Choice{OK: true}
		}
		switch {
		case blocked != "":
			return client.Choice{Why: blocked}
		case fi.by == masking.ByEverySystem:
			return client.Choice{Why: i18n.T(lang, whyEverySystem)}
		}
		return client.Choice{Why: i18n.T(lang, whyFloor)}
	}
	all := client.Choice{OK: blocked == "", Why: blocked}
	hide, share = one(masking.Standin), one(shareRule(fi.class))
	hideAll, shareAll = all, all
	if fi.class == string(masking.Credential) {
		share, shareAll = client.Choice{Why: i18n.T(lang, whyCredential)}, client.Choice{Why: i18n.T(lang, whyCredential)}
	}
	return hide, share, hideAll, shareAll
}

func (o *nodeOps) SessionFields(ctx context.Context, id string) (client.SessionFields, error) {
	sess, err := o.openSession(id)
	if err != nil {
		return client.SessionFields{}, err
	}
	_, data, err := o.open()
	if err != nil {
		return client.SessionFields{}, err
	}
	inForce, err := ownerLocks(o.locksFile, o.directory, o.getenv)
	if err != nil {
		return client.SessionFields{}, err
	}
	floor := inForce.MaskingFloor
	return o.sessionFields(i18n.From(ctx), sess, data, floor), nil
}

// sessionFields sums the field counts of a session's lines by connection and field.
func (o *nodeOps) sessionFields(lang string, sess reveal.Session, data local.Data, floor string) client.SessionFields {
	type key struct{ conn, field string }
	sums := map[key]*reveal.FieldCount{}
	changed := false
	ids := map[string]string{} // connection name → id
	want := map[string]bool{}
	for _, l := range sess.Lines {
		changed = changed || (l.Change && !l.DryRun && l.OK)
		if len(l.Fields) == 0 {
			continue
		}
		if _, ok := ids[l.Connection]; !ok {
			ids[l.Connection] = l.Connection
			if i := data.Find(l.Connection); i >= 0 {
				ids[l.Connection] = data.Connections[i].ID
				want[data.Connections[i].ID] = true
			}
		}
		for _, f := range l.Fields {
			k := key{l.Connection, f.Field}
			sum := sums[k]
			if sum == nil {
				sum = &reveal.FieldCount{Field: f.Field}
				sums[k] = sum
			}
			sum.Shown += f.Shown
			sum.Hidden += f.Hidden
			sum.LeftOut += f.LeftOut
			sum.NamesHidden += f.NamesHidden
			sum.Summarised += f.Summarised
			sum.HeldWhole += f.HeldWhole
			for d, n := range f.Looks {
				if sum.Looks == nil {
					sum.Looks = map[string]int{}
				}
				sum.Looks[d] += n
			}
		}
	}
	s := masking.Default(floor)
	if data.Settings.Masking != nil {
		s = masking.From(data.Settings.Masking.Proto(), floor)
	}
	infos := o.fieldInfos(data, floor, want)
	out := client.SessionFields{Systems: []client.SystemFields{}, Suggestions: []client.FieldSuggestion{}}
	systems := map[string]*client.SystemFields{}
	var hideSug, textSug, plainSug []client.FieldSuggestion
	for _, k := range slices.SortedFunc(func(yield func(key) bool) {
		for k := range sums {
			if !yield(k) {
				return
			}
		}
	}, func(a, b key) int { return cmp.Or(cmp.Compare(a.conn, b.conn), cmp.Compare(a.field, b.field)) }) {
		sum := sums[k]
		sys := systems[k.conn]
		if sys == nil {
			sys = &client.SystemFields{Connection: k.conn, Name: k.conn, Fields: []client.SessionField{}}
			systems[k.conn] = sys
		}
		fi := infoFor(infos, s, ids[k.conn], k.field)
		f := client.SessionField{Field: k.field, Description: fi.description, Class: fi.class,
			Shown: sum.Shown, Hidden: sum.Hidden, LeftOut: sum.LeftOut, NamesHidden: sum.NamesHidden,
			Summarised: sum.Summarised, Now: nowWords(fi.rule)}
		f.Hide, f.Share, f.HideEverywhere, f.ShareEverywhere = choices(lang, fi)
		sys.Fields = append(sys.Fields, f)
		out.Shown += sum.Shown + sum.NamesHidden + sum.Summarised
		out.Hidden += sum.Hidden
		out.LeftOut += sum.LeftOut

		switch fi.by {
		case masking.ByConnection, masking.ByEverySystem, masking.ByFloor, masking.ByCredential:
			continue // the owner, the floor or a credential decides it: nothing to suggest
		}
		sug := client.FieldSuggestion{Connection: k.conn, System: k.conn, Field: k.field}
		if what, n := looksPersonal(sum.Looks); n > 0 && sum.Shown > 0 && f.Hide.OK && fi.rule == masking.Real {
			sug.Do = "hide"
			sug.Why = i18n.T(lang, "%d of the values your AI saw looked like %s.", n, looksWords(lang, what))
			hideSug = append(hideSug, sug)
			continue
		}
		switch fi.class {
		case string(masking.FreeText):
			if sum.HeldWhole > 0 && changed && f.Share.OK {
				sug.Do = "share"
				sug.Why = i18n.T(lang, "Your AI made changes without being able to read this text. Shared, the names in it stay hidden.")
				textSug = append(textSug, sug)
			}
		case string(masking.Organisational):
			if sum.Hidden > 0 && f.Share.OK {
				sug.Do = "share"
				sug.Why = i18n.T(lang, "This looks like a plain detail, such as a status or a date. Hidden, it does not help the AI tell records apart.")
				plainSug = append(plainSug, sug)
			}
		}
	}
	for _, sys := range systems {
		slices.SortStableFunc(sys.Fields, func(a, b client.SessionField) int {
			return cmp.Compare(b.Shown+b.Hidden+b.NamesHidden+b.Summarised, a.Shown+a.Hidden+a.NamesHidden+a.Summarised)
		})
		out.Systems = append(out.Systems, *sys)
	}
	slices.SortFunc(out.Systems, func(a, b client.SystemFields) int { return cmp.Compare(a.Name, b.Name) })
	out.Suggestions = append(append(append(out.Suggestions, hideSug...), textSug...), plainSug...)
	if len(out.Suggestions) > maxSuggestions {
		out.Suggestions = out.Suggestions[:maxSuggestions]
	}
	return out
}

// looksPersonal is how many values looked personal, said of the most common kind.
func looksPersonal(looks map[string]int) (what string, n int) {
	best := 0
	for _, d := range slices.Sorted(func(yield func(string) bool) {
		for d := range looks {
			if !yield(d) {
				return
			}
		}
	}) {
		if masking.LooksLike(d) == "" {
			continue
		}
		n += looks[d]
		if looks[d] > best {
			best, what = looks[d], masking.LooksLike(d)
		}
	}
	return what, n
}

func (o *nodeOps) CorrectField(ctx context.Context, c client.FieldCorrection) (client.MaskingView, error) {
	field := strings.ToLower(strings.TrimSpace(c.Field))
	if field == "" {
		return client.MaskingView{}, client.Problemf(http.StatusBadRequest, "Say which field to change.")
	}
	if c.Do != "hide" && c.Do != "share" {
		return client.MaskingView{}, client.Problemf(http.StatusBadRequest, "Choose to hide the field or to share it.")
	}
	store, data, err := o.open()
	if err != nil {
		return client.MaskingView{}, err
	}
	inForce, err := ownerLocks(o.locksFile, o.directory, o.getenv)
	if err != nil {
		return client.MaskingView{}, err
	}
	floor := inForce.MaskingFloor
	id := ""
	if !c.Everywhere {
		i := data.Find(c.Connection)
		if i < 0 {
			return client.MaskingView{}, client.Problemf(http.StatusNotFound, "There is no system called %q.", c.Connection)
		}
		id = data.Connections[i].ID
	}
	s := masking.Default(floor)
	if data.Settings.Masking != nil {
		s = masking.From(data.Settings.Masking.Proto(), floor)
	}
	var fi fieldInfo
	if id != "" {
		fi = infoFor(o.fieldInfos(data, floor, map[string]bool{id: true}), s, id, field)
	} else {
		fi = fieldInfo{class: string(s.Class(field, "").Class)}
		all := map[string]bool{}
		for _, conn := range data.Connections {
			all[conn.ID] = true
		}
		infos := o.fieldInfos(data, floor, all)
		for _, conn := range data.Connections {
			if cl := infoFor(infos, s, conn.ID, field).class; cl == string(masking.Credential) {
				fi.class = cl
			}
		}
	}
	rule := masking.Standin
	if c.Do == "share" {
		if fi.class == string(masking.Credential) {
			return client.MaskingView{}, &client.Problem{Status: http.StatusConflict, Message: i18n.Tc(ctx, whyCredential)}
		}
		rule = shareRule(fi.class)
	}
	if id != "" && !slices.Contains(fi.allowed, rule) {
		hide, share, _, _ := choices(i18n.From(ctx), fi)
		why := hide.Why
		if c.Do == "share" {
			why = share.Why
		}
		return client.MaskingView{}, &client.Problem{Status: http.StatusConflict, Message: why}
	}
	m := &local.Masking{Level: masking.Masked}
	if data.Settings.Masking != nil {
		copied := *data.Settings.Masking
		m = &copied
	}
	m.Exceptions = slices.DeleteFunc(slices.Clone(m.Exceptions), func(e local.Exception) bool {
		return strings.EqualFold(e.Field, field) && (c.Everywhere || e.ConnectionID == id)
	})
	m.Exceptions = append(m.Exceptions, local.Exception{Field: field, ConnectionID: id, Rule: rule})
	floor, err = checkMaskingFloor(*m, o.directory, o.locksFile, o.getenv)
	if err != nil {
		return client.MaskingView{}, problem(err)
	}
	data.Settings.Masking = m
	if err := store.Save(data); err != nil {
		return client.MaskingView{}, err
	}
	return o.maskingView(ctx, data, floor), nil
}

// looksWords is what, a kind of personal value, in lang.
func looksWords(lang, what string) string {
	switch what {
	case "email addresses":
		return i18n.T(lang, "email addresses")
	case "phone numbers":
		return i18n.T(lang, "phone numbers")
	case "national identity numbers":
		return i18n.T(lang, "national identity numbers")
	case "bank account numbers (IBAN)":
		return i18n.T(lang, "bank account numbers (IBAN)")
	}
	return what
}
