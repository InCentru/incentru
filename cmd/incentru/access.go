// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/InCentru/incentru/internal/access"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/routines"
)

const accessUsage = `Usage: incentru access [flags]

Show who has access to what: every person's accounts, from the lists incentru keeps on this
machine. What a system does not say is shown as "not known". Names and addresses are shown on a
terminal only; anywhere else they are replaced.

Flags:
  --filter <filter>        only these people:
                             left            left, by the main list of people, and still has an account
                             admins          administrators
                             no_two_step     sign in without a second step
                             unused          not signed in for 90 days
                             off_elsewhere   turned off in one system, but not in another
                             not_in_main     not in the main list of people
  --system <system>        only accounts in this system
  --main <system>          make this system the main list of people
  --all                    customers, subscribers and contacts too
  --json                   print JSON
  --state-dir <dir>        the state directory
`

func runAccess(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) > 0 && (args[0] == "help" || args[0] == "-h" || args[0] == "--help") {
		fmt.Fprint(stdout, accessUsage)
		return 0
	}
	l := newLocalFlags("access", stderr)
	filter := l.flags.String("filter", "", "only these people")
	system := l.flags.String("system", "", "only accounts in this system")
	main := l.flags.String("main", "", "make this system the main list of people")
	all := l.flags.Bool("all", false, "customers, subscribers and contacts too")
	asJSON := l.flags.Bool("json", false, "print JSON")
	positional, code, ok := l.parse(args)
	if !ok {
		return code
	}
	if len(positional) > 0 {
		return complain(stderr, 2, "incentru access takes only flags: %q is not one", positional[0])
	}
	if *filter != "" && !slices.Contains(access.Filters, *filter) {
		return complain(stderr, 2, "there is no filter %q: the filters are %s", *filter, strings.Join(access.Filters, ", "))
	}
	o := &nodeOps{directory: stateDir(*l.dir, getenv), locksFile: *l.locksFile, getenv: getenv}
	if *main != "" {
		if err := o.SetMainList(ctx, *main); err != nil {
			return complain(stderr, 1, "%v", err)
		}
	}
	q := client.PeopleAccessQuery{Filter: *filter, Outside: *all, Limit: maxAccessRows}
	if *system != "" {
		q.Systems = []string{*system}
	}
	v, err := o.PeopleAccess(ctx, q)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	for len(v.Rows) < v.Total {
		q.Offset = len(v.Rows)
		more, err := o.PeopleAccess(ctx, q)
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		if len(more.Rows) == 0 {
			break
		}
		v.Rows = append(v.Rows, more.Rows...)
	}
	names := stdoutIsTerminal(stdout)
	if !names {
		if err := o.hideNames(&v); err != nil {
			return complain(stderr, 1, "%v", err)
		}
	}
	if *asJSON {
		e := json.NewEncoder(stdout)
		e.SetIndent("", "  ")
		if err := e.Encode(v); err != nil {
			return complain(stderr, 1, "%v", err)
		}
		return 0
	}
	printAccess(v, *filter, stdout)
	return 0
}

// hideNames replaces people's names, addresses and logins, and leaves out the ids that could
// lead back to them.
func (o *nodeOps) hideNames(v *client.PeopleAccessView) error {
	c, err := o.index()
	if err != nil || c == nil {
		return err
	}
	var values []any
	each := func(f func(s *string)) {
		for i := range v.Rows {
			r := &v.Rows[i]
			f(&r.Name)
			f(&r.Email)
			for j := range r.Cells {
				f(&r.Cells[j].Login)
			}
		}
		for i := range v.Fine {
			f(&v.Fine[i].Name)
		}
	}
	each(func(s *string) { values = append(values, *s) })
	masked, _ := routines.StandIns(c.Store, nil)(values).([]any)
	if len(masked) != len(values) {
		return fmt.Errorf("the names could not be replaced")
	}
	i := 0
	each(func(s *string) { *s = fmt.Sprint(masked[i]); i++ })
	for i := range v.Rows {
		v.Rows[i].ID, v.Rows[i].Maybe = "", nil
		for j := range v.Rows[i].Cells {
			v.Rows[i].Cells[j].Account = ""
		}
	}
	for i := range v.Fine {
		v.Fine[i].Account, v.Fine[i].Person = "", ""
	}
	return nil
}

func printAccess(v client.PeopleAccessView, filter string, w io.Writer) {
	switch {
	case len(v.Systems) == 0:
		fmt.Fprintln(w, "No system's people are listed yet. See 'incentru index status'.")
		return
	case v.Main == nil:
		fmt.Fprintln(w, "Main list of people: not chosen. Choose it with 'incentru access --main <system>'.")
	case !v.Main.Whole:
		fmt.Fprintf(w, "Main list of people: %s. It was not read to its end, so nobody is said to be missing from it.\n", v.Main.System)
	default:
		fmt.Fprintf(w, "Main list of people: %s\n", v.Main.System)
	}
	fmt.Fprintln(w)
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "PERSON\tSYSTEM\tLOGIN\tON\tADMIN\t2ND STEP\tLAST SIGN-IN\tWHY")
	for _, r := range v.Rows {
		for i, c := range r.Cells {
			name, why := r.Name, ""
			if i > 0 {
				name = ""
			}
			if c.Left && !c.Fine {
				why = r.Words
			}
			last := "not known"
			if !c.LastSignIn.IsZero() {
				last = c.LastSignIn.Local().Format(time.DateOnly)
			}
			admin := yesNo(c.Admin)
			if c.AdminBy != "" {
				admin += " (" + c.AdminBy + ")"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", name, c.System, c.Login, yesNo(c.On), admin, yesNo(c.TwoStep), last, why)
		}
	}
	tw.Flush()
	fmt.Fprintf(w, "\n%d of %d people\n", v.Total, v.Everyone)
	if filter != "" {
		for _, n := range v.NotSaid {
			fmt.Fprintf(w, "Not known for %d of %d accounts in %s.\n", n.Count, n.Of, n.System)
		}
	}
}

func yesNo(b *bool) string {
	switch {
	case b == nil:
		return "not known"
	case *b:
		return "yes"
	}
	return "no"
}
