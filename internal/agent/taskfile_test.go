// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rundata"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/tasks"
)

const fileModule = `{"contract":1,"key":"desk","name":"Example Desk","kind":"builtin","version":"1","language":10,
"actions":{
 "note":{"title":"Add a note","undo":"unnote","input_schema":{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}},
 "unnote":{"title":"Take a note back"},
 "reset":{"title":"Set password","undo":false,"input_schema":{"type":"object","properties":{"id":{"type":"string"},"password":{"type":"string"}},"required":["id","password"]}},
 "list":{"title":"List notes","read_only":true,"input_schema":{"type":"object","properties":{"id":{"type":"string"}}},"output_schema":{"type":"object","properties":{"rows":{"type":"array","items":{"type":"object","properties":{"id":{"type":"string"}}}}}}}
}}`
const plainFile = `{"name":"Notes","systems":{"desk":{"integration":"desk"}},"inputs":[{"key":"who","type":"text","label":"Who"}],"steps":[
 {"key":"first","system":"desk","action":"note","input":{"id":{"ask":"who"}}},
 {"key":"second","system":"desk","action":"note","input":{"id":{"always":"second"}}}]}`
const blockFile = `{"version":2,"name":"Notes","systems":{"desk":{"integration":"desk"}},"tables":[{"key":"people","label":"People","columns":[{"key":"uid","label":"Identifier","required":true}]}],
 "steps":[{"key":"notes","each":{"table":"people","steps":[{"key":"say","system":"desk","action":"note","input":{"id":{"text":"{item.uid}"}}}]}}]}`

type noteDesk struct {
	m                *contract.Module
	mu               sync.Mutex
	changes          []string
	offices          []string
	entered, release chan struct{}
	refuse           func(action string) error
}

func (d *noteDesk) Module() *contract.Module     { return d.m }
func (d *noteDesk) Manifest() connector.Manifest { return connector.ManifestOf(d.m) }
func (d *noteDesk) Invoke(ctx context.Context, c connector.Call) (fileObject, error) {
	if c.Action == "list" {
		return fileObject{"rows": []any{fileObject{"id": "a"}, fileObject{"id": "b"}}}, nil
	}
	if c.Action == "reset" && c.Input["password"] != "secret-to-restore" {
		return nil, fmt.Errorf("missing password")
	}
	if d.refuse != nil {
		if err := d.refuse(c.Action); err != nil {
			return nil, err
		}
	}
	d.mu.Lock()
	d.changes = append(d.changes, fmt.Sprint(c.Action, " ", c.Input["id"]))
	if office, ok := c.Connection["office"].(string); ok {
		d.offices = append(d.offices, office)
	}
	wait := d.entered != nil && len(d.changes) == 1
	d.mu.Unlock()
	if wait {
		close(d.entered)
		<-d.release
	}
	return fileObject{}, nil
}

type fileStream struct {
	*Agent
	out  chan *agentv2.AgentMessage
	desk *noteDesk
	f    *agentv2.TaskFile
	logs bytes.Buffer
	seq  int
}

func testFileStream(t *testing.T, file string) *fileStream {
	t.Helper()
	m, err := contract.Parse([]byte(fileModule))
	if err != nil {
		t.Fatal(err)
	}
	d := &noteDesk{m: m}
	st := &fileStream{desk: d, f: &agentv2.TaskFile{RunKey: "example", File: []byte(file), Systems: []*agentv2.TaskSystem{{System: "desk", Connector: "desk", Name: "Desk", Connection: &agentv2.Connection{Id: "abc", ConfigJson: []byte("{}")}}}}}
	if file == plainFile {
		st.f.AnswersJson = []byte(`{"who":"private-example-value"}`)
	} else {
		st.f.TablesJson = []byte(`{"people":[{"uid":"private-example-value"},{"uid":"second"}]}`)
	}
	st.Agent, st.out = keyHolder(t, "agt_1", Config{StateDir: t.TempDir(), Registry: connector.NewRegistry(d), Log: slog.New(slog.NewTextHandler(&st.logs, nil))})
	if err = st.setOrgKey(secrets.NewOrgKey()); err != nil {
		t.Fatal(err)
	}
	return st
}

func (s *fileStream) sendFile(t *testing.T, op agentv2.TaskFile_Op, seal bool) string {
	t.Helper()
	s.seq++
	id := fmt.Sprint("task-", s.seq)
	f := proto.CloneOf(s.f)
	f.Op = op
	as := assign(id, nil)
	as.Task.Kind = &agentv2.Task_TaskFile{TaskFile: f}
	as.Task.SealRunData = seal
	if err := s.handle(&agentv2.ControlMessage{Kind: &agentv2.ControlMessage_Assign{Assign: as}}); err != nil {
		t.Fatal(err)
	}
	return id
}

func (s *fileStream) receive(t *testing.T) *agentv2.Result {
	t.Helper()
	select {
	case msg := <-s.out:
		if msg.GetLockRefused() != nil {
			return s.receive(t)
		}
		r := msg.GetResult()
		if r == nil {
			t.Fatalf("expected a result, got %v", msg)
		}
		if err := s.handle(&agentv2.ControlMessage{Kind: &agentv2.ControlMessage_ResultAck{ResultAck: &agentv2.ResultAck{TaskId: r.TaskId, Attempt: 1}}}); err != nil {
			t.Fatal(err)
		}
		return r
	case <-time.After(5 * time.Minute):
		t.Fatal("no reply")
	}
	return nil
}

func (s *fileStream) op(t *testing.T, op agentv2.TaskFile_Op, seal bool) fileObject {
	t.Helper()
	s.sendFile(t, op, seal)
	r := s.receive(t)
	if r.GetSucceeded() == nil {
		t.Fatalf("%v: %v", op, r)
	}
	raw := r.GetSucceeded().OutputJson
	var o fileObject
	if err := json.Unmarshal(raw, &o); err != nil {
		t.Fatal(err)
	}
	if seal {
		checkPrivate(t, r)
		blobs := opened(t, s.orgKeys().cur().run, r.GetSucceeded().Sealed)
		for _, k := range []string{"preview", "rows", "things"} {
			if o[k] == nil {
				continue
			}
			var v any
			if err := json.Unmarshal([]byte(blobs[markerIn(t, o[k])]), &v); err != nil {
				t.Fatal(err)
			}
			o[k] = v
		}
	}
	return o
}

func checkPrivate(t *testing.T, msg proto.Message) {
	t.Helper()
	raw, _ := proto.Marshal(msg)
	if bytes.Contains(raw, []byte("private-example-value")) {
		t.Fatal("run data in clear")
	}
}

func TestTaskFileStream(t *testing.T) {
	for _, file := range []string{plainFile, blockFile} {
		s := testFileStream(t, file)
		if d := s.op(t, agentv2.TaskFile_OP_DESCRIBE, false); len(d["problems"].([]any)) != 0 || len(s.desk.changes) != 0 {
			t.Fatal(d)
		}
		check := s.op(t, agentv2.TaskFile_OP_CHECK, true)
		s.f.Binding = check["binding"].(string)
		if len(s.f.Binding) != 64 || check["changes"] != float64(2) || len(s.desk.changes) != 0 {
			t.Fatal(check)
		}
		for _, row := range check["things"].(fileObject)["rows"].([]any) {
			if _, ok := row.(fileObject)["system"]; ok {
				t.Fatalf("unexpected system on a row of a single-target step: %v", row)
			}
		}
		for range 2 {
			start := s.op(t, agentv2.TaskFile_OP_START, true)
			if start["state"] != "done" || len(s.desk.changes) != 2 || start["undo"] != "yes" {
				t.Fatal(start, s.desk.changes)
			}
		}
		s.f.Undo = &agentv2.TaskUndo{Numbers: []uint32{2}}
		for range 2 {
			undo := s.op(t, agentv2.TaskFile_OP_UNDO, true)
			if undo["state"] != "undone" || len(s.desk.changes) != 3 || s.desk.changes[2] != "unnote second" {
				t.Fatal(undo, s.desk.changes)
			}
		}
		s.f.Undo = nil
		undo := s.op(t, agentv2.TaskFile_OP_UNDO, false)
		if undo["state"] != "undone" || len(s.desk.changes) != 4 {
			t.Fatal(undo, s.desk.changes)
		}
	}
}

func TestTaskFileNamesRowsByTableID(t *testing.T) {
	file := strings.Replace(blockFile, `"columns":[`, `"id":"uid","columns":[{"key":"dept","label":"Department"},`, 1)
	s := testFileStream(t, file)
	s.f.TablesJson = []byte(`{"people":[{"uid":"ana","dept":"Sales"},{"uid":"bo","dept":"Sales"}]}`)
	for _, op := range []agentv2.TaskFile_Op{agentv2.TaskFile_OP_CHECK, agentv2.TaskFile_OP_START, agentv2.TaskFile_OP_UNDO} {
		got := s.op(t, op, true)
		if op == agentv2.TaskFile_OP_CHECK {
			s.f.Binding = got["binding"].(string)
		}
		rows := got["things"].(fileObject)["rows"].([]any)
		if len(rows) != 2 || rows[0].(fileObject)["name"] != "ana" || rows[1].(fileObject)["name"] != "bo" {
			t.Fatalf("%s rows: %v", op, rows)
		}
	}
}

func TestTaskFileCancelAndResume(t *testing.T) {
	for _, file := range []string{plainFile, blockFile} {
		s := testFileStream(t, file)
		s.f.Binding = s.op(t, agentv2.TaskFile_OP_CHECK, false)["binding"].(string)
		d := s.desk
		d.entered, d.release = make(chan struct{}), make(chan struct{})
		id := s.sendFile(t, agentv2.TaskFile_OP_START, true)
		select {
		case <-d.entered:
		case <-time.After(5 * time.Second):
			t.Fatal("no change")
		}
		s.sendStatus()
		status := (<-s.out).GetStatus()
		checkPrivate(t, status)
		if len(status.Tasks) != 1 || len(status.Tasks[0].ProgressJson) == 0 {
			t.Fatal(status)
		}
		if file == plainFile {
			s.expireLeases(time.Now().Add(time.Hour))
		} else {
			_ = s.handle(&agentv2.ControlMessage{Kind: &agentv2.ControlMessage_Cancel{Cancel: &agentv2.Cancel{TaskId: id, Attempt: 1}}})
		}
		close(d.release)
		stopped := s.receive(t)
		checkPrivate(t, stopped)
		if len(stopped.GetCancelled().GetSealed()) != 2 {
			t.Fatal(stopped)
		}
		old := s.orgKeys().cur()
		s.Agent, s.out = keyHolder(t, "agt_1", s.cfg)
		if err := s.setOrgKey(old.material); err != nil {
			t.Fatal(err)
		}
		start := s.op(t, agentv2.TaskFile_OP_START, true)
		if start["state"] != "done" || len(d.changes) != 2 || !slices.Contains(d.changes, "note second") {
			t.Fatal(start, d.changes)
		}
		if bytes.Contains(s.logs.Bytes(), []byte("private-example-value")) {
			t.Fatal("data in log")
		}
		err := filepath.WalkDir(s.cfg.StateDir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := os.ReadFile(path)
			if bytes.Contains(b, []byte("private-example-value")) {
				t.Fatalf("data in %s", path)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestTaskFileBrakeAndNewBinding(t *testing.T) {
	s := testFileStream(t, plainFile)
	s.f.StopIfJson = []byte(`[{"more_than":1}]`)
	check := s.op(t, agentv2.TaskFile_OP_CHECK, false)
	if check["brake"] == nil {
		t.Fatal(check)
	}
	s.f.Binding = check["binding"].(string)
	// Lose the in-memory plan. The same check must still hit the brake.
	old := s.orgKeys().cur()
	s.Agent, s.out = keyHolder(t, "agt_1", s.cfg)
	if err := s.setOrgKey(old.material); err != nil {
		t.Fatal(err)
	}
	s.sendFile(t, agentv2.TaskFile_OP_START, true)
	if r := s.receive(t); r.GetFailed().GetError().GetCode() != agentv2.ErrorCode_ERROR_CODE_CONFLICT || !r.GetFailed().NoSideEffects {
		t.Fatal(r)
	}
	s.f.AnswersJson = []byte(`{"who":"updated"}`)
	again := s.op(t, agentv2.TaskFile_OP_START, true)
	if again["state"] != "again" || len(s.desk.changes) != 0 {
		t.Fatal(again)
	}
	s.f.Binding = again["check"].(fileObject)["binding"].(string)
	s.f.ReleaseBrake = true
	s.op(t, agentv2.TaskFile_OP_START, false)
	if !slices.Contains(s.desk.changes, "note updated") {
		t.Fatal(s.desk.changes)
	}
	store, err := s.fileStore(fileID(s.f.RunKey), false)
	if err != nil {
		t.Fatal(err)
	}
	run, err := store.Load(fileID(s.f.RunKey))
	if err != nil {
		t.Fatal(err)
	}
	run.Finished = time.Now().Add(-tasks.UndoFor - time.Hour)
	if err = store.Save(run); err != nil {
		t.Fatal(err)
	}
	s.sendFile(t, agentv2.TaskFile_OP_UNDO, false)
	if r := s.receive(t); r.GetFailed().GetError().GetCode() != agentv2.ErrorCode_ERROR_CODE_NOT_FOUND {
		t.Fatal(r)
	}
}

// again starts the node anew on the same folder and with the same key.
func (s *fileStream) again(t *testing.T) {
	t.Helper()
	old := s.orgKeys().cur()
	s.Agent, s.out = keyHolder(t, "agt_1", s.cfg)
	if err := s.setOrgKey(old.material); err != nil {
		t.Fatal(err)
	}
}

func TestTaskFileBrakeOverEveryKindAndList(t *testing.T) {
	s := testFileStream(t, plainFile)
	s.f.StopIfJson = []byte(`[{"more_than":1}]`)
	b := s.op(t, agentv2.TaskFile_OP_CHECK, false)["brake"].(fileObject)
	for _, k := range []string{"of", "step", "read"} {
		if v, there := b[k]; !there || v != nil {
			t.Errorf("%s is %v, want null", k, v)
		}
	}
	if b["rule"] != "more_than" || b["n"] != float64(2) || b["allowed"] != float64(1) {
		t.Error(b)
	}
}

func TestTaskFileStartsAfterARestartWhenNothingChanged(t *testing.T) {
	for _, file := range []string{plainFile, blockFile} {
		s := testFileStream(t, file)
		s.f.Binding = s.op(t, agentv2.TaskFile_OP_CHECK, true)["binding"].(string)
		s.again(t)
		if got := s.op(t, agentv2.TaskFile_OP_START, true); got["state"] != "done" || len(s.desk.changes) != 2 {
			t.Fatal(got, s.desk.changes)
		}
	}
}

func TestTaskFileDoneBeforeTheStop(t *testing.T) {
	s := testFileStream(t, plainFile)
	s.f.File = []byte(`{"name":"Note","systems":{"desk":{"integration":"desk"}},"steps":[{"key":"only","system":"desk","action":"note","input":{"id":{"always":"one"}}}]}`)
	s.f.AnswersJson = nil
	s.f.Binding = s.op(t, agentv2.TaskFile_OP_CHECK, false)["binding"].(string)
	s.desk.entered, s.desk.release = make(chan struct{}), make(chan struct{})
	id := s.sendFile(t, agentv2.TaskFile_OP_START, false)
	<-s.desk.entered
	s.stop(key{id, 1}, "cancelled")
	close(s.desk.release)
	var out fileObject
	if r := s.receive(t); json.Unmarshal(r.GetSucceeded().GetOutputJson(), &out) != nil || out["state"] != "done" {
		t.Fatal(r)
	}
}

func TestTaskFileUndoThatFails(t *testing.T) {
	for _, file := range []string{plainFile, blockFile} {
		for _, sure := range []bool{true, false} {
			s := testFileStream(t, file)
			s.f.Binding = s.op(t, agentv2.TaskFile_OP_CHECK, false)["binding"].(string)
			s.op(t, agentv2.TaskFile_OP_START, false)
			sent := 0
			s.desk.refuse = func(string) error {
				sent++
				return &connector.Error{Code: agentv2.ErrorCode_ERROR_CODE_UNREACHABLE, Message: "no answer", NoSideEffects: sure}
			}
			got := s.op(t, agentv2.TaskFile_OP_UNDO, false)
			unknown, _ := got["counts"].(fileObject)["check"].(float64)
			if got["state"] != "partly" || sent != 2 || (unknown == 2) == sure {
				t.Fatal(sure, sent, got)
			}
			for _, row := range got["things"].(fileObject)["rows"].([]any) {
				if row.(fileObject)["why"] == "" {
					t.Error("no reason given", row)
				}
			}
			s.desk.refuse = nil
			s.again(t)
			got = s.op(t, agentv2.TaskFile_OP_UNDO, false)
			if sure && (got["state"] != "undone" || len(s.desk.changes) != 4) || !sure && (got["state"] != "partly" || len(s.desk.changes) != 2) {
				t.Fatal(sure, got, s.desk.changes)
			}
		}
	}
}

func TestTaskFileUndoAfterAConnectionWasEdited(t *testing.T) {
	s := testFileStream(t, blockFile)
	s.f.Binding = s.op(t, agentv2.TaskFile_OP_CHECK, false)["binding"].(string)
	s.op(t, agentv2.TaskFile_OP_START, false)
	s.f.Systems[0].Connection.ConfigJson = []byte(`{"note":"edited"}`)
	if got := s.op(t, agentv2.TaskFile_OP_UNDO, false); got["state"] != "undone" || len(s.desk.changes) != 4 {
		t.Fatal(got, s.desk.changes)
	}
	s.f.Systems[0].Connection.Id = "other"
	s.sendFile(t, agentv2.TaskFile_OP_UNDO, false)
	if r := s.receive(t); r.GetFailed().GetError().GetCode() != agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT {
		t.Fatal(r)
	}
}

func TestTaskFileRotationAndRetirement(t *testing.T) {
	s := testFileStream(t, blockFile)
	s.f.Binding = s.op(t, agentv2.TaskFile_OP_CHECK, true)["binding"].(string)
	old := s.orgKeys().cur()
	if err := s.setOrgKey(secrets.NewOrgKey()); err != nil {
		t.Fatal(err)
	}
	if got := s.op(t, agentv2.TaskFile_OP_START, true); got["state"] != "done" {
		t.Fatal(got)
	}
	s.onRetireOrgKey(&agentv2.RetireOrgKey{KeyId: old.id()})
	if why := (<-s.out).GetOrgKeyRetired().GetRefused(); why != "" || s.orgKeys().find(old.id()) != nil {
		t.Fatal(why)
	}
	s.f.Undo = &agentv2.TaskUndo{State: "changed"}
	if got := s.op(t, agentv2.TaskFile_OP_UNDO, true); got["state"] != "undone" || len(s.desk.changes) != 4 {
		t.Fatal(got, s.desk.changes)
	}
}

func TestTaskFileMissingKeyAndOwnerLock(t *testing.T) {
	for _, file := range []string{plainFile, blockFile} {
		s := testFileStream(t, file)
		s.f.Binding = s.op(t, agentv2.TaskFile_OP_CHECK, true)["binding"].(string)
		s.cfg.Locks.ReadOnly = true
		s.sendFile(t, agentv2.TaskFile_OP_START, false)
		if r := s.receive(t); r.GetFailed().GetError().GetCode() != agentv2.ErrorCode_ERROR_CODE_LOCAL_POLICY || len(s.desk.changes) != 0 {
			t.Fatal(r, s.desk.changes)
		}
		s.cfg.Locks.ReadOnly = false
		s.Agent, s.out = keyHolder(t, "agt_1", s.cfg)
		if err := s.setOrgKey(secrets.NewOrgKey()); err != nil {
			t.Fatal(err)
		}
		s.sendFile(t, agentv2.TaskFile_OP_START, false)
		if r := s.receive(t); r.GetReleased().GetReason() != agentv2.ReleaseReason_RELEASE_REASON_ORG_KEY_UNAVAILABLE {
			t.Fatal(r)
		}
	}
}

func TestTaskFileNumbersSpanBlocksAndPlainSteps(t *testing.T) {
	file := strings.TrimSuffix(blockFile, "]}") + `,{"key":"extra","system":"desk","action":"note","input":{"id":{"always":"third"}}},
 {"key":"other","each":{"table":"people","steps":[{"key":"again","system":"desk","action":"note","input":{"id":{"text":"other-{item.uid}"}}}]}}]}`
	s := testFileStream(t, file)
	s.f.Binding = s.op(t, agentv2.TaskFile_OP_CHECK, false)["binding"].(string)
	s.op(t, agentv2.TaskFile_OP_START, false)
	s.f.Undo = &agentv2.TaskUndo{Block: "other", State: "changed", Numbers: []uint32{1, 3, 5}}
	got := s.op(t, agentv2.TaskFile_OP_UNDO, false)
	if len(s.desk.changes) != 6 || s.desk.changes[5] != "unnote other-second" {
		t.Fatal(got, s.desk.changes)
	}
	s.f.Undo = &agentv2.TaskUndo{Numbers: []uint32{3}}
	s.op(t, agentv2.TaskFile_OP_UNDO, false)
	if len(s.desk.changes) != 7 || s.desk.changes[6] != "unnote third" {
		t.Fatal(s.desk.changes)
	}
}

func TestTaskFilePercentageOfAnActionList(t *testing.T) {
	const file = `{"name":"Notes","systems":{"desk":{"integration":"desk"}},"steps":[{"key":"read","system":"desk","action":"list"},{"key":"write","system":"desk","action":"note","each":{"step":"read","list":"rows"},"input":{"id":{"item":"id"}}}]}`
	s := testFileStream(t, file)
	s.f.TablesJson = nil
	s.f.StopIfJson = []byte(`[{"more_than_percent":50}]`)
	check := s.op(t, agentv2.TaskFile_OP_CHECK, false)
	b, ok := check["brake"].(fileObject)
	if !ok || b["read"] != float64(2) || b["n"] != float64(2) || b["step"] != "write" {
		t.Fatal(check)
	}
}

func TestTaskFileUncertainChangeIsNeverRepeated(t *testing.T) {
	s := testFileStream(t, plainFile)
	s.f.Binding = s.op(t, agentv2.TaskFile_OP_CHECK, true)["binding"].(string)
	s.op(t, agentv2.TaskFile_OP_START, true)
	store, err := s.fileStore(fileID(s.f.RunKey), false)
	if err != nil {
		t.Fatal(err)
	}
	run, err := store.Load(fileID(s.f.RunKey))
	if err != nil {
		t.Fatal(err)
	}
	run.State, run.Finished = tasks.RunRunning, time.Time{}
	sys := run.Plan.Systems[1]
	sys.Next = 0
	sys.Steps[0].Items[0].State = tasks.StateRunning
	if err = store.Save(run); err != nil {
		t.Fatal(err)
	}
	old := s.orgKeys().cur()
	s.Agent, s.out = keyHolder(t, "agt_1", s.cfg)
	if err = s.setOrgKey(old.material); err != nil {
		t.Fatal(err)
	}
	got := s.op(t, agentv2.TaskFile_OP_START, false)
	if got["state"] != "stopped" || got["counts"].(fileObject)["check"] != float64(1) || len(s.desk.changes) != 2 {
		t.Fatal(got, s.desk.changes)
	}
}

func TestTaskFileReleasesAKeylessCheckAndDescribesWithoutAKey(t *testing.T) {
	s := testFileStream(t, plainFile)
	s.Agent, s.out = newAgent(t, "agt_1", s.cfg)
	s.f.Systems[0].Connection = nil
	if d := s.op(t, agentv2.TaskFile_OP_DESCRIBE, false); len(d["problems"].([]any)) != 0 {
		t.Fatal(d)
	}
	s.sendFile(t, agentv2.TaskFile_OP_DESCRIBE, true)
	if r := s.receive(t); r.GetReleased().GetReason() != agentv2.ReleaseReason_RELEASE_REASON_UNSUPPORTED {
		t.Fatal(r)
	}
	s.sendFile(t, agentv2.TaskFile_OP_CHECK, false)
	if r := s.receive(t); r.GetReleased().GetReason() != agentv2.ReleaseReason_RELEASE_REASON_ORG_KEY_UNAVAILABLE {
		t.Fatal(r)
	}
}

func TestTaskFileRejectsUnsupportedStepsWithoutRunningThem(t *testing.T) {
	for _, file := range []string{
		`{"name":"Example","systems":{"desk":{"integration":"desk"}},"steps":[{"key":"send","recipe":"leaver","systems":["desk"]}]}`,
		`{"version":2,"name":"Example","systems":{"desk":{"integration":"desk"}},"steps":[{"key":"send","every":"announcement","systems":["desk"],"input":{"message":{"always":"Hello"}}}]}`,
		`{"version":2,"name":"Example","systems":{"desk":{"integration":"desk"}},"steps":[{"key":"check","watch":["site_down"]},{"key":"send","recipe":"leaver","systems":["desk"]}]}`,
		strings.Replace(blockFile, `"columns"`, `"from":{"result":{"task":"own:previous"}},"columns"`, 1),
		`{"version":2,"name":"Example","systems":{"desk":{"integration":"desk"}},"messages":{"m":{"name":"Hello","hold":true,"texts":{"en":{"text":"Hello"}}}},"steps":[{"key":"send","system":"desk","action":"note","message":{"use":"m","text":"id"}}]}`,
	} {
		s := testFileStream(t, file)
		got := s.op(t, agentv2.TaskFile_OP_DESCRIBE, false)
		if len(got["problems"].([]any)) == 0 {
			t.Fatal(got)
		}
		if strings.Contains(file, `"watch"`) && !strings.Contains(fmt.Sprint(got["problems"]), "local watches") {
			t.Fatal(got["problems"])
		}
		s.sendFile(t, agentv2.TaskFile_OP_CHECK, true)
		r := s.receive(t)
		checkPrivate(t, r)
		if r.GetFailed().GetError().GetCode() != agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT || !r.GetFailed().NoSideEffects || r.GetFailed().GetError().MessageSealed == nil || len(s.desk.changes) != 0 {
			t.Fatal(r)
		}
	}
}

func TestTaskFileUsesOnlyItsOwnStore(t *testing.T) {
	s := testFileStream(t, plainFile)
	for _, name := range []string{"tasks", "routines"} {
		dir := filepath.Join(s.cfg.StateDir, name)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "example"), []byte("local"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, key := range []string{"one", "two"} {
		s.f.RunKey = key
		s.f.AnswersJson = []byte(fmt.Sprintf(`{"who":"private-example-value-%s"}`, key))
		s.f.Binding = s.op(t, agentv2.TaskFile_OP_CHECK, true)["binding"].(string)
		s.op(t, agentv2.TaskFile_OP_START, true)
	}
	s.f.RunKey = "one"
	s.op(t, agentv2.TaskFile_OP_UNDO, true)
	if !slices.Contains(s.desk.changes, "unnote private-example-value-one") || slices.Contains(s.desk.changes, "unnote private-example-value-two") {
		t.Fatal(s.desk.changes)
	}
	for _, name := range []string{"tasks", "routines"} {
		dir := filepath.Join(s.cfg.StateDir, name)
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 1 {
			t.Fatal(entries, err)
		}
		if raw, err := os.ReadFile(filepath.Join(dir, "example")); err != nil || string(raw) != "local" {
			t.Fatal(string(raw), err)
		}
	}
}

func TestTaskFileResumesWithThePasswordFromStart(t *testing.T) {
	file := strings.Replace(plainFile, `"inputs":[`, `"inputs":[{"key":"pw","label":"Password","type":"password","required":true},`, 1)
	file = strings.Replace(file, `"action":"note","input":{"id":{"always":"second"}}`, `"action":"reset","input":{"id":{"always":"second"},"password":{"ask":"pw"}}`, 1)
	s := testFileStream(t, file)
	s.f.TablesJson = nil
	s.f.AnswersJson = []byte(`{"who":"one","pw":"secret-to-restore"}`)
	s.f.Binding = s.op(t, agentv2.TaskFile_OP_CHECK, false)["binding"].(string)
	s.desk.entered, s.desk.release = make(chan struct{}), make(chan struct{})
	id := s.sendFile(t, agentv2.TaskFile_OP_START, true)
	select {
	case <-s.desk.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("no change")
	}
	s.stop(key{id, 1}, "cancelled")
	close(s.desk.release)
	if r := s.receive(t); r.GetCancelled() == nil {
		t.Fatal(r)
	}
	runID := fileID(s.f.RunKey)
	store, err := s.fileStore(runID, false)
	if err != nil {
		t.Fatal(err)
	}
	r, err := store.Load(runID)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(r)
	if bytes.Contains(raw, []byte("secret-to-restore")) {
		t.Fatal("password kept on disk")
	}
	start := s.op(t, agentv2.TaskFile_OP_START, false)
	if start["state"] != "done" || len(s.desk.changes) != 2 {
		t.Fatal(start)
	}
}

func TestTaskFileAnswerTypes(t *testing.T) {
	s := testFileStream(t, plainFile)
	m, err := contract.Parse([]byte(strings.Replace(fileModule, `"type":"string"`, `"type":"string","x-kind":"person"`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	s.desk.m = m
	s.f.File = bytes.Replace(s.f.File, []byte(`"type":"text"`), []byte(`"type":"person"`), 1)
	s.f.Op = agentv2.TaskFile_OP_CHECK
	in, err := s.fileInput(context.Background(), s.f)
	if err != nil {
		t.Fatal(err)
	}
	task := &agentv2.Task{Kind: &agentv2.Task_TaskFile{TaskFile: s.f}}
	s.f.AnswersJson = []byte(`{"who":"one-123","n":7,"window":{"from":"2026-03-01","to":"2026-03-15"},"optional":null}`)
	req, err := in.request(task, s.orgKeys())
	if err != nil {
		t.Fatal(err)
	}
	if _, set := req.Inputs["optional"]; set || req.Inputs["who"] != "one-123" || req.Inputs["n"] != float64(7) || req.Inputs["window"].(fileObject)["from"] != "2026-03-01" {
		t.Fatal(req.Inputs)
	}
	s.f.AnswersJson = []byte(`{"who":"First Last"}`)
	if _, err := in.request(task, s.orgKeys()); err == nil || err.Error() != needID {
		t.Fatal(err)
	}
	s.f.Systems[0].Connection.ConfigJson = []byte(`{"token":{"secret_ref":"unavailable"}}`)
	s.f.AnswersJson = []byte(`{"who":"one-123"}`)
	s.sendFile(t, agentv2.TaskFile_OP_CHECK, false)
	if r := s.receive(t); r.GetReleased().GetReason() != agentv2.ReleaseReason_RELEASE_REASON_SECRET_UNAVAILABLE {
		t.Fatal(r)
	}
}

func TestTaskFileTableReferences(t *testing.T) {
	s := testFileStream(t, blockFile)
	s.f.Op = agentv2.TaskFile_OP_CHECK
	in, err := s.fileInput(context.Background(), s.f)
	if err != nil {
		t.Fatal(err)
	}
	task := &agentv2.Task{Kind: &agentv2.Task_TaskFile{TaskFile: s.f}, Scope: &agentv2.Scope{InputsJson: []byte(`{"one":"abc","all":{"people":[{"uid":"abc"}]}}`)}}
	for _, raw := range []string{`{"ref":"input","name":"all"}`, `{"people":[{"uid":{"ref":"input","name":"one"}}]}`} {
		s.f.TablesJson = []byte(raw)
		req, err := in.request(task, s.orgKeys())
		if err != nil || string(req.Tables["people"].Rows) != `[{"uid":"abc"}]` {
			t.Fatal(string(req.Tables["people"].Rows), err)
		}
	}
}

func TestTaskFileSealsErrorsAndAnInterruptedCheck(t *testing.T) {
	s := testFileStream(t, plainFile)
	s.f.File = bytes.Replace(s.f.File, []byte(`"integration":"desk"`), []byte(`"integration":"private-example-value"`), 1)
	s.f.Systems[0].Connector = "private-example-value"
	s.sendFile(t, agentv2.TaskFile_OP_CHECK, true)
	r := s.receive(t)
	checkPrivate(t, r)
	message, err := rundata.Open(s.orgKeys().cur().run, r.GetFailed().GetError().GetMessageSealed())
	if err != nil || !bytes.Contains(message, []byte("private-example-value")) || bytes.Contains(s.logs.Bytes(), []byte("private-example-value")) {
		t.Fatal("expected the integration name only in the sealed error", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	task := &agentv2.Task{Kind: &agentv2.Task_TaskFile{TaskFile: s.f}}
	r = sealResult(task, s.orgKeys().cur(), fileInterrupted(ctx, agentv2.TaskFile_OP_START))
	var out fileObject
	if !r.GetCancelled().GetNoSideEffects() || len(r.GetCancelled().GetSealed()) != 2 || json.Unmarshal(r.GetCancelled().GetOutputJson(), &out) != nil || out["state"] != "stopped" {
		t.Fatal(r)
	}
}
