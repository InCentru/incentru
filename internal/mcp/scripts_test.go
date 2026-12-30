// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"fmt"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/scripts"
)

func TestScriptNumbersAreLocalToTheirConnectionsAndNeverAmbiguous(t *testing.T) {
	cfg, _, _, _ := jobConfig(t)
	st := scripts.Store{WrittenStore: cfg.Tasks.Written()}
	save := func(name, value string) {
		p, err := (scripts.Reader{}).Clean(scripts.Source{Name: name, Raw: []byte("password='hiddenMarker'\nprint('" + value + "@example.org')"), KeepOriginal: true})
		if err != nil {
			t.Fatal(err)
		}
		p.Systems = []scripts.System{{Connection: "c1", Name: "site"}}
		if _, err = st.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	save("one.py", "firstMarker")
	save("two.py", "secondMarker")
	job := func(target, tok string) string {
		return fmt.Sprintf(`{"dry_run":true,"job":{"script":"one.py","name":"Post","left_out":["Wait",{"what":"Sign in with [password 1]","why":"The connection does"}],"steps":[{"key":"post","lines":"2","system":%q,"action":"write_post","input":{"title":{"always":%q}}}]}}`, target, tok)
	}
	got := stepSession(t, cfg, initialize,
		call(2, "tasks", `{"script":"one.py"}`),
		call(3, "run_task", job("shop", "[mail 1]")),
		call(4, "run_task", job("site", "[mail 1]")),
		`{"jsonrpc":"2.0","id":5,"method":"prompts/get","params":{"name":"start-from-script","arguments":{"script":"one.py"}}}`,
		call(6, "tasks", `{"script":"two.py"}`),
		call(7, "run_task", job("site", "[mail 1]")),
		call(8, "run_task", job("site", "[password 1]")))
	for id, r := range got {
		if strings.Contains(compactJSON(r), "Marker") {
			t.Errorf("call %v disclosed a value: %v", id, r)
		}
	}
	for id, want := range map[float64]string{2: "[mail 1]", 3: "shop", 5: "Call tasks", 6: "[mail 2]", 7: "two scripts"} {
		if !strings.Contains(compactJSON(got[id]), want) {
			t.Errorf("%v: %v", id, got[id])
		}
	}
	jobs := st.WrittenStore.List()
	if len(jobs) == 1 && (len(jobs[0].Task.LeftOut) != 2 || jobs[0].Task.LeftOut[1].What != "Sign in with password 1") {
		t.Errorf("left out: %v", jobs[0].Task.LeftOut)
	}
	if len(jobs) != 1 || jobs[0].Task.Script == nil || jobs[0].Task.Script.ID == "" || !strings.Contains(compactJSON(jobs[0].Task), "firstMarker") {
		t.Fatalf("jobs %v: %v", jobs, got[4])
	}
}
