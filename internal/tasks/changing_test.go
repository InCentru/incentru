// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

const changingModule = `{"contract":1,"key":"KEY","name":"Example KEY","kind":"builtin","version":"1","language":15,"category":"directory",
"actions":{"add_member":{"undo":"remove_member"},"remove_member":{"undo":"add_member"}},
"tasks":[{"key":"changing","title":"Change their groups","recipe":"changing_team","steps":[
  {"key":"leave","title":"Leave","action":"remove_member","each":"input.person.old_groups","optional":true,
   "input":{"group":"item","id":"input.person.id"}},
  {"key":"leave_admin","title":"Leave administrators","action":"remove_member","each":"input.person.old_admin_groups",
   "optional":true,"after_failure":true,"input":{"group":"item","id":"input.person.id"}},
  {"key":"join","title":"Join","action":"add_member","each":"input.person.new_groups",
   "optional":true,"after_failure":true,"input":{"group":"item","id":"input.person.id"}},
  {"key":"join_admin","title":"Join administrators","action":"add_member","each":"input.person.new_admin_groups",
   "optional":true,"off":true,"admin":true,"after_failure":true,"input":{"group":"item","id":"input.person.id"}}]}]}`

const changingID = PrefixRecipe + contract.RecipeChanging

// changingSnaps are Example Org's directory and site. In the directory, Amara (sales) and Omar
// (engineering) are both in Everyone and in the administrators of the wiki; each also has
// administrator rights the other lacks. On the site both are in one group each.
func changingSnaps() []*index.Snapshot {
	account := func(id, name string, groups ...string) index.Account {
		login := strings.ToLower(strings.ReplaceAll(name, " ", "."))
		return index.Account{ID: id, Name: name, Login: login, Email: login + "@example.org", Groups: groups}
	}
	at := time.Date(2026, 3, 2, 8, 0, 0, 0, time.UTC)
	entries := func() []index.SnapshotEntry {
		return []index.SnapshotEntry{{Kind: index.KindPerson, Label: "People"}, {Kind: index.KindGroup, Label: "Groups"}}
	}
	return []*index.Snapshot{
		{Conn: "c1", ConnName: "directory", At: at, LastFull: at, Entries: entries(),
			Groups: []index.Group{{ID: "all", Name: "Everyone"}, {ID: "sales", Name: "Sales"}, {ID: "eng", Name: "Engineering"},
				{ID: "wiki", Name: "Wiki keepers", Admin: true}, {ID: "crm", Name: "CRM keepers", Admin: true}, {ID: "root", Name: "Administrators"}},
			Accounts: []index.Account{account("d1", "Amara Okafor", "all", "sales", "wiki", "crm"),
				account("d2", "Omar Haddad", "all", "eng", "wiki", "root"), account("d3", "Priya Nair", "all", "sales")}},
		{Conn: "c2", ConnName: "site", At: at, LastFull: at, Entries: entries(),
			Groups:   []index.Group{{ID: "sales", Name: "Sales"}, {ID: "eng", Name: "Engineering"}},
			Accounts: []index.Account{account("s1", "Amara Okafor", "sales"), account("s2", "Omar Haddad", "eng"), account("s3", "Jonas Berg")}},
	}
}

func changingEngine(t *testing.T, change func([]*index.Snapshot)) (*Engine, *fake) {
	t.Helper()
	e, f := newEngine(t, nil)
	var conns []Conn
	for _, c := range [][2]string{{"c1", "directory"}, {"c2", "site"}} {
		m, err := contract.Parse([]byte(strings.ReplaceAll(changingModule, "KEY", c[1])))
		if err != nil {
			t.Fatal(err)
		}
		conns = append(conns, Conn{Connection: local.Connection{ID: c[0], Name: c[1], Connector: c[1]}, C: fakeConn{m}})
	}
	snaps := changingSnaps()
	if change != nil {
		change(snaps)
	}
	s := index.NewSearcher(snaps, nil)
	e.cfg.Conns = func() ([]Conn, error) { return conns, nil }
	e.cfg.Index = func(context.Context) (*index.Searcher, error) { return s, nil }
	return e, f
}

func moves(person, colleague string) Request {
	return Request{Inputs: map[string]any{"person": person, "colleague": colleague}}
}

// groupsOf are the groups each step of the system changes, or the ones it names as left out.
func groupsOf(s *System) string {
	var out []string
	for _, st := range s.Steps {
		names := st.Left
		for _, it := range st.Items {
			names = append(names, fmt.Sprint(it.Item))
		}
		out = append(out, st.Key+":"+strings.Join(names, ","))
	}
	return strings.Join(out, " ")
}

func TestChangingTeamComparesTheGroupsOfTwoPeople(t *testing.T) {
	e, f := changingEngine(t, nil)
	ctx := context.Background()
	p, err := e.Plan(ctx, changingID, moves("amara.okafor", "omar.haddad"), nil)
	if err != nil {
		t.Fatal(err)
	}
	// The wiki's administrators, which both are in, stay.
	if got := groupsOf(p.Systems[0]); got != "leave:sales leave_admin:crm join:eng join_admin:Administrators" {
		t.Fatalf("directory: %s", got)
	}
	if got := groupsOf(p.Systems[1]); got != "leave:sales leave_admin: join:eng join_admin:" {
		t.Fatalf("site: %s", got)
	}
	if st := stepOf(t, p, "site/leave_admin"); !st.Skipped {
		t.Fatalf("a step with no group to change is not skipped: %+v", st)
	}
	crm, sales := stepOf(t, p, "directory/leave_admin").Items[0], stepOf(t, p, "directory/leave").Items[0]
	if len(crm.Warnings) != 1 || !strings.Contains(crm.Warnings[0].English(), "only member") || len(sales.Warnings) != 0 {
		t.Fatalf("warnings: %v %v", crm.Warnings, sales.Warnings)
	}

	req := moves("amara.okafor", "omar.haddad")
	req.Steps = map[string]bool{"directory/join_admin": true, "directory/leave_admin": false}
	if p, err = e.Plan(ctx, changingID, req, nil); err != nil {
		t.Fatal(err)
	}
	r := startPlan(t, e, p)
	want := []string{`remove_member {"group":"sales","id":"d1"}`, `add_member {"group":"eng","id":"d1"}`, `add_member {"group":"root","id":"d1"}`,
		`remove_member {"group":"sales","id":"s1"}`, `add_member {"group":"eng","id":"s1"}`}
	got := f.changes()
	slices.Sort(got)
	slices.Sort(want)
	if r.State != RunDone || !slices.Equal(got, want) {
		t.Fatalf("run: %s %v", r.State, got)
	}

	f.calls = nil
	if _, r, err = e.Undo(ctx, r.ID, nil, false); err != nil || r.State != RunUndone {
		t.Fatalf("undo: %v %s", err, r.State)
	}
	want = []string{`add_member {"group":"sales","id":"d1"}`, `remove_member {"group":"eng","id":"d1"}`, `remove_member {"group":"root","id":"d1"}`,
		`add_member {"group":"sales","id":"s1"}`, `remove_member {"group":"eng","id":"s1"}`}
	got = f.changes()
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("undone: %v", got)
	}
}

func TestChangingTeamLeavesOutASystemItCannotCompare(t *testing.T) {
	for name, c := range map[string]struct {
		change            func(site *index.Snapshot)
		person, colleague string
		why               string
	}{
		"the colleague is not there":   {person: "amara.okafor", colleague: "priya.nair", why: "Priya Nair has no account in site. Check there yourself whether Amara Okafor still needs theirs."},
		"the person is not there":      {person: "priya.nair", colleague: "omar.haddad", why: "Priya Nair has no account in site."},
		"the colleague is turned off":  {change: func(s *index.Snapshot) { s.Accounts[1].Off = true }, why: "Omar Haddad’s account in site is turned off"},
		"the list was cut":             {change: func(s *index.Snapshot) { s.Partial = true }, why: "does not have the whole list"},
		"the list was never read":      {change: func(s *index.Snapshot) { s.LastFull = time.Time{} }, why: "does not have the whole list"},
		"the groups were refused":      {change: func(s *index.Snapshot) { s.Entries[1].Unread = "permission_denied" }, why: "does not have the whole list"},
		"some members were not read":   {change: func(s *index.Snapshot) { s.MembersUnread = true }, why: "does not have the whole list"},
		"the people were refused":      {change: func(s *index.Snapshot) { s.Entries[0].Unread = "permission_denied" }, why: "does not have the whole list"},
		"there is no list":             {change: func(s *index.Snapshot) { s.Conn, s.ConnName = "c9", "elsewhere" }, why: "does not have the whole list"},
		"more groups than a step does": {change: manyGroups, why: "More than 200 groups would change in site"},
	} {
		t.Run(name, func(t *testing.T) {
			e, _ := changingEngine(t, func(s []*index.Snapshot) {
				if c.change != nil {
					c.change(s[1])
				}
			})
			if c.person == "" {
				c.person, c.colleague = "amara.okafor", "omar.haddad"
			}
			req := moves(c.person, c.colleague)
			req.Systems = map[string]bool{"site": true} // ticking it does not bring it back
			p, err := e.Plan(context.Background(), changingID, req, nil)
			if err != nil {
				t.Fatal(err)
			}
			site := p.Systems[1]
			if site.LeftOut == nil || !strings.Contains(site.LeftOut.English(), c.why) {
				t.Fatalf("left out: %v", site.LeftOut)
			}
			for _, st := range site.Steps {
				if len(st.Items) > 0 {
					t.Fatalf("%s still changes %d groups", st.ID, len(st.Items))
				}
			}
			if p.Systems[0].LeftOut != nil {
				t.Fatalf("the directory: %v", p.Systems[0].LeftOut)
			}
		})
	}
}

func manyGroups(s *index.Snapshot) {
	for i := range contract.MaxStepItems + 1 {
		id := fmt.Sprintf("g%d", i)
		s.Groups = append(s.Groups, index.Group{ID: id, Name: id})
		s.Accounts[0].Groups = append(s.Accounts[0].Groups, id)
	}
}

func TestChangingTeamNeedsAColleague(t *testing.T) {
	e, _ := changingEngine(t, nil)
	for colleague, why := range map[string]string{
		"":                         "Fill in Same access as",
		"nobody.here":              "Nobody in your systems matches",
		"amara.okafor@example.org": "Choose a colleague, not the person",
	} {
		_, err := e.Plan(context.Background(), changingID, moves("amara.okafor", colleague), nil)
		var bad *InputError
		if !errors.As(err, &bad) || bad.Input != "colleague" || !strings.Contains(bad.Error(), why) {
			t.Errorf("%q: %v", colleague, err)
		}
	}
}

func TestChangingTeamStillJoinsWhenAGroupCannotBeLeft(t *testing.T) {
	e, f := changingEngine(t, nil)
	run := e.cfg.Run
	e.cfg.Run = func(ctx context.Context, task *agentv2.Task) (*agentv2.Result, string) {
		var in map[string]any
		_ = json.Unmarshal(task.GetInvoke().GetInputJson(), &in)
		if !task.GetDryRun() && task.GetInvoke().GetAction() == "remove_member" && in["group"] == "sales" {
			return &agentv2.Result{Outcome: &agentv2.Result_Failed{Failed: &agentv2.Failed{Error: &agentv2.TaskError{Message: "refused"}}}}, ""
		}
		return run(ctx, task)
	}
	p, err := e.Plan(context.Background(), changingID, moves("amara.okafor", "omar.haddad"), nil)
	if err != nil {
		t.Fatal(err)
	}
	r := startPlan(t, e, p)
	got := strings.Join(f.changes(), "\n")
	if r.State != RunFailed || !strings.Contains(got, `add_member {"group":"eng","id":"d1"}`) || !strings.Contains(got, `remove_member {"group":"crm","id":"d1"}`) {
		t.Fatalf("run: %s\n%s", r.State, got)
	}
}

func TestChangingTeamInASavedTaskChangesTheSameGroups(t *testing.T) {
	e, _ := changingEngine(t, nil)
	e.cfg.Own = NewOwnStore(t.TempDir(), nil)
	saveOwn(t, e, "move", `{"name":"Move someone","systems":{"directory":{"integration":"directory"}},
"inputs":[{"key":"who","label":"Who?","type":"person"},{"key":"like","label":"Like whom?","type":"person"}],
"steps":[{"key":"m","recipe":"changing_team","systems":["directory"],"input":{"person":{"ask":"who"},"colleague":{"ask":"like"}}}]}`)
	p := planOwnTask(t, e, "move", Request{Inputs: map[string]any{"who": "amara.okafor", "like": "omar.haddad"}})
	if got := groupsOf(p.Systems[0]); got != "leave:sales leave_admin:crm join:eng join_admin:Administrators" {
		t.Fatalf("groups: %s", got)
	}
}
