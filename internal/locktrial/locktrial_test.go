// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package locktrial

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
)

var data = local.Data{Connections: []local.Connection{
	{ID: "c1", Name: "crm", Connector: "http", Flows: []local.Flow{{To: "c2", Kinds: []string{"email"}}}},
	{ID: "c2", Name: "mail", Connector: "smtp"},
}}

func lookup(_ context.Context, host string) ([]netip.Addr, error) {
	switch host {
	case "intranet.example.com":
		return []netip.Addr{netip.MustParseAddr("10.0.0.8")}, nil
	case "api.example.com", "smtp.example.com":
		return []netip.Addr{netip.MustParseAddr("203.0.113.5")}, nil
	}
	return nil, errors.New("no such host")
}

func entry(conn string, f func(*activity.Entry)) activity.Entry {
	e := activity.Entry{Time: time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC), Tool: "Example Tool",
		Connection: conn, Action: "find", OK: true, Reach: true, Hosts: []string{"api.example.com"}}
	if f != nil {
		f(&e)
	}
	return e
}

func TestTry(t *testing.T) {
	change := func(e *activity.Entry) { e.Change, e.Action = true, "update" }
	carried := func(e *activity.Entry) {
		e.Hosts = []string{"smtp.example.com"}
		e.Carried = []activity.Carry{{From: []string{"crm"}, Kind: "email", N: 2}}
	}
	withoutFlows := local.Data{Connections: []local.Connection{data.Connections[0], data.Connections[1]}}
	withoutFlows.Connections[0].Flows = nil
	for name, c := range map[string]struct {
		entry    activity.Entry
		proposed Rules
		lock     string // the lock that refuses it, "" for none
		let      bool
		gap      string
	}{
		"change under read_only":         {entry("crm", change), Rules{locks.Locks{ReadOnly: true}, data}, ReadOnly, false, ""},
		"dry run under read_only":        {entry("crm", func(e *activity.Entry) { change(e); e.DryRun = true }), Rules{locks.Locks{ReadOnly: true}, data}, "", false, ""},
		"read under read_only":           {entry("crm", nil), Rules{locks.Locks{ReadOnly: true}, data}, "", false, ""},
		"change under approve_changes":   {entry("crm", change), Rules{locks.Locks{ApproveChanges: true}, data}, ApproveChanges, false, ""},
		"approved under approve_changes": {entry("crm", func(e *activity.Entry) { change(e); e.Approval = activity.ApprovalApproved }), Rules{locks.Locks{ApproveChanges: true}, data}, "", false, ""},
		"host off the list":              {entry("crm", nil), Rules{locks.Locks{Egress: locks.Egress{Allow: []string{"other.example.com"}}}, data}, EgressAllow, false, ""},
		"host under a suffix":            {entry("crm", nil), Rules{locks.Locks{Egress: locks.Egress{Allow: []string{"*.example.com"}}}, data}, "", false, ""},
		"address in a CIDR":              {entry("crm", nil), Rules{locks.Locks{Egress: locks.Egress{Allow: []string{"203.0.113.0/24"}}}, data}, "", false, ""},
		"connector not listed":           {entry("crm", nil), Rules{locks.Locks{Connectors: &[]string{"smtp"}}, data}, Connectors, false, ""},
		"private host":                   {entry("crm", func(e *activity.Entry) { e.Hosts = []string{"intranet.example.com"} }), Rules{locks.Locks{Egress: locks.Egress{PublicOnly: true}}, data}, PublicEgressOnly, false, ""},
		"public host":                    {entry("crm", nil), Rules{locks.Locks{Egress: locks.Egress{PublicOnly: true}}, data}, "", false, ""},
		"a flow removed":                 {entry("mail", carried), Rules{locks.Locks{}, withoutFlows}, Flow, false, ""},
		"a flow kept":                    {entry("mail", carried), Rules{locks.Locks{}, data}, "", false, ""},
		"an old entry":                   {entry("crm", func(e *activity.Entry) { e.Reach, e.Hosts = false, nil }), Rules{locks.Locks{Egress: locks.Egress{Allow: []string{"api.example.com"}}}, data}, "", false, EgressAllow},
	} {
		now := Rules{locks.Locks{}, data}
		if name == "a flow kept" {
			now.Data = withoutFlows
		}
		r := Try(context.Background(), []activity.Entry{c.entry}, now, c.proposed, lookup)
		got := ""
		if len(r.Refused) == 1 {
			got = r.Refused[0].Lock
		}
		if r.Calls != 1 || got != c.lock || r.ByLock[c.lock] != len(r.Refused) {
			t.Errorf("%s: %+v", name, r)
		}
		if c.gap != "" && (len(r.NotJudged) != 1 || r.NotJudged[0].Lock != c.gap) {
			t.Errorf("%s: not judged %+v", name, r.NotJudged)
		}
	}
}

func TestAddingAFlowShowsTheCallsItLetsThrough(t *testing.T) {
	refused := entry("mail", func(e *activity.Entry) {
		e.OK, e.Refused = false, true
		e.Carried = []activity.Carry{{From: []string{"crm"}, Kind: "email", N: 1, Stopped: true}}
	})
	withoutFlows := local.Data{Connections: []local.Connection{data.Connections[0], data.Connections[1]}}
	withoutFlows.Connections[0].Flows = nil
	r := Try(context.Background(), []activity.Entry{refused}, Rules{Data: withoutFlows}, Rules{Data: data}, lookup)
	if r.LetThroughN != 1 || r.LetThrough[0].Connection != "mail" || r.RefusedN != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestAHostThatDoesNotResolveIsNotJudged(t *testing.T) {
	e := entry("crm", func(e *activity.Entry) { e.Hosts = []string{"gone.example.net"} })
	r := Try(context.Background(), []activity.Entry{e}, Rules{Data: data},
		Rules{locks.Locks{Egress: locks.Egress{PublicOnly: true}}, data}, lookup)
	if r.RefusedN != 0 || len(r.NotJudged) != 1 || r.NotJudged[0].Lock != PublicEgressOnly {
		t.Fatalf("%+v", r)
	}
}

func TestALockAlreadyOnIsNotNotedAsNotJudged(t *testing.T) {
	old := entry("crm", func(e *activity.Entry) { e.Reach, e.Hosts = false, nil })
	on := locks.Locks{Egress: locks.Egress{Allow: []string{"api.example.com"}}}
	tried := on
	tried.ReadOnly = true
	r := Try(context.Background(), []activity.Entry{old}, Rules{on, data}, Rules{tried, data}, lookup)
	if r.Calls != 1 || r.RefusedN != 0 || len(r.NotJudged) != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestHeldChangesAndDecisionsAreNotCalls(t *testing.T) {
	held := entry("crm", func(e *activity.Entry) { e.Change, e.Approval = true, activity.ApprovalRequested })
	decided := entry("crm", func(e *activity.Entry) {
		e.Change, e.Tool, e.Approval = true, activity.ClientTool, activity.ApprovalApproved
	})
	r := Try(context.Background(), []activity.Entry{held, decided}, Rules{locks.Locks{}, data}, Rules{locks.Locks{ReadOnly: true}, data}, lookup)
	if r.Calls != 0 || r.RefusedN != 0 {
		t.Fatalf("%+v", r)
	}
}
