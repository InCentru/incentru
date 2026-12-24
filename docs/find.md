# Find people and things

incentru keeps a list of who and what is in each of your systems: the people and their accounts,
the groups, and the other things a system holds, such as pages, posts, orders, products, tickets,
files and devices. With it you can find anyone or anything across every system at once, see one
person's accounts and things together, and see what changed in your systems without anyone
telling you.

## Find in the app

![Find: a search for Priya Nair in the demo](images/app-find.png)

Open **Find**, or press Ctrl K (⌘K on a Mac) anywhere in the app, and type a name, an email
address or a few words from a title. People come first, then every other kind of thing. The buttons
under the search field show one kind only, such as tickets or orders.

Type what you want to do, such as "refund" or "broken links", and Find lists it under **Things you
can do**: the tasks and every single action of your systems, with the system's name and whether it
only looks or changes something. Capitals, accents and small words make no difference. This works
before any system has been looked through.

- **A person's page** shows their account in each system: whether it is active, 2-step sign-in, the
  last sign-in, groups, roles and other facts the system gives. Below are the things that point at
  them and what happened lately.
- **The page of any other thing**, such as an order, a file, a laptop or a group, shows its key
  facts, what it belongs with (an order's customer, a file's owner, a group's members), what points
  at it, and what happened lately.

Above the facts are the tasks that fit: the tasks that ask for a person, or for this kind of thing,
on a system they are in. Each opens with the person or thing already filled in. An account that is
turned off, or signs in without a second step, also gets the task meant for that, when its system
offers one. A system that offers no task for them shows no button. **More you can do** lists the
other actions of those systems that take this person or thing. **What happened lately** lists
the changes noticed in the systems and the tasks run from the app for this person or thing.

To send a page or a list of results to someone, **Save a copy without names** saves it as a
spreadsheet, CSV or PDF with people's details replaced by stand-ins that only this computer can
put back (see [Share without names](share-without-names.md)).

**Open in** takes you to the account or thing in its own system, when the system says where it is.

While a system is being looked through for the first time, Find says so and shows more by itself when
it is done. **Look through them now** starts it at once.

What you search for stays in the app's memory: it is not in the page's address. The pages of
people and things have addresses and window titles without names, so your browser's history holds
none.

## Who has access

![Who has access: someone who left Example Org and still has an account on its website](images/app-access.png)

**Find**, then **Who has access**, shows everyone's accounts side by side: a row for each person, a
column for each system. In each place it says whether the account is on, whether it is an
administrator and through which group or role, whether it signs in with a second step, and the
last sign-in. What a system does not say is shown as **not known**, never as "no", and each filter
says for how many accounts that is so.

The buttons above the table show only:

- **Left, still has access**: people who left, by your main list of people, and still have an
  account somewhere else.
- **Administrators** in any system.
- **No second step**: they can sign in without one.
- **Not signed in for 90 days**, by an account's last sign-in.
- **Off in one, not in another**: turned off in one system, with an account in another that is on, or
  may be.
- **Not in** your main list of people.

Customers, subscribers and contacts are left out, unless you tick **Customers and contacts too**.

### Your main list of people

One system says who works with you: usually the staff directory or the HR system. When only one of
your systems can be it, incentru uses that one and says so; otherwise it asks. **Change** picks
another.

Someone is shown as left for one of three reasons, and the row says which:

- **Turned off in** the main list.
- **No longer in** the main list: incentru saw them there before. It remembers the people who
  disappear from a directory, identity or HR system, and from the main list.
- **Not in** the main list, **but has an address at** one of the domains its people have theirs at. This
  finds people who left before incentru was there. It may also be a shared mailbox, or someone who
  was never on the list: the words say only what incentru knows.

While the main list has not been read to its end, for example because it is longer than the system's
limit, only the first reason is used, and the page says so.

**Someone is leaving** opens that task with the person filled in. **This is fine** takes an account out
of the list for the reason shown, such as a shared mailbox; it comes back when there is another
reason, or when you choose **Check it again** below the table. The morning check looks for people who
left too (see [Routines](routines.md)).

On a server or in a script, `incentru access` prints the same table. It writes names on a terminal only: in
a file, or read by another program, they are replaced.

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

## Where it is kept

On this computer only, in the `index` folder of incentru's state directory, encrypted with the
same key that protects your systems' passwords. It is never sent anywhere: not to an AI tool, not
to InCentru Cloud. When an AI tool uses `find`, it gets placeholders such as `[name 1]`, exactly
as from any other read (see [AI tools](ai-tools.md#tools-and-masking)). It can also look for a
placeholder it was given before, such as `[email 1]`, to find that person in your other systems;
a system the value may not be carried to is left out of that search.

## How it stays current

While the app or `incentru up` runs, incentru looks through each system every 15 minutes, and
whenever you ask (`incentru index refresh`, or the app). Where a system can say what changed
since a time, incentru asks only for that, and reads everything again every two hours. Only one
refresh runs at a time, even with the app and `incentru up` on the same computer.

Each system keeps at most 50,000 things by default. You can change the limit, or turn a system's
list off; turning it off forgets what was kept from it:

```sh
incentru index status
incentru index off helpdesk
incentru index on helpdesk
```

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

The first look at a system notes nothing: there is nothing to compare it with yet. Removals are
only noted after a refresh that read everything.
