# Changelog

Notable changes to `incentru`, newest first. Releases are tagged `vX.Y.Z`.

## Unreleased

### Changed
- **A placeholder is filled in only on the connection its value came from.** A call that would carry a value from one connection to another no longer runs: the model gets an error that names the placeholder, both connections and the kind of value, never the value, and the command that allows it. Allow a flow with `incentru connection set <from> --allow-flow <to>:email` (or other kinds), or under Between systems in the Client's What AI sees screen; `incentru connection show` lists each connection's flows. `incentru demo` lets the sample directory send emails to the sample helpdesk.

## 0.1.0 — 2026-11-27

The first public release. See the [README](README.md) for what `incentru` does and how to start.

### Added
- **Releases come as a draft GitHub release with every file:** binaries for Linux, macOS and Windows (amd64 and arm64), `.tar.gz` archives (`.zip` for Windows) with the licence and README, deb and rpm packages, the signed `checksums.txt`, the signed self-update manifest, `install.sh` and the container image `ghcr.io/incentru/incentru`. A release candidate (such as `v0.1.0-rc.1`) is marked as a pre-release and does not move the image's `latest` tag.
- **Homebrew:** `brew install incentru/tap/incentru` on macOS and Linux.
- **The README leads with what `incentru` does** and a short recorded demo (`docs/demo/demo.gif`, made by `docs/demo/demo.tape`), and shows setup for several AI tools side by side. Using it with InCentru Cloud is described at the end.
- **The Client** (`incentru client`) has the screens Start, Connections, What AI sees, AI tools and InCentru Cloud, in dark and light, and works at phone width. A connection shows what an AI can do with it, as reads and changes that ask first; a test reports counts from the target's description, never records; a new connection can be tested before it is saved. What AI sees previews the masking on an invented record, with the node's own masking rules. AI tools shows today's requests, changes and hidden values per tool.
- `incentru mcp` writes `activity.log` in the state directory: per call, the AI tool's name, the connection and action, whether it was a change, and how many values were hidden. Names and counts only; it moves to `activity.log.1` at 1 MiB.
- **`incentru setup <tool>` and `incentru instructions` connect any AI tool.** `incentru setup` lists the tools (`cursor`, `claude-code`, `claude-desktop`, `vscode`, `codex`, `gemini`, `lm-studio`, `generic`); `setup <tool>` prints the MCP configuration and, where the tool has one, its add command. `--write` adds it to the tool's file (user scope by default, `--project` for the project's file such as `.cursor/mcp.json`, `.mcp.json`, `.vscode/mcp.json` or `.gemini/settings.json`, `--file PATH` to choose): it keeps other servers and keys (JSON keys come out sorted), copies the old file to `<file>.bak`, and refuses a file with comments, printing the snippet instead. Claude Code's user scope (`~/.claude.json`) and VS Code's user profile are never written; it prints `claude mcp add --scope user …` or `code --add-mcp …`. `--command` sets the binary path (default: absolute; the PATH link is kept when it is the same file), and `--state-dir` and `--locks-file` are passed to the server. `incentru instructions` prints a short tool-neutral guide for a rules file (use the MCP server, call `connections` and `discover`, pass placeholders back unchanged, `dry_run` before changes, respect locks); `--write [--file F]` (default `AGENTS.md`) inserts or replaces it between `<!-- incentru:start -->` and `<!-- incentru:end -->`.
- Contributors sign the Contributor License Agreement in [CLA.md](CLA.md) with a comment on their pull request; a `cla` check records the signature.
- A bulk run can take its rows from a cohort query whose run data is sealed: the node opens the query's outputs, finds the rows, renames their columns if asked, and prepares each one. A row that does not fit the workflow's inputs fails on its own; the others still run.
- Testing a connection reports, in plain words, what the account may do in the target (create and disable accounts, reset passwords, change group members), how to fix what it may not, and how many people, groups and folders it found. This covers LDAP and Active Directory, Keycloak, Microsoft Entra ID, Okta and Google Workspace; the checks only read. HTTP, SMTP and SQL connections report what they reached and who they signed in as.
- **The install script works without root, on Linux and macOS:** `curl -fsSL https://get.incentru.com | sh` puts `incentru` in `/usr/local/bin` when that is writable and in `~/.local/bin` otherwise (`INCENTRU_INSTALL_DIR` chooses), and says what to run next. It installs the systemd service only when `INCENTRU_SETUP_KEY` is set, which needs root. `install.sh` is also published with each release, at `https://github.com/InCentru/incentru/releases/latest/download/install.sh`.
- `incentru service install` without a setup key says first how to use incentru on its own (`incentru demo`, `incentru connection add`, `incentru setup <tool>`), and then how to join InCentru Cloud with a setup key.
- The enrolment name is read from `INCENTRU_NAME` in `install.sh`, `incentru up`, `incentru service install`, the service's settings file and the Helm chart.
- The trust messages and the README point to Organisation → Security → Member approvals in the console, where the administrators' fingerprint is shown.

### Security
- **Tagged releases update themselves only to releases signed with the release key** `e32206e5921bb601` (`internal/update/release_keys.json`). Builds without the `release` build tag, such as builds of the main branch, also accept the key that signs main-branch builds, `de3d29e071552fce` (`internal/update/dev_release_keys.json`). `go run ./tools/release verify -keys FILE` checks a downloaded release.
- `checksums.txt` and the container image are signed keyless with cosign by the release workflow; the README shows how to verify them.
