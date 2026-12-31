// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"html"
	"slices"
	"time"

	"github.com/godbus/dbus/v5"
)

// aloneWait is how long the button of a notification works when the app runs nothing else.
const aloneWait = 5 * time.Minute

// tellAlone shows text as a notification with a button that opens link, when there is one, and
// waits until the notification is gone, as the button only works while this process runs.
func tellAlone(text, button, link string) error {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return err
	}
	defer conn.Close()
	service := conn.Object(notifyName, notifyPath)
	var can []string
	if err := service.Call(notifyName+".GetCapabilities", 0).Store(&can); err == nil && slices.Contains(can, "body-markup") {
		text = html.EscapeString(text)
	}
	if err := conn.AddMatchSignal(dbus.WithMatchSender(notifyName), dbus.WithMatchInterface(notifyName), dbus.WithMatchObjectPath(notifyPath)); err != nil {
		return err
	}
	signals := make(chan *dbus.Signal, 16)
	conn.Signal(signals)
	actions := []string{}
	if link != "" {
		actions = []string{"default", button, "open", button}
	}
	var id uint32
	if err := service.Call(notifyName+".Notify", 0, "InCentru", uint32(0), "", "InCentru", text, actions,
		map[string]dbus.Variant{}, int32(-1)).Store(&id); err != nil {
		return err
	}
	if link == "" {
		return nil
	}
	limit := time.After(aloneWait)
	for {
		select {
		case <-limit:
			return nil
		case s, ok := <-signals:
			if !ok {
				return nil
			}
			if len(s.Body) < 2 || s.Body[0] != id || !fromNotifier(conn, s.Sender) {
				continue
			}
			if s.Name == notifyName+".ActionInvoked" {
				openOutside(link)
			}
			return nil
		}
	}
}
