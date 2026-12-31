// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/agent"
	"github.com/InCentru/incentru/internal/connector"
	"github.com/InCentru/incentru/internal/control"
	"github.com/InCentru/incentru/internal/history"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/identity"
	"github.com/InCentru/incentru/internal/index"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/masking"
	agentv2 "github.com/InCentru/incentru/internal/proto/agentv2"
	"github.com/InCentru/incentru/internal/roster"
	"github.com/InCentru/incentru/internal/secrets"
	"github.com/InCentru/incentru/internal/statedir"
	"github.com/InCentru/incentru/internal/update"
	"github.com/InCentru/incentru/internal/version"
)

const defaultStateDir = statedir.System

const stateDirHelp = "incentru's state directory (or set INCENTRU_STATE_DIR; default " + defaultStateDir +
	" for root and the service, otherwise incentru in your own config directory)"

// healthWindow is how old the heartbeat may be for `health` to pass: three times the longest
// status interval.
const healthWindow = 60 * time.Second

func stateDir(fromFlag string, getenv func(string) string) string {
	if asOwner != nil && fromFlag == "" && getenv("INCENTRU_STATE_DIR") == "" {
		return asOwner.dir
	}
	return statedir.Find(fromFlag, getenv)
}

func agentInfo() *agentv2.AgentInfo {
	host, _ := os.Hostname()
	return &agentv2.AgentInfo{Version: version.Version, Os: runtime.GOOS, Arch: runtime.GOARCH, Hostname: host}
}

func runUp(ctx context.Context, args []string, stderr io.Writer, getenv func(string) string) int {
	flags := flag.NewFlagSet("up", flag.ContinueOnError)
	flags.SetOutput(stderr)
	keyText := flags.String("setup-key", "", "the setup key, needed only to enrol (or set INCENTRU_SETUP_KEY)")
	keyFile := flags.String("setup-key-file", "", "a file holding the setup key")
	dir := flags.String("state-dir", "", stateDirHelp)
	name := flags.String("name", "", "the node's name when it enrols (or set INCENTRU_NAME; default: the host name)")
	slots := flags.Int("slots", 0, "the most tasks to run at once (or set INCENTRU_SLOTS; default 8)")
	endpoint := flags.String("stream-endpoint", "", "host:port of InCentru Cloud's node stream, "+
		"replacing the one given at enrolment (or set INCENTRU_STREAM_ENDPOINT)")
	locksFile := flags.String("locks-file", "", "the owner's lock file (or set INCENTRU_LOCKS_FILE; default "+
		locks.DefaultFile+", where a missing file means no locks)")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	log := slog.New(slog.NewTextHandler(stderr, nil))
	fail := func(format string, a ...any) int {
		log.Error(fmt.Sprintf(format, a...))
		return 1
	}

	if *slots == 0 {
		*slots, _ = strconv.Atoi(getenv("INCENTRU_SLOTS"))
	}
	if *slots <= 0 {
		*slots = 8
	}
	directory := stateDir(*dir, getenv)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return fail("the state directory cannot be created: %v", err)
	}
	// A newer release this node staged runs in place of this build; this returns only
	// when this build is the one to run. The owner's pinned version is checked after it, on the
	// build that actually runs.
	launchStaged(*locksFile, directory, update.Enabled(getenv), getenv, log)
	// The owner's locks are checked before anything else, enrolment included: a lock this build
	// cannot apply must stop the agent, never be dropped.
	inForce, err := ownerLocks(*locksFile, directory, getenv)
	if err != nil {
		return fail("%v", err)
	}
	log.Info("locks in force", "locks", inForce.Summary())
	store, err := identity.Open(directory)
	if err != nil {
		return fail("%v", err)
	}
	state, err := store.Load()
	if err != nil && !errors.Is(err, identity.ErrNone) {
		return fail("%v", err)
	}
	info := agentInfo()
	// What the node keeps without a control plane. Enrolling keeps it: none of it is imported
	// until the owner chooses which.
	localStore, err := local.Open(directory)
	if err != nil {
		return fail("%v", err)
	}
	localData, err := localStore.Load()
	if err != nil {
		return fail("%v", err)
	}
	var localKey *secrets.Envelope
	if localStore.HasKey() { // never created here: a node with no local secret needs none
		if localKey, err = localStore.Key(); err != nil {
			return fail("the local key cannot be read: %v", err)
		}
	}
	summarizer, err := localSummarizer(localData, localKey)
	if err != nil {
		return fail("%v", err)
	}
	keepDays, maxMB := historyLimits(localData.Settings.History)
	var runHistory *history.Store
	if keepDays > 0 {
		if runHistory, err = history.Open(filepath.Join(directory, "history"), keepDays, maxMB<<20, log); err != nil {
			return fail("the run history cannot be opened: %v", err)
		}
	}
	log.Info("run history", "summary", historySummary(localData.Settings.History, directory))
	agentConfig := func(registry *connector.Registry, inForce locks.Locks) agent.Config {
		return agent.Config{
			Store: store, State: state, Registry: registry, Slots: *slots, Info: info,
			Log: log, StateDir: directory,
			Secrets:    agent.LocalSecrets(getenv, getenv("INCENTRU_SECRETS_DIR")),
			Locks:      inForce,
			Recorder:   locks.NewRecorder(directory, log),
			Local:      localKey,
			LocalStore: localStore,
			Masking:    localData.Settings.Masking.Proto(),
			Summarizer: summarizer,
			FieldModel: fieldModel(summarizer),
			History:    runHistory,
			Activity: func(e activity.Entry) {
				if err := (&activity.Recorder{Dir: directory}).Record(e); err != nil {
					log.Warn("the activity log cannot be written", "error", err)
				}
			},
		}
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// Scheduled tasks and searches from MCP sessions share the same cache.
	ops := &nodeOps{directory: directory}
	var cache *index.Cache
	if localKey != nil {
		cache = &index.Cache{Store: index.NewStore(directory, localKey)}
		ops.indexCache = cache
	}
	go ops.shareIndex(ctx, log)
	// The app and this process take turns refreshing the index.
	go runIndex(ctx, directory, *locksFile, getenv, log)
	// Tasks scheduled in the Client, and the steps that wait some days, run here too; the Client
	// and this share the work, one at a time.
	if e, err := newTaskEngine(directory, *locksFile, getenv, log, nil, nil, cache, nil); err != nil {
		log.Warn("scheduled tasks cannot run here", "error", err)
	} else {
		go runDue(ctx, e, log)
		go serveRoutines(ctx, directory, *locksFile, getenv, log, e)
	}

	if !state.Enrolled() {
		text, err := setupKeyText(*keyText, *keyFile, getenv)
		if err != nil {
			return fail("%v", err)
		}
		if text == "" {
			log.Warn("not enrolled and no setup key: running on its own, without InCentru Cloud")
			registry, err := nodeRegistry(directory, inForce, log)
			if err != nil {
				return fail("%v", err)
			}
			log.Info("local connections", "count", len(localData.Connections))
			a := agent.New(agentConfig(registry, inForce))
			connector.SetRefusalHook(a.RecordRefusal)
			log.Info("starting on its own", "version", version.Version)
			confirmStandalone(directory, log)
			_ = update.Open(directory).Prune()
			go watchWithdrawn(ctx, directory, getenv, log)
			if err := a.RunStandalone(ctx); err != nil {
				return fail("%v", err)
			}
			log.Info("stopped")
			return 0
		}
		state, inForce, err = enrolNode(ctx, enrolInput{
			directory: directory, keyText: text, name: *name, getenv: getenv, store: store, state: state,
			info: info, inForce: inForce, log: log,
		})
		if err != nil {
			return fail("%v", err)
		}
		if n := len(localData.Connections); n > 0 {
			log.Info(fmt.Sprintf("this node keeps %d local connections (%s); none is imported until "+
				"the owner chooses which", n, strings.Join(localData.Names(), ", ")))
		}
	}
	if ic, err := loadImportContext(directory); err == nil {
		if _, _, undecided := ic.counts(localData); undecided > 0 {
			log.Info(fmt.Sprintf("%d local connections are not chosen yet: choose which to import "+
				"in the Client (run `incentru`) or with `incentru connection import`", undecided))
		}
	}

	// The control plane's agent hostname can change after enrolment; the operator then says where
	// the stream is now, and the agent keeps that from then on.
	if override := streamEndpoint(*endpoint, getenv); override != "" && override != state.StreamEndpoint {
		if err := validEndpoint(override); err != nil {
			return fail("%v", err)
		}
		log.Info("the stream endpoint changes", "from", state.StreamEndpoint, "to", override)
		state.StreamEndpoint = override
		if err := store.Save(state); err != nil {
			return fail("%v", err)
		}
	}

	registry, err := nodeRegistry(directory, inForce, log)
	if err != nil {
		return fail("%v", err)
	}
	admins, err := roster.Load(directory)
	if err != nil {
		return fail("the administrators' keys: %v", err)
	}
	cfg := agentConfig(registry, inForce)
	cfg.Admins = admins
	server := isServer(directory, getenv)
	cfg.Systems = systemsConfig(directory, server, inForce)
	log.Info(systemsNotice(cfg.Systems.Told(localData, state.OrgID), server))
	var restart atomic.Bool
	if update.Enabled(getenv) {
		cfg.Updater = &update.Updater{Store: update.Open(directory), Version: version.Version, Locks: inForce, Log: log}
		cfg.Restart = func() { restart.Store(true); cancel() }
		go confirmAfter(ctx, cfg.Updater, confirmUptime)
	}
	a := agent.New(cfg)
	connector.SetRefusalHook(a.RecordRefusal)
	log.Info("starting", "version", version.Version, "agent_id", state.AgentID, "slots", *slots)
	go warnOldBase(ctx, getenv, log)
	go watchWithdrawn(ctx, directory, getenv, log)
	go control.Serve(ctx, filepath.Join(directory, control.SocketFile), a, log)
	if err := a.Run(ctx); err != nil {
		return fail("%v", err)
	}
	if restart.Load() {
		base, err := update.Base(getenv)
		if err == nil {
			log.Info("restarting into the update", "binary", base)
			err = update.Exec(base, os.Args, os.Environ())
		}
		// The service manager starts the agent again, and the staged release runs then.
		return fail("the node cannot restart itself: %v", err)
	}
	log.Info("stopped")
	return 0
}

// lastWithoutConfirmed is the last release whose commands run the installed build on a node
// even after `incentru up` updated it: AI tools that start it get its masking and connectors.
const lastWithoutConfirmed = "0.3.0"

// warnOldBase says, when this is a staged release and the installed program is a release that
// does not run it for AI tools and commands, that those still get the installed release.
func warnOldBase(ctx context.Context, getenv func(string) string, log *slog.Logger) {
	base := getenv(update.BaseEnv)
	if base == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, base, "version").Output()
	if err != nil {
		return
	}
	if v, old := oldBase(string(out)); old {
		log.Warn(fmt.Sprintf("AI tools and incentru commands on this machine start incentru %s at %s, "+
			"which does not apply what changed in %s; install %s there too", v, base, version.Version, version.Version))
	}
}

// oldBase reads the installed program's `incentru version` and says whether it is a release that
// runs itself for AI tools and commands instead of the release `incentru up` updated to.
func oldBase(out string) (string, bool) {
	f := strings.Fields(out)
	if len(f) < 2 || f[0] != "incentru" || !update.Valid(f[1]) || strings.Contains(f[1], "-") {
		return "", false
	}
	return f[1], !update.Newer(f[1], lastWithoutConfirmed)
}

// confirmUptime is how long a staged release runs before it counts as good even without
// reaching the control plane, so a control plane that is down never rolls a node back.
const confirmUptime = 5 * time.Minute

func confirmAfter(ctx context.Context, u *update.Updater, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		u.Confirm()
	case <-ctx.Done():
	}
}

// launchStaged execs the release this node staged when it should run instead of this build. It
// returns when this build is the one to run, including when the staged one cannot start, which
// it then marks bad.
// enabled says whether this machine runs staged releases at all. Root runs none from another
// user's directory: a staged release is compared with the manifest beside it, and that user can
// write both.
func launchStaged(locksFile, directory string, enabled bool, getenv func(string) string, log *slog.Logger) {
	if asOwner != nil || othersFolder(directory) {
		return
	}
	l, err := mergedLocks(locksFile, directory, getenv)
	if err != nil {
		return // ownerLocks reports it next
	}
	self, err := os.Executable()
	if err != nil {
		return
	}
	path, err := update.Decide(update.Launch{StateDir: directory, Self: self, Version: version.Version,
		Pin: l.PinnedVersion, Enabled: enabled})
	if err != nil {
		log.Warn("the staged release cannot be chosen; running the installed build", "problem", err)
		return
	}
	if path == "" {
		return
	}
	staged := filepath.Base(filepath.Dir(path))
	log.Info("running the staged release", "version", staged, "installed", version.Version)
	err = update.Exec(path, os.Args, update.ExecEnv(os.Environ(), self))
	log.Warn("the staged release cannot start; running the installed build", "version", staged, "problem", err)
	_ = update.Open(directory).MarkBad(staged, version.Version, agentv2.UpdateReport_OUTCOME_FAILED,
		fmt.Sprintf("version %s cannot start: %v", staged, err))
}

// nodeRegistry applies the locks in force (the control plane can tighten them but never loosen
// them) and returns the connectors they leave.
func nodeRegistry(directory string, inForce locks.Locks, log *slog.Logger) (*connector.Registry, error) {
	connector.SetPublicEgressOnly(inForce.Egress.PublicOnly)
	if err := connector.SetEgressAllow(inForce.Egress.Allow); err != nil {
		return nil, err
	}
	registry := knownConnectors(directory, log)
	if inForce.Connectors != nil {
		registry = registry.Only(*inForce.Connectors)
	}
	if err := locks.SaveInForce(directory, inForce); err != nil && log != nil {
		log.Warn("the locks in force cannot be written for status", "problem", err)
	}
	return registry, nil
}

// nodeLocks applies, for a command that runs connectors on this node, the locks `up` applies:
// the owner's, and those setup keys and the control plane added.
func nodeLocks(directory, locksFile string, getenv func(string) string) (locks.Locks, *connector.Registry, error) {
	inForce, err := ownerLocks(locksFile, directory, getenv)
	if err != nil {
		return locks.Locks{}, nil, err
	}
	registry, err := nodeRegistry(directory, inForce, nil)
	return inForce, registry, err
}

// ownerLocks merges the lock file, the environment and the locks setup keys added, and checks
// that this build may run under them.
func ownerLocks(fromFlag, directory string, getenv func(string) string) (locks.Locks, error) {
	l, err := mergedLocks(fromFlag, directory, getenv)
	if err != nil {
		return locks.Locks{}, err
	}
	if pin, have := l.PinnedVersion, strings.TrimPrefix(version.Version, "v"); pin != "" && pin != have {
		return locks.Locks{}, fmt.Errorf("this node's owner pinned version %s; this build is %s", pin, have)
	}
	return l, nil
}

// lockFile is the machine's lock file: the one named by flag or INCENTRU_LOCKS_FILE, which must
// exist, or the default one.
func lockFile(fromFlag string, getenv func(string) string) (path string, required bool) {
	path, required = fromFlag, fromFlag != ""
	if path == "" {
		path = getenv("INCENTRU_LOCKS_FILE")
		required = path != ""
	}
	if path == "" {
		path = locks.DefaultFile
	}
	return path, required
}

// mergedLocks merges the lock file, the environment, the locks setup keys added and the user's
// own locks.
func mergedLocks(fromFlag, directory string, getenv func(string) string) (locks.Locks, error) {
	path, required := lockFile(fromFlag, getenv)
	fromFile, err := locks.LoadNamed(path, required)
	if err != nil {
		return locks.Locks{}, err
	}
	fromEnv, err := locks.FromEnv(getenv)
	if err != nil {
		return locks.Locks{}, err
	}
	added, err := locks.LoadAdded(directory)
	if err != nil {
		return locks.Locks{}, err
	}
	mine, err := locks.LoadUser(directory)
	if err != nil {
		return locks.Locks{}, err
	}
	return fromFile.Merge(fromEnv).Merge(added).Merge(mine), nil
}

func runHealth(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	flags := flag.NewFlagSet("health", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dir := flags.String("state-dir", "", stateDirHelp)
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	path := filepath.Join(stateDir(*dir, getenv), agent.HealthFile)
	info, err := os.Stat(path)
	if err != nil {
		fmt.Fprintln(stdout, "unhealthy: the node has not reached InCentru Cloud")
		return 1
	}
	standalone := isStandaloneBeat(path)
	if age := time.Since(info.ModTime()); age > healthWindow {
		if standalone {
			fmt.Fprintf(stdout, "unhealthy: the node, running on its own, last wrote its heartbeat %s ago\n", age.Round(time.Second))
		} else {
			fmt.Fprintf(stdout, "unhealthy: last heard from InCentru Cloud %s ago\n", age.Round(time.Second))
		}
		return 1
	}
	if standalone {
		fmt.Fprintln(stdout, "healthy (on its own)")
		return 0
	}
	fmt.Fprintln(stdout, "healthy")
	return 0
}

// isStandaloneBeat reports whether the heartbeat at path was written by a standalone node.
func isStandaloneBeat(path string) bool {
	raw, err := os.ReadFile(path)
	return err == nil && strings.HasPrefix(string(raw), agent.StandalonePrefix)
}

func runStatus(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	flags := flag.NewFlagSet("status", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dir := flags.String("state-dir", "", stateDirHelp)
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	directory := stateDir(*dir, getenv)
	store, err := identity.Open(directory)
	if err != nil {
		fmt.Fprintf(stderr, "incentru: %v\n", err)
		return 1
	}
	state, err := store.Load()
	localData, haveLocal := loadLocal(directory)
	if errors.Is(err, identity.ErrNone) || (err == nil && !state.Enrolled()) {
		if !haveLocal && !isStandaloneBeat(filepath.Join(directory, agent.HealthFile)) {
			fmt.Fprintln(stdout, "not enrolled")
			return 1
		}
		fmt.Fprintf(stdout, "on its own (not enrolled)\nlocal:          %s\nmasking:        %s\n",
			connections(len(localData.Connections)), maskingSummary(localData.Settings.Masking))
		if l, err := locks.Load(filepath.Join(directory, locks.InForceFile), false); err == nil {
			fmt.Fprintf(stdout, "locks:          %s\n", l.Summary())
		}
		if info, err := os.Stat(filepath.Join(directory, agent.HealthFile)); err == nil {
			fmt.Fprintf(stdout, "heartbeat:      %s ago\n", time.Since(info.ModTime()).Round(time.Second))
		} else {
			fmt.Fprintln(stdout, "heartbeat:      never")
		}
		printDoing(directory, getenv, stdout)
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "incentru: %v\n", err)
		return 1
	}
	_, notAfter, _ := state.Validity()
	fmt.Fprintf(stdout, "node:           %s (%s)\norg:            %s\nInCentru Cloud: %s\nstream:         %s\ncertificate:    valid until %s\n",
		state.Name, state.AgentID, state.OrgID, state.URL, state.StreamEndpoint, notAfter.UTC().Format(time.RFC3339))
	if len(state.Tags) > 0 {
		fmt.Fprintf(stdout, "tags:           %s\n", strings.Join(state.Tags, ", "))
	}
	importDefault := "off"
	if state.ImportDefault {
		importDefault = "on"
	}
	fmt.Fprintf(stdout, "import default: %s\n", importDefault)
	if n := len(localData.Connections); n > 0 {
		line := connections(n) + ", not imported"
		if ic, err := loadImportContext(directory); err == nil {
			imported, pending, undecided := ic.counts(localData)
			line = fmt.Sprintf("%s (%d imported, %d pending, %d not chosen)", connections(n),
				imported, pending, undecided)
		}
		fmt.Fprintf(stdout, "local:          %s\n", line)
	}
	if l, err := locks.Load(filepath.Join(directory, locks.InForceFile), false); err == nil {
		fmt.Fprintf(stdout, "locks:          %s\n", l.Summary())
	}
	fmt.Fprintf(stdout, "administrators: %s\n", adminsSummary(i18n.English, directory))
	fmt.Fprintf(stdout, "update:         %s\n", updateSummary(i18n.English, directory, getenv))
	if info, err := os.Stat(filepath.Join(directory, agent.HealthFile)); err == nil {
		fmt.Fprintf(stdout, "last contact:   %s ago\n", time.Since(info.ModTime()).Round(time.Second))
	} else {
		fmt.Fprintln(stdout, "last contact:   never")
	}
	printDoing(directory, getenv, stdout)
	return 0
}

// loadLocal reads the node's local data; have is false when it has none, or it cannot be read.
func loadLocal(directory string) (data local.Data, have bool) {
	if _, err := os.Stat(filepath.Join(directory, local.DataFile)); err != nil {
		return local.Data{}, false
	}
	s, err := local.Open(directory)
	if err != nil {
		return local.Data{}, false
	}
	data, err = s.Load()
	return data, err == nil
}

// connections counts local connections in words.
func connections(n int) string {
	if n == 1 {
		return "1 connection"
	}
	return strconv.Itoa(n) + " connections"
}

// maskingSummary says what the AI sees under a node's own settings, and their masking level.
func maskingSummary(m *local.Masking) string {
	return privacySummary(localSettings(m), "") + " (" + maskingLevel(m) + ")"
}

// maskingLevel names the masking level of a node's settings.
func maskingLevel(m *local.Masking) string {
	if m == nil {
		return masking.Masked + ", default"
	}
	return m.Level
}

// historyLimits is how many days and megabytes of run history a node's settings give.
func historyLimits(h *local.History) (keepDays int, maxMB int64) {
	keepDays, maxMB = history.DefaultKeepDays, history.DefaultMaxBytes>>20
	if h != nil && h.KeepDays != nil {
		keepDays = *h.KeepDays
	}
	if h != nil && h.MaxMB != nil {
		maxMB = *h.MaxMB
	}
	return keepDays, maxMB
}

// historySummary names what a node's settings keep of its run history.
func historySummary(h *local.History, directory string) string {
	keepDays, maxMB := historyLimits(h)
	if keepDays == 0 {
		return "off"
	}
	return fmt.Sprintf("kept %d days, at most %d MB, in %s", keepDays, maxMB, filepath.Join(directory, "history"))
}

// streamEndpoint is the stream endpoint the operator gives, by flag or environment, if any, as
// host:port. A bare host (the control plane's agent hostname setting) means port 443.
func streamEndpoint(flagValue string, getenv func(string) string) string {
	value := strings.TrimSpace(flagValue)
	if value == "" {
		value = strings.TrimSpace(getenv("INCENTRU_STREAM_ENDPOINT"))
	}
	value = strings.TrimSuffix(strings.TrimPrefix(value, "https://"), "/")
	if value != "" && !strings.Contains(value, ":") {
		value += ":443"
	}
	return value
}

// validEndpoint accepts host:port, the form an enrolment answer gives.
func validEndpoint(endpoint string) error {
	host, port, err := net.SplitHostPort(endpoint)
	if err != nil || host == "" || port == "" {
		return fmt.Errorf("the stream endpoint %q is not host:port", endpoint)
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("the stream endpoint %q has no usable port", endpoint)
	}
	return nil
}

// adminsSummary says which administrators' keys the node trusts, with the code its owner compares
// with an administrator's.
func adminsSummary(lang, directory string) string {
	f, err := roster.Load(directory)
	switch {
	case err != nil:
		return err.Error()
	case f.Pin == "":
		return i18n.T(lang, "not pinned (this node encrypts for no member device; pin it with incentru trust <fingerprint>)")
	case f.Head == nil:
		return i18n.T(lang, "pinned to %s, not received yet", f.Pin)
	}
	return i18n.T(lang, "code %s, version %d (fingerprint %s)", roster.Code(f.Head.Fingerprint()), f.Head.Seq, f.Head.Fingerprint())
}

// updateSummary says which build runs and what the last update did.
func updateSummary(lang, directory string, getenv func(string) string) string {
	if !update.Enabled(getenv) {
		return i18n.T(lang, "self-update is off on this machine")
	}
	st, err := update.Open(directory).Load()
	if err != nil {
		return err.Error()
	}
	installed := i18n.T(lang, "the installed build %s runs", version.Version)
	line := installed
	pin := ""
	if l, err := mergedLocks("", directory, getenv); err == nil {
		pin = l.PinnedVersion
	}
	switch base := getenv(update.BaseEnv); {
	case pin != "" && pin != st.Current:
		// The owner pinned another version, so the installed build runs, not the staged one.
	case base != "" && st.Current == version.Version:
		line = i18n.T(lang, "release %s runs from the state directory (installed program %s)", st.Current, base)
	case update.Newer(st.Current, version.Version):
		line = i18n.T(lang, "release %s runs (installed build %s)", st.Current, version.Version)
	}
	if line != installed && !st.Confirmed {
		line = i18n.T(lang, "%s, not confirmed yet", line)
	}
	if r := st.Report; r != nil {
		outcome := strings.ToLower(strings.TrimPrefix(r.Outcome.String(), "OUTCOME_"))
		line = i18n.T(lang, "%s; last update %s → %s %s %s ago", line, r.From, r.To, strings.ReplaceAll(outcome, "_", " "),
			time.Since(time.UnixMilli(int64(r.AtUnixMs))).Round(time.Second))
		if r.Message != "" {
			line += ": " + r.Message
		}
	}
	return line
}
