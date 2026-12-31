// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/client"
	"github.com/InCentru/incentru/internal/i18n"
)

// serverRelay is `incentru server relay`: with a relay key it lets the apps paired with this
// server reach it from other networks; `off` stops that; with nothing it says how it stands.
func serverRelay(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("server relay", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		fmt.Fprint(stderr, `Usage: incentru server relay [KEY | off]

Let the apps paired with this server reach it from anywhere, through a relay. Get a relay key
from InCentru Cloud or from whoever runs your own relay. The relay passes on encrypted traffic
it can't read; pairing still needs the same network. Apps paired earlier learn of the relay
the next time they reach this server on its own network.

  incentru server relay inr_...   use the relay of this key
  incentru server relay off       reach this server only on its own network again
  incentru server relay           say how this server stands with its relay
`)
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() > 1 {
		flags.Usage()
		return 2
	}
	dir, code, ok := relayServiceDir("server relay", stderr)
	if !ok {
		return code
	}
	var rv client.RelayView
	switch arg := flags.Arg(0); arg {
	case "":
		if err := clientRequest(ctx, dir, http.MethodGet, "/api/server/relay", &rv); err != nil {
			return relayFailed(stderr, err)
		}
		fmt.Fprintf(stdout, "Reachable from anywhere: %s\n", relayLine(i18n.English, rv))
		return 0
	case "off":
		if err := clientSend(ctx, dir, http.MethodDelete, "/api/server/relay", struct{}{}, &rv); err != nil {
			return relayFailed(stderr, err)
		}
		fmt.Fprintln(stdout, "Apps reach this server only on the same network again.")
		return 0
	default:
		in := map[string]string{"key": arg}
		if err := clientSendWithin(ctx, 20*time.Second, dir, http.MethodPost, "/api/server/relay", in, &rv); err != nil {
			return relayFailed(stderr, err)
		}
		fmt.Fprintf(stdout, "Apps paired with this server can now reach it from anywhere, through %s.\n", rv.Host)
		fmt.Fprintln(stdout, "The relay passes on encrypted traffic it can't read.")
		fmt.Fprintln(stdout, "Apps paired earlier learn of the relay the next time they reach this server on its own network.")
		return 0
	}
}

// relayServiceDir finds the installed service's state directory; tests point it elsewhere.
var relayServiceDir = serviceDir

func relayFailed(stderr io.Writer, err error) int {
	var cerr *clientError
	if errors.As(err, &cerr) {
		if strings.HasPrefix(cerr.Status, "401") {
			return complain(stderr, 1, "the service refused the request. Check that you are using the service’s state directory")
		}
		if cerr.Message != "" {
			return complain(stderr, 1, "%s", cerr.Message)
		}
	}
	return complain(stderr, 1, "the service did not answer: %v", err)
}

// relayLine says in one line how the server stands with its relay.
func relayLine(lang string, rv client.RelayView) string {
	switch {
	case !rv.On:
		return i18n.T(lang, "off")
	case rv.Connected:
		return i18n.T(lang, "through %s, connected", rv.Host)
	case rv.Error != "":
		return i18n.T(lang, "through %s, not connected since %s: %s", rv.Host, rv.Since.Local().Format(time.DateTime), rv.Error)
	default:
		return i18n.T(lang, "through %s, connecting", rv.Host)
	}
}
