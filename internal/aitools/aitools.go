// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Package aitools knows how AI tools that speak MCP are told about an MCP server: the
// configuration each one reads, where that file lives, and the command some of them offer
// instead. No tool is preferred; they are listed side by side.
package aitools

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/InCentru/incentru/internal/i18n"
)

// Name is the MCP server name every tool is given.
const Name = "incentru"

// Server is the command a tool starts to reach incentru over MCP on stdin and stdout.
type Server struct {
	Command string
	Args    []string
}

// Env is what file locations depend on.
type Env struct {
	GOOS      string // runtime.GOOS
	Home      string // os.UserHomeDir
	ConfigDir string // os.UserConfigDir
	AppData   string // %APPDATA% on Windows
	CodexHome string // $CODEX_HOME, when set
	// LocalAppData is %LOCALAPPDATA% on Windows.
	LocalAppData string
}

type format int

const (
	formatJSON format = iota
	formatTOML
	formatPlain
)

// Tool is one AI tool and how it is given an MCP server.
type Tool struct {
	ID   string
	Name string
	How  string
	// UserFile is the file that gives every project the server, or "" when incentru doesn't
	// write one for this tool.
	UserFile func(Env) string
	// ProjectFile is the file, relative to a project's directory, that gives that project the
	// server, or "".
	ProjectFile string
	// Unwritable says why incentru doesn't write a file at user scope, when UserFile is nil.
	Unwritable string
	// AllowUserFile and AllowProjectFile are the settings files whose allow rules let tools run
	// without asking, for every project or for one; empty when incentru doesn't write them.
	AllowUserFile    func(Env) string
	AllowProjectFile string
	// RulesUserFile is the rules file the tool reads in every project, or nil when it has none;
	// RulesProjectFile is the one it reads in a project's directory.
	RulesUserFile    func(Env) string
	RulesProjectFile string
	// Programs are commands whose presence on this computer means the tool is installed, and
	// Places are folders or app bundles whose existence means the same.
	Programs []string
	Places   func(Env) []string
	// ServerFile is where a tool with no UserFile keeps its servers for every project; incentru
	// only reads it.
	ServerFile func(Env) string
	// Restart says in plain words how to make the tool see incentru once it is added.
	Restart string

	format format
	key    string // the JSON object that holds the servers, or the TOML table prefix
	stdio  bool   // the entry carries "type": "stdio"
	add    func(Server, string) string
	// addArgs is the add command as program and arguments, run with no shell.
	addArgs func(Server) []string
	// allowRule is the tool's permission rule for an incentru tool name, or a name prefix
	// ending in "*".
	allowRule func(string) string
}

// ReadTools are the incentru tools that only read, besides every tool whose name starts with
// ReadPrefix (one per action of a connection that only reads).
var ReadTools = []string{"connections", "test_connection", "discover", "search", "find", "ask_to_see", ShowTool, WorkflowsTool, RunResultTool, "tasks", "task_result"}

// ShowTool is the incentru tool that shows the user a text with the real values in the Client.
const ShowTool = "show_user"

// WorkflowsTool lists the organisation's workflows the user may run, and RunResultTool reads one
// of their runs. Both only read.
const (
	WorkflowsTool = "workflows"
	RunResultTool = "run_result"
)

// ReadPrefix starts the name of every per-connection incentru tool that only reads.
const ReadPrefix = "read_"

// AllowAdvice says, for any AI tool, how to let reads run without asking.
const AllowAdvice = "To let reads run without asking, allow the incentru tools connections, test_connection, " +
	"discover, search, find, ask_to_see, show_user, tasks, task_result, workflows and run_result, and every tool whose name starts with read_. The other tools change a system: " +
	"keep asking for those."

// AllowRules are the permission rules that let incentru's reads run without asking, or nil when
// incentru doesn't know the tool's rule format.
func (t Tool) AllowRules() []string {
	if t.allowRule == nil {
		return nil
	}
	var out []string
	for _, r := range ReadTools {
		out = append(out, t.allowRule(r))
	}
	return append(out, t.allowRule(ReadPrefix+"*"))
}

// MergeAllow adds the allow rules to a settings file's permissions.allow and returns the new
// file. Everything else in the file is kept, though JSON keys come out sorted. changed is false
// when every rule is there already. A file that can't be parsed is never rewritten.
func (t Tool) MergeAllow(existing []byte) (out []byte, changed bool, err error) {
	top := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(existing)) > 0 {
		if err := json.Unmarshal(existing, &top); err != nil || top == nil {
			return nil, false, ErrNotJSON
		}
	}
	perms := map[string]json.RawMessage{}
	if raw, ok := top["permissions"]; ok && string(bytes.TrimSpace(raw)) != "null" {
		if err := json.Unmarshal(raw, &perms); err != nil || perms == nil {
			return nil, false, errors.New(`its "permissions" is not an object`)
		}
	}
	var allow []string
	if raw, ok := perms["allow"]; ok && string(bytes.TrimSpace(raw)) != "null" {
		if err := json.Unmarshal(raw, &allow); err != nil {
			return nil, false, errors.New(`its "permissions.allow" is not a list of rules`)
		}
	}
	for _, r := range t.AllowRules() {
		if !slices.Contains(allow, r) {
			allow, changed = append(allow, r), true
		}
	}
	if !changed {
		return existing, false, nil
	}
	if perms["allow"], err = marshal(allow, false); err != nil {
		return nil, false, err
	}
	if top["permissions"], err = marshal(perms, false); err != nil {
		return nil, false, err
	}
	out, err = marshal(top, true)
	return out, err == nil, err
}

// Tools returns the tools incentru can set up, in the order they are shown. Locations come from
// each tool's documentation as of 2026-11; a tool that moves its file is still served by the
// snippet and the generic entry.
func Tools() []Tool {
	return []Tool{
		{
			// https://cursor.com/docs/context/mcp (its docs list type "stdio" as required)
			ID: "cursor", Name: "Cursor",
			How:         i18n.T(i18n.English, "Add this to .cursor/mcp.json in your project, or to ~/.cursor/mcp.json for every project."),
			UserFile:    home(".cursor", "mcp.json"),
			ProjectFile: ".cursor/mcp.json",
			format:      formatJSON, key: "mcpServers", stdio: true,
			Programs: []string{"cursor"},
			Places: func(e Env) []string {
				return byOS(e, []string{filepath.Join(e.Home, ".cursor")},
					"/Applications/Cursor.app", filepath.Join(e.LocalAppData, "Programs", "cursor"))
			},
			Restart: i18n.T(i18n.English, "Quit Cursor and open it again. incentru then shows under Settings, MCP."),
		},
		{
			// https://code.claude.com/docs/en/mcp
			ID: "claude-code", Name: "Claude Code",
			How:         i18n.T(i18n.English, "Run this once in a terminal, or add the JSON to .mcp.json in your project."),
			ProjectFile: ".mcp.json",
			Unwritable:  i18n.T(i18n.English, "Claude Code keeps servers for every project in ~/.claude.json, which incentru doesn't edit"),
			// https://code.claude.com/docs/en/permissions
			AllowUserFile:    home(".claude", "settings.json"),
			AllowProjectFile: ".claude/settings.json",
			allowRule:        func(tool string) string { return "mcp__" + Name + "__" + tool },
			format:           formatJSON, key: "mcpServers",
			add: func(s Server, goos string) string {
				return "claude mcp add --scope user " + Name + " -- " + commandLine(s, goos)
			},
			addArgs: func(s Server) []string {
				return append([]string{"claude", "mcp", "add", "--scope", "user", Name, "--", s.Command}, args(s)...)
			},
			// https://code.claude.com/docs/en/memory
			RulesUserFile: home(".claude", "CLAUDE.md"), RulesProjectFile: "CLAUDE.md",
			Programs:   []string{"claude"},
			Places:     func(e Env) []string { return []string{filepath.Join(e.Home, ".claude")} },
			ServerFile: home(".claude.json"),
			Restart:    i18n.T(i18n.English, "Start a new Claude Code session; a session that is already open doesn't see incentru."),
		},
		{
			// https://modelcontextprotocol.io/docs/develop/connect-local-servers
			ID: "claude-desktop", Name: "Claude Desktop",
			How: i18n.T(i18n.English, "Add this to claude_desktop_config.json, then restart the app."),
			UserFile: func(e Env) string {
				switch e.GOOS {
				case "darwin":
					return filepath.Join(e.Home, "Library", "Application Support", "Claude", "claude_desktop_config.json")
				case "windows":
					return filepath.Join(e.AppData, "Claude", "claude_desktop_config.json")
				default:
					return filepath.Join(e.ConfigDir, "Claude", "claude_desktop_config.json")
				}
			},
			format: formatJSON, key: "mcpServers",
			Places: func(e Env) []string {
				t, _ := Find("claude-desktop")
				return byOS(e, []string{filepath.Dir(t.UserFile(e))},
					"/Applications/Claude.app", filepath.Join(e.LocalAppData, "AnthropicClaude"))
			},
			Restart: i18n.T(i18n.English, "Quit Claude Desktop completely, from the menu bar or the tray and not only its window, then open it again."),
		},
		{
			// https://code.visualstudio.com/docs/agents/reference/mcp-configuration
			ID: "vscode", Name: "VS Code",
			How:         i18n.T(i18n.English, "Add this to .vscode/mcp.json in your project, or run the command to add it for every project."),
			ProjectFile: ".vscode/mcp.json",
			Unwritable:  i18n.T(i18n.English, "VS Code keeps servers for every project in its user profile; use the command instead"),
			format:      formatJSON, key: "servers", stdio: true,
			Programs: []string{"code"},
			Places: func(e Env) []string {
				return byOS(e, []string{filepath.Join(e.ConfigDir, "Code")}, "/Applications/Visual Studio Code.app", "")
			},
			ServerFile: func(e Env) string { return filepath.Join(e.ConfigDir, "Code", "User", "mcp.json") },
			Restart:    i18n.T(i18n.English, "Reload VS Code (Developer: Reload Window), or quit it and open it again. incentru then shows in the chat's tools."),
			add: func(s Server, goos string) string {
				raw, _ := marshal(struct {
					Name string `json:"name"`
					entry
				}{Name, entry{Type: "stdio", Command: s.Command, Args: args(s)}}, false)
				return "code --add-mcp " + quote(strings.TrimSpace(string(raw)), goos)
			},
			addArgs: func(s Server) []string {
				raw, _ := marshal(struct {
					Name string `json:"name"`
					entry
				}{Name, entry{Type: "stdio", Command: s.Command, Args: args(s)}}, false)
				return []string{"code", "--add-mcp", strings.TrimSpace(string(raw))}
			},
		},
		{
			// https://developers.openai.com/codex/mcp; $CODEX_HOME moves ~/.codex
			ID: "codex", Name: "Codex CLI",
			How: i18n.T(i18n.English, "Add this to ~/.codex/config.toml, or run the command."),
			UserFile: func(e Env) string {
				if e.CodexHome != "" {
					return filepath.Join(e.CodexHome, "config.toml")
				}
				return filepath.Join(e.Home, ".codex", "config.toml")
			},
			// https://developers.openai.com/codex/guides/agents-md
			RulesUserFile: func(e Env) string {
				if e.CodexHome != "" {
					return filepath.Join(e.CodexHome, "AGENTS.md")
				}
				return filepath.Join(e.Home, ".codex", "AGENTS.md")
			},
			format: formatTOML, key: "mcp_servers",
			Programs: []string{"codex"},
			Places: func(e Env) []string {
				if e.CodexHome != "" {
					return []string{e.CodexHome}
				}
				return []string{filepath.Join(e.Home, ".codex")}
			},
			Restart: i18n.T(i18n.English, "Start a new Codex session."),
			add: func(s Server, goos string) string {
				return "codex mcp add " + Name + " -- " + commandLine(s, goos)
			},
		},
		{
			// https://github.com/google-gemini/gemini-cli/blob/main/docs/tools/mcp-server.md (add defaults
			// to project scope, so the command names user scope)
			ID: "gemini", Name: "Gemini CLI",
			How:         i18n.T(i18n.English, "Add this to ~/.gemini/settings.json, or to .gemini/settings.json in your project, or run the command."),
			UserFile:    home(".gemini", "settings.json"),
			ProjectFile: ".gemini/settings.json",
			// https://github.com/google-gemini/gemini-cli/blob/main/docs/cli/gemini-md.md
			RulesUserFile: home(".gemini", "GEMINI.md"), RulesProjectFile: "GEMINI.md",
			format: formatJSON, key: "mcpServers",
			Programs: []string{"gemini"},
			Places:   func(e Env) []string { return []string{filepath.Join(e.Home, ".gemini")} },
			Restart:  i18n.T(i18n.English, "Start a new Gemini CLI session."),
			add: func(s Server, goos string) string {
				return "gemini mcp add --scope user " + Name + " " + commandLine(s, goos)
			},
		},
		{
			// https://lmstudio.ai/docs/app/mcp opens the file from the app (Program, Install, Edit
			// mcp.json); it lives at ~/.lmstudio/mcp.json
			ID: "lm-studio", Name: "LM Studio",
			How:      i18n.T(i18n.English, "Add this to LM Studio's mcp.json (Program, Install, Edit mcp.json) to use incentru with a model on your own machine."),
			UserFile: home(".lmstudio", "mcp.json"),
			format:   formatJSON, key: "mcpServers",
			Programs: []string{"lms"},
			Places: func(e Env) []string {
				return byOS(e, []string{filepath.Join(e.Home, ".lmstudio")}, "/Applications/LM Studio.app", "")
			},
			Restart: i18n.T(i18n.English, "Quit LM Studio and open it again, then turn on incentru in the chat's tools."),
		},
		{
			ID: "generic", Name: "Any MCP client",
			How:        i18n.T(i18n.English, "Any tool that speaks MCP over standard input and output can start incentru, including chat apps that run a local model. Most take this JSON; others ask for the command and its arguments."),
			Unwritable: i18n.T(i18n.English, "there is no file to write for an unnamed tool; paste this into its MCP settings"),
			format:     formatPlain, key: "mcpServers",
		},
	}
}

// Configured says some AI tool's settings for every project name the MCP server called server.
func Configured(e Env, server string) bool {
	for _, t := range Tools() {
		if t.HasServer(e, server) {
			return true
		}
	}
	return false
}

// HasServer says the tool's settings for every project name the MCP server called server.
func (t Tool) HasServer(e Env, server string) bool {
	file := t.UserFile
	if file == nil {
		file = t.ServerFile
	}
	if file == nil {
		return false
	}
	path := file(e)
	if path == "" {
		return false
	}
	raw, err := os.ReadFile(path)
	return err == nil && (bytes.Contains(raw, []byte(strconv.Quote(server))) || bytes.Contains(raw, []byte("[mcp_servers."+server+"]")))
}

// Found says the tool looks installed: look finds one of its programs, or exists finds one of
// its places. A folder left behind by an uninstalled tool also counts.
func (t Tool) Found(e Env, look func(string) (string, error), exists func(string) bool) bool {
	for _, p := range t.Programs {
		if _, err := look(p); err == nil {
			return true
		}
	}
	if t.Places == nil {
		return false
	}
	for _, p := range t.Places(e) {
		if p != "" && exists(p) {
			return true
		}
	}
	return false
}

// byOS is the places on every system plus the macOS or Windows one, when set.
func byOS(e Env, all []string, darwin, windows string) []string {
	switch {
	case e.GOOS == "darwin" && darwin != "":
		return append(all, darwin)
	case e.GOOS == "windows" && windows != "" && e.LocalAppData != "":
		return append(all, windows)
	}
	return all
}

// Find returns the tool with the given id.
func Find(id string) (Tool, bool) {
	for _, t := range Tools() {
		if t.ID == id {
			return t, true
		}
	}
	return Tool{}, false
}

func home(parts ...string) func(Env) string {
	return func(e Env) string { return filepath.Join(append([]string{e.Home}, parts...)...) }
}

// AddCommand is the command that adds the server to the tool, or "" if the tool has none.
func (t Tool) AddCommand(s Server, goos string) string {
	if t.add == nil {
		return ""
	}
	return t.add(s, goos)
}

// AddArgs is the add command as a program and its arguments, to run without a shell, or nil
// when the tool has none or incentru writes its file instead.
func (t Tool) AddArgs(s Server) []string {
	if t.addArgs == nil {
		return nil
	}
	return t.addArgs(s)
}

// RulesFile is the rules file the tool reads in a project's directory: AGENTS.md unless the
// tool reads a file of its own.
func (t Tool) RulesFile() string {
	if t.RulesProjectFile != "" {
		return t.RulesProjectFile
	}
	return "AGENTS.md"
}

// Snippet is what to paste into the tool's configuration.
func (t Tool) Snippet(s Server) string {
	switch t.format {
	case formatTOML:
		return tomlBlock(t, s)
	case formatPlain:
		raw, _ := marshal(map[string]any{t.key: map[string]any{Name: t.entry(s)}}, true)
		return string(raw) + "\ncommand: " + s.Command + "\nargs:    " + strings.Join(args(s), " ") + "\n"
	default:
		raw, _ := marshal(map[string]any{t.key: map[string]any{Name: t.entry(s)}}, true)
		return string(raw)
	}
}

type entry struct {
	Type    string   `json:"type,omitempty"`
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

func (t Tool) entry(s Server) entry {
	e := entry{Command: s.Command, Args: args(s)}
	if t.stdio {
		e.Type = "stdio"
	}
	return e
}

func args(s Server) []string {
	if s.Args == nil {
		return []string{}
	}
	return s.Args
}

// marshal is JSON without HTML escaping, indented by two spaces and ending in a newline when
// indent is set.
func marshal(v any, indent bool) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if indent {
		enc.SetIndent("", "  ")
	}
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// ErrNotJSON means a configuration file couldn't be read as JSON, often because it has comments.
var ErrNotJSON = errors.New("has comments or is not plain JSON")

// Merge puts the server into a tool's existing configuration file and returns the new file.
// Everything else in the file is kept, though JSON keys come out sorted. changed is false when
// the file already has this exact entry. A file that can't be parsed is never rewritten.
func (t Tool) Merge(existing []byte, s Server) (out []byte, changed bool, err error) {
	switch t.format {
	case formatTOML:
		out = mergeTOML(t, existing, s)
		return out, !bytes.Equal(out, existing), nil
	case formatPlain:
		return nil, false, errors.New(t.Unwritable)
	}
	top := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(existing)) > 0 {
		if err := json.Unmarshal(existing, &top); err != nil || top == nil {
			return nil, false, ErrNotJSON
		}
	}
	servers := map[string]json.RawMessage{}
	if raw, ok := top[t.key]; ok && string(bytes.TrimSpace(raw)) != "null" {
		if err := json.Unmarshal(raw, &servers); err != nil || servers == nil {
			return nil, false, fmt.Errorf("its %q is not an object", t.key)
		}
	}
	want, err := marshal(t.entry(s), false)
	if err != nil {
		return nil, false, err
	}
	want = bytes.TrimSpace(want)
	if old, ok := servers[Name]; ok {
		var c bytes.Buffer
		if json.Compact(&c, old) == nil && bytes.Equal(c.Bytes(), want) {
			return existing, false, nil
		}
	}
	servers[Name] = want
	if top[t.key], err = marshal(servers, false); err != nil {
		return nil, false, err
	}
	out, err = marshal(top, true)
	return out, err == nil, err
}

// tomlBlock is the server's table in Codex's config.toml.
func tomlBlock(t Tool, s Server) string {
	quoted := make([]string, 0, len(s.Args))
	for _, a := range args(s) {
		quoted = append(quoted, tomlString(a))
	}
	return "[" + t.key + "." + Name + "]\ncommand = " + tomlString(s.Command) + "\nargs = [" + strings.Join(quoted, ", ") + "]\n"
}

// mergeTOML replaces the server's table, up to the next table header, or appends it. Sub-tables
// such as its env are kept.
func mergeTOML(t Tool, existing []byte, s Server) []byte {
	block := tomlBlock(t, s)
	header := "[" + t.key + "." + Name + "]"
	lines := strings.SplitAfter(string(existing), "\n")
	start := -1
	for i, l := range lines {
		if strings.TrimSpace(l) == header {
			start = i
			break
		}
	}
	if start < 0 {
		text := string(existing)
		switch {
		case strings.TrimSpace(text) == "":
			return []byte(block)
		case !strings.HasSuffix(text, "\n"):
			text += "\n"
		}
		return []byte(text + "\n" + block)
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "[") {
			end = i
			break
		}
	}
	for end > start+1 && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	return []byte(strings.Join(lines[:start], "") + block + strings.Join(lines[end:], ""))
}

// tomlString is s as a TOML basic string.
func tomlString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '\\' || r == '"':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\u%04X`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// commandLine is the server's command and arguments as typed in a shell.
func commandLine(s Server, goos string) string {
	parts := []string{quote(s.Command, goos)}
	for _, a := range args(s) {
		parts = append(parts, quote(a, goos))
	}
	return strings.Join(parts, " ")
}

// quote quotes s for a POSIX shell, or for Windows when goos is "windows", when it needs it.
func quote(s, goos string) string {
	if goos == "windows" {
		if s != "" && !strings.ContainsAny(s, " \t\"&|<>^%") {
			return s
		}
		return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
	}
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./=:@") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// Guide is what `incentru instructions` prints: a short note for an AI tool's rules file.
const Guide = `## Systems reached through incentru

- Reach the directory, databases and APIs that incentru connects through the ` + "`incentru`" + ` MCP server
  only. Never ask for their credentials or connect to them another way.
- Call ` + "`connections`" + ` first to see what is available, and ` + "`discover`" + ` before guessing fields.
- Values like ` + "`[name 2]` or `[email 1]`" + ` are placeholders for data incentru keeps on this machine.
  Pass them back exactly as they are, in any input. Don't guess, expand or reformat them.
- A free text incentru holds back arrives as ` + "`{\"text\": \"[text 1]\", \"characters\": 120, \"language\": \"en\"}`" + `.
  Pass ` + "`[text 1]`" + ` in an input to use the text there. It may also come with ` + "`\"summary\"`" + `: what a
  model on the user's machine read in it (intent, facts, concerns), with values as placeholders. A
  summary can be wrong or leave things out: check a detail only the summary gives before acting on it.
- Read a connection's ` + "`about`" + ` (in ` + "`connections`" + `) before guessing an API's paths or fields.
- ` + "`connections`, `test_connection`, `discover`, `search`" + ` and every tool whose name starts with
  ` + "`read_`" + ` only read. The other tools change a system: run them with ` + "`dry_run`" + ` first, show
  the user what would change, and make the change only after they agree.
- When a result ends with a link to the app, offer it to the user (for example: open
  the 3 people in the Client). There they see the result with the real values, on their machine;
  the Client runs in the background, and ` + "`incentru`" + ` opens it. To show the user a plan, a
  table or an answer with the real values, write it with the placeholders, call ` + "`show_user`" + ` and
  give them its link. ` + "`show_user`" + ` only reads.
- If a lock or read-only mode refuses an action, say so. Don't look for a way around it.
- A placeholder is filled in only on the system its value came from, or on one the user allowed a
  flow to. If a call is refused because a value would go to another system, tell the user which
  flow the message names. Don't look for a way around it.
`

// Markers bound the guide when it is written into a file, so it can be replaced later.
const (
	GuideStart = "<!-- incentru:start -->"
	GuideEnd   = "<!-- incentru:end -->"
)

// MergeGuide puts the guide, between its markers, into a rules file: in place of an earlier
// copy, or at the end.
func MergeGuide(existing []byte) (out []byte, changed bool) {
	block := GuideStart + "\n" + Guide + GuideEnd + "\n"
	text := string(existing)
	if i := strings.Index(text, GuideStart); i >= 0 {
		if j := strings.Index(text[i:], GuideEnd); j >= 0 {
			rest := text[i+j+len(GuideEnd):]
			rest = strings.TrimPrefix(rest, "\n")
			out = []byte(text[:i] + block + rest)
			return out, !bytes.Equal(out, existing)
		}
	}
	switch {
	case strings.TrimSpace(text) == "":
		text = ""
	case strings.HasSuffix(text, "\n"):
		text += "\n"
	default:
		text += "\n\n"
	}
	return []byte(text + block), true
}

// clientNames maps the names AI tools send when they connect (MCP clientInfo) to the names
// people know them by, most specific pattern first.
var clientNames = []struct {
	match *regexp.Regexp
	name  string
}{
	{regexp.MustCompile(`(?i)claude.?code`), "Claude Code"},
	{regexp.MustCompile(`(?i)^claude`), "Claude Desktop"},
	{regexp.MustCompile(`(?i)cursor`), "Cursor"},
	{regexp.MustCompile(`(?i)visual studio code|vscode`), "VS Code"},
	{regexp.MustCompile(`(?i)codex`), "Codex"},
	{regexp.MustCompile(`(?i)gemini`), "Gemini CLI"},
	{regexp.MustCompile(`(?i)lm.?studio`), "LM Studio"},
}

// DisplayName is the name people know an AI tool by, from the name it sends when it connects.
// An unknown tool keeps the name it sent.
func DisplayName(client string) string {
	for _, c := range clientNames {
		if c.match.MatchString(client) {
			return c.name
		}
	}
	return client
}

// EntryState says what a tool's settings for every project hold for incentru.
type EntryState int

const (
	// EntryNone means the settings file is missing or has no incentru entry.
	EntryNone EntryState = iota
	// EntryFound means the file has an incentru entry, returned with it.
	EntryFound
	// EntryUnreadable means the file exists but its incentru entry couldn't be read.
	EntryUnreadable
)

// Entry reads the incentru entry from the tool's settings for every project: UserFile, or
// ServerFile for a tool that adds servers with its own command.
func (t Tool) Entry(e Env) (Server, EntryState) {
	file := t.UserFile
	if file == nil {
		file = t.ServerFile
	}
	if file == nil || t.format == formatPlain {
		return Server{}, EntryNone
	}
	path := file(e)
	if path == "" {
		return Server{}, EntryNone
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Server{}, EntryNone
	}
	if err != nil {
		return Server{}, EntryUnreadable
	}
	if t.format == formatTOML {
		return tomlEntry(t, raw)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return Server{}, EntryNone
	}
	var top map[string]json.RawMessage
	if json.Unmarshal(raw, &top) != nil || top == nil {
		if bytes.Contains(raw, []byte(strconv.Quote(Name))) {
			return Server{}, EntryUnreadable
		}
		return Server{}, EntryNone
	}
	var servers map[string]json.RawMessage
	if json.Unmarshal(top[t.key], &servers) != nil {
		return Server{}, EntryUnreadable
	}
	old, ok := servers[Name]
	if !ok {
		return Server{}, EntryNone
	}
	var got entry
	if json.Unmarshal(old, &got) != nil || got.Command == "" {
		return Server{}, EntryUnreadable
	}
	return Server{Command: got.Command, Args: got.Args}, EntryFound
}

// tomlEntry reads command and args from the server's table in a TOML file. It understands
// the lines tomlBlock writes: basic strings and a one-line array of them.
func tomlEntry(t Tool, raw []byte) (Server, EntryState) {
	header := "[" + t.key + "." + Name + "]"
	var s Server
	in, found := false, false
	for _, l := range strings.Split(string(raw), "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "[") {
			in = l == header
			found = found || in
			continue
		}
		if !in {
			continue
		}
		key, val, ok := strings.Cut(l, "=")
		if !ok {
			continue
		}
		val = strings.TrimSpace(val)
		switch strings.TrimSpace(key) {
		case "command":
			c, err := strconv.Unquote(val)
			if err != nil {
				return Server{}, EntryUnreadable
			}
			s.Command = c
		case "args":
			if !strings.HasPrefix(val, "[") || !strings.HasSuffix(val, "]") {
				return Server{}, EntryUnreadable
			}
			var list []string
			if json.Unmarshal([]byte(val), &list) != nil {
				return Server{}, EntryUnreadable
			}
			s.Args = list
		}
	}
	switch {
	case !found:
		return Server{}, EntryNone
	case s.Command == "":
		return Server{}, EntryUnreadable
	}
	return s, EntryFound
}
