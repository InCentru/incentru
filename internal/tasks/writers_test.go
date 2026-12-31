// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/local"
)

// writersEngine has a task that sets what groups are about from a list, and runs at night.
func writersEngine(t *testing.T, w *teams) (*Engine, *[]Scheduled) {
	t.Helper()
	e, _, _ := w.with(t, rowsStep+","+forEach("groups", "rows", "rows", findTeam+","+makeTeam+","+editTeam))
	text := strings.NewReplacer("PEOPLE_WITH_FACTS", strings.Replace(peopleOut, `"login":{"type":"string"}`,
		`"login":{"type":"string"},"active":{"type":["boolean","null"],"x-fact":"facts"}`, 1), "PEOPLE", peopleOut,
		`"language":24,`, `"language":30,"category":"directory","index":{"kinds":[{"kind":"group","label":"Groups","action":"rows","rows":"out.rows",
		"fields":{"id":"row.name","title":"row.name"},
		"facts":[{"label":"About","detail":"about","value":"row.about","set":{"action":"change","input":{"id":"id","about":"value"}}}]}]},`).Replace(teamsModule)
	m, err := contract.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	e.cfg.Conns = func() ([]Conn, error) {
		return []Conn{{Connection: local.Connection{ID: "c1", Name: "dir", Connector: "teams"}, C: teamsConn{fakeConn{m}}}}, nil
	}
	on := &[]Scheduled{{Name: "Groups like the HR list", Task: PrefixOwn + "x", Next: time.Date(2026, 3, 3, 2, 0, 0, 0, time.UTC)}}
	e.cfg.Scheduled = func() ([]Scheduled, error) { return *on, nil }
	return e, on
}

func TestAScheduledTaskThatSetsTheSameIsNamed(t *testing.T) {
	w := newTeams(row("Sales", "Sells"), row("Support", "Helps"), row("Finance", "Counts"))
	w.groups["a1"] = &team{name: "Support", about: "old"}
	w.groups["a2"] = &team{name: "Finance", about: "Counts"}
	w.groups["a3"] = &team{name: "Legal", about: "Law"}
	e, on := writersEngine(t, w)
	ctx := context.Background()
	says := func(id string) string {
		var out []string
		for _, m := range e.Writers(ctx, "").Of("c1", "change", map[string]any{"id": id, "about": "x"}) {
			out = append(out, m.English())
		}
		return strings.Join(out, "\n")
	}

	const may = "The scheduled task “Groups like the HR list” may set this too: About. If it does, it comes back on 2026-03-03 02:00."
	if got := says("a1"); got != may {
		t.Errorf("before it ever ran: %q", got)
	}
	r := startPlan(t, e, planOwnTask(t, e, "x", Request{}))
	(*on)[0].Runs = []string{r.ID}
	const sets = "The task “Groups like the HR list” sets this from a list: About. Change it there, or it comes back on 2026-03-03 02:00."
	if got := says("a1"); got != sets {
		t.Errorf("a group it changed: %q", got)
	}
	if got := says("a2"); got != sets {
		t.Errorf("a group that was already so: %q", got)
	}
	if got := says("a3"); got != "" {
		t.Errorf("a group that is not in the list: %q", got)
	}
	for id, g := range w.groups {
		if g.name == "Sales" && says(id) != may {
			t.Errorf("a group it made: %q", says(id))
		}
	}
	if got := e.Writers(ctx, "").Of("c1", "join", map[string]any{"id": "a1", "who": "x"}); len(got) > 0 {
		t.Errorf("another action: %v", got)
	}
	if got := e.Writers(ctx, PrefixOwn+"x").Detail("c1", "a1", "About"); len(got) > 0 {
		t.Errorf("the task itself: %v", got)
	}
	(*on)[0].Task = PrefixOwn + "y"
	if p := e.lastWrote((*on)[0], nil); p != nil {
		t.Errorf("a run of another task tells what this one wrote: %+v", p)
	}
	(*on)[0].Task = PrefixOwn + "x"
	(*on)[0].Since = true
	if got := says("a3"); got != may {
		t.Errorf("it ran again since: %q", got)
	}
	*on = nil // turned off
	if got := says("a1"); got != "" {
		t.Errorf("turned off: %q", got)
	}
}
