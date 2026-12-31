// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/mailfind"
	"github.com/InCentru/incentru/internal/routines"
	"github.com/InCentru/incentru/internal/tasks"
)

// testMailbox is the mail server of INCENTRU_TEST_SMTP_TLS, whose mailbox can be read.
type testMailbox struct {
	CA, TLS, Username, Password string
	port                        int
	api                         string
}

// newTestMailbox runs the rest of the test in a process that trusts the server's certificate, and gives
// nil here.
func newTestMailbox(t *testing.T) *testMailbox {
	t.Helper()
	raw := os.Getenv("INCENTRU_TEST_SMTP_TLS")
	if raw == "" {
		t.Skip("INCENTRU_TEST_SMTP_TLS is not set")
	}
	m := &testMailbox{}
	if err := json.Unmarshal([]byte(raw), m); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("SSL_CERT_FILE") != m.CA {
		self, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(self, "-test.run=^"+t.Name()+"$", "-test.v")
		cmd.Env = append(os.Environ(), "SSL_CERT_FILE="+m.CA)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		t.Logf("%s", out)
		return nil
	}
	parts := strings.Split(m.TLS, ":")
	if len(parts) != 3 {
		t.Fatalf("the server is %q", m.TLS)
	}
	m.port, _ = strconv.Atoi(parts[1])
	m.api = "http://" + net.JoinHostPort(parts[0], parts[2]) + "/api/v1/"
	return m
}

func (m *testMailbox) get(t *testing.T, path string, v any) []byte {
	t.Helper()
	res, err := http.Get(m.api + path)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("%s: %d %v", path, res.StatusCode, err)
	}
	if v != nil {
		if err := json.Unmarshal(b, v); err != nil {
			t.Fatal(err)
		}
	}
	return b
}

// sent are the messages to the address since the last time, each with its attached files.
func (m *testMailbox) sent(t *testing.T, to string, seen map[string]bool) []string {
	t.Helper()
	var list struct{ Messages []struct{ ID string } }
	m.get(t, "search?query="+"to:"+to, &list)
	var out []string
	for _, x := range list.Messages {
		if seen[x.ID] {
			continue
		}
		seen[x.ID] = true
		var one struct {
			Subject, Text string
			Attachments   []struct{ PartID, FileName string }
		}
		m.get(t, "message/"+x.ID, &one)
		text := one.Subject + "\n" + one.Text
		for _, a := range one.Attachments {
			text += "\n[" + a.FileName + "]\n" + string(m.get(t, "message/"+x.ID+"/part/"+a.PartID, nil))
		}
		out = append(out, text)
	}
	return out
}

// TestNightlySync runs examples/scripts/9-nightly-sync for five nights on Example Org, with a database for
// its staff and a mailbox for its result.
func TestNightlySync(t *testing.T) {
	if os.Getenv("INCENTRU_TEST_SQL") == "" {
		t.Skip("INCENTRU_TEST_SQL is not set")
	}
	mail := newTestMailbox(t)
	if mail == nil {
		return
	}
	ctx := context.Background()
	r := exampleOrg(t)
	database := testDatabase(t, r)
	if database == nil {
		t.Skip("INCENTRU_TEST_SQL has no PostgreSQL server")
	}
	dir := filepath.Join("..", "..", "examples", "scripts", "9-nightly-sync")
	for statement := range strings.SplitSeq(string(readScriptExampleFile(t, filepath.Join(dir, "staff.sql"))), ";") {
		if strings.TrimSpace(statement) != "" {
			database(statement)
		}
	}
	got, err := client.SetUpEmail(ctx, r.ops, &sync.Mutex{}, client.EmailEdit{Address: "incentru@example.org", Password: mail.Password, Tell: true,
		Send: &mailfind.Server{Host: "localhost", Port: mail.port, Security: "tls", User: mail.Username}})
	if err != nil || got.Problem != nil {
		t.Fatalf("%+v %v", got, err)
	}

	// An address of this test alone, since others use the mailbox.
	to := "it-" + base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(time.Now().UnixNano(), 36))) + "@example.org"
	to = strings.ToLower(to)
	routine := strings.Replace(string(readScriptExampleFile(t, filepath.Join(dir, "routine.json"))), "it@example.org", to, 1)
	writeState(t, filepath.Join(r.ops.directory, tasks.FilesDir), "nightly-sync.json", string(readScriptExampleFile(t, filepath.Join(dir, "task.json"))))
	writeState(t, filepath.Join(r.ops.directory, routines.FilesDir), "nightly-sync.json", routine)

	te, err := r.ops.taskEngine()
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := routineConfig(r.ops.directory, r.ops.locksFile, r.ops.getenv, r.ops.log, te, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	now = time.Date(now.Year(), now.Month(), now.Day(), 1, 0, 0, 0, time.Local)
	cfg.Now = func() time.Time { return now }
	r.ops.now = cfg.Now
	if cfg.Approvals, err = approval.New(r.ops.directory, cfg.Env, cfg.Now); err != nil {
		t.Fatal(err)
	}
	e := routines.New(cfg)
	r.ops.tasksMu.Lock()
	r.ops.routines, r.ops.routinesKeyed = e, true
	r.ops.tasksMu.Unlock()
	settle := func() {
		t.Helper()
		for range 40 {
			if err := e.Tick(ctx); err != nil {
				t.Fatal(err)
			}
			e.WaitApart()
			te.WaitAll(ctx)
			if !slices.ContainsFunc(e.Runs(""), func(x *routines.Run) bool { return x.State == routines.StateRunning }) {
				return
			}
		}
		t.Fatal("the run does not end")
	}
	settle()
	now = now.Add(90 * time.Minute) // half past two
	night := func() (*routines.Run, string) {
		t.Helper()
		settle()
		runs := e.Runs("nightly-sync")
		if len(runs) == 0 {
			t.Fatal("it did not run")
		}
		return runs[0], nightSaid(runs[0])
	}
	seen := map[string]bool{}
	accounts := func() string {
		t.Helper()
		on := scriptResultRows(r, scriptRead{scriptAction{System: "staff-directory", Action: "search", Input: map[string]any{
			"filter": "(&(departmentNumber=Sales)(!(pwdAccountLockedTime=*)))", "attributes": []any{"uid"}}}, scriptTable{Columns: []string{"Uid"}}})
		var out []string
		for _, x := range on {
			out = append(out, x[0])
		}
		return strings.Join(out, " ")
	}
	if got := accounts(); got != "amara.okafor daniel.mensah felix.novak" {
		t.Fatalf("before: %s", got)
	}

	// The first night makes the new account and turns off the one of who left.
	run, said := night()
	const synced = "amara.okafor felix.novak ida.larsen"
	if got := accounts(); run.State != routines.StateDone || got != synced {
		t.Fatalf("the first night: %s, %s: %s", run.State, got, said)
	}
	mails := mail.sent(t, to, seen)
	if len(mails) != 1 || !strings.Contains(mails[0], "[sales-accounts.csv]") || !strings.Contains(mails[0], "What happened") {
		t.Fatalf("the mail of the first night: %q: %s", mails, said)
	}
	for _, value := range []string{"ida", "Larsen", "daniel", "Mensah", "amara", "Okafor", "Sales Assistant"} {
		if strings.Contains(mails[0], value) {
			t.Errorf("the mail holds %q: %s", value, mails[0])
		}
	}

	// The second finds nothing to do.
	now = now.Add(24 * time.Hour)
	if run, said = night(); run.State != routines.StateDone || !strings.Contains(said, "nothing had to change") || accounts() != synced {
		t.Fatalf("the second night: %s: %s", run.State, said)
	}

	// The staff table is empty.
	database("CREATE TABLE kept AS SELECT * FROM staff")
	database("DELETE FROM staff")
	now = now.Add(24 * time.Hour)
	if run, said = night(); run.State != routines.StateFailed || !strings.Contains(said, "Staff has no rows, so nothing was done.") || accounts() != synced {
		t.Fatalf("an empty table: %s, %s: %s", run.State, accounts(), said)
	}

	// Half of it is missing.
	database("INSERT INTO staff SELECT * FROM kept WHERE uid IN ('priya.nair', 'amara.okafor')")
	now = now.Add(24 * time.Hour)
	if run, said = night(); run.State != routines.StateWaiting || !strings.Contains(said, "stopped before it changed anything. 2 would be turned off. At most 30% of the list is allowed.") || accounts() != synced {
		t.Fatalf("half a table: %s, %s: %s", run.State, accounts(), said)
	}
	d, err := r.ops.Approval(ctx, run.ApprovalID)
	if err != nil || !strings.HasPrefix(d.Stopped, "2 would be turned off.") || d.RoutineID != "nightly-sync" || len(d.Runs) < 2 {
		t.Fatalf("what waits: %v %+v", err, d)
	}
	if len(d.Comparisons) != 1 || len(d.Comparisons[0].Rows) != 1 || !slices.Equal(d.Comparisons[0].Rows[0], []string{"0", "3", "0", "2", "0"}) || len(d.Comparisons[0].Parts) != 2 {
		t.Fatalf("the comparison before approval: %+v", d.Comparisons)
	}
	if again := mail.sent(t, to, seen); len(again) != 0 {
		t.Errorf("mail about nights that changed nothing: %q", again)
	}

	// Somebody says yes to it, with the values as they are in the mail.
	writeState(t, filepath.Join(r.ops.directory, routines.FilesDir), "nightly-sync.json", strings.Replace(routine, `"save":`, `"as_they_are": true, "save":`, 1))
	if _, err := r.ops.DecideApproval(ctx, run.ApprovalID, true, ""); err != nil {
		t.Fatal(err)
	}
	if run, said = night(); run.State != routines.StateDone || accounts() != "amara.okafor" {
		t.Fatalf("after the yes: %s, %s: %s", run.State, accounts(), said)
	}
	if mails = mail.sent(t, to, seen); len(mails) != 1 || !strings.Contains(mails[0], "felix.novak") {
		t.Errorf("the mail after the yes: %q", mails)
	}
}

func nightSaid(r *routines.Run) string {
	var out []string
	for _, m := range r.Did {
		out = append(out, m.In(i18n.English, nil))
	}
	return strings.Join(out, "\n")
}
