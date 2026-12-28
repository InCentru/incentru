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
	if !isAdmin() {
		return complain(stderr, 2, "run 'server install' %s", adminHow)
	}
	key, err := setupKeyText(*keyText, *keyFile, getenv)
	if err != nil {
		return complain(stderr, 2, "%v", err)
	}
	lockText, err := installLocks(*locksFile, getenv)
	if err != nil {
		return complain(stderr, 2, "%v", err)
	}
	binary, err := update.Base(getenv) // the installed program, also when a staged release runs
	if err == nil {
		binary, err = filepath.EvalSymlinks(binary)
	}
	if err != nil {
		return complain(stderr, 1, "cannot find this binary's path: %v", err)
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
	switch {
	case !res.Started:
		fmt.Fprint(stdout, notStarted)
	case res.Mode == service.Cloud:
		fmt.Fprintln(stdout, "incentru runs as a service on this machine, as a node of InCentru Cloud.")
		fmt.Fprintln(stdout, "  "+asAdmin("incentru server status"))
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
			return runUp(ctx, upArgs, stderr, getenv)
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
		fmt.Fprintln(stdout, "incentru is not installed as a service on this machine.")
		fmt.Fprintln(stdout, "  "+asAdmin("incentru server install"))
		return 3
	}
	cloud := service.InstalledMode(sys) == service.Cloud || enrolled(st.StateDir)
	return printServiceStatus(ctx, st, cloud, stdout, getenv)
}

func printServiceStatus(ctx context.Context, st service.State, cloud bool, stdout io.Writer, getenv func(string) string) int {
	lang := i18n.System()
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
	var runs string
	if st.Running || st.RunningUnknown {
		runs = runningVersion(ctx, st.StateDir)
	}
	if runs != "" {
		fmt.Fprintln(stdout, "  "+i18n.T(lang, "Version:      %s", runs))
		if update.Newer(version.Version, runs) {
			fmt.Fprintln(stdout, "                "+i18n.T(lang, "%s is installed, and runs once the service starts again", version.Version))
		}
	} else if staged := stagedVersion("", st.StateDir, getenv); staged != "" {
		fmt.Fprintln(stdout, "  "+i18n.T(lang, "Staged version: %s", staged))
	} else {
		fmt.Fprintln(stdout, "  "+i18n.T(lang, "Installed program: %s", version.Version))
	}
	fmt.Fprintln(stdout, "  "+i18n.T(lang, "State folder: %s", st.StateDir))
	if store, err := local.Open(st.StateDir); err == nil {
		if data, err := store.Load(); err == nil {
			fmt.Fprintln(stdout, "  "+i18n.T(lang, "Systems:      %d", len(data.Connections)))
		}
	}
	if st.Running || st.RunningUnknown {
		if err := printServerState(ctx, st.StateDir, stdout); err != nil && !isAdmin() {
			fmt.Fprintln(stdout, "  "+i18n.T(lang, "Run %s as an administrator to see which version the service runs, what waits and when routines run.", asAdmin("incentru server status")))
		}
		if st.RunningUnknown {
			return 4
		}
		return 0
	}
	return 3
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
	dir := stateDir("", os.Getenv)
	if enrolled(dir) {
		fmt.Fprintln(stdout, "incentru runs in this container as a node of InCentru Cloud. 'incentru status' says more.")
		return 0
	}
	fmt.Fprintln(stdout, "incentru runs in this container, on its own, with no account.")
	fmt.Fprintf(stdout, "  Version:      %s\n", version.Version)
	fmt.Fprintf(stdout, "  State folder: %s\n", dir)
	if err := printServerState(ctx, dir, stdout); err != nil {
		fmt.Fprintf(stdout, "  The server does not answer (%v): see the container's log.\n", err)
		return 3
	}
	return 0
}

// printServerState prints what the server that runs on dir says of itself.
func printServerState(ctx context.Context, dir string, stdout io.Writer) error {
	var app client.AppState
	err := clientRequest(ctx, dir, "GET", "/api/app", &app)
	if err == nil {
		switch app.Needs.Count {
		case 0:
			fmt.Fprintln(stdout, "  Waiting:      nothing needs you")
		case 1:
			fmt.Fprintln(stdout, "  Waiting:      1 thing needs you")
		default:
			fmt.Fprintf(stdout, "  Waiting:      %d things need you\n", app.Needs.Count)
		}
		var rs client.ServerRoutines
		if err := clientRequest(ctx, dir, "GET", "/api/server/routines", &rs); err == nil {
			if line := routinesLine(rs); line != "" {
				fmt.Fprintf(stdout, "  Routines:     %s\n", line)
			}
		}
		if apps, err := pairedApps(ctx, dir); err == nil {
			listen := cmp.Or(withSettings(dir, os.Getenv)("INCENTRU_PAIR_LISTEN"), envFileValue("INCENTRU_PAIR_LISTEN"),
				":"+strconv.Itoa(pairing.DefaultPort))
			fmt.Fprintf(stdout, "  Apps:         %d paired, connecting on %s\n", len(apps), listen)
			if discoveryOn(dir) && !runsInContainer() {
				fmt.Fprintln(stdout, "  Nearby apps:  find this server on the local network")
			} else {
				fmt.Fprintln(stdout, "  Nearby apps:  type this server's address")
			}
			var rv client.RelayView
			if err := clientRequest(ctx, dir, "GET", "/api/server/relay", &rv); err == nil {
				fmt.Fprintf(stdout, "  Relay:        %s\n", relayLine(rv))
			}
		}
	}
	return err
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
func routinesLine(rs client.ServerRoutines) string {
	if rs.On == 0 {
		return ""
	}
	line := fmt.Sprintf("%d on", rs.On)
	if rs.Next != "" {
		line += ", next " + rs.Next
	}
	return line
}
