// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/secrets"
)

// previewing is the people connector with a preview for remove: it reads the person first.
type previewing struct{ *people }

func (previewing) PreviewPlan(action string, input map[string]any) *connector.PreviewPlan {
	if action != "remove" {
		return nil
	}
	return &connector.PreviewPlan{Read: "find", ReadInput: map[string]any{"email": input["email"]},
		Undo: connector.UndoNo, UndoHow: "A removed person can't be brought back.",
		Build: func(before map[string]any) (string, []connector.PreviewRow, error) {
			row := connector.PreviewRow{Field: "Note", After: "removed"}
			if before != nil {
				row.Before, row.HasBefore = before["note"].(string), true
			}
			return "Ann", []connector.PreviewRow{row}, nil
		}}
}

func previewConfig(t *testing.T, ran *int) (Config, *approval.Store, *[]activity.Entry) {
	p := &people{}
	cfg, st, entries := holding(t, p, ran)
	cfg.Registry = connector.NewRegistry(previewing{p})
	return cfg, st, entries
}

func pending(t *testing.T, st *approval.Store) approval.Change {
	t.Helper()
	list, err := st.List()
	if err != nil || len(list) != 1 {
		t.Fatalf("changes: %v %+v", err, list)
	}
	return list[0]
}

func TestHeldChangeCarriesItsValuesBefore(t *testing.T) {
	ran := 0
	cfg, st, entries := previewConfig(t, &ran)
	got := stepSession(t, cfg, initialize, call(2, "crm__remove", removeBob))
	if text, _ := resultText(t, got[2]); strings.Contains(text, "laptop") || !strings.Contains(text, "Not run yet") {
		t.Fatalf("answer: %s", text)
	}
	p := pending(t, st).Preview
	if p == nil || len(p.Rows) != 1 || p.Rows[0].Before != "Ann asked for a new laptop." || !p.Rows[0].HasBefore ||
		p.ReadAt.IsZero() || p.Undo != "no" || p.Target != "Ann" || p.Summary != "Remove: Ann in crm" {
		t.Fatalf("preview: %+v", p)
	}
	if ran != 1 {
		t.Fatalf("%d tasks ran", ran)
	}
	if e := (*entries)[0]; e.Tool != activity.PreviewTool || e.Action != "find" || !e.OK {
		t.Fatalf("activity %+v", e)
	}
}

func TestHeldChangeWaitsWhenTheReadFails(t *testing.T) {
	ran := 0
	cfg, st, _ := previewConfig(t, &ran)
	cfg.Run = func(context.Context, *agentv2.Task) (*agentv2.Result, string) {
		return &agentv2.Result{Outcome: &agentv2.Result_Failed{Failed: &agentv2.Failed{}}}, ""
	}
	stepSession(t, cfg, initialize, call(2, "crm__remove", removeBob))
	p := pending(t, st).Preview
	if p == nil || !p.ReadFailed || p.Rows[0].HasBefore || p.Rows[0].After != "removed" {
		t.Fatalf("preview: %+v", p)
	}
}

func TestRejectionReasonReachesTheAIToolWithPlaceholders(t *testing.T) {
	ran := 0
	cfg, st, _ := holding(t, &people{}, &ran)
	got := stepSession(t, cfg, initialize,
		call(2, "read_crm__find", find),
		call(3, "crm__remove", removeAnn),
		func() {
			c := pending(t, st)
			if _, err := st.Decide(c.ID, false, "ann@example.com is on leave"); err != nil {
				t.Fatal(err)
			}
		},
		call(4, "crm__remove", removeAnn))
	text, isErr := resultText(t, got[4])
	if !isErr || !strings.Contains(text, "Their reason: [email 1] is on leave") || strings.Contains(text, "ann@example.com") {
		t.Fatalf("answer: %s", text)
	}
}

// A name comes from the systems like a value read from them: a change InCentru Cloud receives as
// the AI tool sent it is described without one.
func TestAPreviewWithoutReadsHasNoNames(t *testing.T) {
	env, err := secrets.NewEnvelope(secrets.NewOrgKey())
	if err != nil {
		t.Fatal(err)
	}
	const id = "3gqws4rbdmet2edrixi343q6uu"
	store := index.NewStore(t.TempDir(), env)
	if err := store.Save(&index.Snapshot{Conn: "c1", ConnName: "crm", Connector: "people",
		Accounts: []index.Account{{ID: id, Name: "Ann Example"}}}); err != nil {
		t.Fatal(err)
	}
	s := &server{cfg: Config{Index: &index.Cache{Store: store}}}
	on := tool{c: &people{}, conn: &local.Connection{ID: "c1", Name: "crm"}, action: connector.Action{Key: "remove"}}
	in := map[string]any{"user_id": id}
	if got := s.plan(on, in, true).Does().English(); got != "Remove: Ann Example" {
		t.Errorf("for the owner: %q", got)
	}
	if got := s.plan(on, in, false).Does().English(); got != "Remove: User "+id {
		t.Errorf("without reads: %q", got)
	}
}
