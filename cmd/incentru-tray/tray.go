// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build !darwin || (desktop && cgo)

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"fyne.io/systray"

	"github.com/InCentru/incentru/internal/applink"
	"github.com/InCentru/incentru/internal/background"
	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/update"
	"github.com/InCentru/incentru/internal/version"
)

// trayEnv tells the Client the app runs it: it may replace its program to update and exit with
// restartCode, and it leaves notifications to the app.
const trayEnv = "INCENTRU_TRAY=1"

// pollEvery is how often the app asks the Client what its menu shows.
const pollEvery = 3 * time.Second

// clientWait is how long opening the window waits for the Client to answer.
const clientWait = 20 * time.Second

// approveSettle is how long the menu's Approve must have stood for a change before a click
// approves it: a click made as a newer change took its place opens that change instead.
const approveSettle = 2 * time.Second

// signInAgain is the least time between two sign-ins the window asks for by itself.
const signInAgain = 10 * time.Second

// app is the running incentru app.
type app struct {
	incentru string // the incentru program beside the app
	self     string
	stateDir string
	nonces   *nonces

	mu       sync.Mutex
	child    *exec.Cmd
	quitting bool
	stopped  bool // the Client failed too often; the app waits for the owner
	sup      supervisor
	st       *client.AppState
	winPort  int    // the port of the Client the window shows; 0 when it needs a new link
	route    string // the page last asked for, opened again when the window signs in again
	signedIn time.Time
	drawn    [slotCount]item
	settled  time.Time // since when Approve stands for the change it shows

	clip    clipboard // nil where this computer's clipboard cannot be reached
	copying sync.Mutex
	binder  binder // nil where the system has no shortcuts
	keys    shortcuts

	win    window
	openMu sync.Mutex // one opening of the window at a time
	serve  func()     // starts listening to other starts of the app

	drawMu sync.Mutex // guards slots and icon
	slots  [slotCount]*systray.MenuItem
	icon   []byte
}

func newApp(self, stateDir string) *app {
	name := "incentru"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return &app{self: self, incentru: filepath.Join(filepath.Dir(self), name), stateDir: stateDir, nonces: newNonces()}
}

// handle carries out what another start of the app asked.
func (a *app) handle(r request) {
	switch r.Cmd {
	case "start":
		a.start()
	case "open":
		a.start()
		go a.open(r.Route)
	case "link":
		l, err := applink.Parse(r.URL)
		if err != nil {
			return
		}
		if l.Approve != "" {
			if a.nonces.use(l.Approve, l.Nonce) {
				go a.approve(l.Approve)
			} else {
				// A link this app did not hand out only shows the change.
				a.start()
				go a.open(l.Route())
			}
			return
		}
		a.start()
		go a.open(l.Route())
	case "copy":
		a.start()
		go a.copyNow(r.What)
	case "quit":
		go a.quit()
	}
}

// ready builds the menu, starts the Client and keeps the menu in step with it. first is what
// this start of the app was asked.
func (a *app) ready(first request) {
	a.drawMu.Lock()
	a.setIcon(iconOn)
	systray.SetTooltip("incentru")
	a.slots[slotHeader] = systray.AddMenuItem("incentru", "")
	a.slots[slotStatus] = systray.AddMenuItem("", "")
	a.slots[slotAsk] = systray.AddMenuItem("", "")
	a.slots[slotSummary] = systray.AddMenuItem("", "")
	a.slots[slotApprove] = systray.AddMenuItem("", "")
	a.slots[slotDetails] = systray.AddMenuItem("", "")
	a.slots[slotMore1] = systray.AddMenuItem("", "")
	a.slots[slotMore2] = systray.AddMenuItem("", "")
	a.slots[slotMore3] = systray.AddMenuItem("", "")
	systray.AddSeparator()
	a.slots[slotRoutines] = systray.AddMenuItem("", "")
	a.slots[slotSafe] = systray.AddMenuItem("", "")
	a.slots[slotBack] = systray.AddMenuItem("", "")
	a.slots[slotOpen] = systray.AddMenuItem("", "")
	a.slots[slotPause] = systray.AddMenuItemCheckbox("", "", false)
	systray.AddSeparator()
	a.slots[slotQuit] = systray.AddMenuItem("", "")
	a.drawMu.Unlock()
	a.mu.Lock()
	for i := range a.drawn {
		a.drawn[i] = item{text: "\x00", shown: true, enabled: true} // nothing drawn yet
	}
	a.mu.Unlock()
	a.draw()
	if runtime.GOOS != "darwin" {
		// On macOS a click on the menu bar icon shows the menu, as everywhere there.
		systray.SetOnTapped(func() { a.start(); go a.open("") })
	}
	for i, s := range a.slots {
		go func() {
			for range s.ClickedCh {
				a.clicked(i)
			}
		}()
	}

	update.RemoveOld(a.incentru) // the build the last update replaced, no longer running
	update.RemoveOld(a.self)
	a.syncSignIn()
	a.registerDesktop()
	a.start()
	a.handle(first)
	a.serve()
	go func() {
		for {
			_ = a.refresh()
			time.Sleep(pollEvery)
		}
	}()
}

// clicked does what the menu place i says.
func (a *app) clicked(i int) {
	a.mu.Lock()
	it, settled := a.drawn[i], time.Since(a.settled) >= approveSettle
	a.mu.Unlock()
	switch {
	case i == slotQuit:
		a.quit()
	case i == slotPause:
		a.togglePause()
	case i == slotSafe:
		go a.copyNow(copySafe)
	case i == slotBack:
		go a.copyNow(copyBack)
	case it.approve != "" && settled:
		go a.approve(it.approve)
	case it.approve != "":
		a.start()
		go a.open("approvals/" + it.approve)
	default:
		a.start()
		go a.open(it.route)
	}
}

// refresh asks the Client what the menu shows and shows the notifications that wait, which the
// Client hands over once.
func (a *app) refresh() error {
	var st client.AppState
	asked := time.Now()
	err := a.call(http.MethodGet, "/api/app", nil, &st)
	a.mu.Lock()
	if err != nil {
		a.st = nil
	} else {
		a.st = &st
	}
	a.mu.Unlock()
	a.draw()
	if err == nil {
		for _, n := range st.Notices {
			a.notify(n)
		}
		a.syncShortcuts(st.Shortcuts, asked)
	}
	return err
}

// draw shows the menu for the Client's last answer, changing only what changed.
func (a *app) draw() {
	a.drawMu.Lock()
	defer a.drawMu.Unlock()
	a.mu.Lock()
	m := menuItems(a.st, a.stopped, a.clip != nil)
	paused := a.st != nil && a.st.Paused
	tip := "incentru"
	if paused {
		tip = label(a.st, "paused")
	}
	changed := a.remember(m)
	a.mu.Unlock()
	for _, i := range changed {
		s, it := a.slots[i], m[i]
		if s == nil {
			continue
		}
		s.SetTitle(it.text)
		if it.enabled {
			s.Enable()
		} else {
			s.Disable()
		}
		if i == slotPause {
			if it.checked {
				s.Check()
			} else {
				s.Uncheck()
			}
		}
		if it.shown {
			s.Show()
		} else {
			s.Hide()
		}
	}
	if paused {
		a.setIcon(iconPaused)
	} else {
		a.setIcon(iconOn)
	}
	systray.SetTooltip(tip)
}

// remember keeps m as what the menu shows and returns the places that changed. The caller holds
// mu.
func (a *app) remember(m [slotCount]item) []int {
	var changed []int
	for i := range m {
		if m[i] == a.drawn[i] {
			continue
		}
		changed = append(changed, i)
		if i == slotApprove && m[i].approve != a.drawn[i].approve {
			a.settled = time.Now()
		}
		a.drawn[i] = m[i]
	}
	return changed
}

// setIcon shows icon in the taskbar or menu bar when it is not shown already. The caller holds
// drawMu.
func (a *app) setIcon(icon []byte) {
	if bytes.Equal(a.icon, icon) {
		return
	}
	a.icon = icon
	if runtime.GOOS == "darwin" {
		systray.SetTemplateIcon(iconTemplate, icon)
		return
	}
	systray.SetIcon(icon)
}

// open shows the window at the Client page route, "" for where it is.
func (a *app) open(route string) {
	a.openMu.Lock()
	defer a.openMu.Unlock()
	port, err := a.waitClient(clientWait)
	if err != nil {
		log.Printf("the Client did not answer: %v", err)
		return
	}
	a.mu.Lock()
	same := a.winPort == port
	if route != "" {
		a.route = route
	}
	a.mu.Unlock()
	if same && a.win.show("", "") {
		if route != "" {
			js, _ := json.Marshal("#" + pageFor(route))
			a.win.eval("location.hash = " + string(js))
		}
		return
	}
	link, err := a.link(true)
	if err != nil {
		log.Printf("the Client gave no link: %v", err)
		return
	}
	if route != "" {
		link += "&page=" + pageFor(route) // checked by applink: nothing that needs escaping
	}
	if a.win.show(link, fmt.Sprintf("http://127.0.0.1:%d", port)) {
		a.mu.Lock()
		a.winPort = port
		a.mu.Unlock()
		return
	}
	// No window on this computer: the browser.
	if link, err = a.link(false); err == nil {
		if route != "" {
			link += "&page=" + pageFor(route)
		}
		err = client.OpenBrowser(link, os.Getenv)
	}
	if err != nil {
		log.Printf("incentru could not be opened: %v", err)
	}
}

// pageFor is the address in the app's window that opens route. The window may show a paired
// server, and a change, a session or a job is only known where it was made, so a route to one that
// names no server says it is on this computer.
func pageFor(route string) string {
	screen, arg, _ := strings.Cut(route, "/")
	switch screen {
	case "approvals", "sessions", "task":
		if arg != "" {
			return "on/here/" + route
		}
	}
	return route
}

// signIn gives the window a new session, when its page says it has none.
func (a *app) signIn() {
	a.mu.Lock()
	a.winPort = 0
	again := time.Since(a.signedIn) >= signInAgain
	if again {
		a.signedIn = time.Now()
	}
	route := a.route
	a.mu.Unlock()
	if again {
		a.open(route)
	}
}

// approve approves change id, as the owner asked from the menu or a notification, and says so.
func (a *app) approve(id string) {
	var done struct {
		Routine string `json:"routine"`
	}
	if err := a.call(http.MethodPost, "/api/app/approve", map[string]string{"id": id}, &done); err != nil {
		log.Printf("the change could not be approved from the menu: %v", err)
		a.start()
		a.open("approvals/" + id)
		return
	}
	a.mu.Lock()
	st := a.st
	a.mu.Unlock()
	said := "approved"
	if done.Routine != "" {
		said = "approved_routine"
	}
	a.notify(client.Notice{Title: "incentru", Body: label(st, said), Route: "approvals/" + id})
	_ = a.refresh()
}

func (a *app) togglePause() {
	a.mu.Lock()
	paused := a.st != nil && a.st.Paused
	a.mu.Unlock()
	verb := map[bool]string{true: "resume", false: "pause"}[paused]
	if err := a.command(verb).Run(); err != nil {
		log.Printf("incentru %s: %v", verb, err)
	}
	_ = a.refresh()
}

// link asks the Client for a one-time link: for the window's own session when app is set.
func (a *app) link(app bool) (string, error) {
	var out struct {
		URL string `json:"url"`
	}
	if err := a.call(http.MethodPost, "/api/link", map[string]bool{"app": app}, &out); err != nil {
		return "", err
	}
	if out.URL == "" {
		return "", errors.New("the Client gave no link")
	}
	return out.URL, nil
}

// waitClient waits for the Client to answer and returns its port.
func (a *app) waitClient(limit time.Duration) (int, error) {
	deadline := time.Now().Add(limit)
	for {
		err := a.refresh()
		if err == nil {
			port, _, _ := client.ReadClient(a.stateDir)
			return port, nil
		}
		if time.Now().After(deadline) {
			return 0, err
		}
		time.Sleep(250 * time.Millisecond)
	}
}

// limits is how long a call to the Client may take, and the longest answer read.
type limits struct {
	wait   time.Duration
	answer int64
}

var (
	quickCall = limits{10 * time.Second, 1 << 20}
	// textCall carries a text of up to client.MaxCopyText, there and back.
	textCall = limits{30 * time.Second, 8 << 20}
)

// clientError is a call the Client refused: message says why, in the owner's language.
type clientError struct{ status, message string }

func (e clientError) Error() string { return "the Client answered " + e.status }

// call asks the Client, with the launch key from client.json, at path.
func (a *app) call(method, path string, in, out any) error {
	return a.ask(method, path, in, out, quickCall)
}

// ask is call within l.
func (a *app) ask(method, path string, in, out any, l limits) error {
	port, key, ok := client.ReadClient(a.stateDir)
	if !ok || key == "" {
		return errors.New("the Client is not running")
	}
	var body io.Reader
	if in != nil {
		raw, _ := json.Marshal(in)
		body = bytes.NewReader(raw)
	}
	ctx, cancel := context.WithTimeout(context.Background(), l.wait)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, fmt.Sprintf("http://127.0.0.1:%d%s", port, path), body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		var said struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&said)
		return clientError{res.Status, client.CleanText(said.Error)}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, l.answer)).Decode(out)
}

// start runs the Client when it does not run.
func (a *app) start() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.child != nil || a.quitting {
		return
	}
	a.stopped = false
	cmd := a.command("client", "--background")
	cmd.Env = append(os.Environ(), trayEnv)
	if err := cmd.Start(); err != nil {
		log.Printf("the Client cannot start: %v", err)
		a.stopped = true
		return
	}
	a.child = cmd
	go a.wait(cmd)
}

// wait waits for the Client to exit and starts it again as the supervisor says.
func (a *app) wait(cmd *exec.Cmd) {
	err := cmd.Wait()
	code := 0
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	} else if err != nil {
		code = 1
	}
	a.mu.Lock()
	a.child = nil
	quitting := a.quitting
	n := a.sup.exited(code, time.Now())
	if n.gaveUp {
		a.stopped = true
	}
	a.mu.Unlock()
	if quitting {
		return
	}
	if code != 0 && code != restartCode && code != appUpdatedCode {
		log.Printf("the Client exited with code %d", code)
	}
	if n.replace {
		a.handOver()
		return
	}
	if n.again {
		time.Sleep(n.wait)
		a.start()
	}
	a.draw()
}

// handOver starts the new build of the app the Client put in place of this one, and quits. The
// new build waits for this process to exit, then runs the Client; it opens the window on the
// update page when this one had it open.
func (a *app) handOver() {
	a.mu.Lock()
	opened := a.winPort != 0
	a.quitting = true
	a.mu.Unlock()
	args := []string{"--after", strconv.Itoa(os.Getpid()), "--background"}
	if opened {
		args = []string{"--after", strconv.Itoa(os.Getpid()), "--page", "settings/update"}
	}
	cmd := detach(hidden(exec.Command(a.self, args...)))
	if err := cmd.Start(); err != nil {
		log.Printf("the app's new version cannot start: %v", err)
		a.mu.Lock()
		a.quitting = false
		a.mu.Unlock()
		a.start()
		a.draw()
		return
	}
	_ = cmd.Process.Release()
	a.win.quit()
	systray.Quit()
}

// quit stops the Client and then the app.
func (a *app) quit() {
	a.mu.Lock()
	if a.quitting {
		a.mu.Unlock()
		return
	}
	a.quitting = true
	child := a.child
	a.mu.Unlock()
	if child != nil {
		_ = a.command("client", "--stop").Run()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			a.mu.Lock()
			gone := a.child == nil
			a.mu.Unlock()
			if gone {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		a.mu.Lock()
		if a.child != nil {
			_ = a.child.Process.Kill()
		}
		a.mu.Unlock()
	}
	a.win.quit()
	systray.Quit()
}

// syncSignIn makes the app start when the owner signs in, in place of a background Client set
// up before, unless the owner turned that off in Settings.
func (a *app) syncSignIn() {
	if tray, ok := background.TrayBeside(a.incentru); !ok || !sameFile(tray, a.self) || os.Getenv("INCENTRU_STATE_DIR") != "" {
		return // a build of the app not installed beside incentru, or serving another folder
	}
	if store, err := local.Open(a.stateDir); err == nil {
		if data, err := store.Load(); err == nil && data.Settings.BackgroundOff {
			return
		}
	}
	if _, err := background.Client.Install(a.system(), a.incentru); err != nil && !errors.Is(err, background.ErrUnsupported) {
		log.Printf("the app cannot start at sign-in: %v", err)
	}
}

// registerDesktop records the app, so links handed out open in it, and registers it with the
// system for incentru:// links.
func (a *app) registerDesktop() {
	if err := client.WriteDesktop(a.stateDir, client.Desktop{Tray: a.self, Version: version.Version}); err != nil {
		log.Printf("links may open in the browser: %v", err)
	}
	if err := a.registerLinks(); err != nil {
		log.Printf("incentru:// links may not open the app: %v", err)
	}
}

// system is this user's service manager, as background uses it.
func (a *app) system() background.System {
	home, _ := os.UserHomeDir()
	config, _ := os.UserConfigDir()
	run := func(name string, args ...string) error { return hidden(exec.Command(name, args...)).Run() }
	return background.System{Home: home, ConfigDir: config, GOOS: runtime.GOOS, UID: os.Getuid(), Run: run, Check: run}
}

// command is incentru with args, run with no console window.
func (a *app) command(args ...string) *exec.Cmd {
	return hidden(exec.Command(a.incentru, args...))
}

func sameFile(a, b string) bool {
	x, err1 := os.Stat(a)
	y, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(x, y)
}
