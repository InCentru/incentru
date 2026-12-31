// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/background"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/update"
)

// clientStartWait is how long `incentru` waits for a Client it started to answer.
const clientStartWait = 5 * time.Second

// Replaced in tests, which start no processes and use no service manager.
var (
	spawnClient = spawnBackgroundClient
	userService = systemUserService
)

// openClient is `incentru` with no command: it opens the Client in the browser, starting it in
// the background first when it is not running.
func openClient(ctx context.Context, stdout, stderr io.Writer, getenv func(string) string) int {
	dir := stateDir("", getenv)
	explicit := getenv("INCENTRU_STATE_DIR") != ""
	if !hasDesktop(runtime.GOOS, getenv) {
		// A Client someone started here is still reachable through an SSH tunnel; otherwise
		// say what incentru does on a machine with no screen rather than start one.
		if link, err := askLink(ctx, dir); err == nil {
			showLink(stdout, link, true, getenv)
			return 0
		}
		fmt.Fprint(stdout, headlessText(serverInstalledHere()))
		return 0
	}
	link, err := ensureClient(ctx, dir, explicit, stderr)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	showLink(stdout, link, false, getenv)
	fmt.Fprintln(stdout, "Run 'incentru help' for the commands.")
	return 0
}

// hasDesktop reports whether someone may sit at this machine's screen, so that `incentru` can
// open a window: not over SSH without a display, nor on Linux and BSD without one at all.
func hasDesktop(goos string, getenv func(string) string) bool {
	return client.HasBrowser(goos, getenv)
}

// headlessText is what `incentru` says on a machine with no screen, where incentru is usually
// a server's service; installed says that service is installed here already.
func headlessText(installed bool) string {
	if installed {
		return `incentru runs as a service on this machine.

  ` + asAdmin("incentru server pair") + `     connect the incentru app on your computer to it
  ` + asAdmin("incentru server status") + `   what it looks after, and whether it runs
  ` + asAdmin("incentru server logs") + `     its latest messages
  ` + asAdmin("incentru apply -f FILE") + `   add systems and routines from a file

Run 'incentru help' for the commands.
`
	}
	install := installInstructions()
	pair := asAdmin("incentru server pair")
	if strings.Contains(install, "\n") {
		// Pair using the copy the first command installs.
		pair = machineCommand("incentru server pair")
	}
	return `This machine has no screen to open incentru on. On a server, incentru runs as a service:
it runs your routines day and night, and a team can share it.

  ` + install + `   run incentru as a service on this machine
  ` + pair + `      then connect the incentru app on your computer to it
                                (in the app: Settings, Server and team, Connect to a server)

To open this machine's own incentru through an SSH tunnel instead, run 'incentru client --no-browser'.
Run 'incentru help' for the commands.
`
}

// showLink opens link in the browser, or prints it with how to reach it from another machine.
func showLink(stdout io.Writer, link string, noBrowser bool, getenv func(string) string) {
	if !noBrowser && client.OpenBrowser(link, getenv) == nil {
		fmt.Fprintln(stdout, "The InCentru Client is open in your browser.")
		return
	}
	fmt.Fprintf(stdout, "InCentru Client: %s\n", link)
	fmt.Fprintln(stdout, "The link works once, within 10 minutes.")
	if !client.HasBrowser(runtime.GOOS, getenv) {
		port := strconv.Itoa(linkPort(link))
		fmt.Fprintf(stdout, "On a server: ssh -L %s:127.0.0.1:%s <this host>, then open the link on your own machine.\n", port, port)
	}
}

func linkPort(link string) int {
	var port int
	if _, err := fmt.Sscanf(link, "http://127.0.0.1:%d/", &port); err != nil {
		return client.DefaultPort
	}
	return port
}

// ensureClient returns a new link to the Client running on dir, starting the Client when none
// answers: through the user's service manager where it is installed for the default state
// directory, otherwise as a process of its own. A command root typed on the service's folder never
// uses the service manager: the Client there is about its user's own folder.
func ensureClient(ctx context.Context, dir string, explicitDir bool, stderr io.Writer) (string, error) {
	if link, err := askLink(ctx, dir); err == nil {
		return link, nil
	}
	sys := userService(stderr)
	started := false
	if !explicitDir && asOwner == nil && background.Installed(sys) {
		started = background.Start(sys) == nil
	}
	if !started {
		if err := spawnClient(dir); err != nil {
			return "", fmt.Errorf("the Client cannot start: %w", err)
		}
	}
	deadline := time.Now().Add(clientStartWait)
	for {
		if link, err := askLink(ctx, dir); err == nil {
			return link, nil
		}
		if time.Now().After(deadline) {
			return "", errors.New("the Client did not start; run 'incentru client' to see why")
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// askLink asks the Client running on dir for a new one-time link, with its launch key.
func askLink(ctx context.Context, dir string) (string, error) {
	var out struct {
		URL string `json:"url"`
	}
	if err := callClient(ctx, dir, "/api/link", &out); err != nil {
		return "", err
	}
	if out.URL == "" {
		return "", errors.New("the Client gave no link")
	}
	return out.URL, nil
}

// stopClient tells the Client running on dir to stop.
func stopClient(ctx context.Context, dir string) error {
	return callClient(ctx, dir, "/api/stop", nil)
}

func callClient(ctx context.Context, dir, path string, out any) error {
	return clientRequest(ctx, dir, http.MethodPost, path, out)
}

// clientRequest makes a request with the launch key to the Client running on dir.
func clientRequest(ctx context.Context, dir, method, path string, out any) error {
	return clientSend(ctx, dir, method, path, struct{}{}, out)
}

// clientSend makes a request with the launch key to the Client running on dir, sending in as
// JSON unless the method is GET.
func clientSend(ctx context.Context, dir, method, path string, in, out any) error {
	return clientSendWithin(ctx, 2*time.Second, dir, method, path, in, out)
}

// clientError is the Client's answer to a request it did not do, with its words.
type clientError struct {
	Status  string
	Message string
}

func (e *clientError) Error() string { return "the Client answered " + e.Status }

// clientSendWithin is clientSend, waiting up to wait for the answer.
func clientSendWithin(ctx context.Context, wait time.Duration, dir, method, path string, in, out any) error {
	port, key, ok := client.ReadClient(dir)
	if !ok || key == "" {
		return errors.New("no Client is running")
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	var body io.Reader
	if method != http.MethodGet {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, fmt.Sprintf("http://127.0.0.1:%d%s", port, path), body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var body struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 16<<10)).Decode(&body)
		return &clientError{Status: resp.Status, Message: body.Error}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(out)
}

// spawnBackgroundClient starts `incentru client --background` as a process of its own, which
// outlives this one. It inherits the environment, so it serves dir. Its messages go to
// client.log in dir.
// Where the incentru app is installed, the app starts in its place and runs the Client.
func spawnBackgroundClient(dir string) error {
	if tray, ok := findDesktopApp(dir, os.Getenv); ok && os.Getenv("INCENTRU_STATE_DIR") == "" {
		return startDesktopApp(tray, "--background")
	}
	// A Windows tray without a window of its own starts the Client when started with nothing.
	if runtime.GOOS == "windows" && os.Getenv(trayEnv) != "1" {
		if exe, err := update.Base(os.Getenv); err == nil {
			if tray, ok := background.TrayBeside(exe); ok {
				cmd := exec.Command(tray)
				detach(cmd)
				if err := cmd.Start(); err != nil {
					return err
				}
				return cmd.Process.Release()
			}
		}
	}
	return spawnIncentru(dir, "client", "--background")
}

// spawnIncentru starts this program with args, detached, writing to client.log in dir.
func spawnIncentru(dir string, args ...string) error {
	exe, err := update.Base(os.Getenv) // the installed program, also when a staged release runs
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	logFile, err := os.OpenFile(filepath.Join(dir, "client.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer logFile.Close()
	cmd := exec.Command(exe, args...)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// systemUserService is this user's service manager, its commands' messages going to stderr.
func systemUserService(stderr io.Writer) background.System {
	home, _ := os.UserHomeDir()
	config, _ := os.UserConfigDir()
	return background.System{
		Home: home, ConfigDir: config, GOOS: runtime.GOOS, UID: os.Getuid(),
		Run: func(name string, args ...string) error {
			cmd := exec.Command(name, args...)
			cmd.Stdout, cmd.Stderr = io.Discard, stderr
			return cmd.Run()
		},
		Check: func(name string, args ...string) error {
			return exec.Command(name, args...).Run()
		},
	}
}
