// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/InCentru/incentru/internal/values"
)

// OwnMessage is a message the steps of a task send: its words, in one language or several, with values
// in them as in a text (OwnValue.Text).
type OwnMessage struct {
	Name string `json:"name"`
	// Hold says each one waits until a person sends it. The rest of the run goes on.
	Hold bool `json:"hold,omitempty"`
	// Passwords says a person chose that this message may hold a password.
	Passwords bool `json:"passwords,omitempty"`
	// Language is the one of Texts that is used when the step names none, or one that is not there. It
	// can be left out when there is only one.
	Language string `json:"language,omitempty"`
	// Texts are the words by language, such as "en" or "pt-BR".
	Texts map[string]OwnWords `json:"texts"`
}

// OwnWords are the words of a message in one language.
type OwnWords struct {
	Subject string `json:"subject,omitempty"`
	Text    string `json:"text"`
	// HTML is the same as a formatted mail. A value in it is always written as text.
	HTML string `json:"html,omitempty"`
}

// OwnUse is the message a step sends.
type OwnUse struct {
	// Use is the key of the message.
	Use string `json:"use"`
	// Language is where the language comes from: an answer, a field of the thing in hand or something an
	// earlier step found.
	Language *OwnValue `json:"language,omitempty"`
	// Subject, Text and HTML are the details of the step that the parts of the message fill in, when they
	// are not called subject, body and body_html.
	Subject string `json:"subject,omitempty"`
	Text    string `json:"text,omitempty"`
	HTML    string `json:"html,omitempty"`
}

// OwnWorded is a part of a message as a detail of the step that sends it. WithMessages makes it; a
// task's file cannot have it.
type OwnWorded struct {
	Message string `json:"message"`
	// Name is what the person calls the message, and Part the part of it.
	Name string `json:"name"`
	Part string `json:"part"`
	// Default is the language used when there is no other, Texts the words by language, and Language the
	// text that gives the language, or "".
	Default  string            `json:"default"`
	Texts    map[string]string `json:"texts"`
	Language string            `json:"language,omitempty"`
	// Passwords says the message may hold a password.
	Passwords bool `json:"passwords,omitempty"`
	// Secret are the places of the passwords in it, written as in a text. They are worked out on the
	// computer the task runs on.
	Secret []string `json:"secret,omitempty"`
}

// The parts of a message.
const (
	PartSubject = "subject"
	PartText    = "text"
	PartHTML    = "html"
)

// Limits on the messages of a task.
const (
	MaxOwnMessages    = 8
	MaxOwnLanguages   = 6
	MaxMessageSubject = 200
	MaxMessageText    = 5000
	MaxMessageHTML    = 20_000
)

var ownLanguage = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8}){0,2}$`)

// PartOf is a part of the words, by its name.
func (w OwnWords) PartOf(part string) string {
	switch part {
	case PartSubject:
		return w.Subject
	case PartHTML:
		return w.HTML
	}
	return w.Text
}

// PartLimit is the most characters of a part of a message.
func PartLimit(part string) int {
	switch part {
	case PartSubject:
		return MaxMessageSubject
	case PartHTML:
		return MaxMessageHTML
	}
	return MaxMessageText
}

// Main is the language of the message that is used when a step names no other.
func (m OwnMessage) Main() string {
	if m.Language == "" && len(m.Texts) > 0 {
		return ownKeys(m.Texts)[0]
	}
	return m.Language
}

// Reads are the values the message has in it, in any of its languages.
func (m OwnMessage) Reads() []values.Named {
	var parts []values.TextPart
	for _, lang := range ownKeys(m.Texts) {
		for _, part := range []string{PartSubject, PartText, PartHTML} {
			x, _ := values.ParseTextUpTo(m.Texts[lang].PartOf(part), PartLimit(part))
			parts = append(parts, x...)
		}
	}
	return values.TextReads(parts)
}

// LanguageOf is the one of languages that is meant by want: the same, or one of the same language as
// spoken elsewhere, or main.
func LanguageOf(want string, languages []string, main string) string {
	want = strings.ReplaceAll(strings.TrimSpace(want), "_", "-")
	if want == "" {
		return main
	}
	base := func(s string) string { s, _, _ = strings.Cut(s, "-"); return s }
	languages = slices.Sorted(slices.Values(languages))
	for _, same := range []func(lang string) bool{
		func(lang string) bool { return strings.EqualFold(lang, want) },
		func(lang string) bool { return strings.EqualFold(lang, base(want)) },
		func(lang string) bool { return strings.EqualFold(base(lang), base(want)) },
	} {
		if i := slices.IndexFunc(languages, same); i >= 0 {
			return languages[i]
		}
	}
	return main
}

// reads are the values the detail is worked out from.
func (w OwnWorded) reads() []values.Named {
	parts, _ := values.ParseText(w.Language)
	for _, lang := range ownKeys(w.Texts) {
		x, _ := values.ParseTextUpTo(w.Texts[lang], PartLimit(w.Part))
		parts = append(parts, x...)
	}
	return values.TextReads(parts)
}

// Fills are the details of the step that the message fills in, by the part each takes.
func (u OwnUse) Fills(m OwnMessage) map[string]string {
	name := func(own, usual string) string {
		if own != "" {
			return own
		}
		return usual
	}
	out := map[string]string{}
	for _, lang := range ownKeys(m.Texts) {
		if m.Texts[lang].Subject != "" {
			out[PartSubject] = name(u.Subject, "subject")
		}
		if m.Texts[lang].HTML != "" {
			out[PartHTML] = name(u.HTML, "body_html")
		}
	}
	out[PartText] = name(u.Text, "body")
	return out
}

// languageText is the language as a text with the value in it.
func (u OwnUse) languageText() string {
	switch v := u.Language; {
	case v == nil:
	case v.Ask != "":
		return "{" + values.NameAsk + "." + v.Ask + "}"
	case v.Item != "":
		return "{" + values.NameItem + "." + v.Item + "}"
	case v.From != nil:
		return "{" + values.NameSteps + "." + v.From.Step + "." + v.From.Value + "}"
	}
	return ""
}

// Details are the parts of the message as details of a step that uses it.
func (u OwnUse) Details(m OwnMessage) map[string]OwnValue {
	out := map[string]OwnValue{}
	for part, key := range u.Fills(m) {
		w := &OwnWorded{Message: u.Use, Name: m.Name, Part: part, Default: m.Main(), Texts: map[string]string{}, Language: u.languageText(), Passwords: m.Passwords}
		for lang, words := range m.Texts {
			w.Texts[lang] = words.PartOf(part)
		}
		text := w.Texts[w.Default]
		for _, lang := range ownKeys(w.Texts) {
			if text == "" {
				text = w.Texts[lang] // the usual language can be without this part
			}
		}
		out[key] = OwnValue{Text: text, Worded: w}
	}
	return out
}

// WithMessages is the task with the messages its steps send filled in as details of the steps.
func (t OwnTask) WithMessages() OwnTask {
	if len(t.Messages) == 0 {
		return t
	}
	out, _ := t.EditSteps(func(s *OwnStep) error {
		if s.Message == nil {
			return nil
		}
		m, ok := t.Messages[s.Message.Use]
		if !ok {
			return nil
		}
		s.Input = maps.Clone(s.Input)
		if s.Input == nil {
			s.Input = map[string]OwnValue{}
		}
		maps.Copy(s.Input, s.Message.Details(m))
		return nil
	})
	return out
}

// Held is the message of the step that waits for a person's OK, when it has one.
func (t OwnTask) Held(s OwnStep) (OwnMessage, bool) {
	if s.Message == nil {
		return OwnMessage{}, false
	}
	m := t.Messages[s.Message.Use]
	return m, m.Hold
}

// UnusedMessages are the keys of the messages no step sends.
func (t OwnTask) UnusedMessages() []string {
	used := map[string]bool{}
	t.Walk(func(s OwnStep, _ int) {
		if s.Message != nil {
			used[s.Message.Use] = true
		}
	})
	return slices.DeleteFunc(ownKeys(t.Messages), func(k string) bool { return used[k] })
}

// CheckOwnMessage says what is wrong with a message, as far as it alone tells.
func CheckOwnMessage(m OwnMessage) error {
	if err := ownText("the name", m.Name, MaxOwnName, true, false); err != nil {
		return err
	}
	switch {
	case len(m.Texts) == 0:
		return errors.New("a message has a text in at least one language")
	case len(m.Texts) > MaxOwnLanguages:
		return fmt.Errorf("a message has at most %d languages", MaxOwnLanguages)
	case m.Language == "" && len(m.Texts) > 1:
		return errors.New("language: say which of its languages is used when there is no other")
	case m.Hold && m.Passwords:
		return errors.New("a message with a password cannot wait for an OK: the password would be kept until then")
	}
	if _, ok := m.Texts[m.Main()]; !ok {
		return fmt.Errorf("language: the message has no text in %q", m.Language)
	}
	subjects, had := 0, map[string]bool{}
	for _, lang := range ownKeys(m.Texts) {
		if !ownLanguage.MatchString(lang) {
			return fmt.Errorf("%q is not a language: write it like en or pt-BR", lang)
		}
		if low := strings.ToLower(lang); had[low] {
			return fmt.Errorf("the language %q is there twice", lang)
		} else {
			had[low] = true
		}
		words := m.Texts[lang]
		if words.Subject != "" {
			subjects++
		}
		for _, part := range []string{PartSubject, PartText, PartHTML} {
			if err := checkMessageWords(part, words.PartOf(part)); err != nil {
				return fmt.Errorf("%s: %w", lang, err)
			}
		}
	}
	if subjects > 0 && subjects < len(m.Texts) {
		return errors.New("the message has a subject in some of its languages only")
	}
	return nil
}

func checkMessageWords(part, text string) error {
	where := map[string]string{PartSubject: "the subject", PartText: "the text", PartHTML: "the HTML"}[part]
	if err := ownText(where, text, PartLimit(part), part == PartText, part != PartSubject); err != nil {
		return err
	}
	parts, err := values.ParseTextUpTo(text, PartLimit(part))
	if err != nil {
		return fmt.Errorf("%s: %w", where, err)
	}
	if part == PartHTML {
		words := make([]string, len(parts))
		for i := range words {
			words[i] = "x"
		}
		if _, err := values.RenderHTML(parts, words); err != nil {
			return fmt.Errorf("%s: %w", where, err)
		}
	}
	return nil
}

// checkMessages checks the messages of the task, each alone.
func checkMessages(t OwnTask) (key string, err error) {
	if len(t.Messages) > MaxOwnMessages {
		return "", fmt.Errorf("a task has at most %d messages", MaxOwnMessages)
	}
	for _, k := range ownKeys(t.Messages) {
		if err := checkMessageKey(k, t.Messages[k]); err != nil {
			return k, err
		}
	}
	return "", nil
}

func checkMessageKey(k string, m OwnMessage) error {
	if !ownKey.MatchString(k) {
		return errors.New("a key is lower-case letters, digits and _, starting with a letter")
	}
	return CheckOwnMessage(m)
}

// message checks the message the step s sends, before its words are details of the step.
func (o ownSight) message(s OwnStep) error {
	u := s.Message
	if u == nil {
		return nil
	}
	m, ok := o.t.Messages[u.Use]
	switch {
	case !ok:
		return fmt.Errorf("the task has no message %q", u.Use)
	case m.Hold && s.Action == "":
		return errors.New("a message that waits for an OK is for a step that runs a single action")
	}
	had := map[string]bool{}
	for _, part := range []string{PartSubject, PartText, PartHTML} {
		key, ok := u.Fills(m)[part]
		if !ok {
			continue
		}
		if err := ownText("a detail's key", key, 128, true, false); err != nil {
			return err
		}
		if had[key] {
			return fmt.Errorf("two parts of the message fill in %q", key)
		}
		had[key] = true
	}
	if v := u.Language; v != nil {
		if u.languageText() == "" || v.From != nil && v.From.Take != "" {
			return errors.New("language is one of ask, item and from, without take")
		}
		if err := o.value(*v); err != nil {
			return fmt.Errorf("language: %w", err)
		}
	}
	return nil
}

// worded checks a detail that is a part of a message.
func (o ownSight) worded(w OwnWorded) error {
	for _, r := range w.reads() {
		if r.Path[0] == values.NameAsk && o.depth == 0 && o.inputs[r.Path[1]].Type == "password" {
			continue // whether the message may hold it is a person's choice: OwnMessage.Passwords
		}
		if err := o.reads([]values.Named{r}); err != nil {
			return fmt.Errorf("the message %q: %w", w.Name, err)
		}
	}
	return nil
}

// checkOwnWorded refuses what WithMessages fills in, when it is in the task itself, and a detail that a
// message fills in too.
func checkOwnWorded(t OwnTask, wrong func(step, part string, err error) error) error {
	own := func(v OwnValue) error {
		if v.Worded != nil {
			return errors.New("worded cannot be given: name the message in the step")
		}
		return nil
	}
	var first error
	say := func(step, part string, err error) {
		if err = wrong(step, part, err); err != nil && first == nil {
			first = err
		}
	}
	t.Walk(func(s OwnStep, _ int) {
		fills := map[string]string{}
		if s.Message != nil {
			for _, key := range s.Message.Fills(t.Messages[s.Message.Use]) {
				fills[key] = s.Message.Use
			}
			if s.Message.Language != nil {
				say(s.Key, "message", own(*s.Message.Language))
			}
		}
		for _, k := range ownKeys(s.Input) {
			say(s.Key, "input."+k, own(s.Input[k]))
			if fills[k] != "" {
				say(s.Key, "input."+k, fmt.Errorf("%s: the message %q fills this in already", k, fills[k]))
			}
		}
	})
	for _, tb := range t.Tables {
		if tb.From != nil {
			for _, k := range ownKeys(tb.From.Input) {
				say(tb.Key, "input."+k, own(tb.From.Input[k]))
			}
		}
	}
	if t.Result != nil {
		for i, c := range t.Result.Columns {
			say("", fmt.Sprintf("result.%d", i), own(c.Value))
		}
	}
	return first
}
