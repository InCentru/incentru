# incentru

An AI tool can fix your directory, your databases and your internal APIs. It should not have to read
the people in them to do it.

`incentru` runs on your machine, between the AI tool and your systems. It owns the connectors, so it
knows the structure of every record it hands over: which attribute is a name, which is a manager's
entry, which field is free text someone typed. The model gets the structure with placeholders where
the values were, `[name 3]` and `[id 2]`, and works on those. When it sends a change, `incentru` fills
the real values back in on the way to the system the values came from. You, at your machine, see the
whole session with the real values in the InCentru Client.

It speaks standard MCP, so it works with any AI tool and any model, hosted or local. It is a single
binary, free and open source, and needs no account.

Website: [incentru.com](https://incentru.com) · Documentation: [dev.incentru.com/docs](https://dev.incentru.com/docs/)

![On the left, a chat in an AI tool: the request "Who in Example Org has no manager? Make the Head of Engineering the manager of the engineer among them.", then the model's directory searches, a dry run, the change and a read-back, where every person appears as a placeholder such as [name 3] or [id 2], and the model's answer, which describes the people by department because their names are hidden from it. On the right, the InCentru Client on the same session, showing the read-back and the change with the real entries: uid=jonas.berg, Jonas Berg, gets the manager uid=omar.haddad. Underneath, the line the directory logged: changed uid=jonas.berg, set manager to uid=omar.haddad.](docs/images/two-sides.png)

## Try it on Example Org

Example Org is a made-up company with a directory and a helpdesk that `incentru` runs on your machine.
Install `incentru` (other ways, and how to verify a release, are in [Install](docs/install.md)):

```sh
curl -fsSL https://get.incentru.com | sh
```

Run `incentru` and choose **Start the demo** in the Client it opens, or run `incentru demo` in a
terminal and leave it running: it prints what each system receives. Both start an LDAP directory and a
helpdesk API with invented people and add them as connections. Their credentials are made for the run
and sealed on your machine; the model never holds them. Each demo connection describes its system, so
the model knows the directory's attributes and the helpdesk's endpoints without guessing.

Then connect your AI tool once. `incentru setup` lists the tools it knows, and `--write` adds the
`incentru` MCP server to the tool's configuration:

```sh
incentru setup cursor --write
```

The same works with `vscode`, `codex`, `gemini`, `claude-code` and `lm-studio` (for local models);
`incentru setup generic` prints the configuration for any other MCP client. Writes are marked
destructive, so your tool asks before it makes one; `incentru setup <tool>` says how to let reads run
without asking.

Ask it what the picture shows:

> Who in Example Org has no manager? Make the Head of Engineering the manager of the engineer among
> them.

The model finds three people with no manager and picks the engineer, all as placeholders. It does
not know their names, and does not need to. Its answers link to the Client, where you see who they
are, and the demo shows the directory receiving
`set manager to uid=omar.haddad,…` for `uid=jonas.berg,…`. Stop the demo with Ctrl-C, and remove its
connections with `incentru demo --remove`.

## What stays on the machine

**Credentials.** Passwords and API keys are sealed on your machine and opened only there, when a
request goes out. The model never sees them, not even as placeholders.

**Values.** Answers are masked before the model sees them. When the model passes a placeholder back,
`incentru` fills in the real value only towards the system the value came from, unless you allow a
flow between two systems. A name read from the directory cannot be carried into a chat message or a
ticket behind your back.

**Changes.** Tools that only read are marked read-only and named `read_…`, so your tool can run them
without asking. Every action that changes something is marked destructive, so your tool asks first.
`dry_run` checks a change without sending it, and [locks](docs/locks.md) switch writes off for a
connection, or for all of them.

Who sees what, what the model can still learn, and what `incentru` cannot protect against is in the
[security model](docs/security-model.md).

## Your own systems

`incentru connection add` asks for what a connector needs, seals the secrets and tests the
connection. The connectors are:

- **Directories:** LDAP, and Active Directory with its account and group operations.
- **Databases:** PostgreSQL, MySQL and SQL Server.
- **HTTP APIs:** any REST API, described so the model knows its endpoints.
- **Email:** sending through SMTP.
- **Services with a ready description:** among them Okta, Entra ID, Google Workspace, Keycloak, SCIM,
  Jira, ServiceNow, Zendesk, GitHub, GitLab, Slack and Microsoft Teams.

See [Connections](docs/connections.md) for the details and the files `incentru` keeps.

## Documentation

Setting up: [Install](docs/install.md), [Connections](docs/connections.md),
[AI tools](docs/ai-tools.md) and the [command reference](docs/commands.md).

What the AI gets: [Masking](docs/masking.md), including free text and where a placeholder may be
filled in; [the InCentru Client](docs/client.md) and the sessions it shows; the
[security model](docs/security-model.md).

Keeping control: [Locks and local policy](docs/locks.md), and [Secrets and org keys](docs/secrets.md)
with recovery kits.

With InCentru Cloud, which manages many machines running `incentru`: [InCentru Cloud](docs/cloud.md).

## Licence and trademark

The code is licensed under [Apache-2.0](LICENSE). "InCentru" and the InCentru logo are trademarks and are
not covered by that licence; see [TRADEMARK.md](TRADEMARK.md).

Contributions are welcome under the terms in [CONTRIBUTING.md](CONTRIBUTING.md). Report security problems
as described in [SECURITY.md](SECURITY.md).
