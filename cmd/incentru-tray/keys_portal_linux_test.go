// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/prop"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/local"
)

// fakePortal is a desktop's portal on a bus of the test's own.
type fakePortal struct {
	conn    *dbus.Conn
	mu      sync.Mutex
	app     string
	answer  uint32 // to BindShortcuts: 0 yes, 1 the person said no
	asked   []portalShortcut
	session dbus.ObjectPath
	closed  chan bool
}

func (p *fakePortal) Register(app string, _ map[string]dbus.Variant) *dbus.Error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.app = app
	return nil
}

func (p *fakePortal) respond(sender dbus.Sender, options map[string]dbus.Variant, code uint32, results map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
	name := strings.ReplaceAll(strings.TrimPrefix(string(sender), ":"), ".", "_")
	path := dbus.ObjectPath(portalPath + "/request/" + name + "/" + options["handle_token"].Value().(string))
	// Before the call returns, as a portal may.
	_ = p.conn.Emit(path, portalRequest+".Response", code, results)
	return path, nil
}

func (p *fakePortal) CreateSession(options map[string]dbus.Variant, sender dbus.Sender) (dbus.ObjectPath, *dbus.Error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.app == "" {
		return "", dbus.NewError("org.freedesktop.portal.Error.NotAllowed", []any{"An app id is required"})
	}
	p.session = dbus.ObjectPath(portalPath + "/session/one")
	_ = p.conn.Export(closer{p.closed}, p.session, portalSession)
	return p.respond(sender, options, 0, map[string]dbus.Variant{"session_handle": dbus.MakeVariant(string(p.session))})
}

func (p *fakePortal) BindShortcuts(_ dbus.ObjectPath, asked []portalShortcut, _ string, options map[string]dbus.Variant, sender dbus.Sender) (dbus.ObjectPath, *dbus.Error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked = asked
	given := []portalShortcut{{"copy-safe", map[string]dbus.Variant{"trigger_description": dbus.MakeVariant("Press Ctrl+Alt+Shift+C")}},
		{"names-back", map[string]dbus.Variant{}}}
	return p.respond(sender, options, p.answer, map[string]dbus.Variant{"shortcuts": dbus.MakeVariant(given)})
}

type closer struct{ closed chan bool }

func (c closer) Close() *dbus.Error { c.closed <- true; return nil }

// busConfig is a bus that starts no program by itself, such as this computer's own portal.
const busConfig = `<!DOCTYPE busconfig PUBLIC "-//freedesktop//DTD D-Bus Bus Configuration 1.0//EN" "http://www.freedesktop.org/standards/dbus/1.0/busconfig.dtd">
<busconfig><type>session</type><listen>unix:tmpdir=/tmp</listen><policy context="default">
<allow send_destination="*" eavesdrop="true"/><allow eavesdrop="true"/><allow own="*"/></policy></busconfig>`

// testBus is a session bus of the test's own.
func testBus(t *testing.T) *dbus.Conn {
	t.Helper()
	if _, err := exec.LookPath("dbus-daemon"); err != nil {
		t.Skip("no dbus-daemon here")
	}
	config := filepath.Join(t.TempDir(), "bus.conf")
	if err := os.WriteFile(config, []byte(busConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("dbus-daemon", "--config-file="+config, "--nofork", "--print-address")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	address, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", strings.TrimSpace(address))
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

func (p *fakePortal) serve(t *testing.T) {
	t.Helper()
	for _, iface := range []string{portalShortcuts, portalRegistry} {
		if err := p.conn.Export(p, portalPath, iface); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := prop.Export(p.conn, portalPath, prop.Map{portalShortcuts: {"version": {Value: uint32(1)}}}); err != nil {
		t.Fatal(err)
	}
	if r, err := p.conn.RequestName(portalName, dbus.NameFlagDoNotQueue); err != nil || r != dbus.RequestNameReplyPrimaryOwner {
		t.Fatal(r, err)
	}
}

func TestPortalShortcuts(t *testing.T) {
	bus := testBus(t)
	safe, _ := local.ParseKeys("Ctrl+Alt+Shift+C")
	back, _ := local.ParseKeys("Ctrl+Cmd+F5")
	presses, tokens := make(chan string, 4), make(chan string, 4)
	keys := &portalKeys{text: func(k string) string { return english[k] }, activated: func(s string) { tokens <- s }, answerIn: 5 * time.Second}
	press := func(what string) { presses <- what }
	if s := keys.bind(safe, back, press); s.State != client.ShortcutsUnsupported {
		t.Fatalf("with no portal: %+v", s)
	}
	p := &fakePortal{conn: bus, answer: 1, closed: make(chan bool, 1)}
	p.serve(t)
	if s := keys.bind(safe, back, press); s.State != client.ShortcutsRefused {
		t.Fatalf("when the person says no: %+v", s)
	}
	p.mu.Lock()
	p.answer = 0
	p.mu.Unlock()
	if s := keys.bind(safe, back, press); s.State != client.ShortcutsOn || s.Safe != "Press Ctrl+Alt+Shift+C" || s.Back != "" {
		t.Fatalf("got %+v", s)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.app != "incentru" || len(p.asked) != 2 || p.asked[0].Options["preferred_trigger"].Value() != "CTRL+ALT+SHIFT+c" ||
		p.asked[1].Options["preferred_trigger"].Value() != "CTRL+LOGO+F5" || p.asked[0].Options["description"].Value() != "Make what I copied safe" {
		t.Fatalf("asked as %q for %v", p.app, p.asked)
	}
	// Another program's signal is no key press, and neither is one for another session.
	other, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	activated := func(c *dbus.Conn, session dbus.ObjectPath, id string) {
		if err := c.Emit(portalPath, portalShortcuts+".Activated", session, id, uint64(1),
			map[string]dbus.Variant{"activation_token": dbus.MakeVariant("token")}); err != nil {
			t.Fatal(err)
		}
	}
	activated(other, p.session, "copy-safe")
	activated(bus, portalPath+"/session/two", "copy-safe")
	activated(bus, p.session, "names-back")
	select {
	case what := <-presses:
		if what != copyBack || <-tokens != "token" || len(presses) != 0 {
			t.Fatalf("pressed %q", what)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the shortcut did nothing")
	}
	keys.unbind()
	select {
	case <-p.closed:
	case <-time.After(5 * time.Second):
		t.Fatal("the portal's session is still open")
	}
}
