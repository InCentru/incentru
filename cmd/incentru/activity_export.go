// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/siem"
)

const activityExportUsage = `Usage: incentru activity export [--state-dir DIR] [--format jsonl|cef] [--after SEQ]
                                [--output FILE | --syslog URL [--syslog-ca FILE] ...]
                                [--follow [--cursor FILE] [--interval DUR]]

Write the activity log for a SIEM: names and counts, never values. jsonl writes each entry's line
as the log holds it, so the chain can be checked again from the copy; cef writes ArcSight Common
Event Format. Events go to standard output, a file (appended to) or a syslog server: tls://HOST
(port 6514), tcp://HOST (601) or udp://HOST (514).

Each entry is checked against the one before it. When one does not follow on, an alert event goes
before it and the problem is printed; the export then carries on, and ends with exit status 1.
With --follow the command keeps running and sends new entries as they are written; --cursor keeps
the last entry sent in a file, so a restart sends only what is new. It waits for the next entry
before judging an unreadable line. It skips a cut write when the entries still fit together and
catches up from the dated files when someone starts a new log.

`

func runActivityExport(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	flags := flag.NewFlagSet("activity export", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dir := flags.String("state-dir", "", stateDirHelp)
	format := flags.String("format", "jsonl", "`jsonl` or cef")
	after := flags.Uint64("after", 0, "start after entry `SEQ`, the last one already exported")
	output := flags.String("output", "", "append events to `FILE` instead of standard output")
	syslogURL := flags.String("syslog", "", "send events to a syslog server at `URL`: tls://HOST[:PORT], tcp://HOST[:PORT] or udp://HOST[:PORT]")
	ca := flags.String("syslog-ca", "", "PEM `FILE` of the certificates that may sign the syslog server's (default: the system's)")
	cert := flags.String("syslog-cert", "", "PEM `FILE` of this machine's certificate, for a server that asks for one")
	key := flags.String("syslog-key", "", "PEM `FILE` of the key of --syslog-cert")
	serverName := flags.String("syslog-server-name", "", "the `NAME` the server's certificate must hold (default: the URL's host)")
	follow := flags.Bool("follow", false, "keep running and send new entries as they are written")
	cursor := flags.String("cursor", "", "with --follow, keep the last entry sent in `FILE` and start after it")
	interval := flags.Duration("interval", 2*time.Second, "with --follow, how often to look for new entries")
	flags.Usage = func() {
		fmt.Fprint(stderr, activityExportUsage)
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	usageErr := func(msg string) int {
		fmt.Fprintf(stderr, "incentru activity export: %s\n", msg)
		return 2
	}
	f, err := siem.ParseFormat(*format)
	switch {
	case flags.NArg() > 0:
		flags.Usage()
		return 2
	case err != nil:
		return usageErr(err.Error())
	case *output != "" && *syslogURL != "":
		return usageErr("give --output or --syslog, not both")
	case *syslogURL == "" && (*ca != "" || *cert != "" || *key != "" || *serverName != ""):
		return usageErr("the --syslog-* options need --syslog")
	case *syslogURL != "" && !strings.HasPrefix(strings.ToLower(*syslogURL), "tls://") && (*ca != "" || *cert != "" || *key != "" || *serverName != ""):
		return usageErr("certificates are only used with a tls:// address")
	case *cursor != "" && !*follow:
		return usageErr("--cursor needs --follow")
	case *cursor != "" && *after > 0:
		return usageErr("give --cursor or --after, not both")
	case *interval <= 0:
		return usageErr("--interval must be more than 0")
	}

	host, _ := os.Hostname()
	var out siem.Sink
	switch {
	case *syslogURL != "":
		var cfg *tls.Config
		if strings.HasPrefix(strings.ToLower(*syslogURL), "tls://") {
			if cfg, err = siem.TLSConfig(*ca, *cert, *key, *serverName); err != nil {
				fmt.Fprintf(stderr, "incentru activity export: %v\n", err)
				return 1
			}
		}
		s, err := siem.NewSyslog(*syslogURL, cfg, host)
		if err != nil {
			return usageErr(err.Error())
		}
		out = s
	case *output != "" && *output != "-":
		w, err := siem.OpenFile(*output)
		if err != nil {
			fmt.Fprintf(stderr, "incentru activity export: %v\n", err)
			return 1
		}
		out = w
	default:
		out = &siem.Writer{W: stdout}
	}
	defer out.Close()

	fl := &siem.Follower{
		Path:     filepath.Join(stateDir(*dir, getenv), activity.File),
		Format:   f,
		Host:     host,
		Out:      out,
		From:     siem.Cursor{Seq: *after},
		Interval: *interval,
		Alertf: func(a siem.Alert) {
			fmt.Fprintf(stderr, "incentru activity export: %s\n", a)
		},
	}
	if *cursor != "" {
		if fl.From, err = siem.ReadCursor(*cursor); err != nil {
			fmt.Fprintf(stderr, "incentru activity export: %v\n", err)
			return 1
		}
		fl.CursorFile = *cursor
	}
	if *follow {
		err = fl.Run(ctx)
	} else {
		err = fl.Once(ctx)
	}
	if err != nil {
		fmt.Fprintf(stderr, "incentru activity export: %v\n", err)
		return 1
	}
	if fl.Alerts > 0 {
		return 1
	}
	return 0
}
