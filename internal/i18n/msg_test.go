// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package i18n

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMsgIsShownInEachLanguage(t *testing.T) {
	once.Do(func() {})
	catalogs = map[string]map[string]entry{"ro": {"%s in %s": {text: "%s în %s"}, "nothing": {text: "nimic"}}}
	m := F("%s in %s", F("%s: %s", M("Suspend"), V("Ada Example")), V("Example Directory"))
	if got := m.English(); got != "Suspend: Ada Example in Example Directory" {
		t.Fatalf("English: %q", got)
	}
	module := func(s string) string { return map[string]string{"Suspend": "Suspendă"}[s] }
	if got := m.In("ro", module); got != "Suspendă: Ada Example în Example Directory" {
		t.Fatalf("Romanian: %q", got)
	}
	if got := F("nothing").In("ro", nil); got != "nimic" {
		t.Fatalf("a text without holes: %q", got)
	}
	up := m.Map(strings.ToUpper)
	if got := up.English(); got != "SUSPEND: ADA EXAMPLE in EXAMPLE DIRECTORY" {
		t.Fatalf("Map changes the formats or misses a text: %q", got)
	}
	b, _ := json.Marshal(m)
	var back Msg
	if err := json.Unmarshal(b, &back); err != nil || back.In("ro", module) != m.In("ro", module) {
		t.Fatalf("read back: %s %v", b, err)
	}
	if got := P(1, "%d change", "%d changes").English(); got != "1 change" {
		t.Fatalf("one thing: %q", got)
	}
	if got := P(3, "%d change", "%d changes").Map(strings.ToUpper).English(); got != "3 changes" {
		t.Fatalf("Map loses the count: %q", got)
	}
	if !V("x").Plain() || F("nothing").Plain() || M("x").Plain() {
		t.Fatal("Plain")
	}
}
