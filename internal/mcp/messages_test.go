// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"strings"
	"testing"
)

// messageJob writes to each user of the list with the message.
func messageJob(more, text string) string {
	return job2(each2(`{"key":"post","system":"site","action":"write_post","message":{"use":"hello","text":"title"}}`, ""),
		`,"messages":{"hello":{"name":"Hello"`+more+`,"texts":{"en":{"text":"`+text+`"}}}}`)
}

func TestAJobSendsAMessageAndSeesNoHiddenValueInIt(t *testing.T) {
	cfg, st, j, _ := jobConfig(t)
	job := messageJob("", "Hello {item.username}")
	got := stepSession(t, cfg, initialize, call(2, "run_task", strings.Replace(job, `{"job"`, `{"dry_run":true,"job"`, 1)),
		call(3, "run_task", job), decide(t, st, true), call(4, "run_task", job))
	if n := len(j.changes()); n != 3 || !strings.Contains(strings.Join(j.changes(), " "), "Hello janedoe") {
		t.Fatalf("%d sent: %q\n%s", n, j.changes(), compactJSON(got[4]["result"]))
	}
	for id := range got {
		if text := compactJSON(got[id]["result"]); strings.Contains(text, "janedoe") || strings.Contains(text, "maria.pop") {
			t.Errorf("answer %v holds a hidden value: %s", id, text)
		}
	}
}

func TestAnAIToolCannotLetAPasswordIntoAMessage(t *testing.T) {
	cfg, _, j, _ := jobConfig(t)
	got := stepSession(t, cfg, initialize, call(2, "run_task", messageJob(`,"passwords":true`, "Hello {item.user_id}")))
	if text := compactJSON(got[2]["result"]); !strings.Contains(text, "only the user can let a message hold a password") {
		t.Errorf("%s", text)
	}
	if len(j.calls) != 0 {
		t.Errorf("it ran %q", j.calls)
	}
}

func TestAnAIToolIsToldThatMessagesWait(t *testing.T) {
	cfg, st, j, _ := jobConfig(t)
	job := messageJob(`,"hold":true`, "Hello {item.username}")
	got := stepSession(t, cfg, initialize, call(2, "run_task", job), decide(t, st, true), call(3, "run_task", job))
	text, isErr := resultText(t, got[3])
	if isErr || !strings.Contains(text, "3 not sent yet: only the user can send them") || strings.Contains(text, "janedoe") || len(j.changes()) != 0 {
		t.Errorf("%s\n%q", text, j.changes())
	}
}
