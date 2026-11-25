# Changelog

Notable changes to the agent, newest first. Releases are tagged `vX.Y.Z`.

## Unreleased

### Added
- **`incentru setup <tool>` and `incentru instructions` connect any AI tool.** `incentru setup` lists the tools (`cursor`, `claude-code`, `claude-desktop`, `vscode`, `codex`, `gemini`, `lm-studio`, `generic`); `setup <tool>` prints the MCP configuration and, where the tool has one, its add command. `--write` adds it to the tool's file (user scope by default, `--project` for the project's file such as `.cursor/mcp.json`, `.mcp.json`, `.vscode/mcp.json` or `.gemini/settings.json`, `--file PATH` to choose): it keeps other servers and keys (JSON keys come out sorted), copies the old file to `<file>.bak`, and refuses a file with comments, printing the snippet instead. Claude Code's user scope (`~/.claude.json`) and VS Code's user profile are never written; it prints `claude mcp add --scope user …` or `code --add-mcp …`. `--command` sets the binary path (default: absolute; the PATH link is kept when it is the same file), and `--state-dir` and `--locks-file` are passed to the server. `incentru instructions` prints a short tool-neutral guide for a rules file (use the MCP server, call `connections` and `discover`, pass placeholders back unchanged, `dry_run` before changes, respect locks); `--write [--file F]` (default `AGENTS.md`) inserts or replaces it between `<!-- incentru:start -->` and `<!-- incentru:end -->`.

### Changed
- **The Client's Claude page is now AI tools.** One block per tool, plus the agent instructions. `/api/mcp` returns `{tools: [{id, name, how, file, snippet, command}], instructions}` instead of the Claude configurations. The usage text of `mcp` and `client` and the output of `incentru demo` are tool-neutral; `demo` points to `incentru setup <tool> --write`.
