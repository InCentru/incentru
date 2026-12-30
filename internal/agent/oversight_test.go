// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/identity"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/oversight"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	revealed "github.com/InCentru/incentru/internal/reveal"
	"github.com/InCentru/incentru/internal/roster"
	"github.com/InCentru/incentru/internal/rundata"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/sessions"
)

// watched is Priya's computer in an organisation whose administrators are Ana (1) and Tom (2). The
// organisation's side of the stream is out.
type watched struct {
	*Agent
	t        *testing.T
	dir      string
	env      *secrets.Envelope
	out      chan *agentv2.AgentMessage
	ana, tom administrator
	admins   []*agentv2.SignedStatement // the versions of the administrators' list
	sent     []*agentv2.AgentMessage    // everything the node ever sent
	number   int
}

const orgMaterial = "test-org-key-material"

func newWatched(t *testing.T, cfg Config) *watched {
	t.Helper()
	w := &watched{t: t, dir: stateDir(t), ana: newAdministrator(t, "1"), tom: newAdministrator(t, "2")}
	first := adminList(t, 1, nil, w.ana, w.ana)
	w.admins = []*agentv2.SignedStatement{first, adminList(t, 2, first.Statement, w.ana, w.ana, w.tom)}
	id, err := identity.Open(w.dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := id.Save(identity.State{AgentID: "agt_1", OrgID: "7"}); err != nil {
		t.Fatal(err)
	}
	store, err := local.Open(w.dir)
	if err != nil {
		t.Fatal(err)
	}
	if w.env, err = store.Key(); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(local.Data{Connections: []local.Connection{
		{ID: "hr", Name: "Example HR", Connector: "http"}, {ID: "diary", Name: "Home Diary", Connector: "ldap"}}}); err != nil {
		t.Fatal(err)
	}
	if err := local.SaveImports(w.dir, local.Imports{Version: 1, OrgID: "7", Done: map[string]local.ImportOutcome{"hr": {ConnectionID: "c1"}}}); err != nil {
		t.Fatal(err)
	}
	cfg.StateDir, cfg.Local, cfg.LocalStore = w.dir, w.env, store
	cfg.Admins = roster.File{Pin: fp(first.Statement)}
	w.start(cfg)
	return w
}

// start starts the node, also again on what it kept.
func (w *watched) start(cfg Config) {
	w.t.Helper()
	w.Agent, _ = newAgent(w.t, "agt_1", cfg)
	w.out = make(chan *agentv2.AgentMessage, 100)
	w.Agent.out = w.out
	w.onWelcome(&agentv2.Welcome{MayHoldOrgKey: true})
	if err := w.setOrgKey(orgMaterial); err != nil {
		w.t.Fatal(err)
	}
	w.state.OrgID = "7"
	w.onAdminKeys(&agentv2.AdminKeys{Versions: w.admins})
	w.drain()
}

func (w *watched) drain() (records []*agentv2.SessionRecord) {
	for {
		select {
		case m := <-w.out:
			w.sent = append(w.sent, m)
			if r := m.GetSessionRecord(); r != nil {
				records = append(records, r)
			}
		default:
			return records
		}
	}
}

// tick is the node's tick at now, with force as after a Welcome.
func (w *watched) tick(now time.Time, force bool) []*agentv2.SessionRecord {
	w.maybeSendSessionRecords(now, force)
	return w.drain()
}

const covering = `,"on":true,"reason":"We check how AI tools are used.","keep_days":30,"covers":["g"],"groups":[{"id":"g","name":"Support"}],` +
	`"people":[{"id":"5","name":"Priya Nair","groups":["g"],"nodes":["agt_1"]},{"id":"2","name":"Tom Ellis"},{"id":"1","name":"Ana Pop"}],"look":[{"person":"2"}]`

func (w *watched) setting(more string) *agentv2.OversightStatus {
	w.t.Helper()
	w.number++
	st := fmt.Appendf(nil, `{"v":1,"org":"7","org_name":"Example Org","number":%d,"created_at":"2026-12-29T09:00:00Z"%s}`, w.number, more)
	w.onOversight(&agentv2.Oversight{Document: &agentv2.SignedStatement{Statement: st,
		Signatures: []*agentv2.StatementSignature{w.ana.sign(w.t, roster.OversightContext, st)}}})
	w.drain()
	return w.OversightStatus()
}

// session is a session of an AI tool that got the notice in force, if there is one.
func (w *watched) session(steps ...sessions.Step) *sessions.Writer {
	w.t.Helper()

	rv, err := revealed.New(w.dir, w.env, 24*time.Hour, nil)
	if err != nil {
		w.t.Fatal(err)
	}
	rec, err := sessions.New(w.dir, w.env, rv.ID(), nil)
	if err != nil {
		w.t.Fatal(err)
	}
	start := sessions.Start{Tool: "Example AI", Person: "5"}
	if terms, ok := oversight.NewSource(w.dir).Here(); ok {
		start.Told = &sessions.Told{Person: terms.Person, Terms: terms.Digest, At: time.Now().UTC()}
	}
	rec.Begin(start)
	if err := rec.Purpose("Fix the account of Ada Example, ada@example.com", "Fix the account of [name 1] in Home Diary"); err != nil {
		w.t.Fatal(err)
	}
	if _, err := rv.Add(revealed.Line{Kind: "read", Tool: "find", Connection: "Example HR", OK: true, Input: `{"email":"[email 1]"}`,
		Output: "[name 1] [phone 1] [secret 1]", Values: hidden}); err != nil {
		w.t.Fatal(err)
	}
	for _, s := range steps {
		if _, err := rec.Step(s); err != nil {
			w.t.Fatal(err)
		}
	}
	return rec
}

var hidden = map[string]any{"[name 1]": "Ada Example", "[email 1]": "ada@example.com", "[phone 1]": "+44 20 7946 0123", "[secret 1]": "hunter2-Passw0rd"}

func usual() []sessions.Step {
	return []sessions.Step{
		{What: sessions.Searched, System: "Example HR", Integration: "http", Action: "find", Title: "Find people", About: []string{"[email 1]", "[name 1]"},
			From: map[string][]string{"[email 1]": {"hr"}, "[name 1]": {"hr"}}, Fields: []string{"email"}, Hidden: 4},
		{What: sessions.Changed, System: "Home Diary", Integration: "ldap", Action: "add_page", Title: "Add a page", Does: "add", About: []string{"[phone 1]"},
			From: map[string][]string{"[phone 1]": {"hr"}}},
	}
}

// open opens a record as the organisation does.
func (w *watched) open(r *agentv2.SessionRecord) (string, sessions.Out) {
	w.t.Helper()
	k, err := rundata.NewKey(orgMaterial)
	if err != nil {
		w.t.Fatal(err)
	}
	plain, err := rundata.OpenAs(k, "incentru-session:v1:"+r.GetSealed().GetKeyId()+":7:"+r.GetPerson()+":"+r.GetSessionId(), r.GetSealed())
	if err != nil {
		w.t.Fatal(err)
	}
	var out sessions.Out
	if err := json.Unmarshal(plain, &out); err != nil {
		w.t.Fatal(err)
	}
	return string(plain), out
}

// holdsNone fails when text holds one of the values, as it is, in base64 or escaped.
func holdsNone(t *testing.T, what, text string, values ...string) {
	t.Helper()
	low := strings.ToLower(text)
	for _, v := range values {
		var escaped strings.Builder
		for _, r := range v {
			fmt.Fprintf(&escaped, `\u%04x`, r)
		}
		forms := []string{v, escaped.String()}
		for shift := range 3 { // the three ways base64 can cut it
			b := base64.StdEncoding.EncodeToString(append(make([]byte, shift), v...))
			forms = append(forms, strings.TrimRight(b, "=")[(shift*8+5)/6:len(v)*8/6])
		}
		for i, f := range forms {
			hay := text
			if i < 2 {
				f, hay = strings.ToLower(f), low
			}
			if strings.Contains(hay, f) {
				t.Errorf("%s holds %q (form %d)", what, v, i)
			}
		}
	}
}

func TestNothingHiddenLeavesWithARecord(t *testing.T) {
	w := newWatched(t, Config{})
	st := w.setting(covering)
	if st.GetNumber() != 1 || st.GetPerson() != "5" || st.GetSinceUnixMs() == 0 || st.GetProblem() != "" {
		t.Fatalf("status %v", st)
	}
	rec := w.session(usual()...)
	now := time.Now()
	if got := w.tick(now, false); len(got) != 0 {
		t.Fatal("sent while the session goes on")
	}
	got := w.tick(now.Add(sessionQuiet+time.Second), false)
	if len(got) != 1 {
		t.Fatalf("sent %d records", len(got))
	}
	r := got[0]
	if r.GetSessionId() != rec.ID() || r.GetPerson() != "5" || r.GetSettingNumber() != 1 || r.GetRevision() != 1 || r.GetEnded() {
		t.Errorf("record %v", r)
	}
	plain, out := w.open(r)
	values := []string{"diary", "add_page", "[phone 1]"}
	for _, v := range hidden {
		values = append(values, v.(string))
	}
	holdsNone(t, "the opened record", plain, values...)
	for _, m := range w.sent {
		raw, err := proto.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		// On the wire not even the tool, the purpose or a system is in clear.
		holdsNone(t, "a message", string(raw), append(values, "Example AI", "Fix the account", "Example HR", "Find people", "[name 1]")...)
	}
	if len(out.Steps) != 2 || out.Steps[0].System != "Example HR" || !out.Steps[1].Untold || out.Purposes[0].Text != "Fix the account of [name 1] in [system]" {
		t.Errorf("the record says %s", plain)
	}
	// A record says whose and which session it is: under another person or session it doesn't open.
	k, _ := rundata.NewKey(orgMaterial)
	if _, err := rundata.OpenAs(k, sessionContext(r.GetSealed().GetKeyId(), "7", "6", r.GetSessionId()), r.GetSealed()); err == nil {
		t.Error("the record opens as somebody else's")
	}
}

func TestNothingLeavesUnlessItIsCollected(t *testing.T) {
	far := time.Now().Add(time.Hour)
	none := func(what string, w *watched) {
		t.Helper()
		w.session(usual()...)
		for _, force := range []bool{false, true} {
			if got := w.tick(far, force); len(got) != 0 {
				t.Errorf("%s: sent %d records", what, len(got))
			}
		}
	}
	w := newWatched(t, Config{})
	none("no document", w)
	w.setting(`,"on":false`)
	none("off", w)
	w.setting(strings.Replace(covering, `"name":"Priya Nair","groups":["g"]`, `"name":"Priya Nair"`, 1))
	none("not covered", w)
	w.setting(strings.Replace(covering, `,"nodes":["agt_1"]`, ``, 1))
	none("nobody's computer", w)
	if st := w.setting(covering + `,"note":"x"`); st.GetProblem() == "" {
		t.Error("a document with an unknown part was taken")
	}
	none("a refused document", w)

	w = newWatched(t, Config{})
	w.setting(covering)
	w.keys = nil
	none("no org key", w)

	w = newWatched(t, Config{Locks: locks.Locks{OrgKey: locks.OrgKeyNever}})
	w.setting(covering)
	none("the owner's lock", w)

	w = newWatched(t, Config{})
	w.setting(covering)
	if err := os.WriteFile(filepath.Join(w.dir, oversight.FileName), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	none("a damaged file", w)
	if w.OversightStatus().GetProblem() == "" {
		t.Error("a damaged file is no problem")
	}
}

func TestOnlySessionsThatGotTheNoticeInForce(t *testing.T) {
	w := newWatched(t, Config{})
	before := w.session(usual()...)
	w.setting(covering)
	during := w.session(usual()...)
	at := func(m int) time.Time { return time.Now().Add(time.Duration(m) * time.Minute) }
	got := w.tick(at(1), false)
	if len(got) != 1 || got[0].GetSessionId() != during.ID() {
		t.Fatalf("sent %v", got)
	}
	// A new number with the same terms changes nothing for them.
	since := w.OversightStatus().GetSinceUnixMs()
	w.setting(covering)
	if w.OversightStatus().GetSinceUnixMs() != since {
		t.Error("the same terms count as new")
	}
	_, _ = during.Step(usual()[0])
	if got := w.tick(at(2), false); len(got) != 1 || got[0].GetRevision() != 2 || got[0].GetSettingNumber() != 2 {
		t.Errorf("after the same terms again: %v", got)
	}
	for what, more := range map[string]string{
		"who may look": strings.Replace(covering, `"look":[{"person":"2"}]`, `"look":[{"person":"2"},{"person":"1"}]`, 1),
		"how long":     strings.Replace(covering, `"keep_days":30`, `"keep_days":20`, 1),
		"why":          strings.Replace(covering, `We check`, `We audit`, 1),
	} {
		w.setting(more)
		_, _ = during.Step(usual()[0])
		_, _ = before.Step(usual()[0])
		if got := w.tick(at(3), true); len(got) != 0 {
			t.Errorf("%s changed: still sent %v", what, got)
		}
	}
	// Back to the terms it was told: they arrived again, after the session began.
	time.Sleep(2 * time.Millisecond)
	w.setting(covering)
	if got := w.tick(at(4), true); len(got) != 0 {
		t.Errorf("sent %v under terms that came back", got)
	}
}

func TestARecordIsSentUntilItIsAcknowledged(t *testing.T) {
	cfg := Config{}
	w := newWatched(t, cfg)
	w.setting(covering)
	rec := w.session(usual()...)
	now := time.Now().Add(time.Minute)
	first := w.tick(now, false)
	if len(first) != 1 {
		t.Fatalf("sent %d", len(first))
	}
	if got := w.tick(now.Add(time.Minute), false); len(got) != 0 {
		t.Error("sent twice on one stream")
	}
	if got := w.tick(now.Add(time.Minute), true); len(got) != 1 || got[0].GetRevision() != 1 {
		t.Errorf("after Welcome: %v", got)
	}
	cfg = w.cfg
	w.start(cfg)
	if got := w.tick(now.Add(2*time.Minute), true); len(got) != 1 || got[0].GetRevision() != 1 {
		t.Errorf("after a restart: %v", got)
	}
	ack := func(rev uint64) {
		_ = w.handle(&agentv2.ControlMessage{Kind: &agentv2.ControlMessage_SessionRecordAck{
			SessionRecordAck: &agentv2.SessionRecordAck{SessionId: rec.ID(), Revision: rev}}})
	}
	ack(9) // a revision that was never sent says nothing
	if got := w.tick(now.Add(3*time.Minute), true); len(got) != 1 {
		t.Error("an ack for another revision counts")
	}
	ack(1)
	if got := w.tick(now.Add(3*time.Minute), true); len(got) != 0 {
		t.Errorf("sent after its ack: %v", got)
	}
	if err := rec.End(); err != nil {
		t.Fatal(err)
	}
	got := w.tick(time.Now().Add(sessionsEvery*50), false)
	if len(got) != 1 || got[0].GetRevision() != 2 || !got[0].GetEnded() {
		t.Errorf("after its end: %v", got)
	}
	ack(2)
	w.start(cfg)
	if got := w.tick(now.Add(5*time.Minute), true); len(got) != 0 {
		t.Errorf("sent again after a restart: %v", got)
	}
	// What the organisation has deleted by now is not sent again either.
	if got := w.tick(now.AddDate(0, 0, 31), true); len(got) != 0 {
		t.Errorf("sent after its days: %v", got)
	}
}

// With the setting off nothing is sent, and what was sent still goes when its time is over.
func TestWhatWasSentIsForgottenAlsoWithTheSettingOff(t *testing.T) {
	w := newWatched(t, Config{})
	w.setting(covering)
	id, now := w.session(usual()...).ID(), time.Now().Add(time.Minute)
	if got := w.tick(now, false); len(got) != 1 {
		t.Fatalf("sent %d", len(got))
	}
	w.setting(`,"on":false`)
	w.tick(now.Add(2*time.Hour), false)
	if sent, err := sessions.LoadSent(w.dir, w.env, id); err != nil || sent == nil {
		t.Fatalf("after two hours: %v, %v", sent, err)
	}
	w.tick(now.Add(sessions.Keep+2*time.Hour), false)
	if sent, err := sessions.LoadSent(w.dir, w.env, id); err != nil || sent != nil {
		t.Fatalf("after its time: %v, %v", sent, err)
	}
}

func (w *watched) do(id string, task *agentv2.Task) *agentv2.Result {
	w.t.Helper()
	task.TaskId = id
	w.onAssign(&agentv2.Assign{Attempt: 1, LeaseTtlMs: 60000, Task: task})
	r := result(w.t, w.Agent, id)
	w.drain()
	return r
}

func (w *watched) looks(id string) []sessions.Look {
	w.t.Helper()
	s, err := sessions.Open(w.dir, id, w.env)
	if err != nil {
		w.t.Fatal(err)
	}
	return s.Looks
}

func TestOpeningTheNamesOfASession(t *testing.T) {
	w := newWatched(t, Config{})
	w.setting(covering)
	rec := w.session(usual()...)
	unsent := w.session(usual()...)
	tom := func(change func(*agentv2.OpenSession)) *agentv2.Task {
		o := &agentv2.OpenSession{SessionId: rec.ID(), Person: "5", User: "2", Device: w.tom.id, Reason: " A customer\ncomplained "}
		if change != nil {
			change(o)
		}
		return &agentv2.Task{Kind: &agentv2.Task_OpenSession{OpenSession: o}}
	}
	if r := w.do("early", tom(nil)); r.GetSucceeded() != nil {
		t.Error("opened a session that was not sent")
	}
	if err := unsent.End(); err != nil {
		t.Fatal(err)
	}
	if got := w.tick(time.Now().Add(time.Minute), false); len(got) != 2 {
		t.Fatalf("sent %d", len(got))
	}
	for what, change := range map[string]func(*agentv2.OpenSession){
		"no reason":            func(o *agentv2.OpenSession) { o.Reason = " " },
		"a short reason":       func(o *agentv2.OpenSession) { o.Reason = "ok" },
		"a long reason":        func(o *agentv2.OpenSession) { o.Reason = strings.Repeat("a", 501) },
		"somebody else":        func(o *agentv2.OpenSession) { o.User, o.Device = "1", w.ana.id },
		"another person":       func(o *agentv2.OpenSession) { o.Person = "6" },
		"somebody else's pc":   func(o *agentv2.OpenSession) { o.Device = w.ana.id },
		"an unknown session":   func(o *agentv2.OpenSession) { o.SessionId = "zzzzzzzz" },
		"a path for a session": func(o *agentv2.OpenSession) { o.SessionId = "../../aa" },
	} {
		if r := w.do(what, tom(change)); r.GetSucceeded() != nil {
			t.Errorf("%s: opened", what)
		}
	}
	if n := len(w.looks(rec.ID())); n != 0 {
		t.Errorf("%d refused looks are written down", n)
	}

	type answer struct {
		Device, Sealed string
		Kept           bool
	}
	read := func(r *agentv2.Result) (a answer, values map[string]any) {
		t.Helper()
		if err := json.Unmarshal(r.GetSucceeded().GetOutputJson(), &a); err != nil {
			t.Fatalf("%v: %v", r, err)
		}
		holdsNone(t, "the answer", string(r.GetSucceeded().GetOutputJson()), "ada@example.com", "Ada Example")
		if a.Sealed != "" {
			plain, err := secrets.Unseal(w.tom.enc, a.Sealed, "incentru-session-values:v1:"+w.tom.id+":"+rec.ID())
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(plain), &values); err != nil {
				t.Fatal(err)
			}
		}
		return a, values
	}
	a, values := read(w.do("open", tom(nil)))
	// Only what the record that was sent names: not the phone number of the unnamed system, nor the password.
	if !a.Kept || len(values) != 2 || values["[name 1]"] != "Ada Example" || values["[email 1]"] != "ada@example.com" {
		t.Errorf("opened %+v %v", a, values)
	}
	l := w.looks(rec.ID())
	if len(l) != 1 || l[0].User != "2" || l[0].Name != "Tom Ellis" || l[0].Why != "A customer complained" || l[0].Values != 2 || l[0].At.IsZero() {
		t.Errorf("the record says %+v", l)
	}
	log, err := activity.Read(w.dir, time.Time{})
	if err != nil || len(log) != 1 || log[0].Reveal != activity.RevealOrganisation || log[0].Session != rec.ID() || log[0].Person != "2" {
		t.Errorf("the activity log says %+v, %v", log, err)
	}
	// Writing down who looked is not part of the session: nothing new is sent for it.
	if got := w.tick(time.Now().Add(2*time.Minute), false); len(got) != 0 {
		t.Errorf("a look sent %v", got)
	}

	// The values are gone: the answer says so, and the look is written down all the same.
	if err := revealed.Clear(w.dir, rec.ID()); err != nil {
		t.Fatal(err)
	}
	if a, _ := read(w.do("expired", tom(nil))); a.Kept || a.Sealed != "" || len(w.looks(rec.ID())) != 2 {
		t.Errorf("after the values are gone: %+v, %d looks", a, len(w.looks(rec.ID())))
	}
	w.cfg.Locks.NoReveal = true
	if a, _ := read(w.do("locked", tom(func(o *agentv2.OpenSession) { o.SessionId = unsent.ID() }))); a.Kept || a.Sealed != "" || len(w.looks(unsent.ID())) != 1 {
		t.Errorf("under the owner's lock: %+v", a)
	}
	w.cfg.Locks.NoReveal = false

	// It can't be written down: nothing is given.
	if err := os.Remove(filepath.Join(w.dir, activity.File)); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(w.dir, activity.File), 0o700); err != nil {
		t.Fatal(err)
	}
	if r := w.do("unwritten", tom(func(o *agentv2.OpenSession) { o.SessionId = unsent.ID() })); r.GetSucceeded() != nil {
		t.Error("opened without the activity log")
	}
	if err := sessions.Delete(w.dir, unsent.ID()); err != nil {
		t.Fatal(err)
	}
	if r := w.do("deleted", tom(func(o *agentv2.OpenSession) { o.SessionId = unsent.ID() })); r.GetSucceeded() != nil || sessions.Has(w.dir, unsent.ID()) {
		t.Error("opened a session whose record is gone")
	}
}

func TestLookingAtRecords(t *testing.T) {
	w := newWatched(t, Config{})
	w.setting(covering)
	w.session(usual()...)
	got := w.tick(time.Now().Add(time.Minute), false)
	if len(got) != 1 {
		t.Fatal("not sent")
	}
	r := got[0]
	view := func(user string, d administrator, person, session string) *agentv2.Task {
		return &agentv2.Task{Kind: &agentv2.Task_View{View: &agentv2.View{User: user, Device: d.id, Sealed: map[string]*agentv2.SealedData{"a": r.GetSealed()},
			Sessions: map[string]*agentv2.ViewSession{"a": {SessionId: session, Person: person}}}}}
	}
	res := w.do("tom", view("2", w.tom, "5", r.GetSessionId()))
	var out struct{ Sealed map[string]string }
	if err := json.Unmarshal(res.GetSucceeded().GetOutputJson(), &out); err != nil {
		t.Fatalf("%v: %v", res, err)
	}
	want, _ := w.open(r)
	if plain, err := secrets.Unseal(w.tom.enc, out.Sealed["a"], secrets.ViewInfo(w.tom.id, "a")); err != nil || plain != want {
		t.Errorf("shown %q, %v", plain, err)
	}
	for what, task := range map[string]*agentv2.Task{
		"somebody who may not look": view("1", w.ana, "5", r.GetSessionId()),
		"as one's own":              view("1", w.ana, "1", r.GetSessionId()),
		"another session":           view("2", w.tom, "5", "zzzzzzzz"),
	} {
		if r := w.do(what, task); r.GetSucceeded() != nil {
			t.Errorf("%s: shown", what)
		}
	}
	plain := view("2", w.tom, "5", r.GetSessionId())
	plain.GetView().Sessions = nil
	if r := w.do("as run data", plain); r.GetSucceeded() != nil {
		t.Error("shown as run data, past the check of who looks")
	}

	// A new key: the record moves to it and stays the person's.
	moved := w.do("move", &agentv2.Task{Kind: &agentv2.Task_Reseal{Reseal: &agentv2.Reseal{Items: []*agentv2.ResealItem{
		{Id: "a", Kind: &agentv2.ResealItem_Session{Session: &agentv2.ResealSession{SessionId: r.GetSessionId(), Person: "5", Blob: r.GetSealed()}}},
		{Id: "b", Kind: &agentv2.ResealItem_Session{Session: &agentv2.ResealSession{SessionId: r.GetSessionId(), Person: "6", Blob: r.GetSealed()}}}}}}})
	var items struct{ Items []map[string]any }
	if err := json.Unmarshal(moved.GetSucceeded().GetOutputJson(), &items); err != nil || len(items.Items) != 2 || items.Items[0]["sealed"] == nil || items.Items[1]["error"] == nil {
		t.Errorf("moved %+v, %v", items, err)
	}

	// Once it is off nobody of the organisation may look or open.
	w.setting(`,"on":false`)
	if r := w.do("off", view("2", w.tom, "5", r.GetSessionId())); r.GetSucceeded() != nil {
		t.Error("shown after the end")
	}
	open := &agentv2.Task{Kind: &agentv2.Task_OpenSession{OpenSession: &agentv2.OpenSession{SessionId: r.GetSessionId(), Person: "5", User: "2", Device: w.tom.id, Reason: "A complaint"}}}
	if r := w.do("open-off", open); r.GetSucceeded() != nil {
		t.Error("opened after the end")
	}
}

func TestHelloDeclaresSessionRecords(t *testing.T) {
	w := newWatched(t, Config{})
	w.setting(covering)
	h := w.hello()
	if !slices.Contains(h.GetCapabilities(), "session-records") || h.GetOversight().GetPerson() != "5" || h.GetOversight().GetShownUnixMs() != 0 {
		t.Errorf("hello says %v", h.GetOversight())
	}
	terms, _ := oversight.NewSource(w.dir).Here()
	if err := oversight.MarkShown(w.dir, terms, time.Now()); err != nil {
		t.Fatal(err)
	}
	w.maybeSendSessionRecords(time.Now(), false)
	var said bool
	for len(w.out) > 0 {
		said = said || (<-w.out).GetOversightStatus().GetShownUnixMs() != 0
	}
	if !said {
		t.Error("the organisation isn't told that the app showed the terms")
	}
	local := newWatched(t, Config{Locks: locks.Locks{OrgKey: locks.OrgKeyNever}})
	if slices.Contains(local.hello().GetCapabilities(), "session-records") {
		t.Error("a node without the org key offers records")
	}
}
