// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"slices"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"

	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
)

// Exercise the same bidirectional stream as an enrolled node, in memory.
func TestTaskFileOverGRPC(t *testing.T) {
	s := testFileStream(t, plainFile)
	s.f.AnswersJson = []byte(`{"who":{"ref":"input","name":"who"}}`)
	k := s.orgKeys().cur().run
	scope := &agentv2.Scope{InputsJson: []byte(`{"$sealed":"a"}`), Sealed: map[string]*agentv2.SealedData{"a": sealed(t, k, `{"who":"private-example-value"}`)}}
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer()
	defer server.Stop()
	control := make(chan grpc.ServerStream, 1)
	desc := *connectDesc
	desc.Handler = func(_ any, st grpc.ServerStream) error { control <- st; <-st.Context().Done(); return nil }
	server.RegisterService(&grpc.ServiceDesc{ServiceName: "incentru.agent.v2.AgentService", HandlerType: (*any)(nil), Streams: []grpc.StreamDesc{desc}}, nil)
	go server.Serve(listener)
	conn, err := grpc.NewClient("passthrough:///node", grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	done := make(chan struct{})
	go func() { defer close(done); _, _ = s.connected(ctx, s.state, conn) }()
	defer func() { cancel(); <-done }()
	var st grpc.ServerStream
	select {
	case st = <-control:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	receive := func() *agentv2.AgentMessage {
		msg := new(agentv2.AgentMessage)
		if err := st.RecvMsg(msg); err != nil {
			t.Fatal(err)
		}
		checkPrivate(t, msg)
		return msg
	}
	send := func(m *agentv2.ControlMessage) {
		if err := st.SendMsg(m); err != nil {
			t.Fatal(err)
		}
	}
	caps := receive().GetHello().GetCapabilities()
	if !slices.Contains(caps, "task-file") || !slices.Contains(caps, "task-file-every") {
		t.Fatal("no capability")
	}
	send(&agentv2.ControlMessage{Kind: &agentv2.ControlMessage_Welcome{Welcome: &agentv2.Welcome{MayHoldOrgKey: true}}})
	for _, op := range []agentv2.TaskFile_Op{agentv2.TaskFile_OP_DESCRIBE, agentv2.TaskFile_OP_CHECK, agentv2.TaskFile_OP_START, agentv2.TaskFile_OP_UNDO} {
		s.f.Op = op
		as := assign(fmt.Sprint(op), nil)
		as.Task.Kind = &agentv2.Task_TaskFile{TaskFile: s.f}
		if op != agentv2.TaskFile_OP_DESCRIBE {
			as.Task.Scope = scope
		}
		send(&agentv2.ControlMessage{Kind: &agentv2.ControlMessage_Assign{Assign: as}})
		for {
			msg := receive()
			if status := msg.GetStatus(); status != nil {
				send(&agentv2.ControlMessage{Kind: &agentv2.ControlMessage_StatusAck{StatusAck: &agentv2.StatusAck{Seq: status.Seq}}})
			}
			r := msg.GetResult()
			if r == nil {
				continue
			}
			if r.TaskId != as.Task.TaskId || r.GetSucceeded() == nil {
				t.Fatal(r)
			}
			var out fileObject
			if err := json.Unmarshal(r.GetSucceeded().OutputJson, &out); err != nil {
				t.Fatal(err)
			}
			if op == agentv2.TaskFile_OP_CHECK {
				s.f.Binding = out["binding"].(string)
			}
			if op != agentv2.TaskFile_OP_DESCRIBE && len(r.GetSucceeded().Sealed) == 0 {
				t.Fatal("missing blobs")
			}
			send(&agentv2.ControlMessage{Kind: &agentv2.ControlMessage_ResultAck{ResultAck: &agentv2.ResultAck{TaskId: r.TaskId, Attempt: 1}}})
			break
		}
	}
	if !slices.Contains(s.desk.changes, "unnote private-example-value") {
		t.Fatal(s.desk.changes)
	}
}
