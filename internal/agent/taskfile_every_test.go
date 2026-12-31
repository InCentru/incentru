// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/connector"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/ready"
	"github.com/InCentru/incentru/internal/tasks"
)

func announcementStream(t *testing.T) *fileStream {
	t.Helper()
	s := testFileStream(t, string(ready.Bundled().Task("announcement").Raw))
	s.desk.m.Tasks = []contract.Task{{
		Key: "post", Title: "Post", For: []string{"announcement"},
		Inputs: ready.Bundled().Words.Task("announcement").Inputs,
		Steps:  []contract.Step{{Key: "post", Title: "Post", Action: "note", Input: map[string]string{"id": "input.message"}}},
	}}
	s.f.AnswersJson = []byte(`{"message":"private-example-value"}`)
	s.f.TablesJson = nil
	s.f.Systems = nil
	for _, name := range []string{"west", "east"} {
		s.f.Systems = append(s.f.Systems, &agentv2.TaskSystem{
			System: name, Connector: "desk", Name: "Desk",
			Connection: &agentv2.Connection{Id: "id-" + name, ConfigJson: []byte(fmt.Sprintf(`{"office":%q}`, name))},
		})
	}
	return s
}

func TestTaskFileEverySelectedConnection(t *testing.T) {
	s := announcementStream(t)
	selected := s.f.Systems
	s.f.Systems = []*agentv2.TaskSystem{{System: "west", Connector: "desk"}, {System: "east", Connector: "desk"}}
	d := s.op(t, agentv2.TaskFile_OP_DESCRIBE, false)
	if len(d["problems"].([]any)) != 0 || d["undo"] != "yes" || fmt.Sprint(d["steps"].([]any)[0].(fileObject)["systems"]) != "[east west]" {
		t.Fatal(d)
	}
	for _, sys := range d["systems"].([]any) {
		if sys.(fileObject)["changes"] != true || fmt.Sprint(sys.(fileObject)["actions"]) != "[note]" {
			t.Fatal(sys)
		}
	}
	s.f.Systems = selected[:1]
	s.f.Binding = s.op(t, agentv2.TaskFile_OP_CHECK, true)["binding"].(string)
	s.f.Systems = selected
	if got := s.op(t, agentv2.TaskFile_OP_START, true); got["state"] != "again" || len(s.desk.changes) != 0 {
		t.Fatal(got, s.desk.changes)
	}
	check := s.op(t, agentv2.TaskFile_OP_CHECK, true)
	s.f.Binding = check["binding"].(string)
	steps := check["preview"].(fileObject)["steps"].([]any)
	if len(steps) != 2 || check["changes"] != float64(2) || len(s.desk.changes) != 0 {
		t.Fatal(check)
	}
	for i, name := range []string{"east", "west"} {
		step := steps[i].(fileObject)
		if step["system"] != name || len(step["samples"].([]any)) != 1 || step["counts"].(fileObject)["things"] != float64(1) {
			t.Fatal(step)
		}
	}
	slices.Reverse(s.f.Systems)
	s.again(t)
	for range 2 {
		start := s.op(t, agentv2.TaskFile_OP_START, true)
		rows := start["things"].(fileObject)["rows"].([]any)
		if start["state"] != "done" || len(rows) != 2 || rows[0].(fileObject)["system"] != "east" || rows[1].(fileObject)["system"] != "west" {
			t.Fatal(start)
		}
	}
	if !slices.Equal(s.desk.offices, []string{"east", "west"}) {
		t.Fatal(s.desk.offices)
	}
	s.f.Undo = &agentv2.TaskUndo{Numbers: []uint32{2}}
	s.f.Systems[1].Connection.Id = "replacement"
	s.sendFile(t, agentv2.TaskFile_OP_UNDO, true)
	if r := s.receive(t); r.GetFailed().GetError().GetCode() != agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT {
		t.Fatal(r)
	}
	s.f.Systems[1].Connection.Id = "id-west"
	s.op(t, agentv2.TaskFile_OP_UNDO, true)
	if !slices.Equal(s.desk.offices, []string{"east", "west", "west"}) {
		t.Fatal(s.desk.offices)
	}
}

func TestTaskFileEveryKindOfWork(t *testing.T) {
	s := testFileStream(t, string(ready.Bundled().Task("website_report").Raw))
	s.cfg.Registry = connector.Builtin()
	s.f.Systems = []*agentv2.TaskSystem{{System: "site", Connector: "website"}, {System: "support", Connector: "freshdesk"}, {System: "chat", Connector: "discord"}}
	d := s.op(t, agentv2.TaskFile_OP_DESCRIBE, false)
	if len(d["problems"].([]any)) != 0 || len(d["systems"].([]any)) != 1 || fmt.Sprint(d["steps"].([]any)[0].(fileObject)["systems"]) != "[site]" {
		t.Fatal(d)
	}
	s.f.Systems = s.f.Systems[1:]
	if got := s.op(t, agentv2.TaskFile_OP_DESCRIBE, false); len(got["problems"].([]any)) == 0 {
		t.Fatal(got)
	}
}

func TestTaskFileEveryDescribesAnyCandidates(t *testing.T) {
	s := announcementStream(t)
	s.f.Systems = append(s.f.Systems, &agentv2.TaskSystem{System: "elsewhere", Connector: "not-installed"})
	for i := range tasks.MaxSystems {
		s.f.Systems = append(s.f.Systems, &agentv2.TaskSystem{System: fmt.Sprint("more-", i), Connector: "desk", Connection: &agentv2.Connection{Id: fmt.Sprint("id-", i)}})
	}
	d := s.op(t, agentv2.TaskFile_OP_DESCRIBE, false)
	if got := d["steps"].([]any)[0].(fileObject)["systems"].([]any); len(got) != tasks.MaxSystems+2 || slices.Contains(got, any("elsewhere")) || len(d["problems"].([]any)) != 0 {
		t.Fatal(d)
	}
	s.sendFile(t, agentv2.TaskFile_OP_CHECK, true)
	if r := s.receive(t); r.GetFailed().GetError().GetCode() != agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT {
		t.Fatal(r)
	}
}

func TestTaskFileEveryUndoAfterAnIntegrationLosesTheWord(t *testing.T) {
	s := announcementStream(t)
	m, err := contract.Parse([]byte(strings.Replace(fileModule, `"key":"desk"`, `"key":"counter"`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	m.Tasks = s.desk.m.Tasks
	counter := &noteDesk{m: m}
	s.cfg.Registry = connector.NewRegistry(s.desk, counter)
	s.f.Systems[0].Connector = "counter"
	s.f.Binding = s.op(t, agentv2.TaskFile_OP_CHECK, true)["binding"].(string)
	s.op(t, agentv2.TaskFile_OP_START, true)
	m.Tasks = nil
	s.f.Undo = &agentv2.TaskUndo{}
	s.op(t, agentv2.TaskFile_OP_UNDO, true)
	if len(s.desk.changes) != 2 || len(counter.changes) != 2 {
		t.Fatal(s.desk.changes, counter.changes)
	}
}

func TestTaskFileEveryNamedSystems(t *testing.T) {
	s := announcementStream(t)
	s.f.File = []byte(`{"version":2,"name":"Notes","systems":{"west":{"integration":"desk"}},
		"steps":[{"key":"send","every":"announcement","systems":["west"],"input":{"message":{"always":"Hello"}}}]}`)
	s.f.AnswersJson = nil
	// A step with an explicit list cannot pick up another connection.
	s.sendFile(t, agentv2.TaskFile_OP_CHECK, false)
	if r := s.receive(t); r.GetFailed().GetError().GetCode() != agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT {
		t.Fatal(r)
	}
	s.f.Systems = s.f.Systems[:1]
	check := s.op(t, agentv2.TaskFile_OP_CHECK, true)
	if check["changes"] != float64(1) {
		t.Fatal(check)
	}
	s.f.Binding = check["binding"].(string)
	s.op(t, agentv2.TaskFile_OP_START, true)
	if !slices.Equal(s.desk.offices, []string{"west"}) {
		t.Fatal(s.desk.offices)
	}
}

func TestTaskFileEveryRejectsInvalidSelections(t *testing.T) {
	for name, edit := range map[string]func(*fileStream){
		"none":                 func(s *fileStream) { s.f.Systems = nil },
		"duplicate name":       func(s *fileStream) { s.f.Systems[1].System = "west" },
		"duplicate connection": func(s *fileStream) { s.f.Systems[1].Connection.Id = "id-west" },
		"missing connection":   func(s *fileStream) { s.f.Systems[0].Connection = nil },
		"invalid name":         func(s *fileStream) { s.f.Systems[1].System = "no:alias" },
		"wrong word": func(s *fileStream) {
			s.cfg.Registry = connector.Builtin()
			s.f.Systems[0].Connector = "discord"
			s.f.Systems[1].Connector = "website"
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := announcementStream(t)
			edit(s)
			s.sendFile(t, agentv2.TaskFile_OP_CHECK, true)
			r := s.receive(t)
			if r.GetFailed().GetError().GetCode() != agentv2.ErrorCode_ERROR_CODE_INVALID_INPUT || !r.GetFailed().NoSideEffects || len(s.desk.changes) != 0 {
				t.Fatal(r)
			}
		})
	}
}

func TestTaskFileDescribesBundledWords(t *testing.T) {
	set := ready.Bundled()
	for _, key := range set.Keys() {
		task := set.Task(key)
		if task == nil {
			continue
		}
		t.Run(key, func(t *testing.T) {
			word, work, ok := task.Word()
			if !ok {
				t.Skip("The task has more than a single word.")
			}
			s := testFileStream(t, string(task.Raw))
			w := set.Words.Task(word)
			part := contract.Task{Key: "example", Title: w.Title, For: []string{word}, Inputs: w.Inputs,
				Steps: []contract.Step{{Key: "read", Title: "Read", Action: "list"}}}
			if len(work) > 0 {
				part.Family = work[0]
			}
			s.desk.m.Tasks = []contract.Task{part}
			s.f.Systems[0].Connection = nil
			d := s.op(t, agentv2.TaskFile_OP_DESCRIBE, false)
			if len(d["problems"].([]any)) != 0 || len(d["systems"].([]any)) != 1 {
				t.Fatal(d)
			}
		})
	}
}
