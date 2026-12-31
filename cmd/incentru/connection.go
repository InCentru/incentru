// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"golang.org/x/term"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/agent"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/doing"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/named"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/routines"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/secrets"
)

const connectionUsage = `Usage: incentru connection <command> [options]

The connections this node keeps itself, without InCentru Cloud. Their secrets are encrypted under
a key only this node holds.

Commands:
  list                       List the local connections
  add <connector> --name N   Add a connection
  add-many <file|->          Add every website of a list or a spreadsheet
  email <address>            Send email from an address, and read it with --read, from its
                             password alone
  set <name>                 Change a connection's fields
  show <name>                Print a connection; secrets are never shown
  remove <name>              Remove a connection
  test <name>                Check that a connection works
  catalogue <name>           List the fields the connection returns, what each holds and why
  fields <connector>         List the fields a connector reads, and which it needs
  import (--all | <name>...) Choose connections to bring into the organisation this node joined

On a terminal, add asks for the connector, the name and the fields the connector needs that are
not given, then tests the connection. Otherwise add refuses a connection without the fields its
connector needs, and names them.

Fields, for add and set:
  --set field=value          a text value
  --json field=<json>        a JSON value: a number, true or false, a list or an object
  --secret field             a secret, typed without echo on a terminal, otherwise read from
                             standard input, one line per --secret in the order given
  --secret-file field=path   a secret read from a file
  --unset field              (set only) remove a field

What the connection's system offers, for add and set. AI tools get it as written, with the
connection's tools, so put no data or secrets in it (at most one of these):
  --description TEXT         the endpoints, objects and fields, in your words; "" removes it
  --description-file PATH    the same, read from a file ("-" for standard input)
  --openapi PATH             a summary of an OpenAPI or Swagger document (JSON or YAML)

Flows, for set. A placeholder the model passes back is filled in only on the connection its value
was read from, unless that connection allows a flow to the one the call goes to:
  --allow-flow target[:kind,...]   let values read from this connection be filled in on target;
                                   kinds are email, phone, name, group, id and value, and none
                                   means every kind
  --remove-flow target[:kind,...]  stop the flow to target, or only those kinds

Who the system is looked after for (see "incentru clients"):
  --client NAME              for add and set, the client it goes under, added when there is none
                             called that; "" takes it out. For list, only that client's.

Every command takes --state-dir. Run "incentru connection <command> -h" for its options.
`

// stdin is where secrets are read from; tests replace it.
var stdin io.Reader = os.Stdin

// stdinIsTerminal says whether a person is typing on stdin, who can be asked for what a command
// lacks; tests replace it.
var stdinIsTerminal = func() bool {
	f, ok := stdin.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

// stdinLines reads stdin line by line, one reader for every prompt and secret of a command.
var stdinLines struct {
	from io.Reader
	r    *bufio.Reader
}

func stdinReader() *bufio.Reader {
	if stdinLines.r == nil || stdinLines.from != stdin {
		stdinLines.from, stdinLines.r = stdin, bufio.NewReader(stdin)
	}
	return stdinLines.r
}

// multi is a flag that may be given more than once.
type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

// localFlags are the options every local command takes.
type localFlags struct {
	flags     *flag.FlagSet
	dir       *string
	locksFile *string
}

func newLocalFlags(name string, stderr io.Writer) localFlags {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(stderr)
	return localFlags{
		flags: flags,
		dir:   flags.String("state-dir", "", stateDirHelp),
		locksFile: flags.String("locks-file", "", "the owner's lock file (or set INCENTRU_LOCKS_FILE; default "+
			locks.DefaultFile+")"),
	}
}

// parse parses flags given before or after the positional arguments. It returns the positional
// arguments, or the exit code when there is nothing more to do.
func (l localFlags) parse(args []string) ([]string, int, bool) {
	var positional []string
	for len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		positional, args = append(positional, args[0]), args[1:]
	}
	if err := l.flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil, 0, false
		}
		return nil, 2, false
	}
	return append(positional, l.flags.Args()...), 0, true
}

// open opens the local store in the state directory and reads it.
func (l localFlags) open(getenv func(string) string) (*local.Store, local.Data, string, error) {
	directory := stateDir(*l.dir, getenv)
	store, err := local.Open(directory)
	if err != nil {
		return nil, local.Data{}, "", err
	}
	data, err := store.Load()
	return store, data, directory, err
}

func runConnection(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, connectionUsage)
		return 2
	}
	switch args[0] {
	case "list":
		return connectionList(args[1:], stdout, stderr, getenv)
	case "add":
		return connectionEdit(args[1:], true, stdout, stderr, getenv)
	case "add-many":
		return connectionAddMany(ctx, args[1:], stdout, stderr, getenv)
	case "email":
		return connectionEmail(ctx, args[1:], stdout, stderr, getenv)
	case "set":
		return connectionEdit(args[1:], false, stdout, stderr, getenv)
	case "show":
		return connectionShow(args[1:], stdout, stderr, getenv)
	case "remove":
		return connectionRemove(args[1:], stdout, stderr, getenv)
	case "test":
		return connectionTest(ctx, args[1:], stdout, stderr, getenv)
	case "fields":
		return connectionFields(args[1:], stdout, stderr, getenv)
	case "catalogue":
		return connectionCatalogue(ctx, args[1:], stdout, stderr, getenv)
	case "import":
		return connectionImport(args[1:], stdout, stderr, getenv)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, connectionUsage)
		return 0
	default:
		fmt.Fprintf(stderr, "incentru: unknown connection command %q\n\n%s", args[0], connectionUsage)
		return 2
	}
}

// complain prints a command's error and returns its exit code.
func complain(stderr io.Writer, code int, format string, a ...any) int {
	fmt.Fprintf(stderr, "incentru: "+format+"\n", a...)
	return code
}

func connectionList(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	l := newLocalFlags("connection list", stderr)
	only := l.flags.String("client", "", "list only the connections under this client")
	if _, code, ok := l.parse(args); !ok {
		return code
	}
	_, data, directory, err := l.open(getenv)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if *only != "" {
		k, ok := data.ClientByName(*only)
		if !ok {
			return complain(stderr, 1, "there is no client called %q", *only)
		}
		data.Connections = slices.DeleteFunc(data.Connections, func(c local.Connection) bool { return c.Client != k.ID })
	}
	if len(data.Connections) == 0 {
		fmt.Fprintln(stdout, "no local connections")
		return 0
	}
	ic, err := loadImportContext(directory)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	enrolled := ic.state.OrgID != ""
	w := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	if enrolled {
		fmt.Fprintln(w, "NAME\tCONNECTOR\tSECRETS\tIMPORT\tID")
	} else {
		fmt.Fprintln(w, "NAME\tCONNECTOR\tSECRETS\tID")
	}
	for _, c := range data.Connections {
		n := 0
		for _, v := range c.Config {
			if local.IsSecret(v) {
				n++
			}
		}
		if !enrolled {
			fmt.Fprintf(w, "%s\t%s\t%d\t%s\n", c.Name, c.Connector, n, c.ID)
			continue
		}
		status, out := ic.status(c)
		if status == local.ImportImported {
			status += " as " + out.Name
		}
		fmt.Fprintf(w, "%s\t%s\t%d\t%s\t%s\n", c.Name, c.Connector, n, status, c.ID)
	}
	w.Flush()
	return 0
}

// fieldFlags are the options that give a connection's fields.
type fieldFlags struct {
	set, json, secret, secretFile, unset multi
}

func (f *fieldFlags) register(flags *flag.FlagSet, withUnset bool) {
	flags.Var(&f.set, "set", "field=value: a text value (repeatable)")
	flags.Var(&f.json, "json", "field=<json>: a JSON value (repeatable)")
	flags.Var(&f.secret, "secret", "field: a secret, typed without echo or read from standard input (repeatable)")
	flags.Var(&f.secretFile, "secret-file", "field=path: a secret read from a file (repeatable)")
	if withUnset {
		flags.Var(&f.unset, "unset", "field: remove a field (repeatable)")
	}
}

func (f *fieldFlags) empty() bool {
	return len(f.set)+len(f.json)+len(f.secret)+len(f.secretFile)+len(f.unset) == 0
}

func splitField(flagName, v string) (field, value string, err error) {
	field, value, ok := strings.Cut(v, "=")
	if field = strings.TrimSpace(field); !ok || field == "" {
		return "", "", fmt.Errorf("--%s takes field=value, not %q", flagName, v)
	}
	return field, value, nil
}

// secretValue is a secret to seal into a connection's field.
type secretValue struct{ field, value string }

// fieldChanges are the changes to a connection's fields, read and checked for duplicates but not
// yet applied.
type fieldChanges struct {
	plain   map[string]any
	secrets []secretValue
	unset   []string
}

// apply changes c's config as the flags say. Every value is read and checked first; secrets are
// then sealed under the store's local key, which is created when the first secret is kept.
func (f *fieldFlags) apply(store *local.Store, c *local.Connection, stderr io.Writer) error {
	ch, err := f.changes(stderr)
	if err != nil {
		return err
	}
	return applyChanges(store, c, ch)
}

// changes reads the flags' values, secrets from standard input and secret files included.
func (f *fieldFlags) changes(stderr io.Writer) (fieldChanges, error) {
	seen := map[string]string{}
	once := func(flag, field string) error {
		if field == "" {
			return fmt.Errorf("--%s needs a field name", flag)
		}
		if prev, ok := seen[field]; ok {
			return fmt.Errorf("%s is given twice (--%s and --%s)", field, prev, flag)
		}
		seen[field] = flag
		return nil
	}
	ch := fieldChanges{plain: map[string]any{}}
	for _, v := range f.set {
		field, value, err := splitField("set", v)
		if err != nil {
			return ch, err
		}
		if err := once("set", field); err != nil {
			return ch, err
		}
		if masking.SecretShaped(field) { // refused before any secret is read
			return ch, secretByFlag(field)
		}
		ch.plain[field] = value
	}
	for _, v := range f.json {
		field, raw, err := splitField("json", v)
		if err != nil {
			return ch, err
		}
		if err := once("json", field); err != nil {
			return ch, err
		}
		if masking.SecretShaped(field) {
			return ch, secretByFlag(field)
		}
		var value any
		if err := json.Unmarshal([]byte(raw), &value); err != nil {
			return ch, fmt.Errorf("the value for %s is not JSON: %v", field, err)
		}
		if err := plainJSON(field, value); err != nil {
			return ch, err
		}
		ch.plain[field] = value
	}
	for _, field := range f.unset {
		field = strings.TrimSpace(field)
		if err := once("unset", field); err != nil {
			return ch, err
		}
		ch.unset = append(ch.unset, field)
	}
	in := stdinReader()
	for _, field := range f.secret {
		field = strings.TrimSpace(field)
		if err := once("secret", field); err != nil {
			return ch, err
		}
		value, err := readSecret(in, field, stderr)
		if err != nil {
			return ch, err
		}
		ch.secrets = append(ch.secrets, secretValue{field, value})
	}
	for _, v := range f.secretFile {
		field, path, err := splitField("secret-file", v)
		if err != nil {
			return ch, err
		}
		if err := once("secret-file", field); err != nil {
			return ch, err
		}
		raw, err := named.ReadFile(path)
		if err != nil {
			return ch, fmt.Errorf("the secret file for %s cannot be read: %w", field, err)
		}
		ch.secrets = append(ch.secrets, secretValue{field, strings.TrimRight(string(raw), "\r\n")})
	}
	return ch, nil
}

// applyChanges checks ch and applies it to c: a secret-shaped field must be a secret, a plain value
// may hold no secret, and a secret may not be empty. Secrets are sealed under the store's local key,
// which is created when the first secret is kept. Nothing changes when a check fails.
func applyChanges(store *local.Store, c *local.Connection, ch fieldChanges) error {
	if c.Config == nil {
		c.Config = map[string]any{}
	}
	for _, field := range slices.Sorted(maps.Keys(ch.plain)) {
		if masking.SecretShaped(field) {
			return secretByFlag(field)
		}
		if err := plainJSON(field, ch.plain[field]); err != nil {
			return err
		}
	}
	for _, s := range ch.secrets {
		if s.value == "" {
			return fmt.Errorf("the secret for %s is empty", s.field)
		}
	}

	for _, field := range ch.unset {
		delete(c.Config, field)
	}
	for field, value := range ch.plain {
		c.Config[field] = value
	}
	if len(ch.secrets) == 0 {
		return nil
	}
	env, err := store.Key()
	if err != nil {
		return fmt.Errorf("the local key cannot be read or created: %w", err)
	}
	for _, s := range ch.secrets {
		if err := local.SetSecret(env, c, s.field, s.value); err != nil {
			return err
		}
	}
	return nil
}

func secretByFlag(field string) error {
	return fmt.Errorf("give %s with --secret or --secret-file, so that it stays out of shell history "+
		"and is kept encrypted", field)
}

// plainJSON refuses a --json value that holds a secret: a secret-shaped key at any depth, or
// something that passes for a sealed reference.
func plainJSON(field string, v any) error {
	switch v := v.(type) {
	case map[string]any:
		if local.IsSecret(v) {
			return fmt.Errorf("the value for %s looks like an encrypted reference: give the secret with "+
				"--secret or --secret-file", field)
		}
		for k, inner := range v {
			if masking.SecretShaped(k) {
				return fmt.Errorf("the value for %s holds %s: give that secret as its own field with "+
					"--secret or --secret-file", field, k)
			}
			if err := plainJSON(field, inner); err != nil {
				return err
			}
		}
	case []any:
		for _, inner := range v {
			if err := plainJSON(field, inner); err != nil {
				return err
			}
		}
	}
	return nil
}

// readSecret reads one secret: without echo from a terminal, otherwise a line of in.
func readSecret(in *bufio.Reader, field string, stderr io.Writer) (string, error) {
	if f, ok := stdin.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		fmt.Fprintf(stderr, "%s: ", field)
		raw, err := term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(stderr)
		if err != nil {
			return "", fmt.Errorf("the secret for %s cannot be read: %w", field, err)
		}
		return string(raw), nil
	}
	line, err := in.ReadString('\n')
	if err != nil && (!errors.Is(err, io.EOF) || line == "") {
		return "", fmt.Errorf("no value for the secret %s on standard input", field)
	}
	return strings.TrimRight(line, "\r\n"), nil
}

// connectionEdit is add (a new connection) and set (a change to one).
func connectionEdit(args []string, add bool, stdout, stderr io.Writer, getenv func(string) string) int {
	command := "connection set"
	if add {
		command = "connection add"
	}
	l := newLocalFlags(command, stderr)
	var fields fieldFlags
	fields.register(l.flags, !add)
	var allowFlows, removeFlows multi
	if !add {
		l.flags.Var(&allowFlows, "allow-flow", "target[:kind,...]: let values read from this connection be filled in on target (repeatable)")
		l.flags.Var(&removeFlows, "remove-flow", "target[:kind,...]: stop that flow, or only those kinds (repeatable)")
	}
	var about aboutFlags
	about.register(l.flags)
	var outside outsideFlag
	l.flags.Var(&outside, "outside-content", "true, false or default: whether the system holds text people outside "+
		"an AI session can write (tickets, comments, articles, mail); once a session reads such text, its changes wait for approval")
	under := l.flags.String("client", "", "the client the system is looked after for; \"\" for none")
	name := l.flags.String("name", "", "the connection's name: lower-case letters, digits, '-' and '_'")
	positional, code, ok := l.parse(args)
	if !ok {
		return code
	}
	clientGiven := false
	l.flags.Visit(func(f *flag.Flag) { clientGiven = clientGiven || f.Name == "client" })
	description, described, classes, err := about.value(l.flags)
	if err != nil {
		return complain(stderr, 2, "%v", err)
	}
	store, data, directory, err := l.open(getenv)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	now := time.Now().UTC()

	if !add {
		if len(positional) != 1 {
			return complain(stderr, 2, "give the connection's name: connection set <name> [fields]")
		}
		i := data.Find(positional[0])
		if i < 0 {
			return complain(stderr, 1, "there is no system called %q", positional[0])
		}
		if fields.empty() && len(allowFlows)+len(removeFlows) == 0 && !described && !outside.set && !clientGiven {
			return complain(stderr, 2, "give the fields to change (--set, --json, --secret, --secret-file, --unset), "+
				"the flows (--allow-flow, --remove-flow), the description (--description, --description-file, --openapi) "+
				"--outside-content or --client")
		}
		if err := changeFlows(&data, data.Connections[i].ID, allowFlows, removeFlows); err != nil {
			return complain(stderr, 1, "%v", err)
		}
		c := data.Connections[i]
		if clientGiven {
			if err := clientFlag(&data, &c, *under); err != nil {
				return complain(stderr, 1, "%v", err)
			}
		}
		if !fields.empty() || outside.set {
			ic, err := loadImportContext(directory)
			if err != nil {
				return complain(stderr, 1, "%v", err)
			}
			if err := ic.refuseImported(c); err != nil {
				return complain(stderr, 1, "%v", err)
			}
		}
		if outside.set {
			c.OutsideContent = outside.v
		}
		if !fields.empty() {
			c.Config = cloneConfig(c.Config)
			if err := fields.apply(store, &c, stderr); err != nil {
				return complain(stderr, 1, "%v", err)
			}
		}
		if described {
			c.Description = description
			if *about.openapi != "" {
				c.Classes = classes
			}
		}
		c.Updated = now
		data.Connections[i] = c
		if err := store.Save(data); err != nil {
			return complain(stderr, 1, "%v", err)
		}
		fmt.Fprintf(stdout, "updated %s\n", c.Name)
		return 0
	}

	interactive := stdinIsTerminal()
	if interactive && len(positional) == 0 {
		key, err := askConnector(directory, *l.locksFile, getenv, stderr)
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		positional = []string{key}
	}
	if len(positional) != 1 {
		return complain(stderr, 2, "give the connector: connection add <connector> --name <name> [fields]")
	}
	if interactive && *name == "" {
		answer, err := ask(stderr, "Name", freeName(data, positional[0]))
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		*name = answer
	}
	c, err := newConnection(directory, *l.locksFile, getenv, data, positional[0], *name, now)
	if err != nil {
		var u usageError
		if errors.As(err, &u) {
			return complain(stderr, 2, "%v", err)
		}
		return complain(stderr, 1, "%v", err)
	}
	ch, err := fields.changes(stderr)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if interactive {
		if err := askRequired(directory, *l.locksFile, getenv, c, &ch, stderr); err != nil {
			return complain(stderr, 1, "%v", err)
		}
	} else {
		m, _, err := connectorManifest(directory, *l.locksFile, getenv, c.Connector)
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		if missing := missingFields(m, ch); len(missing) > 0 {
			return complain(stderr, 2, "the connector %s needs %s; give them with --set field=value, or "+
				"--secret field for a secret (incentru connection fields %s lists every field)",
				c.Connector, strings.Join(missing, ", "), c.Connector)
		}
	}
	if err := applyChanges(store, &c, ch); err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if err := clientFlag(&data, &c, *under); err != nil {
		return complain(stderr, 1, "%v", err)
	}
	c.Description = description
	c.Classes = classes
	if outside.set {
		c.OutsideContent = outside.v
	}
	data.Connections = append(data.Connections, c)
	if err := store.Save(data); err != nil {
		return complain(stderr, 1, "%v", err)
	}
	fmt.Fprintf(stdout, "added %s\n", c.Name)
	privacy := privacySummary(localSettings(data.Settings.Masking), c.ID)
	fmt.Fprintf(stdout, "privacy: %s; change it with incentru settings masking --preset <preset>@%s\n", privacy, c.Name)
	if interactive {
		log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelError}))
		if _, err := testConnection(rules.OnMachine(context.Background()), directory, *l.locksFile, getenv, store, data, c, log); err != nil {
			fmt.Fprintf(stdout, "the test says it %v\nchange it with: incentru connection set %s --set field=value\n", err, c.Name)
		} else {
			fmt.Fprintln(stdout, "tested: it works")
			o := &nodeOps{directory: directory, locksFile: *l.locksFile, getenv: getenv}
			if entries, err := o.Suggestions(context.Background(), c.Name); err == nil {
				printSuggestions(stdout, entries)
			}
		}
	}
	return 0
}

// aboutFlags are --description, --description-file and --openapi.
type aboutFlags struct {
	text, file, openapi *string
}

func (a *aboutFlags) register(flags *flag.FlagSet) {
	a.text = flags.String("description", "", "what the connection's system offers, sent to AI tools as written; \"\" removes it")
	a.file = flags.String("description-file", "", "path: the description, read from a file (\"-\" for standard input)")
	a.openapi = flags.String("openapi", "", "path: describe the connection with a summary of this OpenAPI or Swagger document")
}

// value returns the description the flags give, and whether one was given at all (an empty
// --description removes it). With --openapi it also returns the fields the document marks as
// secret.
func (a *aboutFlags) value(flags *flag.FlagSet) (string, bool, map[string]local.FieldClass, error) {
	given := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { given[f.Name] = true })
	n := 0
	for _, k := range []string{"description", "description-file", "openapi"} {
		if given[k] {
			n++
		}
	}
	switch {
	case n == 0:
		return "", false, nil, nil
	case n > 1:
		return "", false, nil, errors.New("give at most one of --description, --description-file and --openapi")
	case given["description"]:
		return strings.TrimSpace(*a.text), true, nil, nil
	}
	path := *a.file + *a.openapi
	var raw []byte
	var err error
	if path == "-" {
		raw, err = io.ReadAll(stdinReader())
	} else {
		raw, err = named.ReadFile(path)
	}
	if err != nil {
		return "", false, nil, err
	}
	if given["description-file"] {
		return strings.TrimSpace(string(raw)), true, nil, nil
	}
	text, err := describeOpenAPI(raw)
	if err != nil {
		return "", false, nil, fmt.Errorf("%s: %w", path, err)
	}
	return text, true, openAPIFields(raw), nil
}

// changeFlows applies --allow-flow and --remove-flow, each "target[:kind,...]", to the flows
// from the connection with id from.
func changeFlows(data *local.Data, from string, allow, remove []string) error {
	parse := func(flag, v string) (string, []string, error) {
		target, list, _ := strings.Cut(v, ":")
		j := data.Find(strings.TrimSpace(target))
		if j < 0 {
			return "", nil, fmt.Errorf("--%s: there is no system called %q", flag, target)
		}
		var kinds []string
		for k := range strings.SplitSeq(list, ",") {
			if k = strings.TrimSpace(k); k != "" {
				kinds = append(kinds, k)
			}
		}
		to := data.Connections[j].ID
		if err := data.CheckFlow(from, to, kinds); err != nil {
			return "", nil, fmt.Errorf("--%s %s: %w", flag, v, err)
		}
		return to, kinds, nil
	}
	for _, v := range allow {
		to, kinds, err := parse("allow-flow", v)
		if err != nil {
			return err
		}
		if err := data.AllowFlow(from, to, kinds); err != nil {
			return err
		}
	}
	for _, v := range remove {
		to, kinds, err := parse("remove-flow", v)
		if err != nil {
			return err
		}
		data.RemoveFlow(from, to, kinds)
	}
	return nil
}

// ask prints a question on stderr and reads the answer from stdin; an empty answer is def.
func ask(stderr io.Writer, question, def string) (string, error) {
	if def != "" {
		fmt.Fprintf(stderr, "%s [%s]: ", question, def)
	} else {
		fmt.Fprintf(stderr, "%s: ", question)
	}
	line, err := stdinReader().ReadString('\n')
	if err != nil && (!errors.Is(err, io.EOF) || line == "") {
		return "", errors.New("no answer on standard input")
	}
	if answer := strings.TrimSpace(line); answer != "" {
		return answer, nil
	}
	return def, nil
}

// askConnector lists the connectors this node may use and asks which one.
func askConnector(directory, locksFile string, getenv func(string) string, stderr io.Writer) (string, error) {
	_, registry, err := nodeLocks(directory, locksFile, getenv)
	if err != nil {
		return "", err
	}
	var keys []string
	for _, c := range registry.Declared() {
		keys = append(keys, c.GetKey())
	}
	fmt.Fprintf(stderr, "Connectors: %s\n", strings.Join(keys, ", "))
	for {
		key, err := ask(stderr, "Connector", "")
		if err != nil {
			return "", err
		}
		if _, ok := registry.Get(key); ok {
			return key, nil
		}
		fmt.Fprintf(stderr, "there is no connector %q here\n", key)
	}
}

// freeName is a name for a new connection to key that no connection has yet.
func freeName(data local.Data, key string) string {
	base := strings.ReplaceAll(key, ".", "-")
	if local.ValidName(base) != nil {
		return ""
	}
	name := base
	for n := 2; data.Find(name) >= 0; n++ {
		name = fmt.Sprintf("%s-%d", base, n)
	}
	return name
}

// connectorManifest is the manifest of the connector key as this node's locks allow it, and false
// when the node has no such connector.
func connectorManifest(directory, locksFile string, getenv func(string) string, key string) (connector.Manifest, bool, error) {
	_, registry, err := nodeLocks(directory, locksFile, getenv)
	if err != nil {
		return connector.Manifest{}, false, err
	}
	conn, ok := registry.Get(key)
	if !ok {
		return connector.Manifest{}, false, nil
	}
	return conn.Manifest(), true, nil
}

// given says whether ch gives field, as text, JSON or a secret.
func (ch fieldChanges) given(field string) bool {
	if _, ok := ch.plain[field]; ok {
		return true
	}
	return slices.ContainsFunc(ch.secrets, func(s secretValue) bool { return s.field == field })
}

// missingFields are the fields m requires that ch does not give, in the manifest's order.
func missingFields(m connector.Manifest, ch fieldChanges) []string {
	var missing []string
	for _, field := range m.Required {
		if !ch.given(field) {
			missing = append(missing, field)
		}
	}
	return missing
}

// askRequired asks for each field c's connector needs that ch does not give: a secret without
// echo, other fields as a line. It then names the optional fields, which can be set later.
func askRequired(directory, locksFile string, getenv func(string) string, c local.Connection,
	ch *fieldChanges, stderr io.Writer) error {
	m, ok, err := connectorManifest(directory, locksFile, getenv, c.Connector)
	if err != nil || !ok {
		return err
	}
	given := ch.given
	for _, field := range missingFields(m, *ch) {
		for {
			var value string
			if masking.SecretShaped(field) {
				value, err = readSecret(stdinReader(), field, stderr)
			} else {
				value, err = ask(stderr, field, "")
			}
			if err != nil {
				return err
			}
			if value == "" {
				fmt.Fprintf(stderr, "%s is required\n", field)
				continue
			}
			if masking.SecretShaped(field) {
				ch.secrets = append(ch.secrets, secretValue{field, value})
			} else {
				ch.plain[field] = value
			}
			break
		}
	}
	var optional []string
	for _, field := range m.Fields {
		if !given(field) && !slices.Contains(m.Required, field) {
			optional = append(optional, field)
		}
	}
	if len(optional) > 0 {
		fmt.Fprintf(stderr, "Optional fields, for connection set: %s\n", strings.Join(optional, ", "))
	}
	return nil
}

// usageError is a mistake in what the user gave, as opposed to a refusal or a failure.
type usageError struct{ error }

// newConnection makes a new, empty connection called name to the connector key, refusing a bad or
// taken name (a usageError), a connector the owner's locks forbid (recorded as a refusal) and an
// unknown connector (a usageError).
func newConnection(directory, locksFile string, getenv func(string) string, data local.Data,
	key, name string, now time.Time) (local.Connection, error) {
	if err := local.ValidName(name); err != nil {
		return local.Connection{}, usageError{err}
	}
	if data.Find(name) >= 0 {
		return local.Connection{}, fmt.Errorf("a local connection called %q exists already; change it with connection set", name)
	}
	_, registry, err := nodeLocks(directory, locksFile, getenv)
	if err != nil {
		return local.Connection{}, err
	}
	if _, ok := registry.Get(key); !ok {
		if _, known := knownConnectors(directory, nil).Get(key); known {
			what := "the connector " + key
			locks.NewRecorder(directory, quietLog()).Record(locks.Refusal{Lock: locks.Connectors, What: what})
			return local.Connection{}, lockRefusal{fmt.Errorf("this node's owner locked %s: %s", locks.Connectors, what)}
		}
		var keys []string
		for _, c := range registry.Declared() {
			keys = append(keys, c.GetKey())
		}
		return local.Connection{}, usageError{fmt.Errorf("unknown connector %q; this node has: %s", key, strings.Join(keys, ", "))}
	}
	return local.Connection{ID: local.NewID(), Name: name, Connector: key, Config: map[string]any{}, Created: now, Updated: now}, nil
}

// lockRefusal is a change the owner's locks forbid.
type lockRefusal struct{ error }

// removeConnection removes the i-th connection and the masking exceptions and class rules that
// name it.
func removeConnection(data *local.Data, i int) local.Connection {
	c := data.Connections[i]
	data.Connections = slices.Delete(data.Connections, i, i+1)
	if m := data.Settings.Masking; m != nil { // its masking exceptions go with it
		m.Exceptions = slices.DeleteFunc(m.Exceptions, func(e local.Exception) bool { return e.ConnectionID == c.ID })
		m.ClassRules = slices.DeleteFunc(m.ClassRules, func(r local.ClassRule) bool { return r.ConnectionID == c.ID })
	}
	data.DropFlowsTo(c.ID) // and so do the flows that let values go to it
	data.DropWaysThrough(c.ID)
	return c
}

func cloneConfig(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// quietLog drops log lines: a local command prints its own messages.
func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// oneConnection parses a command that names one connection and finds it.
func oneConnection(command string, args []string, stderr io.Writer, getenv func(string) string) (
	l localFlags, store *local.Store, data local.Data, i int, code int, ok bool) {
	l = newLocalFlags(command, stderr)
	positional, code, ok := l.parse(args)
	if !ok {
		return l, nil, data, -1, code, false
	}
	if len(positional) != 1 {
		return l, nil, data, -1, complain(stderr, 2, "give the connection's name: %s <name>", command), false
	}
	store, data, _, err := l.open(getenv)
	if err != nil {
		return l, nil, data, -1, complain(stderr, 1, "%v", err), false
	}
	if i = data.Find(positional[0]); i < 0 {
		return l, nil, data, -1, complain(stderr, 1, "there is no system called %q", positional[0]), false
	}
	return l, store, data, i, 0, true
}

func connectionShow(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	l, _, data, i, code, ok := oneConnection("connection show", args, stderr, getenv)
	if !ok {
		return code
	}
	c := data.Connections[i]
	m, _, err := connectorManifest(stateDir(*l.dir, getenv), *l.locksFile, getenv, c.Connector)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	outside, outsideDefault := m.OutsideContent, c.OutsideContent == nil
	if !outsideDefault {
		outside = *c.OutsideContent
	}
	config := map[string]any{}
	for k, v := range c.Config {
		if local.IsSecret(v) {
			v = "(secret)"
		}
		config[k] = v
	}
	type sends struct {
		To    string   `json:"to"`
		Kinds []string `json:"kinds"`
	}
	type receives struct {
		From  string   `json:"from"`
		Kinds []string `json:"kinds"`
	}
	out, in := []sends{}, []receives{}
	for _, f := range data.NamedFlows() {
		if f.From == c.Name {
			out = append(out, sends{f.To, f.Kinds})
		}
		if f.To == c.Name {
			in = append(in, receives{f.From, f.Kinds})
		}
	}
	raw, err := json.MarshalIndent(struct {
		Name      string         `json:"name"`
		Connector string         `json:"connector"`
		ID        string         `json:"id"`
		Config    map[string]any `json:"config"`
		Created   time.Time      `json:"created"`
		Updated   time.Time      `json:"updated"`
		// Description is what the connection's system offers, as AI tools get it.
		Description string `json:"description,omitempty"`
		// Sends and Receives are the flows: where values read from this connection may also be
		// filled in, and the connections whose values may be filled in here.
		Sends    []sends    `json:"sends"`
		Receives []receives `json:"receives"`
		// OutsideContent says whether the system holds text people outside an AI session can
		// write; OutsideContentDefault that this is the connector's default.
		OutsideContent        bool `json:"outside_content"`
		OutsideContentDefault bool `json:"outside_content_default"`
	}{c.Name, c.Connector, c.ID, config, c.Created, c.Updated, c.Description, out, in, outside, outsideDefault}, "", "  ")
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	fmt.Fprintln(stdout, string(raw))
	return 0
}

func connectionRemove(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	l, store, data, i, code, ok := oneConnection("connection remove", args, stderr, getenv)
	if !ok {
		return code
	}
	c := removeConnection(&data, i)
	if err := store.Save(data); err != nil {
		return complain(stderr, 1, "%v", err)
	}
	directory := stateDir(*l.dir, getenv)
	if err := errors.Join(routines.ForgetSystem(directory, c.ID), forgetMissing(directory, c.ID)); err != nil {
		fmt.Fprintf(stderr, "incentru: %v\n", err)
	}
	fmt.Fprintf(stdout, "removed %s\n", c.Name)
	return 0
}

// connectionFields lists the fields a connector reads: which it needs, and which are secrets.
func connectionFields(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	l := newLocalFlags("connection fields", stderr)
	positional, code, ok := l.parse(args)
	if !ok {
		return code
	}
	directory := stateDir(*l.dir, getenv)
	_, registry, err := nodeLocks(directory, *l.locksFile, getenv)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	var keys []string
	for _, c := range registry.Declared() {
		keys = append(keys, c.GetKey())
	}
	if len(positional) != 1 {
		return complain(stderr, 2, "give the connector: connection fields <connector>; this node has: %s",
			strings.Join(keys, ", "))
	}
	key := positional[0]
	conn, ok := registry.Get(key)
	if !ok {
		if _, known := knownConnectors(directory, nil).Get(key); known {
			return complain(stderr, 1, "this node's owner locked %s: the connector %s", locks.Connectors, key)
		}
		return complain(stderr, 2, "unknown connector %q; this node has: %s", key, strings.Join(keys, ", "))
	}
	m := conn.Manifest()
	fields := slices.Clone(m.Fields)
	for _, field := range m.Required {
		if !slices.Contains(fields, field) {
			fields = append(fields, field)
		}
	}
	if len(fields) == 0 {
		fmt.Fprintf(stdout, "the connector %s reads no connection fields\n", key)
		return 0
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "FIELD\tNEEDED\tGIVE WITH")
	for _, field := range fields {
		needed := "optional"
		if slices.Contains(m.Required, field) {
			needed = "required"
		}
		with := "--set, or --json for a number, true or false, a list or an object"
		if masking.SecretShaped(field) {
			with = "--secret or --secret-file"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\n", field, needed, with)
	}
	w.Flush()
	return 0
}

// connectionCatalogue prints a connection's field catalogue: every field its system's schema, its
// connector and its results name, with what it holds, the source that decided it and the
// evidence. --refresh reads the system's schema first, by testing the connection.
func connectionCatalogue(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	l := newLocalFlags("connection catalogue", stderr)
	asJSON := l.flags.Bool("json", false, "print JSON")
	refresh := l.flags.Bool("refresh", false, "read the system's schema now, by testing the connection")
	positional, code, ok := l.parse(args)
	if !ok {
		return code
	}
	if len(positional) != 1 {
		return complain(stderr, 2, "give the connection's name: connection catalogue <name>")
	}
	store, data, directory, err := l.open(getenv)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	i := data.Find(positional[0])
	if i < 0 {
		return complain(stderr, 1, "there is no system called %q", positional[0])
	}
	c := data.Connections[i]
	if *refresh {
		log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
		if _, err := testConnection(ctx, directory, *l.locksFile, getenv, store, data, c, log); err != nil {
			return complain(stderr, 1, "%v", err)
		}
	}
	inForce, registry, err := nodeLocks(directory, *l.locksFile, getenv)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	settings := masking.From(data.Settings.Masking.Proto(), inForce.MaskingFloor)
	rows := agent.Catalogue(i18n.English, directory, registry, c.ID, c.Connector, connectionSchema(c), settings)
	if *asJSON {
		out := make([]client.FieldClass, 0, len(rows))
		for _, row := range rows {
			fc := fieldRow(i18n.English, "", row)
			out = append(out, fc)
		}
		raw, err := json.MarshalIndent(out, "", "  ")
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		fmt.Fprintln(stdout, string(raw))
		return 0
	}
	tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "FIELD\tHOLDS\tDECIDED BY\tPLACEHOLDER\tWHY")
	news := 0
	for _, row := range rows {
		field := row.Field
		if row.New {
			field += " (new)"
			news++
		}
		source := row.Class.Source
		if source == "" {
			source = "-"
		}
		why := row.Class.Why
		if why == "" {
			why = "nothing classes it: unknown fields count as personal"
		}
		if row.Suggest != "" {
			why += "; its values suggest " + string(row.Suggest)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", field, row.Class.Class, source, row.Kind, why)
	}
	tw.Flush()
	if news > 0 {
		fmt.Fprintf(stdout, "\n%d new fields are hidden until you say what they hold:\n"+
			"  incentru settings masking --class field=class@%s\n", news, c.Name)
	}
	return 0
}

// connectionTest runs the connector's test on this node, under the locks `up` applies.
func connectionTest(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	l, store, data, i, code, ok := oneConnection("connection test", args, stderr, getenv)
	if !ok {
		return code
	}
	directory := stateDir(*l.dir, getenv)
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	out, err := testConnection(ctx, directory, *l.locksFile, getenv, store, data, data.Connections[i], log)
	var failed testConnectionFailed
	if errors.As(err, &failed) {
		_, title, fix := describeFailure("", directory, *l.locksFile, getenv, data.Connections[i].Connector, failed)
		fmt.Fprintln(stderr, "does not work: "+title)
		if fix != "" {
			fmt.Fprintln(stderr, fix)
		}
		fmt.Fprintln(stderr, "details: "+failed.message)
		return 1
	}
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if _, registry, err := nodeLocks(directory, *l.locksFile, getenv); err == nil {
		if err := keepTested(store, registry.Module(data.Connections[i].Connector), data.Connections[i].ID, out); err != nil {
			log.Warn("the settings the test found could not be saved", "error", err)
		}
	}
	fmt.Fprintln(stdout, "works")
	if line := compatibilityLine(testCompatibility(directory, getenv, data.Connections[i].Connector, out)); line != "" {
		fmt.Fprintln(stdout, line)
	}
	var shown map[string]any
	if json.Unmarshal(out, &shown) == nil && formatChecks(stdout, shown) {
		return 0
	}
	if len(out) > 0 && string(out) != "{}" && string(out) != `{"ok":true}` {
		var v any
		if json.Unmarshal(out, &v) == nil {
			if pretty, err := json.MarshalIndent(v, "", "  "); err == nil {
				out = pretty
			}
		}
		fmt.Fprintln(stdout, string(out))
	}
	return 0
}

// formatChecks prints the checks and counts of a test output, and reports whether it had checks.
func formatChecks(w io.Writer, out map[string]any) bool {
	checks, _ := out["checks"].([]any)
	if len(checks) == 0 {
		return false
	}
	for _, c := range checks {
		m, _ := c.(map[string]any)
		mark := "?   "
		switch m["ok"] {
		case true:
			mark = "ok  "
		case false:
			mark = "no  "
		}
		title, _ := m["title"].(string)
		fmt.Fprintf(w, "  %s %s\n", mark, title)
		if detail, _ := m["detail"].(string); detail != "" {
			fmt.Fprintf(w, "       %s\n", detail)
		}
		if fix, _ := m["fix"].(string); fix != "" {
			fmt.Fprintf(w, "       fix: %s\n", fix)
		}
	}
	counts, _ := out["counts"].(map[string]any)
	capped := map[string]bool{}
	list, _ := out["counts_capped"].([]any)
	for _, k := range list {
		if s, ok := k.(string); ok {
			capped[s] = true
		}
	}
	var found []string
	for _, kind := range []string{"people", "groups", "folders"} {
		var n int
		switch v := counts[kind].(type) {
		case int:
			n = v
		case float64:
			n = int(v)
		default:
			continue
		}
		plus := ""
		if capped[kind] {
			plus = "+"
		}
		found = append(found, fmt.Sprintf("%d%s %s", n, plus, kind))
	}
	if len(found) > 0 {
		fmt.Fprintf(w, "found: %s\n", strings.Join(found, ", "))
	}
	return true
}

// testConnectionFailed is a test that ran and reported that the connection does not work.
type testConnectionFailed struct {
	message string
	code    agentv2.ErrorCode
}

func (t testConnectionFailed) Error() string { return "does not work: " + t.message }

// testConnection runs the connector's test of c on this node, under the locks `up` applies. It
// returns the test's output, or a testConnectionFailed when the connection does not work.
func testConnection(ctx context.Context, directory, locksFile string, getenv func(string) string,
	store *local.Store, data local.Data, c local.Connection, log *slog.Logger) ([]byte, error) {
	ctx, job := doing.Start(ctx, directory, doing.Work{Kind: doing.Test, System: c.Name})
	defer job.End()
	r, err := runOnConnection(ctx, directory, locksFile, getenv, store, data, c, log, "local-test-",
		func(conn *agentv2.Connection) *agentv2.Task {
			return &agentv2.Task{Kind: &agentv2.Task_TestConnection{
				TestConnection: &agentv2.TestConnection{Connector: c.Connector, Connection: conn}}}
		})
	if doing.Stopped(ctx) {
		return nil, testConnectionFailed{message: doing.ErrStopped.Error()}
	}
	if err != nil {
		return nil, err
	}
	if s := r.GetSucceeded(); s != nil {
		return s.GetOutputJson(), nil
	}
	msg := r.GetFailed().GetError().GetMessage()
	if msg == "" {
		msg = "the test gave no result"
	}
	return nil, testConnectionFailed{msg, r.GetFailed().GetError().GetCode()}
}

// keepTested saves the settings that a test found and nobody chose, such as the type of directory,
// in the connection id. out is the test's output. A setting is kept only when it is one of the
// choices of a select field of the module m that is still empty.
func keepTested(store *local.Store, m *contract.Module, id string, out []byte) error {
	var found struct {
		Settings map[string]string `json:"settings"`
	}
	if m == nil || json.Unmarshal(out, &found) != nil || len(found.Settings) == 0 {
		return nil
	}
	nothing := errors.New("nothing to save")
	err := store.Change(func(d *local.Data) error {
		i := d.FindID(id)
		if i < 0 {
			return nothing
		}
		c, changed := &d.Connections[i], false
		for _, f := range m.Connection.Fields {
			value := found.Settings[f.Key]
			if value == "" || f.Secret || f.Type != "select" ||
				!slices.ContainsFunc(f.Options, func(o contract.Option) bool { return o.Value == value }) {
				continue
			}
			if set := c.Config[f.Key]; set != nil && set != "" {
				continue
			}
			if c.Config == nil {
				c.Config = map[string]any{}
			}
			c.Config[f.Key], c.Updated, changed = value, time.Now().UTC(), true
		}
		if !changed {
			return nothing
		}
		return nil
	})
	if errors.Is(err, nothing) {
		return nil
	}
	return err
}

// discoverConnection asks the target to describe itself, and returns the description, or nil
// when the connector cannot or the target does not answer.
func discoverConnection(ctx context.Context, directory, locksFile string, getenv func(string) string,
	store *local.Store, data local.Data, c local.Connection, log *slog.Logger) []byte {
	r, err := runOnConnection(rules.Itself(ctx), directory, locksFile, getenv, store, data, c, log, "local-discover-",
		func(conn *agentv2.Connection) *agentv2.Task {
			return &agentv2.Task{Kind: &agentv2.Task_Discover{
				Discover: &agentv2.Discover{Connector: c.Connector, Connection: conn}}}
		})
	if err != nil {
		return nil
	}
	return r.GetSucceeded().GetOutputJson()
}

// runOnConnection runs the task task makes on c, on a local agent with the owner's locks, whose
// configuration opts change.
func runOnConnection(ctx context.Context, directory, locksFile string, getenv func(string) string,
	store *local.Store, data local.Data, c local.Connection, log *slog.Logger, idPrefix string,
	task func(*agentv2.Connection) *agentv2.Task, opts ...func(*agent.Config)) (*agentv2.Result, error) {
	inForce, registry, err := nodeLocks(directory, locksFile, getenv)
	if err != nil {
		return nil, err
	}
	var env *secrets.Envelope
	if store.HasKey() {
		if env, err = store.Key(); err != nil {
			return nil, fmt.Errorf("the local key cannot be read: %v", err)
		}
	}
	conn, err := c.Proto()
	if err != nil {
		return nil, err
	}
	cfg := agent.Config{
		Registry: registry, Log: log, Locks: inForce, Recorder: locks.NewRecorder(directory, quietLog()),
		Secrets: agent.LocalSecrets(getenv, getenv("INCENTRU_SECRETS_DIR")),
		Local:   env, LocalStore: store, Masking: data.Settings.Masking.Proto(), FieldClassesDir: directory,
		Changed: noteIndexChange(directory, log), Rules: rules.NewSource(directory),
	}
	for _, opt := range opts {
		opt(&cfg)
	}
	a := agent.New(cfg)
	declareFieldClasses(a, data)
	connector.SetRefusalHook(a.RecordRefusal)
	t := task(conn)
	t.TaskId = idPrefix + c.Name
	return a.RunLocal(ctx, t), nil
}

// outsideFlag is --outside-content: true, false, or default (the connector's default). Given
// alone it means true.
type outsideFlag struct {
	set bool
	v   *bool
}

func (f *outsideFlag) IsBoolFlag() bool { return true }

func (f *outsideFlag) String() string {
	if f == nil || f.v == nil {
		return "default"
	}
	return strconv.FormatBool(*f.v)
}

func (f *outsideFlag) Set(s string) error {
	switch strings.ToLower(s) {
	case "default":
		f.v = nil
	case "true", "yes":
		f.v = new(true)
	case "false", "no":
		f.v = new(false)
	default:
		return fmt.Errorf("give true, false or default")
	}
	f.set = true
	return nil
}
