// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/pairing"
)

// The values of INCENTRU_PAIR_CODE: when a server writes a pairing code to its log, for a server
// whose log is easier to open than a terminal. Without the setting it never does.
const (
	pairCodeOff = "off"
	// pairCodeFirstStart shows one while no app is paired with the server.
	pairCodeFirstStart = "first-start"
	// pairCodeEveryStart shows one at every start, to pair another app.
	pairCodeEveryStart = "every-start"
)

const (
	// pairCodesFor is how long after its start a server goes on making codes.
	pairCodesFor = time.Hour
	// pairCodeGap is the least time between two codes, however fast someone spends them.
	pairCodeGap = 30 * time.Second
)

// pairCodeLog writes pairing codes to a server's log until an app pairs.
type pairCodeLog struct {
	pair *pairing.Server
	name string // the server's
	// address is where apps reach the server, when its owner said so.
	address string
	out     io.Writer
	now     func() time.Time
	tick    <-chan time.Time
}

// pairCodeMode reads INCENTRU_PAIR_CODE.
func pairCodeMode(getenv func(string) string) (string, error) {
	switch v := strings.ToLower(strings.TrimSpace(getenv("INCENTRU_PAIR_CODE"))); v {
	case "", pairCodeOff:
		return pairCodeOff, nil
	case pairCodeFirstStart, pairCodeEveryStart:
		return v, nil
	default:
		return pairCodeOff, fmt.Errorf("INCENTRU_PAIR_CODE is %s, %s or %s, not %q", pairCodeFirstStart, pairCodeEveryStart, pairCodeOff, v)
	}
}

// pairAddress is INCENTRU_PAIR_ADDRESS, where apps reach this server, with its port; "" when it
// is not set.
func pairAddress(getenv func(string) string) string {
	a := strings.TrimSpace(getenv("INCENTRU_PAIR_ADDRESS"))
	if a == "" {
		return ""
	}
	if _, _, err := net.SplitHostPort(a); err == nil {
		return a
	}
	return net.JoinHostPort(strings.Trim(a, "[]"), strconv.Itoa(pairing.DefaultPort))
}

// run shows a code as mode says, and a new one when it expires or an attempt spends it, until an
// app pairs, pairCodesFor has passed or ctx ends.
func (l pairCodeLog) run(ctx context.Context, mode string) {
	before := l.pair.Apps()
	if mode == pairCodeOff || (mode == pairCodeFirstStart && len(before) > 0) {
		return
	}
	start := l.now()
	var made time.Time
	for {
		for _, a := range l.pair.Apps() {
			if !hasApp(before, a) {
				fmt.Fprintf(l.out, "Paired with %s.\n", a.Name)
				return
			}
		}
		if now := l.now(); !l.pair.Pending() {
			switch {
			case now.Sub(start) >= pairCodesFor:
				fmt.Fprintln(l.out, "No app paired. Restart incentru to get a new pairing code.")
				return
			case made.IsZero() || now.Sub(made) >= pairCodeGap:
				if err := l.show(!made.IsZero()); err != nil {
					fmt.Fprintf(l.out, "A pairing code cannot be made: %v\n", err)
					return
				}
				made = now
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-l.tick:
		}
	}
}

// show makes a code and writes how to use it.
func (l pairCodeLog) show(again bool) error {
	code, _, err := l.pair.NewCode(pairing.RightsFull)
	if err != nil {
		return err
	}
	var b strings.Builder
	if again {
		b.WriteString("\nThe last code expired or was used. ")
	} else {
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "Pairing code for %s:\n\n    %s\n\n", l.name, pairing.ShowCode(code))
	b.WriteString("In the incentru app on your computer, open Settings, Server and team, Connect to a server.\n")
	if l.address != "" {
		fmt.Fprintf(&b, "Type the address %s and the code, or paste this link into the address box:\n    %s\n",
			l.address, pairLink(l.address, code, l.pair.Fingerprint()))
	} else {
		b.WriteString("Type this machine's address on your network and the code.\n")
	}
	b.WriteString("The code works once, for 10 minutes. Whoever has it can use every system on this server.\n")
	fmt.Fprintf(&b, "The app shows this server's key under Details: %s\n\n", pairing.ShowFingerprint(l.pair.Fingerprint()))
	_, err = io.WriteString(l.out, b.String())
	return err
}

// logPairCodes runs a pairCodeLog for a server as its settings say.
func logPairCodes(ctx context.Context, pair *pairing.Server, name string, out, stderr io.Writer, getenv func(string) string) {
	mode, err := pairCodeMode(getenv)
	if err != nil {
		fmt.Fprintf(stderr, "incentru: %v; no pairing code is shown\n", err)
	}
	if mode == pairCodeOff {
		return
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	pairCodeLog{pair: pair, name: name, address: pairAddress(getenv), out: out, now: time.Now, tick: tick.C}.run(ctx, mode)
}
