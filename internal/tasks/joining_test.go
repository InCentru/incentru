// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/secrets"
)

// joiningModule is a system that makes accounts, with its key left to fill in.
const joiningModule = `{"contract":1,"key":"KEY","name":"Example KEY","kind":"builtin","version":"1","language":11,"category":"directory",
"actions":{
  "create":{"undo":{"action":"remove","input":{"id":"out.id"}}},
  "remove":{"undo":false},
  "add_member":{"undo":"remove_member"},
  "remove_member":{}
},
"tasks":[{"key":"joining","title":"Make their account","recipe":"someone_joining","sign_in":"'https://KEY.example.org'","steps":[
  {"key":"create","title":"Make the account","action":"create",
   "input":{"name":"input.first_name + ' ' + input.last_name","login":"input.login","email":"input.email","password":"input.password"}},
  {"key":"groups","title":"Add them to the same groups","action":"add_member","each":"input.colleague.groups","optional":true,
   "input":{"group":"item","id":"steps.create.out.id"}},
  {"key":"admin","title":"Give them administrator rights","action":"add_member","each":"input.colleague.admin_groups",
   "optional":true,"off":true,"admin":true,"input":{"group":"item","id":"steps.create.out.id"}}]}]}`

// joiningIndex is Example Org's people in two systems: Omar has administrator rights in both,
// and Mei is only in the directory.
func joiningIndex() *index.Searcher {
	account := func(id, name string, groups ...string) index.Account {
		login := strings.ToLower(strings.ReplaceAll(name, " ", "."))
		return index.Account{ID: id, Name: name, Login: login, Email: login + "@example.org", Groups: groups}
	}
	groups := []index.Group{{ID: "g1", Name: "Engineering"}, {ID: "g2", Name: "Administrators", Admin: true}}
	return index.NewSearcher([]*index.Snapshot{
		{Conn: "c1", ConnName: "directory", Groups: groups, Accounts: []index.Account{
			account("d1", "Omar Haddad", "g1", "g2"), account("d2", "Mei Chen", "g1"), account("d3", "Jonas Berg", "g1")}},
		{Conn: "c2", ConnName: "site", Groups: groups, Accounts: []index.Account{
			account("s1", "Omar Haddad", "g1", "g2"), account("s3", "Ana Popescu")}},
	}, nil)
}

func joiningEngine(t *testing.T, store *Store, made *MadePasswords) (*Engine, *fake) {
	t.Helper()
	e, f := newEngine(t, store)
	var conns []Conn
	for _, c := range [][2]string{{"c1", "directory"}, {"c2", "site"}} {
		m, err := contract.Parse([]byte(strings.ReplaceAll(joiningModule, "KEY", c[1])))
		if err != nil {
			t.Fatal(err)
		}
		conns = append(conns, Conn{Connection: local.Connection{ID: c[0], Name: c[1], Connector: c[1]}, C: fakeConn{m}})
	}
	f.outs = map[string]any{"create": map[string]any{"id": "new1"}}
	s := joiningIndex()
	e.cfg.Conns = func() ([]Conn, error) { return conns, nil }
	e.cfg.Index = func(context.Context) (*index.Searcher, error) { return s, nil }
	e.cfg.Made = made
	return e, f
}

func joiningStore(t *testing.T) (*Store, string, *secrets.Envelope) {
	t.Helper()
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	return NewStore(dir, env), dir, env
}

func newHire(more ...string) Request {
	in := map[string]any{"first_name": "Zoë", "last_name": "Müller-Ruiz"}
	for i := 0; i+1 < len(more); i += 2 {
		in[more[i]] = more[i+1]
	}
	return Request{Inputs: in}
}

const joiningID = "recipe:" + contract.RecipeJoining

func TestSuggestsALoginAndAnAddressNobodyHas(t *testing.T) {
	e, _ := joiningEngine(t, nil, nil)
	ctx := context.Background()
	for _, c := range []struct {
		in                    map[string]any
		login, email, missing string
		taken                 []Taken
	}{
		{in: map[string]any{"first_name": "Zoë", "last_name": "Müller"}, login: "zoe.muller", email: "zoe.muller@example.org"},
		{in: map[string]any{"first_name": "Mei", "last_name": "Chen"}, login: "mei.chen2", email: "mei.chen2@example.org"},
		// The site knows an Ana Popescu the directory does not.
		{in: map[string]any{"first_name": "Ana", "last_name": "Popescu", "login": "ana.popescu", "colleague": "mei.chen"},
			login: "ana.popescu2", email: "ana.popescu2@example.org", missing: "site", taken: []Taken{{"login", "site"}}},
	} {
		s, err := e.Suggest(ctx, joiningID, c.in)
		if err != nil {
			t.Fatal(err)
		}
		if s.Login != c.login || s.Email != c.email || strings.Join(s.Missing, ",") != c.missing || !slices.Equal(s.Taken, c.taken) {
			t.Errorf("%v: %+v", c.in, s)
		}
	}
	if _, err := e.Suggest(ctx, "task:directory:nothing", nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a task that is not there: %v", err)
	}
}

func TestATakenLoginBlocksItsSystemOnly(t *testing.T) {
	e, _ := joiningEngine(t, nil, NewMadePasswords())
	ctx := context.Background()
	req := newHire("login", "ana.popescu", "email", "ana@example.org")
	p, err := e.Plan(ctx, joiningID, req, nil)
	if err != nil {
		t.Fatal(err)
	}
	b := p.Blocked()
	if len(b) != 1 || !strings.Contains(b[0].English(), "ana.popescu is already taken in site") || strings.Contains(b[0].English(), "Ana Popescu") {
		t.Fatalf("blocked: %+v", b)
	}
	if _, err := e.Start(ctx, p.ID, By{}, time.Time{}); !errors.Is(err, ErrBlocked) {
		t.Fatalf("start: %v", err)
	}
	req.Systems = map[string]bool{"site": false}
	if p, err = e.Plan(ctx, joiningID, req, nil); err != nil || len(p.Blocked()) != 0 {
		t.Fatalf("without the site: %v %+v", err, p.Blocked())
	}
	if _, err := e.Plan(ctx, joiningID, newHire("colleague", "nobody.here"), nil); err == nil {
		t.Fatal("a colleague nobody knows was accepted")
	}
}

func stepOf(t *testing.T, p *Plan, id string) *Step {
	t.Helper()
	for _, s := range p.Systems {
		for _, st := range s.Steps {
			if st.ID == id {
				return st
			}
		}
	}
	t.Fatalf("no step %s", id)
	return nil
}

func TestAdministratorRightsAreCopiedOnlyWhenTicked(t *testing.T) {
	e, f := joiningEngine(t, nil, NewMadePasswords())
	ctx := context.Background()
	p, err := e.Plan(ctx, joiningID, newHire("colleague", "omar.haddad"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := stepOf(t, p, "directory/groups").Names; !slices.Equal(n, []string{"Engineering"}) {
		t.Fatalf("groups: %v", n)
	}
	if st := stepOf(t, p, "directory/admin"); st.On || !slices.Equal(st.Left, []string{"Administrators"}) {
		t.Fatalf("administrator rights: %+v", st)
	}
	plain := fmt.Sprint(p.Binding()...)
	r, err := e.Start(ctx, p.ID, By{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if wait(t, e, r.ID); strings.Contains(strings.Join(f.changes(), "\n"), `"group":"g2"`) {
		t.Fatalf("administrator rights copied: %v", f.changes())
	}

	req := newHire("colleague", "omar.haddad")
	req.Steps = map[string]bool{"directory/admin": true}
	if p, err = e.Plan(ctx, joiningID, req, nil); err != nil {
		t.Fatal(err)
	}
	if st := stepOf(t, p, "directory/admin"); !st.On || !slices.Equal(st.Names, []string{"Administrators"}) || len(st.Left) != 0 {
		t.Fatalf("ticked: %+v", st)
	}
	if fmt.Sprint(p.Binding()...) == plain {
		t.Fatal("an approval without administrator rights covers a plan with them")
	}
	if r, err = e.Start(ctx, p.ID, By{}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	wait(t, e, r.ID)
	if n := strings.Count(strings.Join(f.changes(), "\n"), `"group":"g2"`); n != 1 {
		t.Fatalf("administrator groups joined: %d, %v", n, f.changes())
	}
}

func TestAColleagueWithoutAnAccountLeavesTheSystemOut(t *testing.T) {
	e, _ := joiningEngine(t, nil, NewMadePasswords())
	req := newHire("colleague", "mei.chen")
	p, err := e.Plan(context.Background(), joiningID, req, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Systems[0].Off || !p.Systems[1].Off {
		t.Fatalf("systems: %v %v", p.Systems[0].Off, p.Systems[1].Off)
	}
	req.Systems = map[string]bool{"site": true}
	if p, err = e.Plan(context.Background(), joiningID, req, nil); err != nil || p.Systems[1].Off {
		t.Fatalf("asked for: %v", err)
	}
}

// madeIn are the passwords the systems got, in the order of the calls.
func madeIn(f *fake) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.calls {
		if pw, _ := c.input["password"].(string); pw != "" && !c.dry {
			out = append(out, pw)
		}
	}
	return out
}

func TestAMadePasswordIsSeenOnceAndKeptNowhere(t *testing.T) {
	store, dir, env := joiningStore(t)
	made := NewMadePasswords()
	e, f := joiningEngine(t, store, made)
	// A system that says the password back.
	f.outFor = func(action string) any {
		if action != "create" {
			return nil
		}
		return map[string]any{"id": "new1", "echo": f.calls[len(f.calls)-1].input["password"]}
	}
	ctx := context.Background()
	p, err := e.Plan(ctx, joiningID, newHire("colleague", "omar.haddad"), nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err := e.Start(ctx, p.ID, By{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if r = wait(t, e, r.ID); r.State != RunDone || !slices.Equal(r.Made, []string{"directory", "site"}) {
		t.Fatalf("run: %s %v", r.State, r.Made)
	}
	sent := madeIn(f)
	if len(sent) != 2 || sent[0] == sent[1] || len(sent[0]) < 12 || sent[0] == MadeMarker {
		t.Fatalf("each system gets a password of its own: %d", len(sent))
	}
	holdsOne := func(what, s string) {
		t.Helper()
		for _, pw := range sent {
			if strings.Contains(s, pw) {
				t.Fatalf("%s holds a made password", what)
			}
		}
	}
	plan, _ := json.Marshal(p)
	holdsOne("the plan", string(plan))
	run, _ := json.Marshal(r)
	holdsOne("the run", string(run))
	log, _ := json.Marshal(f.entries)
	holdsOne("the activity record", string(log))
	files, _ := filepath.Glob(filepath.Join(dir, Dir, "runs", "*"))
	read := 0
	for _, name := range files {
		if strings.HasSuffix(name, ".lock") {
			continue
		}
		b, _ := os.ReadFile(name)
		_, plain, err := env.Get(strings.TrimSpace(string(b)))
		if err != nil {
			t.Fatal(err)
		}
		holdsOne("the stored run", plain)
		read++
	}
	if read == 0 {
		t.Fatal("no run was stored")
	}

	if s := e.PasswordsState(r); s != MadeReady {
		t.Fatalf("state: %s", s)
	}
	shown, err := e.ShowPasswords(r.ID)
	if err != nil || len(shown) != 2 || shown[0].Password != sent[0] || shown[0].Login != "zoe.muller-ruiz" && shown[0].Login != r.Plan.Person.Login {
		t.Fatalf("shown: %v %d", err, len(shown))
	}
	if again, err := e.ShowPasswords(r.ID); err != nil || len(again) != 0 {
		t.Fatalf("shown twice: %v %d", err, len(again))
	}
	if r, err = e.Get(r.ID); err != nil || e.PasswordsState(r) != MadeShown {
		t.Fatalf("after: %v %s", err, e.PasswordsState(r))
	}

	// An undo needs no password.
	f.calls = nil
	done, r, err := e.Undo(ctx, r.ID, nil, false)
	if err != nil || r.State != RunUndone || slices.ContainsFunc(done, func(u UndoStep) bool { return !u.OK }) {
		t.Fatalf("undo: %v %s %+v", err, r.State, done)
	}
	if n := strings.Count(strings.Join(f.changes(), "\n"), "remove {"); n != 2 {
		t.Fatalf("accounts removed: %d, %v", n, f.changes())
	}
}

func TestAMadePasswordNeverReplacesAnotherInput(t *testing.T) {
	e, f := joiningEngine(t, nil, NewMadePasswords())
	ctx := context.Background()
	p, err := e.Plan(ctx, joiningID, newHire("login", MadeMarker[1:5], "email", MadeMarker[1:5]+"@example.org"), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range p.Systems {
		s.Steps[0].Items[0].Input["name"] = MadeMarker
	}
	r, err := e.Start(ctx, p.ID, By{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if r = wait(t, e, r.ID); r.State != RunDone {
		t.Fatalf("run: %s", r.State)
	}
	created := 0
	for _, c := range f.calls {
		if _, ok := c.input["password"]; !ok || c.dry {
			continue
		}
		created++
		if c.input["name"] != MadeMarker || c.input["password"] == MadeMarker {
			t.Error("a made password stands in another field, or not in its own")
		}
	}
	if created == 0 {
		t.Fatal("no account was made")
	}
}

func TestAnUndoneAccountsPasswordIsForgotten(t *testing.T) {
	store, _, _ := joiningStore(t)
	e, _ := joiningEngine(t, store, NewMadePasswords())
	ctx := context.Background()
	p, err := e.Plan(ctx, joiningID, newHire(), nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err := e.Start(ctx, p.ID, By{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	wait(t, e, r.ID)
	if _, _, err := e.Undo(ctx, r.ID, []string{"site/create"}, false); err != nil {
		t.Fatal(err)
	}
	if shown, err := e.ShowPasswords(r.ID); err != nil || len(shown) != 1 || shown[0].Conn != "directory" {
		t.Fatalf("shown: %v %d", err, len(shown))
	}
}

func TestARunWithPasswordsGoesToTheEngineThatShowsThem(t *testing.T) {
	store, _, _ := joiningStore(t)
	other, of := joiningEngine(t, store, nil)
	app, af := joiningEngine(t, store, NewMadePasswords())
	ctx := context.Background()
	p, err := other.Plan(ctx, joiningID, newHire(), nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err := other.Start(ctx, p.ID, By{}, time.Time{})
	if err != nil || r.State != RunScheduled {
		t.Fatalf("start: %v %s", err, r.State)
	}
	if err := other.Due(ctx); err != nil || len(of.changes()) != 0 {
		t.Fatalf("run where nobody sees the passwords: %v %v", err, of.changes())
	}
	if err := app.Due(ctx); err != nil {
		t.Fatal(err)
	}
	if r = wait(t, app, r.ID); r.State != RunDone || app.PasswordsState(r) != MadeReady || len(madeIn(af)) != 2 {
		t.Fatalf("in the app: %s %s", r.State, app.PasswordsState(r))
	}

	// Nobody opened the app: the accounts are made all the same, and their passwords are gone.
	if p, err = other.Plan(ctx, joiningID, newHire("login", "zoe", "email", "zoe@example.org"), nil); err != nil {
		t.Fatal(err)
	}
	if r, err = other.Start(ctx, p.ID, By{}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	of.mu.Lock()
	of.now = of.now.Add(leaveMade + time.Minute)
	of.mu.Unlock()
	if err := other.Due(ctx); err != nil {
		t.Fatal(err)
	}
	if r = wait(t, other, r.ID); r.State != RunDone || other.PasswordsState(r) != MadeGone {
		t.Fatalf("without the app: %s %s", r.State, other.PasswordsState(r))
	}
	if shown, err := other.ShowPasswords(r.ID); err != nil || len(shown) != 0 {
		t.Fatalf("shown: %v %d", err, len(shown))
	}
}

func TestAFirstDayRunsTheTaskOnThatMorning(t *testing.T) {
	store, _, _ := joiningStore(t)
	e, f := joiningEngine(t, store, NewMadePasswords())
	ctx := context.Background()
	p, err := e.Plan(ctx, joiningID, newHire("start", "2026-03-09"), nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err := e.Start(ctx, p.ID, By{}, time.Time{})
	want := time.Date(2026, 3, 9, startHour, 0, 0, 0, time.UTC)
	if err != nil || r.State != RunScheduled || !r.At.Equal(want) || !p.At.Equal(want) {
		t.Fatalf("start: %v %s %s", err, r.State, r.At)
	}
	if m := p.AtMsg(); m == nil || m.English() != "Runs on 2026-03-09 07:00" {
		t.Fatalf("what an approval says about the day: %v", m)
	}
	if shown, err := e.ShowPasswords(r.ID); err != nil || len(shown) != 0 {
		t.Fatalf("before it ran: %v %d", err, len(shown))
	}
	f.mu.Lock()
	f.now = want.Add(time.Minute)
	f.mu.Unlock()
	if err := e.Due(ctx); err != nil {
		t.Fatal(err)
	}
	if r = wait(t, e, r.ID); r.State != RunDone || len(madeIn(f)) != 2 {
		t.Fatalf("on the day: %s", r.State)
	}
	// A day that has passed is now.
	if p, err = e.Plan(ctx, joiningID, newHire("start", "2026-03-02"), nil); err != nil || !p.At.IsZero() {
		t.Fatalf("a past day: %v %s", err, p.At)
	}
	if _, err = e.Plan(ctx, joiningID, newHire("start", "soon"), nil); err == nil {
		t.Fatal("a day that is no date was accepted")
	}
}

// joiningPart is an engine with one system, chat, whose part of the task has the steps, and whose
// accounts are those given.
func joiningPart(t *testing.T, steps string, accounts ...index.Account) (*Engine, *fake) {
	t.Helper()
	e, f := joiningEngine(t, nil, NewMadePasswords())
	m, err := contract.Parse([]byte(`{"contract":1,"key":"chat","name":"Example Chat","kind":"builtin","version":"1","language":11,
"actions":{"find":{"read_only":true},"create":{"undo":{"action":"remove","input":{"id":"out.id"}}},"remove":{"undo":false},
  "add_member":{"undo":"remove_member"},"remove_member":{}},
"tasks":[{"key":"joining","title":"Add them","recipe":"someone_joining","sign_in":"'https://chat.example.org'","steps":[` + steps + `]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	conns := []Conn{{Connection: local.Connection{ID: "c1", Name: "chat", Connector: "chat"}, C: fakeConn{m}}}
	s := index.NewSearcher([]*index.Snapshot{{Conn: "c1", ConnName: "chat", Accounts: accounts}}, nil)
	e.cfg.Conns = func() ([]Conn, error) { return conns, nil }
	e.cfg.Index = func(context.Context) (*index.Searcher, error) { return s, nil }
	return e, f
}

func TestOnlyWhatAPartGivesTheSystemCanBeTaken(t *testing.T) {
	const (
		channels = `{"key":"find","title":"Look for them","action":"find","input":{"email":"input.email","login":"input.login"}},
  {"key":"channels","title":"Add them to the channels","action":"add_member","input":{"id":"steps.find.out.id"}}`
		invite  = `{"key":"create","title":"Invite them","action":"create","input":{"email":"input.email"}}`
		account = `{"key":"create","title":"Make the account","action":"create","input":{"email":"input.email","login":"input.login"}}`
	)
	person := index.Account{ID: "u1", Name: "Zoë Müller", Login: "zoe", Email: "zoe@example.org"}
	sameLogin := index.Account{ID: "u2", Name: "Zoe Berg", Login: "zoe", Email: "z.berg@example.org"}
	for _, c := range []struct {
		name, steps string
		has         index.Account
		taken       []Taken
	}{
		{"channels for a person who is there", channels, person, nil},
		{"an invitation, with the login in use", invite, sameLogin, nil},
		{"an invitation, with the address in use", invite, person, []Taken{{"email", "chat"}}},
		{"an account, with the login in use", account, sameLogin, []Taken{{"login", "chat"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, _ := joiningPart(t, c.steps, c.has)
			req := newHire("login", "zoe", "email", "zoe@example.org")
			p, err := e.Plan(context.Background(), joiningID, req, nil)
			if err != nil {
				t.Fatal(err)
			}
			if blocked := len(p.Blocked()) > 0; blocked != (len(c.taken) > 0) {
				t.Errorf("blocked: %v", p.Blocked())
			}
			s, err := e.Suggest(context.Background(), joiningID, req.Inputs)
			if err != nil || !slices.Equal(s.Taken, c.taken) {
				t.Errorf("taken: %v %+v", err, s)
			}
		})
	}
}

func TestALoginIsTheAddressOnlyWherePeopleSignInWithTheirs(t *testing.T) {
	const account = `{"key":"create","title":"Make the account","action":"create","input":{"email":"input.email","login":"input.login"}}`
	for login, want := range map[string]string{"@ada:example.org": "zoe", "ada@example.org": "zoe.muller@example.org"} {
		e, _ := joiningPart(t, account, index.Account{ID: "u1", Name: "Ada Berg", Login: login})
		p, err := e.Plan(context.Background(), joiningID, newHire("login", "zoe", "email", "zoe.muller@example.org"), nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := p.Systems[0].Steps[0].Items[0].Input["login"]; got != want {
			t.Errorf("where people sign in as %s: %v, not %s", login, got, want)
		}
	}
}

func TestNoPasswordIsKeptForSomeoneWhoCannotSignIn(t *testing.T) {
	const account = `{"key":"create","title":"Add the person","action":"create","input":{"login":"input.login","password":"input.password"}}`
	for _, can := range []bool{true, false} {
		e, f := joiningPart(t, account)
		f.outs["create"] = map[string]any{"id": "new1", "can_sign_in": can}
		p, err := e.Plan(context.Background(), joiningID, newHire("login", "zoe", "email", "zoe@example.org"), nil)
		if err != nil {
			t.Fatal(err)
		}
		r, err := e.Start(context.Background(), p.ID, By{}, time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		if r = wait(t, e, r.ID); r.State != RunDone || len(madeIn(f)) != 1 {
			t.Fatalf("run: %s, %d passwords sent", r.State, len(madeIn(f)))
		}
		state := map[bool]string{true: MadeReady}[can]
		if got := e.PasswordsState(r); got != state || r.Plan.Systems[0].CannotSignIn() == can {
			t.Errorf("can sign in %v: passwords %q, cannot sign in %v", can, got, r.Plan.Systems[0].CannotSignIn())
		}
		if shown, err := e.ShowPasswords(r.ID); err != nil || (len(shown) == 1) != can {
			t.Errorf("can sign in %v: %v, %d passwords shown", can, err, len(shown))
		}
	}
}
