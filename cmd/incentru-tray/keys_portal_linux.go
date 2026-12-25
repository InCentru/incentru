// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/local"
)

// On Wayland an app cannot take keys itself. It asks the desktop's portal, which may ask the
// person, and may give other keys than those asked for.

const (
	portalName      = "org.freedesktop.portal.Desktop"
	portalPath      = "/org/freedesktop/portal/desktop"
	portalShortcuts = "org.freedesktop.portal.GlobalShortcuts"
	portalRequest   = "org.freedesktop.portal.Request"
	portalSession   = "org.freedesktop.portal.Session"
	portalRegistry  = "org.freedesktop.host.portal.Registry"

	// appName is the app's desktop entry, incentru.desktop, by which the portal knows it.
	appName = "incentru"
)

// portalIDs are the names the portal knows the two shortcuts by.
var portalIDs = map[string]string{"copy-safe": copySafe, "names-back": copyBack}

var errPortalRefused = errors.New("the desktop refused")

// portalKeys are the shortcuts the desktop's portal gives.
type portalKeys struct {
	// text gives the words that say what a shortcut does, as the portal's dialog shows them.
	text func(key string) string
	// activated is told the token that lets the app show a window after a shortcut; it may be nil.
	activated func(token string)
	// answerIn is how long the person has to answer the portal's dialog.
	answerIn time.Duration

	mu      sync.Mutex
	conn    *dbus.Conn
	session dbus.ObjectPath
}

type portalShortcut struct {
	ID      string
	Options map[string]dbus.Variant
}

func (p *portalKeys) bind(safe, back local.Keys, press func(what string)) client.ShortcutState {
	p.unbind()
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		log.Printf("the desktop's shortcuts cannot be asked for: %v", err)
		return client.ShortcutState{State: client.ShortcutsUnsupported}
	}
	state, session, err := p.ask(conn, safe, back, press)
	if err != nil {
		log.Printf("the desktop gave no shortcuts: %v", err)
		conn.Close()
		if errors.Is(err, errPortalRefused) {
			return client.ShortcutState{State: client.ShortcutsRefused}
		}
		return client.ShortcutState{State: client.ShortcutsUnsupported}
	}
	p.mu.Lock()
	p.conn, p.session = conn, session
	p.mu.Unlock()
	return state
}

func (p *portalKeys) unbind() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.conn != nil {
		p.conn.Object(portalName, p.session).Call(portalSession+".Close", 0)
		p.conn.Close()
		p.conn = nil
	}
}

func (p *portalKeys) ask(conn *dbus.Conn, safe, back local.Keys, press func(what string)) (client.ShortcutState, dbus.ObjectPath, error) {
	none := client.ShortcutState{}
	portal := conn.Object(portalName, portalPath)
	if _, err := portal.GetProperty(portalShortcuts + ".version"); err != nil {
		return none, "", err
	}
	// The portal knows an app outside a sandbox by its desktop entry. One without this call may
	// find it in another way.
	portal.Call(portalRegistry+".Register", 0, appName, map[string]dbus.Variant{})

	if err := conn.AddMatchSignal(dbus.WithMatchSender(portalName), dbus.WithMatchInterface(portalRequest)); err != nil {
		return none, "", err
	}
	if err := conn.AddMatchSignal(dbus.WithMatchSender(portalName), dbus.WithMatchInterface(portalShortcuts)); err != nil {
		return none, "", err
	}
	signals := make(chan *dbus.Signal, 32)
	conn.Signal(signals)

	got, err := p.request(conn, signals, 20*time.Second, func(token string) *dbus.Call {
		return portal.Call(portalShortcuts+".CreateSession", 0, map[string]dbus.Variant{
			"handle_token": dbus.MakeVariant(token), "session_handle_token": dbus.MakeVariant(token)})
	})
	if err != nil {
		return none, "", err
	}
	var session dbus.ObjectPath
	switch s := got["session_handle"].Value().(type) {
	case string:
		session = dbus.ObjectPath(s)
	case dbus.ObjectPath:
		session = s
	}
	if !session.IsValid() {
		return none, "", errors.New("the portal gave no session")
	}
	want := []portalShortcut{
		{"copy-safe", map[string]dbus.Variant{"description": dbus.MakeVariant(p.text("safe")), "preferred_trigger": dbus.MakeVariant(trigger(safe))}},
		{"names-back", map[string]dbus.Variant{"description": dbus.MakeVariant(p.text("back")), "preferred_trigger": dbus.MakeVariant(trigger(back))}},
	}
	got, err = p.request(conn, signals, p.answerIn, func(token string) *dbus.Call {
		return portal.Call(portalShortcuts+".BindShortcuts", 0, session, want, "", map[string]dbus.Variant{"handle_token": dbus.MakeVariant(token)})
	})
	if err != nil {
		return none, "", err
	}
	state := client.ShortcutState{State: client.ShortcutsOn}
	var given []portalShortcut
	if err := dbus.Store([]any{got["shortcuts"].Value()}, &given); err != nil || len(given) == 0 {
		return none, "", errPortalRefused
	}
	for _, g := range given {
		keys, _ := g.Options["trigger_description"].Value().(string)
		switch g.ID {
		case "copy-safe":
			state.Safe = keys
		case "names-back":
			state.Back = keys
		}
	}
	go p.listen(conn, signals, session, press)
	return state, session, nil
}

// request makes a call that the portal answers with a signal, and gives the answer. token names
// the request, so its answer is known even when it comes before the call returns.
func (p *portalKeys) request(conn *dbus.Conn, signals <-chan *dbus.Signal, wait time.Duration, call func(token string) *dbus.Call) (map[string]dbus.Variant, error) {
	token := fmt.Sprintf("incentru%d", time.Now().UnixNano())
	sender := strings.ReplaceAll(strings.TrimPrefix(conn.Names()[0], ":"), ".", "_")
	paths := map[dbus.ObjectPath]bool{dbus.ObjectPath(portalPath + "/request/" + sender + "/" + token): true}
	var path dbus.ObjectPath
	if err := call(token).Store(&path); err != nil {
		return nil, err
	}
	paths[path] = true
	late := time.After(wait)
	for {
		select {
		case s, open := <-signals:
			if !open {
				return nil, errors.New("the session bus closed")
			}
			if s.Name != portalRequest+".Response" || !paths[s.Path] || len(s.Body) < 2 || !fromPortal(conn, s.Sender) {
				continue
			}
			code, _ := s.Body[0].(uint32)
			results, _ := s.Body[1].(map[string]dbus.Variant)
			if code != 0 {
				return nil, errPortalRefused
			}
			return results, nil
		case <-late:
			return nil, errPortalRefused
		}
	}
}

// listen calls press for each shortcut pressed, until the connection closes.
func (p *portalKeys) listen(conn *dbus.Conn, signals <-chan *dbus.Signal, session dbus.ObjectPath, press func(what string)) {
	for s := range signals {
		if s.Name != portalShortcuts+".Activated" || len(s.Body) < 2 || !fromPortal(conn, s.Sender) {
			continue
		}
		of, _ := s.Body[0].(dbus.ObjectPath)
		id, _ := s.Body[1].(string)
		what := portalIDs[id]
		if of != session || what == "" {
			continue
		}
		if len(s.Body) > 3 && p.activated != nil {
			options, _ := s.Body[3].(map[string]dbus.Variant)
			token, _ := options["activation_token"].Value().(string)
			p.activated(token)
		}
		press(what)
	}
}

// fromPortal says sender is the desktop's portal: any program on the session bus could send a
// signal that looks like a shortcut.
func fromPortal(conn *dbus.Conn, sender string) bool {
	var owner string
	err := conn.BusObject().Call("org.freedesktop.DBus.GetNameOwner", 0, portalName).Store(&owner)
	return err == nil && sender != "" && sender == owner
}

// trigger writes k as the portal reads it, such as CTRL+ALT+SHIFT+c.
func trigger(k local.Keys) string {
	var parts []string
	for _, h := range []struct {
		on   bool
		name string
	}{{k.Ctrl, "CTRL"}, {k.Alt, "ALT"}, {k.Shift, "SHIFT"}, {k.Cmd, "LOGO"}} {
		if h.on {
			parts = append(parts, h.name)
		}
	}
	key := k.Key
	if len(key) == 1 {
		key = strings.ToLower(key)
	}
	return strings.Join(append(parts, key), "+")
}
