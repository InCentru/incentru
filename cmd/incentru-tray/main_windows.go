// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

//go:build windows

// Command incentru-tray shows InCentru in the Windows taskbar and runs the Client as its own
// child process. Its menu opens the Client, pauses AI access, checks for updates and quits.
// It is built as a Windows GUI program, so it opens no console window; it writes its messages
// to tray.log in the state directory.
package main

// The icon and version information in rsrc_windows_*.syso come from winres/winres.json:
//go:generate go run github.com/tc-hib/go-winres@v0.3.3 make --arch amd64,arm64

import (
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"fyne.io/systray"
	"golang.org/x/sys/windows"

	"github.com/InCentru/incentru/internal/statedir"
	"github.com/InCentru/incentru/internal/update"
)

var (
	//go:embed icons/incentru.ico
	iconOn []byte
	//go:embed icons/incentru-paused.ico
	iconPaused []byte
)

// The names one tray finds another by, in this user's session.
const (
	mutexName = `Local\InCentruTray`
	openName  = `Local\InCentruTrayOpen`  // a second start asks the running tray to open the Client
	startName = `Local\InCentruTrayStart` // or only to make sure the Client runs
	quitName  = `Local\InCentruTrayQuit`  // the installer asks the running tray to quit
)

// trayEnv tells the Client the tray runs it, so it may replace incentru.exe to update and exit
// with restartCode.
const trayEnv = "INCENTRU_TRAY=1"

const createNoWindow = 0x08000000

type tray struct {
	incentru string // incentru.exe beside the tray
	stateDir string

	mu       sync.Mutex
	child    *exec.Cmd
	quitting bool
	sup      supervisor

	pause *systray.MenuItem
}

func main() {
	open := flag.Bool("open", false, "open the Client once it runs")
	quit := flag.Bool("quit", false, "ask the running tray to stop the Client and quit")
	flag.Parse()

	self, err := os.Executable()
	if err != nil {
		os.Exit(1)
	}
	t := &tray{incentru: filepath.Join(filepath.Dir(self), "incentru.exe"), stateDir: statedir.Find("", os.Getenv)}
	if err := os.MkdirAll(t.stateDir, 0o700); err == nil {
		if f, err := os.OpenFile(filepath.Join(t.stateDir, "tray.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
			log.SetOutput(f)
		}
	}
	if *quit {
		signal(quitName)
		return
	}
	mutex, err := windows.CreateMutex(nil, false, windows.StringToUTF16Ptr(mutexName))
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		// One tray per user: the running one does what was asked.
		if *open {
			signal(openName)
		} else {
			signal(startName)
		}
		return
	}
	if err != nil {
		log.Printf("the tray cannot start: %v", err)
		os.Exit(1)
	}
	defer windows.CloseHandle(mutex)

	update.RemoveOld(t.incentru) // the build the last update replaced, no longer running
	t.listen(openName, func() { t.start(); t.openClient("") })
	t.listen(startName, t.start)
	t.listen(quitName, t.quit)
	systray.Run(func() { t.ready(*open) }, func() {})
}

// ready builds the menu, starts the Client and keeps the pause item in step with the Client.
func (t *tray) ready(open bool) {
	systray.SetIcon(iconOn)
	systray.SetTitle("InCentru")
	systray.SetTooltip("InCentru")
	openItem := systray.AddMenuItem("Open InCentru", "Open InCentru in your browser")
	t.pause = systray.AddMenuItemCheckbox("Pause AI access", "Your AI tool can't use your systems while this is on", false)
	updates := systray.AddMenuItem("Check for updates", "See whether a new version of InCentru is out")
	systray.AddSeparator()
	quit := systray.AddMenuItem("Quit InCentru", "Stop InCentru until you open it again")
	systray.SetOnTapped(func() { t.openClient("") })

	t.start()
	if open {
		go t.openClient("")
	}
	go func() {
		for {
			select {
			case <-openItem.ClickedCh:
				t.start()
				go t.openClient("")
			case <-t.pause.ClickedCh:
				t.togglePause()
			case <-updates.ClickedCh:
				t.start()
				go t.openClient("settings/update")
			case <-quit.ClickedCh:
				t.quit()
			}
		}
	}()
	go func() {
		for {
			t.showPaused(statedir.Paused(t.stateDir))
			time.Sleep(3 * time.Second)
		}
	}()
}

// start runs the Client when it does not run.
func (t *tray) start() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.child != nil || t.quitting {
		return
	}
	cmd := t.command("client", "--background")
	cmd.Env = append(os.Environ(), trayEnv)
	if err := cmd.Start(); err != nil {
		log.Printf("the Client cannot start: %v", err)
		systray.SetTooltip("InCentru stopped. Choose Open InCentru to try again.")
		return
	}
	t.child = cmd
	systray.SetTooltip(t.tooltip())
	go t.wait(cmd)
}

// wait waits for the Client to exit and starts it again as the supervisor says.
func (t *tray) wait(cmd *exec.Cmd) {
	err := cmd.Wait()
	code := 0
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	} else if err != nil {
		code = 1
	}
	t.mu.Lock()
	t.child = nil
	quitting := t.quitting
	n := t.sup.exited(code, time.Now())
	t.mu.Unlock()
	if quitting {
		return
	}
	if code != 0 && code != restartCode {
		log.Printf("the Client exited with code %d", code)
	}
	switch {
	case n.gaveUp:
		systray.SetTooltip("InCentru stopped. Choose Open InCentru to try again.")
	case n.again:
		time.Sleep(n.wait)
		t.start()
	}
}

// openClient runs `incentru app`, which opens the Client in the browser at page.
func (t *tray) openClient(page string) {
	args := []string{"app"}
	if page != "" {
		args = append(args, "--page", page)
	}
	if err := t.command(args...).Run(); err != nil {
		log.Printf("the Client cannot be opened: %v", err)
	}
}

func (t *tray) togglePause() {
	paused := !statedir.Paused(t.stateDir)
	verb := map[bool]string{true: "pause", false: "resume"}[paused]
	if err := t.command(verb).Run(); err != nil {
		log.Printf("incentru %s: %v", verb, err)
	}
	t.showPaused(statedir.Paused(t.stateDir))
}

func (t *tray) showPaused(paused bool) {
	if t.pause == nil || t.pause.Checked() == paused {
		return
	}
	if paused {
		t.pause.Check()
		systray.SetIcon(iconPaused)
	} else {
		t.pause.Uncheck()
		systray.SetIcon(iconOn)
	}
	systray.SetTooltip(t.tooltip())
}

func (t *tray) tooltip() string {
	if statedir.Paused(t.stateDir) {
		return "InCentru – AI access paused"
	}
	return "InCentru"
}

// quit stops the Client and then the tray.
func (t *tray) quit() {
	t.mu.Lock()
	t.quitting = true
	child := t.child
	t.mu.Unlock()
	if child != nil {
		_ = t.command("client", "--stop").Run()
		done := make(chan struct{})
		go func() {
			for {
				t.mu.Lock()
				gone := t.child == nil
				t.mu.Unlock()
				if gone {
					close(done)
					return
				}
				time.Sleep(100 * time.Millisecond)
			}
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			_ = child.Process.Kill()
		}
	}
	systray.Quit()
}

// command is incentru.exe with args, run with no console window.
func (t *tray) command(args ...string) *exec.Cmd {
	cmd := exec.Command(t.incentru, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow, HideWindow: true}
	return cmd
}

// listen calls do each time another start of the tray signals the event name.
func (t *tray) listen(name string, do func()) {
	ev, err := windows.CreateEvent(nil, 0, 0, windows.StringToUTF16Ptr(name))
	if err != nil {
		log.Printf("the tray cannot listen for %s: %v", name, err)
		return
	}
	go func() {
		for {
			if s, err := windows.WaitForSingleObject(ev, windows.INFINITE); err != nil || s != windows.WAIT_OBJECT_0 {
				return
			}
			do()
		}
	}()
}

// signal sets the event name of the running tray.
func signal(name string) {
	ev, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, windows.StringToUTF16Ptr(name))
	if err != nil {
		fmt.Fprintln(os.Stderr, "no InCentru tray is running")
		return
	}
	defer windows.CloseHandle(ev)
	_ = windows.SetEvent(ev)
}
