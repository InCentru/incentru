// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package index

import (
	"slices"
	"strings"
	"sync"

	"github.com/InCentru/incentru/internal/i18n"
)

// The states a search knows by its own words. Every other word it knows comes from the systems.
const (
	StateOffAccount = "off"
	StateOnAccount  = "on"
	StateAdmin      = "admin"
	StateOneStep    = "one_step"  // signs in without a second step
	StateStale      = "stale"     // not signed in for a year
	StateInGroups   = "in_groups" // in at least one group
	StateOpen       = "open"
	StateClosed     = "closed"
)

// Words are the words a search knows besides the names and values of the systems: those of the
// states, of the kinds of things, the small words that say nothing by themselves, and the words
// that say what a value is, such as "group" in "group Staff". All of them are translations.
type Words struct {
	small  map[string]bool
	states map[string][]string // by the folded words, the states they mean
	kinds  map[string][]string // by the folded words, the kinds
	labels map[string][]string // by the folded words, what a value after or before them is
	say    map[string]string   // the first word of each state and label, to write into a search
	kind   map[string][]string // the words of each kind, the first language's first
	// phrases are searches as somebody would say them, in the first language.
	phrases *phrases
	// Text translates a text of the system's integration, such as the label of a fact or of a
	// kind. Nil leaves them as they are.
	Text func(snap *Snapshot, text string) string
}

var wordsOf sync.Map // of *Words, by the languages

// WordsIn are the words in langs, the first of which is the one a search is written in when
// incentru writes it. English is always among them.
func WordsIn(langs ...string) *Words {
	key := strings.Join(langs, ",")
	if w, ok := wordsOf.Load(key); ok {
		c := *w.(*Words)
		return &c
	}
	w := &Words{small: map[string]bool{}, states: map[string][]string{}, kinds: map[string][]string{},
		labels: map[string][]string{}, say: map[string]string{}, kind: map[string][]string{}}
	if !slices.Contains(langs, i18n.English) {
		langs = append(slices.Clone(langs), i18n.English)
	}
	for _, l := range langs {
		w.add(l)
	}
	w.phrases = phrasesIn(langs[0])
	wordsOf.Store(key, w)
	c := *w
	return &c
}

// add adds the words of one language. Each text is a list of words that mean the same, split by
// commas; a translation gives every form its language has.
func (w *Words) add(lang string) {
	each := func(list string, f func(key string)) {
		for _, x := range strings.Split(list, ",") {
			if k := wordKeyOf(x); k != "" {
				f(k)
			}
		}
	}
	to := func(m map[string][]string, what, list string) {
		first, _, _ := strings.Cut(list, ",")
		if w.say[what] == "" {
			w.say[what] = strings.TrimSpace(first)
		}
		each(list, func(k string) {
			if !slices.Contains(m[k], what) {
				m[k] = append(m[k], what)
			}
		})
	}
	kind := func(what, list string) {
		for x := range strings.SplitSeq(list, ",") {
			w.kind[what] = append(w.kind[what], strings.TrimSpace(x))
		}
		to(w.kinds, what, list)
	}
	each(i18n.T(lang, "a, an, the, in, of, from, at, on, to, for, by, with, who, whom, whose, which, that, what, where, is, are, was, were, be, has, have, do, does, all, any, every, show, me, find, list, and, or, their, our, my, please"),
		func(k string) { w.small[k] = true })

	to(w.states, StateOffAccount, i18n.T(lang, "turned off, disabled, deactivated, switched off, off, suspended, inactive"))
	to(w.states, StateOnAccount, i18n.T(lang, "turned on, enabled, active, switched on"))
	to(w.states, StateAdmin, i18n.T(lang, "administrators, administrator, admins, admin, with administrator rights"))
	to(w.states, StateOneStep, i18n.T(lang, "no second step, without a second step, without second step, no two-step sign-in, without two-step sign-in, no 2-step sign-in, without 2-step sign-in, no 2fa, without 2fa, no mfa, without mfa"))
	to(w.states, StateStale, i18n.T(lang, "not signed in for a year, no sign-in for a year, have not signed in for a year, has not signed in for a year, not signed in this year, inactive for a year, inactive"))
	to(w.states, StateInGroups, i18n.T(lang, "still in groups, in groups, still in a group, in a group"))
	to(w.states, StateOpen, i18n.T(lang, "open, still open, unresolved, unsolved"))
	to(w.states, StateClosed, i18n.T(lang, "closed, resolved, solved"))

	to(w.labels, WhatGroup, i18n.T(lang, "group, team, member of, members of, in group, in the group"))
	to(w.labels, WhatRole, i18n.T(lang, "role, with role, with the role"))
	to(w.labels, WhatStatus, i18n.T(lang, "status, state"))
	to(w.labels, WhatSystem, i18n.T(lang, "system, in system"))

	kind(KindPerson, i18n.T(lang, "people, person, persons, accounts, account, users, user, members, colleagues, everyone, everybody"))
	kind(KindGroup, i18n.T(lang, "groups, group, teams, team"))
	kind("page", i18n.T(lang, "pages, page"))
	kind("post", i18n.T(lang, "posts, post"))
	kind("comment", i18n.T(lang, "comments, comment"))
	kind("order", i18n.T(lang, "orders, order"))
	kind("product", i18n.T(lang, "products, product"))
	kind("ticket", i18n.T(lang, "tickets, ticket"))
	kind("issue", i18n.T(lang, "issues, issue"))
	kind("task", i18n.T(lang, "tasks, task"))
	kind("file", i18n.T(lang, "files, file, documents, document"))
	kind("device", i18n.T(lang, "devices, device, computers, computer"))
	kind("licence", i18n.T(lang, "licences, licence, licenses, license"))
	kind("plugin", i18n.T(lang, "plugins, plugin"))
	kind("site", i18n.T(lang, "sites, site, websites, website"))
	kind("domain", i18n.T(lang, "domains, domain"))
	kind("dns_record", i18n.T(lang, "DNS records, DNS record"))
	kind("message", i18n.T(lang, "messages, message"))
	kind("event", i18n.T(lang, "events, event"))
}

// Say is how a state, or what a value is, is written in a search.
func (w *Words) Say(what string) string {
	if w == nil {
		return ""
	}
	return w.say[what]
}

func (w *Words) text(snap *Snapshot, text string) string {
	if w == nil || w.Text == nil || snap == nil {
		return text
	}
	return w.Text(snap, text)
}

func (w *Words) isSmall(key string) bool { return w != nil && w.small[key] }

// wordKeyOf is text as it is compared: its words, folded, with one space between them.
func wordKeyOf(text string) string { return strings.Join(pieces(Fold(text)), " ") }

// alike says that two folded words are one, or the same but for an ending of a letter or two, as
// a plural has.
func alike(a, b string) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	return a == b || (len(a) >= 4 && len(b)-len(a) <= 2 && strings.HasPrefix(b, a))
}
