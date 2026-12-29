// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/copies"
	"github.com/InCentru/incentru/internal/local"
)

func withResult(r contract.Routine, d contract.DoResult) contract.Routine {
	r.Do = append(r.Do, contract.Do{Result: &d})
	return r
}

// mailing has the office send email through its directory, and AI tools see logins but not names.
func mailing(t *testing.T, more string) (*office, string) {
	o, id := newOffice(t, more)
	o.e.cfg.Reach = func() local.Reach {
		return local.Reach{Ways: []local.ReachWay{{ID: "m", Kind: local.ReachEmail, Connection: "c1", To: []string{"it@example.org"}}}}
	}
	o.e.cfg.Visible = func(_, path string, _ bool) bool { return strings.HasSuffix(path, "login") }
	return o, id
}

func (o *office) list(r *Run) string {
	o.t.Helper()
	b, err := os.ReadFile(filepath.Join(o.dir, ListsDir, r.List))
	if err != nil {
		o.t.Fatalf("no list in %s: %s", r.State, said(r))
	}
	return string(b)
}

func attached(t *testing.T, mail map[string]any) string {
	t.Helper()
	files, _ := mail["attachments"].([]any)
	if len(files) != 1 {
		t.Fatalf("attached: %v", mail)
	}
	data, _ := files[0].(map[string]any)["data"].(string)
	b, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const namedResult = `,"result":{"columns":[{"name":"Login","value":{"item":"login"}},{"name":"Who","value":{"text":"Person {item.login}"}},{"name":"Today","value":{"text":"{today}"}}]}`

func TestARoutineSavesAndMailsWhatItsTaskDid(t *testing.T) {
	o, id := mailing(t, namedResult)
	if _, err := o.e.Save(t.Context(), withResult(nightly(id, false, atMost(3)), contract.DoResult{Save: "leavers", Email: true})); err != nil {
		t.Fatal(err)
	}
	o.e.cfg.Visible = func(_, path string, _ bool) bool { return false }
	o.set1(18, 20)
	o.tick()
	o.night()
	r := o.last()
	if r.State != StateDone || o.on() != 18 || r.List != "leavers.csv" || r.ListCopy == "" || r.After != nil {
		t.Fatalf("%s, %d accounts, list %q: %s", r.State, o.on(), r.List, said(r))
	}
	list := o.list(r)
	if strings.Contains(list, "u18") || strings.Contains(list, "Person") || strings.Count(list, "Changed") != 2 || !strings.Contains(list, "Login,Who,Today,What happened,Why") {
		t.Errorf("the list: %s", list)
	}
	if len(o.mail) != 1 || o.mail[0]["to"] != "it@example.org" || attached(t, o.mail[0]) != list || !strings.Contains(o.mail[0]["body"].(string), "Changed: 2") {
		t.Fatalf("mail: %v", o.mail)
	}
	// Only this computer can put the values back.
	c, err := copies.NewStore(o.dir, o.e.cfg.Env).Load(r.ListCopy)
	if err != nil || len(c.Table) != 4 {
		t.Errorf("the copy: %+v %v", c, err)
	}
	if p, err := o.e.ListPath(r.List); err != nil || p == "" {
		t.Errorf("the app cannot open it: %v", err)
	}
	if st, _ := o.e.st.state(); len(st.Parked) != 0 {
		t.Errorf("it still waits: %v", st.Parked)
	}

	// The next one takes its place, and says when nothing had to change.
	o.night()
	if r = o.last(); r.State != StateDone || !strings.Contains(said(r), "There is no result: nothing had to change.") {
		t.Errorf("with nothing to do: %s: %s", r.State, said(r))
	}
}

func TestAResultAsItIs(t *testing.T) {
	o, id := mailing(t, namedResult)
	o.e.cfg.Visible = nil
	if _, err := o.e.Save(t.Context(), withResult(nightly(id, false, atMost(3)), contract.DoResult{Save: "leavers", Format: "xlsx", Email: true, To: []string{"boss@example.org"}, AsTheyAre: true})); err != nil {
		t.Fatal(err)
	}
	o.set1(19, 20)
	o.tick()
	o.night()
	r := o.last()
	if r.List != "leavers.xlsx" || r.ListCopy != "" || !strings.HasPrefix(o.list(r), "PK") || len(o.mail) != 1 || o.mail[0]["to"] != "boss@example.org" {
		t.Fatalf("list %q, mail %v: %s", r.List, o.mail, said(r))
	}
	if strings.Contains(o.mail[0]["body"].(string), "replaced") {
		t.Errorf("it says values are replaced: %s", o.mail[0]["body"])
	}
}

// What cannot be told, or did not work, never leaves as it is.
func TestAResultHidesWhatAIToolsDoNotGet(t *testing.T) {
	o, id := mailing(t, `,"result":{"columns":[{"name":"Login","value":{"item":"login"}},{"name":"Who","value":{"text":"Of {item.login}"}},{"name":"Off","value":{"from":{"step":"off","value":"note"}}}]}`)
	if _, err := o.e.Save(t.Context(), withResult(nightly(id, false, atMost(3)), contract.DoResult{Save: "leavers", Email: true})); err != nil {
		t.Fatal(err)
	}
	o.set1(18, 20)
	o.fail = "Jane Unknown is an administrator"
	o.tick()
	o.night()
	r := o.last()
	list := o.list(r)
	if !strings.Contains(list, "u18") || !strings.Contains(list, "Of u19") || strings.Contains(list, "Unknown") || strings.Count(list, "Failed") != 2 || !strings.Contains(list, "[value 1]") {
		t.Errorf("the list: %s", list)
	}
	body := o.mail[0]["body"].(string)
	if strings.Contains(body, "Unknown") || !strings.Contains(body, "- u18, Of u18, Failed, [value 1]") {
		t.Errorf("the mail: %s", body)
	}
}

func TestAResultWaitsForItsTaskAlsoAfterARestart(t *testing.T) {
	o, id := mailing(t, namedResult)
	if _, err := o.e.Save(t.Context(), withResult(nightly(id, false, atMost(3)), contract.DoResult{Save: "leavers"})); err != nil {
		t.Fatal(err)
	}
	o.set1(18, 20)
	o.tick()
	hold := make(chan struct{})
	o.mu.Lock()
	o.busy = hold
	o.mu.Unlock()
	o.set(o.clock().Add(24 * time.Hour))
	o.tick()
	o.e.WaitApart()
	r := o.last()
	kept, err := o.e.st.run(r.ID)
	if err != nil || r.State != StateRunning || kept.After == nil || kept.After.Next != 1 || r.List != "" {
		t.Fatalf("it does not wait: %+v %v", kept, err)
	}
	o.tick() // the task still goes on
	o.e.WaitApart()
	if r = o.last(); r.State != StateRunning {
		t.Fatalf("it went on without its task: %s: %s", r.State, said(r))
	}
	o.e = New(o.e.cfg) // another incentru, or the next one
	o.tick()
	o.e.WaitApart()
	if r = o.last(); r.State != StateRunning {
		t.Fatalf("a restart ends it: %s: %s", r.State, said(r))
	}
	close(hold)
	o.tasks.WaitAll(t.Context())
	done, err := o.e.Finish(t.Context(), r)
	if err != nil || done.State != StateDone || done.List != "leavers.csv" {
		t.Fatalf("%+v %v", done, err)
	}
}

func TestAResultStepIsChecked(t *testing.T) {
	task := contract.Do{Task: &contract.DoTask{ID: "own:x"}}
	for want, do := range map[string][]contract.Do{
		"after the task":     {{Result: &contract.DoResult{Save: "x"}}, task},
		"a name to save":     {task, {Result: &contract.DoResult{}}},
		"lower-case letters": {task, {Result: &contract.DoResult{Save: "../x"}}},
		"csv or xlsx":        {task, {Result: &contract.DoResult{Save: "x", Format: "pdf"}}},
		"has email too":      {task, {Result: &contract.DoResult{Save: "x", To: []string{"a@example.org"}}}},
	} {
		r := nightly("own:x", true)
		r.Do = do
		if err := Check(r); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}
