// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/tasks"
)

func bundled(t *testing.T, key string) *contract.Module {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "connector", "modules", key, "connector.json"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := contract.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// outside is a world with websites, a chat and a phone, which are told what can't wait.
type outside struct {
	*sites
	chat, phone []map[string]any
	broken      bool
}

func newOutside(t *testing.T) *outside {
	t.Helper()
	t.Parallel()
	o := &outside{sites: newSites(t)}
	add := func(id, name, module string) {
		m := bundled(t, module)
		o.conns = append(o.conns, tasks.Conn{Connection: local.Connection{ID: id, Name: name, Connector: module,
			Config: map[string]any{"announcement_channel": "everyone"}}, C: fakeConn{m}})
	}
	add("m1", "Team chat", "mattermost")
	add("n1", "Phone", "ntfy")
	o.tasks = tasks.New(tasks.Config{Conns: func() ([]tasks.Conn, error) { return slices.Clone(o.conns), nil }, Now: o.clock,
		Store: tasks.NewStore(o.dir, o.e.cfg.Env),
		Run: func(_ context.Context, task *agentv2.Task) (*agentv2.Result, string) {
			out := map[string]any{}
			switch a := task.GetInvoke().GetAction(); a {
			case "watch_down":
				if o.fails {
					return failed("offline"), "offline"
				}
				items := []any{}
				for _, d := range o.down {
					items = append(items, map[string]any{"address": d})
				}
				out["found"], out["items"] = len(items) > 0, items
			case "post_message", "send_notification":
				if task.GetDryRun() {
					break
				}
				if o.broken {
					return failed("no route to host"), "no route to host"
				}
				var in map[string]any
				_ = json.Unmarshal(task.GetInvoke().GetInputJson(), &in)
				if a == "post_message" {
					o.chat = append(o.chat, in)
				} else {
					o.phone = append(o.phone, in)
				}
			}
			raw, _ := json.Marshal(out)
			return &agentv2.Result{Outcome: &agentv2.Result_Succeeded{Succeeded: &agentv2.Succeeded{OutputJson: raw}}}, ""
		}})
	o.e.cfg.Tasks = o.tasks
	o.e.cfg.Link = func(route string) string { return "http://127.0.0.1:7317/#" + route }
	can := local.ReachWhen{Urgent: true}
	o.reach = local.Reach{Here: local.ReachWhen{Urgent: true, Rest: true}, Ways: []local.ReachWay{
		{ID: "w1", Kind: local.ReachChat, Connection: "m1", Channel: "ops", ReachWhen: can},
		{ID: "w2", Kind: local.ReachPhone, Connection: "n1", Channel: "incentru-topic", ReachWhen: can}}}
	return o
}

func failed(why string) *agentv2.Result {
	return &agentv2.Result{Outcome: &agentv2.Result_Failed{Failed: &agentv2.Failed{
		Error: &agentv2.TaskError{Code: agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, Message: why}}}}
}

// messages are the chat's and the phone's messages since they were last asked for, which have to
// say the same.
func (o *outside) messages() []string {
	o.t.Helper()
	var chat, phone []string
	for _, m := range o.chat {
		if m["channel_id"] != "ops" {
			o.t.Fatalf("posted to %v", m["channel_id"])
		}
		chat = append(chat, fmt.Sprint(m["message"]))
	}
	for i, m := range o.phone {
		if m["topic"] != "incentru-topic" || !strings.HasPrefix(fmt.Sprint(m["click"]), "http://127.0.0.1:7317/#") {
			o.t.Fatalf("notification: %+v", m)
		}
		phone = append(phone, fmt.Sprint(m["title"]))
		if i >= len(chat) || !strings.HasPrefix(chat[i], "**"+phone[i]+"**\n\n"+fmt.Sprint(m["message"])) ||
			!strings.HasSuffix(chat[i], "\nOpen incentru: "+fmt.Sprint(m["click"])) {
			o.t.Fatalf("chat %q, phone %+v", chat, m)
		}
	}
	if len(chat) != len(phone) {
		o.t.Fatalf("chat %q, phone %q", chat, phone)
	}
	o.chat, o.phone = nil, nil
	return phone
}

func (o *outside) wantOut(what string, want ...string) {
	o.t.Helper()
	if got := o.messages(); !slices.Equal(got, want) {
		o.t.Fatalf("%s: sent %q, want %q", what, got, want)
	}
}

func TestAWebsiteDownAndBackIsTwoMessages(t *testing.T) {
	o := newOutside(t)
	o.after(0)
	o.wantOut("up")
	o.want("here", o.after(quarter, "example.org"), "example.org is down")
	o.wantOut("down", "example.org is down")
	o.after(quarter, "example.org")
	o.after(time.Minute, "example.org")
	o.wantOut("still down")
	o.after(quarter)
	o.wantOut("back", "example.org is back. It was down for about 31 minutes.")
	o.after(quarter)
	o.wantOut("up")
}

func TestTwoRoutinesTellOnce(t *testing.T) {
	o := newOutside(t)
	if _, err := o.e.FromReady(t.Context(), "morning_check", nil); err != nil {
		t.Fatal(err)
	}
	o.set(time.Date(2026, 12, 14, 7, 50, 0, 0, time.Local))
	o.after(0, "example.org")
	o.wantOut("down", "example.org is down")
	// Both check at 08:05; the morning check comes first and finds it is over.
	o.after(quarter)
	o.wantOut("back", "example.org is back. It was down for about 15 minutes.")
}

func TestTheMorningCheckAloneTellsAgain(t *testing.T) {
	o := newOutside(t)
	if err := o.e.Delete("site-down"); err != nil {
		t.Fatal(err)
	}
	if _, err := o.e.FromReady(t.Context(), "morning_check", nil); err != nil {
		t.Fatal(err)
	}
	o.after(0)
	day := 24 * time.Hour
	o.after(2*time.Hour, "example.org")
	o.wantOut("down", "example.org is down")
	o.after(day, "example.org")
	o.wantOut("still down")
	o.after(day)
	o.wantOut("back", "example.org is back. It was down for about 2 days.")
	o.after(day, "example.org")
	o.wantOut("down again", "example.org is down")
}

func TestManyAtOnceAreOneMessage(t *testing.T) {
	o := newOutside(t)
	var down []string
	for i := range 20 {
		down = append(down, fmt.Sprintf("shop%d.example.org", i))
	}
	o.after(quarter, down[:4]...)
	if len(o.chat) != 1 || !strings.Contains(fmt.Sprint(o.chat[0]["message"]), "shop3.example.org is down") {
		t.Fatalf("chat: %+v", o.chat)
	}
	o.wantOut("four", "4 things need you")
	o.after(quarter, down...)
	if got := o.messages(); len(got) != 1 || !strings.Contains(got[0], "16") {
		t.Fatalf("sixteen more: %q", got)
	}
	o.after(quarter)
	if n := len([]rune(fmt.Sprint(o.phone[0]["message"]))); n > maxMessage {
		t.Fatalf("a message of %d characters", n)
	}
	o.wantOut("all back", "20 things to tell you")
}

func TestQuietHoursHoldEverything(t *testing.T) {
	o := newOutside(t)
	o.reach.QuietFrom, o.reach.QuietTo = "22:00", "07:00"
	o.set(time.Date(2026, 12, 14, 23, 0, 0, 0, time.Local))
	o.want("here", o.after(0, "example.org", "example.com"), "")
	o.after(time.Hour, "example.com")
	o.want("here", o.after(2*time.Hour, "example.com"), "")
	o.wantOut("at night")
	o.set(time.Date(2026, 12, 15, 7, 0, 0, 0, time.Local))
	if got := o.after(0, "example.com"); !strings.Contains(got, "example.com is down") || !strings.Contains(got, "example.org is back") {
		t.Fatalf("here in the morning: %q", got)
	}
	// What began and ended at night is one line, next to what still is so.
	if body := fmt.Sprint(o.phone[0]["message"]); body != "example.com is down\nexample.org is back. It was down for about 60 minutes." {
		t.Fatalf("morning: %q", body)
	}
	o.wantOut("morning", "2 things to tell you")
}

func TestAMessageThatFailsIsSentOnceLater(t *testing.T) {
	o := newOutside(t)
	o.broken = true
	o.after(quarter, "example.org")
	if _, why := o.e.WayState("w1"); !strings.Contains(why, "no route to host") {
		t.Fatalf("problem: %q", why)
	}
	o.broken = false
	o.after(30*time.Second, "example.org")
	o.wantOut("too soon")
	o.after(time.Minute, "example.org")
	o.wantOut("again", "example.org is down")
	if last, why := o.e.WayState("w1"); why != "" || last.IsZero() {
		t.Fatalf("after it was sent: %v %q", last, why)
	}
	o.after(time.Minute, "example.org")
	o.wantOut("once")

	o.broken = true
	o.after(quarter)
	o.broken = false
	o.after(25 * time.Hour)
	o.wantOut("a day later")
}

func TestACheckThatCannotRunIsNotBack(t *testing.T) {
	o := newOutside(t)
	o.after(quarter, "example.org")
	o.wantOut("down", "example.org is down")
	o.fails = true
	o.after(quarter)
	o.wantOut("offline")
	o.fails = false
	o.conns[0].Config = map[string]any{"addresses": "example.com"}
	o.after(quarter)
	o.wantOut("taken out of the settings")
}

func TestAFewMessagesInARowThenOne(t *testing.T) {
	o := newOutside(t)
	r := contract.Routine{Name: "Tell me", When: contract.When{Found: &contract.WhenFound{Watches: []string{"c1:down"}, Back: true}},
		Do: []contract.Do{{Tell: &contract.DoTell{Here: true}}}}
	saved, err := o.e.Save(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	sites := []string{"a.example.org", "b.example.org", "c.example.org", "d.example.org", "e.example.org"}
	for i := range sites {
		o.down = sites[:i+1]
		o.set(o.clock().Add(time.Second))
		if _, err := o.e.RunNow(context.Background(), saved.ID); err != nil {
			t.Fatal(err)
		}
	}
	o.wantOut("three", "a.example.org is down", "b.example.org is down", "c.example.org is down")
	o.after(11*time.Minute, sites...)
	o.wantOut("the rest", "2 things need you")
}

func TestPeoplesDetailsStayHere(t *testing.T) {
	o := newOutside(t)
	if err := o.idx.Save(&index.Snapshot{Conn: "d1", ConnName: "Directory", Accounts: []index.Account{{ID: "u1", Name: "Mei Chen", Email: "mei.chen@example.org"}}}); err != nil {
		t.Fatal(err)
	}
	o.e.cfg.Mask = StandIns(o.idx, nil)
	o.after(quarter, "Mei Chen", "mei.chen@example.org/shop")
	raw, _ := json.Marshal([]any{o.chat, o.phone})
	if s := string(raw); len(o.chat) != 1 || strings.Contains(s, "Mei") || strings.Contains(s, "mei.chen") || !strings.Contains(s, "[person 1]") {
		t.Fatalf("sent: %s", s)
	}
	kept, _ := os.ReadFile(filepath.Join(o.dir, Dir, "state.json"))
	if strings.Contains(string(kept), "Mei") || strings.Contains(string(kept), "mei.chen") {
		t.Fatalf("kept: %s", kept)
	}
}

func TestAChangeThatWaitsIsToldOfAfterAWhile(t *testing.T) {
	o := newOutside(t)
	ask := func(routine string) approval.Change {
		c, err := o.ap.AddFor(approval.Change{Session: Session, Routine: routine, Connection: "Example Shop", Input: `{"name":"Mei Chen"}`,
			Preview: &approval.Preview{Summary: "Delete Mei Chen"}}, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	ask("Before")
	o.after(0)
	o.after(5 * time.Minute)
	o.wantOut("waited already")
	c := ask("Tidy @here up.now")
	o.after(time.Minute)
	o.wantOut("too soon")
	o.after(time.Minute)
	if len(o.phone) != 1 || o.phone[0]["message"] != "Tidy here up now asks to make a change in Example Shop" ||
		!strings.HasSuffix(fmt.Sprint(o.phone[0]["click"]), "#approvals/"+c.ID) {
		t.Fatalf("phone: %+v", o.phone)
	}
	o.wantOut("waits", "A change waits for your approval")
	o.after(5 * time.Minute)
	o.wantOut("once")

	d := ask("Another")
	o.broken = true
	o.after(3 * time.Minute)
	if _, err := o.ap.Decide(d.ID, true, ""); err != nil {
		t.Fatal(err)
	}
	o.broken = false
	o.after(5 * time.Minute)
	o.wantOut("decided before it was sent")
}

func TestARoutineSaysHowItTells(t *testing.T) {
	o := newOutside(t)
	if err := o.e.Delete("site-down"); err != nil {
		t.Fatal(err)
	}
	run := func(d contract.DoTell) *Run {
		o.set(o.clock().Add(time.Hour))
		o.down = []string{fmt.Sprintf("s%d.example.org", o.clock().Unix())}
		r, err := o.e.Save(t.Context(), contract.Routine{Name: "Tell", When: contract.When{Found: &contract.WhenFound{Watches: []string{"site_down"}}},
			Do: []contract.Do{{Tell: &d}}})
		if err != nil {
			t.Fatal(err)
		}
		got, err := o.e.RunNow(context.Background(), r.ID)
		if err != nil {
			t.Fatal(err)
		}
		_ = o.e.Delete(r.ID)
		return got
	}
	run(contract.DoTell{Here: true, Level: LevelRest})
	if len(o.chat)+len(o.phone) != 0 || len(o.notes) != 1 {
		t.Fatalf("rest: %+v %+v", o.chat, o.notes)
	}
	run(contract.DoTell{Via: []string{"Team chat"}})
	if len(o.chat) != 1 || len(o.phone) != 0 || len(o.notes) != 1 {
		t.Fatalf("by the chat only: %+v %+v %+v", o.chat, o.phone, o.notes)
	}
	r := run(contract.DoTell{Via: []string{"phone", "pager"}})
	if len(o.phone) != 1 || len(r.Did) < 2 || !strings.Contains(r.Did[0].English(), "pager") {
		t.Fatalf("by phone: %+v %+v", o.phone, r.Did)
	}
	for _, d := range []contract.DoTell{{Here: true, Level: "loud"}, {Level: LevelUrgent}, {Here: true, Level: LevelUrgent, Via: []string{"phone"}}} {
		if checkTell(&d) == nil {
			t.Errorf("accepted: %+v", d)
		}
	}
}

func TestTheMorningSummaryGoesToAChat(t *testing.T) {
	o := newOutside(t)
	o.reach.Ways[0].Rest, o.reach.Ways[1].Rest = true, true
	o.reach.SummaryAt = "08:30"
	o.after(0)
	o.after(30*time.Minute, "example.org")
	o.messages()
	o.set(time.Date(2026, 12, 14, 8, 31, 0, 0, time.Local))
	o.after(0, "example.org")
	if len(o.phone) != 1 || !strings.Contains(fmt.Sprint(o.phone[0]["message"]), "example.org is down") {
		t.Fatalf("summary: %+v", o.phone)
	}
	o.wantOut("summary", "incentru summary, 2026-12-14")
	o.after(time.Minute, "example.org")
	o.wantOut("once")
}

func TestSystemsThatPostMessages(t *testing.T) {
	for key, channel := range map[string]bool{"slack": true, "mattermost": true, "matrix": true, "ntfy": true, "discord": false, "microsoft_teams": false} {
		p, ok := PosterOf(bundled(t, key))
		if !ok || p.NeedsChannel != channel {
			t.Errorf("%s: %v, needs a channel %v", key, ok, p.NeedsChannel)
		}
	}
	for _, key := range []string{"wordpress", "smtp"} {
		if _, ok := PosterOf(bundled(t, key)); ok {
			t.Errorf("%s posts messages", key)
		}
	}
}

func TestALockShowsAsTheWaysProblem(t *testing.T) {
	o := newOutside(t)
	if err := o.e.TestWay(context.Background(), o.reach.Ways[0]); err != nil || len(o.chat) != 1 {
		t.Fatalf("test: %v %+v", err, o.chat)
	}
	o.e.cfg.Tasks = tasks.New(tasks.Config{Conns: func() ([]tasks.Conn, error) { return o.conns, nil }, Now: o.clock,
		Store: tasks.NewStore(o.dir, o.e.cfg.Env), ReadOnly: func() bool { return true }})
	if err := o.e.TestWay(context.Background(), o.reach.Ways[0]); err == nil {
		t.Fatalf("test under a lock: %v", err)
	}
}
