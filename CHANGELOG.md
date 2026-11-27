# Changelog

Notable changes to the agent, newest first. Releases are tagged `vX.Y.Z`.

## Unreleased

### Added
- **The README leads with what `incentru` does** and a short recorded demo (`docs/demo/demo.gif`, made by `docs/demo/demo.tape`), and shows setup for several AI tools side by side. Material about InCentru Cloud moved to the end, under "Use with InCentru Cloud".
- **The Client is rebuilt.** It has the screens Start, Connections, What AI sees, AI tools and InCentru Cloud, in dark and light, and works at phone width. A connection shows what an AI can do with it, as reads and changes that ask first; a test reports counts from the target's description, never records; a new connection can be tested before it is saved. What AI sees previews the masking on an invented record, with the node's own masking rules. AI tools shows today's requests, changes and hidden values per tool.
- `incentru mcp` writes `activity.log` in the state directory: per call, the AI tool's name, the connection and action, whether it was a change, and how many values were hidden. Names and counts only; it moves to `activity.log.1` at 1 MiB.
- **`incentru setup <tool>` and `incentru instructions` connect any AI tool.** `incentru setup` lists the tools (`cursor`, `claude-code`, `claude-desktop`, `vscode`, `codex`, `gemini`, `lm-studio`, `generic`); `setup <tool>` prints the MCP configuration and, where the tool has one, its add command. `--write` adds it to the tool's file (user scope by default, `--project` for the project's file such as `.cursor/mcp.json`, `.mcp.json`, `.vscode/mcp.json` or `.gemini/settings.json`, `--file PATH` to choose): it keeps other servers and keys (JSON keys come out sorted), copies the old file to `<file>.bak`, and refuses a file with comments, printing the snippet instead. Claude Code's user scope (`~/.claude.json`) and VS Code's user profile are never written; it prints `claude mcp add --scope user …` or `code --add-mcp …`. `--command` sets the binary path (default: absolute; the PATH link is kept when it is the same file), and `--state-dir` and `--locks-file` are passed to the server. `incentru instructions` prints a short tool-neutral guide for a rules file (use the MCP server, call `connections` and `discover`, pass placeholders back unchanged, `dry_run` before changes, respect locks); `--write [--file F]` (default `AGENTS.md`) inserts or replaces it between `<!-- incentru:start -->` and `<!-- incentru:end -->`.
- Contributors sign the Contributor License Agreement in [CLA.md](CLA.md) with a comment on their pull request; a `cla` check records the signature.
- A bulk run can take its rows from a cohort query whose run data is sealed: the node opens the query's outputs, finds the rows, renames their columns if asked, and prepares each one. A row that does not fit the workflow's inputs fails on its own; the others still run.
- Testing a connection now reports, in plain words, what the account may do in the target (create and disable accounts, reset passwords, change group members), how to fix what it may not, and how many people, groups and folders it found. This covers LDAP and Active Directory, Keycloak, Microsoft Entra ID, Okta and Google Workspace; the checks only read. HTTP, SMTP and SQL connections report what they reached and who they signed in as.

### Changed
- `incentru service install` without a setup key now says first how to use incentru on its own (`incentru demo`, `incentru connection add`, `incentru setup <tool>`), and only then how to join InCentru Cloud with a setup key. It no longer prints `id: 'incentru': no such user` while creating the service user.
- A connection test in the Client no longer returns the test's output; it returns counts (`counts: [{label, n}]`) and the time it ran.
- **The Client's Claude page is now AI tools.** One block per tool, plus the agent instructions. `/api/mcp` returns `{tools: [{id, name, how, file, snippet, command}], instructions}` instead of the Claude configurations. The usage text of `mcp` and `client` and the output of `incentru demo` are tool-neutral; `demo` points to `incentru setup <tool> --write`.
- The enrolment name is read from `INCENTRU_NAME` (it was `INCENTRU_AGENT_NAME`) in `install.sh`, `incentru up`, `incentru service install`, the service's settings file and the Helm chart. Help text and the console paths it mentions say node instead of agent.
- `install.sh` is published with each release, so `https://github.com/InCentru/incentru/releases/latest/download/install.sh` works.
- The trust messages and the README point to Organisation → Security → Member approvals in the console, where the administrators' fingerprint is shown.

### Security
- Builds trust releases signed with key `de3d29e071552fce` only.
