// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package routines

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/index"
)

// lookedEvery is how old the time a watch last ran gets before a newer one is written down.
const lookedEvery = time.Minute

// siteDown is the topic of a watch worth running more often than the others.
const siteDown = "site_down"

// SystemWatch is a watch on one system, as the person sees it there.
type SystemWatch struct {
	Key   string
	Title string
	// On says a routine that is on runs it here, the first of which is Routine.
	On      bool
	Routine string
	// Last is when it last ran.
	Last time.Time
}

// ownNewAdmins says incentru's own watch for new admins looks at the connection: it lists people
// there, and the module has no watch of its own about them.
func ownNewAdmins(c Conn) bool {
	return listsPeople(c) &&
		!slices.ContainsFunc(c.Module().Watches, func(w contract.Watch) bool { return w.Topic == newAdmins.Topic })
}

// listsPeople says the connection's module lists the people of its system.
func listsPeople(c Conn) bool {
	m := c.Module()
	return m != nil && m.Index != nil &&
		slices.ContainsFunc(m.Index.Kinds, func(k contract.IndexKind) bool { return k.Kind == index.KindPerson })
}

// looked writes down that the watches that are true in ok ran.
func (e *Engine) looked(ctx context.Context, ok map[string]bool, now time.Time) {
	st, err := e.st.state()
	if err != nil || !slices.ContainsFunc(sortedKeys(ok), func(ref string) bool { return ok[ref] && now.Sub(st.Looked[ref]) >= lookedEvery }) {
		return
	}
	there := map[string]bool{NewAdmins: true, LeftAccess: true}
	for _, w := range e.allWatches(ctx) {
		there[w.ref()] = true
	}
	for _, c := range e.conns(ctx) {
		there[c.ID+":"+NewAdmins] = ownNewAdmins(c)
	}
	if err := e.st.update(func(f *stateFile) error {
		if f.Looked == nil {
			f.Looked = map[string]time.Time{}
		}
		for ref, fine := range ok {
			if fine {
				f.Looked[ref] = now
			}
		}
		for ref := range f.Looked {
			if !there[ref] {
				delete(f.Looked, ref)
			}
		}
		return nil
	}); err != nil {
		e.cfg.Log.Warn("when a watch last ran cannot be written", "error", err)
	}
}

// watchRefs are the watches the routine runs, as it names them.
func watchRefs(r contract.Routine) []string {
	var out []string
	if r.When.Found != nil {
		out = append(out, r.When.Found.Watches...)
	}
	if r.When.Change != nil && r.When.Change.Watch != "" {
		out = append(out, r.When.Change.Watch)
	}
	for _, d := range r.Do {
		if d.Check != nil {
			out = append(out, d.Check.Watches...)
		}
	}
	return out
}

// CanStart says whether a routine that waits for a watch has one here to start it.
func (e *Engine) CanStart(ctx context.Context, r contract.Routine) bool {
	refs := watchRefs(contract.Routine{When: r.When})
	return len(refs) == 0 || len(e.resolve(ctx, refs)) > 0
}

// runBy gives, by ref, the first routine that is on and runs each watch of the connection.
func (e *Engine) runBy(ctx context.Context, conn string) (map[string]string, error) {
	items, err := e.List()
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, it := range items {
		if !it.On {
			continue
		}
		for _, w := range e.resolve(ctx, watchRefs(it.Routine)) {
			ref := w.ref()
			if ref == NewAdmins && !slices.Contains(w.except, conn) {
				ref = conn + ":" + NewAdmins
			}
			if out[ref] == "" {
				out[ref] = it.ID
			}
		}
	}
	return out, nil
}

// SystemWatches are the watches on the connection with the id, in the module's order, with
// incentru's own for new admins last.
func (e *Engine) SystemWatches(ctx context.Context, conn string) ([]SystemWatch, error) {
	i := slices.IndexFunc(e.conns(ctx), func(c Conn) bool { return c.ID == conn })
	if i < 0 {
		return nil, nil
	}
	c := e.conns(ctx)[i]
	by, err := e.runBy(ctx, conn)
	if err != nil {
		return nil, err
	}
	st, err := e.st.state()
	if err != nil {
		return nil, err
	}
	var out []SystemWatch
	add := func(w contract.Watch, last time.Time) {
		id := by[conn+":"+w.Key]
		out = append(out, SystemWatch{Key: w.Key, Title: w.Title, On: id != "", Routine: id, Last: last})
	}
	if m := c.Module(); m != nil {
		for _, w := range m.Watches {
			add(w, st.Looked[conn+":"+w.Key])
		}
	}
	if ownNewAdmins(c) {
		last := st.Looked[conn+":"+NewAdmins]
		if all := st.Looked[NewAdmins]; all.After(last) && !slices.Contains(c.WatchOff, NewAdmins) {
			last = all
		}
		add(newAdmins, last)
	}
	return out, nil
}

// systemRoutine is the id of the routine that runs what the person turned on for one system.
func systemRoutine(conn string) string { return "watch-" + strings.ToLower(conn) }

// SetSystemWatch turns a watch on or off for one connection. setOff writes down on the connection
// whether routines leave the watch out there. A watch no routine runs is added to a routine of the
// system's own, made with the name when there is none.
func (e *Engine) SetSystemWatch(ctx context.Context, conn, key, name string, on bool, setOff func(off bool) error) error {
	e.watchMu.Lock()
	defer e.watchMu.Unlock()
	ref := conn + ":" + key
	has := func() (bool, error) {
		by, err := e.runBy(ctx, conn)
		return by[ref] != "", err
	}
	if on {
		if err := setOff(false); err != nil {
			return err
		}
		if run, err := has(); err != nil || run {
			return err
		}
		return e.addWatch(ctx, conn, ref, name)
	}
	if err := e.dropWatch(ctx, conn, ref); err != nil {
		return err
	}
	run, err := has()
	if err != nil || !run {
		return err
	}
	return setOff(true)
}

// addWatch adds the watch to the system's own routine, and turns the routine on. What the person
// changed in the routine stays; the watches of one that is off are not turned on with it.
func (e *Engine) addWatch(ctx context.Context, conn, ref, name string) error {
	id := systemRoutine(conn)
	r := contract.Routine{ID: id, Name: name, Do: []contract.Do{{Tell: &contract.DoTell{Here: true, Summary: true}}}}
	found := contract.WhenFound{Every: "1h", Back: true}
	it, err := e.Get(id)
	switch {
	case errors.Is(err, ErrNotFound):
	case err != nil:
		return err
	default:
		r = it.Routine
		if it.When.Found != nil {
			found = *it.When.Found
		}
		if !it.On {
			found.Watches = nil
		}
	}
	if found.Every == "1h" && slices.ContainsFunc(e.resolve(ctx, []string{ref}), func(w watch) bool { return w.w.Topic == siteDown }) {
		found.Every = "15m"
	}
	found.Watches = append(slices.Clone(found.Watches), ref)
	r.When = contract.When{Found: &found}
	if _, err := e.Save(ctx, r); err != nil {
		return err
	}
	return e.SetOn(ctx, id, true)
}

// dropWatch takes the watch out of the system's own routine, which goes with its last one.
func (e *Engine) dropWatch(ctx context.Context, conn, ref string) error {
	id := systemRoutine(conn)
	it, err := e.Get(id)
	if errors.Is(err, ErrNotFound) || err == nil && (it.When.Found == nil || !slices.Contains(it.When.Found.Watches, ref)) {
		return nil
	}
	if err != nil {
		return err
	}
	found := *it.When.Found
	found.Watches = slices.DeleteFunc(slices.Clone(found.Watches), func(x string) bool { return x == ref })
	if len(found.Watches) == 0 {
		return e.Delete(id)
	}
	r := it.Routine
	r.When.Found = &found
	_, err = e.Save(ctx, r)
	return err
}

// ForgetSystem removes the routine of a connection that is gone from the state directory.
func ForgetSystem(directory, conn string) error {
	e := New(Config{State: directory})
	rs, err := e.st.saved()
	if err != nil || !slices.ContainsFunc(rs, func(r contract.Routine) bool { return r.ID == systemRoutine(conn) }) {
		return err
	}
	if err := e.Delete(systemRoutine(conn)); err != nil && !errors.Is(err, ErrNotFound) {
		return fmt.Errorf("remove the system's routine: %w", err)
	}
	return nil
}
