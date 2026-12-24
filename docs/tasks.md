# Tasks

A task is a job done in your systems in a few steps, such as "Someone is leaving" or "Refund an
order". incentru shows you every change first, makes the changes one step at a time after your OK,
and can undo them for 30 days. You can run a task yourself, with no AI tool, or an AI tool can run
it for you under the same approvals.

![Tasks: everyday jobs in a few clicks](images/app-tasks.png)

Before a task changes anything, its last step lists each change and waits for your OK:

![A task at its check step](images/app-task-preview.png)

## Where tasks come from

- **Ready-made tasks** that incentru comes with. Each one uses whichever of your systems can do the
  job:
  - Refund an order: give a customer their money back and tell them.
  - Someone is leaving: turn off their accounts, hand over their files and tickets, and remove them
    from groups.
  - Someone is joining: make a new colleague's accounts in every system from one form, with the
    same groups as someone who does the same work. See [Someone is joining](#someone-is-joining).
  - Send an announcement: post the same message on several channels at once.
  - Monthly report, Weekly helpdesk report and Website report: a page of numbers from your
    systems, compared with the period before. See [Reports](reports.md).
- **A connector's own tasks**, such as "Unlock an account" for LDAP and Active Directory.
- **Any single action** of a connection, as a form made from what the action asks for.

A task is offered only for the systems you have added. Tasks are on the app's Tasks page, or
from `incentru tasks list` on a server.

## Running a task

In the app, open **Tasks**. "Do it now" lists the tasks your systems offer, grouped by the kind of
work (website, shop, people and access, files, helpdesk, messages, devices, reports), and the
tasks run lately. A system's own page lists the tasks that run there, and the page of a person or
a thing offers the tasks that fit them, with them already filled in ([Find people and
things](find.md)). Everything else a system can do is on its own page, under **Everything you can
do here**, and in Find.

Something that only looks, such as "Find orders", is one page: fill in the form, choose **Show**, and
the results are under it. When it needs nothing from you, the results are there at once. Change the
form and choose **Show** again as often as you like. A task that changes something, or lets you
choose its steps, opens in up to four steps:

1. **Fill in the form.** Where the task needs a person or a thing, such as an order, a page or a
   file, you pick it from the list incentru keeps of your systems ([Find people and
   things](find.md)). When it isn't in the list, choose **Type it instead**. Less common inputs are
   under **More options**. Other inputs are text, numbers, dates, choices or a period. A password you
   type for a task is used for that run and never written down. The form of a single action shows
   the action's own defaults. An input you leave empty is not sent, so the action's default
   applies; 0 and "No" are sent when you choose them.
2. **Choose the steps and systems.** Some steps are optional, and you can turn them on or off. If
   more than one of your systems can do a part, you choose which ones. When there is nothing to
   choose, this step is left out.
3. **Read the preview.** It lists every change, with the value before and after wherever the system
   lets incentru read it, and any problems a dry run found. It says when a change can't be undone. Steps that only read run while you
   look, so the preview can use what they find. A change that depends on a later step says "worked
   out when it runs".
4. **Say OK.** The task runs step by step and shows each step's result as it goes. A task that only
   reads is a report: its results show at once. A report with a period is a page of figures
   compared with the period before, which you can save as a PDF or a spreadsheet with people's
   details replaced ([Reports](reports.md)). A list that stopped at its limit says so ("Showing
   the first 50."): give a higher limit, such as `max`, to see more.

When it is done, **Make it a routine** sets incentru to do the same by itself: it turns on the
ready-made routine that runs this task, or opens a new routine that runs it every week with the
same inputs, which you can change before saving. Every run has its own page, with each step's
result, **Undo** for each step that can be undone, and, for a run planned for later, a button to
cancel it.

## Someone is joining

One form makes a new colleague's accounts. Fill in their first and last name, and incentru suggests a
login and an email address, written the way your other people's are and used by nobody yet. You can
change both, and the form says at once when one is already in use, and in which system. Only
systems whose connector can make accounts take part, such as your directory (LDAP, Active Directory or
SCIM).

- **Same access as** takes a colleague with the same work. The new person joins the groups that
  colleague is in, and the check lists them by name. A system where the colleague has no account is
  left out until you tick it.
- **Administrator rights are never copied by themselves.** When the colleague has some, the check
  names what is left out. To give them too, tick "Give them administrator rights" for the system. A
  group counts as giving administrator rights when the system says so, or when its name does.
- **First day** makes the accounts at 7:00 that morning. Leave it empty to make them now.

**First passwords.** incentru makes a different password for each new account. When the accounts are
ready, choose **Show the passwords**: you see them once, and can copy each one to give to the person
face to face or by phone. They are never written to disk or to the activity record, and no AI tool gets
them. They wait for you for 7 days while the app stays open, and are gone when it closes. If one is lost,
set a new password in that system. Where the system can, it asks the person to choose their own at the
first sign-in.

**Welcome message.** The finished task has a short text for the new person, with their accounts and where
to sign in, and no password. Change it, copy it, or send it through an email connection.

Undoing the task deletes the new accounts, with whatever is in them by then.

Because only the app and a terminal can show the passwords, a task an AI tool, a routine or a script
starts is handed to the app, which runs it and keeps the passwords for you. If the app doesn't start it
within 10 minutes, `incentru up` makes the accounts and the passwords are lost: set new ones.

## Several people at once

A task that asks for one person, such as **Someone is leaving**, can run for up to 100 people at once: tick
them in [Who has access](access.md#one-task-for-several-people). When something fails for one person, the
others still get theirs, and the run counts as failed.

## Undoing

Each step that can be undone can be undone for 30 days: one step, or all of them, newest first. In
the app, open the run and choose Undo. On a server, use `incentru tasks undo`. A step that
cannot be taken back, such as a sent message, says so in the preview. A step that found the
system already as asked, such as someone already in a group, changed nothing and has nothing to
undo: undoing the run leaves it as it was.

## Running later

You can choose a time for a run, and some steps wait some days before they run, for example a check
a day after the change. Scheduled runs and waiting steps run while the desktop app (the app) or
`incentru up` is running. A run missed because the computer was off runs once when it is back, and is
marked as late. A task that asks for a password runs at once and cannot be scheduled.

If incentru stops while a change is running, that step is marked as stopped, with "check it in" and
the system's name. It is never run again by itself, because incentru cannot tell whether the change
was made.

## What is kept

Runs are kept on this computer, encrypted with the same key that protects your systems' passwords,
for 30 days. Passwords typed for a task, and the first passwords incentru makes, are never written down.

## Locks and the activity record

Each step goes through the same path as a call from an AI tool: your [locks](locks.md) apply (with
the read-only lock on, a step that changes something is blocked), and every step is in the
[activity record](client.md#checking-the-records) with the task, run and step it belongs to.

## AI tools

AI tools get three tools: `tasks` to see what can run, `run_task` to run one, and `task_result` to
read the result. A task that changes something waits for your approval in the app, under the same
rules as any other change. One approval lists the change of every step. See
[AI tools](ai-tools.md#tasks).

![An approval for "Someone is leaving", listing each step's change](images/approval-task.png)

## Jobs your AI tool repeats

When your AI tools did the same job at least three times in the last 30 days, on two different days
or more, and a task does all of it, Home offers to do it without AI:

- **Open the task** opens it as usual: you fill it in, see every change and approve it.
- **Set up a routine** is offered instead when nothing is changed, nothing has to be filled in and the
  job was done every day, every working day or every week. The routine opens filled in, and is off
  until you turn it on.
- **No thanks** removes the offer, and it does not come back.

There is one offer at a time. One you don't answer goes away after a week, and the next one comes a
week after that at the earliest. A job that no task covers completely is not offered.

To notice this, incentru keeps the names of the connections and actions AI tools used in the last 35
days, on this computer only. It never keeps what an action was given or what it answered.

## On servers

```sh
incentru tasks list                              # the tasks you can run here
incentru tasks list --actions --system shop      # every single action of one system
incentru tasks show someone_leaving              # its inputs and steps
incentru tasks run someone_leaving --input person=mei.chen@example.org
incentru tasks run report --at 2026-05-31T18:00:00+02:00
incentru tasks runs                              # recent and scheduled runs
incentru tasks undo <run> [--step <id>]
incentru tasks cancel <run>
```

`run` shows the changes and asks before it runs; `--yes` skips the question, `--step <id>=off` turns
an optional step off, and `--json` prints the run as JSON. A person is given by email or login.
On a terminal, `incentru tasks run someone_joining` prints the first passwords once, when the accounts
are ready. With `--json`, or when the output goes to a file or another program, it never prints them.
See [Commands](commands.md).

## Routines

A [routine](routines.md) runs a task by itself: on a schedule, such as "Monthly report"
on the 1st, or when something happens, such as someone being marked as leaving. A task a routine
starts waits for your OK unless you turn that off for the routine, and is undone the same way.

## Writing tasks

A connector can offer its own tasks and join the ready-made ones. See
[Tasks in the connector contract](connector-contract.md#tasks).
