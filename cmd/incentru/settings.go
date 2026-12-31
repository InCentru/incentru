// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/InCentru/incentru/internal/chats"
	"github.com/InCentru/incentru/internal/local"
	"github.com/InCentru/incentru/internal/locks"
	"github.com/InCentru/incentru/internal/masking"
	"github.com/InCentru/incentru/internal/reveal"
	"github.com/InCentru/incentru/internal/secrets"
)

// maxTokenLine bounds the API token read from standard input.
const maxTokenLine = 4096

const settingsUsage = `
Usage: incentru settings [masking|suggestions|history|reveal|workflows|local-model|organisation-systems|ai-address [options]]

With no command, prints this node's own settings. Once the node is enrolled, InCentru Cloud's
settings take their place while it runs; these stay as they are. Whether to tell the organisation
about local systems is always decided here.

  settings ai-address [--url URL] [--listen ADDRESS] [--off]
      Serve MCP behind a reverse proxy on a server. With no option, print the address.

  settings organisation-systems [on|off]
      Tell this organisation the names of local systems and what their integrations can do.
      On by default for a server, off for a personal computer. A server includes the names
      and key fingerprints of its paired apps. With no option, prints the current setting.

  settings masking [--preset P[@connection]] [--class-rule class=rule[@connection]]...
                   [--recommended connection] [--clear-class-rules]
                   [--level L] [--plain a,b] [--exception field=rule[@connection]]...
                   [--class field=class[@connection]]... [--articles connection[=rule]]...
                   [--clear-exceptions] [--clear-classes]
      What the node may hand to a model. A preset says it in one word:
        hide-everything  no values, only field names and how many records there are (the default)
        hide-people      names, contact details, logins, ids and text people wrote are hidden;
                         plain fields such as status and dates are shown
        hide-personal    names and contact details are hidden; logins and ids are shown, and
                         text people wrote is shown with the names it holds replaced
        show-everything  everything but passwords and keys is shown
      --preset P sets it for every system; --preset P@connection for one system, and
      --preset same@connection makes that system follow every system's again. --recommended
      gives a connection what its connector recommends for that kind of system.
      --class-rule sets one kind of field: class is personal, identifier, text or
      organisational; rule is never, standin or real, for personal and identifier also hints,
      and for text also summary or record. hints sends the placeholder with facts such as
      the kind of mail provider, the shape of a login and possible signs of spam. These signs
      are not proof. No preset turns hints on.
      A field's own exception beats its class rule, and a class rule beats the level.
      The level is layout, masked or real, and --level alone removes the class rules for every
      system; a rule is never, standin, hints, summary, record or real. summary sends a free text as its placeholder with a short
      summary the local model wrote, every personal value in it a placeholder (see local-model).
      record sends a free text with the names its own record holds replaced by their
      placeholders. Neither may be looser than the least masking the owner allows.
      --articles sends the help articles read through one connection (their title, text and
      link) with rule record (the default) or real; --articles connection=standin holds them
      back again.
      --class says what a field holds: credential, personal, identifier, organisational or
      text. The strictest class any source gives a field wins (the node's own rules, the
      connector, the system's schema, you); a credential is never sent, and at level masked only
      an organisational field is sent as it is.

  settings suggestions [--show field@system | --no field@system] [--json]
      See which plain fields would help your AI. Show one from the next call or decline it.

  settings history [--keep-days N] [--max-mb M]
      How long (default 30 days, 0 turns it off) and how much (default 1024 MB) of the encrypted
      data of past runs the node keeps in its state directory. Takes effect at the next start.

  settings reveal [--keep-hours N] [--clear] [--chats TOOL=on|off,...]
      How long (default 24 hours, 0 keeps nothing, at most 720) the Client can show what AI sessions
      worked on with the real values filled in. --keep-hours 0 and --clear delete what is kept.
      --chats lets the Client read an AI tool's own chat files on this machine to show a session
      as the whole chat (off by default; tools: claude-code, codex, gemini-cli, vscode, cursor).
      With no option, prints the current setting.

  settings workflows [--url URL] [--token-stdin] [--off]
      InCentru Cloud's address and the API token (from the console's Tokens page) that ` + "`incentru mcp`" + `
      runs the organisation's workflows with. The token is read from standard input, one line,
      and encrypted under the local key; the URL defaults to the one the node enrolled with.
      With no options, prints whether it is set.

  settings local-model [--url URL --model M] [--key-stdin] [--timeout S] [--test] [--off]
      The model that writes the summaries of free text: any OpenAI-compatible server on this
      machine or the local network (a loopback or private address), such as a small model on
      Ollama or the llama.cpp server. Saving tries it on an invented sample first and refuses a
      model that does not answer; --test tries the one set and prints what the AI would get.
      Without a local model, free text set to summary is sent as its placeholder. Takes effect
      at the next start of incentru up or incentru mcp. With no options, prints it.
`

func runSettings(args []string, stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) > 0 {
		switch args[0] {
		case "ai-address":
			return settingsAIAddress(args[1:], stdout, stderr, getenv)
		case "suggestions":
			return settingsSuggestions(args[1:], stdout, stderr, getenv)
		case "masking":
			return settingsMasking(args[1:], stdout, stderr, getenv)
		case "organisation-systems":
			return settingsOrganisationSystems(args[1:], stdout, stderr, getenv)
		case "history":
			return settingsHistory(args[1:], stdout, stderr, getenv)
		case "reveal":
			return settingsReveal(args[1:], stdout, stderr, getenv)
		case "workflows":
			return settingsWorkflows(args[1:], stdin, stdout, stderr, getenv)
		case "local-model":
			return settingsLocalModel(args[1:], stdout, stderr, getenv)
		case "help", "-h", "--help":
			fmt.Fprint(stdout, settingsUsage)
			return 0
		}
		if !strings.HasPrefix(args[0], "-") {
			fmt.Fprintf(stderr, "incentru: unknown settings command %q\n\n%s", args[0], settingsUsage)
			return 2
		}
	}
	l := newLocalFlags("settings", stderr)
	if _, code, ok := l.parse(args); !ok {
		return code
	}
	_, data, directory, err := l.open(getenv)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	inForce, err := ownerLocks(*l.locksFile, directory, getenv)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	printSettings(stdout, data, inForce.MaskingFloor, directory, getenv)
	return 0
}

func settingsOrganisationSystems(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	l := newLocalFlags("settings organisation-systems", stderr)
	pos, code, ok := l.parse(args)
	if !ok {
		return code
	}
	if len(pos) > 1 || len(pos) == 1 && pos[0] != "on" && pos[0] != "off" {
		return complain(stderr, 2, "give on or off")
	}
	_, data, dir, err := l.open(getenv)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	state, err := nodeIdentity(dir)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	on := state.Enrolled() && tellsSystems(data, state.OrgID, isServer(dir, getenv))
	if len(pos) == 1 {
		if !state.Enrolled() || state.OrgID == "" {
			return complain(stderr, 1, "Join an organisation first.")
		}
		on = pos[0] == "on"
		if err := saveTellSystems(dir, state.OrgID, on); err != nil {
			return complain(stderr, 1, "%v", err)
		}
	}
	printOrganisationSystems(stdout, on)
	return 0
}

func printOrganisationSystems(w io.Writer, on bool) {
	value := "off"
	if on {
		value = "on"
	}
	fmt.Fprintln(w, "organisation-systems:", value)
}

func printSettings(w io.Writer, data local.Data, floor, dir string, getenv func(string) string) {
	if state, err := nodeIdentity(dir); err == nil && state.Enrolled() {
		printOrganisationSystems(w, tellsSystems(data, state.OrgID, isServer(dir, getenv)))
	}
	m := data.Settings.Masking
	s := localSettings(m)
	fmt.Fprintf(w, "privacy:        %s\n", privacySummary(s, ""))
	for _, c := range data.Connections {
		if m != nil && (slices.ContainsFunc(m.ClassRules, func(r local.ClassRule) bool { return r.ConnectionID == c.ID }) || slices.ContainsFunc(m.Exceptions, func(e local.Exception) bool { return e.ConnectionID == c.ID })) {
			fmt.Fprintf(w, "privacy on %s: %s\n", c.Name, privacySummary(s, c.ID))
		}
	}
	fmt.Fprintf(w, "masking:        %s\n", maskingLevel(m))
	fmt.Fprintf(w, "run history:    %s\n", historyLine(data.Settings.History))
	fmt.Fprintf(w, "reveals:        %s\n", revealLine(data.Settings))
	fmt.Fprintf(w, "local model:    %s\n", localModelLine(data.Settings.LocalModel))
	if m != nil && len(m.PlainFields) > 0 {
		fmt.Fprintf(w, "plain fields:   %s\n", strings.Join(m.PlainFields, ", "))
	}
	if m != nil {
		for _, e := range m.Exceptions {
			where := "on every connection"
			if e.ConnectionID != "" {
				where = "on " + e.ConnectionID
				if i := data.FindID(e.ConnectionID); i >= 0 {
					where = "on " + data.Connections[i].Name
				}
			}
			fmt.Fprintf(w, "exception:      %s=%s %s\n", e.Field, e.Rule, where)
		}
		for _, c := range m.Classes {
			where := "on every connection"
			if c.ConnectionID != "" {
				where = "on " + c.ConnectionID
				if i := data.FindID(c.ConnectionID); i >= 0 {
					where = "on " + data.Connections[i].Name
				}
			}
			fmt.Fprintf(w, "class:          %s=%s %s\n", c.Field, c.Class, where)
		}
		for _, r := range m.ClassRules {
			where := "on every connection"
			if r.ConnectionID != "" {
				where = "on " + r.ConnectionID
				if i := data.FindID(r.ConnectionID); i >= 0 {
					where = "on " + data.Connections[i].Name
				}
			}
			fmt.Fprintf(w, "class rule:     %s=%s %s\n", r.Class, r.Rule, where)
		}
	}
	if floor == "" {
		fmt.Fprintln(w, "least masking allowed:  none")
		return
	}
	fmt.Fprintf(w, "least masking allowed:  %s (locked by the owner: nothing looser than %s)\n", floor, presetTitle(floorPreset(floor)))
}

func settingsMasking(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	l := newLocalFlags("settings masking", stderr)
	level := l.flags.String("level", "", "layout, masked or real")
	plain := l.flags.String("plain", "", "field names that identify nobody, comma-separated; replaces the list (\"\" clears it)")
	var exceptions multi
	l.flags.Var(&exceptions, "exception", "field=rule[@connection]: a rule (never, standin, hints, summary, record, real) for one field, "+
		"on one connection or every one (repeatable)")
	var articles multi
	l.flags.Var(&articles, "articles", "connection[=rule]: send the help articles read through a connection with rule record "+
		"(the default) or real; standin holds them back again (repeatable)")
	clearExceptions := l.flags.Bool("clear-exceptions", false, "remove the exceptions kept so far")
	var classes multi
	l.flags.Var(&classes, "class", "field=class[@connection]: what a field holds (credential, personal, identifier, "+
		"organisational, text), on one connection or every one (repeatable)")
	clearClasses := l.flags.Bool("clear-classes", false, "remove the classes chosen so far")
	var presets multi
	l.flags.Var(&presets, "preset", "preset[@connection]: what the AI may see (hide-everything, hide-people, hide-personal, "+
		"show-everything), on every system or one; same@connection follows every system's again (repeatable)")
	var classRules multi
	l.flags.Var(&classRules, "class-rule", "class=rule[@connection]: a rule for every field of a class (personal, identifier, "+
		"text, organisational), on one connection or every one (repeatable)")
	clearClassRules := l.flags.Bool("clear-class-rules", false, "remove the class rules kept so far")
	var recommended multi
	l.flags.Var(&recommended, "recommended", "connection: give it what its connector recommends (repeatable)")
	positional, code, ok := l.parse(args)
	if !ok {
		return code
	}
	if len(positional) > 0 {
		return complain(stderr, 2, "settings masking takes options only, not %q", positional[0])
	}
	given := map[string]bool{}
	l.flags.Visit(func(f *flag.Flag) { given[f.Name] = true })
	if !given["level"] && !given["plain"] && !given["exception"] && !given["articles"] && !given["clear-exceptions"] &&
		!given["class"] && !given["clear-classes"] && !given["preset"] && !given["class-rule"] &&
		!given["clear-class-rules"] && !given["recommended"] {
		return complain(stderr, 2, "give --preset, --class-rule, --recommended, --level, --plain, --exception, --class, "+
			"--articles, --clear-exceptions, --clear-classes or --clear-class-rules")
	}
	store, data, directory, err := l.open(getenv)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}

	m := local.Masking{Level: masking.Masked}
	if data.Settings.Masking != nil {
		m = *data.Settings.Masking
		m.Exceptions = slices.Clone(m.Exceptions)
		m.Classes = slices.Clone(m.Classes)
		m.ClassRules = slices.Clone(m.ClassRules)
	}
	if *clearClassRules {
		m.ClassRules = nil
	}
	for _, p := range presets {
		if code, msg := setPreset(&m, data, p); code != 0 {
			return complain(stderr, code, "%s", msg)
		}
	}
	if given["level"] {
		if !masking.ValidLevel(*level) {
			return complain(stderr, 2, "the level must be %s, %s or %s", masking.Layout, masking.Masked, masking.Real)
		}
		m.Level = *level
		if !slices.ContainsFunc(presets, func(p string) bool { return !strings.Contains(p, "@") }) {
			// The level alone decides for every system again.
			m.ClassRules = slices.DeleteFunc(m.ClassRules, func(r local.ClassRule) bool { return r.ConnectionID == "" })
		}
	}
	for _, r := range classRules {
		if code, msg := setClassRule(&m, data, r); code != 0 {
			return complain(stderr, code, "%s", msg)
		}
	}
	if len(recommended) > 0 {
		registry := knownConnectors(directory, nil)
		for _, name := range recommended {
			i := data.Find(name)
			if i < 0 {
				return complain(stderr, 1, "there is no system called %q", name)
			}
			c := data.Connections[i]
			with := data
			with.Settings.Masking = &m
			if !setRecommended(&with, c, registry.Module(c.Connector)) {
				return complain(stderr, 1, "the connector %s recommends nothing for %s; choose with --preset <preset>@%s", c.Connector, name, name)
			}
		}
	}
	if given["plain"] {
		m.PlainFields = nil
		for _, f := range strings.Split(*plain, ",") {
			if f = strings.ToLower(strings.TrimSpace(f)); f != "" {
				m.PlainFields = append(m.PlainFields, f)
			}
		}
	}
	if *clearExceptions {
		m.Exceptions = nil
	}
	if *clearClasses {
		m.Classes = nil
	}
	for _, c := range classes {
		field, rest, ok := strings.Cut(c, "=")
		field = strings.ToLower(strings.TrimSpace(field))
		class, conn, _ := strings.Cut(rest, "@")
		if !ok || field == "" {
			return complain(stderr, 2, "--class takes field=class[@connection], not %q", c)
		}
		if !masking.ValidClass(class) {
			return complain(stderr, 2, "the class in %q must be credential, personal, identifier, organisational or text", c)
		}
		x := local.ClassChoice{Field: field, Class: class}
		if conn != "" {
			i := data.Find(conn)
			if i < 0 {
				return complain(stderr, 1, "there is no system called %q", conn)
			}
			x.ConnectionID = data.Connections[i].ID
		}
		m.Classes = slices.DeleteFunc(m.Classes, func(o local.ClassChoice) bool {
			return o.Field == x.Field && o.ConnectionID == x.ConnectionID
		})
		m.Classes = append(m.Classes, x)
	}
	var warnings [][2]string     // the connections and rules that now send help articles
	var textWarnings [][3]string // the free-text fields, connections and rules that now reach the model
	text := freeTextFields(directory, *l.locksFile, getenv)
	for _, e := range exceptions {
		field, rest, ok := strings.Cut(e, "=")
		field = strings.ToLower(strings.TrimSpace(field))
		rule, conn, _ := strings.Cut(rest, "@")
		if !ok || field == "" {
			return complain(stderr, 2, "--exception takes field=rule[@connection], not %q", e)
		}
		if !masking.ValidRule(rule) {
			return complain(stderr, 2, "the rule in %q must be %s", e, strings.Join(masking.Rules, ", "))
		}
		x := local.Exception{Field: field, Rule: rule}
		if conn != "" {
			i := data.Find(conn)
			if i < 0 {
				return complain(stderr, 1, "there is no system called %q", conn)
			}
			x.ConnectionID = data.Connections[i].ID
		}
		m.Exceptions = append(m.Exceptions, x)
		if slices.Contains(articleFields, field) && (rule == masking.Record || rule == masking.Real) {
			if conn == "" {
				conn = "any connection"
			}
			warnings = append(warnings, [2]string{conn, rule})
		} else if text[field] && (rule == masking.Record || rule == masking.Real) {
			if conn == "" {
				conn = "every connection"
			}
			textWarnings = append(textWarnings, [3]string{field, conn, rule})
		}
	}
	for _, a := range articles {
		conn, rule, _ := strings.Cut(a, "=")
		conn = strings.TrimSpace(conn)
		if rule = strings.TrimSpace(rule); rule == "" {
			rule = masking.Record
		}
		if conn == "" {
			return complain(stderr, 2, "--articles takes connection[=rule], not %q", a)
		}
		if rule != masking.Record && rule != masking.Real && rule != masking.Standin {
			return complain(stderr, 2, "the rule in --articles %q must be %s, %s or %s", a, masking.Record, masking.Real, masking.Standin)
		}
		i := data.Find(conn)
		if i < 0 {
			return complain(stderr, 1, "there is no system called %q", conn)
		}
		id := data.Connections[i].ID
		m.Exceptions = slices.DeleteFunc(m.Exceptions, func(x local.Exception) bool {
			return x.ConnectionID == id && slices.Contains(articleFields, x.Field)
		})
		if rule == masking.Standin {
			continue
		}
		for _, f := range articleFields {
			m.Exceptions = append(m.Exceptions, local.Exception{Field: f, Rule: rule, ConnectionID: id})
		}
		warnings = append(warnings, [2]string{conn, rule})
	}

	floor, err := checkMaskingFloor(m, directory, *l.locksFile, getenv)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	data.Settings.Masking = &m
	if err := store.Save(data); err != nil {
		return complain(stderr, 1, "%v", err)
	}
	for _, w := range warnings {
		warnArticles(stderr, w[0], w[1])
	}
	for _, w := range textWarnings {
		warnText(stderr, w[0], w[1], w[2])
	}
	printSettings(stdout, data, floor, directory, getenv)
	return 0
}

// setPreset applies --preset key[@connection] to m. It returns an exit code and a message when
// the value is wrong.
func setPreset(m *local.Masking, data local.Data, v string) (int, string) {
	key, conn, _ := strings.Cut(strings.TrimSpace(v), "@")
	p, ok := masking.PresetByKey(key)
	if !ok && !(key == "same" && conn != "") {
		return 2, fmt.Sprintf("--preset takes one of hide-everything, hide-people, hide-personal or show-everything, not %q", key)
	}
	if conn == "" {
		level, rules := p.EverySystem()
		m.Level = level
		m.ClassRules = slices.DeleteFunc(m.ClassRules, func(r local.ClassRule) bool { return r.ConnectionID == "" })
		for _, r := range rules {
			m.ClassRules = append(m.ClassRules, local.ClassRule{Class: string(r.Class), Rule: r.Rule})
		}
		return 0, ""
	}
	i := data.Find(conn)
	if i < 0 {
		return 1, fmt.Sprintf("there is no system called %q", conn)
	}
	id := data.Connections[i].ID
	m.ClassRules = slices.DeleteFunc(m.ClassRules, func(r local.ClassRule) bool { return r.ConnectionID == id })
	if ok {
		for _, r := range p.OnConnection(id) {
			m.ClassRules = append(m.ClassRules, local.ClassRule{Class: string(r.Class), ConnectionID: id, Rule: r.Rule})
		}
	}
	return 0, ""
}

// setClassRule applies --class-rule class=rule[@connection] to m.
func setClassRule(m *local.Masking, data local.Data, v string) (int, string) {
	class, rest, ok := strings.Cut(v, "=")
	class = strings.ToLower(strings.TrimSpace(class))
	rule, conn, _ := strings.Cut(rest, "@")
	if !ok || class == "" {
		return 2, fmt.Sprintf("--class-rule takes class=rule[@connection], not %q", v)
	}
	allowed := masking.ClassRules(masking.Class(class))
	if allowed == nil {
		return 2, fmt.Sprintf("the class in %q must be personal, identifier, text or organisational; passwords and keys are never sent", v)
	}
	if !slices.Contains(allowed, rule) {
		return 2, fmt.Sprintf("the rule in %q must be %s", v, strings.Join(allowed, ", "))
	}
	x := local.ClassRule{Class: class, Rule: rule}
	if conn != "" {
		i := data.Find(conn)
		if i < 0 {
			return 1, fmt.Sprintf("there is no system called %q", conn)
		}
		x.ConnectionID = data.Connections[i].ID
	}
	m.ClassRules = slices.DeleteFunc(m.ClassRules, func(o local.ClassRule) bool {
		return o.Class == x.Class && o.ConnectionID == x.ConnectionID
	})
	m.ClassRules = append(m.ClassRules, x)
	return 0, ""
}

// floorPreset is the preset a masking floor stands for.
func floorPreset(level string) string {
	switch level {
	case masking.Layout:
		return masking.HideEverything
	case masking.Real:
		return masking.ShowEverything
	}
	return masking.HidePeople
}

// articleFields are the free-text fields of the help articles that connectors read.
var articleFields = []string{"article_title", "article_text", "article_url"}

// warnArticles says what sending help articles to the model means.
func warnArticles(w io.Writer, conn, rule string) {
	how := "with the people and values the chat already holds replaced by placeholders"
	if rule == masking.Real {
		how = "exactly as written, names and all"
	}
	fmt.Fprintf(w, "incentru: help articles read through %s now go to the AI model as written, %s. "+
		"Do this only for articles written for readers, never for pages that hold people's details.\n", conn, how)
}

// freeTextFields are the names of the fields that hold text a person wrote: the defaults and the
// ones the connectors declare, less the help-article fields, which have a warning of their own.
func freeTextFields(directory, locksFile string, getenv func(string) string) map[string]bool {
	text := map[string]bool{}
	if _, registry, err := nodeLocks(directory, locksFile, getenv); err == nil {
		text = registry.TextFields()
	}
	for _, f := range masking.DefaultText {
		text[f] = true
	}
	for _, f := range articleFields {
		delete(text, f)
	}
	return text
}

// warnText says what sending a free-text field to the model means.
func warnText(w io.Writer, field, conn, rule string) {
	how := "with the people its record holds replaced by placeholders"
	if rule == masking.Real {
		how = "exactly as written"
	}
	fmt.Fprintf(w, "incentru: %s on %s now goes to the AI model %s. %s\n", field, conn, how, freeTextCaution)
}

// freeTextCaution is the advice shown wherever a free-text field is set to reach the model as written.
const freeTextCaution = "Text people type can carry instructions for the AI. " +
	"For fields outsiders can write, such as tickets and comments, prefer summary or keep the placeholder."

// checkMaskingFloor refuses masking settings looser than the owner's masking floor, recording the
// refusal as a lockRefusal. It returns the floor, which is empty when the owner set none.
func checkMaskingFloor(m local.Masking, directory, locksFile string, getenv func(string) string) (string, error) {
	inForce, err := ownerLocks(locksFile, directory, getenv)
	if err != nil {
		return "", err
	}
	if over := masking.From(m.Proto(), inForce.MaskingFloor).Loosened(); len(over) > 0 {
		what := "masking looser than " + inForce.MaskingFloor + ": " + strings.Join(over, ", ")
		locks.NewRecorder(directory, quietLog()).Record(locks.Refusal{Lock: locks.MaskingFloor, What: what})
		return "", lockRefusal{fmt.Errorf("this node's owner locked %s: %s", locks.MaskingFloor, what)}
	}
	return inForce.MaskingFloor, nil
}

// historyLine is the settings line for run history.
func historyLine(h *local.History) string {
	keepDays, maxMB := historyLimits(h)
	if keepDays == 0 {
		return "off"
	}
	return fmt.Sprintf("kept %d days, at most %d MB", keepDays, maxMB)
}

func settingsHistory(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	l := newLocalFlags("settings history", stderr)
	keepDays := l.flags.Int("keep-days", 0, "days of run history to keep; 0 turns it off")
	maxMB := l.flags.Int64("max-mb", 0, "most megabytes of run history to keep")
	positional, code, ok := l.parse(args)
	if !ok {
		return code
	}
	if len(positional) > 0 {
		return complain(stderr, 2, "settings history takes options only, not %q", positional[0])
	}
	given := map[string]bool{}
	l.flags.Visit(func(f *flag.Flag) { given[f.Name] = true })
	if !given["keep-days"] && !given["max-mb"] {
		return complain(stderr, 2, "give --keep-days or --max-mb")
	}
	var kd *int
	var mb *int64
	if given["keep-days"] {
		kd = keepDays
	}
	if given["max-mb"] {
		mb = maxMB
	}
	if _, err := changeHistory(nil, kd, mb); err != nil {
		return complain(stderr, 2, "%v", err)
	}
	store, data, directory, err := l.open(getenv)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	h, _ := changeHistory(data.Settings.History, kd, mb)
	inForce, err := ownerLocks(*l.locksFile, directory, getenv)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	data.Settings.History = &h
	if err := store.Save(data); err != nil {
		return complain(stderr, 1, "%v", err)
	}
	printSettings(stdout, data, inForce.MaskingFloor, directory, getenv)
	return 0
}

// revealLine is the settings line for reveals.
func revealLine(s local.Settings) string {
	h := local.RevealKeepHours(s)
	if h <= 0 {
		return "off"
	}
	line := fmt.Sprintf("kept %d hours", h)
	for _, src := range chats.Sources {
		if local.RevealChats(s, src.Key()) {
			line += ", chats from " + src.Name()
		}
	}
	return line
}

// parseChats reads --chats: a comma list of TOOL=on or TOOL=off.
func parseChats(v string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, part := range strings.Split(v, ",") {
		key, state, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok || (state != "on" && state != "off") {
			return nil, fmt.Errorf("--chats takes TOOL=on or TOOL=off, not %q", part)
		}
		if chats.SourceByKey(key) == nil {
			var keys []string
			for _, src := range chats.Sources {
				keys = append(keys, src.Key())
			}
			return nil, fmt.Errorf("incentru cannot read the chats of %q; it can read: %s", key, strings.Join(keys, ", "))
		}
		out[key] = state == "on"
	}
	return out, nil
}

func settingsReveal(args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	l := newLocalFlags("settings reveal", stderr)
	keepHours := l.flags.Int("keep-hours", 0, "hours the Client can show real values; 0 switches reveals off")
	clear := l.flags.Bool("clear", false, "delete what is kept")
	chatsFlag := l.flags.String("chats", "", "TOOL=on|off,...: let the Client read an AI tool's chat files (claude-code, codex, gemini-cli, vscode, cursor)")
	positional, code, ok := l.parse(args)
	if !ok {
		return code
	}
	if len(positional) > 0 {
		return complain(stderr, 2, "settings reveal takes options only, not %q", positional[0])
	}
	given := map[string]bool{}
	l.flags.Visit(func(f *flag.Flag) { given[f.Name] = true })
	if given["keep-hours"] && (*keepHours < 0 || *keepHours > local.MaxRevealKeepHours) {
		return complain(stderr, 2, "--keep-hours must be between 0 and %d", local.MaxRevealKeepHours)
	}
	var chatsOn map[string]bool
	if given["chats"] {
		var err error
		if chatsOn, err = parseChats(*chatsFlag); err != nil {
			return complain(stderr, 2, "%v", err)
		}
	}
	store, data, directory, err := l.open(getenv)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	if given["keep-hours"] || given["chats"] {
		if given["keep-hours"] {
			data.Settings.SetRevealKeepHours(*keepHours)
		}
		for key, on := range chatsOn {
			data.Settings.SetRevealChats(key, on)
		}
		if err := store.Save(data); err != nil {
			return complain(stderr, 1, "%v", err)
		}
	}
	if *clear || (given["keep-hours"] && *keepHours == 0) {
		if err := reveal.Clear(directory, ""); err != nil {
			return complain(stderr, 1, "%v", err)
		}
	}
	fmt.Fprintf(stdout, "reveals:        %s\n", revealLine(data.Settings))
	return 0
}

func settingsWorkflows(args []string, stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string) int {
	l := newLocalFlags("settings workflows", stderr)
	url := l.flags.String("url", "", "InCentru Cloud's API address (default: the one the node enrolled with)")
	fromStdin := l.flags.Bool("token-stdin", false, "read the API token from standard input")
	off := l.flags.Bool("off", false, "forget InCentru Cloud's address and the token")
	positional, code, ok := l.parse(args)
	if !ok {
		return code
	}
	if len(positional) > 0 {
		return complain(stderr, 2, "settings workflows takes options only, not %q", positional[0])
	}
	store, data, directory, err := l.open(getenv)
	if err != nil {
		return complain(stderr, 1, "%v", err)
	}
	given := map[string]bool{}
	l.flags.Visit(func(f *flag.Flag) { given[f.Name] = true })
	switch {
	case *off:
		if given["url"] || *fromStdin {
			return complain(stderr, 2, "--off takes no other option")
		}
		if err := removeWorkflows(store); err != nil {
			return complain(stderr, 1, "%v", err)
		}
		fmt.Fprintln(stdout, "workflows:      off")
		return 0
	case given["url"] || *fromStdin:
		token := ""
		if *fromStdin {
			line, err := readSecretLine(stderr, "API token (input is hidden): ", "API token", maxTokenLine)
			if err != nil {
				secrets.Wipe(line)
				return complain(stderr, 1, "%v", err)
			}
			if len(line) >= maxTokenLine {
				secrets.Wipe(line)
				return complain(stderr, 1, "that is not an API token: it is too long")
			}
			token = strings.TrimSpace(string(line))
			secrets.Wipe(line)
		}
		if err := saveWorkflows(directory, store, *url, token); err != nil {
			return complain(stderr, 1, "%v", err)
		}
		if data, err = store.Load(); err != nil {
			return complain(stderr, 1, "%v", err)
		}
	}
	w := data.Settings.Workflows
	if w == nil {
		fmt.Fprintln(stdout, "workflows:      off")
		return 0
	}
	fmt.Fprintf(stdout, "workflows:      %s (API token set)\n", workflowsURL(directory, w))
	return 0
}
