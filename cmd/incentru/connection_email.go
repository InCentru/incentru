// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/mailfind"
)

// connectionEmail sets up sending, and reading when asked, from an email address and its password.
func connectionEmail(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	l := newLocalFlags("connection email", stderr)
	read := l.flags.Bool("read", false, "also set up reading the mailbox")
	tell := l.flags.Bool("tell", false, "also send you what can't wait and the morning summary at this address")
	yes := l.flags.Bool("yes", false, "accept mail servers on another domain than the address")
	rest, code, ok := l.parse(args)
	if !ok {
		return code
	}
	if len(rest) != 1 {
		return complain(stderr, 2, "give the address: incentru connection email you@example.org")
	}
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	o := &nodeOps{directory: stateDir(*l.dir, getenv), locksFile: *l.locksFile, getenv: getenv, log: log}
	f, err := o.FindEmail(ctx, rest[0])
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	const hand = "Set it up by hand with: incentru connection add smtp"
	switch f.Way {
	case mailfind.WayUnknown:
		return complain(stderr, 1, "the mail servers of this address were not found. %s", hand)
	case mailfind.WayNone:
		return complain(stderr, 1, "%s does not let programs sign in with a password. Use another address", f.Provider)
	case mailfind.WayConnection:
		switch {
		case f.Through != nil:
			return complain(stderr, 1, "%s does not take a password from programs. Send through %s instead: incentru reach add email --through %s --to %s",
				f.Provider, f.Through.Name, f.Through.Name, f.Address)
		case f.Connect != nil:
			return complain(stderr, 1, "%s does not take a password from programs. Add the %s connection instead, with an address to send from", f.Provider, f.Connect.Key)
		}
		return complain(stderr, 1, "%s does not take a password from programs. Use another address", f.Provider)
	}
	in := client.EmailEdit{Address: f.Address, Tell: *tell}
	if f.Have == "" {
		in.Send = f.Send
	}
	if *read && f.HaveRead == "" {
		in.Read = f.Read
	}
	if in.Send == nil && in.Read == nil {
		if f.Have != "" {
			return complain(stderr, 1, "this address is set up already, as %s", f.Have)
		}
		return complain(stderr, 1, "no server that sends mail for this address was found. %s", hand)
	}
	fmt.Fprintf(stdout, "Mail for this address is with %s.\n", f.Provider)
	for _, s := range []struct {
		what string
		at   *mailfind.Server
	}{{"Sends", in.Send}, {"Reads", in.Read}} {
		if s.at != nil {
			fmt.Fprintf(stdout, "  %s through %s, port %d\n", s.what, s.at.Host, s.at.Port)
		}
	}
	if f.Elsewhere && !*yes {
		if !stdinIsTerminal() {
			return complain(stderr, 1, "these servers are on another domain than the address. If that is who provides your email, add --yes")
		}
		fmt.Fprint(stdout, "Is that who provides your email? Your password goes there. [y/N] ")
		line, _ := stdinReader().ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			return complain(stderr, 1, "nothing was added. %s", hand)
		}
	}
	field := "Password"
	if f.Way == mailfind.WayAppPassword {
		field = "App password"
		fmt.Fprintf(stdout, "%s needs an app password: a separate one, for one program.\n", f.Provider)
		for i, s := range f.Steps {
			fmt.Fprintf(stdout, "  %d. %s\n", i+1, s)
		}
	}
	if f.Note != "" {
		fmt.Fprintln(stdout, f.Note)
	}
	if f.Page != "" {
		fmt.Fprintln(stdout, f.Page)
	}
	if in.Password, err = readSecret(stdinReader(), field, stderr); err != nil {
		return complain(stderr, 1, "%v", err)
	}
	out, err := client.SetUpEmail(ctx, o, &sync.Mutex{}, in)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if p := out.Problem; p != nil {
		return complain(stderr, 1, "%s", strings.TrimSpace(strings.Join([]string{p.Title, p.Fix, p.Page}, " ")))
	}
	if out.Send != "" {
		fmt.Fprintf(stdout, "Added %s. A test email is on its way to %s.\n", out.Send, out.SentTo)
	}
	if out.Read != "" {
		fmt.Fprintf(stdout, "Added %s, which reads the mailbox.\n", out.Read)
	}
	if out.Told {
		fmt.Fprintln(stdout, "What can't wait and the morning summary come to this address. Change that with: incentru reach")
	}
	if p := out.ReadProblem; p != nil {
		return complain(stderr, 1, "reading the mailbox is not set up. %s", strings.TrimSpace(strings.Join([]string{p.Title, p.Fix, p.Page}, " ")))
	}
	return 0
}
