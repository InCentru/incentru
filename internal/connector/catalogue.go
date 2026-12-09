// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package connector

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/InCentru/incentru/contract"
)

// Catalogue writes docs/connectors.md: every bundled module, with its form, actions,
// capabilities and privacy defaults, in Markdown.
func Catalogue() ([]byte, error) {
	ms, err := bundled()
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	b.WriteString("# Connectors\n\n")
	b.WriteString("The connectors bundled with incentru. This page is generated from each connector's module\n")
	b.WriteString("(`internal/connector/modules/<key>/connector.json`); [the connector contract](connector-contract.md)\n")
	b.WriteString("describes the format, and [Write a connector](write-a-connector.md) shows how to write one.\n\n")
	b.WriteString("The connectors for vendor systems are changed in the [integrations repository](https://github.com/InCentru/integrations).\n")
	b.WriteString("The copies here come from its signed releases, pinned in `internal/connector/integrations.lock.json`\n")
	b.WriteString("and updated with `go run ./tools/integrations vendor`; see [Integration releases](integration-releases.md#bundled-copies).\n\n")
	b.WriteString("`incentru connector list` prints the same list on any machine. More systems can be connected with\nintegrations from the marketplace: see [Integrations](integrations.md).\n\n")
	b.WriteString("| Connector | Key | Kind | Category | What it does |\n|---|---|---|---|---|\n")
	keys := slices.Sorted(maps.Keys(ms))
	for _, k := range keys {
		m := ms[k]
		fmt.Fprintf(&b, "| [%s](#%s) | `%s` | %s | %s | %s |\n", m.Name, k, k, m.Kind, m.Category, cell(m.Description))
	}
	for _, k := range keys {
		writeModule(&b, ms[k])
	}
	return []byte(b.String()), nil
}

// ModuleDoc describes a module in Markdown, as docs/connectors.md does: its form, actions,
// capabilities and privacy defaults.
func ModuleDoc(m *Module) string {
	var b strings.Builder
	writeModule(&b, m)
	return b.String()
}

func writeModule(b *strings.Builder, m *Module) {
	fmt.Fprintf(b, "\n<a id=\"%s\"></a>\n\n## %s\n\n%s\n\n", m.Key, m.Name, m.Description)
	caps := "none"
	if len(m.Capabilities) > 0 {
		caps = strings.Join(m.Capabilities, ", ")
	}
	fmt.Fprintf(b, "Key `%s`, %s module, version %s, published by %s. Capabilities: %s.\n", m.Key, m.Kind, m.Version, m.Publisher, caps)
	if len(m.Connection.Setup) > 0 {
		b.WriteString("\n**Setup**\n\n")
		for i, s := range m.Connection.Setup {
			fmt.Fprintf(b, "%d. %s\n", i+1, s)
		}
	}
	if len(m.Connection.Fields) > 0 {
		b.WriteString("\n**Connection fields**\n\n| Field | Type | | What it is |\n|---|---|---|---|\n")
		for _, f := range m.Connection.Fields {
			var notes []string
			if f.Required {
				notes = append(notes, "required")
			}
			if f.Secret {
				notes = append(notes, "secret")
			}
			if f.Group == "advanced" {
				notes = append(notes, "advanced")
			}
			fmt.Fprintf(b, "| `%s` (%s) | %s | %s | %s |\n", f.Key, cell(f.Label), cmpOr(f.Type, "string"), strings.Join(notes, ", "), cell(f.Help))
		}
	}
	b.WriteString("\n**Actions**\n\n| Action | | What it does |\n|---|---|---|\n")
	for _, k := range m.ActionKeys() {
		a := m.Actions[k]
		mode := "changes"
		if a.ReadOnly {
			mode = "reads"
		}
		fmt.Fprintf(b, "| `%s` (%s) | %s | %s |\n", k, cell(a.Title), mode, cell(a.Description))
	}
	classes := m.FieldClasses()
	if len(classes) > 0 || len(m.Privacy.Kinds) > 0 || m.Privacy.OutsideContent || len(m.Privacy.Controls) > 0 ||
		m.Privacy.Preset != "" || len(m.Privacy.Defaults) > 0 {
		b.WriteString("\n**Privacy defaults** on this connector's connections\n\n")
		for _, class := range contract.Classes {
			var fields []string
			for f, c := range classes {
				if c == class {
					fields = append(fields, "`"+f+"`")
				}
			}
			if len(fields) > 0 {
				slices.Sort(fields)
				fmt.Fprintf(b, "- %s: %s\n", class, strings.Join(fields, ", "))
			}
		}
		for _, f := range slices.Sorted(maps.Keys(m.Privacy.Kinds)) {
			fmt.Fprintf(b, "- `%s` hides behind a `%s` placeholder\n", f, m.Privacy.Kinds[f])
		}
		if m.Privacy.OutsideContent {
			b.WriteString("- holds text people outside an AI session can write\n")
		}
		for _, ctl := range m.Privacy.Controls {
			fmt.Fprintf(b, "- privacy control **%s** (`%s`): sets %s to one of %s", cell(ctl.Title), ctl.Key,
				"`"+strings.Join(ctl.Fields, "`, `")+"`", strings.Join(ctl.Rules, ", "))
			if ctl.Default != "" {
				fmt.Fprintf(b, "; recommended: %s", ctl.Default)
			}
			b.WriteString("\n")
		}
		if m.Privacy.Preset != "" {
			fmt.Fprintf(b, "- recommended preset for new connections: `%s`\n", m.Privacy.Preset)
		}
		for _, class := range slices.Sorted(maps.Keys(m.Privacy.Defaults)) {
			d := m.Privacy.Defaults[class]
			fmt.Fprintf(b, "- recommended for %s fields: %s (%s)\n", class, d.Rule, cell(d.Why))
		}
	}
}

// cell makes text fit a Markdown table cell.
func cell(s string) string {
	return strings.ReplaceAll(strings.Join(strings.Fields(s), " "), "|", `\|`)
}
