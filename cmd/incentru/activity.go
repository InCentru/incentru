// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/InCentru/incentru/internal/chain"
	"github.com/InCentru/incentru/internal/records"
)

const activityUsage = `Usage: incentru activity check [--state-dir DIR] [--json] [--head NAME:SEQ:HASH ...]
       incentru activity export [--format jsonl|cef] [--output FILE | --syslog URL] [--follow] ...

Check that this machine's activity record and lock refusal record were not changed. Each entry
holds the SHA-256 of the one before it, so a changed, removed or inserted entry shows. The newest
entries are only covered by a head kept somewhere else: keep a head this command prints, and
check it later with --head. "verify" is another name for "check".

Export writes the activity log for a SIEM, as JSON lines or CEF, to a file or a syslog server, and
with --follow keeps sending new entries. Run "incentru activity export --help" for its options.

`

// headFlag collects --head values.
type headFlag []string

func (h *headFlag) String() string     { return strings.Join(*h, ",") }
func (h *headFlag) Set(v string) error { *h = append(*h, v); return nil }

// runActivity runs `incentru activity`.
func runActivity(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) > 0 && args[0] == "export" {
		return runActivityExport(ctx, args[1:], stdout, stderr, getenv)
	}
	if len(args) == 0 || args[0] != "check" && args[0] != "verify" {
		if len(args) > 0 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help") {
			fmt.Fprint(stdout, activityUsage)
			return 0
		}
		fmt.Fprint(stderr, activityUsage)
		return 2
	}
	flags := flag.NewFlagSet("activity "+args[0], flag.ContinueOnError)
	flags.SetOutput(stderr)
	dir := flags.String("state-dir", "", stateDirHelp)
	asJSON := flags.Bool("json", false, "print the result as JSON")
	var heads headFlag
	flags.Var(&heads, "head", "a head printed earlier, `NAME:SEQ:HASH`, to check the record still holds it; repeatable")
	flags.Usage = func() {
		fmt.Fprint(stderr, activityUsage)
		flags.PrintDefaults()
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() > 0 {
		flags.Usage()
		return 2
	}
	var want []headWant
	for _, h := range heads {
		w, err := parseHead(h)
		if err != nil {
			fmt.Fprintf(stderr, "incentru activity check: --head %s: %v\n", h, err)
			return 2
		}
		want = append(want, w)
	}

	directory := stateDir(*dir, getenv)
	type checked struct {
		rec records.Record
		rep chain.Report
	}
	var all []checked
	ok := true
	for _, rec := range records.All {
		rep, err := records.Check(directory, rec)
		if err != nil {
			fmt.Fprintf(stderr, "incentru activity check: %s: %v\n", rec.Name, err)
			return 1
		}
		ok = ok && rep.Intact()
		all = append(all, checked{rec, rep})
	}
	reports := map[string]chain.Report{}
	for _, c := range all {
		reports[c.rec.Name] = c.rep
	}
	results := make([]string, len(want))
	for i, w := range want {
		matched, result, err := checkHead(directory, w.rec, w.seq, w.hash, reports[w.rec.Name])
		if err != nil {
			fmt.Fprintf(stderr, "incentru activity check: %s: %v\n", w.rec.Name, err)
			return 1
		}
		ok = ok && matched
		results[i] = result
	}

	if *asJSON {
		type jsonBreak struct {
			Seq     uint64 `json:"seq"`
			After   uint64 `json:"after"`
			File    string `json:"file"`
			Line    int    `json:"line"`
			Problem string `json:"problem"`
			Entry   string `json:"entry"`
			Before  string `json:"before,omitempty"`
		}
		type jsonHead struct {
			Seq  uint64 `json:"seq"`
			Hash string `json:"hash"`
		}
		type jsonRecord struct {
			Name      string     `json:"name"`
			File      string     `json:"file"`
			Intact    bool       `json:"intact"`
			Entries   int        `json:"entries"`
			First     uint64     `json:"first"`
			Last      uint64     `json:"last"`
			Unchained int        `json:"unchained"`
			Head      *jsonHead  `json:"head"`
			Break     *jsonBreak `json:"break"`
		}
		type jsonHeadResult struct {
			Head    string `json:"head"`
			Matches bool   `json:"matches"`
			Result  string `json:"result"`
		}
		out := struct {
			Records []jsonRecord     `json:"records"`
			Heads   []jsonHeadResult `json:"heads"`
		}{Records: []jsonRecord{}, Heads: []jsonHeadResult{}}
		for _, c := range all {
			r := jsonRecord{Name: c.rec.Name, File: c.rec.File, Intact: c.rep.Intact(), Entries: c.rep.Entries,
				First: c.rep.First, Last: c.rep.Last, Unchained: c.rep.Unchained}
			if c.rep.Head.Seq > 0 {
				r.Head = &jsonHead{c.rep.Head.Seq, c.rep.Head.Hash}
			}
			if b := c.rep.Break; b != nil {
				r.Break = &jsonBreak{Seq: b.Seq, After: b.After, File: b.File, Line: b.Line, Problem: b.Problem,
					Entry: c.rec.Describe(b.Entry)}
				if b.Before != nil {
					r.Break.Before = c.rec.Describe(b.Before)
				}
			}
			out.Records = append(out.Records, r)
		}
		for i, w := range want {
			out.Heads = append(out.Heads, jsonHeadResult{w.text, results[i] == "matches", results[i]})
		}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(out)
	} else {
		for _, c := range all {
			printReport(stdout, c.rec, c.rep)
		}
		for i, w := range want {
			fmt.Fprintf(stdout, "head %s:%d %s\n", w.rec.Name, w.seq, results[i])
		}
	}
	if !ok {
		return 1
	}
	return 0
}

// headWant is a head given with --head.
type headWant struct {
	text string
	rec  records.Record
	seq  uint64
	hash string
}

// parseHead reads NAME:SEQ:HASH.
func parseHead(s string) (w headWant, err error) {
	parts := strings.Split(s, ":")
	if len(parts) != 3 {
		return w, errors.New("want NAME:SEQ:HASH, as `incentru activity check` prints it")
	}
	found := false
	for _, r := range records.All {
		if r.Name == parts[0] {
			w.rec, found = r, true
		}
	}
	if !found {
		names := make([]string, len(records.All))
		for i, r := range records.All {
			names[i] = r.Name
		}
		return w, fmt.Errorf("no record is called %q (there are %s)", parts[0], strings.Join(names, ", "))
	}
	if w.seq, err = strconv.ParseUint(parts[1], 10, 64); err != nil || w.seq == 0 {
		return w, fmt.Errorf("%q is not an entry number", parts[1])
	}
	w.hash = strings.ToLower(parts[2])
	if len(w.hash) != 64 || strings.Trim(w.hash, "0123456789abcdef") != "" {
		return w, errors.New("the hash is not 64 hexadecimal characters")
	}
	w.text = s
	return w, nil
}

// checkHead says whether the record still holds entry seq with the given hash.
func checkHead(dir string, rec records.Record, seq uint64, hash string, rep chain.Report) (bool, string, error) {
	got, held, err := chain.HashAt(rec.Path(dir), seq)
	switch {
	case err != nil:
		return false, "", err
	case held && got == hash:
		return true, "matches", nil
	case held:
		return false, fmt.Sprintf("does not match: entry %d is not the entry this head named, so the record was rewritten up to it", seq), nil
	case rep.Last < seq:
		return false, fmt.Sprintf("does not match: the record ends at entry %d, before %d, so its newest entries were removed", rep.Last, seq), nil
	case seq < rep.First:
		return false, fmt.Sprintf("cannot be confirmed: entry %d has rotated out of the record", seq), nil
	default:
		return false, fmt.Sprintf("does not match: the record does not hold entry %d", seq), nil
	}
}

func printReport(w io.Writer, rec records.Record, rep chain.Report) {
	name := fmt.Sprintf("%-14s ", rec.Name)
	pad := strings.Repeat(" ", len(name))
	if rep.Entries == 0 && rep.Unchained == 0 && rep.Break == nil {
		fmt.Fprintln(w, name+"no entries")
		return
	}
	var earlier string
	if rep.Unchained > 0 {
		earlier = fmt.Sprintf(", and %s before them without a number", entries(rep.Unchained))
	}
	if b := rep.Break; b != nil {
		where := fmt.Sprintf("entry %d", b.Seq)
		if b.Seq == 0 {
			where = fmt.Sprintf("line %d of %s", b.Line, b.File)
		}
		fmt.Fprintf(w, "%schanged: %s\n", name, b)
		if b.Before != nil {
			fmt.Fprintf(w, "%sentry %d: %s\n", pad, b.After, rec.Describe(b.Before))
		}
		fmt.Fprintf(w, "%s%s: %s\n", pad, where, rec.Describe(b.Entry))
	} else {
		span := fmt.Sprintf("entries %d–%d", rep.First, rep.Last)
		if rep.First == rep.Last {
			span = fmt.Sprintf("entry %d", rep.Last)
		}
		if rep.First > 1 {
			span += fmt.Sprintf(" (1–%d rotated out)", rep.First-1)
		}
		if rep.Entries == 0 {
			span, earlier = entries(rep.Unchained)+" without a number", ""
		}
		fmt.Fprintf(w, "%sintact: %s%s\n", name, span, earlier)
		if rep.Tail != nil {
			fmt.Fprintf(w, "%slast entry: %s\n", pad, rec.Describe(rep.Tail))
		}
	}
	if rep.Head.Seq > 0 {
		fmt.Fprintf(w, "%shead %s:%d:%s\n", pad, rec.Name, rep.Head.Seq, rep.Head.Hash)
	}
}

func entries(n int) string {
	if n == 1 {
		return "1 entry"
	}
	return fmt.Sprintf("%d entries", n)
}
