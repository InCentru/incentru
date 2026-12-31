// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/access"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/agent"
	"github.com/InCentru/incentru/internal/aitools"
	"github.com/InCentru/incentru/internal/approval"
	"github.com/InCentru/incentru/internal/background"
	"github.com/InCentru/incentru/internal/chain"
	"github.com/InCentru/incentru/internal/chats"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/control"
	"github.com/InCentru/incentru/internal/doing"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/identity"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/integrations"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/localmodel"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/pairing"
	"github.com/InCentru/incentru/internal/records"
	"github.com/InCentru/incentru/internal/reveal"
	"github.com/InCentru/incentru/internal/roster"
	"github.com/InCentru/incentru/internal/routines"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/sessions"
	"github.com/InCentru/incentru/internal/statedir"
	"github.com/InCentru/incentru/internal/tasks"
	"github.com/InCentru/incentru/internal/update"
	"github.com/InCentru/incentru/internal/version"
)

// runClient serves the InCentru Client, a local dashboard, on 127.0.0.1 until ctx is done.
func runClient(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	l := newLocalFlags("client", stderr)
	port := l.flags.Int("port", client.DefaultPort, "the port on 127.0.0.1 to listen on; 0 picks a free one")
	noBrowser := l.flags.Bool("no-browser", false, "print the link without opening a browser")
	bg := l.flags.Bool("background", false, "run for a service manager: no browser, no link printed")
	install := l.flags.Bool("install", false, "run the Client in the background for this user, from now on and at every sign-in")
	uninstall := l.flags.Bool("uninstall", false, "stop the background Client, remove it and sign every browser out")
	stop := l.flags.Bool("stop", false, "stop the Client running for the state directory")
	positional, code, ok := l.parse(args)
	if !ok {
		return code
	}
	if len(positional) > 0 {
		return complain(stderr, 2, "client takes options only, not %q", positional[0])
	}
	if *port < 0 || *port > 65535 {
		return complain(stderr, 2, "--port must be between 0 and 65535")
	}
	portGiven := false
	l.flags.Visit(func(f *flag.Flag) { portGiven = portGiven || f.Name == "port" })
	explicitDir := *l.dir != "" || getenv("INCENTRU_STATE_DIR") != ""
	dir := stateDir(*l.dir, getenv)
	if *stop {
		if *install || *uninstall || *bg || portGiven {
			return complain(stderr, 2, "--stop takes no other options but --state-dir")
		}
		if err := stopClient(ctx, dir); err != nil {
			fmt.Fprintln(stdout, "No Client is running.")
			return 0
		}
		fmt.Fprintln(stdout, "The Client is stopping.")
		return 0
	}
	switch {
	case *install && *uninstall:
		return complain(stderr, 2, "give --install or --uninstall, not both")
	case *install || *uninstall:
		if *bg || portGiven {
			return complain(stderr, 2, "--install and --uninstall take no other options but --no-browser")
		}
		if explicitDir {
			return complain(stderr, 2, "the background Client serves the default state directory: "+
				"leave out --state-dir and INCENTRU_STATE_DIR")
		}
		if *install {
			return installBackground(ctx, dir, !*noBrowser, stdout, stderr, getenv)
		}
		return uninstallBackground(ctx, dir, stdout, stderr)
	}
	return serveClient(ctx, clientRun{
		dir: dir, locksFile: *l.locksFile, explicitDir: explicitDir, port: *port, portGiven: portGiven,
		background: *bg, noBrowser: *noBrowser,
	}, stdout, stderr, getenv)
}

// clientRun is how serveClient runs the Client.
type clientRun struct {
	dir, locksFile string
	explicitDir    bool
	port           int
	portGiven      bool
	// background runs for a service manager: no browser opened and no link printed.
	background bool
	noBrowser  bool
	// headless runs on a machine with nobody at its screen: no desktop notifications.
	headless   bool
	besideNode bool
}

// serveClient runs the Client on r.dir until ctx is done: its API and pages, the index, due
// tasks, routines and the watch on changes that wait for approval.
func serveClient(ctx context.Context, r clientRun, stdout, stderr io.Writer, getenv func(string) string) int {
	dir := r.dir
	if r.background {
		leaveConsole()
	}
	// One Client per state directory: when it already runs, open it rather than a second one.
	if !r.portGiven {
		if link, err := askLink(ctx, dir); err == nil {
			if r.background {
				return 0
			}
			fmt.Fprintln(stdout, "The InCentru Client is already running.")
			showLink(stdout, link, r.noBrowser, getenv)
			return 0
		}
	}
	// The Client stops serving to restart into a release it staged; what it started stops first.
	var restart, trayUpdated atomic.Bool
	ctx, stopServing := context.WithCancel(ctx)
	defer stopServing()
	code := func() int {
		log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
		ops := &nodeOps{
			directory: r.dir, locksFile: r.locksFile, explicitDir: r.explicitDir, getenv: getenv, log: log, base: ctx,
			inBackground: r.background, server: r.headless,
			restart:     func() { restart.Store(true); stopServing() },
			trayUpdated: &trayUpdated,
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return complain(stderr, 1, "the state directory cannot be made: %v", err)
		}
		cfg := client.Config{Ops: ops, Port: r.port, Log: log, StateDir: dir, Host: savedClientHost(dir)}
		host, _ := os.Hostname()
		if r.headless {
			// A server: apps on other computers pair with it and reach it over its own listener.
			name := cmp.Or(getenv("INCENTRU_NAME"), host, "incentru")
			if inContainer(getenv) {
				name = cmp.Or(getenv("INCENTRU_NAME"), containerName)
			}
			pair, err := pairing.OpenServer(dir, name)
			if err != nil {
				return complain(stderr, 1, "the server's key cannot be read: %v", err)
			}
			cfg.Pair, cfg.PairListen, cfg.ServerName = pair, getenv("INCENTRU_PAIR_LISTEN"), name
			cfg.PairDiscovery = getenv("INCENTRU_PAIR_DISCOVERY") != "off"
		} else if servers, err := pairing.OpenServers(dir, cmp.Or(host, "incentru")); err == nil {
			cfg.Servers, cfg.AppName = servers, cmp.Or(host, "incentru")
		} else {
			log.Warn("the servers this app is paired with cannot be read", "error", err)
		}
		s, err := client.Start(cfg)
		if errors.Is(err, syscall.EADDRINUSE) && !r.portGiven {
			// No Client answers on the usual port (one was asked above), so another program holds
			// it: open on a free port. AI sessions and `incentru` find it through client.json.
			cfg.Port = 0
			s, err = client.Start(cfg)
			if err == nil {
				ops.movedPort = s.Port()
				log.Warn("another program uses the Client's usual port", "port", r.port, "opened on", s.Port())
			}
		}
		if errors.Is(err, syscall.EADDRINUSE) {
			return complain(stderr, 1, "port %d is in use: another Client may be running; use --port", r.port)
		}
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		confirmStandalone(dir, log)
		if !enrolled(dir) {
			_ = update.Open(dir).Prune()
		}
		// AI sessions link to the Client on this port, and `incentru` asks it for links. A Client on a
		// port of its own leaves the record of one already running alone.
		if _, err := askLink(ctx, dir); err != nil {
			if err := client.WriteClient(dir, s.Port(), s.Key()); err != nil {
				log.Warn("links from AI sessions may not reach this Client", "error", err)
			}
			defer func() { _ = client.RemoveClient(dir, s.Key()) }()
		}
		if r.headless {
			if !r.besideNode {
				go agent.KeepStandaloneBeat(ctx, dir)
			}
			go ops.serveAI(ctx, cfg.Pair, r.besideNode)
			go logPairCodes(ctx, cfg.Pair, cfg.ServerName, stdout, stderr, getenv)
		}
		if !r.besideNode {
			go ops.resumeDemo(ctx)
		}
		// Run by the incentru app, the Client leaves notifications to it: they can carry buttons.
		notify := desktopNotify(dir, s.Port)
		if r.headless {
			// Nobody sits at a server's screen to see a notification.
			notify = func(client.Notice) error { return nil }
		}
		if getenv("INCENTRU_TRAY") == "1" {
			plain := notify
			notify = func(n client.Notice) error {
				if !client.HasDesktop(dir) {
					return plain(n) // a tray without a window of its own shows none
				}
				s.Notify(n)
				return nil
			}
		}
		go ops.watchApprovals(ctx, notify)
		go s.WatchServers(ctx, time.Minute, notify)
		if !r.besideNode {
			go ops.shareIndex(ctx, log)
			go runIndex(ctx, ops.directory, ops.locksFile, ops.getenv, log)
			go ops.runDue(ctx)
			go ops.runRoutines(ctx, notify)
		}
		defer ops.demo.stop()
		if !r.background {
			fmt.Fprintf(stdout, "InCentru Client: %s\n", s.URL())
			fmt.Fprintln(stdout, "The link works once, within 10 minutes. Stop the Client with Ctrl-C.")
			if !r.noBrowser {
				if err := client.OpenBrowser(s.URL(), getenv); err != nil {
					fmt.Fprintf(stdout, "Open the link in a browser on this machine (%v).\n", err)
				}
			}
		}
		if err := s.Serve(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return complain(stderr, 1, "%v", err)
		}
		return 0
	}()
	if restart.Load() && !r.besideNode {
		if trayUpdated.Load() {
			// The app that runs this Client starts its new build, which starts the Client again.
			return trayUpdatedCode
		}
		if runtime.GOOS == "windows" {
			// The new build is in place of this one; the tray that runs the Client starts it.
			return trayRestart
		}
		return restartClient(stderr, getenv)
	}
	return code
}

// savedClientHost is the other address saved for the Client, or "" when there is none or the
// settings cannot be read.
func savedClientHost(dir string) string {
	store, err := local.Open(dir)
	if err != nil {
		return ""
	}
	data, err := store.Load()
	if err != nil {
		return ""
	}
	return data.Settings.ClientHost
}

// restartClient runs the installed program again with the same arguments, in this process, so
// that it starts the release staged for it.
func restartClient(stderr io.Writer, getenv func(string) string) int {
	base, err := update.Base(getenv)
	if err == nil {
		err = update.Exec(base, os.Args, os.Environ())
	}
	return complain(stderr, 1, "the Client cannot restart itself: %v; run incentru to start it again", err)
}

// installBackground sets the Client up to run in the background for this user, then opens it.
func installBackground(ctx context.Context, dir string, browse bool, stdout, stderr io.Writer,
	getenv func(string) string) int {
	if forRoot() {
		return complain(stderr, 2, "run it as your own user, not as root")
	}
	started, err := installClient(ctx, dir, stderr)
	switch {
	case errors.Is(err, background.ErrUnsupported):
		fmt.Fprintln(stdout, "This system has no per-user service manager; 'incentru' starts the Client when it is needed.")
	case err != nil:
		return complain(stderr, 1, "%v", err)
	default:
		if !started {
			if err := spawnClient(dir); err != nil {
				return complain(stderr, 1, "the Client cannot start: %v", err)
			}
		}
		fmt.Fprintln(stdout, "The InCentru Client runs in the background; run 'incentru' to open it.")
	}
	if !browse {
		return 0
	}
	link, err := ensureClient(ctx, dir, false, stderr)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	showLink(stdout, link, false, getenv)
	return 0
}

// installClient stops a Client already running on dir, so the service manager's takes over, and
// installs the background Client. started is false where the caller starts it.
func installClient(ctx context.Context, dir string, stderr io.Writer) (started bool, err error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false, fmt.Errorf("the state directory cannot be made: %w", err)
	}
	if f, err := os.CreateTemp(dir, ".write-check-*"); err != nil {
		return false, fmt.Errorf("the state directory %s cannot be written: %w", dir, err)
	} else {
		f.Close()
		os.Remove(f.Name())
	}
	// The path on PATH when it is this program, so a package manager's link survives an upgrade.
	exe, err := binaryPath()
	if err != nil {
		return false, err
	}
	if stopClient(ctx, dir) == nil {
		for deadline := time.Now().Add(clientStartWait); time.Now().Before(deadline); {
			if _, err := askLink(ctx, dir); err != nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	return background.Install(userService(stderr), exe)
}

// uninstallBackground removes the background Client, stops it and signs every browser out.
func uninstallBackground(ctx context.Context, dir string, stdout, stderr io.Writer) int {
	err := background.Uninstall(userService(stderr))
	if err != nil && !errors.Is(err, background.ErrUnsupported) {
		return complain(stderr, 1, "%v", err)
	}
	_ = stopClient(ctx, dir)
	if err := client.ForgetSessions(dir); err != nil {
		return complain(stderr, 1, "%v", err)
	}
	fmt.Fprintln(stdout, "The InCentru Client no longer runs in the background; every browser is signed out.")
	return 0
}

// nodeOps are the Client's operations on this node, through the same code as the CLI commands.
type nodeOps struct {
	ai aiService
	// sampleTime is how long a system has to give the privacy preview a record; 0 is sampleTime.
	sampleTime time.Duration

	directory, locksFile string
	explicitDir          bool // the state directory was chosen, by flag or INCENTRU_STATE_DIR
	getenv               func(string) string
	log                  *slog.Logger

	// rules are those in force on this machine (rulesInForce).
	rulesOnce sync.Once
	rules     *rules.Source

	// records are the records of AI sessions the app has listed.
	records sessions.Cache

	// listed holds the changes the approvals list has shown with their values.
	listedMu sync.Mutex
	listed   map[string]bool

	// checkUps are the check-ups being made, and those that could not be made, by id.
	checkUpsMu sync.Mutex
	checkUps   map[string]*checkUpRun

	// installMu is held while an integration is installed or removed, and updates is the run that
	// updates all of them.
	installMu sync.Mutex
	updates   integrationUpdates

	mu     sync.Mutex
	tested map[string]time.Time         // when each connection was last tested
	tests  map[string]client.TestResult // each connection's last test, while the Client runs
	// newer is the newer release the owner's last look for one found, while the Client runs.
	newer string
	// health holds the results of Health's network checks.
	health healthChecks

	indexMu    sync.Mutex
	indexCache *index.Cache
	// asks are the names asked of the systems themselves, by id. askTime is how long each system has
	// to answer; 0 is askTime.
	asksMu  sync.Mutex
	asks    map[string]*systemAsk
	askTime time.Duration
	// access is who has access to what, worked out for accessKey.
	access    *access.Table
	accessKey accessKey

	tasksMu sync.Mutex
	tasks   *tasks.Engine
	// made keeps the first passwords runs make until the person has seen them, whichever engine
	// made them.
	made     *tasks.MadePasswords
	routines *routines.Engine
	// tasksKeyed says tasks was made with the local key, so it can find people and records.
	tasksKeyed bool
	// routinesKeyed says routines was made with the local key, so it can run routines.
	routinesKeyed bool
	// trial is the action being tried before it is kept.
	trialMu sync.Mutex
	trial   *actionTrial
	// clipMu is held while a text the person copied is made safe or gets its names back.
	clipMu sync.Mutex
	// shortcuts is what the incentru app said came of the shortcuts, while the Client runs.
	shortcutsMu sync.Mutex
	shortcuts   client.ShortcutState

	// notify tells the person on the desktop; nil until the Client starts.
	notify func(client.Notice) error
	// movedPort is the port the Client opened on because another program held the usual one.
	movedPort int

	inBackground bool // this Client runs for the service manager
	// server says this Client runs as a server's service: AI tools are set up on the computers
	// of the people who use it, not here.
	server    bool
	base      context.Context // the Client's own; what it starts runs until it is done
	demo      clientDemo
	demoAddrs [3]string // where the sample systems listen, when not where `incentru demo` has them

	// restart stops the Client so that it starts again into a staged release; nil cannot.
	restart func()
	// trayUpdated is set when the update also put a new build of the app that runs the Client in
	// place.
	trayUpdated *atomic.Bool
	updating    sync.Mutex // held while a release is downloaded and staged

	chats chats.Cache // the AI tools' chat files read, while the Client runs

	// setup is the local model setup running or last run; modelApps are the apps it looks for,
	// nil for localmodel.Apps.
	setupMu   sync.Mutex
	setup     *setupJob
	modelApps []localmodel.App

	now func() time.Time // the clock approvals are decided and AI sessions expire by; nil is the real time
}

func (o *nodeOps) open() (*local.Store, local.Data, error) {
	store, err := local.Open(o.directory)
	if err != nil {
		return nil, local.Data{}, err
	}
	data, err := store.Load()
	return store, data, err
}

func (o *nodeOps) identity() (identity.State, error) {
	return nodeIdentity(o.directory)
}

func nodeIdentity(dir string) (identity.State, error) {
	store, err := identity.Open(dir)
	if err != nil {
		return identity.State{}, err
	}
	state, err := store.Load()
	if errors.Is(err, identity.ErrNone) {
		err = nil
	}
	return state, err
}

func (o *nodeOps) Overview(ctx context.Context) (client.Overview, error) {
	seen, err := o.seen(ctx)
	if err != nil {
		return client.Overview{}, err
	}
	data := seen.data
	state, err := o.identity()
	if err != nil {
		return client.Overview{}, err
	}
	inForce, err := ownerLocks(o.locksFile, o.directory, o.getenv)
	if err != nil {
		return client.Overview{}, err
	}
	v := client.Overview{
		Version: version.Version, StateDir: o.directory, Enrolled: state.Enrolled(),
		Connections: len(data.Connections), Masking: privacySummary(localSettings(data.Settings.Masking), ""),
		MaskingFloor: inForce.MaskingFloor, Locks: inForce.Summary(), AgentName: state.Name,
		ApproveChanges: inForce.ApproveChanges,
	}
	v.MaskingChosen = data.Settings.Masking != nil
	preset, exact, _ := localSettings(data.Settings.Masking).PresetOn("")
	v.HidesAll = exact && preset == masking.HideEverything
	sees := masking.Default(inForce.MaskingFloor)
	if data.Settings.Masking != nil {
		sees = masking.From(data.Settings.Masking.Proto(), inForce.MaskingFloor)
	}
	conns := make([]string, len(data.Connections))
	for i, c := range data.Connections {
		conns[i] = c.ID
	}
	v.AISees = aiSees(sees, conns)
	v.FirstRunClosed = data.Settings.FirstRun != local.FirstRunOpen
	v.Paused = statedir.Paused(o.directory)
	v.CloudPage, v.Waitlist = cloudPage, cloudWaitlist
	ap, err := o.Approvals(ctx)
	if err != nil {
		return client.Overview{}, err
	}
	for _, c := range ap.Changes {
		if c.State == approval.Pending && !c.NotYours {
			v.ApprovalsPending++
		}
	}
	v.AIConnected = o.aiConnected()
	if activity.UsedByAI(o.directory) {
		v.AIUsed = true
		if t := activity.LastTool(o.directory); t != "" {
			v.AITool = aitools.DisplayName(t)
		}
	}
	if v.Enrolled {
		v.OrgID, v.AgentID, v.ControlPlane = state.OrgID, state.AgentID, state.URL
		ic, err := loadImportContext(o.directory)
		if err != nil {
			return client.Overview{}, err
		}
		_, _, v.ImportsUndecided = ic.counts(data)
		v.ImportDefault, v.ImportBlocked = state.ImportDefault, ic.blocked(inForce)
	}
	return v, nil
}

func (o *nodeOps) Connectors(ctx context.Context) ([]client.ConnectorInfo, error) {
	_, registry, err := nodeLocks(o.directory, o.locksFile, o.getenv)
	if err != nil {
		return nil, err
	}
	var out []client.ConnectorInfo
	release := releases(o.directory, o.getenv)
	for _, d := range registry.Declared() {
		c, ok := registry.Get(d.GetKey())
		if !ok {
			continue
		}
		info := connectorInfo(c, i18n.From(ctx))
		info.Verified = registry.Verified(d.GetKey())
		info.Source = registry.Source(d.GetKey())
		if info.Source != connector.SourceDev {
			if r := release(d.GetKey()); r != nil {
				info.System, info.Tested = r.Compatibility.System, integrations.Tested(r)
			}
		}
		out = append(out, info)
	}
	return out, nil
}

// connectorInfo describes connector c for the Client, from its module, with the module's texts
// in the language lang where the module translates them.
func connectorInfo(c connector.Connector, lang string) client.ConnectorInfo {
	m := c.Manifest()
	info := client.ConnectorInfo{Key: m.Key, Version: m.Version, Capabilities: []string{}, Fields: []client.Field{},
		Actions: []client.ConnectorAction{}}
	mod := connector.ModuleOf(c)
	if mod == nil {
		for _, f := range m.Fields {
			info.Fields = append(info.Fields, client.Field{Name: f, Type: "string", Group: "simple",
				Required: slices.Contains(m.Required, f), Secret: masking.SecretShaped(f)})
		}
		for _, a := range m.Actions {
			info.Actions = append(info.Actions, client.ConnectorAction{Key: a.Key, ReadOnly: a.ReadOnly, AlwaysApprove: a.AlwaysApprove, Own: a.Own})
		}
		return info
	}
	t := func(text string) string { return mod.T(lang, text) }
	info.Name, info.Description, info.Category = mod.Name, t(mod.Description), mod.Category
	info.Publisher, info.Kind, info.Docs = mod.Publisher, mod.TheKind(), mod.Docs
	for _, step := range mod.Connection.Setup {
		info.Setup = append(info.Setup, t(step))
	}
	info.Capabilities = append(info.Capabilities, connector.Capabilities(c)...)
	if logo := mod.LogoSVG(); len(logo) > 0 {
		info.LogoSVG = logo
		info.Logo = "/api/connectors/" + url.PathEscape(m.Key) + "/logo.svg"
	}
	for _, f := range mod.Connection.Fields {
		link := f.Link
		if link != nil {
			link = &contract.FieldLink{Label: t(link.Label), URL: link.URL}
		}
		var options []contract.Option
		for _, o := range f.Options {
			options = append(options, contract.Option{Value: o.Value, Label: t(o.Label)})
		}
		info.Fields = append(info.Fields, client.Field{Name: f.Key, Label: t(f.Label), Type: cmp.Or(f.Type, "string"),
			Required: f.Required, Group: cmp.Or(f.Group, "simple"), Help: t(f.Help), Placeholder: t(f.Placeholder),
			Where: t(f.Where), Link: link, Secret: f.Secret || masking.SecretShaped(f.Key), Default: f.Default, Options: options,
			Pattern: f.Pattern, Min: f.Min, Max: f.Max})
	}
	for _, k := range mod.ActionKeys() {
		info.Actions = append(info.Actions, client.ConnectorAction{Key: k, Title: t(mod.Actions[k].Title), ReadOnly: mod.Actions[k].ReadOnly,
			AlwaysApprove: mod.Actions[k].AlwaysApprove, Own: mod.Actions[k].Own})
	}
	// Tasks with a request stay suggestions to paste into an AI tool; the ones with steps run
	// from the Tasks screen.
	for _, mt := range mod.Tasks {
		if mt.Request == "" {
			continue
		}
		task := client.Task{Key: mt.Key, Title: t(mt.Title), Request: t(mt.Request)}
		for _, a := range mt.Actions {
			if act := mod.Actions[a]; act != nil && !act.ReadOnly {
				task.Changes = true
			}
		}
		info.Tasks = append(info.Tasks, task)
	}
	if s := mod.Connection.SignIn; s != nil {
		info.SignIn = cmp.Or(t(s.Label), "Sign in with "+cmp.Or(mod.Name, mod.Key))
		info.SignInType, info.SignInNote = s.TheType(), t(s.Note)
		info.SignInAnywhere = s.TheType() == contract.SignInNextcloud
		for _, f := range mod.Connection.Fields {
			if slices.Contains(slices.Collect(maps.Values(s.Store)), f.Key) {
				info.SignInFields = append(info.SignInFields, f.Key)
			}
		}
	}
	return info
}

func view(c local.Connection, ic importContext) client.ConnectionView {
	config := map[string]any{}
	for k, v := range c.Config {
		if local.IsSecret(v) {
			v = "(secret)"
		}
		config[k] = v
	}
	v := client.ConnectionView{Name: c.Name, Connector: c.Connector, ID: c.ID, Config: config,
		Created: c.Created, Updated: c.Updated, Client: c.Client}
	if c.Connector == "website" {
		v.Host = connector.WebsiteHost(config)
	}
	status, out := ic.status(c)
	v.Import, v.ImportedAs, v.ImportProblem = status, out.Name, out.Problem
	if c.Import != nil && status != "" && status != local.ImportUndecided {
		v.Personal = c.Import.Personal
	}
	return v
}

func (o *nodeOps) Connections(ctx context.Context) ([]client.ConnectionView, error) {
	seen, err := o.seen(ctx)
	if err != nil {
		return nil, err
	}
	data := seen.data
	ic, err := loadImportContext(o.directory)
	if err != nil {
		return nil, err
	}
	_, registry, rerr := nodeLocks(o.directory, o.locksFile, o.getenv)
	out := []client.ConnectionView{}
	demos := demoNames(data)
	for _, c := range data.Connections {
		v := o.viewFor(ctx, c, ic)
		v.Demo = c.Demo != "" || slices.Contains(demos, c.Name)
		if rerr == nil {
			v.Logo = connectorLogo(registry, c.Connector)
		}
		out = append(out, v)
	}
	return out, nil
}

func (o *nodeOps) ChooseImports(ctx context.Context, choices []client.ImportChoice) ([]client.ConnectionView, error) {
	store, data, err := o.open()
	if err != nil {
		return nil, err
	}
	if err := chooseImports(o.directory, o.locksFile, o.getenv, &data, choices, time.Now().UTC()); err != nil {
		return nil, problem(err)
	}
	if err := store.Save(data); err != nil {
		return nil, err
	}
	return o.Connections(ctx)
}

func (o *nodeOps) SaveConnection(ctx context.Context, edit client.ConnectionEdit) (client.ConnectionView, error) {
	// The client is kept on this machine only, so it can change on a system the organisation holds.
	if !edit.New && edit.Client != nil {
		if err := o.setConnectionClient(edit.Name, *edit.Client); err != nil {
			return client.ConnectionView{}, err
		}
	}
	store, data, err := o.open()
	if err != nil {
		return client.ConnectionView{}, err
	}
	ic, err := loadImportContext(o.directory)
	if err != nil {
		return client.ConnectionView{}, err
	}
	if i := data.Find(edit.Name); i >= 0 && reflect.DeepEqual(edit, client.ConnectionEdit{Name: edit.Name, Client: edit.Client}) {
		return view(data.Connections[i], ic), nil
	}
	c, i, err := o.buildConnection(store, data, ic, edit)
	if err != nil {
		return client.ConnectionView{}, err
	}
	if i < 0 {
		data.Connections = append(data.Connections, c)
	} else {
		data.Connections[i] = c
	}
	if err := store.Save(data); err != nil {
		return client.ConnectionView{}, err
	}
	if edit.TellDown && i < 0 {
		// The system is saved whatever comes of this; the switch is on its page too.
		if err := o.tellDown(ctx, c.ID); err != nil {
			o.log.Warn("the check that tells when the website is down could not be turned on", "error", err)
		}
	}
	return view(c, ic), nil
}

// buildConnection makes the connection edit asks for, in memory, with its secrets sealed, and
// returns it with its index in data (-1 for a new one). It saves nothing.
func (o *nodeOps) buildConnection(store *local.Store, data local.Data, ic importContext,
	edit client.ConnectionEdit) (local.Connection, int, error) {
	ch, err := editChanges(edit)
	if err != nil {
		return local.Connection{}, -1, client.Problemf(http.StatusBadRequest, "%v", err)
	}
	now := time.Now().UTC()
	var c local.Connection
	i := data.Find(edit.Name)
	if edit.New {
		if i >= 0 {
			return local.Connection{}, -1, client.Problemf(http.StatusConflict, "A system called %q exists already.", edit.Name)
		}
		if c, err = newConnection(o.directory, o.locksFile, o.getenv, data, edit.Connector, edit.Name, now); err != nil {
			return local.Connection{}, -1, problem(err)
		}
	} else {
		if i < 0 {
			return local.Connection{}, -1, client.Problemf(http.StatusNotFound, "There is no system called %q.", edit.Name)
		}
		c = data.Connections[i]
		if err := ic.refuseImported(c); err != nil {
			return local.Connection{}, -1, problem(err)
		}
		c.Config = cloneConfig(c.Config)
		c.Updated = now
	}
	if err := applyChanges(store, &c, ch); err != nil {
		return local.Connection{}, -1, client.Problemf(http.StatusBadRequest, "%v", err)
	}
	if edit.Description != nil {
		c.Description = strings.TrimSpace(*edit.Description)
	}
	if edit.Client != nil {
		if _, ok := data.Client(*edit.Client); !ok && *edit.Client != "" {
			return local.Connection{}, -1, clientProblem(local.ErrNoClient)
		}
		c.Client = *edit.Client
	}
	if edit.OutsideContent != nil {
		c.OutsideContent = new(*edit.OutsideContent)
	}
	if edit.Classes != nil {
		c.Classes = nil
		for _, fc := range *edit.Classes {
			field := strings.ToLower(strings.TrimSpace(fc.Field))
			if field == "" || (fc.Class != "" && !masking.ValidClass(fc.Class)) {
				return local.Connection{}, -1, client.Problemf(http.StatusBadRequest, "%q is not a kind of field that %q can be.", fc.Class, fc.Field)
			}
			if c.Classes == nil {
				c.Classes = map[string]local.FieldClass{}
			}
			c.Classes[field] = local.FieldClass{Class: fc.Class, Source: masking.SourceSchema, Why: fc.Why,
				Kind: fc.Kind, Type: fc.Type, Description: fc.Description}
		}
	}
	return c, i, nil
}

// editChanges checks the Client's edit as the CLI checks its flags: each field once, with a name.
func editChanges(edit client.ConnectionEdit) (fieldChanges, error) {
	ch := fieldChanges{plain: map[string]any{}}
	seen := map[string]bool{}
	once := func(field string) error {
		if strings.TrimSpace(field) != field || field == "" {
			return fmt.Errorf("a field needs a name without spaces around it, not %q", field)
		}
		if seen[field] {
			return fmt.Errorf("%s is given twice", field)
		}
		seen[field] = true
		return nil
	}
	for _, field := range slices.Sorted(maps.Keys(edit.Set)) {
		if err := once(field); err != nil {
			return ch, err
		}
		ch.plain[field] = edit.Set[field]
	}
	for _, field := range slices.Sorted(maps.Keys(edit.Secrets)) {
		if err := once(field); err != nil {
			return ch, err
		}
		ch.secrets = append(ch.secrets, secretValue{field, edit.Secrets[field]})
	}
	for _, field := range edit.Unset {
		if err := once(field); err != nil {
			return ch, err
		}
		ch.unset = append(ch.unset, field)
	}
	return ch, nil
}

// problem gives the CLI helpers' errors their status.
func problem(err error) error {
	var u usageError
	var l lockRefusal
	var c conflictError
	var n notFoundError
	switch {
	case errors.As(err, &u):
		return client.Problemf(http.StatusBadRequest, "%v", err)
	case errors.As(err, &l):
		return client.Problemf(http.StatusForbidden, "%v", err)
	case errors.As(err, &c):
		return client.Problemf(http.StatusConflict, "%v", err)
	case errors.As(err, &n):
		return client.Problemf(http.StatusNotFound, "%v", err)
	}
	return err
}

func (o *nodeOps) RemoveConnection(ctx context.Context, name string) error {
	store, data, err := o.open()
	if err != nil {
		return err
	}
	i := data.Find(name)
	if i < 0 {
		return client.Problemf(http.StatusNotFound, "There is no system called %q.", name)
	}
	gone := removeConnection(&data, i)
	if err := store.Save(data); err != nil {
		return err
	}
	if err := routines.ForgetSystem(o.directory, gone.ID); err != nil {
		o.log.Warn("the system's routine could not be removed", "error", err)
	}
	if err := forgetMissing(o.directory, gone.ID); err != nil {
		o.log.Warn("the actions AI tools missed on the system could not be forgotten", "error", err)
	}
	return nil
}

func (o *nodeOps) TestConnection(ctx context.Context, name string) (client.TestResult, error) {
	store, data, err := o.open()
	if err != nil {
		return client.TestResult{}, err
	}
	i := data.Find(name)
	manages := o.manages(ctx)
	if i < 0 || !manages && !o.sees(ctx, data.Connections[i].ID) {
		return client.TestResult{}, noSystem(name)
	}
	if manages {
		ctx = rules.Itself(ctx) // whether it answers says nothing of what is in it
	}
	r, err := o.test(ctx, store, data, data.Connections[i], true)
	if err != nil {
		return client.TestResult{}, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.tests == nil {
		o.tests = map[string]client.TestResult{}
	}
	if o.tested == nil {
		o.tested = map[string]time.Time{}
	}
	o.tests[name], o.tested[name] = r, time.Now()
	return r, nil
}

// TestDraft builds the connection edit describes in memory and tests it. Nothing is saved: the
// draft's secrets are sealed only in the connection it tests.
func (o *nodeOps) TestDraft(ctx context.Context, edit client.ConnectionEdit) (client.TestResult, error) {
	store, data, err := o.open()
	if err != nil {
		return client.TestResult{}, err
	}
	edit.New = true
	if edit.Name == "" {
		edit.Name = "draft"
	}
	c, _, err := o.buildConnection(store, data, importContext{}, edit)
	if err != nil {
		return client.TestResult{}, err
	}
	return o.test(rules.Itself(ctx), store, data, c, false)
}

// test tests c and, when it works, counts what the target describes of itself. saved says that c is
// one of data's connections, which then keeps the settings the test found.
func (o *nodeOps) test(ctx context.Context, store *local.Store, data local.Data, c local.Connection, saved bool) (client.TestResult, error) {
	ctx, job := doing.Start(ctx, o.directory, doing.Work{Kind: doing.Test, System: c.Name})
	defer job.End()

	now := time.Now().UTC()
	out, err := testConnection(ctx, o.directory, o.locksFile, o.getenv, store, data, c, o.log)
	if doing.Stopped(ctx) {
		return client.TestResult{}, stoppedProblem(ctx)
	}
	var failed testConnectionFailed
	if errors.As(err, &failed) {
		problem, title, hint := describeFailure(i18n.From(ctx), o.directory, o.locksFile, o.getenv, c.Connector, failed)
		return client.TestResult{Works: false, Title: title, Message: failed.message, Problem: problem, Hint: hint,
			Counts: []client.Count{}, Tested: now}, nil
	}
	if err != nil {
		return client.TestResult{}, err
	}
	if saved {
		if err := keepTested(store, o.moduleOf(c.Connector), c.ID, out); err != nil {
			o.log.Warn("the settings the test found could not be saved", "connection", c.Name, "error", err)
		}
	}
	var described map[string]any
	var found []client.Entity
	if raw := discoverConnection(ctx, o.directory, o.locksFile, o.getenv, store, data, c, o.log); len(raw) > 0 {
		if json.Unmarshal(raw, &described) == nil {
			found = discoverEntities(described)
		}
	}
	if doing.Stopped(ctx) {
		return client.TestResult{}, stoppedProblem(ctx)
	}
	lang := i18n.From(ctx)
	res := client.TestResult{Works: true, Counts: plainCounts(lang, out, described), Found: found, Checks: testChecks(lang, c.Name, o.moduleOf(c.Connector), out), Tested: now}
	if m := testCompatibility(o.directory, o.getenv, c.Connector, out); m != nil {
		res.SystemVersion = m.Version
		if m.Release != "" {
			res.Compatibility = m
		}
	}
	return res, nil
}

// testChecks reads the checks a connector's test output reports about the system, their texts in
// language lang, by the translations of its module mod (nil when it has none). Several rights the system says nothing about are one line.
func testChecks(lang, system string, mod *connector.Module, out []byte) []client.TestCheck {
	var v struct {
		Checks []struct {
			client.TestCheck
			Key       string    `json:"key"`
			TitleMsg  *i18n.Msg `json:"title_msg"`
			DetailMsg *i18n.Msg `json:"detail_msg"`
			FixMsg    *i18n.Msg `json:"fix_msg"`
		} `json:"checks"`
	}
	if json.Unmarshal(out, &v) != nil {
		return nil
	}
	silent := 0
	for _, c := range v.Checks {
		if c.OK == nil && strings.HasPrefix(c.Key, "allow.") {
			silent++
		}
	}
	var checks []client.TestCheck
	said := false
	for _, c := range v.Checks {
		if silent > 1 && c.OK == nil && strings.HasPrefix(c.Key, "allow.") {
			if !said {
				said = true
				checks = append(checks, client.TestCheck{Title: i18n.T(lang, "%s doesn't say what incentru may change there. You find out when you try.", system)})
			}
			continue
		}
		c.Title, c.Detail, c.Fix = mod.T(lang, c.Title), mod.T(lang, c.Detail), mod.T(lang, c.Fix)
		if c.TitleMsg != nil {
			c.Title = c.TitleMsg.In(lang, nil)
		}
		if c.DetailMsg != nil {
			c.Detail = c.DetailMsg.In(lang, nil)
		}
		if c.FixMsg != nil {
			c.Fix = c.FixMsg.In(lang, nil)
		}
		if c.Title != "" {
			checks = append(checks, c.TestCheck)
		}
	}
	return checks
}

// The most entities, and fields of each, a test reports.
const (
	foundEntities = 50
	foundFields   = 100
)

// discoverEntities lists the entities a target describes, with their field names. An
// attribute is a name, or an object with a name or key. Values are never kept.
func discoverEntities(v map[string]any) []client.Entity {
	list, _ := v["entities"].([]any)
	var out []client.Entity
	for _, e := range list {
		if len(out) == foundEntities {
			break
		}
		m, ok := e.(map[string]any)
		if !ok {
			continue
		}
		name := firstString(m, "name", "key")
		if name == "" {
			continue
		}
		ent := client.Entity{Name: name, Fields: []string{}}
		attrs, _ := m["attributes"].([]any)
		for _, a := range attrs {
			if len(ent.Fields) == foundFields {
				break
			}
			switch x := a.(type) {
			case string:
				ent.Fields = append(ent.Fields, x)
			case map[string]any:
				if n := firstString(x, "name", "key"); n != "" {
					ent.Fields = append(ent.Fields, n)
				}
			}
		}
		out = append(out, ent)
	}
	return out
}

// firstString is the first of keys that m holds as a non-empty string.
func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s, ok := m[k].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

// countLabels are the words for what a system can say it holds, in the order they are told.
// Anything else it counts, such as the parts of its schema, means nothing to most people.
var countLabels = []struct{ key, label string }{
	{"people", i18n.F("People").Key}, {"groups", i18n.F("Groups").Key}, {"files", i18n.F("Files").Key},
	{"folders", i18n.F("Folders").Key}, {"sheets", i18n.F("Sheets").Key}, {"rows", i18n.F("Rows").Key},
	{"messages", i18n.F("Messages").Key}, {"sites", i18n.F("Websites").Key}, {"projects", i18n.F("Projects").Key},
	{"tables", i18n.F("Tables").Key},
}

// plainCounts are the counts of a system's test or, without them, of its description of itself,
// each named in lang. Values are never kept.
func plainCounts(lang string, test []byte, described map[string]any) []client.Count {
	var v struct {
		Counts map[string]any `json:"counts"`
		Capped []string       `json:"counts_capped"`
	}
	_ = json.Unmarshal(test, &v)
	from := v.Counts
	if len(from) == 0 {
		from, v.Capped = described, nil
	}
	out := []client.Count{}
	for _, l := range countLabels {
		switch x := from[l.key].(type) {
		case []any:
			out = append(out, client.Count{Label: i18n.T(lang, l.label), N: len(x)})
		case float64:
			out = append(out, client.Count{Label: i18n.T(lang, l.label), N: int(x), More: slices.Contains(v.Capped, l.key)})
		}
	}
	return out
}

func (o *nodeOps) Connection(ctx context.Context, name string) (client.ConnectionDetail, error) {
	about, err := o.seen(ctx)
	if err != nil {
		return client.ConnectionDetail{}, err
	}
	data := about.data
	i := data.Find(name)
	if i < 0 {
		return client.ConnectionDetail{}, noSystem(name)
	}
	ic, err := loadImportContext(o.directory)
	if err != nil {
		return client.ConnectionDetail{}, err
	}
	c := data.Connections[i]
	d := client.ConnectionDetail{ConnectionView: o.viewFor(ctx, c, ic), Fields: []client.FieldState{}, Actions: []client.ActionView{},
		Description: c.Description}
	inForce, registry, err := nodeLocks(o.directory, o.locksFile, o.getenv)
	if err != nil {
		return client.ConnectionDetail{}, err
	}
	d.Logo = connectorLogo(registry, c.Connector)
	seen := map[string]bool{}
	field := func(f string) {
		if seen[f] {
			return
		}
		seen[f] = true
		_, set := c.Config[f]
		d.Fields = append(d.Fields, client.FieldState{Name: f, Secret: masking.SecretShaped(f) || local.IsSecret(c.Config[f]), Set: set})
	}
	d.Privacy = privacySummary(localSettings(data.Settings.Masking), c.ID)
	if conn, ok := registry.Get(c.Connector); ok {
		m := conn.Manifest()
		d.OutsideContentDefault = m.OutsideContent
		d.OutsideContent = m.OutsideContent
		if c.OutsideContent != nil {
			d.OutsideContent = *c.OutsideContent
		}
		for _, f := range m.Fields {
			field(f)
		}
		for _, a := range m.Actions {
			switch {
			case a.ReadOnly:
				d.Actions = append(d.Actions, client.ActionView{Key: a.Key, Kind: "read", Own: a.Own})
			case connector.EitherWay(conn, a) && c.Connector == "http":
				// AI tools get this action as two tools: one for the reads, one for the changes.
				d.Actions = append(d.Actions, client.ActionView{Key: a.Key + " (GET, HEAD)", Kind: "read"},
					client.ActionView{Key: a.Key + " (POST, PUT, PATCH, DELETE)", Kind: "change", Locked: inForce.ReadOnly})
			default:
				d.Actions = append(d.Actions, client.ActionView{Key: a.Key, Kind: "change", Locked: inForce.ReadOnly,
					AlwaysApprove: a.AlwaysApprove, Own: a.Own})
			}
		}
	}
	for _, f := range slices.Sorted(maps.Keys(c.Config)) {
		field(f)
	}
	if o.rulesInForce() != nil && !o.manages(ctx) {
		d.Fields = []client.FieldState{} // how it is set up is for who manages it
		if conn, ok := registry.Get(c.Connector); ok {
			d.Actions = o.actionViews(ctx, c, conn, d.Actions)
		}
	}
	o.mu.Lock()
	if r, ok := o.tests[name]; ok {
		d.LastTest = &r
	}
	o.mu.Unlock()
	return d, nil
}

// quietCheck says e is a routine's own look at a system that worked and changed nothing. A routine
// can make many a day; the record keeps them all, and the list leaves them out so that they don't
// push out what AI tools asked. What a routine found has its own run.
func quietCheck(e activity.Entry) bool {
	return e.Tool == activity.RoutineTool && e.OK && !e.Change && !strings.HasPrefix(e.Action, "routine ")
}

func (o *nodeOps) Activity(ctx context.Context, days int) (client.ActivityView, error) {
	if days < 1 {
		days = 1
	}
	now := time.Now()
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	since := midnight.AddDate(0, 0, 1-days)
	entries, err := activity.Read(o.directory, since)
	if err != nil {
		return client.ActivityView{}, err
	}
	if entries, err = o.seenActivity(ctx, entries); err != nil {
		return client.ActivityView{}, err
	}
	today := slices.IndexFunc(entries, func(e activity.Entry) bool { return !e.Time.Before(midnight) })
	if today < 0 {
		today = len(entries)
	}
	v := client.ActivityView{Today: activity.Summarise(entries[today:]), LogPath: filepath.Join(o.directory, activity.File),
		Days: days, Entries: []activity.Entry{}, Refusals: []client.LockRefusal{}}
	for i := len(entries) - 1; i >= 0; i-- {
		if quietCheck(entries[i]) {
			continue
		}
		if len(v.Entries) == client.MaxActivity {
			v.More = true
			break
		}
		v.Entries = append(v.Entries, entries[i])
	}
	o.routineWords(ctx, &v)
	if o.rulesInForce() != nil && !o.manages(ctx) {
		return v, nil // the locks and the state of the log are for who manages the machine
	}
	refusals, err := locks.ReadRefusals(o.directory, since)
	if err != nil {
		return client.ActivityView{}, err
	}
	for i := len(refusals) - 1; i >= 0 && len(v.Refusals) < client.MaxActivity; i-- {
		r := refusals[i]
		v.Refusals = append(v.Refusals, client.LockRefusal{Restart: r.Restart, Time: r.At, Lock: r.Lock, What: r.What})
	}
	for _, rec := range records.All {
		rep, err := records.Check(o.directory, rec)
		if err != nil {
			return client.ActivityView{}, err
		}
		c := client.RecordCheck{Name: rec.Name, Intact: rep.Intact(), Entries: rep.Lines, Last: rep.Last}
		for _, cut := range rep.Cut {
			c.Cut = append(c.Cut, client.RecordCut{File: cut.File, Line: cut.Line, Around: records.Time(cut.Before)})
		}
		if b := rep.Break; b != nil {
			c.Problem = b.String()
			name, err := chain.ArchiveName(rec.Path(o.directory))
			if err != nil {
				return client.ActivityView{}, err
			}
			var e struct{ Tool, Lock string }
			_ = json.Unmarshal(b.Entry, &e)
			c.Break = &client.RecordBreak{Kind: b.Kind, File: b.File, Line: b.Line, Following: rep.Following, Archive: name,
				Until: records.Time(b.Before), Time: records.Time(b.Entry), Tool: cmp.Or(e.Tool, e.Lock)}
			if b.Before != nil {
				c.Break.Before = rec.Describe(b.Before)
			}
			if b.Kind != "unreadable" {
				c.Break.Entry = rec.Describe(b.Entry)
			}
		}
		v.Records = append(v.Records, c)
	}
	return v, nil
}

// StartNewLog accepts only the names of the records shown in Activity.
func (o *nodeOps) StartNewLog(ctx context.Context, name string) (string, error) {
	for _, rec := range records.All {
		if rec.Name == name {
			return rec.StartNew(o.directory, records.Account())
		}
	}
	return "", client.Problemf(http.StatusBadRequest, "Choose a record from Activity.")
}

// errRevealLocked is what the Sessions screen answers on a machine whose owner switched
// reveals off.
var errRevealLocked = client.Problemf(http.StatusForbidden, "The owner of this computer switched off showing the real text.")

// revealState is what the Sessions screen works from: the keep time, and the local key when
// there is one. No key means no session was ever kept.
func (o *nodeOps) revealState() (keep time.Duration, data local.Data, env *secrets.Envelope, err error) {
	inForce, _, err := nodeLocks(o.directory, o.locksFile, o.getenv)
	if err != nil {
		return 0, data, nil, err
	}
	if inForce.NoReveal {
		return 0, data, nil, errRevealLocked
	}
	store, data, err := o.open()
	if err != nil {
		return 0, data, nil, err
	}
	if store.HasKey() {
		if env, err = store.Key(); err != nil {
			return 0, data, nil, err
		}
	}
	return local.RevealKeep(data.Settings), data, env, nil
}

// The public pages about InCentru Cloud.
const (
	cloudPage     = "https://incentru.com/cloud"
	cloudWaitlist = "https://incentru.com/waitlist"
)

func sessionSummary(s reveal.Session) client.SessionSummary {
	conns := s.Connections
	if conns == nil {
		conns = []string{}
	}
	return client.SessionSummary{ID: s.ID, AITool: s.AITool, Started: s.Started, Last: s.Last, Calls: s.Calls,
		Connections: conns, Values: true}
}

// openSession opens a kept session, or answers 404.
func (o *nodeOps) openSession(ctx context.Context, id string) (reveal.Session, error) {
	keep, _, env, err := o.revealState()
	if err != nil {
		return reveal.Session{}, err
	}
	if env == nil || keep <= 0 {
		return reveal.Session{}, client.Problemf(http.StatusNotFound, "There is no such AI session.")
	}
	if o.personalSessions(ctx) {
		rec, e := sessions.Open(o.directory, id, env)
		if e != nil || !o.ownsSession(ctx, rec.Person) {
			return reveal.Session{}, client.Problemf(http.StatusNotFound, "There is no such AI session.")
		}
	}
	s, err := reveal.Open(o.directory, id, env, keep, o.now)
	if errors.Is(err, reveal.ErrNoSession) {
		return reveal.Session{}, client.Problemf(http.StatusNotFound, "There is no such AI session. It may have expired or been cleared.")
	}
	return s, err
}

// appBy is the name and key fingerprint of the paired app whose request ctx comes from, or
// empty strings when the request was made on the server itself.
func appBy(ctx context.Context) (name, key string) {
	if a, ok := pairing.AppFrom(ctx); ok {
		return a.Name, a.Fingerprint
	}
	return "", ""
}

// recordReveal notes in the activity log that the person was shown n values; never which.
func (o *nodeOps) recordReveal(ctx context.Context, kind, connection string, n int) {
	e := activity.Entry{Time: time.Now(), Tool: activity.ClientTool, Action: "reveal", Connection: connection,
		OK: true, Reveal: kind, Revealed: n}
	e.App, e.AppKey = appBy(ctx)
	if err := (&activity.Recorder{Dir: o.directory}).Record(e); err != nil {
		o.log.Warn("the activity log cannot be written", "error", err)
	}
}

// revealedSession is session s with the real values filled in, which the activity log notes.
func (o *nodeOps) revealedSession(ctx context.Context, s reveal.Session) client.SessionDetail {
	id := s.ID
	d := client.SessionDetail{SessionSummary: sessionSummary(s), Lines: []client.RevealedCall{}}
	shown := map[string]bool{}
	var approvals *approval.Store
	opened := false
	for _, l := range s.Lines {
		if l.ApprovalID != "" && !opened {
			opened = true
			var err error
			if approvals, _, err = o.approvals(); err != nil {
				o.log.Warn("the changes kept for approval cannot be read", "error", err)
			}
		}
		c := client.RevealedCall{N: l.N, Time: l.Time, Kind: l.Kind, Tool: l.Tool, Connection: l.Connection,
			Action: l.Action, Change: l.Change, DryRun: l.DryRun, OK: l.OK, Title: l.Title,
			InputAI: l.Input, OutputAI: l.Output, DetailAI: l.Detail, Values: l.Values, Refused: l.Refused,
			Approval: l.Approval, ApprovalID: l.ApprovalID}
		c.Input, _, _ = reveal.Fill(l.Input, l.Values)
		c.Output, _, _ = reveal.Fill(l.Output, l.Values)
		if l.Detail != "" {
			c.Detail, _, _ = reveal.Fill(l.Detail, l.Values)
		}
		if l.ApprovalID != "" && approvals != nil {
			c.Decision = "expired"
			if ch, err := approvals.Get(id, l.ApprovalID); err == nil && !ch.Expired(time.Now()) {
				c.Decision, c.DecidedAt = ch.State, ch.Decided
			} else if err == nil && !ch.Decided.IsZero() {
				c.DecidedAt = ch.Decided
			}
		}
		for _, sum := range masking.FindSummaries(l.Output) {
			if text, ok := l.Values[sum.Text].(string); ok {
				c.Summaries = append(c.Summaries, client.SummaryPair{Original: text, Summary: sum.Summary})
			}
		}
		for tok := range l.Values {
			shown[tok] = true
		}
		d.Lines = append(d.Lines, c)
	}
	d.Shown, d.Text = len(shown), sessionText(s.Lines)
	o.recordReveal(ctx, "session", "", d.Shown)
	return d
}

func (o *nodeOps) RevealText(ctx context.Context, id, text string) (client.RevealedText, error) {
	if strings.TrimSpace(text) == "" {
		return client.RevealedText{}, client.Problemf(http.StatusBadRequest, "Paste a text from the AI tool.")
	}
	s, err := o.openSession(ctx, id)
	if err != nil {
		return client.RevealedText{}, err
	}
	values := map[string]any{}
	for _, l := range s.Lines {
		for tok, v := range l.Values {
			values[tok] = v
		}
	}
	out, filled, unknown := reveal.Fill(text, values)
	if unknown == nil {
		unknown = []string{}
	}
	o.recordReveal(ctx, "text", "", filled)
	return client.RevealedText{Text: out, Filled: filled, Unknown: unknown}, nil
}

func (o *nodeOps) SetReveal(ctx context.Context, keepHours int) (client.SessionsView, error) {
	if keepHours < 0 || keepHours > local.MaxRevealKeepHours {
		return client.SessionsView{}, client.Problemf(http.StatusBadRequest, "Keep AI sessions between 0 and %d hours.", local.MaxRevealKeepHours)
	}
	if _, _, _, err := o.revealState(); err != nil {
		return client.SessionsView{}, err
	}
	store, data, err := o.open()
	if err != nil {
		return client.SessionsView{}, err
	}
	data.Settings.SetRevealKeepHours(keepHours)
	if err := store.Save(data); err != nil {
		return client.SessionsView{}, err
	}
	if err := reveal.Sweep(o.directory, local.RevealKeep(data.Settings), o.now); err != nil {
		return client.SessionsView{}, err
	}
	return o.Sessions(ctx)
}

func (o *nodeOps) MaskingPreview(ctx context.Context, edit client.MaskingEdit) (client.Preview, error) {
	store, data, err := o.open()
	if err != nil {
		return client.Preview{}, err
	}
	m, err := maskingFromEdit(data, edit)
	if err != nil {
		return client.Preview{}, err
	}
	inForce, registry, err := nodeLocks(o.directory, o.locksFile, o.getenv)
	if err != nil {
		return client.Preview{}, err
	}
	settings := masking.From(m.Proto(), inForce.MaskingFloor)
	settings.Text[client.ExampleText] = true // the example's own text, whichever connectors there are
	settings.MarkText = true                 // as AI tools get it through incentru mcp
	// One new summary for the whole preview: the example's text is the same under every choice.
	if summarizer, err := storeSummarizer(store, data); err == nil {
		settings.Summarizer = localmodel.Limit(summarizer, 1, previewSummaryTime)
	}
	conn := ""
	if edit.Connection != "" {
		i := data.Find(edit.Connection)
		if i < 0 {
			return client.Preview{}, client.Problemf(http.StatusBadRequest, "There is no system called %q.", edit.Connection)
		}
		conn = data.Connections[i].ID
	}
	example := client.ExampleRecord(i18n.From(ctx))
	if edit.Record != nil {
		example = edit.Record
		if conn != "" {
			c := data.Connections[data.Find(edit.Connection)]
			settings.Schemas = agent.PreviewSchemas(o.directory, registry, c.ID, c.Connector, connectionSchema(c))
		}
	}
	sent, _ := sendable(example)
	record, _ := sent.(map[string]any)
	masked, _ := masking.Mask(record, masking.NewTable(), settings, conn, "", 1).(map[string]any)
	return client.Preview{Example: example, Masked: masked, Texts: textChoices(record, settings, conn),
		Fields: fieldRows(i18n.From(ctx), o.directory, data, settings, registry)}, nil
}

// fieldRows lists, for each local connection, every field of its catalogue (agent.Catalogue)
// with the class s gives it, where that came from and the evidence for it.
func fieldRows(lang, directory string, data local.Data, s masking.Settings, registry *connector.Registry) []client.FieldClass {
	out := []client.FieldClass{}
	for _, c := range data.Connections {
		for _, row := range agent.Catalogue(lang, directory, registry, c.ID, c.Connector, connectionSchema(c), s) {
			out = append(out, fieldRow(lang, c.Name, row))
		}
	}
	return out
}

// fieldRow is a catalogue row as the Client shows it.
func fieldRow(lang, conn string, row agent.CatalogueRow) client.FieldClass {
	fc := client.FieldClass{Connection: conn, Field: row.Field, Class: string(row.Class.Class), Source: row.Class.Source,
		Why: i18n.T(lang, row.Class.Why), Kind: row.Kind, Type: row.Type, Description: row.Description, New: row.New,
		Suggest: string(row.Suggest), SuggestWhy: row.SuggestWhy, Rule: row.Rule, RuleBy: row.RuleBy, Rules: row.Rules}
	for _, e := range row.Evidence {
		fc.Evidence = append(fc.Evidence, client.Signal{Source: e.Source, Class: string(e.Class), Why: i18n.T(lang, e.Why)})
	}
	return fc
}

// textChoices shows each free-text field of example, masked as coming from connection conn,
// under every rule a free text can have: the settings with an exception for the field on conn
// ("" every connection) set to that rule.
func textChoices(example map[string]any, s masking.Settings, conn string) []client.TextChoice {
	var out []client.TextChoice
	for _, field := range slices.Sorted(maps.Keys(example)) {
		if !s.Text[field] {
			continue
		}
		c := client.TextChoice{Field: field, InForce: s.Rule(field, conn), Choices: map[string]any{}}
		for _, rule := range []string{masking.Standin, masking.Summary, masking.Record, masking.Real} {
			with := s
			with.Exceptions = []masking.Exception{{Field: field, Conn: conn, Rule: rule}}
			for _, e := range s.Exceptions {
				if e.Field != field || e.Conn != conn {
					with.Exceptions = append(with.Exceptions, e)
				}
			}
			if with.Rule(field, conn) != rule {
				c.Choices[rule] = nil // the floor or a stricter exception forbids it
				continue
			}
			masked, _ := masking.Mask(example, masking.NewTable(), with, conn, "", 1).(map[string]any)
			c.Choices[rule] = masked[field]
		}
		out = append(out, c)
	}
	return out
}

func (o *nodeOps) maskingView(ctx context.Context, data local.Data, floor string) client.MaskingView {
	v := client.MaskingView{Level: masking.Masked, Plain: []string{}, Exceptions: []client.Exception{},
		Floor: floor, Enrolled: enrolled(o.directory), Flows: []client.Flow{}, Kinds: masking.Kinds,
		Classes: []client.ClassChoice{}, Fields: []client.FieldClass{}, Connections: []client.PrivacyConnection{}}
	for _, c := range masking.ClassNames {
		v.ClassNames = append(v.ClassNames, string(c))
	}
	if _, registry, err := nodeLocks(o.directory, o.locksFile, o.getenv); err == nil {
		s := masking.Default(floor)
		if data.Settings.Masking != nil {
			s = masking.From(data.Settings.Masking.Proto(), floor)
		}
		v.Fields = fieldRows(i18n.From(ctx), o.directory, data, s, registry)
		v.Connections = privacyConnections(ctx, data, registry, s)
	}
	presetView(ctx, &v, data, floor)
	for f := range freeTextFields(o.directory, o.locksFile, o.getenv) {
		v.Text = append(v.Text, f)
	}
	slices.Sort(v.Text)
	for _, f := range data.NamedFlows() {
		v.Flows = append(v.Flows, client.Flow{From: f.From, To: f.To, Kinds: f.Kinds})
	}
	if m := data.Settings.Masking; m != nil {
		v.Level = m.Level
		v.Plain = append(v.Plain, m.PlainFields...)
		for _, e := range m.Exceptions {
			x := client.Exception{Field: e.Field, Rule: e.Rule}
			if e.ConnectionID != "" {
				x.Connection = e.ConnectionID
				if i := data.FindID(e.ConnectionID); i >= 0 {
					x.Connection = data.Connections[i].Name
				}
			}
			v.Exceptions = append(v.Exceptions, x)
		}
		for _, c := range m.Classes {
			x := client.ClassChoice{Field: c.Field, Class: c.Class}
			if c.ConnectionID != "" {
				x.Connection = c.ConnectionID
				if i := data.FindID(c.ConnectionID); i >= 0 {
					x.Connection = data.Connections[i].Name
				}
			}
			v.Classes = append(v.Classes, x)
		}
	}
	return v
}

// connectorLogo is where the Client fetches a connector's logo, or "" when it has none.
func connectorLogo(registry *connector.Registry, key string) string {
	if mod := registry.Module(key); mod != nil && len(mod.LogoSVG()) > 0 {
		return "/api/connectors/" + url.PathEscape(key) + "/logo.svg"
	}
	return ""
}

// privacyConnections lists the local connections with their connector's name, logo and privacy
// controls.
func privacyConnections(ctx context.Context, data local.Data, registry *connector.Registry, s masking.Settings) []client.PrivacyConnection {
	out := []client.PrivacyConnection{}
	for _, c := range data.Connections {
		pc := client.PrivacyConnection{Name: c.Name, Connector: c.Connector, Controls: []client.PrivacyControl{}}
		var changed []masking.Class
		pc.Preset, pc.Exact, changed = s.PresetOn(c.ID)
		pc.Changed = []string{}
		for _, cl := range changed {
			pc.Changed = append(pc.Changed, string(cl))
		}
		pc.Own = slices.ContainsFunc(s.ClassRules, func(r masking.ClassRule) bool { return r.Conn == c.ID })
		if mod := registry.Module(c.Connector); mod != nil {
			pc.ConnectorName = mod.Name
			pc.Category = mod.Category
			pc.Logo = connectorLogo(registry, c.Connector)
			for _, ctl := range mod.Privacy.Controls {
				pc.Controls = append(pc.Controls, client.PrivacyControl{Key: ctl.Key, Title: mod.T(i18n.From(ctx), ctl.Title), Help: mod.T(i18n.From(ctx), ctl.Help),
					Fields: slices.Clone(ctl.Fields), Rules: slices.Clone(ctl.Rules), Default: ctl.Default})
			}
			pc.Recommended = recommendedView(ctx, data, c, mod)
		}
		pc.People = listsPeople(sampleKind(c, registry.Module(c.Connector)))
		out = append(out, pc)
	}
	return out
}

func (o *nodeOps) Masking(ctx context.Context) (client.MaskingView, error) {
	_, data, err := o.open()
	if err != nil {
		return client.MaskingView{}, err
	}
	inForce, err := ownerLocks(o.locksFile, o.directory, o.getenv)
	if err != nil {
		return client.MaskingView{}, err
	}
	return o.maskingView(ctx, data, inForce.MaskingFloor), nil
}

func (o *nodeOps) SetMasking(ctx context.Context, edit client.MaskingEdit) (client.MaskingView, error) {
	store, data, err := o.open()
	if err != nil {
		return client.MaskingView{}, err
	}
	m, err := maskingFromEdit(data, edit)
	if err != nil {
		return client.MaskingView{}, err
	}
	floor, err := checkMaskingFloor(*m, o.directory, o.locksFile, o.getenv)
	if err != nil {
		return client.MaskingView{}, problem(err)
	}
	if edit.Flows != nil {
		if data, err = flowsFromEdit(data, *edit.Flows); err != nil {
			return client.MaskingView{}, err
		}
	}
	data.Settings.Masking = m
	if err := store.Save(data); err != nil {
		return client.MaskingView{}, err
	}
	return o.maskingView(ctx, data, floor), nil
}

func (o *nodeOps) MaskingEachSystem(ctx context.Context) (client.MaskingView, error) {
	store, data, err := o.open()
	if err != nil {
		return client.MaskingView{}, err
	}
	inForce, registry, err := nodeLocks(o.directory, o.locksFile, o.getenv)
	if err != nil {
		return client.MaskingView{}, err
	}
	if len(data.Connections) == 0 {
		return client.MaskingView{}, client.Problemf(http.StatusConflict, "There are no systems to move the settings onto.")
	}
	if data.Settings.Masking != nil {
		s := masking.From(data.Settings.Masking.Proto(), inForce.MaskingFloor)
		classes := map[string]map[string]masking.Class{}
		for _, c := range data.Connections {
			classes[c.ID] = map[string]masking.Class{}
			for _, row := range agent.Catalogue(i18n.English, o.directory, registry, c.ID, c.Connector, connectionSchema(c), s) {
				classes[c.ID][row.Field] = row.Class.Class
			}
		}
		m := eachSystem(data, func(field, conn string) masking.Class { return classes[conn][field] })
		if _, err := checkMaskingFloor(*m, o.directory, o.locksFile, o.getenv); err != nil {
			return client.MaskingView{}, problem(err)
		}
		data.Settings.Masking = m
		if err := store.Save(data); err != nil {
			return client.MaskingView{}, err
		}
	}
	return o.maskingView(ctx, data, inForce.MaskingFloor), nil
}

// eachSystem moves data's masking settings for every connection onto each connection: a class
// rule, an exception and a class choice become the same one on each connection, and a field the
// owner listed as identifying nobody becomes a choice of organisational on each connection where
// classOf (the field's class on a connection today) says it is organisational. Where the field
// is stricter, nothing is written, so no field is sent more openly. A choice the owner already
// made for a connection is kept.
func eachSystem(data local.Data, classOf func(field, conn string) masking.Class) *local.Masking {
	old := data.Settings.Masking
	if old == nil {
		return nil
	}
	m := &local.Masking{Level: old.Level}
	for _, r := range old.ClassRules {
		if r.ConnectionID != "" {
			m.ClassRules = append(m.ClassRules, r)
		}
	}
	for _, conn := range data.Connections {
		for _, r := range old.ClassRules {
			own := slices.ContainsFunc(m.ClassRules, func(o local.ClassRule) bool { return o.Class == r.Class && o.ConnectionID == conn.ID })
			if r.ConnectionID == "" && !own {
				m.ClassRules = append(m.ClassRules, local.ClassRule{Class: r.Class, ConnectionID: conn.ID, Rule: r.Rule})
			}
		}
	}
	for _, e := range old.Exceptions {
		if e.ConnectionID != "" {
			m.Exceptions = append(m.Exceptions, e)
		}
	}
	for _, c := range old.Classes {
		if c.ConnectionID != "" {
			m.Classes = append(m.Classes, c)
		}
	}
	chosen := func(field, conn string) bool {
		return slices.ContainsFunc(m.Classes, func(c local.ClassChoice) bool { return c.Field == field && c.ConnectionID == conn })
	}
	for _, conn := range data.Connections {
		for _, e := range old.Exceptions {
			if e.ConnectionID != "" {
				continue
			}
			x := local.Exception{Field: e.Field, ConnectionID: conn.ID, Rule: e.Rule}
			if !slices.Contains(m.Exceptions, x) {
				m.Exceptions = append(m.Exceptions, x)
			}
		}
		for _, c := range old.Classes {
			if c.ConnectionID == "" && !chosen(c.Field, conn.ID) {
				m.Classes = append(m.Classes, local.ClassChoice{Field: c.Field, ConnectionID: conn.ID, Class: c.Class})
			}
		}
		for _, f := range old.PlainFields {
			f = strings.ToLower(strings.TrimSpace(f))
			if f != "" && !chosen(f, conn.ID) && classOf(f, conn.ID) == masking.Organisational {
				m.Classes = append(m.Classes, local.ClassChoice{Field: f, ConnectionID: conn.ID,
					Class: string(masking.Organisational)})
			}
		}
	}
	return m
}

// maskingFromEdit checks the Client's masking edit and makes the settings it asks for.
func maskingFromEdit(data local.Data, edit client.MaskingEdit) (*local.Masking, error) {
	if !masking.ValidLevel(edit.Level) {
		return nil, client.Problemf(http.StatusBadRequest, "The level must be %s, %s or %s.",
			masking.Layout, masking.Masked, masking.Real)
	}
	m := &local.Masking{Level: edit.Level}
	for _, f := range edit.Plain {
		if f = strings.ToLower(strings.TrimSpace(f)); f != "" {
			m.PlainFields = append(m.PlainFields, f)
		}
	}
	for _, e := range edit.Exceptions {
		field := strings.ToLower(strings.TrimSpace(e.Field))
		if field == "" {
			return nil, client.Problemf(http.StatusBadRequest, "An exception needs a field.")
		}
		if !masking.ValidRule(e.Rule) {
			return nil, client.Problemf(http.StatusBadRequest, "The rule for %s must be %s.",
				field, strings.Join(masking.Rules, ", "))
		}
		x := local.Exception{Field: field, Rule: e.Rule}
		if e.Connection != "" {
			i := data.Find(e.Connection)
			if i < 0 {
				return nil, client.Problemf(http.StatusBadRequest, "There is no system called %q.", e.Connection)
			}
			x.ConnectionID = data.Connections[i].ID
		}
		m.Exceptions = append(m.Exceptions, x)
	}
	for _, c := range edit.Classes {
		field := strings.ToLower(strings.TrimSpace(c.Field))
		if field == "" {
			return nil, client.Problemf(http.StatusBadRequest, "A kind needs a field.")
		}
		if !masking.ValidClass(c.Class) {
			return nil, client.Problemf(http.StatusBadRequest, "The kind for %s must be credential, personal, identifier, organisational or text.", field)
		}
		x := local.ClassChoice{Field: field, Class: c.Class}
		if c.Connection != "" {
			i := data.Find(c.Connection)
			if i < 0 {
				return nil, client.Problemf(http.StatusBadRequest, "There is no system called %q.", c.Connection)
			}
			x.ConnectionID = data.Connections[i].ID
		}
		m.Classes = slices.DeleteFunc(m.Classes, func(o local.ClassChoice) bool {
			return o.Field == x.Field && o.ConnectionID == x.ConnectionID
		})
		m.Classes = append(m.Classes, x)
	}
	for _, r := range edit.ClassRules {
		if !masking.ValidClassRule(masking.Class(r.Class), r.Rule) {
			return nil, client.Problemf(http.StatusBadRequest, "%s cannot be set to %q.", classWords(r.Class), r.Rule)
		}
		x := local.ClassRule{Class: r.Class, Rule: r.Rule}
		if r.Connection != "" {
			i := data.Find(r.Connection)
			if i < 0 {
				return nil, client.Problemf(http.StatusBadRequest, "There is no system called %q.", r.Connection)
			}
			x.ConnectionID = data.Connections[i].ID
		}
		m.ClassRules = slices.DeleteFunc(m.ClassRules, func(o local.ClassRule) bool {
			return o.Class == x.Class && o.ConnectionID == x.ConnectionID
		})
		m.ClassRules = append(m.ClassRules, x)
	}
	return m, nil
}

// flowsFromEdit returns data with every connection's flows replaced by those of the Client's
// edit, after checking them.
func flowsFromEdit(data local.Data, flows []client.Flow) (local.Data, error) {
	data.Connections = slices.Clone(data.Connections)
	for i := range data.Connections {
		data.Connections[i].Flows = nil
	}
	for _, f := range flows {
		from, to := data.Find(f.From), data.Find(f.To)
		if from < 0 || to < 0 {
			name := f.From
			if from >= 0 {
				name = f.To
			}
			return data, client.Problemf(http.StatusBadRequest, "There is no system called %q.", name)
		}
		if err := data.AllowFlow(data.Connections[from].ID, data.Connections[to].ID, f.Kinds); err != nil {
			return data, client.Problemf(http.StatusBadRequest, "%v", err)
		}
	}
	return data, nil
}

func (o *nodeOps) MCPConfig(ctx context.Context) (client.MCPConfig, error) {
	srv, err := mcpServer(o.directory, o.explicitDir, o.locksFile, "")
	if err != nil {
		return client.MCPConfig{}, err
	}
	env := aitoolsEnv(o.getenv)
	cfg := client.MCPConfig{Instructions: aitools.Guide}
	for _, t := range aitools.Tools() {
		file := t.ProjectFile
		if t.UserFile != nil {
			file = t.UserFile(env)
		}
		v := client.AITool{ID: t.ID, Name: t.Name, How: i18n.Tc(ctx, t.How), File: file,
			Snippet: t.Snippet(srv), Command: t.AddCommand(srv, runtime.GOOS),
			CanWrite: t.UserFile != nil || t.AddArgs(srv) != nil, ProjectFile: t.ProjectFile, ProjectRules: t.RulesFile(),
			Installed: t.Found(env, lookCommand, pathExists), Configured: t.HasServer(env, aitools.Name), Restart: i18n.Tc(ctx, t.Restart)}
		if t.RulesUserFile != nil {
			v.RulesFile = t.RulesUserFile(env)
		}
		cfg.Tools = append(cfg.Tools, v)
	}
	return cfg, nil
}

// pathExists says the file or folder at path exists.
func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (o *nodeOps) OpenAPISummary(ctx context.Context, document []byte) (string, []client.FieldClass, error) {
	text, err := describeOpenAPI(document)
	if err != nil {
		return "", nil, client.Problemf(http.StatusBadRequest, "The document %v", err)
	}
	fields := []client.FieldClass{}
	found := openAPIFields(document)
	for _, f := range slices.Sorted(maps.Keys(found)) {
		fc := found[f]
		fields = append(fields, client.FieldClass{Field: f, Class: fc.Class, Source: fc.Source, Why: fc.Why,
			Kind: fc.Kind, Type: fc.Type, Description: fc.Description})
	}
	return text, fields, nil
}

// Recover hands the kit to the running node through its control socket, as `incentru
// recover` does, and shows the node's answer as it is. The caller wipes kit.
func (o *nodeOps) Recover(ctx context.Context, kit []byte) (string, error) {
	if !enrolled(o.directory) {
		return "", client.Problemf(http.StatusConflict, "This computer is not connected to InCentru Cloud, so it holds no organisation key.")
	}
	keyID, err := control.Recover(filepath.Join(o.directory, control.SocketFile), kit)
	if err != nil {
		return "", client.Problemf(http.StatusConflict, "%v", err)
	}
	return keyID, nil
}

func (o *nodeOps) Join(ctx context.Context, setupKey, name string, tellSystems bool) (client.JoinResult, error) {
	setupKey = strings.TrimSpace(setupKey)
	if setupKey == "" {
		return client.JoinResult{}, client.Problemf(http.StatusBadRequest, "Give the setup key.")
	}
	inForce, err := ownerLocks(o.locksFile, o.directory, o.getenv)
	if err != nil {
		return client.JoinResult{}, err
	}
	store, err := identity.Open(o.directory)
	if err != nil {
		return client.JoinResult{}, err
	}
	state, err := store.Load()
	if err != nil && !errors.Is(err, identity.ErrNone) {
		return client.JoinResult{}, err
	}
	if state.Enrolled() {
		return client.JoinResult{}, client.Problemf(http.StatusConflict, "This computer is in an organisation already.")
	}
	state, _, err = enrolNode(ctx, enrolInput{
		directory: o.directory, keyText: setupKey, name: strings.TrimSpace(name), getenv: o.getenv,
		store: store, state: state, info: agentInfo(), inForce: inForce, log: o.log,
	})
	if err != nil {
		return client.JoinResult{}, client.Problemf(http.StatusBadRequest, "This computer could not join: %v", err)
	}
	r := client.JoinResult{AgentID: state.AgentID, OrgID: state.OrgID, ControlPlane: state.URL,
		Next: i18n.Tc(ctx, "Keep this computer connected: switch on Stay connected below, or run `incentru up`.")}
	if err := saveTellSystems(o.directory, state.OrgID, tellSystems); err != nil {
		r.Next = i18n.Tc(ctx, "This computer joined, but could not save your choice about sharing system names. Check the setting below.")
	}
	if f, err := roster.Load(o.directory); err == nil && f.Pin != "" {
		r.AdminsCode = roster.Code(f.Pin)
	}
	return r, nil
}
