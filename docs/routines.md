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
  list with people's details replaced, make an [access review](access.md#access-reviews), or make a
  [check-up](check-up.md).
- **Ask me first**: a routine that would change something waits for your OK. You can turn that
  off for a routine you trust.

## In the app

**Tasks → Runs by itself** lists your routines, each with a switch, when it runs and what it did
last, and the ready-made routines with a button to turn each on. **New routine** opens the editor
in the four parts above:

- **When**: pick a schedule, a change (one a system watches for, such as a person marked as
  leaving, or "something new", "something turned off" and the like in a system and kind you pick),
  or the checks to run and how often. **Also tell me when it's over** adds a word when what a check
  found is no longer so, such as a website that answers again, with about how long it lasted.
- **Only if**: for a change or a check, a detail of the thing that changed, such as "Total is at
  least 500". A condition written in a routine file is kept as written.
- **Do**: add, remove and reorder the steps. A task step takes fixed values, or, for a change,
  the thing that changed. For [a task you made](tasks.md#making-your-own), you also choose which of its
  optional steps run.
- **Ask me first**: on unless you turn it off.

A routine's page also runs it now, shows its recent runs and deletes it. A routine written in a
file shows there but changes only in its file.

## Ready-made routines

Each turns on with one switch, and is offered when your systems can do what it needs.

| Routine | What it does |
|---|---|
| Morning check | Every day at 08:00: is the website up and its certificate valid, are paid orders shipping, are there new admins, does someone who left still have access (see [Who has access](access.md)), are files open to anyone, are backups recent, and are sign-ins, storage, tickets, customer ratings, automatic runs, security and monitoring alerts and incidents in order. It tells you what it found, and "All fine" when nothing. |
| Weekly tidy-up | Mondays at 08:30: accounts without 2-step sign-in or unused for 90 days, paid seats nobody uses, pull requests left untouched, warranties ending and audits due. It tells you what it found. |
| Tell me when the website is down | Every 15 minutes: does each website answer. It tells you once when one stops working and once when it is back, with about how long it was down. On from the start for a website you add in the app; its switch is on the website's page too. |
| Big orders to Slack | When an order over an amount (500 unless you choose) is paid, posts it to the messaging connection you choose. Waits for your OK unless you turn that off. |
| When someone leaves | When someone is marked as leaving in your HR system, prepares "Someone is leaving" for them and waits for your OK. |
| When someone joins | When someone new is on their way in your HR system, prepares "Someone is joining" for their first day and waits for your OK. Choose a colleague whose groups every new person gets, or none. The app shows you the first passwords once. |
| Monthly report | On the 1st at 09:00: last month's report, sent by email with a PDF attached and people's details replaced. Off until you turn it on and say where it goes. |
| Weekly helpdesk report | On Mondays at 09:00: last week's tickets, compared with the week before, sent by email with people's details replaced. Off until you turn it on and say where it goes. |
| Access review | On the first day of January, April, July and October at 09:00: makes a list of who has access to what, and tells you it is ready. You say of every account whether it stays (see [Access reviews](access.md#access-reviews)). Off until you turn it on. |
| Check-up | On Mondays at 08:30: checks your websites and other systems for what to fix, and tells you what was fixed and what is new. It says nothing when nothing changed (see [Check-up](check-up.md)). |

What a check looks for comes from your systems' integrations: each can offer
[watches](connector-contract.md#watches), such as "paid orders not shipped". incentru adds one of
its own on every system it keeps a list of: people who became admins.

## Asking first, and locks

A change a routine wants to make waits for your OK for up to a day. It shows in the app under
**Waiting for you** with the routine's name, in a notification with Approve and Open, in the
tray's menu, and on your phone if you set up approving from it. If what the task would change is
different by the time you say OK, the routine asks again. If nobody says OK in time, nothing is
changed and the run says so.

Your [locks](locks.md) always apply. With "approve every change" on, a routine asks first even if
you turned asking off for it. With "read only" on, a routine that would change something stops,
and its run says which lock stopped it.

## When the computer was asleep

A scheduled routine that was due while the computer slept, or while incentru was not running, runs
once when it can, with a note: "Ran at 09:12 instead of 08:00 because the computer was asleep or
incentru was not running." It never runs once for each time it missed.

When the app and `incentru up` both run on one machine, they share the work: each routine runs
once.

## What you are told

Every run lands in Activity: which routine, and what it found or did, in a sentence. A routine
that tells you "here" shows a notification on this computer; you can turn notifications off in
Settings. What it found also waits on Home, under **Needs you**, and counts in the app's menu,
until you press **Got it**. A later run that finds nothing takes it off by itself. A routine that also
tells you when it's over takes each thing off once it is, and says nothing about a check that could
not run, such as when this computer is offline.

The morning summary is an email of everything your routines found and did since the last one,
the changes that wait for your OK and how many changes incentru noticed. Set it up in Settings:
on or off, the time, the email connection it goes through and who it goes to. People's names and
email addresses in it are replaced with stand-ins, such as "[person 1]".

## What is kept

Runs are kept for 180 days, encrypted with this computer's key. A run keeps sentences, counts and
the titles of a few things found, with people's details replaced: never values read from your
systems as they are. Lists a routine saves are CSV files in `lists` in the state directory, with
people's details replaced. The routines you make are in `routines/routines.json` in the state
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

Routines run on the server day and night. Approve their changes in the [paired app](servers.md#connect-the-app), which tells you when one waits, or with `approve` and `decline` on the server. Routines can be written in a file and put on the server with `incentru apply -f`. See [Servers and Cloud](servers.md) and [Commands](commands.md).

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
| `do` | A list; each entry is one of `check` (`watches`: topics or `<connection>:<watch>`), `tell` (`here`, `summary`, `email`, and `to` for the email's addresses), `task` (`id`: `recipe:<key>`, `task:<connection>:<key>` or `action:<connection>:<action>` or `own:<id>` for a task you made; `steps`: optional steps turned on or off, such as `{"@tell": false}`; `input`: each input as CEL; `systems`: the only connections it runs on), `list` (`name`, and `from`: `found` or `index` with `kinds`, `systems` and `text`) and `review` (`filter`: `left`, `admins`, `no_two_step`, `unused`, `off_elsewhere` or `not_in_main`, everyone without it; `systems`: the only ones it looks at). |
| `ask_first` | Optional. `false` lets a change go ahead without your OK, unless a lock asks for one. |

An email a routine sends goes through the email connection set for the morning summary.
