// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"cmp"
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
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/named"
	"github.com/InCentru/incentru/internal/pairing"
	"github.com/InCentru/incentru/internal/service"
	"github.com/InCentru/incentru/internal/update"
	"github.com/InCentru/incentru/internal/version"
)

const serverUsage = `Usage: incentru server <command> [options]

Run incentru as a service on a server, so routines run day and night and a team shares one
incentru.

  install     Install and start the service (needs an administrator)
  status      Say whether the service runs, and what it looks after
  logs        Show the service's latest messages; -f keeps showing new ones
  pair        Show a one-time code that connects the incentru app on your computer;
              --approve-only lets that app only see and decide changes
  apps        List the apps paired with this server, with their rights
  rights      Change what an app may do: rights NAME approve, or rights NAME full
  unpair      Disconnect an app: unpair NAME
  relay       Let paired apps reach this server from anywhere: relay KEY, or relay off
  uninstall   Stop and remove the service (keeps its systems and settings unless --purge)
  run         Run the service in this terminal; the service manager runs this
`

// runServer is `incentru server`.
func runServer(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, serverUsage)
		return 2
	}
	switch args[0] {
	case "install":
		return serverInstall(args[1:], stdout, stderr, getenv)
	case "uninstall":
		return serverUninstall(args[1:], stdout, stderr)
	case "run":
		return serverRun(ctx, args[1:], stdout, stderr, getenv)
	case "status":
		return serverStatus(ctx, args[1:], stdout, stderr, getenv)
	case "logs":
		return serverLogs(ctx, args[1:], stdout, stderr)
	case "pair":
		return serverPair(ctx, args[1:], stdout, stderr)
	case "apps":
		return serverApps(ctx, args[1:], stdout, stderr)
	case "unpair":
		return serverUnpair(ctx, args[1:], stdout, stderr)
	case "rights":
		return serverRights(ctx, args[1:], stdout, stderr)
	case "relay":
		return serverRelay(ctx, args[1:], stdout, stderr)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, serverUsage)
		return 0
	default:
		fmt.Fprintf(stderr, "incentru: unknown server command %q\n\n%s", args[0], serverUsage)
		return 2
	}
}

// serviceSystem is this machine's service manager, its commands' messages going to stderr.
func serviceSystem(stderr io.Writer) service.System {
	return service.System{
		Run: func(name string, args ...string) error {
			cmd := exec.Command(name, args...)
			cmd.Stdout, cmd.Stderr = io.Discard, stderr
			return cmd.Run()
		},
		Check: func(name string, args ...string) error {
			cmd := exec.Command(name, args...)
			cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
			return cmd.Run()
		},
		Output: func(name string, args ...string) (string, error) {
			out, err := exec.Command(name, args...).Output()
			return string(out), err
		},
	}
}

// installedServerDir is the state directory of the incentru service installed on this machine,
// when there is one and this process may change it (as an administrator). In a container it is
// the state folder of the server the container runs.
func installedServerDir() (string, bool) {
	if runsInContainer() {
		return stateDir("", os.Getenv), true
	}
	if !isAdmin() {
		return "", false
	}
	st, err := service.Status(serviceSystem(io.Discard))
	if err != nil || !st.Installed {
		return "", false
	}
	return st.StateDir, true
}

func parseFlags(flags *flag.FlagSet, args []string) (int, bool) {
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0, false
		}
		return 2, false
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(flags.Output(), "incentru: %s takes options only, not %q\n", flags.Name(), flags.Arg(0))
		return 2, false
	}
	return 0, true
}

// The service starts the installed program, even when a staged update runs.
func installedBinary(getenv func(string) string) (string, error) {
	binary, err := update.Base(getenv)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(binary)
}

func serverInstall(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	flags := flag.NewFlagSet("server install", flag.ContinueOnError)
	flags.SetOutput(stderr)
	keyText := flags.String("setup-key", "", "join InCentru Cloud with this setup key (or set INCENTRU_SETUP_KEY)")
	keyFile := flags.String("setup-key-file", "", "a file holding the setup key")
	name := flags.String("name", "", "the server's name (default: the host name)")
	locksFile := flags.String("locks-file", "", "a lock file to install for the service (or set INCENTRU_LOCKS to its JSON); "+
		"without one an existing lock file is kept")
	listen := flags.String("listen", "", fmt.Sprintf("the address and port apps pair and connect on (default :%d)", pairing.DefaultPort))
	noDiscovery := flags.Bool("no-discovery", false, "don't let apps on the local network find this server; they type its address instead")
	userName := flags.String("user", "", "macOS: the user the service runs as (default: the user who ran sudo)")
	if code, ok := parseFlags(flags, args); !ok {
		return code
	}
	if runsInContainer() {
		return complain(stderr, 2, "incentru already runs as a server in this container")
	}
	binary, err := installedBinary(getenv)
	if err != nil {
		return complain(stderr, 1, "cannot find this binary's path: %v", err)
	}
	if !serviceBinary(binary) {
		return complain(stderr, 2, "the service needs a copy of incentru installed by root for the whole machine. Run these commands:\n%s", asAdmin("incentru server install"))
	}
	if !isAdmin() {
		return complain(stderr, 2, "run '%s' %s", asAdmin("incentru server install"), adminHow)
	}
	key, err := setupKeyText(*keyText, *keyFile, getenv)
	if err != nil {
		return complain(stderr, 2, "%v", err)
	}
	lockText, err := installLocks(*locksFile, getenv)
	if err != nil {
		return complain(stderr, 2, "%v", err)
	}
	serverName := *name
	if serverName == "" {
		serverName = getenv("INCENTRU_NAME")
	}
	account := *userName
	if account == "" {
		account = getenv("SUDO_USER")
	}
	var env map[string]string
	if *listen != "" {
		if _, _, err := net.SplitHostPort(*listen); err != nil {
			return complain(stderr, 2, "--listen takes an address and port, such as :%d or 192.168.1.20:%d", pairing.DefaultPort, pairing.DefaultPort)
		}
		env = map[string]string{"INCENTRU_PAIR_LISTEN": *listen}
	}
	if *noDiscovery {
		if env == nil {
			env = map[string]string{}
		}
		env["INCENTRU_PAIR_DISCOVERY"] = "off"
	}
	res, err := service.Install(serviceSystem(stderr), service.Options{
		Binary: binary, SetupKey: key, Name: serverName, Locks: lockText, User: account, Env: env})
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	for _, path := range res.Left {
		fmt.Fprintf(stderr, "incentru: %s is not given to the service's user: it has a second name, which can be outside the folder\n", path)
	}
	switch {
	case !res.Started:
		fmt.Fprint(stdout, notStarted)
	case res.Mode == service.Cloud:
		fmt.Fprintln(stdout, "incentru runs as a service on this machine, as a node of InCentru Cloud.")
		fmt.Fprintln(stdout, "  "+asAdmin("incentru server status"))
		fmt.Fprintln(stdout, "By default the service sends system names, integration details and paired app names and key fingerprints to the organisation.")
		fmt.Fprintln(stdout, "  "+asAdmin("incentru settings organisation-systems off"))
	default:
		fmt.Fprint(stdout, serverStarted)
	}
	return 0
}

// serverStarted is what `server install` prints once a server runs on its own.
var serverStarted = `incentru runs as a service on this machine. It runs your routines day and night,
with no account.

  ` + asAdmin("incentru server pair") + `       connect the incentru app on your computer to it
  ` + asAdmin("incentru server status") + `     what it looks after, and whether it runs
  ` + asAdmin("incentru apply -f FILE") + `     add systems and routines from a file

The app reaches it on port ` + strconv.Itoa(pairing.DefaultPort) + `: let devices on your network through any firewall.
`

// notStarted is what `server install` prints for a node of InCentru Cloud that has nothing to
// enrol with yet.
var notStarted = `incentru is installed as a service for InCentru Cloud, but not started: it needs a
setup key. Run '` + asAdmin("incentru server install --setup-key <key>") + `', or put
INCENTRU_SETUP_KEY=<key> in ` + service.EnvPath + ` and run 'systemctl enable --now incentru'.
To run on its own instead, with no account: '` + asAdmin("incentru server uninstall --purge") + `',
then '` + asAdmin("incentru server install") + `'.
`

func serverUninstall(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("server uninstall", flag.ContinueOnError)
	flags.SetOutput(stderr)
	purge := flags.Bool("purge", false, "also delete the service's systems, settings and identity")
	if code, ok := parseFlags(flags, args); !ok {
		return code
	}
	if runsInContainer() {
		return complain(stderr, 2, "incentru runs in a container: remove the container to remove it")
	}
	if !isAdmin() {
		return complain(stderr, 2, "run 'server uninstall' %s", adminHow)
	}
	if err := service.Uninstall(serviceSystem(stderr), *purge); err != nil {
		return complain(stderr, 1, "%v", err)
	}
	_ = os.RemoveAll(rootReleases)
	fmt.Fprintln(stdout, "The incentru service is removed.")
	return 0
}

// serverRun runs the service: on its own it serves the Client headless, with the index, tasks
// and routines; with a setup key or an identity it runs as a node of InCentru Cloud.
func serverRun(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	l := newLocalFlags("server run", stderr)
	positional, code, ok := l.parse(args)
	if !ok {
		return code
	}
	if len(positional) > 0 {
		return complain(stderr, 2, "server run takes options only, not %q", positional[0])
	}
	dir := stateDir(*l.dir, getenv)
	if inContainer(getenv) {
		if err := prepareContainer(dir, getenv); err != nil {
			return complain(stderr, 1, "%v", err)
		}
	}
	getenv = withSettings(dir, getenv)
	if getenv("INCENTRU_SETUP_KEY") == "" && !enrolled(dir) && !inContainer(getenv) {
		// A newer release `incentru update` staged runs in place of the installed program. A node
		// of InCentru Cloud chooses its own in runUp, and a container runs its image's.
		launchStaged(*l.locksFile, dir, update.StandaloneEnabled(getenv), getenv, slog.New(slog.NewTextHandler(stderr, nil)))
	}
	serve := func(ctx context.Context, stdout, stderr io.Writer) int {
		if getenv("INCENTRU_SETUP_KEY") != "" || enrolled(dir) {
			upArgs := []string{"--state-dir", dir}
			if *l.locksFile != "" {
				upArgs = append(upArgs, "--locks-file", *l.locksFile)
			}
			nodeCtx, stop := context.WithCancel(ctx)
			done := make(chan struct{})
			go func() {
				defer close(done)
				serveClient(nodeCtx, clientRun{dir: dir, locksFile: *l.locksFile, explicitDir: true, port: client.DefaultPort, background: true, noBrowser: true, headless: true, besideNode: true}, stdout, stderr, getenv)
			}()
			code := runUp(nodeCtx, upArgs, stderr, getenv)
			stop()
			<-done
			return code
		}
		return serveClient(ctx, clientRun{
			dir: dir, locksFile: *l.locksFile, explicitDir: true, port: client.DefaultPort,
			background: true, noBrowser: true, headless: true,
		}, stdout, stderr, getenv)
	}
	if code, ok := runWindowsService(serve, service.WindowsLogFile()); ok {
		return code
	}
	return serve(ctx, stdout, stderr)
}

// withSettings adds the settings file a service on macOS and Windows keeps in dir to getenv;
// what the environment sets comes first.
func withSettings(dir string, getenv func(string) string) func(string) string {
	settings, err := service.ReadSettings(dir)
	if err != nil || len(settings) == 0 {
		return getenv
	}
	return func(k string) string {
		if v := getenv(k); v != "" {
			return v
		}
		return settings[k]
	}
}

// Indent both commands when the installer must run first.
func installInstructions() string {
	return strings.ReplaceAll(asAdmin("incentru server install"), "\n", "\n  ")
}

func serverStatus(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	flags := flag.NewFlagSet("server status", flag.ContinueOnError)
	flags.SetOutput(stderr)
	if code, ok := parseFlags(flags, args); !ok {
		return code
	}
	if runsInContainer() {
		return containerStatus(ctx, stdout)
	}
	sys := serviceSystem(io.Discard)
	st, err := service.Status(sys)
	if errors.Is(err, service.ErrUnsupported) {
		return complain(stderr, 2, "%v", err)
	}
	if !st.Installed {
		fmt.Fprintln(stdout, i18n.T(i18n.System(), "incentru is not installed as a service on this machine."))
		fmt.Fprintln(stdout, "  "+installInstructions())
		return 3
	}
	if st.RunningUnknown && asOwner != nil {
		// Root can reach systemd without the message bus, which this process needs.
		if running, err := named.Ask(runningAction); err == nil {
			st.Running, st.RunningUnknown = running, false
		}
	}
	cloud := service.InstalledMode(sys) == service.Cloud || enrolled(st.StateDir)
	return printServiceStatus(ctx, st, cloud, stdout, getenv)
}

// runningAction is what `server status` may ask root's process: whether the service runs.
const runningAction = "running"

// serviceRunning answers runningAction with root's rights.
func serviceRunning() (bool, error) {
	st, err := service.Status(serviceSystem(io.Discard))
	if err == nil && st.RunningUnknown {
		err = errors.New("systemd does not answer")
	}
	return st.Running, err
}

func printServiceStatus(ctx context.Context, st service.State, cloud bool, stdout io.Writer, getenv func(string) string) int {
	lang := i18n.System()
	var runs string
	if st.Running || st.RunningUnknown {
		runs = runningVersion(ctx, st.StateDir)
	}
	if runs != "" {
		// The server itself answers, whatever systemd says.
		st.Running, st.RunningUnknown = true, false
	}
	mode := i18n.T(lang, "on its own, with no account")
	if cloud {
		mode = i18n.T(lang, "as a node of InCentru Cloud")
	}
	switch {
	case st.RunningUnknown:
		fmt.Fprintln(stdout, i18n.T(lang, "incentru is installed as a service on this machine, %s. Could not ask systemd whether it is running.", mode))
	case st.Running:
		fmt.Fprintln(stdout, i18n.T(lang, "incentru runs as a service on this machine, %s.", mode))
	default:
		fmt.Fprintln(stdout, i18n.T(lang, "incentru is installed as a service on this machine, %s, but it is not running.", mode))
		fmt.Fprintln(stdout, "  "+asAdmin("incentru server logs")+"   "+i18n.T(lang, "to see why"))
	}
	var rows statusRows
	if runs != "" {
		rows.add(i18n.T(lang, "Version:"), runs)
		if update.Newer(version.Version, runs) {
			rows.add("", i18n.T(lang, "%s is installed, and runs once the service starts again", version.Version))
		}
	} else if staged := stagedVersion("", st.StateDir, getenv); staged != "" {
		rows.add(i18n.T(lang, "Downloaded version:"), staged)
	} else {
		rows.add(i18n.T(lang, "Installed program:"), version.Version)
	}
	rows.add(i18n.T(lang, "State folder:"), st.StateDir)
	if store, err := local.Open(st.StateDir); err == nil {
		if data, err := store.Load(); err == nil {
			rows.add(i18n.T(lang, "Systems:"), strconv.Itoa(len(data.Connections)))
		}
	}
	var stateErr error
	if st.Running || st.RunningUnknown {
		stateErr = rows.addServerState(ctx, lang, st.StateDir)
	}
	rows.print(stdout)
	if stateErr != nil && !isAdmin() {
		fmt.Fprintln(stdout, "  "+i18n.T(lang, seeAsAdmin))
	}
	switch {
	case st.Running:
		return 0
	case st.RunningUnknown:
		return 4
	}
	return 3
}

// statusRows are the labelled lines of `server status`.
type statusRows [][2]string

func (r *statusRows) add(label, value string) { *r = append(*r, [2]string{label, value}) }

// print writes the rows with their values in one column.
func (r statusRows) print(w io.Writer) {
	width := 0
	for _, row := range r {
		width = max(width, utf8.RuneCountInString(row[0]))
	}
	for _, row := range r {
		fmt.Fprintf(w, "  %-*s %s\n", width, row[0], row[1])
	}
}

// runningVersion is the version of the server that runs on dir, or "" when none answers.
func runningVersion(ctx context.Context, dir string) string {
	var app client.AppState
	if err := clientRequest(ctx, dir, "GET", "/api/app", &app); err != nil {
		return ""
	}
	return app.Version
}

// containerStatus is serverStatus in a container, where no service manager is asked.
func containerStatus(ctx context.Context, stdout io.Writer) int {
	dir, lang := stateDir("", os.Getenv), i18n.System()
	if enrolled(dir) {
		fmt.Fprintln(stdout, i18n.T(lang, "incentru runs in this container as a node of InCentru Cloud. 'incentru status' says more."))
		return 0
	}
	fmt.Fprintln(stdout, i18n.T(lang, "incentru runs in this container, on its own, with no account."))
	var rows statusRows
	rows.add(i18n.T(lang, "Version:"), version.Version)
	rows.add(i18n.T(lang, "State folder:"), dir)
	err := rows.addServerState(ctx, lang, dir)
	rows.print(stdout)
	if err != nil {
		fmt.Fprintln(stdout, "  "+i18n.T(lang, "The server does not answer (%v): see the container's log.", err))
		return 3
	}
	return 0
}

// addServerState adds what the server that runs on dir says of itself.
func (r *statusRows) addServerState(ctx context.Context, lang, dir string) error {
	var app client.AppState
	if err := clientRequest(ctx, dir, "GET", "/api/app", &app); err != nil {
		return err
	}
	waiting := i18n.T(lang, "nothing needs you")
	if n := app.Needs.Count; n > 0 {
		waiting = i18n.N(lang, n, "%d thing needs you", "%d things need you", n)
	}
	r.add(i18n.T(lang, "Waiting:"), waiting)
	var rs client.ServerRoutines
	if err := clientRequest(ctx, dir, "GET", "/api/server/routines", &rs); err == nil {
		if line := routinesLine(lang, rs); line != "" {
			r.add(i18n.T(lang, "Routines:"), line)
		}
	}
	apps, err := pairedApps(ctx, dir)
	if err != nil {
		return nil // the rest is about the apps
	}
	listen := cmp.Or(withSettings(dir, os.Getenv)("INCENTRU_PAIR_LISTEN"), envFileValue("INCENTRU_PAIR_LISTEN"),
		":"+strconv.Itoa(pairing.DefaultPort))
	r.add(i18n.T(lang, "Apps:"), i18n.T(lang, "%d paired, connecting on %s", len(apps), listen))
	nearby := i18n.T(lang, "type this server's address")
	if discoveryOn(dir) && !runsInContainer() {
		nearby = i18n.T(lang, "find this server on the local network")
	}
	r.add(i18n.T(lang, "Nearby apps:"), nearby)
	var rv client.RelayView
	if err := clientRequest(ctx, dir, "GET", "/api/server/relay", &rv); err == nil {
		r.add(i18n.T(lang, "Relay:"), relayLine(lang, rv))
	}
	return nil
}

func serverLogs(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("server logs", flag.ContinueOnError)
	flags.SetOutput(stderr)
	lines := flags.Int("n", 200, "how many of the latest lines to show")
	follow := flags.Bool("f", false, "keep showing new lines until Ctrl-C")
	if code, ok := parseFlags(flags, args); !ok {
		return code
	}
	if *lines < 1 {
		return complain(stderr, 2, "-n must be at least 1")
	}
	if runsInContainer() {
		return complain(stderr, 2, "incentru runs in a container: its messages are in the container's log")
	}
	st, err := service.Status(serviceSystem(io.Discard))
	if err != nil {
		return complain(stderr, 2, "%v", err)
	}
	if st.LogFile == "" {
		cmdArgs := []string{"-u", "incentru", "-n", fmt.Sprint(*lines), "--no-pager"}
		if *follow {
			cmdArgs = append(cmdArgs, "-f")
		}
		cmd := exec.CommandContext(ctx, "journalctl", cmdArgs...)
		cmd.Stdout, cmd.Stderr = stdout, stderr
		if err := cmd.Run(); err != nil && ctx.Err() == nil {
			return complain(stderr, 1, "journalctl: %v", err)
		}
		return 0
	}
	if err := tailFile(ctx, st.LogFile, *lines, *follow, stdout); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			fmt.Fprintln(stdout, "The service has written nothing yet.")
			return 0
		}
		return complain(stderr, 1, "%v", err)
	}
	return 0
}

// tailFile writes the last n lines of path, then, when follow is set, what is added to it until
// ctx is done.
func tailFile(ctx context.Context, path string, n int, follow bool, w io.Writer) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var last []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		last = append(last, sc.Text())
		if len(last) > n {
			last = last[1:]
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	if len(last) > 0 {
		fmt.Fprintln(w, strings.Join(last, "\n"))
	}
	if !follow {
		return nil
	}
	buf := make([]byte, 32<<10)
	for {
		k, err := f.Read(buf)
		if k > 0 {
			if _, err := w.Write(buf[:k]); err != nil {
				return err
			}
			continue
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Second):
		}
	}
}

// serverInstalledHere reports whether incentru is installed as a service on this machine.
func serverInstalledHere() bool {
	st, err := service.Status(serviceSystem(io.Discard))
	return err == nil && st.Installed
}

// envFileValue is a setting from the service's environment file on Linux, or "".
func envFileValue(key string) string {
	b, err := named.ReadFile(service.EnvPath)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), key+"="); ok {
			return v
		}
	}
	return ""
}

// discoveryOn reports whether the installed server lets apps on the local network find it:
// not when that is turned off, nor when it listens for apps on a loopback address only.
func discoveryOn(stateDir string) bool {
	get := func(k string) string { return cmp.Or(withSettings(stateDir, os.Getenv)(k), envFileValue(k)) }
	if get("INCENTRU_PAIR_DISCOVERY") == "off" {
		return false
	}
	host, _, err := net.SplitHostPort(get("INCENTRU_PAIR_LISTEN"))
	if err != nil {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return !ip.IsLoopback()
	}
	return host != "localhost"
}

// routinesLine says how many routines are on and when the next scheduled one runs, such as
// "2 on, next tomorrow at 08:00"; empty when none is on.
func routinesLine(lang string, rs client.ServerRoutines) string {
	if rs.On == 0 {
		return ""
	}
	line := i18n.T(lang, "%d on", rs.On)
	if rs.Next != "" {
		line += i18n.T(lang, ", next %s", rs.Next)
	}
	return line
}
