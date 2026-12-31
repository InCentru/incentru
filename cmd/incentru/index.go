// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"text/tabwriter"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/access"
	"github.com/InCentru/incentru/internal/agent"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/rules"
)

// indexReadTime bounds one page an index refresh reads.
const indexReadTime = 2 * time.Minute

const indexUsage = `Usage: incentru index <command> [flags]

incentru keeps a list of the people, groups and other things (pages, orders, tickets, files...)
in each system on this machine, encrypted, so they can be found quickly. It refreshes every
15 minutes, or as often as the system's integration says, while the Client or 'incentru up' runs.

Commands:
  status [--json]          where each system's list stands
  refresh [<system>]       refresh now: every system, or the one named
  compare <name> [--json]  show where one person or thing differs between systems; for a person,
                           the email address is the surest
  off <system>             keep a system out of the list
  on <system>              put a system back in the list

Flags:
  --state-dir <dir>        the state directory
`

// indexConns lists the connections as the refresher sees them, with what to list for each.
func indexConns(directory, locksFile string, getenv func(string) string) func() ([]index.Conn, error) {
	return func() ([]index.Conn, error) {
		store, err := local.Open(directory)
		if err != nil {
			return nil, err
		}
		data, err := store.Load()
		if err != nil {
			return nil, err
		}
		_, registry, err := nodeLocks(directory, locksFile, getenv)
		if err != nil {
			return nil, err
		}
		var out []index.Conn
		for _, c := range data.Connections {
			ic := index.Conn{ID: c.ID, Name: c.Name, Connector: c.Connector, Config: indexConfig(c, registry.Module(c.Connector))}
			if m := registry.Module(c.Connector); m != nil {
				if m.Index != nil {
					ic.Spec = m.Index
				}
				ic.Category, ic.Directory = m.Category, access.PeopleSystem(m.Category)
			}
			if s := c.Index; s != nil {
				ic.Off, ic.Limit = s.Off, s.Limit
				if ic.Spec == nil {
					ic.Spec = s.Spec
				}
			}
			out = append(out, ic)
		}
		return out, nil
	}
}

// unreadText says in plain words that incentru may not read an index entry.
func unreadText(u index.UnreadKind) string {
	if u.Code == "not_found" {
		return "the system has no " + u.Label
	}
	return "incentru may not read " + u.Label + " in this system"
}

// indexConfig is what an index's expressions read as conn: the settings of c without its secrets.
// A setting that is not set reads as its default, or null, so an expression can ask whether it is
// present. m is the connection's module, or nil.
func indexConfig(c local.Connection, m *connector.Module) map[string]any {
	conf := plainConfig(c.Config)
	if m != nil {
		for _, f := range m.Connection.Fields {
			if _, set := conf[f.Key]; !set && !f.Secret {
				conf[f.Key] = f.Default
			}
		}
	}
	return conf
}

// plainConfig is a connection's settings without its secrets.
func plainConfig(config map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range config {
		if m, ok := v.(map[string]any); ok && m["secret_ref"] != nil {
			continue
		}
		out[k] = v
	}
	return out
}

// indexRead runs one read of a refresh on a connection, as the Client runs any local read: with
// the owner's locks, the connection's secrets and its allowed hosts. schema is how often the system
// is asked for its schema besides, as agent.Config.SchemaEvery.
func indexRead(directory, locksFile string, getenv func(string) string, schema func(*contract.Index) time.Duration) func(context.Context, index.Conn, string, map[string]any) (map[string]any, error) {
	return func(ctx context.Context, ic index.Conn, action string, input map[string]any) (map[string]any, error) {
		store, err := local.Open(directory)
		if err != nil {
			return nil, err
		}
		data, err := store.Load()
		if err != nil {
			return nil, err
		}
		i := data.FindID(ic.ID)
		if i < 0 {
			return nil, fmt.Errorf("the system %s is gone", ic.Name)
		}
		c := data.Connections[i]
		// An index only reads, whatever a connection's own index settings ask for.
		_, registry, err := nodeLocks(directory, locksFile, getenv)
		if err != nil {
			return nil, err
		}
		if impl, act, ok := registry.Action(c.Connector, action); !ok || !connector.IsReadOnly(impl, act, input) {
			return nil, fmt.Errorf("%s %s changes things, and an index only reads", c.Connector, action)
		}
		raw, err := json.Marshal(input)
		if err != nil {
			return nil, err
		}
		r, err := runOnConnection(rules.Itself(ctx), directory, locksFile, getenv, store, data, c, quietLog(), "local-index-",
			func(conn *agentv2.Connection) *agentv2.Task {
				return &agentv2.Task{TimeoutMs: uint64(indexReadTime.Milliseconds()), MaxOutputBytes: agent.MaxLocalOutputBytes, Kind: &agentv2.Task_Invoke{Invoke: &agentv2.Invoke{
					Connector: c.Connector, Action: action, InputJson: raw, Connection: conn}}}
			}, func(cfg *agent.Config) { cfg.SchemaEvery = schema(ic.Spec) })
		if err != nil {
			return nil, err
		}
		if f := r.GetFailed(); f != nil {
			// The code tells the refresh a list the connection may not read from other failures.
			return nil, &connector.Error{Code: f.GetError().GetCode(), Message: f.GetError().GetMessage()}
		}
		if r.GetSucceeded() == nil {
			return nil, errors.New("the system did not answer")
		}
		var out map[string]any
		if err := json.Unmarshal(r.GetSucceeded().GetOutputJson(), &out); err != nil {
			return nil, err
		}
		return out, nil
	}
}

// schemaEvery is how often a system is asked for its schema while its lists are read: once an
// hour, or as seldom as every list of it is worth reading, since that is a call too.
func schemaEvery(spec *contract.Index) time.Duration {
	var least time.Duration
	if spec != nil {
		for i := range spec.Kinds {
			if d := spec.Kinds[i].Interval(); i == 0 || d < least {
				least = d
			}
		}
	}
	return max(time.Hour, least)
}

// openIndex opens the index of the state directory, under the node's local key.
func openIndex(directory string) (*index.Store, error) {
	store, err := local.Open(directory)
	if err != nil {
		return nil, err
	}
	env, err := store.Key()
	if err != nil {
		return nil, err
	}
	return index.NewStore(directory, env), nil
}

// newRefresher builds the index's refresher for the state directory.
func newRefresher(directory, locksFile string, getenv func(string) string, log *slog.Logger) (*index.Refresher, error) {
	st, err := openIndex(directory)
	if err != nil {
		return nil, err
	}
	return &index.Refresher{Store: st, Activity: directory, Log: log, Changed: dataChanged(directory),
		Conns: indexConns(directory, locksFile, getenv), Read: indexRead(directory, locksFile, getenv, schemaEvery),
		KeepValues: func() bool {
			locks, _, err := nodeLocks(directory, locksFile, getenv)
			return err == nil && !locks.NoReveal
		},
		Every: func() time.Duration {
			store, err := local.Open(directory)
			if err != nil {
				return 0
			}
			data, err := store.Load()
			if err != nil {
				return 0
			}
			return time.Duration(data.Settings.IndexEveryMinutes) * time.Minute
		}}, nil
}

// dataChanged is when the connections of the state directory were last saved.
func dataChanged(directory string) func() time.Time {
	return func() time.Time {
		store, err := local.Open(directory)
		if err != nil {
			return time.Time{}
		}
		return store.Changed()
	}
}

// runIndex keeps the index current until ctx ends. It waits until a system can be indexed, so
// a node without one never makes a key for it.
func runIndex(ctx context.Context, directory, locksFile string, getenv func(string) string, log *slog.Logger) {
	conns, changed := indexConns(directory, locksFile, getenv), dataChanged(directory)
	for {
		seen := changed()
		cs, err := conns()
		if err == nil && slices.ContainsFunc(cs, func(c index.Conn) bool { return c.Spec != nil && !c.Off }) {
			r, err := newRefresher(directory, locksFile, getenv, log)
			if err == nil {
				r.Run(ctx)
				return
			}
			log.Warn("the index cannot open", "error", err)
		}
		if !index.Wait(ctx, changed, seen) {
			return
		}
	}
}

// noteIndexChange tells the index of a change made through incentru, so it is not reported as
// noticed.
func noteIndexChange(directory string, log *slog.Logger) func(*agentv2.Connection, string, []byte) {
	return func(conn *agentv2.Connection, _ string, input []byte) {
		st, err := openIndex(directory)
		if err == nil {
			err = st.NoteChange(conn.GetId(), input)
		}
		if err != nil && log != nil {
			log.Warn("the index could not note a change", "error", err)
		}
	}
}

func runIndexCmd(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, indexUsage)
		return 2
	}
	l := newLocalFlags("index "+args[0], stderr)
	asJSON := l.flags.Bool("json", false, "print JSON")
	positional, code, ok := l.parse(args[1:])
	if !ok {
		return code
	}
	directory := stateDir(*l.dir, getenv)
	switch args[0] {
	case "status":
		return indexStatus(directory, *l.locksFile, getenv, *asJSON, stdout, stderr)
	case "refresh":
		name := ""
		if len(positional) > 0 {
			name = positional[0]
		}
		r, err := newRefresher(directory, *l.locksFile, getenv, slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn})))
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		err = r.Refresh(ctx, name)
		if errors.Is(err, index.ErrBusy) {
			fmt.Fprintln(stdout, "A refresh is already running.")
			return 0
		}
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		return indexStatus(directory, *l.locksFile, getenv, false, stdout, stderr)
	case "compare":
		if len(positional) != 1 {
			return complain(stderr, 2, "name one person or thing: incentru index compare <email or name>")
		}
		o := &nodeOps{directory: directory, locksFile: *l.locksFile, getenv: getenv}
		return o.printCompare(ctx, positional[0], *asJSON, stdout, stderr)
	case "off", "on":
		if len(positional) != 1 {
			return complain(stderr, 2, "name the system: incentru index %s <system>", args[0])
		}
		if err := setIndexOff(directory, positional[0], args[0] == "off"); err != nil {
			return complain(stderr, 1, "%v", err)
		}
		fmt.Fprintf(stdout, "%s is %s the list.\n", positional[0], map[bool]string{true: "out of", false: "back in"}[args[0] == "off"])
		return 0
	case "help", "-h", "--help":
		fmt.Fprint(stdout, indexUsage)
		return 0
	}
	fmt.Fprintf(stderr, "incentru: unknown index command %q\n\n%s", args[0], indexUsage)
	return 2
}

// setIndexOff turns a connection's indexing off or on, and forgets what was listed from it when
// it is turned off.
func setIndexOff(directory, name string, off bool) error {
	store, err := local.Open(directory)
	if err != nil {
		return err
	}
	data, err := store.Load()
	if err != nil {
		return err
	}
	i := data.Find(name)
	if i < 0 {
		return fmt.Errorf("there is no system called %q", name)
	}
	c := &data.Connections[i]
	if c.Index == nil {
		c.Index = &local.IndexSettings{}
	}
	c.Index.Off = off
	if err := store.Save(data); err != nil {
		return err
	}
	if off && store.HasKey() {
		if st, err := openIndex(directory); err == nil {
			return st.Remove(c.ID)
		}
	}
	return nil
}

func indexStatus(directory, locksFile string, getenv func(string) string, asJSON bool, stdout, stderr io.Writer) int {
	conns, err := indexConns(directory, locksFile, getenv)()
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	all, every := map[string]index.Status{}, index.DefaultEvery
	if store, err := local.Open(directory); err == nil {
		if store.HasKey() {
			if st, err := openIndex(directory); err == nil {
				all = st.Statuses()
			}
		}
		if data, err := store.Load(); err == nil && data.Settings.IndexEveryMinutes > 0 {
			every = time.Duration(data.Settings.IndexEveryMinutes) * time.Minute
		}
	}
	var rows []index.Status
	slow := map[string][]string{} // by connection, a line for each list that says how often it is worth reading
	limits := map[string]int{}
	for _, c := range conns {
		limits[c.ID] = c.Limit
		s, ok := all[c.ID]
		switch {
		case c.Off:
			s.State = index.StateOff
		case c.Spec == nil:
			s.State = index.StateUnsupported
		case !ok:
			s.State = "waiting"
		}
		s.Conn, s.Name = c.ID, c.Name
		if c.Spec != nil && !c.Off {
			for i := range c.Spec.Kinds {
				if k := &c.Spec.Kinds[i]; k.Interval() > 0 {
					last := "not read yet"
					if l := s.List(k); l != nil && !l.Read.IsZero() {
						last = "last read " + l.Read.Local().Format("2006-01-02 15:04")
					}
					slow[c.ID] = append(slow[c.ID], k.Label+": "+last+", at most every "+hoursText(index.ListEvery(k, every)))
				}
			}
		}
		for i := range s.Lists {
			s.Lists[i].Of = "" // says nothing to a reader
		}
		rows = append(rows, s)
	}
	if asJSON {
		b, _ := json.MarshalIndent(rows, "", "  ")
		fmt.Fprintln(stdout, string(b))
		return 0
	}
	if len(rows) == 0 {
		fmt.Fprintln(stdout, "There are no systems yet.")
		return 0
	}
	w := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "SYSTEM\tSTATE\tPEOPLE\tGROUPS\tOTHER\tLAST REFRESH")
	for _, s := range rows {
		last := "never"
		if !s.Last.IsZero() {
			last = s.Last.Local().Format("2006-01-02 15:04")
		}
		state := stateWords[s.State]
		if s.State == index.StateRefreshing && s.Fetched > 0 {
			state += " (" + strconv.Itoa(s.Fetched) + " so far)"
		}
		switch {
		case s.State == index.StateIdle && s.Limit != limits[s.Conn]:
			state = "not refreshed since the limit was changed"
		case s.Partial:
			state += ", stopped at the limit"
		case slices.ContainsFunc(s.Lists, func(l index.ListStatus) bool { return l.Short }):
			state += ", only a part given"
		}
		fmt.Fprintf(w, "%s\t%s\t%d\t%d\t%d\t%s\n", s.Name, state, s.People, s.Groups, s.Records, last)
		if s.State == index.StateFailed && s.Error != "" {
			fmt.Fprintf(w, "\t%s\t\t\t\t\n", s.Error)
		}
		for _, u := range s.Unread {
			fmt.Fprintf(w, "\t%s\t\t\t\t\n", unreadText(u))
		}
		for _, l := range s.Lists {
			if l.Short {
				fmt.Fprintf(w, "\t%s: the system gave only %d and has more\t\t\t\t\n", l.Label, l.Given)
			}
		}
		for _, line := range slow[s.Conn] {
			fmt.Fprintf(w, "\t%s\t\t\t\t\n", line)
		}
	}
	w.Flush()
	return 0
}

// hoursText writes d in hours when it is whole hours, and in minutes otherwise.
func hoursText(d time.Duration) string {
	n, unit := int(d/time.Hour), "hour"
	if d%time.Hour != 0 {
		n, unit = int(d/time.Minute), "minute"
	}
	if n == 1 {
		return unit
	}
	return strconv.Itoa(n) + " " + unit + "s"
}

var stateWords = map[string]string{
	index.StateIdle:        "up to date",
	index.StateRefreshing:  "refreshing",
	index.StateFailed:      "could not refresh",
	index.StateOff:         "off",
	index.StateUnsupported: "cannot be listed",
	"waiting":              "not listed yet",
}
