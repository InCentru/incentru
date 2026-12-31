# When an organisation collects AI session records

incentru keeps [a plain record of each AI session](client.md#session-records) on the computer it ran on, for the person it is
about. An organisation can collect these records for some of its people. It is off until an administrator signs a setting for
it, and the people it covers always see that it is on.

In the app paired with an enrolled server, each person sees their own AI sessions and their own
collection terms. Clearing their history leaves other people's sessions in place.

## The setting

The setting is a signed document of its own, apart from the [rules](rules.md). It says:

- which groups of people it covers, and why, in the organisation's words;
- who may look at the records: people or groups, by name;
- how many days the organisation keeps them: 30 at most, or up to 365 when the document says why.

An administrator's device signs it, and each machine checks the signature against the administrators' keys it trusts, as it
does with the rules. InCentru Cloud passes the document on and can't write or change one. Each document has a number that
only grows, so an older one is refused.

A computer collects only for the person it belongs to in that document. A server, which belongs to nobody, sends no records.
Nothing is collected either when the document is damaged, when the machine is in another organisation, when it holds no key
of the organisation to encrypt with, or when its owner set the [lock](locks.md) `org_key` to `never`.

## What the person sees

- **In the app**, on every page: "Example Org keeps a record of your AI sessions". It opens the full terms: since when, why, what is
  in the record and what is not, who can look, and how long it is kept.
- **From the AI tool**, before it does anything: incentru gives the tool the same terms and asks it to tell the person first. They
  are also in the first answer a tool call gets. An AI tool can leave out what it was asked to say, so the line in the app is
  the one to rely on.
- **On each session**: whether the organisation has its record, and exactly what was sent.
- **Who opened the names** of a session, when, and the reason they gave.

## Which sessions are sent

Only those whose AI tool was given the terms in force, after they arrived on the computer. A session that was already running when the
setting arrived is not sent. When the reason, the time or the people who may look change, that counts as a new setting: sessions
that began under the old terms send nothing more.

A record is sent when its session has been quiet for 20 seconds, at least every two minutes while it goes on, and when it ends. It
is sent again until the organisation confirms it.

**Delete** on a session that the organisation collects and doesn't have yet removes the real details and the AI tool's own words. The
record without them stays until it was sent, and can then be deleted. Deleting it here doesn't delete the organisation's copy.

## What is in it

Which AI tool it was, when the session began and ended, the line the AI tool wrote about what it was for, and the steps: the
system, the kind of action, how many were found, hidden or changed, the names of the fields, what was refused and why, and whether a
change was approved. What a step was about is a placeholder, such as `[name 1]`, and only if its value came from a system the
organisation knows.

Not in it:

- what the person and the AI tool wrote to each other. incentru never sends that anywhere;
- the real values behind the placeholders;
- the name of a system the organisation wasn't told about. Such a step says only what kind it was. The organisation knows the systems in
  its rules, those it brought in itself, and those of a machine that [tells it its systems](cloud.md#sharing-local-system-names);
- the name and the fields of an [action the person added](integrations.md#add-an-action-it-lacks) to an integration;
- the name of the person who approved a change.

The line about what a session was for is in the AI tool's own words. incentru hides the values the session knows and what looks like
personal data or a secret. **A name that the AI tool wrote itself and that no connected system knows can stay in it.**

The record is encrypted with the organisation's key before it leaves the machine, so InCentru Cloud can't read it. InCentru Cloud does see
the session's id, whose it is, when it began and was last active, and the size of the record.

A long session is cut in the middle to keep the record under 256 KiB, and the record says how many steps are missing.

## Opening the names

Somebody the setting names can ask to see the values behind a session's placeholders. They give a reason, and the person's
computer decides:

- It checks that the setting in force lets them look at this person's records, and that an administrator approved their device.
  When the setting changes who may look, that also counts for the records collected before.
- It writes who, when and why into the session, where the person sees it, and into the activity log. When it can't write that down,
  the names stay closed.
- It encrypts the values for that one device.

This works only while the computer is connected and still keeps the real details, for as long as the
person chose in Activity. After that the answer says that they are gone. With the lock `no_reveal` they are never opened.

## What it doesn't do

It is a record and not a proof. It tells what went through incentru. An AI tool can use other ways to a system, and whoever controls the
computer can stop incentru or change its files.
