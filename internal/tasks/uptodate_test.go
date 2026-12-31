// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
)

// uptodateModule lists people with a department and a job title it can change, and groups. TEAM is
// how it changes a person's groups.
const uptodateModule = `{"contract":1,"key":"KEY","name":"Example KEY","kind":"builtin","version":"1","language":30,"category":"directory",
"actions":{"list":{"read_only":true},"add_member":{"undo":"remove_member"},"remove_member":{"undo":"add_member"},
  "change":{"undo":"restore","input_schema":{"type":"object","properties":{"id":{"type":"string"},"department":{"type":"string"},"title":{"type":"string"},"empty":{"type":"array"}}}},
  "restore":{}},
"index":{"kinds":[
  {"kind":"person","label":"People","action":"list","rows":"out.rows","fields":{"id":"row.id","title":"row.name","email":"row.mail"},
   "facts":[{"label":"Department","detail":"department","value":"row.department",
     "set":{"action":"change","input":{"id":"id","department":"value","empty":"value == '' ? ['department'] : []"}}},
    {"label":"Job title","detail":"job_title","value":"row.title","set":{"action":"change","input":{"id":"id","title":"value"}}},
    {"label":"Manager","detail":"manager","value":"row.manager"}]},
  {"kind":"group","label":"Groups","action":"list","rows":"out.groups","fields":{"id":"row.id","title":"row.name","members":"row.members"}}]},
"tasks":[TEAM]}`

const (
	teamByList = `{"key":"changing","title":"Change their groups","recipe":"changing_team","steps":[
  {"key":"leave","title":"Leave","action":"remove_member","each":"input.person.old_groups","optional":true,"input":{"group":"item","id":"input.person.id"}},
  {"key":"join","title":"Join","action":"add_member","each":"input.person.new_groups","optional":true,"input":{"group":"item","id":"input.person.id"}},
  {"key":"join_admin","title":"Join administrators","action":"add_member","each":"input.person.new_admin_groups",
   "optional":true,"off":true,"admin":true,"input":{"group":"item","id":"input.person.id"}}]}`
	teamByColleague = `{"key":"changing","title":"Change their groups","recipe":"changing_team","steps":[
  {"key":"theirs","title":"Theirs","action":"list","input":{"id":"input.colleague.id"}},
  {"key":"join","title":"Join","action":"add_member","each":"steps.theirs.out.groups","optional":true,"input":{"group":"item","id":"input.person.id"}}]}`
	teamOneByOne = `{"key":"change_groups","title":"Change someone's groups","inputs":[{"key":"person","label":"Whose","type":"person","required":true},
    {"key":"add_to","label":"Add them to","type":"group"},{"key":"remove_from","label":"Remove them from","type":"group"}],"steps":[
  {"key":"add","title":"Add","action":"add_member","when":"input.add_to.id != ''","input":{"group":"input.add_to.id","id":"input.person.id"}},
  {"key":"remove","title":"Remove","action":"remove_member","input":{"group":"input.remove_from.id","id":"input.person.id"}}]}`
)

// uptodateSnaps are a directory and an office suite. In the suite, Felix has another department, is
// not in Sales, and is in Marketing and has no job title.
func uptodateSnaps() []*index.Snapshot {
	at := time.Date(2026, 3, 2, 8, 30, 0, 0, time.UTC)
	entries := []index.SnapshotEntry{{Kind: index.KindPerson, Label: "People"}, {Kind: index.KindGroup, Label: "Groups"}}
	who := func(id, name, department, title string) index.Account {
		a := index.Account{ID: id, Name: name, Email: strings.ToLower(strings.ReplaceAll(name, " ", ".")) + "@example.org"}
		for _, f := range [][2]string{{"Department", department}, {"Job title", title}} {
			if f[1] == "" {
				a.Empty = append(a.Empty, f[0])
			} else {
				a.Facts = append(a.Facts, index.Fact{Label: f[0], Value: f[1]})
			}
		}
		return a
	}
	return []*index.Snapshot{
		{Conn: "c1", ConnName: "directory", At: at, LastFull: at, Entries: entries,
			Groups: []index.Group{{ID: "d-sales", Name: "Sales", Members: []string{"d1", "d2"}}, {ID: "d-mkt", Name: "Marketing", Members: []string{"d2"}},
				{ID: "d-adm", Name: "Administrators", Members: []string{"d1"}}},
			Accounts: []index.Account{who("d1", "Felix Novak", "Sales", "Account manager"), who("d2", "Mei Chen", "Sales", "Designer")}},
		{Conn: "c2", ConnName: "suite", At: at, LastFull: at, Entries: entries,
			Groups: []index.Group{{ID: "s-sales", Name: "Sales", Members: []string{"s2"}}, {ID: "s-mkt", Name: "Marketing", Members: []string{"s1", "s2"}},
				{ID: "s-adm", Name: "Administrators", Members: []string{"s2"}}},
			Accounts: []index.Account{who("s1", "Felix Novak", "Marketing", "Account manager"), who("s2", "Mei Chen", "Sales", "Designer")}},
	}
}

func uptodateEngine(t *testing.T, team string, snaps []*index.Snapshot) (*Engine, *fake) {
	t.Helper()
	e, f := newEngine(t, nil)
	var conns []Conn
	for i, name := range []string{"directory", "suite"} {
		m, err := contract.Parse([]byte(strings.NewReplacer("KEY", name, "TEAM", team).Replace(uptodateModule)))
		if err != nil {
			t.Fatal(err)
		}
		conns = append(conns, Conn{Connection: local.Connection{ID: snaps[i].Conn, Name: name, Connector: name}, C: fakeConn{m}})
	}
	e.cfg.Conns = func() ([]Conn, error) { return conns, nil }
	e.cfg.Index = func(context.Context) (*index.Searcher, error) { return index.NewSearcher(snaps, nil), nil }
	return e, f
}

func felix(more map[string]any) Request {
	in := map[string]any{"person": "felix.novak@example.org", "right": "directory"}
	for k, v := range more {
		in[k] = v
	}
	return Request{Inputs: in}
}

// planned says which steps of the plan are on and which are off, with what they send.
func planned(t *testing.T, p *Plan) (on, off []string) {
	t.Helper()
	for _, s := range p.Systems {
		if s.LeftOut != nil {
			on = append(on, s.Conn+": "+s.LeftOut.English())
		}
		for _, st := range s.Steps {
			if !st.On {
				off = append(off, s.Conn+"/"+st.Says.English())
				continue
			}
			for _, it := range st.Items {
				raw, _ := json.Marshal(it.Input)
				on = append(on, s.Conn+"/"+st.Action+string(raw))
			}
		}
	}
	return on, off
}

func TestUpToDateChangesOnlyWhatDiffersAndLeavesTheRestOff(t *testing.T) {
	for name, team := range map[string]string{"their task for a change of team": teamByList,
		"one group at a time": teamByColleague + "," + teamOneByOne} {
		t.Run(name, func(t *testing.T) {
			e, f := uptodateEngine(t, team, uptodateSnaps())
			p, err := e.Plan(context.Background(), UpToDate, felix(nil), nil)
			if err != nil {
				t.Fatal(err)
			}
			on, off := planned(t, p)
			if want := []string{`suite/change{"department":"Sales","empty":[],"id":"s1"}`, `suite/add_member{"group":"s-sales","id":"s1"}`}; !slices.Equal(on, want) {
				t.Errorf("on: %q\nwant %q", on, want)
			}
			if want := []string{"suite/Give them administrator rights: Administrators", "suite/Take them out of: Marketing"}; !slices.Equal(off, want) {
				t.Errorf("off: %q\nwant %q", off, want)
			}
			r, err := e.Start(context.Background(), p.ID, By{Tool: "incentru"}, time.Time{})
			if err != nil {
				t.Fatal(err)
			}
			if r = wait(t, e, r.ID); r.Failed() || r.State != RunDone {
				t.Fatalf("the run is %s", r.State)
			}
			if _, _, err := e.Undo(context.Background(), r.ID, nil, false); err != nil {
				t.Fatal(err)
			}
			if r = wait(t, e, r.ID); !slices.ContainsFunc(f.entries, func(x activity.Entry) bool { return x.Action == "remove_member" }) {
				t.Errorf("undoing it did not take them out of the group again: %+v", f.entries)
			}
		})
	}
}

func TestUpToDateOnlyTheDetailsAskedFor(t *testing.T) {
	for _, c := range []struct {
		details []any
		want    string
	}{
		{[]any{"department"}, `suite/change{"department":"Sales","empty":[],"id":"s1"}`},
		{[]any{"Sales"}, `suite/add_member{"group":"s-sales","id":"s1"}`},
		{[]any{"Marketing"}, `suite/remove_member{"group":"s-mkt","id":"s1"}`},
		{[]any{"job_title"}, "suite: Nothing differs there that directory is sure of."},
	} {
		e, _ := uptodateEngine(t, teamByList, uptodateSnaps())
		p, err := e.Plan(context.Background(), UpToDate, felix(map[string]any{"details": c.details}), nil)
		if err != nil {
			t.Fatal(err)
		}
		if on, off := planned(t, p); !slices.Equal(on, []string{c.want}) || len(off) > 0 {
			t.Errorf("%v: on %q, off %q", c.details, on, off)
		}
	}
}

func TestUpToDateNeverWritesWhatIsNotKnown(t *testing.T) {
	snaps := uptodateSnaps()
	snaps[0].Accounts[0].Facts, snaps[0].Accounts[0].Empty = nil, []string{"Job title"} // the department was not read
	snaps[0].Entries[1].Unread = "refused"
	e, _ := uptodateEngine(t, teamByList, snaps)
	p, err := e.Plan(context.Background(), UpToDate, felix(nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	on, off := planned(t, p)
	if len(on) > 0 || !slices.Contains(off, "suite/Empty “Job title”") || slices.ContainsFunc(off, func(s string) bool { return strings.Contains(s, "Department") }) {
		t.Errorf("on %q, off %q", on, off)
	}
}

func TestUpToDateRefusesWhenItCannotTellWho(t *testing.T) {
	two := uptodateSnaps()
	two[1].Accounts = append(two[1].Accounts, index.Account{ID: "s9", Name: "Felix Novak", Email: "felix.novak@example.org"})
	for name, c := range map[string]struct {
		snaps []*index.Snapshot
		in    map[string]any
		want  string
	}{
		"nobody":                  {uptodateSnaps(), map[string]any{"person": "ana@example.org"}, "matches"},
		"a person and a thing":    {uptodateSnaps(), map[string]any{"ref": "x"}, "Choose one"},
		"no such system":          {uptodateSnaps(), map[string]any{"right": "shop"}, "right"},
		"two accounts, one right": {two, map[string]any{"right": "suite"}, "two accounts"},
	} {
		e, _ := uptodateEngine(t, teamByList, c.snaps)
		_, err := e.Plan(context.Background(), UpToDate, felix(c.in), nil)
		var in *InputError
		if !errors.As(err, &in) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	e, _ := uptodateEngine(t, teamByList, two)
	p, err := e.Plan(context.Background(), UpToDate, felix(nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	if on, _ := planned(t, p); len(on) != 1 || !strings.Contains(on[0], "two accounts") {
		t.Errorf("a system with two accounts of the person: %q", on)
	}
}

// What a system says when it is asked counts, not what its list said, and an OK is only for that.
func TestUpToDateComparesWhatTheSystemsHaveNow(t *testing.T) {
	e, _ := uptodateEngine(t, teamByList, uptodateSnaps())
	was, err := e.Plan(context.Background(), UpToDate, felix(nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	now := "Support"
	e.cfg.Again = func(_ context.Context, conn string, s index.Side) (index.Side, error) {
		if s.Account == nil {
			return s, nil
		}
		a := *s.Account
		if conn == "c1" {
			a.Facts = []index.Fact{{Label: "Department", Value: now}, a.Facts[1]}
		}
		s.Account = &a
		return s, nil
	}
	p, err := e.Plan(context.Background(), UpToDate, felix(nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	if on, _ := planned(t, p); len(on) != 2 || !strings.Contains(on[0], `"Support"`) {
		t.Errorf("planned %q", on)
	}
	if was.Bound() == p.Bound() {
		t.Error("an OK for the old value would count for the new one")
	}
	now = "Marketing"
	if p, err = e.Plan(context.Background(), UpToDate, felix(nil), nil); err != nil {
		t.Fatal(err)
	}
	if on, _ := planned(t, p); len(on) != 1 {
		t.Errorf("the department is the same now, and still: %q", on)
	}
}

func TestUpToDateKeepsToTheSystemThatIsRight(t *testing.T) {
	snaps := uptodateSnaps()
	at := snaps[0].At
	snaps = append(snaps, &index.Snapshot{Conn: "c0", ConnName: "chat", At: at, LastFull: at, Entries: snaps[0].Entries,
		Groups: []index.Group{{ID: "c-sales", Name: "Sales"}}})
	e, _ := uptodateEngine(t, teamByList, snaps)
	// The group of the system that is right has another name now, so it is not the same group any more.
	e.cfg.Again = func(_ context.Context, conn string, s index.Side) (index.Side, error) {
		if conn == "c2" && s.Group != nil {
			g := *s.Group
			g.Name = "Partners"
			s.Group = &g
		}
		return s, nil
	}
	_, err := e.Plan(context.Background(), UpToDate, Request{Inputs: map[string]any{"ref": index.ThingRef("c1", index.KindGroup, "d-sales"), "right": "suite"}}, nil)
	var bad *InputError
	if !errors.As(err, &bad) || bad.Input != "right" {
		t.Errorf("got %v", err)
	}
}

func TestUpToDateSaysWhatToKnowFirst(t *testing.T) {
	snaps := uptodateSnaps()
	from := "HR"
	snaps[1].Accounts[0].SyncedFrom = &from
	snaps[0].At = snaps[0].At.Add(-3 * time.Hour)
	e, _ := uptodateEngine(t, teamByList, snaps)
	p, err := e.Plan(context.Background(), UpToDate, felix(nil), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range p.Systems[0].Steps {
		for _, it := range st.Items {
			var says string
			for _, w := range it.Warnings {
				says += w.English() + "\n"
			}
			if !strings.Contains(says, "suite gets these details from HR by its own sync") || !strings.Contains(says, "What directory has comes from its list, which incentru read on 2026-03-02 05:30") {
				t.Errorf("%s: %s", it.ID, says)
			}
		}
	}
}

func TestUpToDateLeavesOutWhatMayNotBeUsed(t *testing.T) {
	e, _ := uptodateEngine(t, teamByList, uptodateSnaps())
	req := felix(nil)
	req.May = func(_ *index.Comparer, _ *index.Comparison, l *index.Line, _ *index.LineValue, _ string) bool {
		return l.IsGroup()
	}
	p, err := e.Plan(context.Background(), UpToDate, req, nil)
	if err != nil {
		t.Fatal(err)
	}
	if on, _ := planned(t, p); len(on) != 1 || !strings.Contains(on[0], "add_member") {
		t.Errorf("planned %q", on)
	}
}
