// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/locktrial"
)

const locksUsage = `Usage:
  incentru locks try [--days N] [--json] LOCKS       what LOCKS would have refused in past AI calls
  incentru locks try --from-now LOCKS                keep trying LOCKS from now on; nothing is refused
  incentru locks trial [--json]                      what the locks being tried would have refused so far
  incentru locks trial --turn-on | --stop            turn the locks being tried on, or stop trying them

Try locks against the AI calls this machine recorded before turning them on. A trial only reads
the activity record: it never refuses a call. The locks tried are added to your own locks.

LOCKS:
  --read-only                       AI tools read but never change
  --approve-changes                 every change waits for your approval in the Client
  --public-egress-only              actions reach public addresses only
  --egress-allow LIST               actions reach only these host names, *.suffix names, IPs and CIDRs
  --connectors LIST                 incentru runs only these connectors
  --allow-flow FROM:TO[:kind,...]   fill in values read from FROM on TO as well (try only)
  --remove-flow FROM:TO[:kind,...]  stop that flow, or only those kinds (try only)

Addresses are judged as host names resolve now. Every command also takes --state-dir DIR and
--locks-file FILE.

`

// runLocks runs `incentru locks`.
func runLocks(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) == 0 || (args[0] != "try" && args[0] != "trial") {
		if len(args) > 0 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help") {
			fmt.Fprint(stdout, locksUsage)
			return 0
		}
		fmt.Fprint(stderr, locksUsage)
		return 2
	}
	cmd := args[0]
	flags := flag.NewFlagSet("locks "+cmd, flag.ContinueOnError)
	flags.SetOutput(stderr)
	dir := flags.String("state-dir", "", stateDirHelp)
	locksFile := flags.String("locks-file", "", "the owner's lock file (or set INCENTRU_LOCKS_FILE; default "+
		locks.DefaultFile+")")
	asJSON := flags.Bool("json", false, "print the result as JSON")
	days := flags.Int("days", tryDays, "how many days of recorded calls to try against, at most 365")
	fromNow := flags.Bool("from-now", false, "keep trying the locks from now on instead")
	turnOn := flags.Bool("turn-on", false, "turn the locks being tried on")
	stop := flags.Bool("stop", false, "stop trying the locks")
	readOnly := flags.Bool("read-only", false, "AI tools read but never change")
	approveChanges := flags.Bool("approve-changes", false, "every change waits for your approval in the Client")
	publicOnly := flags.Bool("public-egress-only", false, "actions reach public addresses only")
	egressAllow := flags.String("egress-allow", "", "comma-separated host names, *.suffix names, IPs and CIDRs actions may reach")
	connectors := flags.String("connectors", "", "comma-separated connectors incentru may run")
	var allowFlows, removeFlows multi
	flags.Var(&allowFlows, "allow-flow", "FROM:TO[:kind,...]: fill in values read from FROM on TO (repeatable)")
	flags.Var(&removeFlows, "remove-flow", "FROM:TO[:kind,...]: stop that flow, or only those kinds (repeatable)")
	flags.Usage = func() {
		fmt.Fprint(stderr, locksUsage)
		flags.PrintDefaults()
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	usageErr := func(msg string) int {
		fmt.Fprintf(stderr, "incentru locks %s: %s\n", cmd, msg)
		return 2
	}
	if flags.NArg() > 0 {
		flags.Usage()
		return 2
	}
	set := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { set[f.Name] = true })
	lockFlags := set["read-only"] || set["approve-changes"] || set["public-egress-only"] || set["egress-allow"] || set["connectors"]
	flowFlags := len(allowFlows)+len(removeFlows) > 0
	switch {
	case cmd == "trial" && (lockFlags || flowFlags || set["days"] || *fromNow):
		return usageErr("give the locks to try to `incentru locks try`")
	case cmd == "trial" && *turnOn && *stop:
		return usageErr("give --turn-on or --stop, not both")
	case cmd == "try" && (*turnOn || *stop):
		return usageErr("--turn-on and --stop are for `incentru locks trial`")
	case cmd == "try" && !lockFlags && !flowFlags:
		return usageErr("give at least one lock or flow to try")
	case cmd == "try" && lockFlags && flowFlags:
		return usageErr("try locks and flows one at a time")
	case *fromNow && flowFlags:
		return usageErr("flows are tried against past calls only; leave out --from-now")
	}

	directory := stateDir(*dir, getenv)
	ops := &nodeOps{directory: directory, locksFile: *locksFile, explicitDir: true, getenv: getenv}
	ctx := context.Background()
	fail := func(err error) int {
		fmt.Fprintf(stderr, "incentru locks %s: %v\n", cmd, err)
		return 1
	}

	if cmd == "trial" && (*turnOn || *stop) {
		if _, err := ops.EndLockTrial(ctx, *turnOn); err != nil {
			return fail(err)
		}
		if *turnOn {
			fmt.Fprintln(stdout, "The locks being tried are on; incentru applies them when it next starts.")
		} else {
			fmt.Fprintln(stdout, "Stopped trying the locks.")
		}
		return 0
	}

	var v client.TrialView
	var err error
	switch {
	case cmd == "trial":
		v, err = ops.LockTrial(ctx)
	case flowFlags:
		var flows []client.Flow
		if flows, err = cliFlows(ops, allowFlows, removeFlows); err == nil {
			v, err = ops.TryLocks(ctx, client.TryRequest{Flows: &flows, Days: *days})
		}
	default:
		var mine locks.Locks
		if mine, err = locks.LoadUser(directory); err != nil {
			return fail(err)
		}
		add := locks.Locks{ReadOnly: *readOnly, ApproveChanges: *approveChanges}
		add.Egress.PublicOnly = *publicOnly
		if set["egress-allow"] {
			add.Egress.Allow = splitList(*egressAllow)
		}
		if set["connectors"] {
			c := splitList(*connectors)
			add.Connectors = &c
		}
		form := userLocksView(mine.Merge(add))
		if *fromNow {
			v, err = ops.StartLockTrial(ctx, form)
		} else {
			v, err = ops.TryLocks(ctx, client.TryRequest{Locks: &form, Days: *days})
		}
	}
	if err != nil {
		return fail(err)
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(v)
		return 0
	}
	printTrial(stdout, v, cmd, *fromNow, flowFlags)
	return 0
}

func splitList(s string) []string {
	out := []string{}
	for v := range strings.SplitSeq(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// cliFlows returns every flow between connections with --allow-flow and --remove-flow applied.
func cliFlows(ops *nodeOps, allow, remove []string) ([]client.Flow, error) {
	_, data, err := ops.open()
	if err != nil {
		return nil, err
	}
	data.Connections = append([]local.Connection(nil), data.Connections...)
	apply := func(flag string, values []string, allow bool) error {
		for _, v := range values {
			from, rest, ok := strings.Cut(v, ":")
			i := data.Find(strings.TrimSpace(from))
			if !ok || i < 0 {
				return fmt.Errorf("--%s %s: give FROM:TO[:kind,...] with the names of local connections", flag, v)
			}
			var a, r []string
			if allow {
				a = []string{rest}
			} else {
				r = []string{rest}
			}
			if err := changeFlows(&data, data.Connections[i].ID, a, r); err != nil {
				return err
			}
		}
		return nil
	}
	if err := apply("allow-flow", allow, true); err != nil {
		return nil, err
	}
	if err := apply("remove-flow", remove, false); err != nil {
		return nil, err
	}
	flows := []client.Flow{}
	for _, f := range data.NamedFlows() {
		flows = append(flows, client.Flow{From: f.From, To: f.To, Kinds: f.Kinds})
	}
	return flows, nil
}

// printTrial prints what a trial found, and the next step.
func printTrial(w io.Writer, v client.TrialView, cmd string, fromNow, flows bool) {
	if cmd == "try" && fromNow {
		fmt.Fprintf(w, "Trying these locks from %s on. Nothing is refused because of them.\n", v.Since.Format("2 Jan 2006 15:04 UTC"))
		fmt.Fprintln(w, "To see what they would have refused: incentru locks trial")
		return
	}
	if cmd == "trial" && !v.Running {
		fmt.Fprintln(w, "No locks are being tried. To start: incentru locks try --from-now LOCKS")
		return
	}
	if v.Calls == 0 {
		fmt.Fprintln(w, "No AI calls are recorded in that time, so there is nothing to try against.")
	} else {
		fmt.Fprintf(w, "Checked %s from %s on. ", count(v.Calls, "call"), v.Oldest.UTC().Format("2 Jan 2006"))
		switch v.RefusedN {
		case 0:
			fmt.Fprintln(w, "None would have been refused.")
		case 1:
			fmt.Fprintln(w, "1 would have been refused:")
		default:
			fmt.Fprintf(w, "%d would have been refused:\n", v.RefusedN)
		}
	}
	row := func(c locktrial.Call) {
		fmt.Fprintf(w, "  %s  %s  %s %s  %s: %s\n", c.Time.UTC().Format("2006-01-02 15:04 UTC"), c.Tool, c.Connection, c.Action, v.Titles[c.Lock], c.Why)
	}
	for _, c := range v.Refused {
		row(c)
	}
	if v.RefusedN > len(v.Refused) {
		fmt.Fprintf(w, "  and %d more\n", v.RefusedN-len(v.Refused))
	}
	if v.LetThroughN > 0 {
		fmt.Fprintf(w, "%s would have run:\n", count(v.LetThroughN, "refused call"))
		for _, c := range v.LetThrough {
			row(c)
		}
	}
	for _, g := range v.NotJudged {
		fmt.Fprintf(w, "%s was not judged on %s: %s.\n", v.Titles[g.Lock], count(g.N, "call"), g.Reason)
	}
	switch {
	case v.Running:
		fmt.Fprintln(w, "To turn them on: incentru locks trial --turn-on. To stop trying: incentru locks trial --stop")
	case flows:
		fmt.Fprintln(w, "To change the flows: incentru connection set FROM --allow-flow TO[:kind,...] or --remove-flow TO[:kind,...], or the Client, Privacy.")
	default:
		fmt.Fprintln(w, "To keep trying them from now on: incentru locks try --from-now with the same locks. To turn them on: the Client, Settings, Your own safety rules.")
	}
}

// count is n with the noun, plural when n is not 1.
func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
