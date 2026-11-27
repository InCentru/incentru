# Contributing

Thanks for wanting to help. This page covers what we accept, how to send it and the agreement we need
from you.

## What we accept

- **Bug fixes** in the agent, with a test that fails before the fix.
- **Connectors and connector improvements**: new actions, better error handling, support for more versions
  of a target system. See [Connectors](#connectors).
- **Platform support**: packaging, service integration and fixes for a specific operating system.
- **Documentation** for installing, configuring and operating the agent.

Open an issue before you start on anything large, so that we can agree on the approach first.

## Contributor License Agreement

We can only merge a contribution after its author has signed the InCentru Contributor License Agreement
(CLA). The CLA lets the project use and relicense your contribution while you keep the copyright to it.
You sign once, and it covers your later contributions too.

Read the agreement in [CLA.md](CLA.md). To sign it, add a comment with the text that CLA.md gives to
your pull request; a check named `cla` records it and passes once every author of the pull request's
commits has signed. Link each commit to your GitHub account by using an email address that the account
lists.

## Sending a change

1. Fork the repository and create a branch from `main`.
2. Keep the change focused: one fix or one feature per pull request.
3. Run the checks:

   ```sh
   go vet ./...
   go test ./...
   CGO_ENABLED=0 go build ./cmd/incentru
   ```

4. Describe what the change does and how you tested it.

## Code rules

- The agent builds with `CGO_ENABLED=0`. Do not add a dependency that needs cgo.
- Dependencies must be under a permissive licence (Apache-2.0, MIT, BSD, ISC) or MPL-2.0. GPL, LGPL and
  AGPL dependencies are not accepted, because the agent ships as one statically linked binary.
- All packages live under `internal/`. The agent does not offer a Go API.
- Never log a secret. Values that come from a secret reference must stay masked in logs, errors and
  results.
- Every network connection goes through the agent's guarded dialer, so that the operator's local egress
  policy applies to it.

## Connectors

A connector lets the agent talk to one kind of system. Each connector has:

- a **manifest**: its configuration schema (which fields are secret), its capabilities and its actions,
  each with an input and output schema and flags that say whether the action only reads, and whether it
  is destructive;
- an **implementation**: either compiled into the agent, or declared in the manifest alone for HTTP APIs.

When you add or change a connector:

- Validate inputs against the manifest schema, and report failures with the typed error that fits
  (`invalid_input`, `not_found`, `conflict`, `permission_denied`, `rate_limited`, `transient`,
  `permanent`, `unreachable`, `timeout`).
- Set deadlines on every network operation and honour cancellation.
- Make create actions safe to repeat where the target allows it, using the idempotency key the agent
  passes in.
- Add tests that run against the real target in a container where one exists.

## Security problems

Do not open a public issue for a vulnerability. Follow [SECURITY.md](SECURITY.md).
