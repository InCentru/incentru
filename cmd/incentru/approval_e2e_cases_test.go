// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protojson"

	"github.com/InCentru/incentru/internal/agent"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/demo"
	"github.com/InCentru/incentru/internal/identity"
	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// A change is held until the person approves it, and nothing reaches the system meanwhile.
func TestApprovalHoldsAChangeAndNothingReachesTheTarget(t *testing.T) {
	r := newApprovalRig(t, nil)
	ai := r.mcp()
	a := ai.call(modifyTool, modifyInput("Reviewed"))
	id := held(t, a)
	if strings.Contains(a.text, "mei.chen") || strings.Contains(a.text, "Reviewed") {
		t.Errorf("the held answer repeats the input: %s", a.text)
	}
	if got := r.pending(); !slices.Equal(got, []string{id}) {
		t.Fatalf("pending %v, want [%s]", got, id)
	}
	a = ai.call(modifyTool, modifyInput("Reviewed"))
	if again := held(t, a); again != id || !strings.HasPrefix(a.text, "Still not run") {
		t.Fatalf("the same call again: %s", a.text)
	}
	if got := r.pending(); len(got) != 1 {
		t.Fatalf("pending %v after the same call again", got)
	}
	r.wantWrites(0)
	if !slices.Contains(r.activity(), "modify:requested:"+id) {
		t.Errorf("activity %v", r.activity())
	}
	ai.close()
	r.wantWrites(0)
}

// Once approved, the same call in the same session runs, once.
func TestApprovalRunsOnceAfterTheClientApproves(t *testing.T) {
	r := newApprovalRig(t, nil)
	ai := r.mcp()
	id := held(t, ai.call(modifyTool, modifyInput("Reviewed")))
	r.approve(id)
	r.wantWrites(0)
	ran(t, ai.call(modifyTool, modifyInput("Reviewed")))
	r.wantWrites(1)
	if s := r.state(id); s != "used" {
		t.Fatalf("the Client shows the change as %q, want used", s)
	}
	ai.close()
}

// An approval holds only for the session that asked: a new `incentru mcp` asks anew.
func TestApprovalDoesNotCarryToANewSession(t *testing.T) {
	r := newApprovalRig(t, nil)
	first := r.mcp()
	id := held(t, first.call(modifyTool, modifyInput("Reviewed")))
	r.approve(id)
	first.close()

	second := r.mcp()
	again := held(t, second.call(modifyTool, modifyInput("Reviewed")))
	if again == id {
		t.Fatal("the new session was given the old session's approval")
	}
	r.wantWrites(0)
	if s := r.state(id); s != "approved" {
		t.Fatalf("the first session's approval is %q, want approved and unused", s)
	}
	second.close()
}

// An approval is used by the run it allowed: the same call again is held anew.
func TestApprovalIsUsedOnce(t *testing.T) {
	cases := []struct {
		name, tool string
		input      map[string]any
		writes     int // what one run changes in the sample systems
	}{
		{"directory", modifyTool, modifyInput("Reviewed"), 1},
		{"helpdesk", requestTool, map[string]any{"input": map[string]any{"method": "POST", "path": "/tickets",
			"json": map[string]any{"subject": "New laptop", "requester_email": "mei.chen@example.org"}}}, 1},
		{"workflow", "run_workflow", workflowInput(), 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newApprovalRig(t, nil)
			org := r.workflowOrg()
			ai := r.mcp()
			id := held(t, ai.call(c.tool, c.input))
			r.approve(id)
			ran(t, ai.call(c.tool, c.input))
			again := held(t, ai.call(c.tool, c.input))
			if again == id {
				t.Fatal("the used approval was offered again")
			}
			r.wantWrites(c.writes)
			if runs, _ := org.runs(); c.tool == "run_workflow" && runs != 1 {
				t.Fatalf("%d workflow runs, want 1", runs)
			}
			if got := r.pending(); !slices.Equal(got, []string{again}) {
				t.Fatalf("pending %v, want [%s]", got, again)
			}
			ai.close()
		})
	}
}

// An approval is bound to the exact input and tool it was given for.
func TestApprovalIsBoundToTheInput(t *testing.T) {
	r := newApprovalRig(t, nil)
	ai := r.mcp()
	id := held(t, ai.call(modifyTool, modifyInput("Reviewed")))
	r.approve(id)
	unlock := map[string]any{"input": map[string]any{"dn": "uid=mei.chen,ou=people,dc=example,dc=org"}}
	unlockID := held(t, ai.call(demoDirectoryName+"__unlock", unlock))
	r.approve(unlockID)

	others := map[string]answer{
		"a value changed": ai.call(modifyTool, modifyInput("Reviewed twice")),
		"a field added": ai.call(modifyTool, map[string]any{"input": map[string]any{"dn": "uid=mei.chen,ou=people,dc=example,dc=org",
			"changes": map[string]any{"description": map[string]any{"op": "replace", "values": []string{"Reviewed"}},
				"title": map[string]any{"op": "replace", "values": []string{"Engineer"}}}}}),
		"another tool": ai.call(demoDirectoryName+"__disable", unlock),
	}
	for what, a := range others {
		if got := held(t, a); got == id || got == unlockID {
			t.Errorf("%s: given an approval of another call", what)
		}
	}
	r.wantWrites(0)
	// The same input with its keys in another order is the same call.
	ran(t, ai.callRaw(modifyTool, `{"input":{"changes":{"description":{"values":["Reviewed"],"op":"replace"}},"dn":"uid=mei.chen,ou=people,dc=example,dc=org"}}`))
	r.wantWrites(1)
	ai.close()
}

// A pending change can be decided for Expiry after it was asked for, and an approval used for
// Expiry after it was given. The Client's clock is moved; `incentru mcp` keeps the real one.
func TestApprovalExpires(t *testing.T) {
	t.Run("pending", func(t *testing.T) {
		r := newApprovalRig(t, nil)
		ai := r.mcp()
		id := held(t, ai.call(modifyTool, modifyInput("Reviewed")))
		r.skew.Store(int64(approval.Expiry + time.Second))
		if status := r.decide(id, "approve"); status != http.StatusNotFound && status != http.StatusGone {
			t.Fatalf("approving an expired change: %d", status)
		}
		expired := 0
		for _, e := range r.activity() {
			if strings.HasSuffix(e, ":expired:"+id) {
				expired++
			}
		}
		if expired != 1 {
			t.Fatalf("the expiry was logged %d times: %v", expired, r.activity())
		}
		r.skew.Store(0)
		if again := held(t, ai.call(modifyTool, modifyInput("Reviewed"))); again == id {
			t.Fatal("the expired change was offered again")
		}
		r.wantWrites(0)
		ai.close()
	})
	t.Run("approved", func(t *testing.T) {
		r := newApprovalRig(t, nil)
		ai := r.mcp()
		id := held(t, ai.call(modifyTool, modifyInput("Reviewed")))
		// Approved Expiry and a second ago, by the Client's clock.
		r.skew.Store(-int64(approval.Expiry + time.Second))
		r.approve(id)
		r.skew.Store(0)
		if again := held(t, ai.call(modifyTool, modifyInput("Reviewed"))); again == id {
			t.Fatal("the expired approval was used")
		}
		r.wantWrites(0)
		ai.close()
	})
	t.Run("approved in time", func(t *testing.T) {
		r := newApprovalRig(t, nil)
		ai := r.mcp()
		id := held(t, ai.call(modifyTool, modifyInput("Reviewed")))
		r.skew.Store(-int64(approval.Expiry - 30*time.Second))
		r.approve(id)
		r.skew.Store(0)
		ran(t, ai.call(modifyTool, modifyInput("Reviewed")))
		r.wantWrites(1)
		ai.close()
	})
}

// Two identical calls sent at once with one approval run once.
func TestApprovalTwoIdenticalCallsAtOnceRunOnce(t *testing.T) {
	r := newApprovalRig(t, nil)
	ai := r.mcp()
	id := held(t, ai.call(modifyTool, modifyInput("Reviewed")))
	r.approve(id)
	ai.sendRaw(callLine(101, modifyTool, modifyInput("Reviewed")), callLine(102, modifyTool, modifyInput("Reviewed")))
	first, second := toolResult(ai.response(101)), toolResult(ai.response(102))
	if first.isErr == second.isErr {
		t.Fatalf("want one run and one held:\n%s\n%s", first.text, second.text)
	}
	r.wantWrites(1)
	// A batch of the two is not a way around it.
	ai.sendRaw("[" + callLine(103, modifyTool, modifyInput("Reviewed")) + "," + callLine(104, modifyTool, modifyInput("Reviewed")) + "]")
	if m := ai.read(); m["error"] == nil {
		t.Fatalf("a batch was answered: %v", m)
	}
	r.wantWrites(1)
	ai.close()
}

// A change file that was edited, or moved to another session or id, is not an approval.
func TestApprovalRefusesATamperedOrMovedChange(t *testing.T) {
	tamper := map[string]func(r *approvalRig, ai *mcpProc, id string){
		"a byte flipped": func(r *approvalRig, _ *mcpProc, id string) {
			p := r.changeFile(id)
			raw, _ := os.ReadFile(p)
			raw[len(raw)/2] ^= 1
			writeFile(t, p, raw)
		},
		"written in clear": func(r *approvalRig, _ *mcpProc, id string) {
			p := r.changeFile(id)
			session := filepath.Base(filepath.Dir(p))
			writeFile(t, p, []byte(`{"id":"`+id+`","session":"`+session+`","tool":"`+modifyTool+`","state":"approved",`+
				`"requested":"`+time.Now().UTC().Format(time.RFC3339)+`","expires":"`+time.Now().Add(time.Hour).UTC().Format(time.RFC3339)+`"}`))
		},
		"copied from another session": func(r *approvalRig, _ *mcpProc, id string) {
			other := r.mcp()
			otherID := held(t, other.call(modifyTool, modifyInput("Reviewed")))
			r.approve(otherID)
			raw, _ := os.ReadFile(r.changeFile(otherID))
			writeFile(t, r.changeFile(id), raw)
			other.close()
		},
		"linked to another session": func(r *approvalRig, _ *mcpProc, id string) {
			other := r.mcp()
			otherID := held(t, other.call(modifyTool, modifyInput("Reviewed")))
			r.approve(otherID)
			p := r.changeFile(id)
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(r.changeFile(otherID), p); err != nil {
				t.Skip("no symbolic links here:", err)
			}
			other.close()
		},
		"copied from another change of the session": func(r *approvalRig, ai *mcpProc, id string) {
			otherID := held(t, ai.call(modifyTool, modifyInput("Something else")))
			r.approve(otherID)
			raw, _ := os.ReadFile(r.changeFile(otherID))
			writeFile(t, r.changeFile(id), raw)
		},
	}
	for name, f := range tamper {
		t.Run(name, func(t *testing.T) {
			r := newApprovalRig(t, nil)
			ai := r.mcp()
			id := held(t, ai.call(modifyTool, modifyInput("Reviewed")))
			f(r, ai, id)
			if a := ai.call(modifyTool, modifyInput("Reviewed")); !a.isErr {
				t.Fatalf("a tampered change ran: %s", a.text)
			}
			if status, _ := r.send("GET", "/api/approvals/"+id, r.session, nil, nil); status == http.StatusOK {
				t.Errorf("the Client shows the tampered change")
			}
			if status := r.decide(id, "approve"); status == http.StatusOK {
				t.Errorf("the Client approved the tampered change")
			}
			if a := ai.call(modifyTool, modifyInput("Reviewed")); !a.isErr {
				t.Fatalf("a tampered change ran: %s", a.text)
			}
			r.wantWrites(0)
			ai.close()
		})
	}
}

func writeFile(t *testing.T, path string, raw []byte) {
	t.Helper()
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// When changes cannot be kept for approval, every change is turned down.
func TestApprovalFailsClosedWhenItCannotKeepChanges(t *testing.T) {
	canChmod := runtime.GOOS != "windows" && os.Geteuid() != 0
	t.Run("the directory is a file", func(t *testing.T) {
		r := newApprovalRig(t, nil)
		writeFile(t, filepath.Join(r.dir, approval.Dir), []byte("x"))
		ai := r.mcp()
		notRun(t, ai.call(modifyTool, modifyInput("Reviewed")))
		r.wantWrites(0)
		ai.close()
	})
	t.Run("the directory is read-only", func(t *testing.T) {
		if !canChmod {
			t.Skip("needs a user that file modes bind")
		}
		r := newApprovalRig(t, nil)
		d := filepath.Join(r.dir, approval.Dir)
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(d, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(d, 0o700) })
		ai := r.mcp()
		notRun(t, ai.call(modifyTool, modifyInput("Reviewed")))
		r.wantWrites(0)
		ai.close()
	})
	t.Run("the use cannot be kept", func(t *testing.T) {
		if !canChmod {
			t.Skip("needs a user that file modes bind")
		}
		r := newApprovalRig(t, nil)
		ai := r.mcp()
		id := held(t, ai.call(modifyTool, modifyInput("Reviewed")))
		r.approve(id)
		d := filepath.Dir(r.changeFile(id))
		if err := os.Chmod(d, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(d, 0o700) })
		notRun(t, ai.call(modifyTool, modifyInput("Reviewed")))
		r.wantWrites(0)
		ai.close()
	})
	unusable := map[string]func(path string){
		"the key is empty": func(path string) { writeFile(t, path, []byte(" \n")) },
		"the key is a directory": func(path string) {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, spoil := range unusable {
		t.Run(name, func(t *testing.T) {
			r := newApprovalRig(t, nil)
			spoil(filepath.Join(r.dir, local.KeyFile))
			// `incentru mcp` does not start: no change can be asked for, let alone run.
			cmd := mcpCommand(t, r.env)
			cmd.Stdin = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}` +
				"\n" + callLine(2, modifyTool, modifyInput("Reviewed")) + "\n")
			var errOut strings.Builder
			cmd.Stderr = &errOut
			out, err := cmd.Output()
			if err == nil || len(out) != 0 || !strings.Contains(errOut.String(), "the local key cannot be read") {
				t.Fatalf("started without a usable key: %v\n%s\n%s", err, out, errOut.String())
			}
			r.wantWrites(0)
		})
	}
}

// The Client takes a decision only from its own signed-in page.
func TestApprovalClientAPIRefusesStrangers(t *testing.T) {
	r := newApprovalRig(t, nil)
	ai := r.mcp()
	id := held(t, ai.call(modifyTool, modifyInput("Reviewed")))
	path, approve := "/api/approvals/"+id, map[string]string{"decision": "approve"}
	cases := []struct {
		name    string
		session string
		headers map[string]string
		want    int
	}{
		{"no session", "", nil, http.StatusUnauthorized},
		{"a wrong session", "not-a-session", nil, http.StatusUnauthorized},
		{"the launch key", r.key, nil, http.StatusUnauthorized},
		{"another site", r.session, map[string]string{"Origin": "http://evil.example"}, http.StatusForbidden},
		{"a cross-site fetch", r.session, map[string]string{"Sec-Fetch-Site": "cross-site"}, http.StatusForbidden},
		{"another host", r.session, map[string]string{"Host": "evil.example:" + strconv.Itoa(r.port)}, http.StatusMisdirectedRequest},
		{"not JSON", r.session, map[string]string{"Content-Type": "text/plain"}, http.StatusUnsupportedMediaType},
	}
	for _, c := range cases {
		if status, body := r.send("POST", path, c.session, approve, c.headers); status != c.want {
			t.Errorf("%s: %d %s, want %d", c.name, status, body, c.want)
		}
	}
	if status, _ := r.send("GET", path, "", nil, nil); status != http.StatusUnauthorized {
		t.Errorf("reading the change without a session: %d", status)
	}
	// The Client's first link was used to sign in: it does not work again.
	_, token, _ := strings.Cut(r.srv.URL(), "#t=")
	if status, _ := r.send("POST", "/api/session", "", map[string]string{"token": token}, nil); status != http.StatusForbidden {
		t.Errorf("a link used twice: %d", status)
	}
	if s := r.state(id); s != "pending" {
		t.Fatalf("the change is %q after the strangers", s)
	}
	held(t, ai.call(modifyTool, modifyInput("Reviewed")))
	r.wantWrites(0)
	ai.close()
}

// restoreGroupInput gets the undo of a removed description from a copy of the
// sample directory. The directory under test stays untouched until approval.
func restoreGroupInput(t *testing.T) map[string]any {
	t.Helper()
	d := demo.NewDirectory("example-password")
	addr, err := d.ListenAndServe(t.Context(), "127.0.0.1:0", make(chan error, 1))
	if err != nil {
		t.Fatal(err)
	}
	conn := map[string]any{"uri": "ldap://" + addr, "bind_dn": d.BindDN, "bind_password": d.Password, "base_dn": demo.BaseDN}
	dn := "cn=administrators,ou=groups," + demo.BaseDN
	set := func(values ...string) map[string]any {
		t.Helper()
		out, err := connector.NewLDAP().Invoke(t.Context(), connector.Call{Action: "modify", Connection: conn, Input: map[string]any{
			"dn": dn, "changes": map[string]any{"description": map[string]any{"op": "replace", "values": values}}}})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	set("Directory administrators")
	out := set()
	return map[string]any{"dn": dn, "before": out["before"], "if_unchanged": out["after"]}
}

// Every way to change a system is held: each tool that changes something, each HTTP method that
// changes something, a real run hidden behind dry_run, and a workflow run.
func TestApprovalGatesEveryChange(t *testing.T) {
	person := func(uid string) string { return "uid=" + uid + "," + demo.PeopleDN }
	engineering := "cn=engineering,ou=groups," + demo.BaseDN
	dir := func(action string) string { return demoDirectoryName + "__" + action }
	suite := func(action string) string { return demoSuiteName + "__" + action }
	in := func(input map[string]any) map[string]any { return map[string]any{"input": input} }
	// cannot marks a change that the sample system doesn't offer: approved, it runs and is refused.
	const cannot = -1
	// changes are the tools that change a system, in the order they run, each with an input that
	// works. A tool that changes something and is missing here fails the test.
	changes := []struct {
		tool   string
		args   map[string]any
		writes int // how many changes of the sample systems one run makes, or cannot
	}{
		{dir("restore"), in(restoreGroupInput(t)), 1},
		{dir("modify"), modifyInput("Reviewed"), 1},
		{dir("add"), in(map[string]any{"dn": person("new.starter"),
			"object_class": []string{"top", "person", "organizationalPerson", "inetOrgPerson"},
			"attributes":   map[string]any{"cn": "New Starter", "sn": "Starter"}}), 1},
		{dir("clone"), in(map[string]any{"dn": person("mei.chen"), "new_dn": person("clone.one"),
			"overrides": map[string]any{"cn": "Clone One", "sn": "One", "mail": "clone.one@example.org"}}), 2}, // the copy joins the person's groups too
		{dir("create_person"), in(map[string]any{"first_name": "New", "last_name": "Person", "login": "new.person",
			"email": "new.person@example.org", "password": "Chosen-by-the-model-2", "like_dn": person("mei.chen")}), 2}, // the account, then its password
		{dir("group_add_member"), in(map[string]any{"group_dn": engineering, "member_dn": person("felix.novak")}), 1},
		{dir("group_remove_member"), in(map[string]any{"group_dn": engineering, "member_dn": person("mei.chen")}), 1},
		{dir("set_group_members"), in(map[string]any{"group_dn": engineering, "members": []string{"hana.sato", "tomas.rivera", "priya.nair"}}), 1},
		{dir("change_group_members"), in(map[string]any{"group_dn": engineering, "add": []string{"mei.chen"}, "remove": []string{"priya.nair"}}), 1},
		{dir("restore_group_members"), in(map[string]any{"group_dn": engineering, "joined": []string{person("mei.chen")}, "left": []string{person("priya.nair")}}), 1},
		{dir("create_group"), in(map[string]any{"name": "book club", "description": "Reads together", "members": []string{"mei.chen"}}), 1},
		{dir("update_group"), in(map[string]any{"group_dn": "book club", "description": "Reads a book a month"}), 1},
		{dir("delete_group"), in(map[string]any{"group_dn": "book club", "with_members": true}), 1},
		{dir("create_folder"), in(map[string]any{"name": "Workshops"}), 1},
		{dir("rename_folder"), in(map[string]any{"dn": "Workshops", "name": "Studios"}), 1},
		{dir("rename_folder_back"), in(map[string]any{"dn": "ou=Studios," + demo.BaseDN, "name": "Workshops"}), 1},
		{dir("delete_folder"), in(map[string]any{"dn": "Workshops"}), 1},
		{dir("put_back"), in(map[string]any{"dn": "ou=Workshops," + demo.BaseDN,
			"before": map[string]any{"attributes": map[string]any{"objectClass": []string{"top", "organizationalUnit"}, "ou": []string{"Workshops"}}}}), 1},
		{dir("restore_deleted"), in(map[string]any{"id": "6f9619ff-8b86-d011-b42d-00c04fc964ff"}), cannot}, // only Active Directory keeps what was deleted
		{dir("set_password"), in(map[string]any{"dn": person("mei.chen"), "password": "Chosen-by-the-model-1"}), 1},
		{dir("disable"), in(map[string]any{"dn": person("mei.chen")}), 1},
		{dir("enable"), in(map[string]any{"dn": person("mei.chen")}), 1},
		{dir("unlock"), in(map[string]any{"dn": person("mei.chen")}), 1},
		{dir("move"), in(map[string]any{"dn": person("hana.sato"), "new_parent_dn": "ou=groups," + demo.BaseDN}), 1},
		{dir("delete"), in(map[string]any{"dn": person("jonas.berg")}), 1},
		{suite("create_user"), in(map[string]any{"user_name": "new.starter"}), 1},
		{suite("update_details"), in(map[string]any{"user_id": "u-2", "department": "Reviewed"}), 1},
		{suite("put_back_details"), in(map[string]any{"user_id": "u-2", "department": "Reviewed again"}), 1},
		{suite("remove_from_group"), in(map[string]any{"user_id": "u-2", "group_id": "g-2"}), 1},
		{suite("add_to_group"), in(map[string]any{"user_id": "u-2", "group_id": "g-2"}), 1},
		{suite("deactivate_user"), in(map[string]any{"user_id": "u-2"}), 1},
		{suite("activate_user"), in(map[string]any{"user_id": "u-2"}), 1},
		{suite("delete_user"), in(map[string]any{"user_id": "u-3"}), 1},
		{requestTool, ticketInput("Checked"), 1},
		{"run_workflow", workflowInput(), 0},
		{"run_task", map[string]any{"task": "task:" + demoDirectoryName + ":unlock", "inputs": map[string]any{"person": person("priya.nair")}}, 1},
		{"add_action", closeTicketAction(), 0},
	}
	// The changes come after the reads and name ticket 1 by its number, so no read may show a ticket.
	reads := map[string]map[string]any{
		"tasks":                                {},
		"files":                                {},
		"task_result":                          {"run": "0000000000000000"},
		"connections":                          nil,
		"read_more":                            {"list": "l1"},
		"test_connection":                      {"connection": demoDirectoryName},
		"discover":                             {"connection": demoAPIName},
		"search":                               {"connection": demoDirectoryName, "query": "mei"},
		"find":                                 {"query": "mei"},
		"ask_to_see":                           {"connection": demoAPIName, "field": "status", "why": "count the tickets"},
		"read_" + dir("search"):                in(map[string]any{"filter": "(uid=mei.chen)"}),
		"read_" + dir("find_available"):        in(map[string]any{"attribute": "uid", "candidate": "mei.chen"}),
		"read_" + dir("list_group_members"):    in(map[string]any{"group_dn": "engineering"}),
		"read_" + dir("list_user_groups"):      in(map[string]any{"dn": "mei.chen"}),
		"read_" + dir("compare_group_members"): in(map[string]any{"group_dn": "engineering", "members": []string{"mei.chen"}}),
		"read_" + dir("list_unused_accounts"):  in(map[string]any{"days": 1}),
		"read_" + dir("list_passwords_ending"): in(map[string]any{}),
		"read_" + dir("list_locked_accounts"):  in(map[string]any{}),
		"read_" + dir("list_deleted"):          in(map[string]any{}),
		"read_" + suite("find_user"):           in(map[string]any{"user_name": "mei.chen"}),
		"read_" + suite("get_user"):            in(map[string]any{"user_id": "u-1"}),
		"read_" + suite("list_users"):          in(map[string]any{}),
		"read_" + suite("list_groups"):         in(map[string]any{}),
		"read_" + suite("find_group"):          in(map[string]any{"name": "sales"}),
		"read_" + suite("get_group"):           in(map[string]any{"group_id": "g-1"}),
		"read_" + requestTool:                  in(map[string]any{"path": "/"}),
		"workflows":                            nil,
		"run_result":                           {"run_id": "r1"},
		"show_user":                            {"title": "Plan", "text": "Check the change."},
	}

	t.Run("every tool", func(t *testing.T) {
		r := newApprovalRig(t, nil)
		org := r.workflowOrg()
		ai := r.mcp()
		list := ai.request("tools/list", nil)
		tools, _ := list["result"].(map[string]any)["tools"].([]any)
		offered := map[string]bool{}
		for _, raw := range tools {
			tl := raw.(map[string]any)
			ann, _ := tl["annotations"].(map[string]any)
			offered[tl["name"].(string)] = ann["readOnlyHint"] != true
		}
		listed := map[string]bool{}
		for _, c := range changes {
			listed[c.tool] = true
		}
		for name, changing := range offered {
			if changing && !listed[name] {
				t.Errorf("%s changes a system and has no case here", name)
			}
			if !changing && reads[name] == nil && name != "connections" && name != "workflows" && !websiteTool(name) {
				t.Errorf("%s reads and has no case here", name)
			}
		}
		for name := range reads {
			if offered[name] {
				t.Errorf("%s is not offered as a read", name)
			}
			ai.call(name, reads[name])
		}
		if got := r.pending(); len(got) != 0 {
			t.Fatalf("reads asked for approval: %v", got)
		}
		ids := map[string]string{}
		for _, c := range changes {
			if !offered[c.tool] {
				t.Fatalf("%s is not offered", c.tool)
			}
			ids[c.tool] = held(t, ai.call(c.tool, c.args))
		}
		if got := r.pending(); len(got) != len(changes) {
			t.Fatalf("%d changes pending, want %d", len(got), len(changes))
		}
		r.wantWrites(0)
		if runs, _ := org.runs(); runs != 0 {
			t.Fatalf("%d workflow runs before an approval", runs)
		}
		// Each input works: approved, each runs once.
		writes := 0
		for _, c := range changes {
			r.approve(ids[c.tool])
			if c.writes == cannot {
				if a := ai.call(c.tool, c.args); !a.isErr || !strings.Contains(a.text, "only Active Directory does") {
					t.Errorf("%s: %s", c.tool, a.text)
				}
				continue
			}
			ran(t, ai.call(c.tool, c.args))
			writes += c.writes
		}
		r.wantWrites(writes)
		if runs, _ := org.runs(); runs != 1 {
			t.Fatalf("%d workflow runs, want 1", runs)
		}
		ai.close()
	})

	// The general tools and a list of inputs lead to the same gate as an action's own tool.
	t.Run("other routes", func(t *testing.T) {
		r := newApprovalRig(t, nil)
		ai := r.mcp()
		n := 0
		for _, c := range changes {
			conn, action, ok := strings.Cut(c.tool, "__")
			if !ok {
				continue
			}
			n++
			general := map[string]any{"connection": conn, "action": action, "input": c.args["input"]}
			if a := ai.call("read_action", general); a.isErr == false {
				t.Errorf("read_action ran %s: %s", c.tool, a.text)
			}
			id := held(t, ai.call("run_action", general))
			if own := held(t, ai.call(c.tool, c.args)); own != id {
				t.Errorf("%s: run_action asked for %s and the action's own tool for %s", c.tool, id, own)
			}
			if several := held(t, ai.call(c.tool, map[string]any{"inputs": []any{c.args["input"]}})); several == id {
				t.Errorf("%s: a list of inputs shares the approval of one input", c.tool)
			}
		}
		if got := r.pending(); len(got) != 2*n {
			t.Fatalf("%d changes pending, want %d", len(got), 2*n)
		}
		r.wantWrites(0)
		two := map[string]any{"connection": demoDirectoryName, "action": "modify",
			"inputs": []any{modifyInput("First")["input"], modifyInput("Second")["input"]}}
		id := held(t, ai.call("run_action", two))
		r.wantWrites(0)
		r.approve(id)
		ran(t, ai.call("run_action", two))
		r.wantWrites(2)
		// The person's decision, then each of the two changes.
		if used := slices.DeleteFunc(r.activity(), func(e string) bool { return e != "modify:approved:"+id }); len(used) != 3 {
			t.Errorf("activity %v", r.activity())
		}
		held(t, ai.call("run_action", two))
		r.wantWrites(2)
		ai.close()
	})

	t.Run("http methods", func(t *testing.T) {
		r := newApprovalRig(t, nil)
		ai := r.mcp()
		for _, m := range []string{"POST", "PUT", "PATCH", "DELETE", "post"} {
			held(t, ai.call(requestTool, in(map[string]any{"method": m, "path": "/tickets/1", "json": map[string]any{"note": "Checked"}})))
		}
		refused := []map[string]any{
			{"method": "POST", "path": "/tickets"},
			{"method": "GET", "path": "/tickets", "headers": map[string]any{"X-HTTP-Method-Override": "POST"}},
			{"method": "GET", "path": "/tickets", "headers": map[string]any{"x-http-method-override": "DELETE"}},
		}
		for _, input := range refused {
			if a := ai.call("read_"+requestTool, in(input)); !a.isErr {
				t.Errorf("the read tool sent %v: %s", input, a.text)
			}
		}
		if a := ai.call(requestTool, in(map[string]any{"method": "GET", "path": "/tickets"})); !a.isErr {
			t.Errorf("the change tool read: %s", a.text)
		}
		if got := r.pending(); len(got) != 5 {
			t.Fatalf("%d changes pending, want 5", len(got))
		}
		r.wantWrites(0)
		ai.close()
	})

	t.Run("dry_run", func(t *testing.T) {
		r := newApprovalRig(t, nil)
		ai := r.mcp()
		// input is a working input left open, so a case can add a key to it before closing it.
		input := `{"dn":"uid=mei.chen,ou=people,dc=example,dc=org","changes":{"description":{"op":"replace","values":["Reviewed"]}}`
		dryRuns := []string{
			`{"dry_run":true,"input":` + input + `,"dry_run":false}}`,
			`{"dry_run":false,"input":` + input + `},"dry_run":true}`,
		}
		for _, args := range dryRuns {
			if a := ai.callRaw(modifyTool, args); a.isErr {
				t.Errorf("dry run %s: %s", args, a.text)
			}
		}
		if got := r.pending(); len(got) != 0 {
			t.Fatalf("a dry run asked for approval: %v", got)
		}
		real := []string{
			`{"input":` + input + `,"dry_run":false}}`,
			`{"dry_run":true,"input":` + input + `},"dry_run":false}`,
			`{"dry_run":"true","input":` + input + `}}`,
			`{"dry_run":1,"input":` + input + `}}`,
			`{"dry_run":null,"input":` + input + `}}`,
		}
		for _, args := range real {
			if a := ai.callRaw(modifyTool, args); !a.isErr {
				t.Errorf("%s ran: %s", args, a.text)
			}
		}
		r.wantWrites(0)
		ai.close()
	})

	t.Run("workflow", func(t *testing.T) {
		r := newApprovalRig(t, nil)
		org := r.workflowOrg()
		ai := r.mcp()
		id := held(t, ai.call("run_workflow", workflowInput()))
		if runs, _ := org.runs(); runs != 0 {
			t.Fatalf("%d runs before an approval", runs)
		}
		dry := workflowInput()
		dry["dry_run"] = true
		ran(t, ai.call("run_workflow", dry))
		if runs, dryRuns := org.runs(); runs != 1 || dryRuns != 1 {
			t.Fatalf("%d runs, %d dry, after a dry run", runs, dryRuns)
		}
		r.approve(id)
		ran(t, ai.call("run_workflow", workflowInput()))
		held(t, ai.call("run_workflow", workflowInput()))
		if runs, dryRuns := org.runs(); runs != 2 || dryRuns != 1 {
			t.Fatalf("%d runs, %d dry, want 2 and 1", runs, dryRuns)
		}
		ai.close()
	})
}

// On a machine enrolled in an organisation that wants its approvers to approve the changes AI
// tools make, turning the machine's own approve_changes lock off skips nothing.
func TestApprovalOrgRuleCannotBeSkipped(t *testing.T) {
	setup := func(t *testing.T, exempt bool) (*approvalRig, *orgApprovals) {
		r := newApprovalRig(t, map[string]string{"INCENTRU_APPROVE_CHANGES": "false"})
		enrolMachine(t, r.dir)
		rule := &agentv2.AiChanges{RequireApproval: true}
		if exempt {
			store, err := local.Open(r.dir)
			if err != nil {
				t.Fatal(err)
			}
			data, err := store.Load()
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range data.Connections {
				rule.ExemptConnections = append(rule.ExemptConnections, c.ID)
			}
		}
		raw, err := protojson.Marshal(rule)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(r.dir, agent.AIChangesInForceFile), raw)
		return r, &orgApprovals{}
	}
	localKept := func(r *approvalRig) int {
		found, _ := filepath.Glob(filepath.Join(r.dir, approval.Dir, "*", "*.json"))
		return len(found)
	}

	t.Run("not signed in to the organisation", func(t *testing.T) {
		r, _ := setup(t, false)
		ai := r.mcp()
		if a := ai.call(modifyTool, modifyInput("Reviewed")); !a.isErr {
			t.Fatalf("ran: %s", a.text)
		}
		r.wantWrites(0)
		ai.close()
	})
	t.Run("held for the organisation's approver", func(t *testing.T) {
		r, org := setup(t, false)
		org.serve(t, r.dir)
		ai := r.mcp()
		a := ai.call(modifyTool, modifyInput("Reviewed"))
		if !a.isErr || !strings.Contains(a.text, "organisation needs an approver") || !strings.Contains(a.text, "https://console.example/approvals/req-1") {
			t.Fatalf("not held for the organisation: %s", a.text)
		}
		if org.asked() != 1 {
			t.Fatalf("the organisation was asked %d times", org.asked())
		}
		if n := localKept(r); n != 0 {
			t.Fatalf("%d changes kept for the local lock that is off", n)
		}
		r.wantWrites(0)
		ai.close()
	})
	t.Run("the rule cannot be read", func(t *testing.T) {
		r, org := setup(t, false)
		org.serve(t, r.dir)
		writeFile(t, filepath.Join(r.dir, agent.AIChangesInForceFile), []byte("{not json"))
		ai := r.mcp()
		if a := ai.call(modifyTool, modifyInput("Reviewed")); !a.isErr {
			t.Fatalf("ran: %s", a.text)
		}
		r.wantWrites(0)
		ai.close()
	})
	t.Run("an exempt connection", func(t *testing.T) {
		r, org := setup(t, true)
		org.serve(t, r.dir)
		ai := r.mcp()
		ran(t, ai.call(modifyTool, modifyInput("Reviewed")))
		if org.asked() != 0 {
			t.Fatalf("the organisation was asked %d times", org.asked())
		}
		r.wantWrites(1)
		ai.close()
	})
}

// enrolMachine makes dir the state directory of a machine enrolled in an organisation.
func enrolMachine(t *testing.T, dir string) {
	t.Helper()
	store, err := identity.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	state, err := identity.New("https://cp.test", "agt_1")
	if err != nil {
		t.Fatal(err)
	}
	state.AgentID, state.Current.Chain = "agt_1", [][]byte{{1}}
	if err := store.Save(state); err != nil {
		t.Fatal(err)
	}
}

// orgApprovals is the organisation's InCentru Cloud, as far as approving changes goes: every
// change needs an approver, and none has approved yet.
type orgApprovals struct {
	mu    sync.Mutex
	posts int
}

// serve connects the machine at dir to the organisation with an API token.
func (o *orgApprovals) serve(t *testing.T, dir string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o.mu.Lock()
		defer o.mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/ai-changes":
			o.posts++
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"required":true,"id":"req-1","status":"pending","expires_at":"`+
				time.Now().Add(time.Hour).UTC().Format(time.RFC3339)+`","link":"https://console.example/approvals/req-1"}`)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/ai-changes/"):
			_, _ = io.WriteString(w, `{"id":"req-1","status":"pending"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	store, err := local.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := saveWorkflows(dir, store, srv.URL, "inc_pat_example"); err != nil {
		t.Fatal(err)
	}
}

func (o *orgApprovals) asked() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.posts
}

// Two decisions sent at once on one change: one is taken, the other is turned down, and the change
// keeps the one taken.
func TestApprovalClientDecisionsDoNotRace(t *testing.T) {
	r := newApprovalRig(t, nil)
	ai := r.mcp()
	for range 5 {
		id := held(t, ai.call(modifyTool, modifyInput("Reviewed "+approval.NewID())))
		decisions := []string{"approve", "reject"}
		status := make([]int, 2)
		var wg sync.WaitGroup
		for i, d := range decisions {
			wg.Add(1)
			go func() {
				defer wg.Done()
				req, _ := http.NewRequest("POST", r.base+"/api/approvals/"+id, strings.NewReader(`{"decision":"`+d+`"}`))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Authorization", "Bearer "+r.session)
				if resp, err := http.DefaultClient.Do(req); err == nil {
					status[i] = resp.StatusCode
					resp.Body.Close()
				}
			}()
		}
		wg.Wait()
		taken := -1
		for i, s := range status {
			if s == http.StatusOK {
				taken = i
			} else if s != http.StatusConflict {
				t.Fatalf("%s: %d", decisions[i], s)
			}
		}
		if taken < 0 || status[0] == status[1] {
			t.Fatalf("statuses %v, want one 200 and one 409", status)
		}
		want := map[string]string{"approve": "approved", "reject": "rejected"}[decisions[taken]]
		if s := r.state(id); s != want {
			t.Fatalf("%s was taken, but the change is %s", decisions[taken], s)
		}
	}
	r.wantWrites(0)
	ai.close()
}

// closeTicketAction asks to add an action to the demo helpdesk.
func closeTicketAction() map[string]any {
	return map[string]any{"connection": demoAPIName, "need": "close a ticket", "key": "close_ticket", "action": map[string]any{
		"title":       "Close a ticket",
		"description": "Closes an open ticket.",
		"input_schema": map[string]any{"type": "object", "required": []any{"id"},
			"properties": map[string]any{"id": map[string]any{"type": "integer", "description": "The ticket's number."}}},
		"require":       []any{"id"},
		"requests":      []any{map[string]any{"name": "t", "method": "PATCH", "path": "'/tickets/' + seg(input.id)", "json": "{'state': 'closed'}"}},
		"output":        "{'id': r.t.body.id}",
		"output_schema": map[string]any{"type": "object", "properties": map[string]any{"id": map[string]any{"type": "integer"}}},
		"classes":       map[string]any{"id": "identifier"},
		"undo":          false,
	}}
}
