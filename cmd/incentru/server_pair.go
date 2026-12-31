// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"rsc.io/qr"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/pairing"
)

// serviceDir is the state directory of the service installed here, for the commands that ask
// it something with its launch key, which only an administrator may read.
func serviceDir(command string, stderr io.Writer) (string, int, bool) {
	if !isAdmin() && !runsInContainer() {
		return "", complain(stderr, 2, "run '%s' %s", command, adminHow), false
	}
	dir, ok := installedServerDir()
	if !ok {
		return "", complain(stderr, 1, "incentru is not installed as a service on this machine: run '%s' first",
			asAdmin("incentru server install")), false
	}
	return dir, 0, true
}

// pairLink is the link that carries everything the app needs to pair: it can be pasted into
// the app's Connect to a server box, or scanned.
func pairLink(address, code, fingerprint string) string {
	q := url.Values{"address": {address}, "code": {code}, "key": {fingerprint}}
	return "incentru://pair?" + q.Encode()
}

func serverPair(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("server pair", flag.ContinueOnError)
	flags.SetOutput(stderr)
	showQR := flags.Bool("qr", false, "also show the pairing link as a QR code")
	approveOnly := flags.Bool("approve-only", false, "let the app only see and decide the changes waiting for approval")
	if code, ok := parseFlags(flags, args); !ok {
		return code
	}
	dir, code, ok := serviceDir("server pair", stderr)
	if !ok {
		return code
	}
	rights := "full"
	if *approveOnly {
		rights = pairing.RightsApprove
	}
	var pc client.PairCode
	if err := clientSend(ctx, dir, http.MethodPost, "/api/server/pair-code", map[string]string{"rights": rights}, &pc); err != nil {
		if strings.Contains(err.Error(), "401") {
			return complain(stderr, 1, "the service refused the request. Check that you are using the service’s state directory")
		}
		return complain(stderr, 1, "the service does not answer (%v): see '%s'", err, serverCommand("incentru server status"))
	}
	before, _ := pairedApps(ctx, dir)
	addresses := client.PrivateAddresses()
	if runsInContainer() {
		// The container's own addresses reach it from its host only.
		addresses = nil
		if a := pairAddress(os.Getenv); a != "" {
			if host, port, err := net.SplitHostPort(a); err == nil {
				addresses = []string{host}
				if n, err := strconv.Atoi(port); err == nil {
					pc.Port = n
				}
			}
		}
	}
	shown := make([]string, len(addresses))
	for i, a := range addresses {
		shown[i] = a
		if pc.Port != pairing.DefaultPort {
			shown[i] = net.JoinHostPort(a, strconv.Itoa(pc.Port))
		}
	}
	fmt.Fprintf(stdout, "Pairing code for %s:\n\n    %s\n\n", pc.Name, pairing.ShowCode(pc.Code))
	fmt.Fprintln(stdout, "In the incentru app on your computer, open Settings, Server and team, Connect to a server,")
	and := "and type"
	if discoveryOn(dir) && !runsInContainer() {
		fmt.Fprintf(stdout, "pick %s under On this network and type the code. If it isn't listed,\n", pc.Name)
		and = "type"
	}
	switch len(shown) {
	case 0:
		fmt.Fprintf(stdout, "%s this server's address and the code. The app reaches it on port %d.\n", and, pc.Port)
	case 1:
		fmt.Fprintf(stdout, "%s the address %s and the code.\n", and, shown[0])
	default:
		fmt.Fprintf(stdout, "%s one of these addresses and the code: %s.\n", and, strings.Join(shown, ", "))
	}
	fmt.Fprintln(stdout, "The code works once, for 10 minutes.")
	if *approveOnly {
		fmt.Fprintln(stdout, "This app will only be able to see and decide changes.")
	}
	if len(addresses) > 0 {
		link := pairLink(net.JoinHostPort(addresses[0], strconv.Itoa(pc.Port)), pc.Code, pc.Fingerprint)
		fmt.Fprintf(stdout, "\nOr paste this link into the address box:\n    %s\n", link)
		if *showQR {
			if q, err := qr.Encode(link, qr.M); err == nil {
				fmt.Fprint(stdout, "\n"+terminalQR(q))
			}
		}
	}
	fmt.Fprintf(stdout, "\nThe app shows this server's key under Details: %s\n\n", pairing.ShowFingerprint(pc.Fingerprint))
	fmt.Fprintln(stdout, "Waiting for the app... (Ctrl-C stops waiting; the code still works)")

	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return 0
		case <-tick.C:
		}
		if time.Now().After(pc.Expires) {
			fmt.Fprintf(stdout, "The code expired. Run '%s' for a new one.\n", serverCommand("incentru server pair"))
			return 1
		}
		apps, err := pairedApps(ctx, dir)
		if err != nil {
			continue
		}
		for _, a := range apps {
			if a.Paired.After(time.Now().Add(-pairing.CodeLife)) && !hasApp(before, a) {
				fmt.Fprintf(stdout, "Paired with %s.\n", a.Name)
				return 0
			}
		}
	}
}

func hasApp(list []pairing.App, a pairing.App) bool {
	for _, b := range list {
		if b.Fingerprint == a.Fingerprint && b.Paired.Equal(a.Paired) {
			return true
		}
	}
	return false
}

func pairedApps(ctx context.Context, dir string) ([]pairing.App, error) {
	var out struct {
		Apps []pairing.App `json:"apps"`
	}
	err := clientRequest(ctx, dir, http.MethodGet, "/api/server/apps", &out)
	return out.Apps, err
}

// terminalQR draws a QR code with half-block characters, two rows of modules a line, with the
// quiet zone around it.
func terminalQR(q *qr.Code) string {
	const quiet = 2
	dark := func(x, y int) bool {
		if x < 0 || y < 0 || x >= q.Size || y >= q.Size {
			return false
		}
		return q.Black(x, y)
	}
	var b strings.Builder
	for y := -quiet; y < q.Size+quiet; y += 2 {
		for x := -quiet; x < q.Size+quiet; x++ {
			top, bottom := dark(x, y), dark(x, y+1)
			switch {
			case top && bottom:
				b.WriteString(" ")
			case top:
				b.WriteString("▄")
			case bottom:
				b.WriteString("▀")
			default:
				b.WriteString("█")
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}

func serverApps(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("server apps", flag.ContinueOnError)
	flags.SetOutput(stderr)
	if code, ok := parseFlags(flags, args); !ok {
		return code
	}
	dir, code, ok := serviceDir("server apps", stderr)
	if !ok {
		return code
	}
	apps, err := pairedApps(ctx, dir)
	if err != nil {
		return complain(stderr, 1, "the service does not answer (%v)", err)
	}
	if len(apps) == 0 {
		fmt.Fprintf(stdout, "No app is paired with this server. Run '%s' to pair one.\n", serverCommand("incentru server pair"))
		return 0
	}
	for _, a := range apps {
		rights := "full"
		if a.ApprovesOnly() {
			rights = "approves only"
		}
		fmt.Fprintf(stdout, "%s  (%s, paired %s)\n", a.Name, rights, a.Paired.Local().Format("2 Jan 2006 15:04"))
	}
	return 0
}

// serverRights is `incentru server rights NAME approve|full`.
func serverRights(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("server rights", flag.ContinueOnError)
	flags.SetOutput(stderr)
	if err := flags.Parse(args); err != nil {
		return 2
	}
	words := flags.Args()
	if len(words) < 2 {
		return complain(stderr, 2, "give the app's name, as 'server apps' lists it, then approve or full")
	}
	name, given := strings.Join(words[:len(words)-1], " "), words[len(words)-1]
	rights, err := pairing.ParseRights(given)
	if err != nil || given == "" {
		return complain(stderr, 2, "the rights are approve (only see and decide changes) or full, not %q", given)
	}
	dir, code, ok := serviceDir("server rights", stderr)
	if !ok {
		return code
	}
	var out struct {
		Changed bool `json:"changed"`
	}
	body := map[string]string{"name": name, "rights": pairing.App{Rights: rights}.RightsName()}
	if err := clientSend(ctx, dir, http.MethodPost, "/api/server/rights", body, &out); err != nil {
		return complain(stderr, 1, "the service does not answer (%v)", err)
	}
	if !out.Changed {
		return complain(stderr, 1, "no app named %q is paired with this server", name)
	}
	if rights == pairing.RightsApprove {
		fmt.Fprintf(stdout, "%s can now only see and decide changes on this server.\n", name)
	} else {
		fmt.Fprintf(stdout, "%s can now do everything on this server.\n", name)
	}
	return 0
}

func serverUnpair(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("server unpair", flag.ContinueOnError)
	flags.SetOutput(stderr)
	if err := flags.Parse(args); err != nil {
		return 2
	}
	name := strings.Join(flags.Args(), " ")
	if name == "" {
		return complain(stderr, 2, "give the app's name, as 'server apps' lists it")
	}
	dir, code, ok := serviceDir("server unpair", stderr)
	if !ok {
		return code
	}
	var out struct {
		Removed bool `json:"removed"`
	}
	if err := clientSend(ctx, dir, http.MethodPost, "/api/server/unpair", map[string]string{"name": name}, &out); err != nil {
		return complain(stderr, 1, "the service does not answer (%v)", err)
	}
	if !out.Removed {
		return complain(stderr, 1, "no app named %q is paired with this server", name)
	}
	fmt.Fprintf(stdout, "%s can no longer reach this server.\n", name)
	return 0
}
