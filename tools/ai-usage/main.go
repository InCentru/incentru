// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Command ai-usage measures how much text an AI model writes and reads to do the same jobs on
// Example Org's sample systems: calling the systems' APIs, writing scripts, through incentru, and
// with incentru alone. docs/ai-usage.md explains the method. It calls no model and needs bash,
// curl and jq. Run it from the repository's root:
//
//	go run ./tools/ai-usage               prints the tables
//	go run ./tools/ai-usage -write        puts them into docs/ai-usage.md
//	go run ./tools/ai-usage -json         prints everything that was counted, with the texts
//	go run ./tools/ai-usage -top 20       lists the largest texts incentru sends
//	go run ./tools/ai-usage -texts DIR    writes the texts of each kind to DIR, to measure tokens with
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

const document = "docs/ai-usage.md"

var sizes = []string{"normal", "busy"}

func main() {
	standIn()
	bin := flag.String("incentru", "", "the incentru binary to measure; built from this checkout when empty")
	size := flag.String("size", "", "normal or busy; both when empty")
	write := flag.Bool("write", false, "write the tables into "+document)
	asJSON := flag.Bool("json", false, "print every text and count as JSON")
	top := flag.Int("top", 0, "list this many of the largest texts incentru sends")
	texts := flag.String("texts", "", "a directory to write the texts of each kind to")
	tools := flag.String("tools", "auto", "the tools incentru lists, as its mcp command takes it: auto, all or short")
	flag.Parse()
	if *write && *tools != "auto" {
		fmt.Fprintln(os.Stderr, "ai-usage: the document's tables are with -tools auto")
		os.Exit(2)
	}
	if err := run(*bin, *size, *tools, *write, *asJSON, *top, *texts); err != nil {
		fmt.Fprintln(os.Stderr, "ai-usage:", err)
		os.Exit(1)
	}
}

func run(bin, size, tools string, write, asJSON bool, top int, texts string) error {
	work, err := os.MkdirTemp("", "ai-usage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	if bin == "" {
		if bin, err = build(".", work); err != nil {
			return err
		}
	} else if bin, err = filepath.Abs(bin); err != nil {
		return err
	}
	want := sizes
	if size != "" {
		if !slices.Contains(sizes, size) {
			return fmt.Errorf("-size is one of %s", strings.Join(sizes, ", "))
		}
		want = []string{size}
	}
	all := map[string][]Result{}
	results, errs := make([][]Result, len(want)), make([]error, len(want))
	var wg sync.WaitGroup
	for i, s := range want {
		wg.Go(func() { results[i], errs[i] = measure(context.Background(), bin, work, s, tools) })
	}
	wg.Wait()
	for i, s := range want {
		if errs[i] != nil {
			return fmt.Errorf("%s size: %w", s, errs[i])
		}
		all[s] = results[i]
	}
	if texts != "" {
		return writeTexts(texts, all)
	}
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(all)
	}
	if write {
		b, err := os.ReadFile(document)
		if err != nil {
			return err
		}
		text := string(b)
		for _, s := range want {
			if text, err = putTable(text, s, table(all[s])); err != nil {
				return err
			}
		}
		return os.WriteFile(document, []byte(text), 0o644)
	}
	for _, s := range want {
		if top > 0 {
			fmt.Printf("%s size\n%s\n", s, largest(all[s], top))
		} else {
			fmt.Printf("%s size\n\n%s\n", s, table(all[s]))
		}
	}
	return nil
}

// build builds incentru from the module at root into dir.
func build(root, dir string) (string, error) {
	bin := filepath.Join(dir, "incentru")
	cmd := exec.Command("go", "build", "-o", bin, "./cmd/incentru")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("go build: %w: %s", err, out)
	}
	return bin, nil
}

var wayNames = map[Way]string{
	Direct:     "AI calls the APIs",
	Script:     "AI writes a script",
	AllTools:   "AI through incentru, all tools loaded",
	OnDemand:   "AI through incentru, tools loaded on demand",
	WriteAll:   "AI writes a job for incentru, all tools loaded",
	WriteAsked: "AI writes a job for incentru, tools loaded on demand",
	Alone:      "incentru without AI",
}

// table is the results as Markdown.
func table(results []Result) string {
	var b strings.Builder
	b.WriteString("| Job | How | Requests | Tool calls | At the start | Written | Read | New text | New text, tokens (estimate) | Over all requests, tokens (estimate) |\n")
	b.WriteString("|---|---|--:|--:|--:|--:|--:|--:|--:|--:|\n")
	title := ""
	for _, r := range results {
		name := ""
		for _, j := range jobs {
			if j.key == r.Job && j.title != title {
				name, title = j.title, j.title
			}
		}
		if r.NotRun && (r.Way == WriteAll || r.Way == WriteAsked) {
			continue // only measured for the jobs it was written for
		}
		if r.NotRun {
			fmt.Fprintf(&b, "| %s | %s | not run | | | | | | | |\n", name, wayNames[r.Way])
			continue
		}
		c := r.Count
		fmt.Fprintf(&b, "| %s | %s | %d | %d | %s | %s | %s | %s | %s | %s |\n", name, wayNames[r.Way], c.Requests, c.Calls,
			thousands(c.Start.Chars), thousands(c.Written.Chars), thousands(c.Read.Chars), thousands(c.New.Chars),
			thousands(roundTokens(c.New.Tokens)), thousands(roundTokens(c.AllTurns.Tokens)))
	}
	return b.String()
}

func thousands(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func markers(size string) (string, string) {
	return "<!-- results: " + size + " -->\n", "<!-- end of results: " + size + " -->\n"
}

// tableIn is the table for a size that a document has between its markers.
func tableIn(text, size string) (before, table, after string, err error) {
	start, end := markers(size)
	before, rest, ok := strings.Cut(text, start)
	table, after, ok2 := strings.Cut(rest, end)
	if !ok || !ok2 {
		return "", "", "", fmt.Errorf("%s has no markers for the %s size", document, size)
	}
	return before, table, after, nil
}

func putTable(text, size, table string) (string, error) {
	before, _, after, err := tableIn(text, size)
	start, end := markers(size)
	return before + start + table + end + after, err
}

// largest lists the n largest texts of the sessions through incentru, each once.
func largest(results []Result, n int) string {
	type item struct {
		label string
		Amount
	}
	var items []item
	seen := map[string]bool{}
	for _, r := range results {
		if r.Way != AllTools {
			continue
		}
		pieces := slices.Clone(r.Session.Start)
		for _, t := range r.Session.Turns {
			pieces = append(append(pieces, t.Written...), t.Read...)
		}
		for _, p := range pieces {
			label := p.Label
			if p.Kind == Placeholders || p.Kind == Calls {
				label = r.Job + ": " + string(p.Kind) + " of " + label
			}
			if key := label + p.Text; !seen[key] {
				seen[key] = true
				items = append(items, item{label, amount(p)})
			}
		}
	}
	slices.SortStableFunc(items, func(a, b item) int { return cmp.Compare(b.Tokens, a.Tokens) })
	var b strings.Builder
	for _, it := range items[:min(n, len(items))] {
		fmt.Fprintf(&b, "%8d characters  %6d tokens  %s\n", it.Chars, roundTokens(it.Tokens), it.label)
	}
	return b.String()
}

// writeTexts writes the texts of each kind to a file of its own, each text once.
func writeTexts(dir string, all map[string][]Result) error {
	files, seen := map[Kind]*strings.Builder{}, map[string]bool{}
	for _, s := range sizes {
		for _, r := range all[s] {
			pieces := slices.Clone(r.Session.Start)
			for _, t := range r.Session.Turns {
				pieces = append(append(pieces, t.Written...), t.Read...)
			}
			for _, p := range pieces {
				if seen[p.Text] {
					continue
				}
				seen[p.Text] = true
				if files[p.Kind] == nil {
					files[p.Kind] = &strings.Builder{}
				}
				files[p.Kind].WriteString(strings.TrimSpace(p.Text) + "\n")
			}
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for kind, b := range files {
		if err := os.WriteFile(filepath.Join(dir, string(kind)+".txt"), []byte(b.String()), 0o644); err != nil {
			return err
		}
	}
	return nil
}
