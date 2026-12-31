// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/preview"
	"github.com/InCentru/incentru/internal/secretname"
	"github.com/InCentru/incentru/internal/values"
)

// QueryHTML is the grammar of a detail that is a formatted mail: a value put into it is written as text.
const QueryHTML = "html"

// Dots stand for a password in a message that is only looked at or tested.
const Dots = "••••••••"

func nameOfMessage(name string) i18n.Msg { return i18n.V("“" + name + "”") }

// message completes the parts of a message in the details of the stage: where a password stands in them
// is known only on this computer. It refuses a password nobody chose to send.
func (b *ownBuild) message(st *Stage, s contract.OwnStep) *i18n.Msg {
	if s.Message == nil {
		return nil
	}
	m, ok := b.t.Messages[s.Message.Use]
	if !ok {
		return nil
	}
	st.Input = maps.Clone(st.Input)
	secret := ""
	for _, k := range sortedOwn(st.Input) {
		in, takes := inputBy(st.Def.Inputs, k)
		v := st.Input[k]
		if v.Worded == nil {
			if m.Hold && (in.Type == "password" || in.Type == contract.NewPassword) {
				return note(i18n.F("The message %s waits for an OK, so the step cannot take a password: it would be kept until then.", nameOfMessage(m.Name)))
			}
			continue
		}
		if !takes && v.Worded.Part == contract.PartHTML {
			delete(st.Input, k)
			b.warnings = append(b.warnings, DraftProblem{Step: s.Key, Part: "message",
				Msg: i18n.F("%s takes no formatted mail, so only the text of the message %s is sent.", i18n.M(st.Def.Title), nameOfMessage(m.Name))})
			continue
		}
		if !takes {
			return note(i18n.F("%s does not take %s: say in the step which of its details the message %s fills in.", i18n.M(st.Def.Title), i18n.V(k), nameOfMessage(m.Name)))
		}
		w := *v.Worded
		w.Secret = b.secrets(*st, v)
		if len(w.Secret) > 0 {
			secret = w.Secret[0]
		}
		v.Worded = &w
		st.Input[k] = v
	}
	if m.Hold {
		st.Holds = m.Name
	}
	if secret != "" && !m.Passwords {
		return note(i18n.F("The message %s would show a password (%s). Give it by phone or in person, or let the system ask for a new one at the first sign-in.",
			nameOfMessage(m.Name), i18n.V(secret)))
	}
	return nil
}

// secrets are the places in the message where a password stands.
func (b *ownBuild) secrets(st Stage, v contract.OwnValue) []string {
	var out []string
	for _, r := range v.Reads() {
		place := strings.Join(r.Path, ".")
		if slices.Contains(out, place) {
			continue
		}
		secret := false
		if r.Path[0] == values.NameAsk {
			i := slices.IndexFunc(b.t.Inputs, func(x contract.OwnInput) bool { return x.Key == r.Path[1] })
			secret = i >= 0 && (b.t.Inputs[i].Type == "password" || secretname.OfSecret(b.t.Inputs[i].Key) || secretname.OfSecret(b.t.Inputs[i].Label))
		} else if sh := st.Place(r.Path); sh != nil {
			secret = secretname.OfSecret(r.Path[len(r.Path)-1]) || sh.secret()
		}
		if secret {
			out = append(out, place)
		}
	}
	return out
}

// secret says the value holds a password or a key, by what it is called or by what its connector says.
func (s *Shape) secret() bool {
	if s.YesNo || s.Fact != nil && s.Mine {
		return false
	}
	last := lastOf(s.Path)
	if m := s.Conn.Module(); m != nil && m.Privacy.Classes[strings.ToLower(last)] == contract.ClassCredential {
		return true
	}
	return slices.ContainsFunc([]string{last, s.Given, s.Column, s.Label.English()}, secretname.OfSecret) || slices.ContainsFunc(s.OneOf, (*Shape).secret)
}

// languageOf is the language the message is sent in to the thing in hand, with the value that says so.
func (sc scope) languageOf(e *Engine, w contract.OwnWorded, s *System) (string, *both, error) {
	parts, err := values.ParseText(w.Language)
	if err != nil || len(parts) != 1 || parts[0].Path == nil {
		return w.Default, nil, nil
	}
	x, rest, err := sc.root(e, parts[0].Path, s)
	if err != nil {
		return "", nil, err
	}
	v, err := one(x, rest, parts[0].Path)
	if err != nil {
		return "", nil, err
	}
	word, _ := values.PlainWord(v.real)
	return contract.LanguageOf(word, slices.Collect(maps.Keys(w.Texts)), w.Default), &v, nil
}

// worded puts together a part of a message, for the detail g of the system s.
func (sc scope) worded(e *Engine, g Given, s *System) (both, error) {
	w := *g.Worded
	lang, by, err := sc.languageOf(e, w, s)
	if err != nil {
		return both{}, err
	}
	var read []both
	if by != nil {
		read = append(read, *by) // which words it gets tells the language
	}
	parts, err := values.ParseTextUpTo(w.Texts[lang], contract.PartLimit(w.Part))
	if err != nil {
		return both{}, err
	}
	looks := sc.p.req.look != nil
	words := make([]string, len(parts))
	var shown []int // the places of passwords
	for i, p := range parts {
		if p.Path == nil {
			continue
		}
		x, rest, err := sc.root(e, p.Path, s)
		if err != nil {
			return both{}, err
		}
		v, err := one(x, rest, p.Path)
		if err != nil {
			return both{}, err
		}
		if s != nil {
			if err := sc.p.may(v, s); err != nil {
				return both{}, err
			}
		}
		word, ok := values.PlainWord(v.real)
		if !ok {
			return both{}, whyNot(i18n.F("%s is not one value, and a text takes one.", i18n.V(preview.Humanize(p.Path[len(p.Path)-1]))))
		}
		if word == "" {
			continue
		}
		read = append(read, v)
		named := slices.Contains(w.Secret, strings.Join(p.Path, "."))
		secret := named || sc.p.showsPassword(word)
		switch {
		case secret && looks && (named || w.Passwords):
			word = Dots
		case secret && !w.Passwords:
			return both{}, whyNot(i18n.F("The message %s would show a password, so it is not sent.", nameOfMessage(w.Name)))
		case secret:
			shown = append(shown, i)
			sc.p.keepSecret(word)
		}
		if w.Part == contract.PartSubject {
			word = strings.Join(strings.Fields(word), " ")
			if secret && !looks {
				sc.p.keepSecret(word)
			}
		}
		words[i] = word
	}
	if w.Part == contract.PartHTML {
		out, err := values.RenderHTML(parts, words)
		if err != nil {
			return both{}, whyNot(i18n.F("The formatted text of the message %s cannot be put together: %s", nameOfMessage(w.Name), i18n.V(err.Error())))
		}
		for _, i := range shown {
			sc.p.keepSecret(values.WrittenHTML(parts, words, i)) // an & in it is written as &amp;
		}
		return sc.result(out, g.Key, read, nil), nil
	}
	var out strings.Builder
	for i, p := range parts {
		out.WriteString(cmp.Or(p.Words, words[i]))
	}
	return sc.result(out.String(), g.Key, read, nil), nil
}

// keepSecret adds a password as a message has it, so that it is taken out of what is shown and kept.
func (p *Plan) keepSecret(word string) {
	if word != "" && !slices.Contains(p.MessagePasswords, word) {
		p.MessagePasswords = append(p.MessagePasswords, word)
	}
}

// showsPassword says the word has a password in it that was given to the task, or to what the thing in
// hand is part of.
func (p *Plan) showsPassword(word string) bool {
	for ; p != nil; p = p.outer() {
		if sends(map[string]any{"": word}, p.passwordValues()) {
			return true
		}
	}
	return false
}

func (p *Plan) outer() *Plan {
	if p.in == nil {
		return nil
	}
	return p.in.outer.p
}

// hidePreviews takes the passwords out of what the plan shows of its changes.
func (p *Plan) hidePreviews() {
	secret := p.passwordValues()
	if len(secret) == 0 {
		return
	}
	for _, s := range p.Systems {
		for _, st := range s.Steps {
			for _, it := range st.Items {
				it.hidePreview(secret)
			}
		}
	}
}

// messageSecrets are the passwords the thing in hand has at the places its messages take them from,
// also when no message was made for it.
func (r *Run) messageSecrets() []string {
	var out []string
	if r.Thing == nil {
		return nil
	}
	for _, s := range r.Plan.Systems {
		for _, g := range s.Given {
			if g.Worded == nil || !g.Worded.Passwords {
				continue
			}
			for _, place := range g.Worded.Secret {
				if path := strings.Split(place, "."); path[0] == values.NameItem {
					for _, v := range bothAt(both{r.Thing.Real, r.Thing.Real}, path[1:]) {
						if word, ok := values.PlainWord(v.real); ok && word != "" {
							out = append(out, word)
						}
					}
				}
			}
		}
	}
	return out
}

// mayHoldPasswords says a step sends a message that may have a password in it.
func mayHoldPasswords(steps []contract.OwnStep) bool {
	return slices.ContainsFunc(steps, func(s contract.OwnStep) bool {
		for _, v := range s.Input {
			if v.Worded != nil && v.Worded.Passwords {
				return true
			}
		}
		return s.Each != nil && mayHoldPasswords(s.Each.Steps)
	})
}

// forgetThings takes the passwords of messages out of what is kept of the things of a block that is over.
func (e *Engine) forgetThings(s *System) {
	if s.Things == nil || s.Things.ID == "" || s.Each == nil || !mayHoldPasswords(s.Each.Steps) {
		return
	}
	all, err := e.cfg.Store.loadIndex(s.Things.ID)
	if err != nil {
		return
	}
	for _, line := range all {
		t, err := e.cfg.Store.loadThing(s.Things.ID, line.N)
		if err != nil {
			continue
		}
		for _, x := range t.Plan.Systems {
			e.forgetThings(x)
		}
		if len(t.Plan.MessagePasswords) > 0 || len(t.messageSecrets()) > 0 {
			t.forgetPasswords()
			if err := e.cfg.Store.saveThing(t, false); err != nil {
				e.cfg.Log.Warn("a password could not be taken out of a run", "err", err)
			}
		}
	}
}

// AllWarnings are what is probably not meant in the task: about its messages and about what it compares.
func (d Def) AllWarnings() []DraftProblem {
	return slices.Concat(d.Warnings, d.ComparisonWarnings())
}
