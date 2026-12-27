// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/pairing"
	"github.com/InCentru/incentru/internal/relay"
)

const relayUsage = `Usage: incentru relay [options]
       incentru relay key [--new] [options]

Run a relay, through which apps reach the servers they are paired with from other networks.
The relay joins encrypted connections it can't read. It serves plain HTTP: put a proxy that
serves HTTPS in front of it, such as Caddy.

With no --authority, the relay has one relay key, made on first start and kept in the state
folder; any server given the key may use the relay. "incentru relay key" prints it, and
"incentru relay key --new" replaces it: servers with the old key are dropped within ten minutes.

Options:
`

// runRelay is `incentru relay`.
func runRelay(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	keyCommand := len(args) > 0 && args[0] == "key"
	if keyCommand {
		args = args[1:]
	}
	flags := flag.NewFlagSet("relay", flag.ContinueOnError)
	flags.SetOutput(stderr)
	listen := flags.String("listen", ":8090", "the address and port to serve on")
	publicURL := flags.String("public-url", "", "the address servers and apps reach the relay at, such as https://relay.example.org")
	dir := flags.String("state-dir", "", "the folder for the relay key (default: relay in incentru's state folder)")
	authority := flags.String("authority", "", "a web service that decides which servers may use the relay, in place of one relay key")
	secretFile := flags.String("authority-secret-file", "", "a file holding the bearer token for --authority")
	renew := flags.Bool("new", false, "with key: replace the relay key")
	flags.Usage = func() {
		fmt.Fprint(stderr, relayUsage)
		flags.PrintDefaults()
	}
	if code, ok := parseFlags(flags, args); !ok {
		return code
	}
	if flags.NArg() > 0 {
		flags.Usage()
		return 2
	}
	if *publicURL != "" {
		if _, ok := pairing.RelayURL(*publicURL); !ok {
			return complain(stderr, 2, "--public-url must start with https:// (http:// only for this machine)")
		}
	}
	base, folder := *dir, "."
	if base == "" {
		base, folder = stateDir("", getenv), "relay"
	}
	if keyCommand {
		st, err := relay.LoadStatic(base, folder, *publicURL, *renew)
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		fmt.Fprintf(stdout, "Give this relay key to the servers that may use the relay:\n\n    %s\n\n", st.Key())
		fmt.Fprintf(stdout, "On each server:\n\n    %s\n", asAdmin("incentru server relay "+st.Key().String()))
		return 0
	}
	if *renew {
		return complain(stderr, 2, "--new goes with \"incentru relay key\"")
	}

	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	rl := &relay.Relay{PublicURL: *publicURL, Log: log}
	switch {
	case *authority != "":
		if *secretFile == "" {
			return complain(stderr, 2, "--authority needs --authority-secret-file")
		}
		raw, err := os.ReadFile(*secretFile)
		if err != nil {
			return complain(stderr, 1, "the authority's secret cannot be read: %v", err)
		}
		secret := strings.TrimSpace(string(raw))
		if secret == "" {
			return complain(stderr, 1, "%s is empty", *secretFile)
		}
		rl.Authority = &relay.HTTPAuthority{URL: *authority, Secret: secret}
	default:
		st, err := relay.LoadStatic(base, folder, *publicURL, false)
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		rl.Authority = st
		fmt.Fprintf(stderr, "Servers use this relay with the key that \"incentru relay key --state-dir %s\" prints.\n", filepath.Join(base, folder))
	}
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		return complain(stderr, 1, "the relay cannot listen on %s: %v", *listen, err)
	}
	srv := &http.Server{
		Handler:           rl,
		ReadHeaderTimeout: 10 * time.Second,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	log.Info("relay listening", "address", ln.Addr().String())
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	select {
	case err := <-done:
		return complain(stderr, 1, "the relay stopped: %v", err)
	case <-ctx.Done():
	}
	shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shut); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		log.Warn("the relay did not stop cleanly", "error", err)
	}
	return 0
}
