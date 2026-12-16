// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"html"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/godbus/dbus/v5"

	"github.com/InCentru/incentru/internal/client"
)

// Notifications on Linux go to the desktop's notification service over D-Bus, with an Approve
// and an Open button; a click on a button comes back to this app.

const (
	notifyName = "org.freedesktop.Notifications"
	notifyPath = "/org/freedesktop/Notifications"
)

var notifier struct {
	once   sync.Once
	conn   *dbus.Conn
	markup bool // the service reads the text as markup
	mu     sync.Mutex
	shown  map[uint32]client.Notice
}

// notify shows n with its buttons.
func (a *app) notify(n client.Notice) {
	notifier.once.Do(func() { a.listenNotifications() })
	if notifier.conn == nil {
		return
	}
	a.mu.Lock()
	st := a.st
	a.mu.Unlock()
	actions := []string{"default", label(st, "open_n")}
	if n.ApproveID != "" {
		actions = append(actions, "approve", label(st, "approve"))
	}
	actions = append(actions, "open", label(st, "open_n"))
	hints := map[string]dbus.Variant{"desktop-entry": dbus.MakeVariant("incentru")}
	icon := filepath.Join(dataHome(), "icons", "hicolor", "256x256", "apps", "incentru.png")
	if _, err := os.Stat(icon); err != nil {
		icon = ""
	}
	body := n.Body
	if notifier.markup {
		body = html.EscapeString(body) // names an AI tool gives itself are text, not markup
	}
	var id uint32
	err := notifier.conn.Object(notifyName, notifyPath).Call(notifyName+".Notify", 0,
		"incentru", uint32(0), icon, n.Title, body, actions, hints, int32(-1)).Store(&id)
	if err != nil {
		log.Printf("the notification could not be shown: %v", err)
		return
	}
	notifier.mu.Lock()
	notifier.shown[id] = n
	notifier.mu.Unlock()
}

// listenNotifications connects to the notification service and carries out the buttons the
// owner clicks.
func (a *app) listenNotifications() {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		log.Printf("notifications cannot be shown: %v", err)
		return
	}
	notifier.conn, notifier.shown = conn, map[uint32]client.Notice{}
	var can []string
	if err := conn.Object(notifyName, notifyPath).Call(notifyName+".GetCapabilities", 0).Store(&can); err == nil {
		notifier.markup = slices.Contains(can, "body-markup")
	}
	_ = conn.AddMatchSignal(dbus.WithMatchSender(notifyName), dbus.WithMatchInterface(notifyName), dbus.WithMatchObjectPath(notifyPath))
	signals := make(chan *dbus.Signal, 16)
	conn.Signal(signals)
	go func() {
		for s := range signals {
			if len(s.Body) < 2 || !fromNotifier(conn, s.Sender) {
				continue
			}
			id, _ := s.Body[0].(uint32)
			notifier.mu.Lock()
			n, ok := notifier.shown[id]
			if s.Name == notifyName+".NotificationClosed" {
				delete(notifier.shown, id)
			}
			notifier.mu.Unlock()
			if !ok || s.Name != notifyName+".ActionInvoked" {
				continue
			}
			switch action, _ := s.Body[1].(string); action {
			case "approve":
				if n.ApproveID != "" {
					go a.approve(n.ApproveID)
				}
			case "default", "open":
				a.start()
				go a.open(n.Route)
			}
		}
	}()
}

// fromNotifier says sender is the notification service: any program on the session bus could
// send a signal that looks like a click on Approve.
func fromNotifier(conn *dbus.Conn, sender string) bool {
	var owner string
	err := conn.BusObject().Call("org.freedesktop.DBus.GetNameOwner", 0, notifyName).Store(&owner)
	return err == nil && sender != "" && sender == owner
}

// dataHome is where this user's applications and icons go.
func dataHome() string {
	if d := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(d) {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share")
}
