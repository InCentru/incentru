# Contributing

Thanks for wanting to help. This page covers what we accept, how to send it and the agreement we need
from you.

## What we accept

- **Bug fixes**, with a test that fails before the fix.
- **Connectors and connector improvements**: new actions, better error handling, support for more versions
  of a target system. See [Connectors](#connectors).
- **Platform support**: packaging, service integration and fixes for a specific operating system.
- **Documentation** for installing, configuring and operating incentru.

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

4. If users would notice the change, add it to `CHANGELOG.md` under "Unreleased", beside the entries about the
   same part of incentru. Two changes that both add to the top of the list conflict with each other.
5. Describe what the change does and how you tested it.

## Code rules

- incentru builds with `CGO_ENABLED=0`. Do not add a dependency that needs cgo.
- Dependencies must be under a permissive licence (Apache-2.0, MIT, BSD, ISC) or MPL-2.0. GPL, LGPL and
  AGPL dependencies are not accepted, because incentru ships as one statically linked binary.
- All packages live under `internal/`. incentru does not offer a Go API.
- Never log a secret. Values that come from a secret reference must stay masked in logs, errors and
  results.
- Every network connection goes through incentru's guarded dialer, so that the operator's local egress
  policy applies to it.
- Text the Client shows is translated: wrap it as [Translating the Client](docs/translate.md)
  describes, and add its translations.

## Changing the Client

The app people see is in `internal/client/ui`, written in [Svelte](https://svelte.dev) and
TypeScript. Its build is committed in `internal/client/web/app`, so that `go install` needs no
Node.js. To change it you need the Node.js version in `internal/client/ui/.node-version`:

```
cd internal/client/ui
npm ci --ignore-scripts
npm run dev      # draws your changes at once, with a Client that runs on this computer behind it
npm run check && npm test
npm run build    # writes internal/client/web/app: commit it with your change
```

For `npm run dev`, start a Client with `incentru client`, then open the link it prints with the dev
server's address and `/app/` in place of its own: `http://localhost:5173/app/#t=…`. Every part the
screens are built from is at `/app/gallery/`.

When `web/app` conflicts in a merge, don't merge it by hand: merge the sources and build again. CI
fails when the committed build is not what the sources make.

`ui/src/lib/router.ts` says which screen each address shows, and `ui/src/lib/parts.svelte.ts` which
part of the app has it. `app.js` holds Tasks and what every page shares; the other pages are in
parts that load when they are opened, or before that while the window is idle. Give a new page to
one of the components in `ui/src/pages`.

The page runs under a strict content policy: no `style="…"` in markup (use a class, or
`style:name={…}`), no Svelte transitions, and nothing loaded from another address. The tests check
this.

## Connectors

A connector lets incentru talk to one kind of system. Each connector has:

- a **manifest**: its configuration schema (which fields are secret), its capabilities and its actions,
  each with an input and output schema and flags that say whether the action only reads, and whether it
  is destructive;
- an **implementation**: either compiled into incentru, or declared in the manifest alone for HTTP APIs.

The connectors for vendor systems (everything in `internal/connector/modules` except `echo`, `http`,
`ldap`, `llm`, `noop`, `scim`, `secret`, `smtp` and `sql`) are developed in the
[integrations repository](https://github.com/InCentru/integrations), and the copies here come from its
signed releases. Change them there, never by hand here; once a new version is released, update the copies
with `go run ./tools/integrations vendor` (see
[Integration releases](docs/integration-releases.md#bundled-copies)).

When you add or change a connector:

- Validate inputs against the manifest schema, and report failures with the typed error that fits
  (`invalid_input`, `not_found`, `conflict`, `permission_denied`, `rate_limited`, `transient`,
  `permanent`, `unreachable`, `timeout`).
- Set deadlines on every network operation and honour cancellation.
- Make create actions safe to repeat where the target allows it, using the idempotency key incentru
  passes in.
- Add tests that run against the real target in a container where one exists.

## Security problems

Do not open a public issue for a vulnerability. Follow [SECURITY.md](SECURITY.md).
