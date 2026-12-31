// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package contract

import (
	"strings"
	"testing"
)

const watchModule = `{"key":"shop","language":7,"actions":{"orders":{"read_only":true},"ship":{}},
	"index":{"kinds":[{"kind":"order","label":"Orders","action":"orders","rows":"out.orders","fields":{"id":"row.id","title":"row.number"}}]},
	"tasks":[{"key":"ship","title":"Mark orders shipped","steps":[{"key":"s","title":"Ship","action":"ship"}]}],
	"watches":[
	 {"key":"not_shipped","title":"Paid orders not shipped","topic":"orders_not_shipped",
	  "read":{"action":"orders","items":"out.orders.filter(o, o.age_days >= 2)"},
	  "says":"{count} paid orders haven't shipped in 2 days","fix":"ship"},
	 {"key":"paid","title":"Paid orders","topic":"paid_order",
	  "index":{"kind":"order","changes":["added","state_changed"],"if":"item.state == 'processing'"},
	  "says":"{count} new paid orders on {system}"}]}`

func TestParseReadsWatches(t *testing.T) {
	m, err := Parse([]byte(watchModule))
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Watches) != 2 || m.Watch("paid").Index.Kind != "order" {
		t.Fatalf("watches: %+v", m.Watches)
	}
	if need, _ := m.LanguageNeeded(); need != WatchesLanguage {
		t.Fatalf("language needed: %d", need)
	}
	if !strings.Contains(strings.Join(m.Texts(), "|"), "Paid orders not shipped") {
		t.Fatal("watch titles are not among the texts")
	}
}

func TestParseRefusesBadWatches(t *testing.T) {
	for want, from := range map[string]string{
		"only reads":          `"action":"orders","items"`,
		"is not a word":       `"topic":"orders_not_shipped"`,
		"only {count}":        `{count} paid orders haven't`,
		`needs "language": 7`: `"language":7`,
	} {
		to := map[string]string{
			"only reads":          `"action":"ship","items"`,
			"is not a word":       `"topic":"Party time"`,
			"only {count}":        `{total} paid orders haven't`,
			`needs "language": 7`: `"language":6`,
		}[want]
		if _, err := Parse([]byte(strings.Replace(watchModule, from, to, 1))); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestQuietWords(t *testing.T) {
	module := func(quiet string) []byte {
		return []byte(`{"contract":1,"key":"site","name":"Example site","kind":"builtin","version":"1","language":26,
"actions":{"look":{"read_only":true}},
"watches":[{"key":"down","title":"Website down","topic":"site_down","read":{"action":"look","when":"out.found"},
  "says":"Not answering on {system}: {count}","quiet":` + quiet + `}]}`)
	}
	m, err := Parse(module(`{"count":"out.checked","one":"It answers.","many":"All {count} answer."}`))
	if err != nil {
		t.Fatal(err)
	}
	if n, what := m.LanguageNeeded(); n != QuietLanguage {
		t.Fatalf("needs language %d for %s", n, what)
	}
	for name, quiet := range map[string]string{
		"no count":          `{"one":"It answers.","many":"All {count} answer."}`,
		"no words for many": `{"count":"out.checked","one":"It answers."}`,
		"unknown hole":      `{"count":"out.checked","one":"It answers.","many":"All {number} answer."}`,
	} {
		if _, err := Parse(module(quiet)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
