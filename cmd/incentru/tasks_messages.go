// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/InCentru/incentru/contract"
	"github.com/InCentru/incentru/internal/activity"
	"github.com/InCentru/incentru/internal/i18n"
	"github.com/InCentru/incentru/internal/named"
	"github.com/InCentru/incentru/internal/tasks"
)

const messagesUsage = `Usage: incentru tasks messages <own:id> [show|look|test|edit|versions|restore] [<message>]
       incentru tasks messages waiting|send|drop [<id> ...]
`

type messageFlags struct {
	number             int
	language, file, to string
	inputs, rows       []string
	all, again, json   bool
}

// tasksMessages works with the messages a task sends, and with those that wait for an OK.
func tasksMessages(ctx context.Context, e *tasks.Engine, args []string, f messageFlags, stdout, stderr io.Writer) int {
	fail := func(err error) int { return complain(stderr, 1, "%v", err) }
	by := tasks.By{Tool: activity.ClientTool}
	if len(args) == 0 {
		fmt.Fprint(stderr, messagesUsage)
		return 2
	}
	switch args[0] {
	case "waiting":
		all, err := e.Held()
		if err != nil {
			return fail(err)
		}
		if f.json {
			return printJSON(stdout, stderr, slices.Concat([]tasks.HeldMessage{}, all))
		}
		printWaiting(stdout, all)
		return 0
	case "send":
		return sendWaiting(ctx, e, args[1:], f, by, stdout, stderr)
	case "drop":
		if len(args) < 2 {
			return complain(stderr, 2, "name the messages: incentru tasks messages waiting lists them")
		}
		for _, id := range args[1:] {
			if err := e.DropHeld(id, by); err != nil {
				return fail(err)
			}
			fmt.Fprintf(stdout, "%s is not sent.\n", id)
		}
		return 0
	}
	own, err := e.Own().Get(strings.TrimPrefix(args[0], tasks.PrefixOwn))
	if err != nil {
		return fail(err)
	}
	t, sub, key := own.Task, "show", ""
	if len(args) > 1 {
		sub = args[1]
	}
	switch {
	case len(args) > 2:
		key = args[2]
	case len(t.Messages) == 1:
		key = slices.Collect(maps.Keys(t.Messages))[0]
	}
	if key == "" && sub != "show" || len(args) > 4 || len(args) == 4 && sub != "restore" {
		return complain(stderr, 2, "name one message of the task: %s", strings.Join(slices.Sorted(maps.Keys(t.Messages)), ", "))
	}
	if _, ok := t.Messages[key]; !ok && key != "" && sub != "edit" {
		return complain(stderr, 1, "the task has no message %q", key)
	}
	ask := tasks.MessageAsk{Message: key, N: f.number, Language: f.language}
	if sub == "look" || sub == "test" {
		if ask.Inputs, err = givenInputs(f.inputs); err != nil {
			return complain(stderr, 2, "%v", err)
		}
		if ask.Tables, err = messageTables(t, f.rows); err != nil {
			return complain(stderr, 2, "%v", err)
		}
	}
	switch sub {
	case "show":
		if f.json {
			return printJSON(stdout, stderr, t.Messages)
		}
		printMessages(stdout, t, key)
	case "look":
		x, err := e.LookMessage(ctx, t, ask)
		if err != nil {
			return fail(err)
		}
		printMessageLook(stdout, x)
	case "test":
		x, err := e.LookMessage(ctx, t, ask)
		if err != nil {
			return fail(err)
		}
		printMessageLook(stdout, x)
		if x.Note != nil {
			return 1
		}
		with, err := testDetails(x, f.to)
		if err != nil {
			return complain(stderr, 2, "%v", err)
		}
		if _, _, err := e.TestMessage(ctx, t, ask, with, by); err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "\nSent as a test to %s, and to nobody else.\n", f.to)
	case "edit":
		return editMessage(ctx, e, t, key, f, stdout, stderr)
	case "versions":
		all, err := e.MessageVersions(t.ID, key)
		if err != nil {
			return fail(err)
		}
		if f.json {
			return printJSON(stdout, stderr, slices.Concat([]tasks.MessageVersion{}, all))
		}
		if len(all) == 0 {
			fmt.Fprintln(stdout, "The message has no earlier version.")
			return 0
		}
		for i, v := range all {
			fmt.Fprintf(stdout, "%d  until %s\n", i+1, v.At.Local().Format("2006-01-02 15:04:05"))
			printWords(stdout, v.Message)
		}
		fmt.Fprintf(stdout, "Go back to one with: incentru tasks messages %s%s restore %s <number>\n", tasks.PrefixOwn, t.ID, key)
	case "restore":
		all, err := e.MessageVersions(t.ID, key)
		if err != nil {
			return fail(err)
		}
		n := 1
		if len(args) == 4 {
			if _, err := fmt.Sscanf(args[3], "%d", &n); err != nil {
				n = 0
			}
		}
		if n < 1 || n > len(all) {
			return complain(stderr, 1, "there is no such version: incentru tasks messages %s%s versions %s lists them", tasks.PrefixOwn, t.ID, key)
		}
		if _, err := e.RestoreMessage(ctx, t.ID, key, all[n-1].At, ""); err != nil {
			return fail(err)
		}
		fmt.Fprintf(stdout, "The message is again what it was until %s.\n", all[n-1].At.Local().Format("2006-01-02 15:04:05"))
	default:
		fmt.Fprint(stderr, messagesUsage)
		return 2
	}
	return 0
}

// messageTables reads the files with the rows of the task's tables, as table=file.
func messageTables(t contract.OwnTask, rows []string) (map[string]string, error) {
	out := map[string]string{}
	for _, r := range rows {
		table, path, found := strings.Cut(r, "=")
		if !found {
			given := slices.DeleteFunc(slices.Clone(t.Tables), func(tb contract.OwnTable) bool { return tb.From != nil })
			if len(given) != 1 {
				return nil, errors.New("--rows is table=file, such as --rows people=new.csv")
			}
			table, path = given[0].Key, r
		}
		b, err := named.ReadFile(path)
		if err != nil {
			return nil, err
		}
		out[table] = string(b)
	}
	return out, nil
}

// testDetails are the details a test needs beside the message: where it goes.
func testDetails(x tasks.MessageLook, to string) (map[string]any, error) {
	if to == "" {
		return nil, errors.New("say where the test goes with --to, such as --to ada@example.org")
	}
	var needs []string
	for _, in := range x.Asks {
		if in.Key == "to" || in.Key == "channel" {
			needs = []string{in.Key}
			break
		}
		if in.Required {
			needs = append(needs, in.Key)
		}
	}
	if len(needs) != 1 {
		return nil, fmt.Errorf("this message cannot be tested here: its step needs %s", strings.Join(needs, ", "))
	}
	return map[string]any{needs[0]: to}, nil
}

func editMessage(ctx context.Context, e *tasks.Engine, t contract.OwnTask, key string, f messageFlags, stdout, stderr io.Writer) int {
	if f.file == "" {
		return complain(stderr, 2, "give the message as a file with --file: incentru tasks messages %s%s show %s --json prints it", tasks.PrefixOwn, t.ID, key)
	}
	b, err := named.ReadFile(f.file)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	// Either the message alone, or as show --json prints it.
	var m contract.OwnMessage
	read := func(v any) error {
		d := json.NewDecoder(bytes.NewReader(b))
		d.DisallowUnknownFields()
		return d.Decode(v)
	}
	if err := read(&m); err != nil {
		all := map[string]contract.OwnMessage{}
		if read(&all) != nil {
			return complain(stderr, 1, "%s is not a message: %v", f.file, err)
		}
		found := false
		if m, found = all[key]; !found {
			return complain(stderr, 1, "%s has no message %q", f.file, key)
		}
	}
	if _, err := e.SaveMessage(ctx, t.ID, key, m, "", nil); err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if m.Passwords {
		fmt.Fprintln(stdout, "The message may hold a password. "+passwordsMean(i18n.English))
	}
	fmt.Fprintln(stdout, "The message is kept. The one before it is in its versions.")
	return 0
}

func printMessages(w io.Writer, t contract.OwnTask, key string) {
	if len(t.Messages) == 0 {
		fmt.Fprintln(w, "The task has no messages.")
		return
	}
	for _, k := range slices.Sorted(maps.Keys(t.Messages)) {
		if key != "" && k != key {
			continue
		}
		m := t.Messages[k]
		fmt.Fprintf(w, "%s: %s\n", k, m.Name)
		if m.Hold {
			fmt.Fprintln(w, "  Each one waits for your OK.")
		}
		if m.Passwords {
			fmt.Fprintln(w, "  It may hold a password. "+passwordsMean(i18n.English))
		}
		printWords(w, m)
	}
}

func printWords(w io.Writer, m contract.OwnMessage) {
	for _, lang := range slices.Sorted(maps.Keys(m.Texts)) {
		x := m.Texts[lang]
		fmt.Fprintf(w, "  [%s] %s\n", lang, x.Subject)
		fmt.Fprintln(w, indented(x.Text, "    "))
		if x.HTML != "" {
			fmt.Fprintln(w, "    (also as a formatted mail)")
		}
	}
}

func indented(text, by string) string {
	return by + strings.ReplaceAll(strings.TrimRight(text, "\n"), "\n", "\n"+by)
}

func printMessageLook(w io.Writer, x tasks.MessageLook) {
	if x.Note != nil {
		fmt.Fprintln(w, x.Note.English())
		return
	}
	switch {
	case x.Of > 0 && x.Name != "":
		fmt.Fprintf(w, "%d of %d, %s:\n", x.N, x.Of, x.Name)
	case x.Of > 0:
		fmt.Fprintf(w, "%d of %d:\n", x.N, x.Of)
	}
	if x.LeftOut != nil {
		fmt.Fprintf(w, "The task would not send this one. %s\n", x.LeftOut.English())
	}
	if x.Subject != "" {
		fmt.Fprintf(w, "Subject: %s\n\n", x.Subject)
	}
	fmt.Fprintln(w, x.Text)
	if x.HTML != "" {
		fmt.Fprintf(w, "\nFormatted:\n%s\n", x.HTML)
	}
	if x.Hides {
		fmt.Fprintln(w, "\nThe dots stand for a password.")
	}
}

func printWaiting(w io.Writer, all []tasks.HeldMessage) {
	if len(all) == 0 {
		fmt.Fprintln(w, "No message waits for your OK.")
		return
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tMESSAGE\tFOR\tTASK\tUNTIL\t")
	for _, m := range all {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t", m.ID, m.Message, m.Thing, m.Title, m.At.Add(tasks.HeldFor).Local().Format("2006-01-02"))
		if m.Why != nil {
			fmt.Fprint(tw, m.Why.English())
		}
		fmt.Fprintln(tw)
	}
	tw.Flush()
	fmt.Fprintln(w, "\nSend one with: incentru tasks messages send <id>, or all with --all. Take one out with: drop <id>.")
}

func sendWaiting(ctx context.Context, e *tasks.Engine, ids []string, f messageFlags, by tasks.By, stdout, stderr io.Writer) int {
	if f.all == (len(ids) > 0) {
		return complain(stderr, 2, "name the messages to send, or give --all")
	}
	if f.again && len(ids) != 1 {
		return complain(stderr, 2, "--again is for one message")
	}
	failed := false
	said := func(m tasks.HeldMessage, err error) {
		who := m.ID
		if m.Thing != "" {
			who += " (" + m.Thing + ")"
		}
		if err != nil {
			failed = true
			fmt.Fprintf(stdout, "%s: not sent: %v\n", who, err)
			return
		}
		fmt.Fprintf(stdout, "%s: sent\n", who)
	}
	if f.all {
		n, err := e.SendAllHeld(ctx, nil, by, said)
		if err != nil {
			return complain(stderr, 1, "%v", err)
		}
		fmt.Fprintf(stdout, "%d sent at %s.\n", n, time.Now().Format("15:04"))
	}
	for _, id := range ids {
		_, err := e.SendHeld(ctx, id, by, f.again)
		if errors.Is(err, tasks.ErrUnclear) {
			err = fmt.Errorf("%w: look in the system it goes through, then add --again to send it once more", err)
		}
		said(tasks.HeldMessage{ID: id}, err)
	}
	if failed {
		return 1
	}
	return 0
}
