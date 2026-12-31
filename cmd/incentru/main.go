// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Command incentru is the InCentru agent.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"

	"github.com/InCentru/incentru/internal/named"
	"github.com/InCentru/incentru/internal/preflight"
	"github.com/InCentru/incentru/internal/rules"
	"github.com/InCentru/incentru/internal/service"
	"github.com/InCentru/incentru/internal/setupkey"
	"github.com/InCentru/incentru/internal/statedir"
	"github.com/InCentru/incentru/internal/version"
)

const usage = `Usage: incentru [<command> [options]]

Run on its own, incentru opens the InCentru Client in the browser, starting it in the background
when it is not running.

Commands:
  app         Open the Client the way the desktop shortcut does: start it, in the background at
              every sign-in, with no terminal needed
  pause       Pause AI access: AI tools can't use your systems on this machine until you resume
  resume      Let AI tools use your systems again after a pause
  demo        Start Example Org's sample directory, helpdesk, equipment list, chat, shared files,
              website and shop on this machine and add them as connections: a first run with no
              account and no real systems
  client      Run the InCentru Client, a local dashboard for everything here (127.0.0.1 only):
              the demo, connections, masking, AI tools, sessions, activity, locks, updates
              and InCentru Cloud; --install runs it in the background for this user
  connection  Add, change, test and remove the connections this node keeps itself
  clients     Keep systems by the client you look after them for
  files       Give your AI tools a list to work with, such as a spreadsheet, without its people's details
  connector   Check a connector module against the connector contract, or list the connectors
  integrations
              Install a connector module you are writing, list and remove installed ones
  mcp         Serve this node's connections to any MCP-capable AI tool on stdin and stdout
  setup       Print or write the MCP configuration for an AI tool (cursor, claude-code,
              claude-desktop, vscode, codex, gemini, lm-studio, generic)
  instructions
              Print a short guide for an AI tool's rules file, such as AGENTS.md
  doctor      Check this machine and the AI address
  settings    Show or change this node's own settings (masking, history, reveal, workflows)
  recover     Restore the org key from the organisation's recovery kit, typed without echo
  trust       Pin this node to the administrators' keys, by the fingerprint the console shows
  admit       Admit this enrolled node to the org key, with a setup key an administrator made
  activity    Check or export activity records, or set a broken log aside
  data        Show what incentru keeps here; save your setup to an encrypted file, bring one in,
              or delete everything
  locks       Try locks against past AI calls before turning them on
  access      Show who has access to what, and who left and still has it
  index       See and refresh the list of people and other things kept from each system
  tasks       List, run and undo tasks of a few steps, such as "Someone is leaving"
  checkup     Check a website or a system and say what to fix: incentru checkup example.org
  routines    Checks on a schedule, and "when this happens, do that"
  reach       How you hear from incentru: by email, chat or phone
  update      Install the latest signed release for your user, in the state directory; --check
              only says whether one is out
  health      Exit 0 if the running node reached InCentru Cloud recently, or runs on its own
  status      Print this node's identity and connection
  version     Print the version

Servers and Cloud:
  server      Run incentru as a service on a server: install, status, logs, uninstall
  relay       Run a relay, through which apps reach their servers from other networks
  apply       Add systems and routines described in a file (-f FILE), for configuration management
  up          Enrol with a setup key if needed, then run; with no key and no enrolment, run
              on its own, without InCentru Cloud
  preflight   Check that this machine can reach InCentru Cloud

Run "incentru <command> -h" for a command's options.
`

func main() {
	resumeAsOwner()
	getenv := os.Getenv
	if asOwner != nil {
		getenv = asOwner.getenv
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	args := appArgs(os.Args[1:])
	command := ""
	if len(args) > 0 {
		command = args[0]
	}
	directory := folderOf(args, getenv)
	contained := inContainer(getenv)
	if contained && !preparesItself(args) {
		dropToOwner(directory)
	}
	others := !contained && othersFolder(directory)
	apart := others && !keepsRoot(args)
	if apart {
		handOver(directory) // what root left there before, for the owner to open
	}
	staged := !keepsInstalled[command]
	if staged && asOwner == nil {
		// A staged release runs in place of the installed build: on a machine that is not
		// enrolled one the Client or `incentru update` staged, on a node the one `incentru up`
		// confirmed. It returns here when there is none.
		log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
		runStaged(flagValue(args, "locks-file"), directory, getenv, log)
		sayOwn(command, args, os.Stderr, getenv)
	}
	if apart {
		os.Exit(runAsOwner(directory, args, getenv))
	}
	code := run(ctx, args, os.Stdout, os.Stderr, getenv)
	if staged {
		// The command ran to its end, whatever it answered: the build starts properly.
		confirmStandalone(directory, nil)
	}
	if !contained {
		handOver(directory)
	}
	stop()
	os.Exit(code)
}

// keepsInstalled holds the commands the installed build answers itself: `version` names it, the
// others run a service or set one up, often as root, and `up` and `server run` choose the staged
// release on their own. Every other command runs the staged release, one that only a newer
// release knows included.
var keepsInstalled = map[string]bool{"version": true, "--version": true, "up": true, "server": true, "service": true,
	"relay": true, "preflight": true, "health": true, "recover": true, "trust": true, "admit": true}

// typedHere holds the commands whose work the rules about who may do what don't narrow: somebody types
// them on the machine, and whoever has its files has the machine. The others serve somebody else, an
// AI tool or the app, or run on their own, and say for whom they work.
var typedHere = map[string]bool{"connection": true, "clients": true, "files": true, "connector": true, "integrations": true, "tasks": true,
	"routines": true, "checkup": true, "access": true, "index": true, "data": true, "apply": true, "setup": true, "reach": true,
	"settings": true, "doctor": true, "activity": true}

// ofTheMachine holds the commands about the systems a machine looks after, which a person who
// looks after a server types there too.
var ofTheMachine = map[string]bool{"doctor": true, "status": true, "connection": true, "integrations": true, "routines": true, "tasks": true,
	"activity": true, "apply": true, "update": true, "data": true, "settings": true, "locks": true, "index": true, "reach": true,
	"access": true, "files": true, "pause": true, "resume": true}

// sayOwn says, when a user types such a command beside a service that runs, that it is about their
// own incentru and how to ask for the service's.
func sayOwn(command string, args []string, stderr io.Writer, getenv func(string) string) {
	if !ofTheMachine[command] || flagValue(args, "state-dir") != "" || getenv("INCENTRU_STATE_DIR") != "" ||
		!statedir.Beside() || !service.Runs(serviceSystem(io.Discard)) {
		return
	}
	fmt.Fprintf(stderr, "This is your own incentru. For the service on this machine: %s\n", asAdmin("incentru "+command))
}

// flagValue is the value given to the flag name in args (as -name v, --name v or --name=v), or "".
// Given several times, the last one counts.
func flagValue(args []string, name string) string {
	if all := flagValues(args, name); len(all) > 0 {
		return all[len(all)-1]
	}
	return ""
}

// flagValues are all the values given to the flag name in args.
func flagValues(args []string, name string) []string {
	var all []string
	for i, a := range args {
		if a == "--" {
			break
		}
		if !strings.HasPrefix(a, "-") {
			continue
		}
		a = strings.TrimPrefix(strings.TrimPrefix(a, "-"), "-")
		if a == name && i+1 < len(args) {
			all = append(all, args[i+1])
		} else if v, ok := strings.CutPrefix(a, name+"="); ok {
			all = append(all, v)
		}
	}
	return all
}

// run is main without the process: it returns the exit code.
func run(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) == 0 {
		return openClient(ctx, stdout, stderr, getenv)
	}
	if typedHere[args[0]] {
		ctx = rules.OnMachine(ctx)
	}
	switch args[0] {
	case "version", "--version":
		fmt.Fprintf(stdout, "incentru %s %s/%s\n", version.Version, runtime.GOOS, runtime.GOARCH)
		sayStaged(stderr, getenv)
		return 0
	case "preflight":
		return runPreflight(ctx, args[1:], stdout, stderr, getenv)
	case "app":
		return runApp(ctx, args[1:], stdout, stderr, getenv)
	case "pause":
		return runPause(args[1:], true, stdout, stderr, getenv)
	case "resume":
		return runPause(args[1:], false, stdout, stderr, getenv)
	case "demo":
		return runDemo(ctx, args[1:], stdout, stderr, getenv)
	case "up":
		return runUp(ctx, args[1:], stderr, getenv)
	case "server":
		return runServer(ctx, args[1:], stdout, stderr, getenv)
	case "relay":
		return runRelay(ctx, args[1:], stdout, stderr, getenv)
	case "apply":
		return runApply(ctx, args[1:], stdin, stdout, stderr, getenv)
	case "service":
		return runService(ctx, args[1:], stdout, stderr, getenv)
	case "health":
		return runHealth(args[1:], stdout, stderr, getenv)
	case "status":
		return runStatus(args[1:], stdout, stderr, getenv)
	case "client":
		return runClient(ctx, args[1:], stdout, stderr, getenv)
	case "connection":
		return runConnection(ctx, args[1:], stdout, stderr, getenv)
	case "clients":
		return runClients(ctx, args[1:], stdout, stderr, getenv)
	case "files":
		return runFiles(ctx, args[1:], stdout, stderr, getenv)
	case "connector":
		return runConnector(args[1:], stdout, stderr, getenv)
	case "integrations":
		return runIntegrations(args[1:], stdout, stderr, getenv)
	case "mcp":
		return runMCP(ctx, args[1:], stdin, stdout, stderr, getenv)
	case "setup":
		return runSetup(args[1:], stdout, stderr, getenv)
	case "instructions":
		return runInstructions(args[1:], stdout, stderr)
	case "doctor":
		return runDoctor(ctx, args[1:], stdout, stderr, getenv)
	case "settings":
		return runSettings(args[1:], stdin, stdout, stderr, getenv)
	case "recover":
		return runRecover(args[1:], stdout, stderr, getenv)
	case "trust":
		return runTrust(args[1:], stdout, stderr, getenv)
	case "admit":
		return runAdmit(args[1:], stdout, stderr, getenv)
	case "data":
		return runData(ctx, args[1:], stdout, stderr, getenv)
	case "activity":
		return runActivity(ctx, args[1:], stdout, stderr, getenv)
	case "checkup":
		return runCheckUp(ctx, args[1:], stdout, stderr, getenv)
	case "access":
		return runAccess(ctx, args[1:], stdout, stderr, getenv)
	case "index":
		return runIndexCmd(ctx, args[1:], stdout, stderr, getenv)
	case "tasks":
		return runTasksCmd(ctx, args[1:], stdin, stdout, stderr, getenv)
	case "routines":
		return runRoutinesCmd(ctx, args[1:], stdout, stderr, getenv)
	case "reach":
		return runReach(ctx, args[1:], stdout, stderr, getenv)
	case "locks":
		return runLocks(args[1:], stdout, stderr, getenv)
	case "update":
		return runUpdate(args[1:], stdout, stderr, getenv)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	default:
		fmt.Fprintf(stderr, "incentru: unknown command %q\n\n%s", args[0], usage)
		return 2
	}
}

func runPreflight(ctx context.Context, args []string, stdout, stderr io.Writer,
	getenv func(string) string) int {
	flags := flag.NewFlagSet("preflight", flag.ContinueOnError)
	flags.SetOutput(stderr)
	keyText := flags.String("setup-key", "", "the setup key (or set INCENTRU_SETUP_KEY)")
	keyFile := flags.String("setup-key-file", "", "a file holding the setup key")
	address := flags.String("management-url", "", "InCentru Cloud's https address, when no setup key is at hand")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	target := *address
	var options preflight.Options
	text, err := setupKeyText(*keyText, *keyFile, getenv)
	if err != nil {
		fmt.Fprintf(stderr, "incentru: %v\n", err)
		return 2
	}
	if text != "" {
		key, err := setupkey.Parse(text)
		if err != nil {
			fmt.Fprintf(stderr, "incentru: %v\n", err)
			return 2
		}
		if target == "" {
			target = key.URL
		}
		options.Pin = key.CAPin
	}
	if target == "" {
		fmt.Fprintln(stderr, "incentru: give a setup key (--setup-key, --setup-key-file or "+
			"INCENTRU_SETUP_KEY) or InCentru Cloud's address (--management-url)")
		return 2
	}

	report := preflight.Check(ctx, target, options)
	fmt.Fprint(stdout, report.String())
	if !report.OK() {
		return 1
	}
	return 0
}

// setupKeyText finds the setup key: the flag, then the file, then the environment.
func setupKeyText(fromFlag, file string, getenv func(string) string) (string, error) {
	if fromFlag != "" {
		return fromFlag, nil
	}
	if file != "" {
		raw, err := named.ReadFile(file)
		if err != nil {
			return "", fmt.Errorf("the setup key file cannot be read: %w", err)
		}
		return strings.TrimSpace(string(raw)), nil
	}
	return getenv("INCENTRU_SETUP_KEY"), nil
}
