// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"encoding/json"
	"strings"
	"testing"
)

// mailTask is a task that sends the message m, with the step's use of it.
func mailTask(message, use, more string) string {
	return `{"version":2,"name":"Tell","systems":{"post":{"integration":"smtp"}},"inputs":[{"key":"who","label":"Who","type":"text"},{"key":"lang","label":"Language","type":"text"}],
 "messages":{"m":` + message + `},"steps":[{"key":"send","system":"post","action":"send","message":` + use + `,"input":{"to":{"ask":"who"},"attachments":{"ask":"lang"}` + more + `}}]}`
}

const plainMessage = `{"name":"Hello","texts":{"en":{"subject":"Hello","text":"Hello {ask.who}"}}}`

func TestMessagesOfATaskAreChecked(t *testing.T) {
	two := `"texts":{"en":{"text":"Hello"},"ro":{"text":"Salut"}}`
	for name, c := range map[string]struct{ file, want string }{
		"right":            {mailTask(plainMessage, `{"use":"m"}`, ""), ""},
		"two languages":    {mailTask(`{"name":"Hello","language":"en",`+two+`}`, `{"use":"m","language":{"ask":"lang"}}`, ""), ""},
		"no such message":  {mailTask(plainMessage, `{"use":"other"}`, ""), `no message "other"`},
		"no main language": {mailTask(`{"name":"Hello",`+two+`}`, `{"use":"m"}`, ""), "which of its languages"},
		"unknown main":     {mailTask(`{"name":"Hello","language":"de",`+two+`}`, `{"use":"m"}`, ""), `no text in "de"`},
		"not a language":   {mailTask(`{"name":"Hello","texts":{"english!":{"text":"Hello"}}}`, `{"use":"m"}`, ""), "not a language"},
		"no text":          {mailTask(`{"name":"Hello","texts":{}}`, `{"use":"m"}`, ""), "at least one language"},
		"unknown value":    {mailTask(`{"name":"Hello","texts":{"en":{"text":"{ask.nobody}"}}}`, `{"use":"m"}`, ""), "nobody"},
		"wait and secret":  {mailTask(`{"name":"Hello","hold":true,"passwords":true,"texts":{"en":{"text":"Hello"}}}`, `{"use":"m"}`, ""), "cannot wait for an OK"},
		"filled in twice":  {mailTask(plainMessage, `{"use":"m"}`, `,"subject":{"always":"Mine"}`), "fills this in already"},
		"long subject":     {mailTask(`{"name":"Hello","texts":{"en":{"subject":"`+strings.Repeat("a", MaxMessageSubject+1)+`","text":"Hello"}}}`, `{"use":"m"}`, ""), "longer than 200"},
		"long text":        {mailTask(`{"name":"Hello","texts":{"en":{"text":"`+strings.Repeat("a", MaxMessageText+1)+`"}}}`, `{"use":"m"}`, ""), "longer than 5000"},
		"long HTML":        {mailTask(`{"name":"Hello","texts":{"en":{"text":"Hi","html":"`+strings.Repeat("a", MaxMessageHTML+1)+`"}}}`, `{"use":"m"}`, ""), "longer than 20000"},
		"worded in a file": {mailTask(plainMessage, `{"use":"m"}`, `,"cc":{"text":"x","worded":{"message":"m","name":"x","part":"text","default":"en","texts":{"en":"x"}}}`), "worded"},
		"version 1":        {strings.Replace(mailTask(plainMessage, `{"use":"m"}`, ""), `"version":2,`, "", 1), "version"},
	} {
		_, err := ParseOwnTask([]byte(c.file))
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: %v, not %q", name, err, c.want)
		}
	}
	many := map[string]json.RawMessage{}
	for _, k := range strings.Split("abcdefghi", "") {
		many[k] = json.RawMessage(plainMessage)
	}
	b, _ := json.Marshal(many)
	file := strings.Replace(mailTask(plainMessage, `{"use":"a"}`, ""), `{"m":`+plainMessage+`}`, string(b), 1)
	if _, err := ParseOwnTask([]byte(file)); err == nil || !strings.Contains(err.Error(), "at most 8 messages") {
		t.Errorf("nine messages: %v", err)
	}
}

func TestATaskWithLongMessagesIsKept(t *testing.T) {
	texts := map[string]OwnWords{}
	for _, lang := range []string{"en", "ro", "de", "fr"} {
		texts[lang] = OwnWords{Text: "Hello", HTML: strings.Repeat("a", MaxMessageHTML)}
	}
	b, _ := json.Marshal(OwnMessage{Name: "Hello", Language: "en", Texts: texts})
	task, err := ParseOwnTask([]byte(mailTask(string(b), `{"use":"m"}`, "")))
	if err != nil {
		t.Fatal(err)
	}
	if b, _ = json.MarshalIndent(task, "", "  "); len(b) < MaxOwnTask {
		t.Fatalf("only %d bytes", len(b))
	}
	if _, err = ParseOwnTask(b); err != nil {
		t.Errorf("read again: %v", err)
	}
}

func TestTheLanguageOfAMessage(t *testing.T) {
	for want, got := range map[string]string{"": "en", "ro": "ro", "RO": "ro", "ro_RO": "ro", " pt ": "pt-BR", "pt-PT": "pt-BR", "xx": "en", "Romanian": "en"} {
		if l := LanguageOf(want, []string{"en", "pt-BR", "ro"}, "en"); l != got {
			t.Errorf("%q gives %q, not %q", want, l, got)
		}
	}
}
