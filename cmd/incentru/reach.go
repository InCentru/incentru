// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/local"
)

const reachUsage = `Usage: incentru reach <command> [arguments]

How you hear from incentru: what can't wait (a website down, a new administrator, a change
waiting for your OK), and the rest, in the morning summary.

Commands:
  list [--json]              the ways to reach you, and whether the last message went out
  add email --through <connection> --to <address>
                             by email; repeat --to for more addresses
  add chat --through <connection> [--channel <channel>]
                             through a system that can post a message, such as Slack or Matrix
  add phone                  on your phone, with the ntfy app
  remove <id>                stop using a way
  test [<id>]                send a test message, by every way or by one
  quiet <from>-<to> | off    quiet hours, such as 22:00-07:00: what happens is told after them
  summary <time>             when the morning summary goes out, such as 08:30

Flags:
  --urgent                   with add: only what can't wait
  --rest                     with add: only the rest; without either flag, both
  --state-dir <dir>          the state directory

Nothing is watched while this computer is off or asleep; incentru on a server watches day and
night. People's details are replaced in every message.
`

func runReach(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, reachUsage)
		return 2
	}
	cmd := args[0]
	if cmd == "help" || cmd == "-h" || cmd == "--help" {
		fmt.Fprint(stdout, reachUsage)
		return 0
	}
	l := newLocalFlags("reach "+cmd, stderr)
	asJSON := l.flags.Bool("json", false, "print JSON")
	through := l.flags.String("through", "", "the connection the messages go through")
	channel := l.flags.String("channel", "", "the channel, room or topic the messages go to")
	onlyUrgent := l.flags.Bool("urgent", false, "only what can't wait")
	onlyRest := l.flags.Bool("rest", false, "only the rest")
	var to multi
	l.flags.Var(&to, "to", "an address the emails go to; repeat for more")
	rest, code, ok := l.parse(args[1:])
	if !ok {
		return code
	}
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	o := &nodeOps{directory: stateDir(*l.dir, getenv), locksFile: *l.locksFile, getenv: getenv, log: log}
	v, err := o.Reach(ctx)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	save := func(said string) int {
		if _, err := o.SetReach(ctx, v.ReachSettings); err != nil {
			return complain(stderr, 1, "%v", err)
		}
		fmt.Fprintln(stdout, said)
		return 0
	}
	switch cmd {
	case "list":
		if len(rest) > 0 {
			return complain(stderr, 2, "'incentru reach list' takes no arguments")
		}
		if *asJSON {
			return printJSON(stdout, stderr, v)
		}
		return reachList(v, stdout, stderr)
	case "add":
		if len(rest) != 1 {
			return complain(stderr, 2, "say how: incentru reach add email, chat or phone")
		}
		when := client.ReachWhen{Urgent: *onlyUrgent || !*onlyRest, Rest: *onlyRest || !*onlyUrgent}
		if rest[0] == local.ReachPhone {
			return reachAddPhone(ctx, o, when, stdout, stderr)
		}
		if rest[0] != local.ReachEmail && rest[0] != local.ReachChat {
			return complain(stderr, 2, "%q is not a way: use email, chat or phone", rest[0])
		}
		if *through == "" {
			return complain(stderr, 2, "name the connection the messages go through with --through; see them with: incentru connection list")
		}
		v.Ways = append(v.Ways, client.ReachWay{Kind: rest[0], Connection: *through, Channel: *channel, To: to, ReachWhen: when})
		return save("Added. Send a test with: incentru reach test")
	case "remove":
		if len(rest) != 1 {
			return complain(stderr, 2, "name the way: incentru reach remove <id>")
		}
		i := slices.IndexFunc(v.Ways, func(w client.ReachWay) bool { return w.ID == rest[0] })
		if i < 0 {
			return complain(stderr, 1, "there is no way %q; see them with: incentru reach list", rest[0])
		}
		v.Ways = slices.Delete(v.Ways, i, i+1)
		return save("Removed.")
	case "test":
		return reachTest(ctx, o, v, rest, stdout, stderr)
	case "quiet":
		if len(rest) != 1 {
			return complain(stderr, 2, "say when: incentru reach quiet 22:00-07:00, or off")
		}
		if rest[0] == "off" {
			v.QuietFrom, v.QuietTo = "", ""
			return save("No quiet hours.")
		}
		from, until, ok := strings.Cut(rest[0], "-")
		if !ok || from == "" || until == "" {
			return complain(stderr, 2, "write the quiet hours like 22:00-07:00")
		}
		v.QuietFrom, v.QuietTo = from, until
		return save("Quiet from " + from + " to " + until + ".")
	case "summary":
		if len(rest) != 1 {
			return complain(stderr, 2, "say when: incentru reach summary 08:30")
		}
		v.SummaryAt = rest[0]
		return save("The morning summary goes out at " + rest[0] + ".")
	}
	fmt.Fprint(stderr, reachUsage)
	return 2
}

func reachList(v client.ReachView, stdout, stderr io.Writer) int {
	yes := func(b bool) string {
		if b {
			return "yes"
		}
		return "no"
	}
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "WAY\tHOW\tCAN'T WAIT\tTHE REST\tLAST MESSAGE")
	fmt.Fprintf(tw, "computer\tthis computer\t%s\t%s\t\n", yes(v.Here.Urgent), yes(v.Here.Rest))
	for _, w := range v.Ways {
		how := w.Kind + " through " + w.Name
		if len(w.To) > 0 {
			how += " to " + strings.Join(w.To, ", ")
		}
		if w.Channel != "" {
			how += ", " + w.Channel
		}
		last := "none yet"
		if !w.Last.IsZero() {
			last = w.Last.Local().Format("2006-01-02 15:04")
		}
		if w.Problem != "" {
			last = "not sent: " + w.Problem
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", w.ID, how, yes(w.Urgent), yes(w.Rest), last)
	}
	if code := flushed(tw, stderr); code != 0 {
		return code
	}
	if v.QuietFrom != "" {
		fmt.Fprintf(stdout, "\nQuiet from %s to %s.", v.QuietFrom, v.QuietTo)
	}
	fmt.Fprintf(stdout, "\nThe morning summary goes out at %s.\n", v.SummaryAt)
	return 0
}

func reachAddPhone(ctx context.Context, o *nodeOps, when client.ReachWhen, stdout, stderr io.Writer) int {
	p, err := o.ReachPhone(ctx)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	for i := range p.View.Ways {
		if p.View.Ways[i].ID == p.ID {
			p.View.Ways[i].ReachWhen = when
		}
	}
	if _, err := o.SetReach(ctx, p.View.ReachSettings); err != nil {
		return complain(stderr, 1, "%v", err)
	}
	fmt.Fprintf(stdout, "Install the ntfy app on your phone and subscribe to this topic on %s:\n\n  %s\n\n"+
		"Anyone who knows the topic can read the messages, so keep it to yourself.\n"+
		"On Android this link does it: %s\nThen send a test with: incentru reach test %s\n", p.Server, p.Topic, p.Link, p.ID)
	return 0
}

func reachTest(ctx context.Context, o *nodeOps, v client.ReachView, ids []string, stdout, stderr io.Writer) int {
	ways := v.Ways
	if len(ids) > 0 {
		ways = slices.DeleteFunc(slices.Clone(ways), func(w client.ReachWay) bool { return !slices.Contains(ids, w.ID) })
	}
	if len(ways) == 0 {
		return complain(stderr, 1, "there is no such way to reach you; add one with: incentru reach add")
	}
	code := 0
	for _, w := range ways {
		if err := o.TestReach(ctx, w); err != nil {
			code = complain(stderr, 1, "%s: %v", w.ID, err)
			continue
		}
		fmt.Fprintf(stdout, "%s: sent.\n", w.ID)
	}
	return code
}
