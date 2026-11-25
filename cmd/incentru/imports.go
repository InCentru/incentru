// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/identity"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
)

// importContext is what decides where each local connection stands with the organisation.
type importContext struct {
	state   identity.State
	answers local.Imports
}

// loadImportContext reads the node's identity and the control plane's answers in directory.
func loadImportContext(directory string) (importContext, error) {
	store, err := identity.Open(directory)
	if err != nil {
		return importContext{}, err
	}
	state, err := store.Load()
	if err != nil && !errors.Is(err, identity.ErrNone) {
		return importContext{}, err
	}
	answers, err := local.LoadImports(directory)
	if err != nil {
		return importContext{}, err
	}
	return importContext{state: state, answers: answers}, nil
}

// status is local.ImportStatus for this node's organisation.
func (ic importContext) status(c local.Connection) (string, local.ImportOutcome) {
	return local.ImportStatus(c, ic.answers, ic.state.OrgID)
}

// counts returns how many connections are imported, pending and undecided.
func (ic importContext) counts(data local.Data) (imported, pending, undecided int) {
	for _, c := range data.Connections {
		switch s, _ := ic.status(c); s {
		case local.ImportImported:
			imported++
		case local.ImportPending:
			pending++
		case local.ImportUndecided:
			undecided++
		}
	}
	return imported, pending, undecided
}

// blocked says why this node cannot import, or "".
func (ic importContext) blocked(inForce locks.Locks) string {
	switch {
	case inForce.OrgKey == locks.OrgKeyNever:
		return "this node never holds the org key (its owner's lock), so it cannot import connections"
	case slices.Contains(ic.state.Tags, "local"):
		return "this node is tagged local, and local nodes never hold the org key, so it cannot import connections"
	}
	return ""
}

// refuseImported refuses changing a connection that has been imported: the organisation's copy is
// the one to change.
func (ic importContext) refuseImported(c local.Connection) error {
	if s, out := ic.status(c); s == local.ImportImported {
		return conflictError{fmt.Errorf("%s is imported to the organisation as %s: change it there", c.Name, out.Name)}
	}
	return nil
}

// conflictError is a change the connection's state does not allow.
type conflictError struct{ error }

// notFoundError names something that does not exist.
type notFoundError struct{ error }

// chooseImports records the owner's choices in data, which the caller saves. Choosing needs an
// enrolled node; choosing to import is refused under the owner's org_key never lock, and an
// imported connection cannot be chosen again.
func chooseImports(directory, locksFile string, getenv func(string) string, data *local.Data,
	choices []client.ImportChoice, now time.Time) error {
	ic, err := loadImportContext(directory)
	if err != nil {
		return err
	}
	if ic.state.OrgID == "" {
		return conflictError{fmt.Errorf("this node has not joined an organisation")}
	}
	inForce, err := ownerLocks(locksFile, directory, getenv)
	if err != nil {
		return err
	}
	for _, ch := range choices {
		i := data.Find(ch.Name)
		if i < 0 {
			return notFoundError{fmt.Errorf("there is no local connection called %q", ch.Name)}
		}
		if s, out := ic.status(data.Connections[i]); s == local.ImportImported {
			return conflictError{fmt.Errorf("%s is imported already, as %s", ch.Name, out.Name)}
		}
		if ch.Import && inForce.OrgKey == locks.OrgKeyNever {
			what := "importing the connection " + ch.Name
			locks.NewRecorder(directory, quietLog()).Record(locks.Refusal{Lock: locks.OrgKey, What: what})
			return lockRefusal{fmt.Errorf("this node's owner locked %s to never: %s", locks.OrgKey, what)}
		}
	}
	for _, ch := range choices {
		i := data.Find(ch.Name)
		data.Connections[i].Import = &local.ImportChoice{
			OrgID: ic.state.OrgID, Import: ch.Import, Personal: ch.Personal, At: now,
		}
	}
	return nil
}

// connectionImport records the owner's choice for the named connections, or all of them that are
// not imported yet; `up` sends the chosen ones to the control plane.
func connectionImport(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	l := newLocalFlags("connection import", stderr)
	all := l.flags.Bool("all", false, "every local connection not imported yet")
	decline := l.flags.Bool("decline", false, "keep the connections local only instead")
	personal := l.flags.Bool("personal", true, "the connections use your own credentials, so "+
		"administrators can replace them with a service account")
	names, code, ok := l.parse(args)
	if !ok {
		return code
	}
	if *all == (len(names) > 0) {
		return complain(stderr, 2, "give the connections' names or --all: connection import (--all | <name>...)")
	}
	store, data, directory, err := l.open(getenv)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if *all {
		ic, err := loadImportContext(directory)
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		for _, c := range data.Connections {
			if s, _ := ic.status(c); s != local.ImportImported {
				names = append(names, c.Name)
			}
		}
		if len(names) == 0 {
			fmt.Fprintln(stdout, "nothing to import")
			return 0
		}
	}
	choices := make([]client.ImportChoice, len(names))
	for i, n := range names {
		choices[i] = client.ImportChoice{Name: n, Import: !*decline, Personal: *personal}
	}
	if err := chooseImports(directory, *l.locksFile, getenv, &data, choices, time.Now().UTC()); err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if err := store.Save(data); err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if *decline {
		fmt.Fprintf(stdout, "kept local only: %s\n", strings.Join(names, ", "))
		return 0
	}
	fmt.Fprintf(stdout, "chosen to import: %s\n`incentru up` sends them once this node holds the org key\n",
		strings.Join(names, ", "))
	return 0
}
