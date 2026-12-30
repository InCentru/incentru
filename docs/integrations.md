# Integrations

An integration is a connector installed on this machine, beside the connectors that ship with
incentru: a declarative module or a WebAssembly module. Integrations come from the [marketplace](https://marketplace.incentru.com),
where every release is signed, or from a folder holding a module you are writing.

Everything here works without an account. Installed and bundled integrations never need the
network.

## Find and install one

```sh
incentru integrations search keycloak
incentru integrations install keycloak            # the latest release
incentru integrations install keycloak@1.2.0      # a given version
```

`search` lists the marketplace's integrations that match every word, with the latest release and
what is installed. Searching for one key also lists its releases and the system versions each was
tested against.

`install` takes the newest release that is not withdrawn and that this incentru can run; when a
newer release needs a newer incentru, it says so. In the app, an integration that needs a newer
incentru has a button that updates incentru, or says that it comes with the next version. A running node uses the integration once it
restarts; AI tools use it the next time they start incentru.

In the app, **Add a system** shows the marketplace's integrations in the same list as the systems on
this computer. **Set up** on one that is not installed installs it, with every check below, and then
opens its form. One with a newer release says **Update available**, with an **Update** button, and a line
above the list updates [all of them at once](#update-everything). When an
install or update fails, its row says why in plain words. The app itself uses the new version at once;
AI tools that are open use it after they restart.

## What incentru checks

The marketplace key's public half is built into incentru, like the key that signs incentru's own
releases. No setting or variable adds another key.

When it installs a release, incentru:

1. fetches the index and checks its signature, and the signature of every release it lists;
2. refuses an index older than the last one this machine saw (its `serial` is lower);
3. refuses a withdrawn release;
4. downloads the bundle and checks its hash and size against the signed release document, then
   every file in it, and refuses a file the document does not list;
5. runs the module check, and checks that the module is the key, version, kind and digest the
   release names.

Nothing is written until every check passes. The module's files are then written to
`integrations/<key>/` in the state directory, with `installed.json`, which keeps the signed
release document.

Every time incentru loads an integration (when a node starts, when an AI tool starts incentru,
when the app lists connectors), it checks the signature of that release document again and
that the files on disk are exactly the ones it lists, byte for byte. An integration that fails is
left out, with a message, and never used as unverified. Install it again, or remove it.

## Verified and not verified

| Source | Shown as | Checked |
|---|---|---|
| ships with incentru | verified | part of the signed incentru release |
| marketplace | verified | signed release, at install and at every load |
| folder (`install --dev`) | not verified | the module check, at install only |

`incentru connector list` marks a connector installed from a folder as not verified, and the
app marks it "Not checked". The `connectors` lock applies to integrations as to any
connector: an install says so when the lock leaves the integration out.

## Updates

Updates are offered, never applied by themselves:

```sh
incentru integrations update            # shows what is on offer, changes nothing
incentru integrations update keycloak   # installs the latest release of keycloak
incentru integrations update --all      # installs every update the first command shows
incentru integrations list              # what is installed, which version is used, and any update
```

`list` never uses the network: it compares with the index this machine last fetched. In the
app, an integration with an update on offer shows it under **Add a system**, and the page of each
system that uses it has an **Update to** button, which also checks the system again with the new
version. The app fetches the index again when the kept one is more than a day old.

### Update everything

When integrations have a newer release, a line says how many, with an **Update everything** button. It is
above the list in **Add a system**, in **Settings**, **Updates**, and in **Systems** when a connected
system uses one of them. **Find or do** has it too. Only people who manage incentru see it.

- It updates every integration with a newer release, whether a system uses it or not and whether it came
  from the marketplace or with incentru. Each one gets every check above.
- They are updated one after another. One that fails does not stop the others: it is listed at the
  end with the reason and **Try again**. You can close the window meanwhile.
- Then every connected system whose integration changed is tested once.
- These stay as they are: a release that needs a newer incentru, one that was withdrawn with no newer one,
  and a version you [asked for by its number](#which-version-is-used). `update --all` leaves out the same ones
  and names them.
- An integration installed from a folder is left alone.

### Which version is used

When an integration ships with incentru and is also installed from the marketplace, incentru uses
the newer of the two. So a new version of incentru that brings a newer integration uses that one, and
one that brings an older integration goes on with the one you installed. There are two exceptions:

- **A version you asked for by its number** (`install keycloak@1.2.0`) is used until you choose
  another: install a different version, or run `incentru integrations update keycloak`. A version installed this way
  with incentru 0.4.4 or earlier was not recorded as such; install it by its number again to keep it.
- **A withdrawn version** never takes the place of the one that ships with incentru.

`incentru integrations list` says which version is used and why, and so does a system's own page in the app.

When a version installed here is withdrawn, incentru says so: `incentru up` logs a warning with
the reason and the command to update, at start from the index this machine last fetched and
then once a day from the marketplace (a machine with nothing installed from the marketplace makes
no such requests), and the app recommends updating or removing it. `list` shows the reason too.

Removing a marketplace release of a connector that also ships with incentru brings the bundled copy
back, so connections that use it keep working.

## Tested system versions

A release lists the system versions it was tested against. When a connection's test reports the
version of the system it reached (a connector's `test` returns `system_version`), `incentru
connection test` and the app's Test compare it with that list: "tested with Keycloak 26.0.4
(pass)", the closest tested version, or "not among the versions release 1.3.0 was tested with".
For a connector that ships with incentru, the comparison uses the matching release in the index
this machine last fetched.

## Remove one

```sh
incentru integrations remove keycloak
```

`remove` refuses while a connection uses an integration that has no bundled copy to fall back
on: remove those connections first.

## Add an action it lacks

When an integration has no action for what you need, you can add one beside its own. It uses the
connection you have already: the same address, the same sign-in, the same masking.

**With your AI tool.** Ask for what you need. The tool sees that no action does it, says so with
`add_action`, and writes the action from the system's documentation. It then waits for you in the app,
which shows what the action calls, what it asks for, what it gives, whether it changes something
and how that is undone. Approve it and it can be used at once; decline it and nothing is kept.
Adding an action waits for your approval even when changes run without asking.

**With a form.** On the page of the system in the app, choose **Something missing? Add it**, then **Fill in a
form**. The form makes an action of one request. The system's API documentation has what it asks for:

- **Address**: what comes after the system's own address, such as `/tickets/{ticket}`. Every name in braces is
  something the action asks for, and gets a row of its own where you say what it is.
- **What it sends**, for an action that changes something: the system's fields, each with a value that is
  the same each time or a name in braces.
- **What it gives**: the fields to take from the answer, each with the way to it, such as `customer.name`. Say
  which hold an id and which hold something about a person: that decides what your AI tool sees of them. Of a
  long list, only the first page is read.
- **What takes it back**: another action of the system. When that one is missing too, add it first.

The app then says what the action does, and you can try it before you keep it.

**Try it first.** **Try it** runs the action once, before it is kept, whether you filled in the form or your AI tool
wrote it. An action that only looks shows what it finds. One that changes something shows the change first and makes it when you choose
**Yes, do it**: it is a real change in the system, listed under Activity, and **Take back** undoes it when something
takes it back. Nothing is sent to the system before you choose a button. **Keep it** adds the action, tried or not.

The same page lists the actions you added, each with what uses it, those your AI tool wrote that wait for you, and
what an AI tool was missing here. When the integration gets an action that does the same as yours, the page says so.

**By hand.** Write the action as one JSON object in
`extras/<integration>/<key>.json` in the state directory (**Your data** in the app names it), with mode `0600`.
[Actions of your own](connector-language.md#actions-of-your-own) has the format and an example. A running
`incentru` reads it again by itself.

An added action goes by `own_<key>` and works wherever an integration's own action does: for the AI
tool, in tasks and in routines. The app, the approvals and `incentru integrations list` mark it as
yours, not checked by incentru, and an AI tool reads the same.

```sh
incentru integrations list                              # the added actions are listed last
incentru integrations remove-action example_helpdesk reopen_ticket
```

**Offer it to everybody**, on the action's page, or `incentru integrations offer example_helpdesk reopen_ticket` makes a
file that adds the action to the integration itself, for the
[public repository of integrations](https://github.com/InCentru/integrations). It holds the action, the added actions it needs to be undone
or previewed, and a test made from what a run looked like, with invented values. You see all of it first, and
incentru sends nothing itself. [Share what you built](guides/share-what-you-built.md) goes through it.
`INCENTRU_OFFERS_URL` names another repository, by its `https` address.

**Save them as an integration.** The actions you added to an HTTP API connection can become an integration of their own, for
another computer or for other people. On the page of the system, choose **Save as an integration**, tick the actions and give it
a name: you get a `.zip` with its folder. Or name the connection and a new folder:

```sh
incentru integrations save example-desk ./example_desk --name "Example Desk" --actions close_ticket,reopen_ticket
incentru integrations install --dev ./example_desk
```

Without `--actions` it has every action added to HTTP API connections. An action that another one needs, to undo it or for its
preview, has to be saved with it. The integration asks for the address and the sign-in like an HTTP API connection. No value of
your connection is in it, except the name of the header its API key goes in, and an action that has the address or a
secret written in it is refused. It does not have the generic action **request**. The actions you added stay as they are.
[Write a connector](write-a-connector.md) explains what is in the folder and how to publish it.

- incentru keeps what the answers to an added action were made of, in `extras-shapes` in the state directory: which of the
  fields the action reads came back, and whether each was a number, a text or a list. It keeps none of the values, only a text that the
  action itself holds.
- Added actions work with integrations that talk to their system in web requests, and with a plain
  HTTP connection. Others, such as LDAP and SQL, can't have any.
- They call the integration's usual address and sign in the usual way. When an integration chooses
  among several addresses or sign-ins for its own actions, an added action always gets the default one.
- Each is checked when it is added and again whenever it is loaded. One that an update of the
  integration no longer allows is left out, and `incentru integrations list` says why. The other
  actions keep working.
- An integration has at most 100, each of at most 64 KiB.
- A computer that belongs to an organisation doesn't use them, and none can be added there. Where rules
  about people are in force, AI tools can't ask for one, and only somebody who manages the
  computer can add, try or approve one.
- A [setup file](client.md#move-to-another-computer) carries them to another computer.

## Without the network

- Installed and bundled integrations work offline.
- `search` and the app use the index this machine last fetched when the marketplace cannot be
  reached, and say so.
- To install on a machine that cannot reach the marketplace, copy a release's three files to it
  and install the bundle:

  ```sh
  incentru integrations install ./keycloak-1.3.0.tar.gz
  ```

  `keycloak-1.3.0.release.json` and `keycloak-1.3.0.release.json.sig` must be beside it. The same
  checks apply; when the machine has an index from an earlier fetch, a release it lists as
  withdrawn is refused.

## A mirror

`INCENTRU_INTEGRATIONS_URL` points incentru at another copy of the index, such as a mirror on
your own network; the signature is at the same address with `.sig` added. A bundle address in the
index that is relative resolves against the index's address. The index and every release must
still be signed by the marketplace key built into incentru.

## A module you are writing

`incentru integrations install --dev <dir>` installs a module from a folder after the full
check; it is not verified. See
[WebAssembly connectors](wasm-connectors.md#install-it-while-you-write-it) and
[Write a connector](write-a-connector.md). A marketplace install refuses a key installed from a
folder, and the other way round: remove the one installed first.

How releases are built, tested and signed is in [Integration releases](integration-releases.md).
