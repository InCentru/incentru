// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/routines"
)

func accessNames(v client.PeopleAccessView) string {
	var out []string
	for _, r := range v.Rows {
		out = append(out, r.Name)
	}
	return strings.Join(out, ", ")
}

func TestExampleOrgShowsWhoLeftAndEveryAdministrator(t *testing.T) {
	env, directory := startIndexedDemoWith(t, func(context.Context, string) error { return nil })
	ops := &nodeOps{directory: directory, getenv: func(name string) string { return env[name] }}
	ctx := context.Background()
	look := func(q client.PeopleAccessQuery) client.PeopleAccessView {
		t.Helper()
		v, err := ops.PeopleAccess(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	filtered := look(client.PeopleAccessQuery{Filter: "left", Systems: []string{demoWordPressName}})
	if len(filtered.Rows) != 1 {
		t.Fatal(filtered.Rows)
	}
	for _, cell := range filtered.Rows[0].Cells {
		if cell.Found != (cell.System == demoWordPressName) {
			t.Errorf("wrong account selected: %+v", cell)
		}
	}
	left := look(client.PeopleAccessQuery{Filter: "left"})
	if left.Main == nil || left.Main.System != demoDirectoryName || !left.Main.Chosen || !left.Main.Whole {
		t.Fatalf("main list: %+v", left.Main)
	}
	if accessNames(left) != "Viktor Olsen" || left.Rows[0].Words != "Not in staff-directory, but has an address at example.org" {
		t.Fatalf("left: %+v", left.Rows)
	}
	n := slices.IndexFunc(left.Rows[0].Cells, func(c client.AccessCell) bool { return c.System == demoWordPressName })
	if n < 0 || len(left.Rows[0].Cells) != 2 {
		t.Fatalf("accounts left behind: %+v", left.Rows[0].Cells)
	}
	cell := left.Rows[0].Cells[n]
	if cell.On != nil || cell.TwoStep != nil || !cell.LastSignIn.IsZero() || !cell.Left {
		t.Errorf("the website does not say whether an account is on: %+v", cell)
	}
	admins := look(client.PeopleAccessQuery{Filter: "admins"})
	if accessNames(admins) != "Hana Sato, Lena Hartmann, Omar Haddad" {
		t.Errorf("administrators: %s", accessNames(admins))
	}
	for _, r := range admins.Rows {
		if r.Name == "Omar Haddad" && !slices.ContainsFunc(r.Cells, func(c client.AccessCell) bool { return c.AdminBy == "administrators" }) {
			t.Errorf("why Omar is an administrator: %+v", r.Cells)
		}
	}
	// Every list has somebody in it, and says for which of their accounts.
	for _, c := range []struct{ filter, people, found string }{
		{"no_two_step", "Lena Hartmann", "helpdesk"},
		{"unused", "Mei Chen, Viktor Olsen", "helpdesk devices"},
		{"off_elsewhere", "Daniel Mensah", "devices helpdesk office-suite staff-directory"},
		{"not_in_main", "Viktor Olsen", "devices website-admin"},
	} {
		v := look(client.PeopleAccessQuery{Filter: c.filter})
		var found []string
		for _, r := range v.Rows {
			var in []string
			for _, x := range r.Cells {
				if x.Found {
					in = append(in, x.System)
				}
			}
			slices.Sort(in)
			found = append(found, in...)
		}
		if accessNames(v) != c.people || strings.Join(found, " ") != c.found {
			t.Errorf("%s: %s in %v", c.filter, accessNames(v), found)
		}
	}
	unsaid := map[string]string{}
	for _, s := range left.Systems {
		unsaid[s.System] = strings.Join(s.Unsaid, " ")
	}
	if unsaid[demoWordPressName] != "on two_step last_sign_in" || unsaid[demoDirectoryName] != "other_admins two_step" ||
		unsaid[demoDevicesName] != "" || unsaid[demoAPIName] != "" || unsaid[demoChatName] != "last_sign_in" {
		t.Errorf("what the systems don't say: %v", unsaid)
	}
	if v := look(client.PeopleAccessQuery{Text: "clara weiss"}); v.Total != 0 {
		t.Errorf("a subscriber is among the staff: %s", accessNames(v))
	}
	if v := look(client.PeopleAccessQuery{Text: "clara weiss", Outside: true}); v.Total != 1 || !v.Rows[0].Cells[0].Outside {
		t.Errorf("with subscribers: %s", accessNames(v))
	}

	// The morning check finds the account too.
	e, err := ops.routineEngine()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(e.Watches(t.Context()), func(w routines.WatchInfo) bool { return w.Ref == routines.LeftAccess }) {
		t.Error("the check for people who left is not offered")
	}

	// Fine as it is, and not after all.
	setFine := func(fine bool) {
		for _, c := range left.Rows[0].Cells {
			if err := ops.SetAccessFine(ctx, client.AccessFineEdit{Account: c.Account, Reason: "missing", Fine: fine}); err != nil {
				t.Fatal(err)
			}
		}
	}
	setFine(true)
	if v := look(client.PeopleAccessQuery{Filter: "left"}); v.Total != 0 || len(v.Fine) != 2 || v.Fine[0].Name != "Viktor Olsen" {
		t.Errorf("fine: %d left, %+v", v.Total, v.Fine)
	}
	setFine(false)

	// Taking his access away on the website clears it: a subscriber can do nothing there.
	if code, out, errOut := invoke(t, env, "tasks", "run", "recipe:someone_leaving", "--input", "person=viktor.olsen@example.org", "--yes"); code != 0 {
		t.Fatalf("someone is leaving: %d %s%s", code, out, errOut)
	}
	if code, out, errOut := invoke(t, env, "index", "refresh"); code != 0 {
		t.Fatalf("index refresh: %d %s%s", code, out, errOut)
	}
	if v := look(client.PeopleAccessQuery{Filter: "left"}); v.Total != 0 {
		t.Errorf("after his access was taken away: %+v", v.Rows)
	}
}

func TestAccessCommandNamesPeopleOnATerminalOnly(t *testing.T) {
	env, _ := startIndexedDemoWith(t, func(context.Context, string) error { return nil })
	code, out, errOut := invoke(t, env, "access", "--filter", "left", "--json")
	if code != 0 || strings.Contains(strings.ToLower(out), "viktor") || strings.Contains(out, `"account": "`+"c") || !strings.Contains(out, `"total": 1`) {
		t.Fatalf("into a pipe: %d %s%s", code, out, errOut)
	}
	old := stdoutIsTerminal
	stdoutIsTerminal = func(io.Writer) bool { return true }
	t.Cleanup(func() { stdoutIsTerminal = old })
	code, out, _ = invoke(t, env, "access", "--filter", "left")
	if code != 0 || !strings.Contains(out, "Viktor Olsen") || !strings.Contains(out, "not known") || !strings.Contains(out, "Not in staff-directory") {
		t.Fatalf("on a terminal: %d %s", code, out)
	}
	if code, _, errOut := invoke(t, env, "access", "--main", "nowhere"); code != 1 || !strings.Contains(errOut, "nowhere") {
		t.Errorf("a main list that is not there: %d %s", code, errOut)
	}
	if code, out, _ := invoke(t, env, "access", "--main", demoWordPressName, "--filter", "not_in_main"); code != 0 || !strings.Contains(out, "Main list of people: "+demoWordPressName) {
		t.Errorf("another main list: %d %s", code, out)
	}
}
