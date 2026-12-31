# Tasks

A task is a job done in your systems in a few steps, such as "Someone is leaving" or "Refund an
order". incentru shows you every change first, makes the changes one step at a time after your OK,
and can undo them for 30 days. You can run a task yourself, with no AI tool, or an AI tool can run
it for you under the same approvals.

![Tasks: everyday jobs in a few clicks](images/app-tasks.png)

Before a task changes anything, its last step lists each change and waits for your OK:

![A task at its check step](images/app-task-preview.png)

Each change is one sentence with the names of who and what it is about, such as "Remove Felix Novak
from sales". An id shows only when incentru knows no name for it. Under the sentence is the value
now and after, where incentru read it from the system; **Details** lists what else is sent. What
already is so, such as unlocking someone who isn't locked, is listed under **Already so**: it is not
counted and not sent. incentru looks again when the task runs, and makes the change after all if it no
longer is so. When nothing would change, the step says **Nothing will change** with the reason, such as
"Martin Kovac has no account in helpdesk", and has no button to run it.

A question for a person offers only the people of one system when every step that uses the answer works
there and incentru knows who has an account in it. With steps in several systems, it offers the people
of all of them.

A step that repeats for each item of a list, such as each group of a person, does so for at most 200.
When the list is longer, the check and the result say how many are included, such as "only the first
200 of 250".

## Where tasks come from

- **Ready-made tasks** that incentru comes with. Each one uses whichever of your systems can do the
  job:
  - Refund an order: give a customer their money back and tell them.
  - Someone is leaving: turn off their accounts, hand over their files and tickets, and remove them
    from groups.
  - Someone is joining: make a new colleague's accounts in every system from one form, with the
    same groups as someone who does the same work. See [Someone is joining](#someone-is-joining).
  - Someone changes team: take them out of their old team's groups and add them to the new team's. See
    [Someone changes team](#someone-changes-team).
  - Bring someone up to date: where your systems say something different about one person or thing, make the others say
    what the right one says. See [Bring someone up to date](#bring-someone-up-to-date).
  - Send an announcement: post the same message on several channels at once.
  - Who is an administrator?: everyone with administrator rights in each system. See
    [Who is an administrator](#who-is-an-administrator).
  - Monthly report, Weekly helpdesk report and Website report: a page of numbers from your
    systems, compared with the period before. See [Reports](reports.md).
- **A connector's own tasks**, such as "Unlock an account" for LDAP and Active Directory.
- **Any single action** of a connection, as a form made from what the action asks for.
- **Your own tasks**, put together from all of the above. See [Making your own](#making-your-own).

A task is offered only for the systems you have added. Tasks are on the app's Tasks page, or
from `incentru tasks list` on a server.

Open a ready-made task and choose **How it works** to see what each step does on each system.
**Make it mine** opens a copy in the editor. Choose **Save** to keep it. "Someone is joining"
and "Who is an administrator?" show their steps but have no file to copy.

## Start from a script

[Check a copy locally](guides/replace-a-script.md) and ask an AI tool to write a task. On the task
page, check what became a question and what was left out. A proposed change still needs your review.
For a file of rows, run the task for a list and choose the file yourself.

Task files of both versions can give `"script": {"name": "accounts.py", "id": "..."}` (the local
id is optional), `"lines": "9-12"` on each input and step, and
`"left_out": [{"lines":"7","what":"Pause for a key","why":"Review happens before the run"}]`.
Give up to 20 omissions, with up to 200 characters per text. Sharing a task drops these details.

## Try it beside the script

Before a task takes over from a script, compare the two on your own data. incentru only reads for this: the task changes
nothing, and nothing is written to your systems. There are two ways, for a task you made.

In the app, open the task and press **Try it beside the script**. The button is there when the task was made from a script.
Choose what the script does:

- **It changes something**: give the task what the script gets, press **Before**, run the script, then press **After**.
- **It writes a file**: choose that file or paste its rows, and say which column says which row is which.

**Compare every night** is for a script that makes changes on a schedule. Give the start time on the computer running
incentru and the usual duration in minutes. For example, for a script that starts at 01:00 and takes about 20 minutes,
incentru starts **Before** at 00:55 and **After** at 01:22. Leave this computer awake with the app running, even in the
background, or run `incentru up` on a server. Keep the script on its own schedule. incentru only reads.

Open the same page in the morning. Agreements count towards three in a row. A missed read, a Before that didn't finish
before the script started, or an After more than five minutes late counts neither way. After a long absence the page lists
missed nights for the last week. If values are still moving or expected changes haven't appeared, the answer is **Not sure**.
incentru can't see when the script actually finishes. Allow more minutes if it sometimes takes longer. Once you say **That's
fine** or **Like the script** of a change that only the task would make, it no longer makes a night unsure.

The task uses its default inputs and lists it can read itself. If you have to supply rows or other required inputs each time,
use **Before** and **After** by hand. To change the time or stop comparing, open the nightly settings on the same page.

Then say of each group of differences **That's fine** or **Like the script**. **Copy for your AI tool** gives you
the text that asks your AI tool to correct the task, and **Save over** puts the task it writes in the place of the one you
have. Once the two agree, **Let the task take over** turns on the routine that runs the task, or opens a new one. A task that
needs rows each time has no routine: you run it yourself. Turn the script off where it runs, so that the two don't both make
the changes.

In a terminal:

**The script writes a file**, such as a list of accounts. Give incentru that file, CSV or Excel with the names of the columns
in the first row, and the column that says which row is which:

```sh
incentru tasks beside own:accounts --file accounts.csv --by login
```

incentru checks the task now and compares the file with the table the task gives. Columns with the same name go together, and
`--column "Mail address=email"` says it for one with another name (`--column "Mail address="` when it has none). A task that ends by [comparing two lists](#compare-two-lists)
gives several tables: add a `filter` step that keeps one of them, such as `only_first`.

**The script changes something**, such as accounts. incentru reads what the task would change before the script runs and again
after it:

```sh
incentru tasks beside before own:join --rows people.csv
# run the script
incentru tasks beside after own:join
```

Give `before` what you would give to run the task. It then compares what the script changed with what the task would have
changed.

For a task that gets its own list, set the nightly comparison, look at its results or turn it off with these commands.

```sh
incentru tasks beside nightly own:accounts --at 01:00 --minutes 20
incentru tasks beside own:accounts
incentru tasks beside off own:accounts
```

Both ways end with how many are the same, different, only the script's and only the task's. Differences that look alike
stand together, with both values, and with what they have in common when incentru finds it: "The script cuts at 20 letters."
or "The script skips every row without Team." `--save differences.xlsx` writes every one of them to a file.

- **Not sure** is an answer too. When a list was cut short, a system didn't answer, the task was changed or incentru itself
  changed something meanwhile, the comparison says so, and doesn't call it the same or different. It isn't sure either when the
  file and the table share no column but the one that says which row is which.
- **Somebody else can change something meanwhile.** What only the script seems to have changed may be theirs. Run `after` right
  after the script ends, and compare when nobody else works in the system.
- **What incentru can't see** is counted apart: passwords, messages that were sent, and what a system has no way to read. Check
  those yourself.
- **What the task doesn't look at** isn't compared. A script that also changes something the task knows nothing about still
  agrees with it. Another field of the same thing that changed shows as only the script's when incentru read it. In a directory it
  reads only the attributes that the task uses.

To correct the task, ask the AI tool that wrote it to call `tasks` with the script again. It gets the task as it is saved, the
counts, what the differences have in common and up to three examples of each sort, with a placeholder for every value. Save
its new job over the task with `incentru tasks save <written task> --over <task>`, then compare again. For a file,
`incentru tasks beside again <task>` uses the same file.

When the two agree several times in a row, let the task take over: run it yourself or [by a routine](routines.md), and turn the
script off where it runs, such as in Task Scheduler or cron, so that the two don't both make the changes.

## Running a task

In the app, open **Tasks**. The table has your own tasks, your routines and the tasks that ran before, each with its last
14 runs. **When you run them** also lists what your systems offer, grouped by the kind of work (website, shop, people and
access, files, helpdesk, messages, devices, reports). Choose a task in the table to see its steps beside it: **Check now** shows
what it would do, and the button that takes its place makes those changes. A system's own page lists the tasks that run there, and the page of a person or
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
   applies; 0 and "No" are sent when you choose them. Some tasks also need [rows from you](#give-a-task-its-rows).
2. **Choose the steps and systems.** Some steps are optional, and you can turn them on or off. If
   more than one of your systems can do a part, you choose which ones. When there is nothing to
   choose, this step is left out.
3. **Read the preview.** It lists every change, with the value before and after wherever the system
   lets incentru read it, and any problems a dry run found: the task doesn't run until they are fixed. The one
   exception is a task you made, where an earlier step changes something in the same system: the dry run can't see that
   change, so the task runs all the same. The preview also says when incentru has not read a system's list of people and the
   steps there need it: refresh the list, or leave the system out. It says when a change can't be undone. Steps that only read run while you
   look, so the preview can use what they find. A change that depends on a later step says "worked
   out when it runs".
4. **Say OK.** The task runs step by step and shows each step's result as it goes. A task that only
   reads is a report: its results show at once. A report with a period is a page of figures
   compared with the period before, which you can save as a PDF or a spreadsheet with people's
   details replaced ([Reports](reports.md)). A list that stopped at its limit says so ("Showing
   the first 50."): give a higher limit, such as `max`, to see more.

When it is done, **Make it a routine** sets incentru to do the same by itself: it turns on the
ready-made routine that runs this task, or opens a new routine that runs it every week with the
same inputs, on the systems you left turned on, which you can change before saving. Every run has its own page, with each step's
result, **Undo** for each step that can be undone, and, for a run planned for later, a button to
cancel it.

### Give a task its rows

Some tasks you made or your AI tool wrote work through [a table](#tables) that you give them, such as this week's new people. Their
form asks for it by name:

- **Choose a file** takes a spreadsheet or a CSV file, and **Paste rows** takes what you copy from one. For a table with one
  column, such as a list of addresses, write one on each line.
- incentru matches the columns by their names. When the file calls one something else, choose which column it is, and check it
  against the examples from your file. It is remembered for the next time.
- **Which ones?** Do all of them, try the first one, or take only those that didn't work the last time.
  **Only for one** lets you enter the value that names a row, such as a login. After a try,
  **Now check all of them** checks the full list again.
- A table that is read from a system says where. **Use a file this time** takes a file in its place, once.

The check lists each thing the task goes through, with a tick. Untick one to leave it as it is, or use **Leave all out** and tick the
few you want. What you leave out isn't touched, and it doesn't count towards
[when it is too much](#stop-when-too-much-would-change).

## One task on several systems

**Tasks** lists each job once, however many of your systems can do it:

- **A job several systems have**, whatever they are, such as **Set a new password**: choose the person,
  then the systems. Only the systems where that person has an account can be ticked. incentru never
  chooses for you, so a new password goes only where you tick. When they have an account in one of them
  only, that one is ticked. The jobs are setting a password, unlocking an account, turning one back on,
  turning one off and changing someone's groups.
- **The same task on systems of one kind**, such as **Is my website up?** for many websites: it starts
  with all of them, or the ones of the client you chose.
- **A part of a ready-made task**, such as turning off someone's directory account, which **Someone is
  leaving** does: it is on its own system's page, not in **Tasks**.

You see every change first, say OK once and can undo what can be undone. When it fails on one system,
it goes on with the others.

With more than six systems you choose them from a list: search it, tick **All** or **None**, or
tick a [client](clients.md) to take all of that client's systems. A task runs on at most 200
systems at once. With more than three, each system is one line that opens to what was done there,
and the ones that failed come first. What a task reads from several systems shows as one table,
with a **System** column.

A task that picks something that is in one system only, such as an order, or that asks for different
things in each system, such as adding a person, runs on one system at a time. **Tasks** then shows it
once and asks you to choose a system. **Do it for a list** is for one system too.

On a server, `incentru tasks list` shows the same list, and `incentru tasks list --system <name>` all the
tasks of one system. The id of a job starts with `job:`, and it needs `--system` or `--client`. The id of
a task on systems of one kind starts with `every:`, and without them it runs on all of its systems:

```sh
incentru tasks run job:set_password --system staff --system website --input person=mei.chen@example.org --input password=...
incentru tasks run every:website:up --system example-org --system example-com
incentru tasks run every:website:up --client "Example Org"
```

A routine's task step has a **Systems** list too, once you have a client: all its systems, or one
client's as they are when the routine runs. For a job you tick the systems.

## Who is an administrator

**Who is an administrator?** shows everyone with administrator rights, system by system: their
name, email address, login, the group or role that gives the rights, whether they sign in with a
second step and their last sign-in. Accounts that are turned off are left out. It is answered
from the list incentru keeps of your systems' people ([Find people and things](find.md)), so
nothing is asked of the systems and it is as fresh as that list. A system that does not say who
is an administrator is named as such, never shown as having none.

## Making your own

[Replace a script](guides/replace-a-script.md) goes through one example, from an old script to a task that runs every morning.

A task of your own runs several things one after the other, on one system or on several: list what is
running low in the shop, update the stock of the first product, then hide a page on the website. It
works like any other task. You see every change before it happens, you can undo it, it can run
later or as a routine, and your AI tool can run it under the same approvals.

There are two ways to start:

- **New task**, then **Choose its steps**, on the Tasks page. Search what your systems can do and add up to 40 steps. A step is
  a ready-made task, any single action, or work on a list.
- **Save as a task**, after something you ran. With **New task**, then **From what you did lately**, you can tick
  several things you did, and they become the steps in the order you did them. incentru fills in where each
  detail comes from as well as it can, and you check it before you save.

Each step reads as a sentence. The underlined parts can change: choose one and it opens beside the steps. What
can't run is said beside the part it is about. What is still missing is said once you leave that part, or press
**Check now** or **Save**, and a task with either can't be saved. A new task is named after its first step until you
give it a name. Beside a list you see how many things it has, or why it could not be read.

For each detail of a step, say where it comes from:

- **Always this**: the same value every time.
- **Ask me**: a question you answer when you run the task. Two steps can share one answer, such as the
  person both are about. Passwords are always asked for, and never kept.
- **From the list or an earlier step**: a field of the thing the step runs for, or something an earlier step gives, such
  as the number of the first order it found. This is offered when the earlier step is a single action whose integration
  says what it gives. Where there can be several values, the first one is used, or all of them when the detail takes a
  list. An id means something only in its own system, so the only thing you can pick by it in another system is a
  person, by their email address.
- **Put together from pieces**: words and values one after the other. Each value can be changed on the way: small or
  capital letters, without accents, only the first letters, as a date. Below the pieces you see what it comes to for the
  first things of your own list, and the text of the formula, which is exactly what runs. You can write that text
  yourself too.
- **A date, counted from the day it runs**: such as 7 days before, so that a weekly task needs no new
  dates. Details with their own syntax, such as LDAP filters, do not offer this choice.

A value AI tools don't get is marked **hidden from AI tools**, and so is everything made of it.

A step can do more than one thing in order:

- **Only if**: the step runs only when its conditions are met. A field is, is not, contains, starts with or ends with
  a text, is empty, is more or less than a number, or is a date in the last days or longer ago. For a login or
  an email address, a condition can also say what it looks like, such as random letters, or whether its mail
  domain is a public, a throwaway or its own.
- **For each of a list**: the steps inside run once for each thing in a list an earlier step gives, or in a table you give
  the task. Conditions pick only some of them. The check shows each thing it picked with its changes.
- **Work on a list**: keep some of it, sort it, put it into groups, add it up, look each one up in another list, or
  compare it with a second list. Comparing has four outcomes: only in the first, only in the second, in both but
  different, and the same in both. Each can have its own steps. **Preview comparison** shows the rows of each before you
  add any. For a table you give the task, paste some rows there: they are used for the preview and not saved.
  When steps turn off, remove or change what a comparison found, **Set a limit** stands beside them. It suggests when the
  task has to stop, and the task can't be saved without a limit.

**Move up**, **Move down** and **Take out** are below an open step. The keys work too: Alt with the up or down arrow moves the
step you are on, Delete takes it out, Ctrl+Z
undoes and Ctrl+Shift+Z does it again.

**Or say it in words** hands the task to your AI tool: write what should be different and paste the request there. People,
email addresses and other values it should not see are replaced first. When it sends the task back, you see each thing it changed,
before and after, and choose **Keep it** or **Discard**. The AI tool can't run that task, and nothing is saved until you save it.

A step can be left out when you run the task, if you say so in the editor. What only that step asks
for is then not asked. When a step needs something a change before it gives, the preview says where the
detail will come from, and incentru works out the rest when the step runs. When a step fails, the steps after
it don't run. When the step is a task over several systems, it still finishes in the other systems first.

A few things can't be steps: another task of your own, "Someone is joining", and any task that makes
passwords itself. A task of your own runs for one person at a time.

### Giving a task to somebody else

**Save to a file**, on the page where you change the task, makes a file that somebody else can open with
incentru. You see all of it before you save it. The file names the integrations the steps use, not your
systems. People and things you picked, and texts with a name, an email address, a phone number or a
password in them, are left out: whoever opens the file is asked for them instead. incentru
finds the names it knows from your systems, so read the texts yourself too.

**Open a task from a file**, on the Tasks page, shows what the task does before it is added: each step
by the name its integration gives it, whether it changes something, every value the file holds and
everything it asks for. You choose which of your systems it runs on. Opening a file runs nothing and
installs nothing. If you don't have a system it needs, it says which one.

**Offer it to everybody**, beside it, makes the same kind of file for the
[public repository of integrations](https://github.com/InCentru/integrations). It shows all that would leave this
computer, looks harder for details, and lets you word each text again. Then it opens GitHub with the file filled in, or saves it.
incentru sends nothing itself. A task that uses an [action you added](integrations.md#add-an-action-it-lacks) can't be
offered before that action. [Share what you built](guides/share-what-you-built.md) goes through it, and
`incentru tasks offer <own:id>` does it in a terminal.

### Tasks in files

The app keeps your tasks in the `tasks` folder of the state directory, one `.json` file each. On a server you
can write them yourself in `tasks.d`, in the state directory or, on Linux and macOS, next to the locks
file (such as `/etc/incentru/tasks.d`). Those show in the app, but change only in their file. The task's id is `own:`
and the file's name without `.json`.

```json
{
  "name": "Friday clean-up",
  "systems": {"shop": {"integration": "woocommerce", "name": "shop"}},
  "inputs": [{"key": "stock", "label": "How many came in?", "type": "number", "required": true}],
  "steps": [
    {"key": "low", "system": "shop", "action": "low_stock"},
    {"key": "restock", "system": "shop", "task": "restock", "optional": true, "input": {
      "product": {"from": {"step": "low", "value": "items.product_id", "take": "first"}},
      "quantity": {"ask": "stock"}
    }}
  ]
}
```

- `systems`: the systems the steps use, by a short name of your choice. `name` is the connection's
  name; without it, incentru takes the only connection of the integration.
- `inputs`: what the task asks for. `type` is that of the detail it fills in, as `incentru tasks show`
  prints it. For a person or a thing, such as a channel, `text` will do. Whoever runs the task then gives a name, a
  number or an id, and the task stops when nothing in the system has it, or when several things do. A number that is
  not in incentru's list yet, such as a new order's, goes to the system as it is.
- `steps`: each runs an `action` or a `task` on its `system`, or a `recipe` (one of the ready-made tasks
  for several systems) on its `systems`. With `"version": 2` a step can also run a word on
  [every system that has it](#every-system-that-can) or [check your watches](#look-at-what-your-watches-find). `optional` lets you leave it out, `off` leaves it out unless you turn
  it on, and `choices` turns the optional parts of a task on or off, such as `{"shop/tell": false}`.
- `input`: for each detail, `always` (a value), `ask` (the key of an input), `from` (an earlier
  step, where the value stands in what it gives, and `take`: `first` or `all`), `days_ago` (a date that many
  days before the day it runs; 0 is that day) or `item` (a field of the thing the step runs for).
- `each`: the step runs once for each thing in the `list` an earlier `step` gives, or for those that meet
  all conditions in `where`.

```json
{
  "name": "Remove spam sign-ups",
  "systems": {"site": {"integration": "wordpress"}},
  "steps": [
    {"key": "list", "system": "site", "action": "find_users", "input": {"role": {"always": "subscriber"}}},
    {"key": "remove", "system": "site", "action": "remove_user",
     "each": {"step": "list", "list": "users", "where": [
       {"field": "registered", "is": "newer_than_days", "value": 30},
       {"field": "username", "is": "looks", "value": ["random", "number"]}]},
     "input": {"user_id": {"item": "user_id"}, "delete_their_content": {"always": true}}}
  ]
}
```

A condition has a `field`, one of these words as `is`, and a `value` to compare with. Capitals make no
difference. A list as `value` means any of them, and for `is_not` and `contains_not` none of them.

| `is` | `value` |
|---|---|
| `is`, `is_not`, `contains`, `contains_not`, `starts_with`, `ends_with` | a text or a number, or up to 20 of them |
| `empty`, `not_empty` | none |
| `more_than`, `less_than` | one number |
| `newer_than_days`, `older_than_days` | whole days, counted back from the moment it runs |
| `looks` | `number`, `random`, `word and number`, `word` or `promotional word`. A login or the part before the `@` can match both a shape and the [promotional sign](masking.md#hidden-with-hints). |
| `mail_domain` | `public`, `disposable` or `own`: whose mail domain an email address is at |

A step has at most 8 conditions.

Without `"version": 2`, values are only values: nothing in the file is worked out as an expression. `incentru tasks check <file>`
says what is wrong with a file, or what it would run on.

### Every system that can

With `"version": 2`, a step need not name its systems. `every` is a word for what to do, and the step runs the task that has
this word in each of your systems:

```json
{
  "version": 2,
  "name": "Close the office",
  "inputs": [
    {"key": "message", "label": "What to say", "help": "It goes to every channel.", "type": "long_text", "required": true}
  ],
  "steps": [
    {"key": "tell", "every": "announcement", "input": {"message": {"ask": "message"}}}
  ],
  "when": [
    {"key": "each_friday", "name": "Remind everyone on Fridays", "on": {"schedule": {"every": "week", "days": ["fri"], "at": "15:00"}},
     "asks": [{"key": "text", "label": "What to say", "type": "text", "required": true}],
     "input": {"message": "input.text"}}
  ]
}
```

- `every`: a [word integrations use](connector-contract.md#words), such as `announcement`, `someone_leaving` or `set_password`.
  A system you connect later joins by itself. To keep to some systems, name them in `systems`. A step that fills in a password has
  to name them, so that a password never goes to a system you did not think of.
- `work`: only the systems' tasks for these kinds of work, such as `["helpdesk"]`.
- `help` of an input: a line under the question, at most 200 characters.
- `when`: up to 4 routines the task suggests. Each has a `key`, a `name`, an optional `description`, what starts it (`on`, and `if`, as in
  [a routine's file](routines.md#routines-in-files)), what it asks when it is turned on (`asks`), what it gives the task (`input`, each an
  expression), and what it does after it (`then`: `tell`, `list` or `result`). Opening or saving the file leaves the routines off.
  Turn one on from your saved task's page, or find the [ready-made routines](routines.md) under **Routines**.
  The routine asks before making changes unless you switch off **Ask me first**.

"Someone is joining", "Who is an administrator?" and "A report for each client" do what a file cannot say, so they cannot be a step
with `every`.

The ready-made tasks are such files themselves. `incentru tasks file recipe:announcement` prints one, to read or to
start your own from.

### Look at what your watches find

With `"version": 2`, a step with `watch` checks the [watches](connector-contract.md#watches) of your systems, such as whether each
website answers, and gives a list of what they find:

```json
{
  "version": 2,
  "name": "Websites that are down",
  "steps": [
    {"key": "check", "watch": ["site_down", "site_expiring"]}
  ],
  "result": {"columns": [
    {"name": "System", "value": {"item": "system"}},
    {"name": "What", "value": {"item": "says"}}
  ]}
}
```

- `watch`: the topics to check, from the [list of topics](connector-contract.md#watches) or an integration's own. The step checks every
  watch about them that is switched on, on each system you may use. When no system has one, the task cannot run.
- The step names no system and takes no `input`. It can have `if`, but only about what is known before anything changes. It
  runs once, so it cannot be inside an `each` step.
- It gives `items` and `count`, like a step with `list`. Each item has `system`, `topic`, `watch`, `says` (one sentence), `count` and
  `items` (the things found, with the fields that watch reads). A later step can go through them, or work on them with `list`.
- Nothing found is an empty list. A watch that cannot be checked stops the task, so that a system that does not answer never
  looks like one where all is well. A system whose people and records incentru has not read yet gives a warning.
- `result` can have a row for each finding. In a task that also goes through things with an `each` step, name the watch step in `of`.
  Without `result`, the columns are the system, the topic and the finding.

It looks at how things are now, and at the last 24 hours for what changed. Running such a task does not count as having told you:
a routine about the same watch still tells you. AI tools get how many
findings there are and the topic of each, not what they say. An enrolled node does not run these steps.

### Ask a model

With `"version": 2`, a step with `ask_model` puts one question to a language model you have connected, such as the
[language model](connectors.md#llm) integration, and gives its answer to later steps. This task tags new tickets by what they are
about and drafts an answer to each as an internal note:

```json
{
  "version": 2,
  "name": "Sort new tickets",
  "most_questions": 100,
  "systems": {"desk": {"integration": "zendesk"}, "model": {"integration": "llm"}},
  "steps": [
    {"key": "new", "system": "desk", "action": "search_tickets", "input": {"status": {"always": "new"}}},
    {"key": "each", "each": {"step": "new", "list": "tickets", "steps": [
      {"key": "sort", "system": "model", "ask_model": {
        "question": "What is this ticket about?",
        "look_at": [{"name": "Subject", "value": {"item": "subject"}}],
        "choose": [{"value": "access", "means": "Accounts and permissions"}, {"value": "device", "means": "Laptops and phones"}]}},
      {"key": "draft", "system": "model", "ask_model": {
        "question": "Write a short, friendly first answer.",
        "look_at": [{"name": "Subject", "value": {"item": "subject"}}, {"name": "About", "value": {"from": {"step": "sort", "value": "answer"}}}],
        "write": {"most": 800}}},
      {"key": "tag", "system": "desk", "action": "tag_tickets",
        "input": {"ticket_ids": {"formula": "[number(item.ticket_id)]"}, "tags": {"formula": "[steps.sort.answer]"}}},
      {"key": "note", "system": "desk", "action": "update_ticket",
        "input": {"ticket_id": {"item": "ticket_id"}, "comment": {"from": {"step": "draft", "value": "answer"}}, "public": {"always": false}}}
    ]}}
  ]
}
```

- `system`: the model that is asked. `question`: what to answer, up to 2,000 characters, always the same words.
- `look_at`: the 1 to 10 values the model gets, each with a `name`. Nothing else of the record goes to it.
- One of three kinds of answer:
  - `choose`: one of 2 to 30 values. `means` explains a value to the model. The step gives `answer`.
  - `fields`: 1 to 10 named fields, each with a `key`, a `label` and a `kind`: `text`, `number`, `date`, `yes_no`, or `choice` with
    its own `choose`. The step gives each field under its key. A field the model can't find is empty.
  - `write`: a text of at most `most` characters: 1,500 without it, 5,000 at most. The step gives `answer`.
- **Not sure means left alone.** An answer that doesn't fit is asked for once more. When the second doesn't fit either, or the model
  says it isn't sure, nothing is done for that thing and the result lists it as not sure, with the reason. Outside an `each` step, the
  whole task stops before it changes anything.
- **The text it reads is data.** The model gets no tools and can't start anything: it only answers. What an answer can lead to is what
  the task's steps say. See [Tasks that ask a model](security-model.md#tasks-that-ask-a-model).
- **What the model sees.** A model on this computer or its network, by the address of its connection (`localhost` or a private IP address),
  sees the values. Any other gets stand-ins such as `[email 1]`, unless you
  [let that kind of value go to it](masking.md#models-that-tasks-ask).
- **It is asked during the check, before anything changes**, so you see each answer and what it leads to, and the run does exactly
  that. A question can't be about something that is only known after a change.
- **`most_questions`** is the limit for one check: 100 without it, 1,000 at most. A task that would need more does nothing and says
  so. Asking again counts. The result says how many questions went to which model.

See what it answers before you keep the task, for a few real things. Nothing is changed:

```sh
incentru tasks answers own:sort-new-tickets sort
```

In the app, add a step and choose **Ask a model**, which is there once a model is connected. Its pane says what that model gets to see,
and **See its answer** asks it. It is never asked while you write.

**When it changes something, the yes is yours.** `incentru tasks run` shows the answers and asks. `--yes` alone is not enough: add
`--accept-answers`. A routine asks first too, unless you [let it go by the answers](routines.md#a-task-that-asks-a-model). An AI tool can write
such a task, but only you can run it.

It can't be used with [**Do it for a list**](#do-it-for-a-list): let the task go through a table instead. An enrolled node does not
run these steps.

### Everyday facts of an account

Each type of directory keeps the last sign-in, a lock or an end date in a field of its own, written its own way.
**Search entries** of the `ldap` connector gives them by name instead. Ask for them in `facts`, and use them in
conditions like any other field:

| Fact | What it is |
|---|---|
| `last_sign_in` | when the account last signed in |
| `turned_off` | whether an administrator turned it off |
| `locked_out` | whether it is locked after wrong passwords |
| `pw_changed` | when its password was last changed |
| `pw_must_change` | whether its password must be changed at the next sign-in |
| `end_date` | when the account ends |
| `created_at` | when it was made |

```json
{"key": "off", "system": "dir", "action": "disable",
 "each": {"step": "list", "list": "rows", "where": [
   {"field": "last_sign_in", "is": "older_than_days", "value": 180},
   {"field": "turned_off", "is": "is", "value": false}]},
 "input": {"dn": {"item": "dn"}}}
```

A fact is a date, or yes or no. When the directory doesn't say, it is not known, and then no condition on it holds
except `empty`: an account is never picked because nobody knows when it last signed in. The check says how many things
were left out for that, and when the directory doesn't keep a fact for anybody. The `discover` tool tells an AI tool
which facts a directory keeps, where they are read from and how exact they are.

### Who is in a group of a directory

Active Directory, OpenLDAP, 389 Directory Server and FreeIPA keep groups in different ways. These actions of the
directory work the same on all of them:

- **List who is in a group** also gives the people in the groups inside it, and through which group each one got there.
- **List somebody's groups** does the same from the person's side.
- **Set exactly who is in a group** takes everybody who should be in it, and works out who joins and who leaves. **Add
  and remove several group members** takes only those who change. Either is one step and one change to approve, for up to
  10,000 people, and the check names who joins and who leaves.

Write a person or a group as its DN, login, email address or name. When a name is unknown, or more than one entry has it,
nobody is added or taken out, and the answer names it. This step makes the people of a [table](#tables) the only members:

```json
{"key": "set", "system": "dir", "action": "set_group_members", "input": {
  "group_dn": {"always": "cn=engineering,ou=groups,dc=example,dc=org"},
  "members": {"from": {"step": "staff", "value": "items.email", "take": "all"}}}}
```

An empty list is refused unless `allow_empty` is on. Many directories don't allow a group without members, and then the
last one stays. **Undo** takes out who joined and puts back who left, and leaves later changes by others alone.

In Active Directory, the people who have a group as their main group (`primaryGroupID`) are listed too, but can't be taken
out of it this way. Members from other domains are listed by their DN only. In a directory of Linux accounts, a group
that only stands as `gidNumber` on a person is not counted.

### Groups, folders and accounts of a directory

These also work the same on Active Directory, OpenLDAP, 389 Directory Server and FreeIPA, and each change can be undone:

- **Make a group** makes it like the directory's other groups and puts it where most of them are, unless you say where.
  Many directories need at least one member from the start.
- **Change what a group is for** sets its description. **Delete a group** leaves its members in the directory, and
  refuses a group that has members unless `with_members` is on. Undo makes it again, with its members and in the groups
  it was in. In Active Directory it is the same group with its rights. Elsewhere it is a new one with the same details, and
  pictures and passwords don't come back.
- **Make a folder**, **Rename a folder** and **Delete an empty folder** work on organizational units, given by name or DN.
  Renaming a folder changes the DN of everybody in it. Where the directory doesn't follow that in its groups by itself,
  incentru does, and `links_left` counts the entries it could not change. The folder that the connection works in, and the
  one with its own sign-in account, can't be renamed or deleted.
- **List accounts nobody uses**, **List passwords that end soon** and **List locked accounts** give the accounts with
  their dates. A directory that doesn't keep a date lists nobody and has `is_kept` false, with the reason in `why_not`, and
  `no_date` counts the accounts without one. In Active Directory the last sign-in can be 14 days behind.
- **List what was deleted** and **Restore what was deleted** are for Active Directory, which keeps deleted people, groups
  and folders for some months. With its recycle bin on, everything comes back. Without it, an account comes back turned off,
  with no password, groups or most of its details, and the answer says so.

### Conditions, formulas and several steps for each thing

With `"version": 2` a task can do what a short script does: go through the rows of a file, look each one up, make
what is missing, change what is there, and list what was not found. Files without `version` work as described above.

This one reads a spreadsheet of groups, makes those that are missing and sets the description of the others:

```json
{
  "version": 2,
  "name": "Groups from a list",
  "systems": {"files": {"integration": "spreadsheet"}, "dir": {"integration": "ldap"}},
  "steps": [
    {"key": "rows", "system": "files", "action": "rows", "input": {"file": {"always": "groups.csv"}}},
    {"key": "groups", "each": {"step": "rows", "list": "rows", "steps": [
      {"key": "find", "system": "dir", "action": "search",
       "input": {"filter": {"text": "(&(objectClass=groupOfNames)(cn={item.values.name}))"}}},
      {"key": "make", "system": "dir", "action": "add",
       "if": [{"from": {"step": "find", "value": "rows"}, "is": "empty"}],
       "input": {"dn": {"text": "cn={item.values.name},ou=groups,dc=example,dc=org"},
                 "object_class": {"always": ["top", "groupOfNames"]},
                 "attributes": {"formula": "{'cn': item.values.name, 'description': item.values.about, 'member': item.values.owner}"}}},
      {"key": "change", "system": "dir", "action": "modify",
       "if": [{"from": {"step": "find", "value": "rows"}, "is": "not_empty"}],
       "input": {"dn": {"from": {"step": "find", "value": "rows.dn"}},
                 "changes": {"formula": "{'description': {'op': 'replace', 'values': [item.values.about]}}"}}}
    ]}},
    {"key": "failed", "list": {"step": "groups", "do": "filter",
                               "where": [{"field": "ended", "is": "is", "value": "failed"}]}}
  ]
}
```

- **`if`** is a list of conditions, and the step runs when all of them hold. Each is on a value from `from`, `item` or
  `ask`, with the words `where` has. `empty` and `not_empty` on what a search found say "if it isn't there" and "if it is".
- **`text`** puts values into words: `{item.name}`, `{ask.key}`, `{steps.key.field}` and `{today}`. Write `{{` and `}}`
  for braces. A value put into an LDAP filter or a name in a directory is escaped, and an empty one stops that thing.
  In an SQL statement no values are put in: give them as `params`.
- **`formula`** works a value out with [CEL](https://cel.dev) from `item`, `ask`, `steps` and `today`. Besides CEL's own it
  has `lower`, `upper`, `capital`, `plain` (no accents), `trim`, `first(text, 3)`, `part(text, from, to)`, `split`, `join`,
  `replace`, `number`, `size`, `day(date, 7)` and `date(date, '%d.%m.%Y')`. For example,
  `plain(lower(item.first + '.' + item.last))` makes a login from two columns. It reads no system, and what is missing
  counts as empty.
- **`each.steps`** are steps that run in order for each thing in a list. A step can use the thing (`item`), the steps
  before it in the block and the steps before the block. A step of the block can go through a list inside the thing: name
  the block's own key, as in `{"step": "groups", "list": "item.members"}`. The block gives a list of `item`, `ended` and
  `steps`. `ended` is `made`, `changed`, `already`, `read`, `left_out`, `failed` or `check`.
- **`list`** works on the list an earlier step gave: `filter` (`where`), `sort` (`by`, `down`), `keep` (`fields`),
  `unique` (`by`), `group` (`by`), `total` (`by`, `add`) and `lookup` (`by`, `in`, `as`), which finds each thing in another
  list. It gives `items` and `count`. `compare` puts two lists side by side: see [Compare two lists](#compare-two-lists).
  The list a `lookup` looks in has to be whole, or the rest would seem to be missing: a task that changes something stops
  when that list comes from an `each` step that goes through only some of its things in this run, such as with
  `"only": "changed"`. An `each` step that only reads goes through everything for it, also with `--first` or `--only`.
  Such a task also stops when a `filter` or the `where` of an `each` left something out of that list because a
  [fact](#everyday-facts-of-an-account) is not known, or when a comparison set rows apart. To go on without those, leave
  them out with a condition on another field. The same holds for a list from inside an `each` step, as in
  `{"step": "groups", "list": "steps.active.items"}`: the task stops when that happened for any of the things, and also
  when the step that gives the list failed, did not run or was left out for an unknown fact for one of them. A step that
  a known fact leaves out stops nothing.
  In a task an AI tool runs, a value it sees only as a placeholder never matches one it can read. When that could be why a
  thing was not found, a task that changes something stops, and one that only reads gives a warning. Run it yourself to
  match everything. `unique`, `group` and `total` keep such values apart too, and `sort` puts the hidden ones last, in the
  order they came, with a warning.
- **`from` takes exactly one value**, unless it says `"take": "first"` or `"all"`. When a search finds two people, that
  thing can't be done, and neither of them is changed.

A task has at most 40 steps with those inside its lists. A list a step gives has at most 10,000 things, a
[table](#tables) 50,000 rows, and one run goes through at most 100,000 things. A list can be inside one other list.

When a list comes in parts, incentru reads all of them before a step goes through it. If the system gives only the
first part and no way to ask for the rest, a task that changes something stops, and nothing is changed. A step that asks
for a part itself, such as with `limit`, gives that part.

**The check** goes through the whole list before anything changes, and says how many will be made, will change, are
already so, or can't be done and why. Open a thing to see its changes, search the list, or save it as a spreadsheet.
What can't be done is left out, and the others run. Two things that need exactly the same changes are done once. In a task
an AI tool runs, a thing can't be done when it could be the same as another one but the AI tool sees a value in only one
of them: run the task yourself to do them all. What you saw is what runs: a list that depends on a change made
earlier in the same task is refused when the task is opened.

**The run** goes thing by thing, and one that fails does not stop the others. When the first five fail, it pauses. You
can stop it, and go on within 24 hours of its start. After a restart it goes on by itself. A change that was under way
when incentru was cut off is marked **Check it yourself** and never made again. You can undo everything, only what ended
one way, or one thing.

For the groups above, `incentru tasks undo <run>` deletes the groups the task made and puts the old descriptions
back on the others. Add `--outcome changed` to put back just the descriptions, or `--thing groups/2` to undo
only the second row.

**Modify an entry** puts back only the attributes it touched, including a group's list of members. An attribute
that was absent comes off again. Passwords cannot be restored. For both **Modify an entry** and **Add an entry**,
incentru checks the entry again before undoing it. If any readable attributes differ, it names them and leaves
the entry alone. A sign-in does not count as a change; a new password does, where the directory keeps when it was
set. Undo needs permission to read the entry and, for a new entry, to delete it. If incentru cannot read the values
it needs, or the old values include binary data it cannot restore as text, it offers no undo.

When you open such a file, incentru shows each condition, text and formula in it. **Try it on the first one** reads what
the task reads and shows what they make for the first thing. Nothing is changed.

### Compare two lists

`compare` says what is only in the first list, what is only in the second, and what is in both but not the same. This task
makes an account for everyone who has none, and turns off the accounts of those who left:

```json
"steps": [
  {"key": "diff", "list": {"do": "compare",
    "first": {"table": "staff", "by": "login"},
    "second": {"table": "accounts", "by": "uid"},
    "fields": ["title", {"first": "surname", "second": "sn"}]}},
  {"key": "new", "each": {"step": "diff", "list": "only_first", "steps": [ ... ]}},
  {"key": "gone", "each": {"step": "diff", "list": "only_second", "steps": [ ... ]}}
],
"stop_if": [{"more_than": 5, "of": "turned_off"}]
```

With only the first step, the task tells you what differs and changes nothing.

- **`first`** and **`second`** are the lists: a `table`, or a `step` and its `list`.
- **`by`** is the field that says two rows are about the same person or thing. Give it once when it has the same name in
  both lists, or on each side. Spaces around it and capitals don't count. In place of `by`, a side can have a `formula` over
  `item`, such as `"'uid=' + item.login + ',ou=people,dc=example,dc=org'"` to find people among the members of a group.
  When an AI tool runs the task and the field is hidden from it, both sides can only add
  [the same fixed text](security-model.md#jobs-that-work-with-a-hidden-value). You can run any formula yourself.
- **`fields`** are what has to be the same, by name or as `{"first": ..., "second": ...}`. Capitals count here. Nothing is
  the same as nothing, a number is the same as its text, and several values can be in any order. Without `fields`, nothing
  is ever different.

It gives:

| List | Each row |
|---|---|
| `only_first`, `only_second` | The row, as in its list |
| `different` | `first` and `second`, the two rows, and `fields`: each `field` that differs, with what is in `first` and in `second` |
| `same` | `first` and `second` |

A step over `only_first` or `only_second` uses the row's own fields, such as `item.uid`. Over `different` and `same` it names the
side: `item.first.title` or `item.second.title`. The check refuses a side where there is none, and warns when a step gives a
system the value it already has.

`counts` has the number of rows in each, and of `first`, `second` and `apart`.

**What is not certain is set apart**, and no step can use it: a row with nothing to compare by, one whose value is in its
list twice, one that can't be read, one with a value that is hidden from the AI tool in only one of the lists, and the row
of the other list that goes with it. You see these rows and why.

**A wrong list must not look like people who left.** So:

- Both lists have to be whole. A task that changes something stops when one was cut short, or when the first is empty and the
  second is not. An empty second list only gives a warning. It also stops when a list comes from an `each` step that
  goes through only some of its things in this run, such as with `"only": "changed"`.
- When rows of one list have nothing to compare by, nothing that seems to be missing from that list is turned off or removed:
  it could be one of them. Correct them, or leave them out with a `filter` before the comparison. The same holds when an
  earlier step was not sure of a row, also inside an `each` step, or when the step that gives the list did not work for one
  of the things.
- The same goes for a task an AI tool runs, when rows of one list are matched by a value it sees only as a placeholder and
  the other list has rows without a partner that it can read. Run the task yourself, and those rows are compared like any
  other.
- A task that turns off or removes what a comparison found needs a [`stop_if`](#stop-when-too-much-would-change) for that, also
  when it runs only once. So does one that changes what is in one list only. For a list inside a list, use `more_than`.
- All of this also holds for a comparison inside an `each` step, when a later step goes through what it found, as in
  `steps.diff.only_second`. When it is not sure for one of the things, nothing it found is turned off or removed for any of
  them.

**Only for one.** `incentru tasks run own:accounts --only ana.pop` compares both lists whole, then shows and changes only
that one. Repeat `--only` for more.

### Stop when too much would change

A list that comes out empty or half as long can turn a good task into a bad one. `stop_if` says when to stop:

```json
"stop_if": [
  {"more_than": 20, "of": "removed"},
  {"more_than_percent": 10, "of": "turned_off"}
]
```

- **`of`** is a kind of change: `made`, `changed`, `turned_off` or `removed`. Without it, every change counts.
- **`more_than`** is a number of things. **`more_than_percent`** is a share of the list as it was read, before a step or a
  condition chose some of it: 212 of 412 accounts are 52%.
- The rules are looked at after the check and before anything changes. When one holds, the task stops and says why: "212
  of 412 in Accounts would be removed. At most 20 are allowed. Last time it was 3."
- **You can still say yes.** `incentru tasks run` asks "Do it anyway?", and `--yes` alone is not enough: add `--over-brake`.
  A task a routine or an AI tool started waits in the app under **Waiting for you**. An AI tool can't let it go on.
- **In the app**, the check on the task's page says which rule holds. Leave some out until it no longer does, or choose **Do it anyway**. The yes is for
  what you see: a check made again asks again.
- Things you left out yourself, or didn't choose, don't count.
- When incentru can't know before the run how much a step would take away, a rule about that kind stops the task too.
- Empty lists have a rule of their own: when the rows to compare with come out empty, a task that changes something stops.

What counts as what:

- One call that changes many things at once, such as an SQL statement, counts as one change. A statement that isn't known to
  only add or change counts for every rule.
- Some actions can change a thing in several ways, such as editing any field of a directory entry. They count as `changed`,
  also when the edit turns an account off. Use a rule without `of` when a task has such a step.

A task on a schedule that can turn off or remove things needs such a rule: see
[Routines](routines.md#a-task-that-can-take-things-away).

### Only what is new or changed

`"only": "changed"` in a block that goes through a table takes the rows that are new, or not as they were the last time:

```json
{"key": "each", "each": {"table": "staff", "only": "changed", "steps": [...]}}
```

- The table needs an `id`. A row counts as changed when a value in one of the table's columns changed.
- A row that failed, wasn't reached or was left out by you comes again. So does one that left the table and came back.
- When every row is as it was, there is nothing to do, and that is not a failure.
- The answers you give the task count as well: with another answer, every row is new.
- After you undo a change, its row doesn't come again until it changes. To do it at once, run the task without `only`.
- A condition on something outside the table isn't looked at again while the row stays the same.
- incentru keeps no values for this, only hashes ([What is kept](#what-is-kept)).

### The result as a table

`result` says which columns the table of what the task did has. **Save** on a run, `--save` and a
[routine](routines.md#save-or-email-what-a-task-did) use it:

```json
"result": {"columns": [
  {"name": "Login", "value": {"item": "login"}},
  {"name": "Entry", "value": {"from": {"step": "make", "value": "dn"}}},
  {"name": "Day", "value": {"text": "{today}"}}
]}
```

The app shows these columns under **Its table**, before you save a task and on its own page.

After your columns come "What happened" and "Why". There is a row for each thing. A value that isn't there is an empty cell,
and several stand next to each other with commas. `of` names the blocks to take, when the task has several. Without
`result`, the columns are those of the table the block goes through, or the name of each thing.

## Someone is joining

One form makes a new colleague's accounts. Fill in their first and last name, and incentru suggests a
login and an email address, written the way your other people's are and used by nobody yet. You can
change both, and the form says at once when one is already in use, and in which system. Only
systems whose connector can make accounts take part, such as your directory (LDAP, Active Directory or
SCIM), a WordPress website or a Mattermost chat.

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
first sign-in. A system that adds the person without letting them sign in shows no password.

**Welcome message.** The finished task has a short text for the new person, with the accounts they can sign
in with and where, and no password. Change it, copy it, or send it through an email connection.

Undoing the task deletes the new accounts, with whatever is in them by then. Some systems, such as
Mattermost, Matrix and ServiceNow, turn the account off instead, and its login stays taken. When you
choose **Undo**, the app lists what it will do in each system before anything happens.

Because only the app and a terminal can show the passwords, a task an AI tool, a routine or a script
starts is handed to the app, which runs it and keeps the passwords for you. If the app doesn't start it
within 10 minutes, `incentru up` makes the accounts and the passwords are lost: set new ones.

## Someone changes team

Choose who changes team, and under **Same access as** a colleague from the new team. In every system where
both have an account, incentru compares their groups: the person leaves the ones the colleague is not in and
joins the ones they lack. The check names every group, and you say OK once for all of them. Undoing the
task puts every group back as it was.

- **Administrator groups are apart.** The ones the person has and the colleague doesn't come off in a
  step of their own, which you can turn off. The colleague's are never given by themselves: the check names
  what is left out, and you tick "Give them administrator rights" for the system to give them too.
- **A system is left out, with the reason,** when one of the two has no account there, when the colleague's
  account is turned off, when incentru does not have the whole list of people and groups, or when more than
  200 groups would come off or be added at once. When only the person has an account, check there yourself
  whether they still need it.
- **The only member.** The check says so when nobody else is in a group the person leaves. Some systems refuse
  to empty a group.
- Only groups change. The person's department, manager and job title stay as they are.

incentru compares the lists it keeps of your systems, which can be some minutes old ([Find people and
things](find.md)). To do it on a later day, choose the day under **When?**. It then makes the changes you
checked.

Only systems whose connector can change groups for this task take part, such as your directory (LDAP, Active
Directory or SCIM).

## Bring someone up to date

Choose who it is about and **Which system is right**. In every other system that has them, incentru changes the
details that differ and adds the person to the groups they are missing from. You see each change first and say OK
once. Undoing the task puts everything back. Usually you start it from the page of the person or thing, which
[shows what differs](find.md#compare-systems).

- **Some changes wait for your tick:** taking the person out of a group, emptying a detail, and groups with
  administrator rights, which stay off even when you name them. **Only these details** limits the task to the ones you name, and then
  leaving a group and emptying a detail are on too.
- **Only what is known is written.** A detail the right system did not tell is never changed in the others. What you said is
  the same in two systems counts: a department goes in under the name the other system has for it.
- **incentru asks the systems again first,** the right one and the ones it changes. A system that can't be asked about one
  person is compared by its list, and the change says so when the list is more than an hour old. When a value has changed
  since you said OK, the OK no longer counts.
- **A system is left out, with the reason,** when nothing differs there, when incentru cannot change it there, or when the
  person has two accounts in it.
- **Something else may write it too.** The check warns when the system gets its details from another by its own sync, and
  when one of your scheduled tasks sets the same detail.

```sh
incentru tasks run recipe:up_to_date --input person=felix.novak@example.org --input right=staff-directory
```

## When a step fails

A task such as **Someone is leaving** or **Someone is joining** runs in several systems. When a step fails in
one of them, the later steps of that system don't run, and the task goes on in the others: files that
can't be handed over in one system don't leave the person's account on in the next. The run counts as
failed, and shows which step failed.

**Someone changes team** goes on in the same system too: when one group can't be left, the person still gets the
groups of the new team.

Steps that wait some days in the other systems still run on their day. Until then the run shows as failed
in the app, with the time the next step runs, and as `waiting` on a server.

## Several people at once

A task that asks for one person, such as **Someone is leaving**, can run for up to 100 people at once: tick
them in [Who has access](access.md#one-task-for-several-people). When something fails for one person, the
task goes on in their other systems and for the others, and the run counts as failed.

### Tables

A task with `"version": 2` can name the tables it works on. A table is read before the first step, whole, and its
columns get names of your choice. The rows come from a file, a query, any action that gives a list, or what another task
did. This task makes the accounts in a staff file that are not in the directory yet:

```json
{
  "version": 2,
  "name": "Accounts for new staff",
  "systems": {"files": {"integration": "files"}, "dir": {"integration": "ldap"}},
  "tables": [
    {"key": "staff", "label": "Staff", "id": "login",
     "columns": [
       {"key": "login", "label": "Login", "name": "User name", "required": true},
       {"key": "name", "label": "Name", "name": "Full name", "required": true},
       {"key": "starts", "label": "First day", "name": "Start", "type": "date"}],
     "from": {"system": "files", "action": "read_table", "list": "rows.values", "input": {"path": {"always": "reports/staff.csv"}}}},
    {"key": "accounts", "label": "Accounts", "id": "uid",
     "columns": [{"key": "uid", "label": "Login"}, {"key": "dn", "label": "Entry"}],
     "from": {"system": "dir", "action": "search", "list": "rows",
              "input": {"filter": {"always": "(objectClass=inetOrgPerson)"}, "attributes": {"always": ["uid"]}}}}
  ],
  "steps": [
    {"key": "both", "list": {"table": "staff", "do": "lookup", "by": "login", "in": {"table": "accounts", "by": "uid"}}},
    {"key": "new", "list": {"step": "both", "list": "items", "do": "filter", "where": [{"field": "match", "is": "empty"}]}},
    {"key": "each", "each": {"step": "new", "list": "items", "steps": [
      {"key": "make", "system": "dir", "action": "add", "input": {
        "dn": {"text": "uid={item.login},ou=people,dc=example,dc=org"},
        "object_class": {"always": ["top", "inetOrgPerson"]},
        "attributes": {"formula": "{'uid': item.login, 'cn': item.name, 'sn': item.name.split(' ')[size(item.name.split(' ')) - 1]}"}}}
    ]}}
  ]
}
```

- **`columns`**: `key` is what the steps call the column, and `name` what it is called in the source, or its path with
  dots; without `name` it is the key. `type` is `text`, `number`, `yes_no`, `date` or `list`. A row with nothing in a `required`
  column can't be done.
- **A `list` column** holds several values: `ana; ion, mei` in a cell, one on each line, or a list as a system gives it. A
  detail that takes several values takes the whole column. To do steps for each value, put a block in the block:
  `{"step": "groups", "list": "item.members"}`, where each value is `{item.value}`.
- **`id`** is the column that names a row. When two rows have the same one, neither is done.
- **`from`** is where the rows are read: a `system`, an `action` that only reads, its `input`, and the `list` the rows are
  in. Use `rows.values` for a spreadsheet and `rows` for an SQL query. Every page is read. In place of an action,
  `"result": {"task": "own:other", "ended": ["failed"]}` takes the things another task went through the last time it
  ran, by how they ended. Its columns are the fields of those things, and `ended`.
- **Without `from`** you give the rows when you run the task: `incentru tasks run own:new-staff --rows staff.csv`.
  In the app, the task's form [asks for them](#give-a-task-its-rows).
  A column whose name says it holds email addresses, such as `email`, can name a person in every system.
- **To read a table from a system** without writing JSON, open the task in the app, choose **Change this task**, and under **Where its
  rows come from** choose the system, what to read and which column is which.
- **In the steps**, `table` stands where `step` and `list` would: in `each`, in `list`, in the `in` of a `lookup` and in
  both sides of a `compare`.

A task has at most 6 tables, each with at most 40 columns, 50,000 rows and 50 MB.

**Nothing is done with half a table.** The task stops before anything changes when a column is missing, when the source
gives no rows (`"may_be_empty": true` allows that), or when it can't be read to its end. A row with a value that can't be
read, such as a word in a column of numbers, shows under "Can't be done" with its number in the file, and the others go
on.

Some systems, such as directories, leave a field out when it has no value. When no row has it, incentru can't tell that
from a wrong name, and the column is empty. Mark it `required` if a row can't do without it.

On a server:

```sh
incentru tasks run own:new-staff --first 1
incentru tasks run own:new-staff --save result.xlsx
incentru tasks run own:new-staff --only-failed
```

`--first 1` tries the task with the first row. `--only ana.pop` takes the row whose `id` is that. `--only-failed` takes the rows that did not work the last time. `--save`
writes what happened to each row, also when the task only looks things up. `--rows staff=staff.csv` gives a table its rows from a file, also in place of the source
in the task, and `--column "User=login"` says which column of the file is which column of the table.

## Do it for a list

A task that changes something can run once for every row of a spreadsheet, such as new stock for 50 products
or accounts for 20 new people. Open the task and choose **Do it for a list**. A job your AI tool wrote can too,
before you save it.

1. **Choose the rows.** An Excel or CSV file, or rows you paste, with the names of the columns in the
   first row. A list has at most 1,000 rows and 10 MB. When the file has several sheets, you pick one.
2. **Say which column is what.** incentru guesses from the names of the columns and shows the first values of
   each. An input without a column can be the same for every row. What you choose is remembered for the next
   file with the same columns. People and things are found by what the column says: an email address or a login,
   or the name or number of a product, an order or a page. A column with both the first and the last name works
   too.
3. **Check every row.** Nothing changes yet. incentru looks up each row in the system and shows what is there now
   and what it becomes. Rows that can't run come first, each with its number in the spreadsheet and the reason:
   a product that isn't there, a name that fits two people, something that isn't a number, the same row twice, a
   login already in use. When a task looks a person or thing up first and finds nothing, the row says who or what is
   missing. Correct them and choose the file again, or go on without them: they never run. You can
   also leave out rows that are ready.
4. **Do it.** You say yes once, for all the rows. They run one after the other, and you can stop at any time: the
   row in hand is finished first. A row that fails doesn't stop the others, unless the first five all fail.

**Save the result** gives you the same table with what happened to each row. The passwords incentru makes for new
accounts are only in that file: it doesn't keep them, so save the result before you close the app. **Undo** takes
back every row that can be undone, or only one, for 30 days.

When a system asks incentru to slow down, the list waits and goes on. One list is worked on at a time.

A list isn't offered for reports, for a task that asks for nothing, or for one with a step that always waits some
days. An optional step that waits is left out. A list runs at once: it can't be planned for later or
be a routine, and a row whose first day is still to come doesn't run. AI tools can't start one.

On a server:

```sh
incentru tasks run recipe:someone_joining --rows people.xlsx --save result.xlsx
incentru tasks run task:shop:restock --rows stock.csv --column "New stock=quantity"
incentru tasks undo <list>
```

`--column "Name=input"` says which input a column fills in (`Name=` leaves the column out), `--input` gives a value that
is the same for every row, and `--save` writes the result.

## Undoing

Each step that can be undone can be undone for 30 days: one step, or all of them, newest first. In
the app, open the run and choose Undo. On a server, use `incentru tasks undo`. A step that
cannot be taken back, such as a sent message, says so in the preview. A step that found the
system already as asked, such as someone already in a group, changed nothing and has nothing to
undo: undoing the run leaves it as it was.

## Running later

You can choose a time for a run, and some steps wait some days before they run, for example a check
a day after the change. The app shows when the next step runs. Scheduled runs and waiting steps run while the desktop app (the app) or
`incentru up` is running. A run missed because the computer was off runs once when it is back, and is
marked as late. A task that asks for a password runs at once and cannot be scheduled.

If incentru stops while a change is running, that step is marked as stopped, with "check it in" and
the system's name. It is never run again by itself, because incentru cannot tell whether the change
was made.

## What is kept

Runs are kept on this computer, encrypted with the same key that protects your systems' passwords,
for 30 days. Passwords typed for a task, and the first passwords incentru makes, are never written down. Of a [list](#do-it-for-a-list)
incentru keeps each row's number, name and what happened, and for each row that ran the same as for any other run, not the
spreadsheet. The spreadsheet stays in memory for a day, so
that the result can be saved, or until incentru stops. The [tables](#tables) of a task are kept encrypted until its run
is over, or for a day when it doesn't run.

The answers of a [model](#ask-a-model) are kept encrypted for 48 hours, so that the same question about the same values isn't asked again,
and what you said yes to is what is done. An answer used again still counts for the limit.

To say what is usual, incentru keeps how many things the last 60 runs of a task changed. For
[only what is new or changed](#only-what-is-new-or-changed), it keeps hashes of the rows that are done, no values. Both are
encrypted, and deleted when the task hasn't run for 400 days.

What a [comparison with a script](#try-it-beside-the-script) read is kept encrypted for 7 days, with the script's file and what
you gave the task. `incentru tasks beside delete <task>` deletes it sooner, and so does deleting the task in the app. How the comparisons ended is kept: the times and
the counts, no values.

## Locks and the activity record

Each step goes through the same path as a call from an AI tool: your [locks](locks.md) apply (with
the read-only lock on, a step that changes something is blocked), and every step is in the
[activity record](client.md#checking-the-records) with the task, run and step it belongs to.

With an organisation's [rules about who may do what](rules.md), you get only the tasks whose steps you may use. When a change
needs somebody else's OK, the task waits for it before it starts, and its page says for whom. The rules are checked again
when it starts, so a task planned for later doesn't run once you may no longer do what is in it.

## AI tools

AI tools get three tools: `tasks` to see what can run, `run_task` to run one, and `task_result` to
read the result. `run_task` takes `systems`, to run a task on only some of its systems. A task that
changes something waits for your approval in the app, under the same rules as any other change. One
approval lists the change of every step. See [AI tools](ai-tools.md#tasks).

### Jobs an AI tool writes

An AI tool can also write a job as steps, in the same format as your own tasks, and have incentru run it in
one call. That is for a job no task does, above all one that goes through a list or comes back every week. A job can
have [tables](#tables), read from your systems. When the
rows of a table are yours to give, an AI tool can run the task over a [file you gave it](files.md#run-a-task-over-a-file),
with placeholders for what is hidden from it. Without a file it can only try the task with up to 20 rows it makes up, which
checks and never changes anything.

- **A job that changes something always waits for you**, also when you turned approvals off. The approval
  shows the whole job in words, then every change it makes now. A job that only reads runs at once.
  If everything already is as the job would make it, the job also runs at once. If a step turns out to
  need a change after all, incentru doesn't make it: you get what the job read up to there, and a message
  to run the job again. A step whose result a later step needs counts as a change, even if it changes
  nothing.
- **You can keep it.** Under **Written by your AI tool** on the Tasks page, **Save** opens the job in the
  editor, and then it is a task of your own: run it, change it or make it a routine, without the AI tool and
  without using AI. **No thanks** takes it off the list. A job you don't save is deleted after 30 days, and
  incentru keeps the latest 100.
- **It can ask you for something each time**, such as a person and their new role. When you hand the AI tool an
  old script that goes through a file, it writes the job for one row, and you give the job the file, CSV or
  Excel, with [**Do it for a list**](#do-it-for-a-list): all rows are checked first, then it runs once for
  each. The AI tool can hand over such a job without trying it on real values.
- **Some jobs only you can run**: those that pick things by a detail hidden from the AI tool, such as a name,
  or look a hidden detail up in a list the AI tool can read.
  What such a job finds would tell the AI tool what is behind the placeholder. It gets a link
  to give you, and nothing is read until you run the job. See
  [Jobs that pick by a hidden value](security-model.md#jobs-that-pick-by-a-hidden-value).

![An approval for "Someone is leaving", listing each step's change](images/approval-task.png)

## Jobs your AI tool repeats

When your AI tools did the same job at least three times in the last 30 days, on two different days
or more, and a task does all of it, the Tasks page offers to do it without AI:

- **Open the task** opens it as usual: you fill it in, see every change and approve it.
- **Set up a routine** is offered instead when nothing is changed, nothing has to be filled in and the
  job was done every day, every working day or every week. The routine opens filled in, and is off
  until you turn it on.
- **No thanks** removes the offer, and it does not come back.

When no task does the job, and it had 2 to 12 different steps, the Tasks page offers to make one:

- **Make a task** opens the editor with those steps. incentru didn't keep what they were given, so you fill in
  the details.
- **Copy the request for your AI tool** copies a text that asks it to write the job with all its details,
  for you to save.
- When your AI tool [wrote the job](#jobs-an-ai-tool-writes) and sent the same one each time, **See and save
  the task** opens it complete.

There is one offer at a time. One you don't answer goes away after a week, and the next one comes a
week after that at the earliest.

To notice this, incentru keeps the names of the connections and actions AI tools used in the last 35
days, on this computer only. It never keeps what an action was given or what it answered.

## On servers

```sh
incentru tasks list                              # the tasks you can run here
incentru tasks list --actions --system shop      # every single action of one system
incentru tasks show recipe:someone_leaving       # its inputs and steps
incentru tasks run recipe:someone_leaving --input person=mei.chen@example.org
incentru tasks run report --at 2026-05-31T18:00:00+02:00
incentru tasks run every:website:up --client "Example Org"  # only on a client's systems
incentru tasks run recipe:someone_joining --rows people.xlsx --save result.xlsx   # once for every row
incentru tasks runs                              # recent and scheduled runs
incentru tasks undo <run> [--step <id>]
incentru tasks cancel <run>
incentru tasks file recipe:announcement          # the file of a ready-made task, or of your own
incentru tasks check friday.json                 # is this task's file right?
incentru tasks written                           # the jobs AI tools wrote
incentru tasks save <written task> [--name <name>]   # keep one as your own task
```

`run` shows the changes and asks before it runs; `--yes` skips the question, `--step <id>=off` turns
an optional step off (`--step @<key>=off` a whole step of a task you made), and `--json` prints the run as JSON. A person is given by email or login,
and a thing, such as a device or an order, by its name, tag, number or id. The task does not go on when that names nothing, or
more than one thing. Nor does it, even with `--yes`, when the check found a problem or its steps need a
system's list of people that was never read: `incentru index refresh` reads the lists.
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
