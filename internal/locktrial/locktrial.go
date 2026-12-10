// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package locktrial replays the activity log against a set of locks and flows, to show which
// past AI calls they would have refused, or let through, before they are turned on. It only reads
// the log: nothing here changes what incentru enforces.
package locktrial

import (
	"context"
	"fmt"
	"net/netip"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
)

// The locks a trial can judge from the activity log. Flow stands for the flows between
// connections.
const (
	Connectors       = "connectors"
	ReadOnly         = "read_only"
	ApproveChanges   = "approve_changes"
	EgressAllow      = "egress_allow"
	PublicEgressOnly = "public_egress_only"
	Flow             = "flow"
)

// MaxRows is the most calls a Result lists in Refused and in LetThrough; its counts are full.
const MaxRows = 200

// Rules are the locks and the connections, with their flows, a call is judged under.
type Rules struct {
	Locks locks.Locks
	Data  local.Data
}

// Lookup resolves a host name to its addresses.
type Lookup func(ctx context.Context, host string) ([]netip.Addr, error)

// Call is a past call a trial lists.
type Call struct {
	Time       time.Time `json:"time"`
	Tool       string    `json:"tool"`
	Connection string    `json:"connection"`
	Action     string    `json:"action,omitempty"`
	// Lock is what would have refused it, or, in LetThrough, what refused it.
	Lock string `json:"lock"`
	// Why says what the call did that the lock refuses, in plain words.
	Why string `json:"why"`
}

// Gap counts the calls a lock could not be judged on, and says why.
type Gap struct {
	Lock   string `json:"lock"`
	Reason string `json:"reason"`
	N      int    `json:"n"`
}

// Result is what a trial found.
type Result struct {
	// Calls is how many connection calls were checked, Oldest the time of the first.
	Calls  int       `json:"calls"`
	Oldest time.Time `json:"oldest,omitzero"`
	// Refused are the calls the proposed rules refuse and the rules in force do not, newest
	// first; RefusedN counts them all.
	Refused  []Call `json:"refused"`
	RefusedN int    `json:"refused_n"`
	// LetThrough are calls that were refused and that the proposed rules would have let run,
	// newest first; LetThroughN counts them all.
	LetThrough  []Call `json:"let_through"`
	LetThroughN int    `json:"let_through_n"`
	// ByLock counts Refused by the lock that refuses them.
	ByLock map[string]int `json:"by_lock"`
	// NotJudged are the calls a proposed lock could not be judged on.
	NotJudged []Gap `json:"not_judged"`
}

// verdict is what a set of rules makes of one call.
type verdict struct {
	lock, why string
	gaps      []Gap
}

type trial struct {
	ctx     context.Context
	lookup  Lookup
	resolve map[string]resolved
}

type resolved struct {
	ips []netip.Addr
	err error
}

// Try judges entries under the rules in force (now) and the proposed ones, and returns the calls
// on which they differ. Host names are resolved with lookup, so IP rules are judged on the
// addresses names have today.
func Try(ctx context.Context, entries []activity.Entry, now, proposed Rules, lookup Lookup) Result {
	t := &trial{ctx: ctx, lookup: lookup, resolve: map[string]resolved{}}
	flowsDiffer := !reflect.DeepEqual(flowsOf(now.Data), flowsOf(proposed.Data))
	// Only the locks that change are noted as not judged: the others refuse the same calls now.
	changes := map[string]bool{
		Connectors:       !reflect.DeepEqual(now.Locks.Connectors, proposed.Locks.Connectors),
		EgressAllow:      !reflect.DeepEqual(now.Locks.Egress.Allow, proposed.Locks.Egress.Allow),
		PublicEgressOnly: now.Locks.Egress.PublicOnly != proposed.Locks.Egress.PublicOnly,
		Flow:             flowsDiffer,
	}
	res := Result{Refused: []Call{}, LetThrough: []Call{}, ByLock: map[string]int{}, NotJudged: []Gap{}}
	gaps := map[[2]string]int{}
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if e.Connection == "" || e.Reveal != "" || !ran(e) {
			continue
		}
		res.Calls++
		res.Oldest = e.Time
		call := Call{Time: e.Time, Tool: e.Tool, Connection: e.Connection, Action: e.Action}
		if e.Refused {
			if t.letThrough(e, proposed) {
				res.LetThroughN++
				if len(res.LetThrough) < MaxRows {
					call.Lock, call.Why = Flow, t.stoppedWhy(e)
					res.LetThrough = append(res.LetThrough, call)
				}
			}
			continue
		}
		p := t.judge(e, proposed, flowsDiffer)
		if p.lock == "" {
			for _, g := range p.gaps {
				if changes[g.Lock] {
					gaps[[2]string{g.Lock, g.Reason}]++
				}
			}
			continue
		}
		if t.judge(e, now, false).lock != "" {
			continue
		}
		res.RefusedN++
		res.ByLock[p.lock]++
		if len(res.Refused) < MaxRows {
			call.Lock, call.Why = p.lock, p.why
			res.Refused = append(res.Refused, call)
		}
	}
	for k, n := range gaps {
		res.NotJudged = append(res.NotJudged, Gap{Lock: k[0], Reason: k[1], N: n})
	}
	sort.Slice(res.NotJudged, func(i, j int) bool {
		a, b := res.NotJudged[i], res.NotJudged[j]
		return a.Lock < b.Lock || (a.Lock == b.Lock && a.Reason < b.Reason)
	})
	return res
}

// ran reports whether e is an AI tool's call that ran, or was refused: not a change held for
// approval, nor the Client's record of a decision on one, nor a read incentru made to show a
// change before it was approved.
func ran(e activity.Entry) bool {
	if e.Tool == activity.ClientTool || e.Tool == activity.PreviewTool {
		return false
	}
	return e.Approval == "" || e.Approval == activity.ApprovalApproved
}

// Reasons a lock could not be judged on a call.
const (
	gone     = "the connection no longer exists"
	unknown  = "its connector does not tell which hosts it reaches"
	early    = "it was recorded before incentru noted where calls go and where filled-in values came from"
	noLookup = "a host name it reaches did not resolve"
)

// judge returns the first lock under r that refuses e, or the locks it could not judge e on.
// Flows are judged only when judgeFlows is set.
func (t *trial) judge(e activity.Entry, r Rules, judgeFlows bool) verdict {
	var v verdict
	gap := func(lock, reason string) { v.gaps = append(v.gaps, Gap{Lock: lock, Reason: reason}) }
	conn := find(r.Data, e.Connection)
	if r.Locks.Connectors != nil {
		if conn == nil {
			gap(Connectors, gone)
		} else if !r.Locks.AllowsConnector(conn.Connector) {
			return verdict{lock: Connectors, why: fmt.Sprintf("%s uses the %s connector, which is not listed", e.Connection, conn.Connector)}
		}
	}
	if r.Locks.ReadOnly && e.Change && !e.DryRun {
		return verdict{lock: ReadOnly, why: "it changes " + e.Connection}
	}
	if r.Locks.ApproveChanges && e.Change && !e.DryRun && e.Approval == "" {
		return verdict{lock: ApproveChanges, why: "it would have waited for your approval in the Client: it changes " + e.Connection}
	}
	egress := r.Locks.Egress
	if egress.PublicOnly || egress.Allow != nil {
		egressGap := func(reason string) {
			if egress.Allow != nil {
				gap(EgressAllow, reason)
			}
			if egress.PublicOnly {
				gap(PublicEgressOnly, reason)
			}
		}
		switch {
		case !e.Reach:
			egressGap(early)
		case e.HostsUnknown:
			egressGap(unknown)
		default:
			if refuser, why, reason := t.egress(egress, e.Hosts); refuser != "" {
				return verdict{lock: refuser, why: why}
			} else if reason != "" {
				egressGap(reason)
			}
		}
	}
	if judgeFlows {
		switch {
		case !e.Reach:
			gap(Flow, early)
		case conn == nil && len(e.Carried) > 0:
			gap(Flow, gone)
		default:
			for _, c := range e.Carried {
				if !c.Stopped && !flowAllows(r.Data, c, conn.ID) {
					return verdict{lock: Flow, why: fmt.Sprintf("it filled in %s from %s on %s", plural(c.N, c.Kind), strings.Join(c.From, " and "), e.Connection)}
				}
			}
		}
	}
	return v
}

// egress returns the egress lock that refuses one of hosts and why, or the reason it could not
// tell.
func (t *trial) egress(egress locks.Egress, hosts []string) (lock, why, reason string) {
	var allow *connector.EgressAllowlist
	if egress.Allow != nil {
		allow, _ = connector.ParseEgressAllow(egress.Allow)
	}
	for _, h := range hosts {
		if allow != nil {
			ok, err := allow.Allows(t.ctx, h, t.resolveFn)
			if err != nil {
				reason = noLookup
				continue
			}
			if !ok {
				return EgressAllow, h + " is not on the list", ""
			}
		}
		if egress.PublicOnly {
			ips := []netip.Addr{}
			if ip, err := netip.ParseAddr(h); err == nil {
				ips = append(ips, ip)
			} else if ips, err = t.resolveFn(t.ctx, h); err != nil {
				reason = noLookup
				continue
			}
			for _, ip := range ips {
				if !connector.PublicAddr(ip) {
					what := h + " is"
					if h != ip.String() {
						what += " " + ip.String() + ","
					}
					return PublicEgressOnly, what + " not a public address", ""
				}
			}
		}
	}
	return "", "", reason
}

// resolveFn resolves host once per trial, waiting at most two seconds.
func (t *trial) resolveFn(ctx context.Context, host string) ([]netip.Addr, error) {
	if r, ok := t.resolve[host]; ok {
		return r.ips, r.err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	ips, err := t.lookup(ctx, host)
	t.resolve[host] = resolved{ips, err}
	return ips, err
}

// letThrough tells whether a call refused for carrying values would run under r: every stopped
// group is allowed by a flow, and no other lock refuses it.
func (t *trial) letThrough(e activity.Entry, r Rules) bool {
	conn := find(r.Data, e.Connection)
	if !e.Reach || conn == nil || len(e.Carried) == 0 {
		return false
	}
	for _, c := range e.Carried {
		if c.Stopped && !flowAllows(r.Data, c, conn.ID) {
			return false
		}
	}
	e.Refused = false
	return t.judge(e, r, true).lock == ""
}

func (t *trial) stoppedWhy(e activity.Entry) string {
	for _, c := range e.Carried {
		if c.Stopped {
			return fmt.Sprintf("it would have filled in %s from %s on %s", plural(c.N, c.Kind), strings.Join(c.From, " and "), e.Connection)
		}
	}
	return ""
}

func flowAllows(d local.Data, c activity.Carry, to string) bool {
	for _, name := range c.From {
		if from := find(d, name); from != nil && d.FlowAllowed(from.ID, to, c.Kind) {
			return true
		}
	}
	return false
}

func find(d local.Data, name string) *local.Connection {
	for i := range d.Connections {
		if d.Connections[i].Name == name {
			return &d.Connections[i]
		}
	}
	return nil
}

func flowsOf(d local.Data) map[string][]local.Flow {
	out := map[string][]local.Flow{}
	for _, c := range d.Connections {
		if len(c.Flows) > 0 {
			out[c.ID] = c.Flows
		}
	}
	return out
}

func plural(n int, kind string) string {
	if n == 1 {
		return "1 " + kind + " value"
	}
	return fmt.Sprintf("%d %s values", n, kind)
}
