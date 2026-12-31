# Routines

A routine is something incentru does by itself: a check on a schedule, such as every morning, or
"when this happens, do that", such as posting big orders to a channel. Routines work with or
without an AI tool, and without an account: they run on your computer, in the incentru app or
the app running in the background, and on a server under `incentru up`.

A routine has four parts:

- **When**: on a schedule (every day, on weekdays, on some days of the week, on a day of the
  month or of the quarter, or every few hours), when incentru notices a change in one of your systems, or when a
  check finds something it had not found before.
- **Only if**: an optional condition, such as "the order is over €500".
- **Do**: one thing after another. Check your systems, tell you, run a [task](tasks.md), save a
  list with people's details replaced, make an [access review](access.md#access-reviews), make a
  [check-up](check-up.md), or send each client a [report](clients.md#a-report-for-each-client).
- **Ask me first**: a routine that would change something waits for your OK. You can turn that
  off for a routine you trust.

## In the app

**Tasks → By themselves** lists your routines, each with when it runs, its last 14 runs and what it did
last, and the ready-made routines with a button to turn each on. Choose a routine to open it beside the list, with its switch.

**Check now** there looks at what the routine's task would do now and changes nothing. The button that follows makes exactly those
changes. That is a run of the task, not of the routine, so the routine's email and file are not sent or saved. To run
the whole routine, choose **Change**, then **Run it now**.

**New task → A routine that runs by itself** opens the editor in the four parts above:

- **When**: pick a schedule, a change (one a system watches for, such as a person marked as
  leaving, or "something new", "something turned off" and the like in a system and kind you pick),
  or the checks to run and how often. **Also tell me when it's over** adds a word when what a check
  found is no longer so, such as a website that answers again, with about how long it lasted.
- **Only if**: for a change or a check, a detail of the thing that changed, such as "Total is at
  least 500". A condition written in a routine file is kept as written.
- **Do**: add, remove and reorder the steps. A task step takes fixed values, or, for a change,
  the thing that changed. For [a task you made](tasks.md#making-your-own), you also choose which of its
  optional steps run. When the task can turn off or remove things, **When it is too much** says when it stops
  ([below](#a-task-that-can-take-things-away)), and **Save or email the result** keeps
  [a table of what it did](#save-or-email-what-a-task-did). A task whose rows you give each time can't run by itself: say in the
  task where they are read.
- **Ask me first**: on unless you turn it off.

A routine's page also runs it now, shows its recent runs and deletes it. A routine written in a
file shows there but changes only in its file.

## Ready-made routines

Each turns on with one switch, and is offered when your systems can do what it needs.

| Routine | What it does |
|---|---|
| Morning check | Every day at 08:00: is the website up and its certificate valid, are paid orders shipping, are there new admins, does someone who left still have access (see [Who has access](access.md)), are files open to anyone, are backups recent, and are sign-ins, storage, tickets, customer ratings, automatic runs, security and monitoring alerts and incidents in order. It tells you what it found, and "All fine" when nothing. |
| Weekly tidy-up | Mondays at 08:30: accounts without 2-step sign-in or unused for 90 days, paid seats nobody uses, pull requests left untouched, warranties ending and audits due. It tells you what it found. |
| Tell me about a new administrator | Every 15 minutes: did someone become an administrator of one of your systems. It tells you once. |
| Tell me when the website is down | Every 15 minutes: does each website answer. It tells you once when one stops working and once when it is back, with about how long it was down. On from the start for a website you add in the app; its switch is on the website's page too. |
| Post big orders to a channel | When an order over an amount (500 unless you choose) is paid, posts it to the messaging connection you choose. Waits for your OK unless you turn that off. |
| When someone leaves | When someone is marked as leaving in your HR system, prepares "Someone is leaving" for them and waits for your OK. |
| When someone joins | When someone new is on their way in your HR system, prepares "Someone is joining" for their first day and waits for your OK. Choose a colleague whose groups every new person gets, or none. The app shows you the first passwords once. |
| Monthly report | On the 1st at 09:00: last month's report, sent by email with a PDF attached and people's details replaced. Off until you turn it on and say where it goes. |
| Weekly helpdesk report | On Mondays at 09:00: last week's tickets, compared with the week before, sent by email with people's details replaced. Off until you turn it on and say where it goes. |
| A report for each client | On the 1st at 09:00: each [client](clients.md) gets last month's report of their own systems by email, with a PDF attached and people's details replaced. Offered once you have a client. A client with no address: it goes to the addresses you give, or else to you. Off until you turn it on. |
| Access review | On the first day of January, April, July and October at 09:00: makes a list of who has access to what, and tells you it is ready. You say of every account whether it stays (see [Access reviews](access.md#access-reviews)). Off until you turn it on. |
| Check-up | On Mondays at 08:30: checks your websites and other systems for what to fix, and tells you what was fixed and what is new. It says nothing when nothing changed (see [Check-up](check-up.md)). |

What a check looks for comes from your systems' integrations: each can offer
[watches](connector-contract.md#watches), such as "paid orders not shipped". incentru adds one of
its own on every system it keeps a list of: people who became admins.

A ready-made routine that runs a ready-made task comes from that task's file, which can suggest routines. See
[Every system that can](tasks.md#every-system-that-can). "Morning check", "Weekly tidy-up", "Tell me about a new administrator" and
"Tell me when the website is down" come from files too, with a step that
[looks at your watches](tasks.md#look-at-what-your-watches-find). `incentru tasks file recipe:morning_check` prints one.

## With many systems

A routine that checks for something every so often, such as **Tell me when the website is down**,
asks all its systems together when there are 10 or fewer. With more, they take turns over the time
between two checks, so each is still asked about once in that time.

A check-up of more than 10 systems, or reports to more than 10 clients, goes on by itself while
your other routines keep their times. Its run shows as running until it is over. If incentru stops
before then, the run says it was not finished.

## On one system

A system's page lists what incentru can watch for there, each with a switch and when it last looked. A
switch is on when a routine that is on looks for it on that system. Turning one on that no routine
looks for adds it to a routine of the system's own, **Watching** and the system's name, which looks every
hour, or every 15 minutes for a website that is down, and tells you here and in the morning summary.
Turning one off leaves the system out: routines for all your systems go on with the others.
You can change that routine like any other: the switches change only what it looks for. It goes when you
remove the system.

## Asking first, and locks

A change a routine wants to make waits for your OK for up to a day. It shows in the app under
**Waiting for you** with the routine's name, in a notification with Approve and Open, in the
tray's menu, and on your phone if you set up approving from it. If what the task would change is
different by the time you say OK, the routine asks again. If nobody says OK in time, nothing is
changed and the run says so.

Your [locks](locks.md) always apply. With "approve every change" on, a routine asks first even if
you turned asking off for it. With "read only" on, a routine that would change something stops,
and its run says which lock stopped it.

With an organisation's [rules about who may do what](rules.md), a routine runs for the person who turned it on, and does only
what they may do when it runs. Only they see it.

### A task that can take things away

A task that goes through a list and can turn off or remove things needs a rule for when that is too much before it can run on
a schedule: [`stop_if`](tasks.md#stop-when-too-much-would-change), in the task or in the routine. Saving says which rule to
write, with a number from the task's last runs:

```json
{"task": {"id": "own:leavers", "stop_if": [{"more_than": 5, "of": "turned_off"}]}}
```

- In the app, the routine's editor suggests a number for a task that has no rule. You can change it, add rules and remove them.
- When a rule stops the task, nothing has changed. The run waits for your yes or no, also with `ask_first` set to `false`,
  and the message says how many things it is about. When the routine runs again before you answer, the newer run takes its
  place. An older one doesn't run any more. In the app, **Waiting for you** shows the run beside the last 30 and lets you
  read the list again, leave it this time, change the brake or make all the changes.
- When a table comes out empty or can't be read, the run fails and nothing changes.
- A routine you had before without such a rule keeps running, and asks every time.

### A task that asks a model

When a task [asks a model](tasks.md#ask-a-model) and changes something, the routine waits for your yes, also with `ask_first` set to
`false`. The run says how many questions were asked and how many got no sure answer.

To let the routine go by the answers alone, say so for this task with `trust_answers`, and set `ask_first` to `false`:

```json
"ask_first": false,
"do": [{"task": {"id": "own:sort-new-tickets", "trust_answers": true, "stop_if": [{"more_than": 20}]}}]
```

- It needs a [`stop_if`](tasks.md#stop-when-too-much-would-change) rule with `more_than` and no `of`, in the routine or in the task: the most
  things one run may change. Without it the routine can't be saved.
- When a run would change more, it waits for you.
- A lock that asks for your OK still does.

In the app, turn off **Ask me first** and tick **Go by the model's answers without asking me** under the task. It starts with a limit of
20 changes, which you can change.

## When the computer was asleep

A scheduled routine that was due while the computer slept, or while incentru was not running, runs
once when it can, with a note: "Ran at 09:12 instead of 08:00 because the computer was asleep or
incentru was not running." It never runs once for each time it missed.

When the app and `incentru up` both run on one machine, they share the work: each routine runs
once.

## What you are told

Every run lands in Activity: which routine, and what it found or did, in a sentence. The routine's own
page starts with everything its last run found, the names of a few of them, and a link to each. What a
routine that tells you found also waits in **Waiting for you**, and counts in the app's menu, until you
press **Got it**. A later run that finds nothing takes it off by itself. A routine that also tells
you when it's over takes each thing off once it is, and says nothing about a check that could not
run, such as when this computer is offline. While **Tell me when the website is down** is on, its card is
the only one there for a website that is down; without it, Waiting for you says that incentru can't reach the
website.

### How to reach you

**Settings, How to reach you** says where you hear about two kinds of thing:

- **What can't wait**: a website is down, someone became an administrator, or a change waits for your
  OK. It is told at once.
- **The rest**: everything else. It shows on this computer as it happens. Anywhere else it comes once
  a day, in the morning summary.

Until you choose, both show on this computer. You can add:

| Way | What it needs |
|---|---|
| Email | **Use my email address** needs [only your address and a password](mailboxes.md#set-up-email-from-your-address). Or choose any connection that can send email, and the addresses. |
| A chat | A connected system that can post a message: Slack, Microsoft Teams, Mattermost, Matrix, Discord, ntfy, or any other whose integration has a task for announcements. Say which channel, room or topic; it need not be the one announcements go to. |
| Your phone | The free [ntfy](https://ntfy.sh) app. **Set up my phone** makes a topic nobody can guess and shows a code to scan on Android; on an iPhone, type the topic. |

**Send a test** sends a message at once and shows the system's own words when it can't.

- You are told once for each problem, however many routines find it, and once when it is over. A
  website that goes down and comes back is two messages.
- Things that happen together come as one message. After three messages in ten minutes, the rest
  wait and come as one.
- In **quiet hours** nothing is sent and nothing shows on this computer, not even what can't wait.
  What happened comes as one message when they end.
- A change is told of away from this computer once it has waited two minutes. The message names who
  asks and the system, never what the change holds.
- A message that can't be sent is tried again for a day.
- People's names and email addresses are replaced with stand-ins, such as "[person 1]". Names of
  systems and addresses of websites are not.
- A message has a link that opens the app. It works on this computer, and on a phone set up under
  [Approve from your phone](client.md#approve-from-your-phone) while it is on the same network.
- The messages follow your safety rules like every change: with **Look but don't touch** on, only
  this computer tells you, and Settings shows why.

Messages to a phone go through ntfy.sh, a public service, unless you connected an ntfy server of your
own. Anyone who knows the topic can read them, so keep it to yourself.

**Nothing is watched while this computer is off or asleep.** [A server](servers.md) watches day and
night. There, set the same up with [`incentru reach`](commands.md) or from the paired app.

### The morning summary

It holds everything your routines found and did since the last one, the changes that wait for your OK
and how many changes incentru noticed. It goes each way you chose for the rest, at the time you set.

## What is kept

Runs are kept for 180 days, encrypted with this computer's key. A run keeps sentences, counts and
the titles of a few things found, with people's details replaced: never values read from your
systems as they are. Lists a routine saves are CSV files in `lists` in the state directory, with
people's details replaced. The [result of a task](#save-or-email-what-a-task-did) is there too, as a CSV or Excel file. The routines you make are in `routines/routines.json` in the state
directory.

## On servers

```sh
incentru routines ready                          # the ready-made routines
incentru routines on morning_check               # turn one on
incentru routines on big_orders --input amount=1000 --input post_to=<connection>
incentru routines list                           # your routines, when they run, their last run
incentru routines run morning-check              # run one now
incentru routines runs                           # recent runs
incentru routines approve <run>                  # say OK to the change a run waits for
incentru routines off morning-check
```

`run` and `approve` wait until the change is made, show what came of it, and end with exit code 1 when
it failed. A task that runs later, or a step that waits some days, is left to the running `incentru`.

Routines run on the server day and night. A server has no screen to show a notification on: choose how it tells you in the paired app or with `incentru reach` (see [How to reach you](#how-to-reach-you)). Approve their changes in the [paired app](servers.md#connect-the-app), which tells you when one waits, or with `approve` and `decline` on the server. Routines can be written in a file and put on the server with `incentru apply -f`. See [Servers and Cloud](servers.md) and [Commands](commands.md).

## Routines in files

A routine can be written as a file: one routine in each `.json` file of `routines.d` in the state
directory or, on Linux and macOS, next to the locks file (such as `/etc/incentru/routines.d`). The
file's name is the routine's id. incentru reads the files again every minute, so a change applies
without a restart. A routine from a file can be turned on and off, but is changed only in its file.
`incentru routines check <file>` says what is wrong with one.

```json
{
  "name": "Nightly website check",
  "when": {"schedule": {"every": "day", "at": "02:00"}},
  "do": [
    {"check": {"watches": ["site_down", "site_expiring"]}},
    {"tell": {"summary": true}}
  ]
}
```

| Key | What it is |
|---|---|
| `name` | What you call it. |
| `when` | Exactly one of: `schedule` with `every` (`day`, `weekdays`, `week`, `month`, `quarter` or `hours`), `at` ("08:00"), `days` for a week (`mon` to `sun`), `day` for a month or a quarter (1 to 31; a shorter month uses its last day; a quarter starts in January, April, July and October) and `hours` for every few hours; `change` with `watch` (a topic, or `<connection>:<watch>`) or with `systems`, `kinds` and `changes`; `found` with `watches`, `every` (such as `1h`, at least `15m`) and `back` (`true` also tells you when what was found is over; watches for changes, such as changed DNS records, have no end to tell of). |
| `if` | Optional. A CEL condition over `event`, `item`, `found`, `input` and `now`. `fact(item, "Total")` is one of a record's facts, `amount(...)` the number in a text, `first_name(item.title)` and `last_name(item.title)` the parts of a person's name, and `day(now, -1)` yesterday's date, such as `2026-12-17`. |
| `do` | A list; each entry is one of `check` (`watches`: topics or `<connection>:<watch>`), `tell` (see [below](#how-a-file-tells-you)), `task` (`id`: `recipe:<key>`, `every:<connector>:<key>` for one task on several systems of a kind, `job:<job>` for a job in the `systems` it names, such as `job:set_password`, `task:<connection>:<key>`, `action:<connection>:<action>`, or `own:<id>` for a task you made; `stop_if`: when it [would change too much](#a-task-that-can-take-things-away), in place of the task's own rules; `trust_answers`: `true` lets it [go by what a model answers](#a-task-that-asks-a-model); `steps`: optional steps turned on or off, such as `{"@tell": false}`; `input`: each input as CEL; `systems`: the only connections it runs on, where `client:<id or name>` stands for a client's; for a task you made, see [below](#systems-of-a-task-you-made)), `reports` (a [report for each client](clients.md#a-report-for-each-client): `report`, such as `recipe:report`, the monthly report without it; `clients`, by id or name, every client that has systems without them; `to`, the addresses for a client that has none), `list` (`name`, and `from`: `found` or `index` with `kinds`, `systems` and `text`), `result` (see [below](#save-or-email-what-a-task-did)) and `review` (`filter`: `left`, `admins`, `no_two_step`, `unused`, `off_elsewhere` or `not_in_main`, everyone without it; `systems`: the only ones it looks at). |
| `ask_first` | Optional. `false` lets a change go ahead without your OK, unless a lock asks for one. |

### Systems of a task you made

A task you made can run on several systems in each of its steps, so `systems` can also name one step,
by its key:

| Entry | What it does |
|---|---|
| `Website@tell` | The step `tell` runs only on Website, and on the other systems named for that step. |
| `@tell` | The step `tell` runs on none of its systems. |
| `Website` | Every step runs only on Website, and on the other systems named without a step. |

A step that no entry names runs on all of its systems. **Make it a routine** writes these entries when you
turned a system off in a step, and the routine's page shows them as ticks.

```json
{"task": {"id": "own:tell-the-teams", "systems": ["Website@tell"]}}
```

### Save or email what a task did

`result`, after a `task`, makes a table of what the task did, once it is done:

```json
{
  "name": "Accounts of people who left",
  "when": {"schedule": {"every": "day", "at": "02:00"}},
  "ask_first": false,
  "do": [
    {"task": {"id": "own:leavers", "stop_if": [{"more_than": 5, "of": "turned_off"}]}},
    {"result": {"save": "leavers", "email": true, "to": ["it@example.org"], "format": "xlsx"}}
  ]
}
```

| Key of `result` | What it does |
|---|---|
| `save` | Saves the table by this name in `lists` in the state directory, in place of the one before. |
| `email` | `true` emails it: how many things ended how, the first 10 that didn't work, and the table as a file. When the email connection takes no files, the message has a link to the app. |
| `to` | The addresses, or `input.<key>`. Without it, those in Settings. |
| `format` | `csv` or `xlsx`; `csv` without it. |
| `as_they_are` | `true` leaves every value as it is. |

**Without `as_they_are`, the table holds only what AI tools may get.** Every other value is a stand-in such as `[name 1]`,
also for a person incentru has never seen, and so is what a system said about a failure. When incentru can't tell where a
value comes from, such as one in a file you gave, it is a stand-in too. You can put the values back on the computer that made
the table, with **Copy safely**. Your [privacy settings](masking.md) say what AI tools get.

In the app, choose **Save or email the result** under the task.

A task that changed nothing has no result, and the run says so. The columns are those of
[the task's `result`](tasks.md#the-result-as-a-table).

### How a file tells you

| Key of `tell` | What it does |
|---|---|
| `here` | `true` tells you the way you chose in Settings, and shows it in **Waiting for you**. |
| `level` | Optional, with `here`: `urgent` sends what was found at once, `rest` leaves it for the morning summary. Without it, a website down and a new administrator can't wait, and the rest can. |
| `via` | Instead of `here`: a list of the only ways to use, at once. `computer`, `email`, `phone`, or the name of a connection you chose in Settings, such as `["team-chat"]`. |
| `summary` | `true` puts the run in the next morning summary. |
| `email` | `true` sends the whole run by email now, to the addresses in `to` or else those in Settings. It goes through the first email connection chosen there. |

`here` and `via` say something only when a check found something.

A routine that sends one client their report each month:

```json
{
  "name": "Monthly report for Example Org",
  "when": {"schedule": {"every": "month", "day": 1, "at": "09:00"}},
  "do": [
    {"reports": {"clients": ["Example Org"], "to": ["ana@example.org"]}},
    {"tell": {"summary": true}}
  ]
}
```
