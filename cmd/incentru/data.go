// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/fileutil"
	"github.com/InCentru/incentru/internal/integrations"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/named"
	"github.com/InCentru/incentru/internal/routines"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/setupfile"
	"github.com/InCentru/incentru/internal/statedir"
	"github.com/InCentru/incentru/internal/tasks"
)

// setupVersion is the version of setupPayload this incentru writes and reads.
const setupVersion = 1

// setupPayload is what a setup file holds once opened: the connections with their secrets, the
// settings that belong to the person rather than to this computer, their own locks, the
// integrations the connections use, and the tasks and routines the person made. Run data (AI sessions, records,
// approvals, history) and an organisation's membership stay on the computer they belong to.
type setupPayload struct {
	Version     int                `json:"version"`
	Connections []local.Connection `json:"connections"`
	// Secrets are the connections' secret values, by connection ID and field.
	Secrets       map[string]map[string]string `json:"secrets,omitempty"`
	Settings      local.Settings               `json:"settings"`
	LocalModelKey string                       `json:"local_model_key,omitempty"`
	UserLocks     *locks.Locks                 `json:"user_locks,omitempty"`
	Integrations  []setupIntegration           `json:"integrations,omitempty"`
	// Actions are those added to the integrations the connections use.
	Actions []setupAction `json:"actions,omitempty"`
	// Tasks are the tasks the person made in the app, by id.
	Tasks map[string]contract.OwnTask `json:"tasks,omitempty"`
	// Clients are who the connections are looked after for.
	Clients []local.Customer `json:"clients,omitempty"`
	// OwnWords are the words the person always wants replaced in copies.
	OwnWords []string `json:"own_words,omitempty"`
	// Routines are the routines of the state folder, made in the app or written as files.
	Routines []setupRoutine `json:"routines,omitempty"`
}

// setupRoutine is a routine, and whether it was on.
type setupRoutine struct {
	Routine contract.Routine `json:"routine"`
	On      bool             `json:"on"`
}

// setupRoutines is the engine that lists and keeps the routines of dir; it runs none.
func setupRoutines(dir string) *routines.Engine {
	return routines.New(routines.Config{State: dir, Files: routineFiles(dir, "")})
}

// setupIntegration is an installed integration a connection in the file uses.
type setupIntegration struct {
	Key     string `json:"key"`
	Version string `json:"version,omitempty"`
	// Dev marks one installed from a folder, which the marketplace cannot install again.
	Dev bool `json:"dev,omitempty"`
	// Chosen marks a version asked for by its number, which stays on the other computer too.
	Chosen bool `json:"chosen,omitempty"`
}

// setupFileName is the name a setup file saved at now is given.
func setupFileName(now time.Time) string {
	return "incentru-setup-" + now.Format("2006-01-02") + ".incentru"
}

// collectSetup reads what a setup file carries from the state directory dir. The secrets are
// opened with this computer's local key and put in the payload in plain.
func collectSetup(dir string) (setupPayload, error) {
	store, err := local.Open(dir)
	if err != nil {
		return setupPayload{}, err
	}
	d, err := store.Load()
	if err != nil {
		return setupPayload{}, err
	}
	var env *secrets.Envelope
	if store.HasKey() {
		if env, err = store.Key(); err != nil {
			return setupPayload{}, err
		}
	}
	p := setupPayload{Version: setupVersion, Connections: []local.Connection{}, Clients: d.Clients, OwnWords: d.OwnWords}
	used := map[string]bool{}
	for _, c := range d.Connections {
		c.Config = maps.Clone(c.Config)
		c.Import = nil // a choice made for one organisation
		for field, v := range c.Config {
			if !local.IsSecret(v) {
				continue
			}
			if env == nil {
				return setupPayload{}, fmt.Errorf("the secrets of %s cannot be opened: this computer has no local key", c.Name)
			}
			name, value, err := env.Get(v.(map[string]any)["secret_ref"].(string))
			if err != nil || name != secrets.ConnectionSecretName(c.ID, field) {
				return setupPayload{}, fmt.Errorf("a secret of %s cannot be opened", c.Name)
			}
			if p.Secrets == nil {
				p.Secrets = map[string]map[string]string{}
			}
			if p.Secrets[c.ID] == nil {
				p.Secrets[c.ID] = map[string]string{}
			}
			p.Secrets[c.ID][field] = value
			delete(c.Config, field)
		}
		p.Connections = append(p.Connections, c)
		used[c.Connector] = true
	}
	s := d.Settings
	p.Settings = local.Settings{Masking: s.Masking, History: s.History, Reveal: s.Reveal}
	// The ways out go through this computer's connections and stay behind.
	if here := s.Reaching().Here; !here.Urgent || !here.Rest {
		p.Settings.Reach = &local.Reach{Here: here}
	}
	if s.LocalModel != nil {
		m := *s.LocalModel
		key, err := m.Key(env)
		if err != nil {
			return setupPayload{}, fmt.Errorf("the local model's API key cannot be opened: %w", err)
		}
		p.LocalModelKey, m.KeyRef = key, ""
		p.Settings.LocalModel = &m
	}
	if _, err := os.Stat(filepath.Join(dir, locks.UserFile)); err == nil {
		l, err := locks.LoadUser(dir)
		if err != nil {
			return setupPayload{}, err
		}
		p.UserLocks = &l
	}
	for _, key := range slices.Sorted(maps.Keys(used)) {
		if in, ok := integrations.Read(integrations.Dir(dir), key); ok {
			p.Integrations = append(p.Integrations, setupIntegration{Key: key, Version: in.Version,
				Dev: in.Source == connector.SourceDev, Chosen: in.Chosen})
		}
	}
	p.Actions = setupActions(dir, used)
	for _, f := range tasks.NewOwnStore(dir, nil).List() {
		if f.Problem != "" {
			continue // it could not run here either
		}
		if p.Tasks == nil {
			p.Tasks = map[string]contract.OwnTask{}
		}
		p.Tasks[f.Task.ID] = f.Task
	}
	items, err := setupRoutines(dir).List()
	if err != nil {
		return setupPayload{}, err
	}
	for _, it := range items {
		if it.Problem == "" {
			p.Routines = append(p.Routines, setupRoutine{Routine: it.Routine, On: it.On})
		}
	}
	return p, nil
}

// exportSetup is the setup of dir encrypted with passphrase, as a setup file's bytes.
func exportSetup(dir string, passphrase []byte, now time.Time) ([]byte, error) {
	if len([]rune(string(passphrase))) < setupfile.MinPassphrase {
		return nil, setupfile.ErrShortPassphrase
	}
	p, err := collectSetup(dir)
	if err != nil {
		return nil, err
	}
	plain, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	defer secrets.Wipe(plain)
	return setupfile.Encrypt(plain, passphrase, now)
}

// openSetup opens a setup file with passphrase.
func openSetup(file, passphrase []byte) (setupPayload, time.Time, error) {
	plain, created, err := setupfile.Decrypt(file, passphrase)
	if err != nil {
		return setupPayload{}, time.Time{}, err
	}
	defer secrets.Wipe(plain)
	var p setupPayload
	if err := json.Unmarshal(plain, &p); err != nil {
		return setupPayload{}, time.Time{}, setupfile.ErrNotSetupFile
	}
	if p.Version > setupVersion {
		return setupPayload{}, time.Time{}, setupfile.ErrNewer
	}
	return p, created, nil
}

// installFunc installs a marketplace integration at a version, the newest when version is "".
// chosen says somebody asked for that version by its number.
type installFunc func(ctx context.Context, key, version string, chosen bool) error

// applySetup brings the setup p into the state directory dir. A connection whose ID or name is
// already here is left as it is; the others are added with their own IDs, so the masking choices
// made for them still apply, and their secrets are sealed with this computer's local key. The
// settings and the person's own locks are taken only on a computer that had no connections yet.
// Integrations the added connections use are installed from the marketplace when missing. A task
// the person made is added unless one with its id is here, and so is a routine: off, so that two
// computers don't run it by surprise, or with routinesOn as it was. With
// preview, nothing is written or installed and the result says what an import would do.
func applySetup(ctx context.Context, dir string, p setupPayload, preview, routinesOn bool, install installFunc) (client.ImportResult, error) {
	store, err := local.Open(dir)
	if err != nil {
		return client.ImportResult{}, err
	}
	d, err := store.Load()
	if err != nil {
		return client.ImportResult{}, err
	}
	res := client.ImportResult{SystemsAdded: []string{}, SystemsKept: []string{}, IntegrationsAdded: []string{},
		IntegrationsMissing: []string{}, TasksAdded: []string{}, TasksKept: []string{},
		RoutinesAdded: []client.ImportedRoutine{}, RoutinesKept: []string{}}
	var add []local.Connection
	for _, c := range p.Connections {
		if d.FindID(c.ID) >= 0 || d.Find(c.Name) >= 0 || local.ValidName(c.Name) != nil {
			res.SystemsKept = append(res.SystemsKept, c.Name)
			continue
		}
		add = append(add, c)
		res.SystemsAdded = append(res.SystemsAdded, c.Name)
	}
	fresh := len(d.Connections) == 0
	res.Settings = fresh
	res.SafetyRules = fresh && p.UserLocks != nil

	// Integrations first: they reach the marketplace, which may take a while.
	needed := map[string]bool{}
	for _, c := range add {
		needed[c.Connector] = true
	}
	for _, in := range p.Integrations {
		if !needed[in.Key] {
			continue
		}
		if _, ok := integrations.Read(integrations.Dir(dir), in.Key); ok {
			continue
		}
		switch {
		case in.Dev || install == nil:
			res.IntegrationsMissing = append(res.IntegrationsMissing, in.Key)
		case preview:
			res.IntegrationsAdded = append(res.IntegrationsAdded, in.Key)
		case install(ctx, in.Key, in.Version, in.Chosen) == nil || install(ctx, in.Key, "", false) == nil:
			res.IntegrationsAdded = append(res.IntegrationsAdded, in.Key)
		default:
			res.IntegrationsMissing = append(res.IntegrationsMissing, in.Key)
		}
	}
	res.ActionsAdded, res.ActionsKept, res.ActionsLeft = importActions(dir, p.Actions, needed, preview)
	own := tasks.NewOwnStore(dir, nil)
	var addTasks []contract.OwnTask
	for _, id := range slices.Sorted(maps.Keys(p.Tasks)) {
		t := p.Tasks[id]
		t.ID = id
		if _, err := own.Get(id); err == nil {
			res.TasksKept = append(res.TasksKept, t.Name)
		} else if tasks.ValidOwnID(id) && contract.CheckOwnTask(t) == nil {
			res.TasksAdded = append(res.TasksAdded, t.Name)
			addTasks = append(addTasks, t)
		}
	}
	engine := setupRoutines(dir)
	here, err := engine.List()
	if err != nil {
		return client.ImportResult{}, err
	}
	var addRoutines []setupRoutine
	for _, r := range p.Routines {
		id := r.Routine.ID
		if slices.ContainsFunc(here, func(it routines.Item) bool { return it.ID == id }) {
			res.RoutinesKept = append(res.RoutinesKept, r.Routine.Name)
		} else if routines.ValidID(id) && routines.Check(r.Routine) == nil {
			res.RoutinesAdded = append(res.RoutinesAdded, client.ImportedRoutine{ID: id, Name: r.Routine.Name,
				WasOn: r.On, On: r.On && routinesOn})
			addRoutines = append(addRoutines, r)
		}
	}
	if preview {
		return res, nil
	}

	unlock, err := fileutil.Lock(filepath.Join(dir, local.LockFile))
	if err != nil {
		return client.ImportResult{}, err
	}
	defer unlock()
	if d, err = store.Load(); err != nil { // as it is now that the lock is held
		return client.ImportResult{}, err
	}
	env, err := store.Key()
	if err != nil {
		return client.ImportResult{}, err
	}
	clientIDs := bringClients(&d, p.Clients)
	d.OwnWords = bringWords(d.OwnWords, p.OwnWords)
	added := map[string]bool{}
	now := time.Now().UTC()
	for _, c := range add {
		if d.FindID(c.ID) >= 0 || d.Find(c.Name) >= 0 {
			continue
		}
		c.Config = maps.Clone(c.Config)
		if c.Config == nil {
			c.Config = map[string]any{}
		}
		for _, field := range slices.Sorted(maps.Keys(p.Secrets[c.ID])) {
			if err := local.SetSecret(env, &c, field, p.Secrets[c.ID][field]); err != nil {
				return client.ImportResult{}, err
			}
		}
		c.Updated, c.Client = now, clientIDs[c.Client]
		d.Connections = append(d.Connections, c)
		added[c.ID] = true
	}
	if fresh {
		s := p.Settings
		d.Settings.Masking, d.Settings.History, d.Settings.Reveal = s.Masking, s.History, s.Reveal
		reach := d.Settings.Reaching()
		reach.Here = s.Reaching().Here
		d.Settings.SetReach(reach)
		d.Settings.LocalModel = nil
		if s.LocalModel != nil {
			m := *s.LocalModel
			m.KeyRef = ""
			if p.LocalModelKey != "" {
				if err := local.SetLocalModelKey(env, &m, p.LocalModelKey); err != nil {
					return client.ImportResult{}, err
				}
			}
			d.Settings.LocalModel = &m
		}
	} else if m := p.Settings.Masking; m != nil && len(added) > 0 {
		// Only the choices made for the added connections; the settings for every system stay, and
		// a computer without any keeps the default level.
		if d.Settings.Masking == nil {
			d.Settings.Masking = &local.Masking{Level: masking.Masked}
		}
		dm := d.Settings.Masking
		for _, e := range m.Exceptions {
			if added[e.ConnectionID] {
				dm.Exceptions = append(dm.Exceptions, e)
			}
		}
		for _, c := range m.Classes {
			if added[c.ConnectionID] {
				dm.Classes = append(dm.Classes, c)
			}
		}
		for _, r := range m.ClassRules {
			if added[r.ConnectionID] {
				dm.ClassRules = append(dm.ClassRules, r)
			}
		}
	}
	d.Settings.FirstRun = "closed"
	if err := store.Save(d); err != nil {
		return client.ImportResult{}, err
	}
	for _, t := range addTasks {
		if _, err := own.Save(t); err != nil {
			return client.ImportResult{}, err
		}
	}
	if res.SafetyRules {
		if err := locks.SaveUser(dir, *p.UserLocks); err != nil {
			return client.ImportResult{}, err
		}
	}
	// Last, when all they work with is here.
	for _, r := range addRoutines {
		if err := engine.Add(ctx, withClients(r.Routine, clientIDs), r.On && routinesOn); err != nil && !errors.Is(err, routines.ErrHere) {
			return client.ImportResult{}, err
		}
	}
	return res, nil
}

// withClients is r with the ids of clients it names replaced as ids says; names stay.
func withClients(r contract.Routine, ids map[string]string) contract.Routine {
	r.Do = slices.Clone(r.Do)
	for i, d := range r.Do {
		if d.Reports != nil {
			rep := *d.Reports
			rep.Clients = slices.Clone(rep.Clients)
			for j, c := range rep.Clients {
				rep.Clients[j] = cmp.Or(ids[c], c)
			}
			r.Do[i].Reports = &rep
		}
		if d.Task != nil {
			task := *d.Task
			task.Systems = slices.Clone(task.Systems)
			for j, s := range task.Systems {
				if c, ok := strings.CutPrefix(s, contract.ClientPrefix); ok {
					task.Systems[j] = contract.ClientPrefix + cmp.Or(ids[c], c)
				}
			}
			r.Do[i].Task = &task
		}
	}
	return r
}

// bringClients adds the clients in list that are not in d, by name, and returns the id each has
// in d by the id it has in list. The addresses of a client that is in d already stay.
func bringClients(d *local.Data, list []local.Customer) map[string]string {
	ids := map[string]string{}
	for _, c := range list {
		here, ok := d.ClientByName(c.Name)
		if !ok {
			var err error
			if here, err = d.AddClient(c.Name, c.Emails); err != nil {
				continue // its systems come in under no client
			}
		}
		ids[c.ID] = here.ID
	}
	return ids
}

// bringWords adds the own words in list that can be one to have, as far as there is room.
func bringWords(have, list []string) []string {
	for _, w := range list {
		if more, err := local.CleanOwnWords(append(slices.Clone(have), w)); err == nil {
			have = more
		}
	}
	return have
}

// importSetup opens a setup file with passphrase and applies it to dir, as applySetup does.
func importSetup(ctx context.Context, dir string, file, passphrase []byte, preview, routinesOn bool, install installFunc) (client.ImportResult, error) {
	p, created, err := openSetup(file, passphrase)
	if err != nil {
		return client.ImportResult{}, err
	}
	defer wipeSetup(&p)
	res, err := applySetup(ctx, dir, p, preview, routinesOn, install)
	res.Created = created
	return res, err
}

// wipeSetup drops the secrets the payload holds, so they are not kept longer than needed.
func wipeSetup(p *setupPayload) {
	clear(p.Secrets)
	p.LocalModelKey = ""
}

// keptFiles are what deleting everything leaves in the state directory: the Client that is open
// and the devices signed in to it, which it needs to go on showing the page.
var keptFiles = []string{"client.json", "client-sessions.json"}

// openLogs are the logs a running Client or tray icon holds open; they are emptied, not removed.
var openLogs = []string{"client.log", "tray.log"}

// errFilesInUse is a deletion some files resisted, as on Windows while a program has them open.
var errFilesInUse = errors.New("some files are in use: close your AI tools and try again")

// deleteRefusal says why everything on this computer cannot be deleted, or is nil when it can.
// An organisation holds the activity record's heads, so the record may only go once the computer
// has left it; and a system service's state belongs to the administrator.
func deleteRefusal(dir string, system bool) error {
	if enrolled(dir) {
		return errors.New("this computer is in an InCentru Cloud organisation: leave the organisation first, then delete")
	}
	if system {
		return fmt.Errorf("the system service holds this computer's data: an administrator removes it with `%s`", asAdmin("incentru server uninstall --purge"))
	}
	return nil
}

// deleteEverything removes what incentru keeps in the state directory dir, the activity record
// included, except the open Client's own files. AI access is paused while it runs. The AI tools'
// own settings, outside dir, stay as they are.
func deleteEverything(dir string) error {
	if err := statedir.SetPaused(dir, true); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var failed bool
	for _, e := range entries {
		name := e.Name()
		switch {
		case name == statedir.PausedFile || slices.Contains(keptFiles, name):
		case slices.Contains(openLogs, name):
			if os.Truncate(filepath.Join(dir, name), 0) != nil {
				failed = true
			}
		default:
			if os.RemoveAll(filepath.Join(dir, name)) != nil {
				failed = true
			}
		}
	}
	if err := statedir.SetPaused(dir, false); err != nil {
		return err
	}
	if failed {
		return errFilesInUse
	}
	return nil
}

// activityCopy is the activity record as it is kept, the older file first, so that a copy can
// still be checked line by line.
func activityCopy(dir string) ([]byte, error) {
	var out []byte
	for _, name := range []string{activity.File + ".1", activity.File} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, b...)
	}
	return out, nil
}

const dataUsage = `Usage:
  incentru data [show] [--state-dir DIR]
      Show what incentru keeps on this computer, and for how long.
  incentru data export FILE [--passphrase-file F] [--state-dir DIR]
      Save this computer's setup (systems with their passwords, settings, your own locks and
      the tasks and routines you made) to FILE, encrypted with a passphrase you choose, to bring to another computer.
  incentru data import FILE [--preview] [--routines-on] [--passphrase-file F] [--state-dir DIR]
      Bring a setup file in. Systems already here stay as they are. --preview only says what
      would change. Its routines come in turned off, so that they don't run in two places;
      --routines-on turns on those that were on.
  incentru data delete --yes [--state-dir DIR]
      Delete everything incentru keeps on this computer, the activity record included. Your AI
      tools' own settings stay. Not possible while the computer is in an organisation.

Without --passphrase-file the passphrase is typed without echo, or read as one line of standard
input. It has at least 12 characters; without it no one can open the file.
`

func runData(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	sub := "show"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub, args = args[0], args[1:]
	}
	if sub == "help" {
		fmt.Fprint(stdout, dataUsage)
		return 0
	}
	flags := flag.NewFlagSet("data "+sub, flag.ContinueOnError)
	flags.SetOutput(stderr)
	dir := flags.String("state-dir", "", stateDirHelp)
	passFile := flags.String("passphrase-file", "", "read the passphrase from this file instead of asking")
	preview := flags.Bool("preview", false, "only say what an import would change")
	routinesOn := flags.Bool("routines-on", false, "turn on here the routines that were on where the file was made")
	yes := flags.Bool("yes", false, "confirm deleting everything")
	flags.Usage = func() {
		fmt.Fprint(stderr, dataUsage)
		flags.PrintDefaults()
	}
	// The file may come before or after the flags.
	var file string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		file, args = args[0], args[1:]
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if file == "" && flags.NArg() > 0 {
		file = flags.Arg(0)
	}
	directory := stateDir(*dir, getenv)
	fail := func(err error) int {
		fmt.Fprintf(stderr, "incentru data %s: %v\n", sub, err)
		return 1
	}
	switch sub {
	case "show":
		o := &nodeOps{directory: directory, getenv: getenv, log: slog.New(slog.DiscardHandler)}
		v, err := o.Data(ctx)
		if err != nil {
			return fail(err)
		}
		printData(stdout, v)
		return 0
	case "export", "import":
		if file == "" {
			flags.Usage()
			return 2
		}
		pass, err := readPassphrase(stderr, *passFile, sub == "export")
		defer secrets.Wipe(pass)
		if err != nil {
			return fail(err)
		}
		if sub == "export" {
			out, err := exportSetup(directory, pass, time.Now())
			if err != nil {
				return fail(err)
			}
			if err := named.WriteFile(file, out, 0o600); err != nil {
				return fail(err)
			}
			fmt.Fprintf(stdout, "Saved your setup to %s. Keep the passphrase: without it no one can open the file, not even you.\n", file)
			return 0
		}
		raw, err := named.ReadFile(file)
		if err != nil {
			return fail(err)
		}
		install := func(ctx context.Context, key, version string, chosen bool) error {
			_, err := integrations.Restore(ctx, marketSource(directory, getenv), integrations.Dir(directory), key, version, chosen)
			return err
		}
		res, err := importSetup(ctx, directory, raw, pass, *preview, *routinesOn, install)
		if err != nil {
			return fail(err)
		}
		printImport(stdout, res, *preview)
		return 0
	case "delete":
		if !*yes {
			fmt.Fprintln(stderr, "incentru data delete: this deletes everything incentru keeps on this computer and can't be undone; add --yes to go ahead")
			return 2
		}
		installed, _ := systemService()
		if err := deleteRefusal(directory, installed || filepath.Clean(directory) == defaultStateDir); err != nil {
			return fail(err)
		}
		if err := deleteEverything(directory); err != nil {
			return fail(err)
		}
		fmt.Fprintln(stdout, "Deleted everything incentru kept on this computer. Your AI tools' own settings are unchanged.")
		return 0
	}
	fmt.Fprint(stderr, dataUsage)
	return 2
}

// readPassphrase reads a passphrase from file, or asks for it (twice when twice is set).
func readPassphrase(stderr io.Writer, file string, twice bool) ([]byte, error) {
	if file != "" {
		raw, err := named.ReadFile(file)
		if err != nil {
			return nil, err
		}
		return bytes.TrimRight(raw, "\r\n"), nil
	}
	pass, err := readSecretLine(stderr, "Passphrase (input is hidden): ", "passphrase", 1024)
	if err != nil || !twice {
		return pass, err
	}
	again, err := readSecretLine(stderr, "The same passphrase again: ", "passphrase", 1024)
	defer secrets.Wipe(again)
	if err != nil {
		return pass, err
	}
	if !bytes.Equal(pass, again) {
		return pass, errors.New("the two passphrases are not the same")
	}
	return pass, nil
}

func printData(w io.Writer, v client.DataView) {
	fmt.Fprintf(w, "incentru keeps %s in %s:\n", humanSize(v.Total), v.StateDir)
	fmt.Fprintf(w, "  Your systems and settings  %s, %d systems\n", humanSize(v.Systems.Size), v.Systems.Count)
	keep := "not kept"
	if v.Sessions.KeepHours > 0 {
		keep = fmt.Sprintf("kept %d hours", v.Sessions.KeepHours)
	}
	fmt.Fprintf(w, "  AI sessions                %s, %d sessions, %s\n", humanSize(v.Sessions.Size), v.Sessions.Count, keep)
	fmt.Fprintf(w, "  Changes to approve         %s, %d waiting\n", humanSize(v.Approvals.Size), v.Approvals.Pending)
	fmt.Fprintf(w, "  Activity record            %s, %d entries, at most %s\n", humanSize(v.Activity.Size), v.Activity.Count, humanSize(v.Activity.MaxSize))
	fmt.Fprintf(w, "  Refused by locks           %s\n", humanSize(v.Refusals.Size))
	if v.History.Shown {
		fmt.Fprintf(w, "  Run history                %s, kept %d days, at most %d MB\n", humanSize(v.History.Size), v.History.KeepDays, v.History.MaxMB)
	}
	fmt.Fprintf(w, "  Downloads                  %s\n", humanSize(v.Downloads.Size))
	fmt.Fprintf(w, "  Other                      %s\n", humanSize(v.Other.Size))
}

func printImport(w io.Writer, r client.ImportResult, preview bool) {
	verb := map[bool]string{true: "Would add", false: "Added"}[preview]
	if len(r.SystemsAdded) > 0 {
		fmt.Fprintf(w, "%s: %s\n", verb, strings.Join(r.SystemsAdded, ", "))
	}
	if len(r.SystemsKept) > 0 {
		fmt.Fprintf(w, "Already here, left as they are: %s\n", strings.Join(r.SystemsKept, ", "))
	}
	if len(r.ActionsAdded) > 0 {
		fmt.Fprintf(w, "%s actions to integrations, not checked by incentru: %s\n", verb, strings.Join(r.ActionsAdded, ", "))
	}
	if len(r.ActionsKept) > 0 {
		fmt.Fprintf(w, "Actions already here, left as they are: %s\n", strings.Join(r.ActionsKept, ", "))
	}
	if len(r.ActionsLeft) > 0 {
		fmt.Fprintf(w, "Actions left out: %s\n", strings.Join(r.ActionsLeft, ", "))
	}
	if len(r.TasksAdded) > 0 {
		fmt.Fprintf(w, "%s your tasks: %s\n", verb, strings.Join(r.TasksAdded, ", "))
	}
	if len(r.TasksKept) > 0 {
		fmt.Fprintf(w, "Tasks already here, left as they are: %s\n", strings.Join(r.TasksKept, ", "))
	}
	var on, off []string
	for _, x := range r.RoutinesAdded {
		if x.On {
			on = append(on, x.Name)
		} else {
			off = append(off, x.Name)
		}
	}
	if len(on) > 0 {
		fmt.Fprintf(w, "%s your routines, turned on: %s\n", verb, strings.Join(on, ", "))
	}
	if len(off) > 0 {
		fmt.Fprintf(w, "%s your routines, turned off: %s\n", verb, strings.Join(off, ", "))
	}
	if len(r.RoutinesKept) > 0 {
		fmt.Fprintf(w, "Routines already here, left as they are: %s\n", strings.Join(r.RoutinesKept, ", "))
	}
	if r.Settings {
		fmt.Fprintln(w, map[bool]string{true: "Would take the file's settings.", false: "Took the file's settings."}[preview])
	}
	if len(r.IntegrationsAdded) > 0 {
		fmt.Fprintf(w, "%s from the marketplace: %s\n", map[bool]string{true: "Would install", false: "Installed"}[preview],
			strings.Join(r.IntegrationsAdded, ", "))
	}
	for _, k := range r.IntegrationsMissing {
		fmt.Fprintf(w, "Add %s again with `incentru integrations install`.\n", k)
	}
}

// humanSize is n bytes in the unit a person reads easily.
func humanSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}
