# Find people and things

incentru keeps a list of who and what is in each of your systems: the people and their accounts,
the groups, and the other things a system holds, such as pages, posts, orders, products, tickets,
files and devices. With it you can find anyone or anything across every system at once, see one
person's accounts and things together, and see what changed in your systems without anyone
telling you.

## Find in the app

![Find: a search for Priya Nair in the demo](images/app-find.png)

Press **Find or do** at the top of the menu, or Ctrl K (⌘K on a Mac) anywhere in the app, and type a name, an email
address, a few words from a title or what you want to do. Escape goes back to the page you were on, as you left it.

**Before you type**, Find shows what is in each system, with counts that lead to it, what is worth a look, such as accounts without a
second step, and what you opened lately. **Write it as you would say it** has a few searches made from the values of your own systems.

**While you type**:

- **incentru understood** shows how your words were read: a name, a department, a system, a task. Press a piece to take it out.
- **Narrow to** has what would make the list shorter, with how many are left.
- Below stand groups and things, what you can do, and people, the best first. Each person has what tells them from others of the same name.
- The chosen row stands beside the list with its accounts, its facts and what can be done. The arrows choose and Enter opens its page.
- Tick several people, with the mouse or with Ctrl Enter, to do something for all of them or to save a copy of them without names.
- Paste several names at once, one on each line or parted by semicolons or commas, and each is looked for.

**Ask in plain words.** Find knows the words your systems use: departments, titles, offices, groups, roles, states
and the names of the systems themselves. No AI is involved, and nothing leaves this computer.

| You type | You get |
| --- | --- |
| `contractors in finance` | the people whose facts say both |
| `who is in Staff` | the group, then its members |
| `disabled accounts` | the people with an account that is turned off |
| `administrators in Berlin`, `no second step`, `not signed in for a year` | the people it is true of |
| `group of ana popescu`, `tickets of ana popescu` | what belongs to that person |
| `office: Berlin` | only the office, when something else is called Berlin too |

Every condition has to hold, and two values of one fact, such as two departments, mean either. A state and a system are
about the same account: `turned off in helpdesk` finds the people whose helpdesk account is off. The words for states and kinds of
things work in English and in the app's language.

A value can be a name too. `Berlin` finds the people called Berlin first, then those who work there. A name that is
exactly what you typed comes first, then groups and things whose name starts so, then people, the one who signed in last
first. When nothing fits, Find gives the closest names, one or two letters off.

**When nobody is found**, Find says how many names it looked through and how old they are, and then asks the systems themselves, for
somebody who was added since. Each system shows what it answered and how long that took. Whoever is found is in the list from then on.
Some systems can't be asked for a name; Find says which.

Type what you want to do, such as "refund" or "broken links", and Find lists it under **Do**: the tasks and every single action of
your systems, with the system's name. Capitals, accents and small words make no difference. This works
before any system has been looked through. With a name too, as in "new password for mei", choose the person and Enter opens the task
with them filled in. Nothing runs until you have seen what it would do.

- **A person's page** shows their account in each system: whether it is active, 2-step sign-in, the
  last sign-in, groups, roles and other facts the system gives. Below are the things that point at
  them and what happened lately.
- **The page of any other thing**, such as an order, a file, a laptop or a group, shows its key
  facts, what it belongs with (an order's customer, a file's owner, a group's members), what points
  at it, and what happened lately.

Above the facts are the tasks that fit: the tasks that ask for a person, or for this kind of thing,
on a system they are in. Each opens with the person or thing already filled in. The one that fits
how an account is now, such as turned off or without a second step, stands first as the main button.
For most people there is none. A system that offers no task for them shows no button. **More you can do** lists the
other actions of those systems that take this person or thing. **What happened lately** lists
the changes noticed in the systems and the tasks run from the app for this person or thing.

To send a page or a list of results to someone, **Save a copy without names** saves it as a
spreadsheet, CSV or PDF with people's details replaced by stand-ins that only this computer can
put back (see [Share without names](share-without-names.md)).

**Open in** takes you to the account or thing in its own system, when the system says where it is.

While a system is being looked through for the first time, Find says so, with how far it is, and shows more by
itself when it is done. **Look through them now** starts it at once.

What you search for stays in the app's memory: it is not in the page's address. The pages of
people and things have addresses and window titles without names, so your browser's history holds
none.

## Compare systems

The page of a person or a thing that more than one system has starts with what differs between them,
one line for each detail: "Department: Sales in staff-directory, Marketing in office-suite". Below it
are how many details are the same, which open on a click, and how each system stands: whether it has
the person, whether the account is on, when it was last changed and when incentru read it.

- **Compared are** the name, the email address, the login, the facts that mean the same in both
  systems, such as job title and department, and the groups that have the same name in both.
  Capital letters and spaces make no difference, nor does the order of first and last name, nor
  dots and dashes in a login.
- **Not known is not the same as missing.** When incentru could not read a detail, or the list of a
  system only in part, the page says that it is not known.
- **You can correct what counts as the same.** On a line that differs, **Not right?** offers
  **These mean the same**, for a department that has another name in one system, and **Not the same
  detail**. Under **What counts as the same** you choose two details that have different names, such
  as Department and Team, and take back an earlier answer. An answer counts for everybody in the two
  systems, and is kept on this computer only.
- **A thing** in two systems, such as a laptop or a product, is put together by a serial number or
  another code when both integrations give one. Otherwise, choose the same one under **Is it in
  another system too?** on its page.
- When a system copies its details from another by its own sync, and its integration says so, the page
  names that other system. Change the detail there.

In a terminal, name one person or thing; the email address is the surest:

```sh
incentru index compare felix.novak@example.org
```

`--json` prints it for a script. When the output goes to a file or another program, names and values
are replaced with placeholders. An AI tool gets the comparison from [`find`](ai-tools.md#tools-and-masking)
with `compare`.

The comparison uses the lists incentru keeps, so it is as recent as the time it shows for each system.

### Bring it up to date

Choose **Bring it up to date**, say which system is right, and tick what to change in the others. The next page
shows every change, and nothing changes until you say yes. You can undo it for 30 days, like any
[task](tasks.md#bring-someone-up-to-date).

- A detail incentru cannot change in a system says so, with a link to the system where there is one.
- When a [scheduled task](routines.md) of yours sets the same detail for this person, the line names it and says when it
  runs next: change it there, or it comes back. When the task has not run yet, or incentru cannot tell whether the
  person is in its list, it says that the task may set it. The same words are on the approval of such a change,
  whoever asks for it.
- After the change, incentru reads the changed systems again. Until then the page says so.

## Who has access

**Systems**, then **Who has access**, shows everyone's accounts in all your systems side by side, who the
administrators are, and who left and still has an account. See [Who has access](access.md).

## What is kept

For each system whose connector says how to list it:

- **People:** name, email addresses, login, id, whether the account is turned off, whether it is an
  administrator, groups and roles, whether it signs in with a second step and when it last signed
  in, where the system says so, and that it does not where it doesn't.
- **Who left:** which system is your main list of people, the accounts you said are fine, and the
  name, email addresses and login of the last 10,000 people who disappeared from it, or from another
  directory, identity or HR system. Turning a system's list off, or removing the system, forgets
  what was kept from it.
- **Groups:** name, email address and members.
- **Other things:** id, title, state, whether it still needs something, when it was made and last
  changed, a link to it, a few key facts (a price, who can open a file, a plugin's version) and
  what it points at (an order's customer, a file's owner, a ticket's requester).

Nothing else is copied: no message bodies, no file contents, no passwords.

What a system named when it was [asked for a name](client.md#asking-the-systems-for-a-name) is kept in
the same way, until its list is read again.

## Where it is kept

On this computer only, in the `index` folder of incentru's state directory, encrypted with the
same key that protects your systems' passwords. It is never sent anywhere: not to an AI tool, not
to InCentru Cloud. When an AI tool uses `find`, it gets placeholders such as `[name 1]`, exactly
as from any other read (see [AI tools](ai-tools.md#tools-and-masking)). It can also look for a
placeholder it was given before, such as `[email 1]`, to find that person in your other systems;
a system the value may not be carried to is left out of that search.

The people and things you opened lately, 20 at most, are kept there too, without their names.

## How it stays current

While the app or `incentru up` runs, incentru looks through each system every 15 minutes, and
whenever you ask (`incentru index refresh`, or the app). Where a system can say what changed
since a time, incentru asks only for that, and reads everything again every two hours. Only one
refresh runs at a time, even with the app and `incentru up` on the same computer.

Some systems allow only a few calls a month. Their integration can say how often each list is worth
reading, such as once a day, and incentru then reads it no more often than that by itself. A refresh you
ask for reads it at once. The system's page in the app and `incentru index status` say when such a list
was last read.

Each system keeps at most 50,000 things by default. You can change the limit, or turn a system's
list off; turning it off forgets what was kept from it:

```sh
incentru index status
incentru index off helpdesk
incentru index on helpdesk
```

A changed limit counts at once: while the app or `incentru up` runs, incentru looks through the system
again within seconds.

Some systems give only a part of a list, whatever the limit here is. OpenLDAP, for example, gives an
account at most 500 entries unless it is set up otherwise. Find, the system's page in the app and
`incentru index status` then say so, with how many were given. For a directory, ask whoever manages it
to let the account incentru signs in with read more entries at once: in OpenLDAP that is `olcSizeLimit`,
or `olcLimits` for one account. Until then, [who has access](access.md) does not say that somebody is
missing from that system.

## How people are matched

A person often has an account in several systems. incentru puts accounts together as one person
when they share an email address (in any case), or the same login when neither has a different
address. It never matches people by name alone: two accounts with the same name show as "maybe the
same person", and you decide. Your answer is kept, and only on this computer. If you said two
accounts are one person's by mistake, choose **They are different people** on that person's page.

Things that point at a person (a ticket they raised, an order they placed, a file they own) show on
that person's page.

## Changes noticed

Each refresh is compared with the one before. A change is noted when something was added or
removed, its state changed, or one of its key facts changed: a new administrator, an account
turned off, someone added to a group, a plugin added, a file made public, a price changed. Changes
made through incentru are left out, so what you see is what happened elsewhere. Changes are kept
for 180 days.

The first look at a system notes nothing: there is nothing to compare it with yet. A
removal is noted once the whole list it was in is read again: at the next refresh for most lists, and
within about two hours where incentru asks only for what changed. For a list that is read less often,
such as once a day, changes and removals are noted when it is read, and where incentru asks only for what
changed, a removal can take up to a week. Nothing is noted as removed from a
list that holds only a part, such as the messages of the last 30 days, that was cut at the limit,
or that the system gave only a part of.
