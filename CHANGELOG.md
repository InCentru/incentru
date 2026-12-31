# Changelog

Notable changes to `incentru`, newest first. Releases are tagged `vX.Y.Z`.

## Unreleased

- **See what each AI session did, step by step.** Activity, By AI tools, has one row for each session and day: what it was for, in the
  AI's own words, and what came of it. The session opens on its steps: what the AI tool looked up and how many it found, what was
  refused and why, what it asked to change, who said yes, what changed and what was taken back. The steps hold no real details
  and stay on your computer for a year. "Keep the real details of AI sessions for" now sets only how long the details are kept;
  **In detail** shows them. The activity log and its export name the session of each entry. See
  [Session records](docs/client.md#session-records).
- **Install on Arch Linux with pacman.** The [package](docs/install.md) includes the app and the service.
  The release page lists the download and install command for each system.
- **See what is running on a server.** `incentru status` shows who asked, how far a read has got,
  the current step of a task and what is due next. The [Client API](docs/client.md#work-in-progress)
  can wait for progress and stop a read, search or connection test.
- **Connect an AI tool to a server.** Turn on [an address for AI tools](docs/servers.md#an-address-for-ai-tools)
  with `incentru settings ai-address --url https://incentru.example.org/mcp`. Sign in with a paired app
  or through InCentru Cloud. Each person gets their own tools, approvals and private session values.
  `incentru doctor` checks the address from the server.
- **Commands with `sudo` work wherever incentru is installed.** When incentru is in your own folder, it shows how to install
  it for the whole machine first, and `incentru server install` no longer starts a service from a program in a person's folder.
  See [Servers](docs/servers.md).
- **The app says what incentru is doing, on every page.** A line at the foot of the menu names what runs and how far it
  is, such as “Reading Staff directory, 11,366 people so far”. It opens a pane with what runs now, what just ended and
  what comes next, and a button to stop what can be stopped without harm.
- **No more unexplained waiting.** Where a page or a button makes you wait, it says what for and in which system.
  When a system refuses or does not answer, you read what to do, and the technical text is under **Details**.
- **A task can run on every system that can do the job.** In a task's file, a step with `every` and a word, such as `announcement`,
  runs in each of your systems that has a task for it, also in one you connect later. The file can also explain a question
  (`help`) and suggest routines (`when`), which the app shows when you open the file. None of them runs by itself. See
  [Every system that can](docs/tasks.md#every-system-that-can).
- **A node can run a step with `every`** on each selected connection whose integration has a task for that word.
  The check shows what would change on each system. See [Task files on a node](docs/cloud.md#task-files-on-a-node).
- **Write a message once and let a task send it.** A task's file can hold `messages`: a subject and a text in up to six
  languages, also as a formatted mail, with the fields of the list in it. A field is always text in the mail, never code.
  `incentru tasks messages` shows a message with one of your records, sends it to you alone as a test, keeps its earlier
  versions, and keeps messages until you say they can go. A message that would show a password is refused unless you allow it
  for that message, and a task you share leaves the names and addresses in its messages out.
- **A task can ask a model.** In a task's file, a step with `ask_model` puts a question about your values to a language model you connected, on this
  computer or elsewhere: which of these is it, what are these details, or write a draft. The check shows each answer before anything
  changes, and what the model isn't sure about is left alone. A model elsewhere gets stand-ins for the values you haven't let it see.
  A task has a limit on its questions, and a routine goes by the answers alone only when you say so, with a limit on
  what it changes. `incentru tasks answers`, or **See its answer** in the app, shows the
  answers for a few real things. See [Ask a model](docs/tasks.md#ask-a-model).
- **A task can look at your watches.** In a task's file, a step with `watch`, such as `["site_down"]`, gives the list of what is wrong
  now, for later steps and the result. "Morning check" and the other ready-made routines that only check are now such files, which you
  can read and copy. Those you turned on go on as before. See
  [Look at what your watches find](docs/tasks.md#look-at-what-your-watches-find).
- **See where a task gets each detail.** When you open a task file in the app, a step that uses a field from
  each row names the field. For a row from a comparison, it also says which list the field comes from.
- **Read and copy a ready-made task in the app.** Choose **How it works** to see each system's steps and **Make it mine**
  to edit a copy. Nothing is saved until you choose **Save**. You can turn on a routine your task suggests from its page.
- **See the file of a ready-made task.** `incentru tasks file recipe:announcement` prints it, to read or to start your own task from.
  It prints the files of your own tasks too.
- **Connectors can name what their tasks are for in words of their own** (language 28). Tasks of different systems with the same word
  are shown as one, and a watch can have a topic of its own. See [Words](docs/connector-contract.md#words).
- **Ready-made routines that fit your systems come first.** The app shows those you can use, starting with those already on,
  then those covering the most systems. In a routine's email field you see the addresses you gave it.
- **"When someone leaves" prepares the task again.** The routine noticed the person but did not find their accounts, so nothing
  waited for your OK.
- **"Big orders to Slack" is now called "Post big orders to a channel"**, because it posts to any messaging connection. The app
  shows one you turned on by its new name too, unless you had renamed it, and shows what you filled in on its page.
- **A step that runs "Someone changes team" refuses the person as their own colleague**, as the task itself does.
- **Offer an action or a task to everybody.** "Offer it to everybody", on an action you added or a task you made, shows all that
  would leave your computer, with names, addresses and other details already taken out. Then it opens GitHub with the change
  filled in, or saves a file. incentru sends nothing itself. An action comes with a test made from what a run looked like, with
  invented values. See [Share what you built](docs/guides/share-what-you-built.md).
- **Adding a system takes one sign-in button.** The form for WordPress, WooCommerce and others that sign in through their own page
  had two with the same words. The one that is left signs in, checks the system and adds it. If you chose to make the password
  yourself, **or use the sign-in button** brings the button back.
- **A search that finds nothing says when the marketplace couldn't be read**, at first start and in **Add a system**, with **Try
  again**. **Add a system** shows what comes with incentru at once, without waiting for the marketplace.
- **Let your AI tool work with a list without reading all of it.** Drop a spreadsheet or another list on the app, or use
  `incentru files add`. Your AI tool can then look rows up in it, count them, compare a column with one of your systems and save the
  rows it picked as a new file. It gets short answers with placeholders for people's details, and incentru removes the copy after
  24 hours. See [Files you give your AI tool](docs/files.md).
- **Have your AI tool run a task over a file you gave it.** It names the file, the rows and the columns, and incentru fills in the
  values on your computer. Hidden values go only to systems you allowed with `incentru files allow`, and changes wait for your
  approval as always. See [Run a task over a file](docs/files.md#run-a-task-over-a-file).
- **The first row of a spreadsheet without headings is kept from your AI tool.** The spreadsheet, file storage and mailbox
  connectors took it for the names of the columns, which are never hidden. A first row with an email address, a phone number or an
  account number is now a row like the others, and the columns are called "Column A", "Column B" and so on. A task that used the
  old names of such columns needs the new ones. incentru can't recognise a list of names only: name it in the new setting
  **Spreadsheets without column headings**. See [Column names](docs/spreadsheets.md#column-names).
- **A task with a table as its result can be saved to a file.** Saving it failed before.
- **A task that works in one system offers only the people of that system.** It says so when the person you look for has no account
  there. When nothing would change, the check says so once, with the reason. A change incentru can undo by itself says "can be
  taken back", and no longer names an action to run.
- **The app no longer opens to nothing.** The file `incentru-tray` from the releases page is only InCentru's window. Opened alone,
  it now opens the InCentru you have installed, or says that the rest is missing and where to get it. It no longer takes the installed
  app's place in the applications menu. When incentru does not start or answer, the window says why, with **Try again** and
  **Show the log**.
- **`incentru update` in a terminal updates the app too**, and an open app starts again with the new version. An app from a package
  stays with its package, and the command says so. When the app is older than the incentru it runs, **Updates** in Settings offers
  the update.
- **An older AppImage no longer puts an older app in place of a newer one.** After it installed InCentru, a notification says so, and
  that you can delete the file you downloaded.
- **A result with tables under it no longer says "Nothing found."** above them, such as the people a directory search found.
- **The local model reads every field of a connection with more than 200.** It was asked about the first 200 only, and the others
  counted as read. It now gets them all, up to 200 at a time, also on a connection you already have.
- **See what your AI gets on one of your people.** "See it on one of your records", in Settings under What your AI may see, reads
  one small page of people, where it asked for up to 1,000 entries and failed on a large directory. Switch between **On this
  computer** and **Your AI**, and press **Somebody else** for the next person. A system without people shows one of its records. When
  the system does not answer, refuses the sign-in or is empty, the page says so in plain words, with what to do. The page also
  shows a change of level at once, where it took seconds.
- **Photos, certificates and other files in a record are never sent to an AI**, not even with "Show everything". The AI gets a
  placeholder, with which it can still copy the photo to another account.
- **The task check catches a mix-up between the two lists of a comparison.** For rows only one list has, it points to
  `item.dn` instead of `item.second.dn`. For rows that differ, it warns when a step gives a system the value it already has,
  and names the field on the other side.
- **The preview of a comparison names the rows of a table by its id column** when a row has no name, login or email address. Several
  rows could all be called "Sales". The examples beside a formula do the same for a row where the fields it uses are empty.
- **See what differs between two lists while you make the task.** In the editor, **Preview comparison** under a step that compares
  two lists shows the rows only in one, those that differ and those set apart, before you say what to do with them. Rows you paste
  for it are not saved. What is the same in both can have steps too, and a missing limit is said beside the steps that need it. See
  [Making your own](docs/tasks.md#making-your-own).
- **Compare two lists for one person or everyone.** Choose **Only for one** and enter a login or the value the lists
  match on. The app shows the counts and lists in the run and when you open a change for approval.
  [Try it on Example Org](examples/scripts/#compare-two-lists) with group members, Sales accounts or a read-only report.
- **The check of a task says right that all its changes can be undone** when one of its lists has nothing to do. It said that some
  could not.
- **An AI tool's trial of a task no longer ends its connection to incentru** when a value of the list does not fit the step it is for.
  The answer now says which things can't be done.
- **A block inside a block can go through a list made from a table.** Each thing of the outer block failed its check with "The task
  changed since it was planned."
- **Find understands plain words.** "contractors in finance", "who is in Staff", "disabled accounts", "group of ana popescu" and
  "set a new password for nora" now find the people, groups and tasks they mean, in English and in Romanian. The words come from
  your own systems, and no AI is involved. The best match comes first: an exact name, then a group that starts so, then the people
  who signed in last. When nothing fits, you get the closest names. An AI tool's `find` understands the same and still
  gets placeholders. See [Find in the app](docs/find.md#find-in-the-app).
- **Find is one page that shows what it understood.** The box in the menu and Ctrl K open the same page, and Escape goes back to where
  you were. Before you type, it shows what is in each system and what is worth a look. While you type, it shows how it read your
  words, what would narrow the list, and the chosen person beside it with what can be done for them. Tick several people to do
  something for all of them, or to copy them without names. When nobody is found, it says how old the lists are and asks the
  systems. See [Find in the app](docs/find.md#find-in-the-app).
- **Find answers at once while the lists are read again**, also with tens of thousands of people. After each list was read, the next
  search could take seconds.
- **A person's page has a main button only when a task fits how their accounts are now.** "Unlock an account" stood first for
  everybody. People who only share a name, each with an account in the same system, are no longer offered as "Maybe the same person".
- **Several AI sessions no longer each keep a large directory in memory.** While the app or `incentru up` runs, their searches
  share its copy, and each session still finds only what it may read. A session that needs a copy of its own, as without the
  app or to compare what systems say of one person, lets it go after a minute.
- **Ask the systems themselves for somebody their lists don't have yet.** In Find, and through the [Client API](docs/client.md#asking-the-systems-for-a-name),
  every system that can look for a name is asked at once, with 8 seconds each, and says what it found and how long that took. Whoever is found
  is in Find from then on, marked as new. Directories, SCIM systems and mailboxes can be asked. An integration says how in `find`
  (language 29), see [Index](docs/connector-language.md#index).
- **See where one person or thing differs between systems.** The page of anyone who is in more than one system starts with
  what is not the same there: "Department: Sales in staff-directory, Marketing in office-suite", or a group they are missing from.
  A detail incentru could not read is "not known", never "missing". You can say that two details, values or things are the same.
  `incentru index compare` shows it in a terminal, and an AI tool gets it from `find` with `compare`, with placeholders. After the
  update, incentru reads the lists of every system in full once. See [Compare systems](docs/find.md#compare-systems).
- **Bring one person or thing up to date with one yes.** Under what differs, choose **Bring it up to date**, say which system is
  right and tick what to change: incentru corrects the details and adds the groups they are missing from in the other systems, and can
  undo it. Leaving a group, emptying a detail and administrator rights wait for your tick. It works in a terminal and for AI tools too,
  as the task `recipe:up_to_date`. See [Bring someone up to date](docs/tasks.md#bring-someone-up-to-date).
- **A warning when a scheduled task would undo your change.** The page and the approval name the task that sets the same detail and
  when it runs next, whoever asks for the change. They also say when a system gets the detail from another by its own sync.
- **Example Org has an office suite**, reached over SCIM, where one person's department and groups are out of date.
- **SCIM systems can change someone's job title and department** (`update_details`), with undo.
- **SCIM systems show people's job title and department**, and directories and SCIM systems say when somebody was last changed.
- **Integrations can say which details are the same in other systems** (language 30), how each one is changed (`set`), what names a
  thing everywhere (`key`) and when a system copies them from another (`synced_from`). See [Index](docs/connector-language.md#index).
- **An integration can have as many test fixtures as it needs.** They no longer count towards its 200 files: they still run before it is
  released or installed from a folder, but are neither in the download nor installed. An older incentru can install these releases too.
- **See and set who is in a directory's group, in one step.** On Active Directory, OpenLDAP, 389 Directory Server and
  FreeIPA alike, incentru lists who is in a group, also through the groups inside it, and which groups somebody is in. It can
  make a list of up to 10,000 people the only members, or add some and take out others: you see who joins and who leaves
  before you approve, and can undo it. A login, an email address or a name is enough. See
  [Who is in a group](docs/tasks.md#who-is-in-a-group-of-a-directory).
- **Make, rename and delete groups and folders in a directory, with undo.** On Active Directory, OpenLDAP, 389 Directory Server and
  FreeIPA alike, incentru makes a group like the others with its members, sets its description and deletes it, and makes, renames
  and deletes folders (organizational units). Groups keep their members when a folder gets a new name. It also lists the accounts
  nobody uses, the passwords that end soon and the locked accounts, and restores what was deleted from Active Directory.
  **Find accounts nobody uses** and **See who is in a group** now run without an AI tool, and there are new tasks to set who is
  in a group and to see passwords that end soon and locked accounts.
- **Undo "Add an entry" and "Modify an entry" in a directory.** A task that makes or changes groups from a list can be taken back
  as a whole, for one outcome or for one row: undo deletes the entries it made and puts the old values back on the others. When
  an entry has changed since, incentru leaves it alone and names the fields that differ. Passwords can't be put back. See
  [Conditions, formulas and several steps for each thing](docs/tasks.md#conditions-formulas-and-several-steps-for-each-thing).
- **In Romanian, a step that goes through a list is no longer named in English** in the line that says how much it changes, such as on
  **Waiting for you** and in the email with a routine's result.
- **An organisation can collect the records of AI sessions, and the people it covers always see it.** It is off until an administrator
  signs a setting for some groups that says why, who can look and for how long. The app then says so on every page, and the AI tool is
  asked to say it before anything else. The records leave encrypted for the organisation, with placeholders instead of names, and
  only for sessions that began after the setting arrived. Each session shows exactly what was sent. The names can be opened only
  with a reason, and you see who did, when and why. See
  [When an organisation collects AI session records](docs/oversight.md).

## 0.5.0 — 2026-12-30

incentru can now take the place of many old scripts. Show it a script, and your AI tool writes a task from it, which you
check first, run when you like and can undo. The app has a new look too. It opens on your tasks, and all that needs you stands in
one list.

- **Replace a script.** The app finds the systems a script works with and takes the sign-ins out of it before an AI tool gets
  it. Then try the task beside the script until the two agree.
- **Tasks do more.** A task can go through a whole list, compare two lists, work things out, and stop before it changes too
  much. Change one by choosing its parts, or say in words what it should do differently.
- **Waiting for you** has every change that needs your yes in one list, with each value now and after.
- **Find or do** (Ctrl K) is on every page: the people and things of all your systems, your tasks and your settings in one box.
- **The first start ends with an answer.** Give it an address, the name of a system or a script, and it looks at once and says
  what it found.
- **Your AI tool sees less from the start.** New installations begin with **Hide everything**: it gets field names, counts
  and placeholders. incentru suggests the plain fields that help it do its work, and you choose.
- **Something missing?** Add an action an integration lacks, by yourself or with your AI tool.
- **Update everything** brings all your integrations up to date with one button.
- **Entra ID and Google Workspace do much more**, from bringing back deleted people to setting exactly who is in a group.

Updating from 0.4.4 keeps everything you set up. Four things work differently:

- The app opens on **Tasks**. **Home** is gone: what it showed is in Tasks, Waiting for you and Systems.
- **A server enrolled in an organisation starts sending the names of its local systems to that organisation.** To stop it, run
  `sudo incentru settings organisation-systems off` on the server. A personal computer shares them only when you turn it on.
- A routine that can turn off or remove things asks you each time, until you say in it when it would be too much.
- When incentru brings a newer version of an integration than the one you installed, it uses the newer one. If you asked for a
  version by its number, ask for it once more.

### Everything that changed

#### Replacing scripts

- **Start from a script** in Tasks, or drop the file anywhere in the window. The script stands with its line numbers beside
  what becomes of it: the systems it works with, also when it keeps an address in a variable, and what was hidden in it. Hand
  the copy to any AI tool. Review the steps, the questions and anything left out before you save the task.
  [Try it on Example Org](docs/guides/replace-a-script.md).
- **Try a task beside the script it replaces.** `incentru tasks beside` shows whether the two do the same, before the task takes
  over. It only reads. In the app it is **Try it beside the script**, on the page of a task that was made from a script.
  - Give it the file the script wrote, or let it look before and after the script runs.
  - **Compare every night** reads before and after a scheduled script while the computer and incentru are on. Set the
    start time and duration in the app or with `incentru tasks beside nightly <task> --at 01:00 --minutes 20`.
    Missed nights and uncertain results leave the count of agreements in a row alone.
  - It lists what is the same, different, only the script's and only the task's, and says what the differences have in
    common, such as "The script cuts at 20 letters."
  - Your AI tool can read the differences, with a placeholder for every value, and correct the task.
    `incentru tasks save <written task> --over <task>` puts the corrected one in its place, and so does **Save over** in the app.
  - Say which differences are fine, and see how many times in a row the two agreed. **Let the task take over** then turns on
    a routine for the task.
  - What it read is kept encrypted for 7 days, or until you delete it. See
    [Try it beside the script](docs/tasks.md#try-it-beside-the-script).
- **A guide to replacing an old script.** [Replace a script](docs/guides/replace-a-script.md) goes from a script to a
  task you check first, can undo and can run every morning. The [example scripts](examples/scripts/) show other everyday
  jobs, with the task for each one incentru can do, such as keeping the directory
  in step with a staff table in a database.
- **An AI tool can turn a script that reads a file into a task.** It is told how a job asks for something each time it
  runs, and that you can give a job a file, with a run for each row. A job sent without what it asks for is kept, with a
  link for you, instead of being refused. There, **Do it for a list** takes the file, also before you save the job.

#### Tasks

- **Tasks are one table.** Each task shows the script it took over from, when it runs, its last 14 runs as small bars and how the
  last one ended. What waits for you is on top. Choose a task to see its steps, when it stops by itself and where it runs beside the table. The arrow keys,
  Enter and Escape work too.
  The tasks that your systems bring are listed under the table while it is short.
- **Check a task and do it from the list.** **Check now** shows what would change, also for a routine. The next button makes exactly
  those changes, step by step, and **Take back** undoes them where that is possible.
- **See where a task is.** While a task runs, or is undone, its page shows each change in order: what is done, what is running and
  what comes next.
- **The page of a run** says what changed by kind, with problems first. Each thing opens to its values before and after.
- **Change a task by choosing its parts.** Its steps read as sentences, and each underlined part opens beside them: a system, an
  action, a field, a list, a value. Conditions, steps for each thing in a list, and what to do with each outcome of comparing two
  lists are there too. A value can be put together from pieces, with examples from your own list. Add, move and take out steps with
  the mouse or the keyboard, and undo. What can't run is said beside its part before you save. See
  [Making your own](docs/tasks.md#making-your-own).
  A new task is named after its first step until you give it a name, and says what is still missing once you leave that part.
- **Say in words what a task should do differently.** Your AI tool gets the task without the people in it and sends it back changed.
  You see everything it changed before you keep it, and nothing runs until you do.
- **A task's file can work things out.** With `"version": 2` in the file, a task can do what short scripts do:
  - a step can run only when a condition holds, such as when a search found nobody, so one task makes what is missing
    and changes what is there;
  - a detail can be a text with values in it, such as `Hello {steps.find.name}`, or a formula, such as
    `plain(lower(ask.first + '.' + ask.last))`. A value put into an LDAP filter or a name in a directory is escaped;
  - a step can work on the list an earlier one gave: choose, sort, keep some fields, remove duplicates, group, count and
    add up, or look things up in another list;
  - a step can go through a list, up to 10,000 long, and run several steps for each thing in it, such as find the group,
    make it when it is missing and add its members.

  A task that goes through a list checks everything first and shows how many will be made, will change, are already so or
  can't be done. A thing that fails does not stop the others. You can stop the run and go on within 24 hours
  (`incentru tasks stop` and `go-on`), it goes on by itself after a restart, and it never repeats a change it is not sure
  of. `incentru tasks undo` takes back all of it, only what was made, changed or failed (`--outcome`), or one thing
  (`--thing`). An AI tool can run such a task once you approve the whole list. The app shows the
  list with a search, and saves it as a spreadsheet.

  Files without `version` work as before. When you open a version 2 file, the app shows each condition, text and formula,
  and **Try it on the first one** shows what they make, before you add the task. It only reads.
- **A task can take its rows from a table.** A task with `"version": 2` in its file can name the
  [tables](docs/tasks.md#tables) it works on, each up to 50,000 rows: a spreadsheet in your file storage, an SQL query,
  any action that gives a list, or what another task did the last time. You say once which column is what.
  - The whole table is read before anything changes. When a column is missing, the table is empty or it can't be read to
    its end, the task stops and says why.
  - A row with a value that can't be read shows under "Can't be done" with its number in the file. So do two rows for the
    same person or thing.
  - `incentru tasks run` takes a file for a table (`--rows staff=staff.csv`), tries the task with the first row
    (`--first 1`), runs only what did not work the last time (`--only-failed`) and saves what happened to each row
    (`--save`).
  - A column can hold several values, such as the members of a group in one cell (`"type": "list"`).
  - Where the table is read can be chosen in the app: the system, what to read and which column is which.
  - Rows without a name, a login or an email address are named by the table's id column.
- **Give a task its rows in the app.** A task that works through a table asks for it: choose a file or paste rows, and say which column
  is which when the names differ. Try it with one row, then do the rest, or take only what didn't work last time. See
  [Give a task its rows](docs/tasks.md#give-a-task-its-rows).
- **A task can compare two lists**, such as the staff in a spreadsheet and the accounts in a directory. One step says who is only
  in the first, who is only in the second, and whose details differ. The task can only tell you, or act on each of these
  lists. See [Compare two lists](docs/tasks.md#compare-two-lists).
  - When your AI tool compares rows by a hidden field, a formula can add only the same fixed text in the same place
    on both sides. This keeps the number of matches from confirming a guess.
  - A row with nothing to compare by, or whose value is there twice, is set apart and never acted on.
  - A task that turns off or removes what it found needs a `stop_if`, and stops when a list is empty or was cut short.
  - When an AI tool runs the task, a hidden value matches only another hidden one. Rows that could belong together are set
    apart, so the result never tells whether a guess at a hidden name was right.
- **A task stops before it changes too much.** `stop_if` in a task's file says how many things, or how large a part of the
  list, it may make, change, turn off or remove. When more would change, nothing happens until you say yes. See
  [Stop when too much would change](docs/tasks.md#stop-when-too-much-would-change).
  - A task that can turn off or remove things needs such a rule to run on a schedule. Saving the routine suggests one. A
    routine you already have without a rule asks each time.
  - `incentru tasks run --yes` doesn't go over a rule. Add `--over-brake` for that.
  - A routine whose list came out empty fails and says so, and changes nothing.
  - When a routine stopped and a newer run of the same task went through, the stopped one no longer waits for your OK.
  - The page of a run that stopped compares it with the last 30 and lists each thing it would change. Read the list again,
    leave it, change the limit, or make all the changes.
- **Choose what a task takes.** The check in the app has a tick for each thing, to leave some out. When a task would change more than
  it may, leave some out until it fits, or choose **Do it anyway**.
- **A task can take only the rows that are new or changed** since it last ran, with `"only": "changed"`. What failed comes
  again.
- **A task goes through all of a long list.** When a list comes in parts, a version 2 task that goes through it reads
  every part. When the rest can't be read, a task that changes something stops before it does.
- **A routine can save or email what its task did**, as a CSV or Excel file with a row for each thing. Values AI tools don't
  get are replaced by stand-ins, unless you choose to send them as they are.
  - A task can name the [columns of its result](docs/tasks.md#the-result-as-a-table).
  - `incentru tasks run --save` also saves the result of a task that only looks things up.
  - An email address from a column of the rows you give, such as `Email`, can be looked up in every system.
- **Run a task for only one of its list**: `incentru tasks run <task> --only <value>`.
- **A list says who was not found.** When you do a job for a list, a row whose person or thing is not in the system says so,
  instead of "already so". A row that no condition fits says that.
- **A job finds a thing by its name.** A job your AI tool wrote can ask for a channel, a device or another thing, and you give its
  name, number or id, as in the ready-made tasks. It stops when nothing has that name, or when several things do.
  A number that is not in the list yet, such as a new order's, goes to the system as you gave it.
- **A required question of a job is always asked.** When the action had a default of its own, a run without an answer used
  that default. For a search it could mean everything, and the next step then changed everything it found.
- **A task with steps for each thing in a list can be saved to a file** to give to somebody else.
- **A directory's everyday facts, by name.** Search entries can give an account's last sign-in, whether it is turned off
  or locked, when its password was changed and whether it must be, its end date and when it was made. They are the same
  on Active Directory, OpenLDAP, 389 Directory Server and FreeIPA, as dates and yes or no.
  - A [task's conditions](docs/tasks.md#everyday-facts-of-an-account) can use them. Somebody whose last sign-in is not
    known is never picked as unused, and the check says how many were left out and why.
  - `discover` says which facts a directory keeps, where they are read from and how exact they are. It also names the
    attributes in use, never their values.
  - The task that turns off unused accounts now works on Active Directory too.
  - A condition on a date also reads the dates an LDAP directory writes.
- **Mistakes in a task's file are named where they are.** Instead of naming a type of the program, incentru says which
  step or input has the mistake, and what can stand there.
- **A change is made only when its record can be kept.** When incentru can't save the run just before a change, such as on
  a full disk, that change isn't made, and the run says why.

#### The app

- **The app has a new look.** Smaller controls and lists from edge to edge show more of your systems on one screen, in a
  dark and a light theme.
  - **What your AI gets** stays beside your choices in Privacy, so you see at once what a choice changes.
  - In an AI session, **Show what the AI saw** changes each real value into its stand-in and back. A session opens with
    the real values.
  - Before something is deleted, the app asks in its own window. Escape says no.
  - On a phone or a tablet, everything you press is large enough for a finger.
- **Four places and one box.** The app opens on **Tasks**. Next to it stand **Waiting for you**, with the number of things
  that need you, **Activity** and **Systems**. Home is gone: what it showed is in these places, and links to it open Tasks.
  - **Find or do** (Ctrl K) is on every page. One list has the people and things of all your systems, tasks, actions, pages
    and settings. What you choose opens beside the page you are on. Paste several names to look for all of them at once.
  - **Waiting for you** has the changes that wait for your OK, those on your servers, what routines found and the problems
    you can fix. The menu and the tray show the same number.
  - The menu says which AI tool is in use, what it sees now and whether it is paused.
  - A button changes between dark and light, and the app keeps your choice on this computer.
  - Press Enter in **Find or do** before the results are there, and the first one opens as soon as it comes.
- **Waiting for you is one list.** All that needs you stands in one list, newest first, and what you choose opens next to it.
  - A change shows each value now and after, as you see it and as your AI tool sees it, and how the AI tool came to it. When
    a hidden field held it up, you can show it that field right there.
  - After your yes, the page says whether the change was made. A task that can be undone has **Take it back**.
  - **Tell it something** answers an AI tool with words instead of a yes. It reads them and may ask again.
  - Requests of the same kind are answered together, after you looked at each one that does more than its line says. This
    takes the place of **Approve all**.
  - A task that stopped because too much would change shows what its last runs were to change. You can read the list again,
    leave it, or do it anyway.
  - What you answered stays until you leave the page, and a change that ended or was answered elsewhere says so.
  - A request with many steps reads as one list. Approve and Refuse stay at the bottom edge of the window, on a phone too.
  - An AI tool's change says what the tool knows of it next to what you see, also in its title, its steps and its reason.
- **A new first start.** Three questions, one at a time: what to look after, a first task, and an AI tool or none.
  - One field takes an address, the name of a system or an old script. A script lists the systems it works with and fills
    in what it says of their sign-ins.
  - The first tasks offered are those that fit what you connected. The app then opens beside the one you chose, and looks once.
    It changes nothing.
  - Only the routine you choose is turned on, and the one that tells you when a website you added is down. The others wait in Tasks, **By themselves**.
  - With nothing set up, the app opens on these questions. **Skip** opens Tasks.
  - What you choose looks right away and shows what it found beside Tasks. When nothing needs you, it says what it looked at
    and how much. **Finish setup** goes on with the systems you connected.
- **Find systems by what they do.** At first start, in Add a system and in Find or do, search for “tickets” to find
  helpdesks or “people” to find directories. Product names come first, followed by systems of the kind you asked for.
- **Update everything.** When integrations have a newer version, one button updates all of them. It is in **Add a system**,
  in **Settings**, **Updates**, in **Find or do**, and in **Systems** when a connected system uses one of them.
  - They are updated one after another while you go on working. One that fails doesn't stop the others, and says why.
  - Then every connected system whose integration changed is tested once, so you see at once if one stopped working.
  - `incentru integrations update --all` now updates everything `incentru integrations update` lists, also the
    integrations that ship with incentru.
- **The app opens sooner.** It loads Tasks first and its other pages while the window is idle, or when you open them. A
  window that was open while incentru was updated loads again by itself when it needs to, on the page you opened. It asks
  first when you started something that is not saved.
- **Find says when a system gave only a part of its list.** Some directories give an account at most 500 entries. Find,
  the system's page and `incentru index status` now say so, with the number, and the page says what to ask whoever manages
  the directory for. **Who has access** does not take the people who were not given for people who left.
- **"Find broken links" says when it could not look everywhere.** A page that starts to answer and never finishes no longer
  counts as checked, and the result says that the check stopped early. A website that could not be read is named as that, and
  no longer as one without broken links.
- **"Show what the AI saw" also changes the headings of a session**, and what a search looked for. A name the AI tool wrote itself
  stays. The tables of a session have no gaps between values, start each row on one line, and name their fields on a phone.
- **"By AI tools" no longer says that nothing was asked while a change waits for you.** It links to what waits.
- **A finished access review of thousands of accounts opens quickly.** It shows the first 10 rounds, and what to do by
  hand 100 accounts at a time.
- **A new limit counts at once.** When you change how many things to keep from a system, incentru looks through it again
  within seconds, also when it was just reading it.
- **On Windows, `tray.log` says why a notification did not show.** A notification that Windows refuses is no longer lost in silence.

#### AI tools, and what they see

- **New installations start with Hide everything.** Updates keep your choices. A new system
  follows your setting for every system, even when its connector recommends showing more.
  Privacy suggests up to two plain fields at a time. Show one from the next AI call or choose
  No thanks to keep it hidden. You can also use `incentru settings suggestions`.
- **Suggestions by what a field holds.** Privacy suggests a field to show your AI when the integration names its values
  or searches by it, when a few values repeat over many records, or when a task uses it in a condition. The field's name
  no longer decides, so this works for a system in any language and for your own integrations.
  - A suggestion says what your AI would get, with your system's own values: "open, pending, closed (5 in all)". The
    values stay on this computer, and your AI does not see them before you choose **Show**.
  - It uses the field's label, with its technical name after it. `incentru settings suggestions` says the same.
  - Suggestions open together with the page, so nothing moves while you read.
- **Add an action an integration lacks.** When no action does what you need, your AI tool can write one with the new tool
  `add_action`, or you can write it yourself. You see what it calls, what it asks for and how it is undone, and nothing is added
  until you say yes. It then works at once, also in tasks and routines, and is marked "Yours, not checked by incentru". It never sees
  the connection's password. The page of a system has **Something missing? Add it**: fill in a form or copy a request for your AI
  tool, and try the action before you keep it. The actions you added to an HTTP API connection can be saved as an integration of their
  own, there or with `incentru integrations save`. See [Add an action it lacks](docs/integrations.md#add-an-action-it-lacks).
- **An AI tool can't work out what is hidden from it.** A task may pass a hidden value on whole, alone or inside a text,
  and the result is hidden too. One that compares a hidden value, measures it, cuts it or sorts by it is for you to run.
  Lists a task sorts, groups or looks things up in keep a hidden value apart from one the tool can read.
- **A request for approval keeps its words whole.** A hidden value such as "top" no longer cuts into "laptop": only the values put
  into a sentence are hidden, and a system's own messages hide such a value only as a whole word. Names, logins, addresses and
  ids are still hidden inside longer words. You see the real values in every text of a request, also in how to undo it, and
  the line under its title names the people and things it changes.
- **AI tools see what kind of entry a directory entry is.** Its object classes, such as `inetOrgPerson`, are shown at every level, like
  field names. To hide them, set a rule for `objectClass` on the Privacy page.
- **An AI tool can try a task with a few made-up rows** and `dry_run`, to see how the columns are read. Only you run it with
  the real file.
- **An AI tool hears what to call instead when a call can't work.** On a system without `search` or `discover`, the
  answer names Find and the system's own actions that look things up. An LDAP filter that isn't valid is told how to
  combine conditions, `(&...)`, and a change whose fields are beside `input` is told to put them inside it.
- **A job your AI tool sends with a bracket missing** is refused with the place where it breaks.
- **A job can pass on an id that is a number** and hidden from your AI tool. It was refused with "may not be used", also in the
  system the id came from.
- **A slow local model no longer holds up a task.** It reads what a connection's fields hold in the background, after the
  task has answered, and has as long as for a summary (`--timeout`, 60 seconds by default) instead of 10 seconds.

#### Systems and integrations

- **The integrations that come with incentru are their newest releases.**
  - **Entra ID** lists sign-ins and each person's last one, signs a person out everywhere, brings back deleted people within
    30 days, invites guests, and manages groups, administrator roles and office details.
  - **Google Workspace** makes, changes and deletes groups, sets exactly who is in one, brings back people deleted in the last
    20 days, and manages organisational units and other addresses.
  - Freshdesk, PagerDuty and WordPress name people and services in an approval, instead of showing their numbers.
  - BambooHR, Discord, GitLab, Mattermost, ServiceNow and Snipe-IT no longer fail on long lists.
- **The newer integration wins.** When incentru brings a newer version of an integration than the one you installed, it uses
  the newer one. Before, the installed one was always used. A version you asked for by its number
  (`incentru integrations install <key>@<version>`) stays until you choose another; if you did that with an earlier version
  of incentru, do it once more. A withdrawn version no longer takes the place of the one that ships with incentru. See
  [Which version is used](docs/integrations.md#which-version-is-used).
- **Unlock accounts on 389 Directory Server and FreeIPA.** Unlocking an account there with the LDAP connector said it worked,
  but the account stayed locked. It now unlocks it, and the request shows whether an account on 389 Directory Server is locked.
- **Turn accounts off and on in 389 Directory Server and FreeIPA.** `disable` and `enable` of the LDAP connector set the lock these
  directories use, `nsAccountLock`. `enable` says so when a role still keeps the account off.
- **Testing a directory fills in its type.** When you did not choose the type of directory and it says that it is Active
  Directory, incentru sets that for you, so changing a password, turning an account on or off and unlocking work. A type
  you chose stays as it is.
- **Large directories are read faster.** Reading a directory with thousands of people and groups takes about half the
  time, and incentru uses less memory for it and afterwards.
- **Read a spreadsheet from your file storage.** The new action `read_table` gives the rows of an Excel or CSV file on a
  file server, in WebDAV storage such as Nextcloud, in S3 storage or in a folder.
- **Waiting for you** and **Systems** say when a system uses a version of an integration that was withdrawn.
- **For those who write integrations**, the language is at 27. An integration can say:
  - how a long list is read part by part (`parts`, language 22);
  - which of its actions take something away (`removes`, `turns_off`, language 25);
  - in its own words that all is well, and how many things it looked at (`quiet` on a watch, language 26);
  - whether a login has the signs of a spam sign-up, such as a promotional word
    ([`signs`](docs/connector-language.md#signs-of-a-spam-sign-up), language 27). Your AI tool does not get that column.

#### Servers and organisations

- **Rules about who may do what.** An organisation's administrators can sign [rules](docs/rules.md) that say which person
  or group may look, ask or change in which system, with whose OK and until when. incentru keeps to them in the app, for AI
  tools, in tasks and in routines, also without a connection. What somebody may not use isn't shown to them, and the
  activity log records who asked for it anyway. Without rules nothing changes.
- **Enrolled servers start sending local system names to their organisation on update.** To stop, run
  `sudo incentru settings organisation-systems off` on the server (in a container, without `sudo`). The list includes integration
  versions, actions and field names, and paired app names and key fingerprints, so administrators can write
  [rules](docs/rules.md#systems-this-machine-holds). On a personal computer sharing is off until you turn it on.
- A node can check and run a whole task file from InCentru Cloud. A stopped run can continue on
  the same node. You can undo all or part of it for 30 days after it ends.

## 0.4.4 — 2026-12-28

This version reads directories of any size. One with tens of thousands of accounts is counted and listed whole, and its
large groups show their members. When the log in Activity doesn't fit together, incentru says so in plain words and lets
you start a new one. And an AI tool can no longer ask you to approve a change that holds a placeholder it made up.

- **Large directories are read whole.** In a directory with thousands of accounts:
  - testing the system counts everyone. It used to stop at 10,000 and show that as the number. When there are too many
    to count in a few seconds, it says “more than”;
  - Find reads the directory in pages, so a directory of any size fits, up to the limit you set for the system. People
    past 50,000 used to be left out without a word, also after you raised the limit;
  - a group with more than 1,500 members in Active Directory shows its members. Find showed none;
  - a search says when more entries match than it gives, so an AI tool no longer takes the first 1,000 for all of them.
- **A directory works without the place to search.** When **Where to search (base DN)** is empty, incentru looks in the
  whole directory. The test said the directory works, but Find could not read it.
- **Find lists an Active Directory also when its type was not chosen.** Its people and groups were looked for as in other
  directories, so most were missing.
- **Activity says when its log doesn't fit together, and what you can do.** It used to say “The log was changed”, with a
  line number. Now it says up to when the entries follow each other and what is wrong with the next one. **Start a new
  log**, or `incentru activity new`, keeps the old log next to the new one under a name with the date. The new one starts
  with a note of who set the old one aside and why. An entry cut off by a power cut no longer counts as a change.
- **An AI tool hears at once that it made up a placeholder.** A change, a task or a workflow whose input holds one that
  incentru never gave in the session, such as `[email 99]`, is refused before you are asked to approve it. A page for you
  is still kept, and the AI tool is told what you will see in brackets, also for made-up kinds such as
  `[order_number 1]`. Other text in square brackets stays allowed in a change.
- **Hidden, with hints also gives the signs of a spam sign-up.** If you already chose hints for a field, your AI tool now
  hears when a value holds a promotional word, when a display name is missing or is the same as the login, and when
  several accounts were made within minutes of each other at similar mail providers. The word itself stays on your
  machine. These are signs, not proof: the AI tool is asked to show you the list before it removes or blocks anyone.
  Hidden stays as it was, and no preset turns hints on.

## 0.4.3 — 2026-12-28

This version makes changes more careful. incentru stops an AI tool that sends the number in a placeholder instead of the
placeholder, which could change someone else's account. A task stops when incentru can't tell who has an account, and its
check shows every value it sends. An AI tool that runs on a server now gives links that open in the app on your computer,
and `sudo` on a Mac works on the server's systems.

- **The number in a placeholder is no longer taken for an id.** When a system's answer holds an id back as `[id 5]`, an
  AI tool that sent just `5` could change somebody else's account. incentru now refuses such a call and says to send the
  whole placeholder, also in a list of ids, in a task and in a request to a plain API. An id the system showed as it is
  still works. To look up the real id 5, the AI tool sends the same read again and uses the placeholder it gets.
- **A task no longer runs when it can't tell who has an account.** When its steps need the list of people in a system,
  and that list has not been read yet or the system refuses it, the check says so and what to do, instead of showing
  the steps as not needed. A task also no longer starts when its check found a problem, even with `--yes`, and an AI
  tool gets what the check found.
- **Check a task's values in one click per system.** Open **Details** to see all the values the task sends.
  The check also shows what the system says undoing the change will do, even with **Details** closed.
- **More changes are told in one sentence.** A group, a person or another thing given by its name, login or email
  address is now part of it, as in “Assign 4 tickets to Support”. This applies to Microsoft Entra ID, Google Workspace,
  Keycloak, Mattermost, Nextcloud, Okta, Slack, Snipe-IT, WooCommerce, WordPress and Zendesk.
- **A change shows its choices by name, and its system in parentheses.** A check and an approval say “End user” where they
  said “end-user”, in the language of the page, and “Stop Felix Novak from signing in (devices)” instead of “… signing
  in in devices”. In Romanian, the password that incentru makes for a new account is no longer described in English.
- **The app shows when a waiting step will run.** A run with a step that waits some days, such as the day after someone
  joins, said that changes waited for your OK, with a link to an empty list. It now shows the date and time at the step,
  under **Tasks** and in **Activity**, and the notification of a planned run no longer says "Done." while a step waits.
- **A picked issue goes with its project typed by name.** Where a system takes a project by its id, typing its name was
  refused as another project, and the list of issues to pick from was empty. A name that only one project has now works
  in both. When the project really is another one, the message says to leave it empty or pick the right one.
- **A refund's check says the amount with its currency.** For a WooCommerce order it reads “Send money back for order
  #1038 (Lucas Moreau): 36.90 EUR”, or “Record a refund for order …” when no money is sent.
- **Handing out a device by its asset tag says so in one sentence.** The check of “Hand out a laptop” now reads “Give
  Spare laptop 1 to Jonas Berg”. It listed the person and the tag before.
- **Find named Snipe-IT devices by asset tag.** In “Hand out a laptop”, type the tag printed on the device.
- **Undo a Snipe-IT check-in.** Undoing “Someone is leaving” checks each device back out to the person who had it.
  Snipe-IT 1.18.0 can also return an asset to a location or another asset.
- **A change that waits for you says “Can be undone:” before how.** On its card in Activity, only the how was there, as
  in “Add them to the group again”, which read like something for you to do.
- **A local model that thinks before it answers can write summaries and classify fields.** Its answer came empty or cut
  off, so the text went out as its placeholder alone. incentru now asks the server to skip the thinking, and asks once
  more with room for it when the answer is still cut off.
- **An AI tool on a server links to your paired app.** Its links used to start with 127.0.0.1, which is your own
  computer when you read them there. Now they open the app on your computer, at the right server and page, and the
  answer says in words where to find it. With no app paired yet, it says how to pair one. Update the app too: an older
  one doesn't follow these links. See [Links from an AI tool on the server](docs/servers.md#links-from-an-ai-tool-on-the-server).
- **The notification of a change that waits on a server opens that change.** It opened the list of servers before.
- **On a Mac, what you type with `sudo` is about the service's systems.** `sudo incentru connection add`, `tasks`,
  `settings` and `mcp` worked in a folder that the service never reads. Now they use the service's own, and without
  `sudo` incentru says that you are looking at your own systems. What you set up with `sudo` before is still in
  `/var/lib/incentru`: add `--state-dir /var/lib/incentru` to a command to see it, or move it with `data export` and
  `data import`.
- **Installing the service again on a Mac touches nothing outside its folder.** `sudo incentru server install` follows
  no link that the service's user put there, and gives that user no file that also has a name elsewhere. It says which
  file it left. When the folder or its `incentru.env` is a link, it stops and says so.
- **`incentru server status` no longer names the wrong version or calls a running service stopped.** Without `sudo` it
  shows the version of the installed program, says so, and tells you to use `sudo` for the version the service runs. On
  a Linux machine without D-Bus, `sudo incentru server status` now sees that the service runs; when systemd can't be
  asked, the command says so and exits with code 4. It also speaks Romanian.
- **A connector can sort a list of 10,000 rows.** An expression with `sort()` or `sortBy()` failed with "actual cost
  limit exceeded" from about 700 rows on, because a sort was counted as if it compared every pair of rows.
- **“Who has access” is exact about administrators.** When only a group or a role shows who is one, it says that the
  system doesn't say “who else is an administrator”.
- **Home says that an AI tool's settings point to “another copy” of incentru**, not an older one: it can be the same
  version in another folder.

## 0.4.2 — 2026-12-28

This version repairs incentru on Linux and on servers. The app from the deb and rpm packages could not save anything for
an ordinary user, and `sudo incentru update` did not update a server. A task also says each change in one sentence now,
with names, before you agree to it.

A server that runs 0.4.1 needs one more update by hand. Install the newer deb or rpm package, or run the
[install script](docs/install.md#with-a-terminal) as root, the way you installed it before. On a Mac, run
`sudo incentru server install` again after the script: it keeps your systems and settings. From then on,
`sudo incentru update` is enough.

- **On Linux, incentru from the deb and rpm packages works for every user.** The packages make a folder for a server,
  `/var/lib/incentru`, and incentru tried to use it for you too: nothing could be saved, and the app stayed empty. Now
  everybody has their own systems, in `~/.config/incentru`. A command typed once with `sudo` no longer hides them
  either.
- **`sudo incentru update` updates a server** and starts the service again with the new version. It goes back to the
  one before when the new one doesn't start, and only the server itself decides that. On Linux, a newer package, or
  the install script run as root, starts a running service again too, when it replaced the program the service runs.
  See [Update it](docs/servers.md#update-it).
- **After an update, every command runs the new version.** `incentru tasks`, `routines`, `checkup` and others ran the
  installed program until now. `incentru version` still names the installed program, and says which version runs.
- **What you type with `sudo` on a server no longer locks the service out.** After `sudo incentru settings`, `checkup`
  and others, and after an AI session root started, the service couldn't open its list of systems or some of its
  records. Now what root writes in the service's folder belongs to the service. Any command with `sudo` also repairs a
  folder where that already happened.
- **What you type with `sudo` runs as the service's user,** on Linux and macOS, and no longer as root. Somebody who
  takes over the service's account can't use your next command to become root or to read root's files. Files you name,
  as in `sudo incentru apply -f` or `data export`, are still opened with your rights. A folder or spreadsheet system
  that only root can open now says "permission denied": give the service's user access. If a command with
  `--state-dir` says so about its own files, root made them before: `sudo chown -R USER FOLDER`. See [Your own
  incentru on the same machine](docs/servers.md#your-own-incentru-on-the-same-machine).
- **Safer with `sudo`.** Root runs a newer release only from a copy of its own, made after it checked the release's
  signature. A link in the service's folder can no longer make root give away a file outside it.
- What the website, file, mailbox and spreadsheet checks remember stays in the state folder given with `--state-dir`.
  Where one was given, those checks start afresh once, and a file server's key is noted again.
- **The check step says each change in one sentence, with names.** "Remove Felix Novak from sales" instead of a table
  of fields and ids. The value now and after shows only where incentru read it, and what is sent is under **Details**.
  An id shows only when incentru knows no name for it, and a password never does. Approvals, Activity, undo and the
  message on your phone say it the same way.
- **What already is so is not counted or sent.** Unlock someone who isn't locked, and the check step says **Nothing to
  change** and offers no button. When only a part already is so, it is listed under **Already so**, and undo leaves it
  alone. A task that runs later looks again first.
- **Reassigning a Jira or Redmine issue counts as a change** even when both people have the same name.
- **A job your AI tool wrote is called "A job from your AI tool"** in approvals, runs and notifications, not by the name
  the AI tool gave it. As before, it changes nothing without your approval. One that finds everything already so has
  nothing to approve and runs at once. If it needs a change after all, incentru doesn't make it and says to run the job
  again.
- **A step about something you didn't pick is not offered.** "Give them the device" no longer shows as ticked when no
  device was picked.
- **A device or another thing can be typed by its name or tag,** on the command line and by an AI tool, and no longer
  only by its id. When what was typed fits nothing, or more than one thing, the task does not go on and says which
  input to correct, also for one that may stay empty.
- **Every list in Who has access leads to a task.** **Take access away** beside a person is for only the accounts the
  list found on the systems you chose, such as one nobody used for 90 days. What a system says of none of its accounts
  is told once, under the table, also when the list is empty.
- **OpenLDAP says more.** With its password policy on, incentru shows whether an account is on, and with sign-in times
  kept there, the last sign-in.
- **Example Org shows what Who has access can do.** Its systems now say who signed in when, with a second step or not,
  and each list has somebody in it.
- **Quick start counts only the questions it asks.**
- **An integration that needs a newer incentru has a button for it.** **Update incentru** is on the integration
  itself, in **Add a system**. When you already have the newest incentru, it says **Comes with the next version of
  incentru**.
- **The marketplace site says which incentru an integration needs,** as a version. It offers no install for one that no
  public incentru can run yet, and says which version you get today when a newer one has to wait.
- **For connector authors:** `says` gives an action its sentence, such as "Add {user_id} to {group_id}", which incentru
  fills in with names (language 20). See
  [Say the change in one sentence](docs/connector-language.md#says-the-change-in-one-sentence).

## 0.4.1 — 2026-12-27

incentru is now an app with a window of its own, on Windows, macOS and Linux. It starts with three
questions and looks after your systems from one place, with or without an AI tool. There was no 0.4.0
release: everything meant for it is here.

- **Find** a person, an order or a file in all your systems at once, and see who has access to what.
- **Tasks** do a whole job from one form: a colleague who joins or leaves, a refund, an announcement.
  You see each change before it is made.
- **Check-up** tells you what to fix on a website from its address alone.
- **Routines** tell you when your website is down or somebody becomes an administrator, and send the
  monthly report by email.
- **Copy safely** takes people's details out of a text before you paste it into a chat or an email, and
  puts them back in the answer.
- **More systems** come with incentru: any website by its address, WordPress, WooCommerce,
  spreadsheets, file servers and mailboxes. The others are on https://marketplace.incentru.com.
- **Your AI tool** gets what you choose to show, and you can pause it. Approve its changes in the app,
  from a notification or on your phone.
- **On a server or a NAS**, incentru runs day and night, and the app connects to it with a code.
- The app speaks English and Romanian.

Updating from 0.3.0 keeps everything you set up. Three things work differently:

- incentru opens in its own window, not in a browser tab, and starts when you sign in. **Settings** turns
  that off.
- The container image starts as a server for the app. To run it as before without a setup key, give it
  the command `up`.
- The names of the packages and setups no longer carry the version, such as `incentru_linux_amd64.deb`.

The apps for Windows and macOS are not signed yet, so your system asks before it opens them the first
time. [Install](docs/install.md) shows what to press.

### Everything that changed

- **A task counts only the changes it needs.** **Someone is joining** listed and counted a laptop even when you picked
  none. A step that your answers leave out is no longer among the changes you check, and once a task has run it says
  how many changes it made.
- **Home and Your data count what you do without an AI tool.** Home said "Nothing has happened yet today." after you had
  run a task yourself, and **Your data** described the activity record and the changes to approve as your AI tool's only.
- **A waiting change shows by itself.** While the app is open, Home, **Activity** and the number in the menu show a change
  an AI tool or a routine asks for within seconds. Home kept saying "Nothing needs you right now." until you opened
  another screen.
- **A routine's page says what it found.** The page starts with everything the last run found, the names of a few of them,
  such as "Order 1042", and a link to where you deal with each. Home and Activity lead to it. It showed only the first
  thing and how many more there were.
- **A task an AI tool asks for says who it is for.** The card you approve, Home and the page with the details name the person
  or the thing the request names. Before, the card read "Someone is leaving: 7 changes in 5 systems" and no more.
- **Newer bundled integrations.** All 26 integrations that come with incentru are at their newest releases.
  - **Someone is joining** now also makes accounts in Entra ID, Gitea, Google Workspace, Grafana, Keycloak, Matrix,
    Mattermost, Nextcloud, Okta, Redmine, ServiceNow, Snipe-IT, WordPress and Zendesk. In GitHub it sends an
    invitation, and in Slack it adds the person to a colleague's channels once they are there.
  - **Someone is leaving** now also covers Freshdesk, Gitea, GitHub, GitLab, Grafana, Matrix, Nextcloud, Redmine and
    Slack.
  - **Someone changes team** now also covers Entra ID, Gitea, GitHub, GitLab, Google Workspace, Grafana, Keycloak,
    Nextcloud, Okta, Redmine, ServiceNow and Zendesk.
  - BambooHR says who is about to start, so the routine **When someone joins** can prepare their accounts.
  - Undoing a created user, room, share link, scheduled message or coupon works in Entra ID, Google Workspace,
    Keycloak, Okta, Nextcloud, Slack, WooCommerce and WordPress.
- **Search finds a thing typed as it is shown.** Text with a lone `/` or `-`, or a word ending in `:`, such as
  "Support / General" or "Sales: Gen", found nothing. The punctuation is now ignored.
- **A routine says why its action did not run.** When what you picked for it is no longer in the system, the routine said
  it had started and made no changes. It now says that it did not run, and why.
- **Homebrew and the image's `latest` tag move when a release is published.** They used to move a little earlier, while its
  files could not be downloaded yet.
- **For connector authors:** a picked thing can bring what it is inside, such as the repository of an issue, and is refused
  with any other. The input names the one that holds it in `x-within`, and the index says it in `within` (language 19). See
  [The form of an action](docs/connector-contract.md#the-form-of-an-action).
- **`incentru server status` shows its `Routines:` line.** The line, with how many routines are on and when the next one
  runs, was missing on every server.
- **`incentru tasks run` says when a lookup failed, and why.** A step that could not read what it needs, such as when a
  token may not read groups, is now marked `!` with the system's message. Before, it looked like one that worked.
- **Newer Microsoft Entra ID, Keycloak and Okta integrations are bundled.** Undoing a created user now works in all three.
- **Turn off the automatic check for a new version.** **Check for updates automatically**, in Settings, stops the
  requests incentru makes to github.com by itself for the newest version and the right time. **Updates** still checks when you
  open it, and Help says that the automatic check is off. See [Privacy](docs/privacy.md).
- **Dates and times follow the language you chose.** Activity, runs, data and approvals now write them in the app's language, even when the browser is set to another one.
- **`incentru connector check` finds an undo that can't work.** An `undo` that only names an action gets the input of the
  change it takes back. The check now refuses one whose action requires an input that isn't there, such as the id of what
  was just created, and says what to write instead. It warns when the input is there but can be left out. Integrations you
  already use, and released versions you install, keep working. See
  [Showing a change before it runs](docs/connector-language.md#showing-a-change-before-it-runs).

- **Run incentru day and night on a NAS or a small server.** The container image is now a server the app connects to,
  with a pairing code in the container's log and everything in one folder. There is a compose file for any machine with
  Docker, and steps for Synology, Unraid, Umbrel, CasaOS and Home Assistant. **Server and team** asks where incentru
  will run and shows the steps for it. See [Run incentru on a NAS or a small server](docs/home-server.md).
- **The container image's default command is now `server run`, not `up`.** With a setup key, or once enrolled, it still
  runs as a node of InCentru Cloud. Without one it now listens for apps on port 7438, which nothing reaches until you
  publish the port. If you give the command `up` yourself, nothing changes.
- **Copy your setup to a server in one step.** **Copy my setup** in **Server and team** brings your systems, tasks and
  routines to a server the app is connected to, and stops the routines on your computer so they don't run twice.
- **A setup file now holds your routines.** They come in turned off, unless you tick **Turn its routines on here** or
  give `incentru data import --routines-on`.
- **A server on its own passes `incentru health`.** Before, only a node did.
- **Update an integration from the app.** When the marketplace has a newer version of an integration, **Add a system**
  says **Update available** with an **Update** button, and the page of each system that uses it has an **Update to**
  button, which then checks the system again. The app uses the new version at once. It also looks for new versions once
  the marketplace's list on your computer is a day old. See [Updates](docs/integrations.md#updates).
- **A task's check step no longer promises an undo it can't give.** It said you could undo each change from Activity
  for 30 days even when a step, such as handing tickets to a colleague, has no undo. It now says that all, some or none
  of the changes can be undone.
- **Guides for a WordPress site, a small shop, an office and a helpdesk.** Each goes from installing incentru to a
  check-up, a task and a routine, with pictures and no AI tool. Quick start links to the one for the system you are
  connecting, and **Help** in Settings says what each guide is for. The guides on WordPress users, Google Workspace
  accounts and sharing tickets without names no longer need an AI tool either. See [Guides](docs/guides/README.md).
- **A list can be read less often than every 15 minutes.** An integration can now say how often each of its lists is
  worth reading, such as once a day, for a system that allows few calls a month. Refreshing the system yourself still
  reads everything at once, and the system's page says when each list was last read. See
  [How it stays current](docs/find.md#how-it-stays-current).
- **One list that fails no longer holds back the others.** The lists of a system that were read before the failure are
  kept, and the rest stay as they were.
- **Fewer calls while incentru looks through a system.** It asked for the description of the system's fields again with
  every page it read; it now asks at most once an hour.
- **A removal you made through incentru is no longer reported as noticed elsewhere** when the list it was in is read
  whole only every two hours.
- **For connector authors:** a form can send the title of a picked thing, with `"x-field": "title"`, or its `ref`, a new
  field of the index for things that other calls name by a number or a short name (language 18). See
  [The form of an action](docs/connector-contract.md#the-form-of-an-action).
- **For connector authors:** an index entry takes `every`, such as `"24h"` (language 17). See
  [Index](docs/connector-language.md#index).
- **The Windows app says when WebView2 is missing.** Its window needs Microsoft Edge WebView2, which comes with Windows
  10 and 11. On a computer without it the app opens in the browser as before, and a notification now says what to
  install. The window then opens without restarting the app.
- **The Windows app is built from source only.** It no longer carries Microsoft's WebView2 loader, a DLL without source.
  It finds the WebView2 on your computer itself.
- **The Windows app's window has the incentru icon** in its title bar and on the taskbar, not a blank one.
- **An AI tool can't use a task's filter to guess hidden values.** "Find spam accounts" and "Moderate comments waiting
  for approval" take a word to look for in usernames, email addresses or comments. An AI tool could try one letter after
  another and learn a hidden name from what the task found. Now only you can give such a word while the field is hidden
  from the AI tool, and it can still run the task without one. You can use the filter in the app as before. See
  [Tasks with a filter of their own](docs/security-model.md#tasks-with-a-filter-of-their-own).
- **Make it a routine keeps the systems you chose in a task you made.** When you turned a system off in one of its
  steps, the routine planned the task on that system again. Now it leaves it out, and the routine's page shows which
  systems each step runs on. In a file, `systems` takes `<connection>@<step>`. See
  [Systems of a task you made](docs/routines.md#systems-of-a-task-you-made).
- **For connector authors:** a request of the connection test can sign in by itself with `sign_in_with` (language 16),
  for example with one scope, so a test can name each scope the system refuses. In a fixture, a response with `sign_in`
  answers only the sign-in that sends those values. See
  [Signing in for one request](docs/connector-language.md#signing-in-for-one-request).
- **Paste a setup script's block once to fill in the whole form.** A script that sets up a system, such as the ones for
  Google Workspace and Microsoft 365, ends with one block of text. Paste it into any field of the system's form and
  every field it names is filled in, secrets included, also when the terminal broke a long line. The form says what it
  filled in, and refuses a block for another system or one without its end.
- **Links and commands in the setup steps.** Web addresses in the steps open with a click, and a command to paste
  elsewhere has a **Copy** button.
- **What to do about a failed check shows wherever a system is checked.** When a system answers but a check fails, such
  as "Can't change people", the first run, the systems found at an address and **Check it** on the form now say how to
  fix it, as the system's own page does.
- **The note about a sign-in shows before you press Sign in and add it.** For a system found at an address, such as a
  Nextcloud whose button makes a password that can't change people, the app now says so there, as on the form.
- **For connector authors:** `translations` can carry the words of the connection test's checks: a `title`, `detail` or
  `fix` that is one quoted text. See [Translations](docs/connector-language.md#translations).
- **Shop staff who left can show in Who has access.** In a shop, everyone but an administrator counted as a customer,
  even when the shop's integration said they were staff. Now what the integration says counts.
- **For connector authors:** a person's `outside: false` in the `index` is believed over the module's category, the
  list's label and the person's roles. In a test of an index entry, an expected `null` says the row must not have that
  field, fact or link. See [Test it](docs/write-a-connector.md#8-test-it).
- **A task says when a list was too long for it.** A step that repeats for each item of a list, such as each group of
  a person, does so for at most 200. When the list is longer, the check before the change, the request for your OK, the
  result and reports now say so, for example "only the first 200 of 250 are included".
- **Someone is joining stops only for a login or address the system would get.** A system that adds a person who is
  already there to channels, or invites them by address only, is no longer held back by "already taken" for something
  it doesn't use.
- **Someone is joining keeps the login you typed where logins look like `@ada:example.org`**, as in Matrix, instead of
  using the email address.
- **For connector authors:** the action that makes a new person's account can return `can_sign_in: false`. incentru then
  shows no password for that system and leaves it out of the welcome message. See
  [Someone is joining](docs/connector-contract.md#recipes).
- **Something removed from a system is noticed at the next refresh.** Most lists are read whole every 15 minutes, but
  most removals from them were never noted, so **What happened lately** and routines missed them. Now each is noted
  once. Things that leave a list holding only a part, such as the messages of the last 30 days, are not taken for
  removed.
- **For connector authors:** an entry of the `index` can say with `partial` that its list leaves some things out
  (language 15), and a list that ends with `more` set to true counts as partial by itself. See
  [Index](docs/connector-language.md#index).
- **Lists with fixed choices are ticked, not typed.** Where an action takes several of a few known values, such as the
  statuses to list, its form shows each choice by name instead of a text field for codes. AI tools get the choices too.
- **The check before a change speaks as the form does.** It shows each input by its label, choices by their names and a
  picked channel, order or person by name instead of its id.
- **For connector authors:** `x-options` works on a list whose `items` have an `enum`, and `translations` can carry
  `title`, `x-help` and `x-options` of the properties inside an object or a list's items. See
  [The form of an action](docs/connector-contract.md#the-form-of-an-action).
- **Someone changes team.** Choose the person and a colleague from the new team, and incentru takes them out of the
  groups the colleague is not in and adds them to the ones they lack, in every system at once. The check names each
  group, administrator groups are given only when you tick them, and undoing puts every group back. It works with
  LDAP, Active Directory and SCIM. Integrations can join it with the recipe `changing_team` (language 15). See
  [Someone changes team](docs/tasks.md#someone-changes-team).
- **A directory that refuses to take someone out of a group is now reported as a failure.** With LDAP and Active
  Directory, some refusals were shown as if the person had not been a member.
- **Adding someone to a group in SCIM shows the group's name first**, and undoing it leaves a membership the person
  already had.
- **One card for a website that is down.** While **Tell me when the website is down** is on, Home and the app's menu
  show its card only, and no second one saying that incentru can't reach the website. Turning the routine off takes
  its card away, and Home then says that incentru can't reach the website.
- **`incentru routines run` and `approve` wait for the change.** They return once the change is made, however slow the
  system is, show what came of it, and exit with 1 when it failed. See [Routines on servers](docs/routines.md#on-servers).
- **A task's day and time carry the time zone.** A `datetime` input reaches an integration's steps as
  `2026-12-20T09:00:00+02:00`, with the offset this computer has on that day, for systems that schedule messages or
  maintenance. See [Inputs](docs/connector-contract.md#inputs).
- **A task's steps can use relative days.** `now` and `day(now, -30)` work in the steps of an integration's tasks, as
  they do in watches, for tasks such as "deals nobody has changed for 30 days", and stay the same for the whole run. See
  [Steps](docs/connector-contract.md#steps).
- **The marketplace says what you can do with each integration.** A page on
  [marketplace.incentru.com](https://marketplace.incentru.com) starts with the jobs that need no AI, what incentru can
  keep an eye on and what it adds to reports, says how the system connects, and has a button that opens the app to add
  it. The front page goes by what you look after: a website, a shop, an office or a helpdesk.
- **A link to add a system works before its integration is on your computer.** The app shows what it is and gets it from
  the marketplace when you press **Set up**.
- **[Privacy](docs/privacy.md) and a [code signing policy](docs/code-signing.md).** One page says what incentru
  connects to, by itself and when you ask, and what it keeps. The other says which files are signed, by whom and
  who approves it. The Windows setup links to the first, and says that it adds the `incentru` command to your PATH.
- **Windows shows the name, version and icon** of `incentru.exe` and `incentru-tray.exe` in a file's Properties.
- **Use incentru from its container image with an AI tool.** See
  [In a container](docs/ai-tools.md#in-a-container).
- **Copy safely from any app.** Copy a text, choose **Make what I copied safe** in the menu of incentru's icon, and
  paste it without names, into an AI chat in the browser or anywhere else. **Put the names back in what I copied** does
  the reverse with the answer. A shortcut for both can be turned on in Settings, and `incentru-tray --copy safe` or
  `--copy back` does the same from a command. The clipboard is read only when you ask. See
  [From any app](docs/share-without-names.md#from-any-app-the-menu-or-a-shortcut).
- **Your own words:** list names of clients, projects or places on **Copy safely**, and every copy, list and report made
  without names replaces them, along with your clients' names. See
  [Your own words](docs/share-without-names.md#your-own-words).
- **Copy safely works before a system is connected**, and a text that holds stand-ins of another copy never gets the
  same ones for somebody else.
- **Try a helpdesk, laptops, a chat and shared files on Example Org.** The made-up company's helpdesk now answers
  like Zendesk, so its tasks, checks and weekly report work. New are laptops and licences (like Snipe-IT), a chat that
  announcements go to (like Mattermost), and shared files with backups to check. **Someone is leaving** covers the
  account, the tickets, the laptop, the chat and the website in one run. An Example Org you already have keeps its
  helpdesk's name; a job you saved that uses the helpdesk's **request** action has to be made again. Google Workspace
  and Microsoft 365 are not part of it, because signing in to them needs a real account.
- **The estimate of what jobs done without AI save is lower:** 500 tokens for each job instead of 890. It follows
  [the benchmark](docs/ai-usage.md), measured again on the larger Example Org.
- **Each job is in Tasks once.** The same job in several systems, such as **Set a new password**, is one task:
  choose the person, then the systems. incentru never chooses the systems of a job for you. Parts of a ready-made
  task, such as turning off the directory account of someone who is leaving, are on their system's page. On a server,
  use `incentru tasks run job:set_password --system <name>`. An integration names the job of its task with `job`
  (language 14). See [One task on several systems](docs/tasks.md#one-task-on-several-systems).
- **A system's page says how it is doing, what needs a fix, what you can do, what is there and what incentru
  watches**, in that order and in plain words, with its settings folded at the end.
- **Turn each watch on or off for one system**, and see when it last looked. See [On one system](docs/routines.md#on-one-system).
- **Advice about AI shows only when an AI tool is connected.**
- **Keep your systems by client.** A client has a name and email addresses, and a system can be under one.
  **Home**, **Systems**, **Tasks** and **Activity** can then show one client's systems. AI tools are not told who
  your clients are. On a server, use `incentru clients`. See [Clients](docs/clients.md).
- **Add many websites at once.** Choose **Add many websites** and paste the addresses, or choose a spreadsheet
  with the columns Address, Name, Client and Email, up to 500 rows. incentru shows what needs correcting before
  anything is added. On a server, use `incentru connection add-many <file>`. See
  [Add many websites at once](docs/clients.md#add-many-websites-at-once).
- **Run one task on several systems of a kind at once**, up to 200. Choose them from a list with a search, or all
  of one client's. You say yes once and can undo as usual, and a system that fails leaves the others done. On a
  server, use `incentru tasks run <task> --system <name>` or `--client <name>`; an AI tool's `run_task` takes
  `systems`. See [One task on several systems](docs/tasks.md#one-task-on-several-systems).
- **A new ready-made task: Who is an administrator?**, answered from the list of people incentru keeps.
- **Send each client a report of its own.** The new ready-made routine **A report for each client**, or **Send
  every month** on a client's page, emails last month's report of that client's systems alone, with people's
  details replaced. A report can be sent again from its run, and `incentru clients report <name>` shows one.
  See [A report for each client](docs/clients.md#a-report-for-each-client).
- **Many systems fit better.** With more than 10 checks, a routine's checks take turns over the time between two
  checks. Long check-ups and reports go on by themselves. With four or more websites, a report shows them as
  one table. Home, Systems and Tasks show long lists shortened or grouped.
- **Set up email with only your address and a password.** Type your email address in **Add a system** or in
  **Settings, How to reach you**: incentru finds the mail servers, shows how to make an app password where the
  provider wants one, signs in and sends you a test email. Tick reading to use the mailbox too. When something
  is refused, it says whether the password is wrong, an app password is needed or the provider no longer allows
  passwords. incentru looks in its own list, the domain's DNS and the domain's own settings, and asks no other service. The
  server settings are under **Set it up by hand**. On a server, use `incentru connection email <address>`. See
  [Set up email from your address](docs/mailboxes.md#set-up-email-from-your-address).
- **Any connection that can send email can carry reports and messages**, not only SMTP mail.
- **SMTP mail signs in to servers that offer only AUTH LOGIN.**
- **Hear about it wherever you are.** **Settings, How to reach you** says where you are told about what
  can't wait (a website down, a new administrator, a change waiting for your OK) and about the rest: on this
  computer, by email, in a connected chat such as Slack, Teams, Mattermost, Matrix or Discord, or on your phone
  with the ntfy app and a code to scan. You are told once for each problem and once when it is over. Things
  that happen together come as one message, quiet hours hold everything until they end, and people's details
  are replaced. A button sends a test. Routines use it unless they say otherwise, and `tell` in a routine's file
  has `level` and `via`. On a server, use `incentru reach`. See
  [How to reach you](docs/routines.md#how-to-reach-you).
- **A new ready-made routine: Tell me about a new administrator.**
- **Newer versions of the bundled chat integrations** (Slack, Teams, Mattermost, Matrix, Discord, ntfy), which can
  all post an announcement.
- **Do a task for every row of a spreadsheet.** Choose **Do it for a list** on a task that changes something, then an
  Excel or CSV file, or paste the rows. incentru matches the columns, checks every row before anything changes and shows
  the wrong ones first. You say yes once, can stop at any time, save the same table with what happened to each row, and
  undo the whole list. The file is read and never kept. On a server, use `incentru tasks run <task> --rows <file>`. See
  [Do it for a list](docs/tasks.md#do-it-for-a-list).
- **The busy demo's shop has 60 more products** (`incentru demo --size busy`).
- **A step that fails in one system no longer stops a task in the others.** When a file can't be handed over
  in one system, **Someone is leaving** still turns off the person's accounts in the rest. **Someone is
  joining** and every other task over several systems work the same way. The run still counts as failed and
  shows which step failed. See [When a step fails](docs/tasks.md#when-a-step-fails).
- **An AI tool can write a job once, and incentru runs it again without AI.** For a job no task does, your AI
  tool writes the steps, and incentru runs all of them in one call. A job that changes something always waits
  for your approval, which shows the whole job in words. Save it from the approval or from
  **Written by your AI tool** on the Tasks page, and it is a task of your own. On a server, use
  `incentru tasks written` and `incentru tasks save`. A job that picks things by a detail hidden from the AI tool
  is one only you can run. See [Jobs an AI tool writes](docs/tasks.md#jobs-an-ai-tool-writes), and
  [what it saves and where it costs more](docs/ai-usage.md).
- **A step of your own task can go through a list**, and pick by simple conditions, such as "registered in the
  last 30 days". A detail can also be a date counted from the day the task runs.
- **Jobs your AI tool repeats are offered also when no task does them**: make a task of the steps, or copy a
  request for your AI tool to write it.
- **Make your own tasks.** Put together what your systems can do, step after step, in the app. Each detail
  is always the same, asked for, or taken from what an earlier step found. Something you just did can become
  a task with **Save as a task**. Your tasks run like the ready-made ones: a preview first, undo after, later or
  as a routine, and from your AI tool under the same approvals. Save one to a file to give it to somebody
  else: people and things you picked are left out, and whoever opens it sees all it does before adding it.
  On a server, write them as files and check them with `incentru tasks check`. See
  [Making your own](docs/tasks.md#making-your-own).
- **A routine can turn a task's optional steps on or off**, and **Make it a routine** keeps the steps you chose.
- **A setup file brings your own tasks too.**
- **Connect WordPress and Nextcloud with one button.** Type the site's address, approve on the site's own
  page, and incentru gets a password made for it alone. There is nothing to copy. It works through a
  paired server too. Where a site can't do it, the form says why and asks for the password as before.
  The button shows for versions of those integrations that offer it. See
  [Signing in with one button](docs/security-model.md#signing-in-with-one-button).
- **Type an address, and incentru says what is there.** In **Add a system** and in the quick start, type an
  address such as `example.org`. incentru answers "This is a WordPress site with a shop." and one press adds
  the website, the site and its shop: you approve once, on the site's own page. incentru reads a few
  pages of that address and asks nobody else. It recognises the systems whose integrations say how.
- **Signing in with a button keeps to the owner's network locks**, and to the system's own certificate
  settings.
- **For connector authors:** language 13 adds the `sign_in` types `wordpress` and `nextcloud`, and `sign_in`
  has a `note` to show by the button. `recognise` says how a system shows itself at an address. See
  [Signing in](docs/connector-contract.md#signing-in) and
  [Recognising a system](docs/connector-contract.md#recognising-a-system).
- **Check-up: type an address and see what to fix.** One page says what to fix now, what is worth doing and
  what is fine on a website: whether it answers, its certificate and domain, whether others can send mail
  in your name, search engines, broken links and old versions. Each point says what it means, what to do
  and who can do it. Save it as a PDF, check again to see what was fixed, or let the new routine
  **Check-up** do it every week. Your other systems have one too. `incentru checkup example.org` does the
  same in a terminal, with nothing set up. See [Check-up](docs/check-up.md).
- **Two connections to one server never share a sign-in.** When a connector's sign-in sends the credential in a
  header or as a client certificate, a second connection could work as the first one's account, and its
  connection test could pass with a wrong credential. Each now signs in with its own.
- **Fewer false broken links.** A link to another site that only refuses the short form of the question
  (HEAD) is asked for again in full, and addresses a page only names for the browser, such as
  `dns-prefetch`, are not counted. The pages people can click to are read before pictures and scripts.
- **Review who has access.** Start an access review from **Who has access**, say of every account whether it
  stays, and take away the rest with one task. Save the result as a spreadsheet, CSV or PDF, with or
  without names. The new routine **Access review** makes one every quarter; it is off until you turn it on.
  See [Access reviews](docs/access.md#access-reviews).
- **One task for several people.** Tick people in **Who has access** and run a task such as **Someone is
  leaving** for up to 100 of them. You see every change by person first. See [One task for several
  people](docs/access.md#one-task-for-several-people).
- **Routines can run every quarter.**
- **See who has access to what.** **Find** has a new page, **Who has access**: a row for each person, a column for
  each system. One press shows every administrator, who signs in without a second step, who has not
  signed in for 90 days, who is turned off in one system but not in another, and who is not in your
  main list of people. What a system does not say is shown as "not known", never as "no". On a server,
  `incentru access` prints it. See [Who has access](docs/access.md).
- **Find people who left and still have access.** incentru compares your main list of people, such as the
  staff directory, with your other systems. The morning check tells you when it finds someone, and
  one press opens **Someone is leaving** for them. A morning check that is already on keeps its own
  list of checks: add "Someone who left still has access" to it.
- **For connector authors:** language 12 adds a person's `outside` to the index, for customers and contacts,
  and the watch topic `left_with_access`. A person's field that is null is now shown as "not known". See
  [the connector language](docs/connector-language.md).
- **Add a new colleague to every system from one form.** The new task **Someone is joining** suggests a
  login and an email address nobody has yet, makes the accounts, and adds the person to the same groups
  as a colleague you pick. Administrator rights are left out unless you tick them. It can run on their
  first day, and can be undone. Your directory (LDAP, Active Directory or SCIM) takes part now, and
  other systems when their connector has a part for it. See [Someone is
  joining](docs/tasks.md#someone-is-joining).
- **First passwords you see once.** incentru makes a different one for each new account and shows them
  to you only: they are never saved, written to the activity record or given to an AI tool. A welcome
  message, without passwords, is ready to copy or send.
- **When someone joins**, a ready-made routine, prepares the task when your HR system lists someone new
  and waits for your OK. It needs an HR integration that reports new people.
- **LDAP and Active Directory can make a person's account** in one step (**Make an account for a person**),
  like a colleague's. Adding to and removing from a group now also works with `groupOfUniqueNames` and
  `posixGroup`.
- **For connector authors:** language 11 adds what a part of "Someone is joining" needs. See
  [Recipes](docs/connector-contract.md#recipes).
- **Do everything your systems can do, without an AI tool.** Each system's page now lists every action
  it has under **Everything you can do here**, sorted by what it is about, with what only looks apart
  from what changes something. Actions that need a specialist, such as a query, are folded under "For
  experts".
- **Find what you want to do.** Press Ctrl K and type "refund" or "broken links": Find lists the matching
  tasks and actions beside people and things. A person's or a thing's page has **More you can do**, with
  them already filled in.
- **Fewer steps.** Something that only looks shows its results under its form, on one page. A change
  goes straight from its form to the check when there is nothing to choose.
- **Results are easier to use.** Dates are written the way your language writes them, a row opens the
  person or thing it is about, and tables fit a phone.
- **The form of an action is easier to fill in.** Every field has a short label with its help under it,
  in the order you need them, with the less common ones under "More options". For your directory, your
  mailbox and your website you pick the person, the group, the message or the website instead of typing
  its technical name. An id that isn't in the list yet can still be typed.
- **What an action finds is easier to read.** Names come first and ids last, an order shows its own
  details and then its items, and a row about a person or a thing incentru knows links to it.
- **See every action your systems have** with `incentru tasks list --actions`, on a server or in a
  terminal.
- **For connector authors:** a form's fields follow the order in `connector.json`, and `x-help`,
  `x-options`, `x-list`, `x-more` and `x-long` say how a field looks. `about` and `expert` (language 10)
  say where people find an action. `incentru connector check` warns about inputs without a `title`, and
  `--strict` makes a warning fail. See [The form of an
  action](docs/connector-contract.md#the-form-of-an-action).
- **Be told when your website is down, and when it is back.** The new ready-made routine **Tell me when
  the website is down** checks every 15 minutes and tells you once each time, with about how long the
  site was down. It is on from the start for a website you add in the app, and its switch is on the
  website's page. It asks twice before it says a site is down, and says nothing while this computer is
  offline. Your own routines can do the same: **Also tell me when it's over**, or `"back": true` in a
  routine file. See [Website checks](docs/website-checks.md#know-when-it-is-down).
- **The quick start ends with what it found.** For each system you added, the last screen shows what the
  first check said, such as how fast the website answers and until when its certificate and domain are
  valid, with a few next steps. It also offers systems from the marketplace, such as Microsoft 365, which
  it skipped without a word.
- **Check your website without an AI tool.** **Is my website up?**, **When does my certificate run
  out?** and **Find broken links** are tasks you can run in the app, and come before the reports, which
  need days of checks. Testing a website also says until when its domain is registered.
- **Routines run when none of your systems needs a sign-in**, such as with only a website. They showed as
  on, and did nothing.
- **A link to the app works from webmail or a chat in the browser.** It showed "Requests from other
  websites are refused." Other sites still can't read or change anything, and a link that no longer
  works doesn't sign you out.
- **Add a system** starts with what most people have: any website, WordPress, WooCommerce, Google
  Workspace and Microsoft 365.
- **AI tools read much less through incentru.** Existing setups keep working, and every lock and
  approval holds as before.
  - With more than 30 actions connected, incentru lists a few general tools (`read_action_help`,
    `read_action` and, while changes wait for your approval, `run_action`) in place of one tool for each
    action. `incentru mcp --tools all` lists every tool, as before. If you blocked one incentru tool by
    name in your AI tool, that rule does not cover the same action through the general tools: use
    `--tools all` to keep it.
  - A connection's description is given once, by `connections`, and no longer in each of its tools.
    `connections` and `tasks` give a short list first; `tasks` with `search` gives the rest.
  - A long list can be read to its end with `read_more`. Reads take `fields` (only these fields),
    `rows` (how many items) and `count_by` (count by a field, such as how many accounts are locked).
    Fields that are empty are left out of lists.
  - An AI tool can ask for up to 100 changes of one kind in one call, with `inputs`. You approve them
    together, seeing each one, also when changes don't otherwise wait for you.
- **Jobs your AI tool repeats can run without AI.** When your AI tools did the same job at least three
  times in the last 30 days and a task does all of it, Home offers it: **Open the task**, or **Set up
  a routine** for a job that only reads and was done at regular times. The routine is off until you
  turn it on, and **No thanks** removes the offer for good. AI tools see the task's name in
  `connections` (`usual_jobs`), so they can make one call instead of several. incentru notices this
  from the names of the actions used, which stay on this computer. See
  [Jobs your AI tool repeats](docs/tasks.md#jobs-your-ai-tool-repeats).
- **See what jobs without AI kept out of your AI tool.** If you use an AI tool, **Activity** says in one
  line how many jobs your tasks and routines did without AI in the last 30 days, and about how many
  tokens asking an AI tool each time would have used. It opens to say how the estimate is worked out,
  and **Copy** gives a text with no names in it. An AI session's page says how much text its calls read
  and how much reached the AI tool, when that is less. See
  [What the app shows](docs/ai-usage.md#what-the-app-shows).
- **An action's own defaults apply when you leave a field empty.** An action run as a form, with
  `incentru tasks run` or by a routine sent 0 for an empty number and "no" for an empty yes or no: a
  list could show 1 person of 11, and a note meant to be private could be public. An empty field is
  now left out, and the form shows the action's default. 0 and "No" are still sent when you choose
  them, and a yes or no without a known default asks you to choose. The same goes for a task's steps
  that pass such a field on.
- A list that stopped at its limit says so, such as "Showing the first 50.", in the app, on the
  command line and in reports and routines.
- `--input` with a yes or no takes yes, no, true, false, on, off, 1 or 0, and says so when it is
  something else instead of taking it as no.
- An AI tool now gets how many of each best seller were sold in the weekly report, and how many
  comments a website got, as numbers.
- A key or token in a list of texts, such as a ticket's comments, is now cut out when you send the texts
  with the names in them hidden or as a summary, as it already was in a single text.
- When you approve a task or a list of changes, the page says for each one when incentru couldn't read
  the current values.
- [How much AI usage incentru adds or saves](docs/ai-usage.md) compares five jobs done by an AI tool
  on its own, by an AI tool through incentru, and by incentru without AI. An AI tool reads more
  through incentru than when it calls the systems itself; a task or routine that incentru runs
  without AI uses none. `go run ./tools/ai-usage` measures it again.
- `incentru demo --size busy` fills Example Org's sample systems with 300 people, 600 tickets, 80
  recent sign-ups and about 40 orders a week.
- On **Systems**, a website's card shows which site it looks at, such as www.example.org, under
  its name.
- A routine that starts when something changes, such as **When an order is paid**, starts for
  every order paid outside incentru, also when incentru set another order to the same status a
  little earlier. A change incentru makes itself starts nothing, also on systems whose ids are
  numbers, such as a person's role changed on WordPress.
- The morning check counts people made admins once on a system whose integration has its own
  watch for it, such as WordPress, instead of twice in two lines.
- In Romanian, the checks a system's page shows after a connection test (whether a website
  answers, when its certificate runs out, what a directory account may change, and the like) and
  the sample text under **What your AI may see** are in Romanian.
- For a connection from InCentru Cloud, a refresh token the provider rotated during a task is
  encrypted under the organisation's key and returned with the task's result, so InCentru Cloud
  can keep it for later runs on any node.
- The bundled Google Workspace integration is version 1.14.0. Besides people and groups, it
  manages shared drives and file shares, finds files shared outside the organisation, shows and
  changes mail forwarding, delegates and out-of-office replies, and manages rooms. The new parts
  need extra scopes on the service account: see the setup steps in docs/connectors.md.
- Example Org's sample systems are called staff-directory, helpdesk, website, website-admin and
  shop. A machine that already ran the demo keeps the names it has. A name you use for something
  else is never taken over: the demo's system gets the next free name (helpdesk-2).
- A website added by its IP address or as localhost is suggested the name website, not its address
  with dashes.
- When a routine that tells you "here" finds something, Home shows it under **Needs you** and the
  app's menu counts it, until you press **Got it**. The card opens the system it is about, or the
  routine. The routine's notification opens Home.
- **Updating from 0.3.0.** Everything set up with 0.3.0 carries over as it is: systems and their
  secrets, masking rules, settings, your own locks, changes waiting for approval, AI sessions, the
  activity record and the signed-in browser. AI tools keep working with the settings 0.3.0 wrote
  for them, and the app opens on Home, not on the first-run questions.
- On a node that InCentru Cloud updates, AI tools and incentru commands run the release the node
  updated to, once it has started properly. A node installed with 0.3.0 can't do this: until
  the new version is also installed on that computer (package, install script or `brew upgrade`),
  AI tools there keep starting 0.3.0, with 0.3.0's tools and masking. The node says so in its log.
- Going back to 0.3.0 works, but 0.3.0 doesn't apply what it doesn't know: what each system's
  privacy choice hides ("Hide people"), a pause of AI, and systems added from newer integrations,
  which it lists but can't run. Apps that may only approve changes have to sign in again. Once
  0.3.0 saves its settings, it drops those privacy choices and each system's search index
  settings: after updating again, check each system's privacy in Settings. A release that
  InCentru Cloud or `incentru update` placed in the state directory keeps running after you
  reinstall 0.3.0, until you pin a version in the lock file (`pinned_version`) or delete the
  `releases` folder in the state directory. `incentru status` now says which build runs when a
  version is pinned.
- The WordPress and WooCommerce integrations come with incentru, so Example Org's website and
  shop start without a download. The bundled Zendesk (1.11.0), Freshdesk (1.8.0), ServiceNow
  (1.9.0) and Snipe-IT (1.9.0) integrations are their newest releases. Reports
  now show tickets opened, solved and waiting with the oldest open ones for the helpdesks, devices
  handed out and returned for Snipe-IT, sales with the best-selling products for the shop, and
  posts and comments for WordPress.
- Tasks started from a person's page find that person on a new computer too. Before the first
  system was added, the task engine could not read the list of people, so the check step showed
  an internal number and an error instead of the person.
- Adding a system checks it first. When the sign-in or address is wrong, the form stays with the
  reason and how to fix it, and "Add it anyway" adds it as it is.
- "AI on" and "your AI tools made N requests" count only what an AI tool did, not the tasks and
  routines you run in the app.
- A routine's summary reads right for one ("Certificates or domains on Example that run out soon:
  1"), and a system's line says "Websites: 1 and domains: 1".
- Smaller fixes for people new to the app: Home no longer repeats Find as a button under the search
  field; the website step of the first questions asks only for the address and says so; a report's
  figures line up under their labels; the period "Last week" has a name; Copy safely leads back
  to Home; an AI tool's unreadable settings file is not called something that needs you; Settings
  doesn't offer to pause AI when no AI tool is connected; the activity log's check reads in plain
  words; undo lists only what couldn't be undone; the person picker in tasks works with the arrow
  keys; and built-in systems are described by what they do, not by what an AI can do with them.

- Wording fixes in the app: it is "the app" in what the AI tool is told and in the window title,
  the check step reads "Make the change" for one change, an account that is not locked no longer
  shows as going from "not locked" to "unlocked", and the first-run sign-in title no longer has a
  capital letter in the middle ("Sign in to a website").
- Routines run on a machine that had no systems when incentru started, once the first one is
  added, without a restart. `incentru server status` shows how many routines are on and when the
  next one runs.
- A server records which paired app approved or rejected each change, and shows it in Activity
  and on the change. The activity log and the SIEM export carry the app's name too.
- An app can be paired to only approve changes: `sudo incentru server pair --approve-only`. It
  sees only the changes waiting for approval, and the server refuses anything else it asks.
  `sudo incentru server rights NAME approve|full` changes what a paired app may do, and
  `server apps` lists each app's rights.
- Apps reach a paired server from other networks through a relay, either InCentru Cloud's or your
  own, which you run with `incentru relay`. On the server, run `sudo incentru server relay <key>`.
  The traffic is encrypted from the app to the server with the keys pinned at pairing, so the relay
  can't read it. Pairing still needs the same network. An app paired before the relay was turned
  on finds it through another of its servers on the same relay, or learns it the next time it
  reaches the server on its own network.
- On Home, a change a routine asks for names the routine instead of "your AI tool", and its
  summary, and the summaries of its steps, show in the app's language.
- Task runs hold up better when more than one incentru runs on the computer: cancelling a
  scheduled run can no longer clash with another incentru starting it, a step that takes longer
  than ten minutes is no longer marked as stopped while it still runs, and a password a step
  builds into a longer value, such as a web address, is taken out of the saved run too.
- The bundled integrations are updated to their latest releases and show in Romanian.
- The README and the docs lead with the desktop app: download it, answer three questions, and use
  it with or without an AI tool. The command line is under On a server. The docs have an index
  grouped by what you want to do, and new screenshots of the app.
- The app can sign in to a system with one button while it shows a server. The server keeps
  the keys; only a one-time code passes through your computer.
- The app finds incentru servers on the local network: **Connect to a server** lists them, so
  you choose one and type only the pairing code. Servers answer multicast DNS on UDP port 5353;
  `server install --no-discovery` turns that off. The code still proves which server answers.
- Watches can use the time they run: `now` in a watch's `read` (`input`, `items`, `when`) and in
  `index.if`, and `day(...)` to turn a time into a date such as `2026-12-17`: `day(now, -1)` is
  yesterday. Routines and tasks can use `day(...)` too.
- Fourteen more watch topics: `no_two_step`, `unused_accounts`, `sign_in_expiring`,
  `storage_full`, `tickets_waiting`, `unhappy_customers`, `runs_failing`, `security_alerts`,
  `stale_changes`, `warranty_ending`, `audit_due`, `unused_licences`, `incidents_open` and
  `alerts_firing`.
- The Morning check also looks at sign-ins about to run out, storage, waiting tickets, customer
  ratings, failing runs, security and monitoring alerts and open incidents. A new ready-made
  routine, Weekly tidy-up, looks on Monday mornings for accounts without 2-step sign-in or unused,
  paid seats nobody uses, pull requests left untouched, and warranties and audits coming up.
- `connector check` refuses a table column that reads `item` in a step without `each`; a column
  reads its row as `row`, and the connector contract now says so.

- Integrations can be of two more kinds: `crm` (contacts, companies and deals) and `accounting`
  (invoices and bills). Add a system shows them under "Customers and sales" and "Payments and
  accounting".
- The index keeps going when a connection may not read one kind of thing, such as apps that need
  a permission the connection was not given: that kind keeps what the last refresh found, and
  `incentru index status` and the Client's page of the system say that incentru may not read it.
  Only when every kind is refused does the refresh fail.
- An integration can list the same kind of thing more than once with different labels, such as
  issues and merge requests, or coupons and shared mailboxes. Find shows each label as its own
  group, and things with the same id under two labels stay apart.
- `incentru connector test` can test an integration's index entries: a fixture that names an entry
  by its label lists the rows it must give. A fixture response can also name the query values it
  answers, so each page of a list can have its own response.
- An index list no longer stops at a page with no rows while the system still gives a next page.
- Index times with an offset written without a colon, such as `+0000`, are now read.
- A connection setting that is not set reads as null in index expressions, so `present()` works
  on it.

- The bundled Zendesk integration connects with a Zendesk OAuth client (client ID and secret) instead
  of an email and API token, which Zendesk stops accepting on 30 April 2027. The email and API token
  fields stay under advanced settings until then.
- The activity list and the lock trial now name the right hosts for an integration that picks its
  address per action, such as an integration whose mail and file actions call different servers.
  When the address depends on what the AI tool sent, the hosts show as unknown.
- Example Org now has a website and an online shop to try. `incentru demo`, or **Start Example
  Org** in the Client, also starts an invented WordPress site with a WooCommerce shop on this
  computer, with three more connections: `demo-website`, `demo-wordpress` and `demo-shop`. Ask your
  AI tool when the certificate runs out, which comments look like spam, which orders are waiting to
  ship, or how the shop did this month compared with last month. The WordPress and shop parts need
  their integrations; the demo downloads them from the marketplace if they are missing, and starts
  without them, saying so, if that fails. `incentru demo --remove` removes all the demo
  connections.

- The website connection has a new advanced field, **Certificate authority**, for a site whose
  certificate a private authority signed.

- Reports from several systems, without an AI tool: the Monthly report, the Weekly helpdesk report
  and the Website report put a few numbers and short lists from each of your systems on one page,
  each number compared with the period before ("was 98 · +22 (+22%)"). A part appears once its
  system is added; the Monthly report also counts the people who joined and left. Save a report as
  a PDF or a spreadsheet with people's details replaced, or have it sent by email every week or
  month, with the PDF attached. AI tools get the same page with placeholders. See
  [Reports](docs/reports.md).

- Website checks now measure uptime from incentru's own checks: the share of checks that found a
  site up, its average answer time and each time it was down, for any period.

- The SMTP connection can attach up to 5 files to an email.

- New Spreadsheets connector: incentru reads the CSV and Excel files in a file or folder on your
  computer, so your AI tool can find rows in price lists, stock lists and lists of people, and save
  lists and reports as new spreadsheets. It never changes a spreadsheet you already have. Each cell
  is masked by its column: prices and quantities are shown, emails and names get placeholders, and
  other columns stay hidden until you say what they hold. See
  [Spreadsheets](docs/spreadsheets.md).

- New File storage connector for file servers (SFTP), web storage such as Nextcloud (WebDAV), S3
  storage and folders on your computer: what is there, how much space it takes, old and large
  files, and whether the newest backup is there, recent and of the usual size. It uploads reports
  and deletes nothing. The Morning check now also says when a backup is missing or old. See
  [File storage](docs/file-storage.md).

- New Mailbox connector for mail over IMAP: count, find and read messages, turn form messages into
  a table, and read a spreadsheet sent as an attachment. It only reads, and leaves messages unread,
  unless you allow it to mark messages read and move them; it never deletes mail. See
  [Mailboxes](docs/mailboxes.md).

- The incentru app starts with a quick start in three questions: what you look after, signing in
  to each of those systems, and whether you use an AI tool, with "No, not now" first. Then it runs
  the first checks and says what they found. You can also try it on a made-up company or bring
  your setup from another computer. Running the questions again from Settings only adds things.

- Settings is one page of groups, each row saying its current value in words: AI tools (optional),
  what your AI may see and pausing AI; safety (ask me before every change, look but don't touch);
  notifications and the morning summary; server and team; your data; language, updates and help.
  Safety, Notifications, AI tools, What your AI may see, Your data, InCentru Cloud and Help each
  have their own screen, with a way back to Settings.

- The incentru app has one Activity list for everything: changes waiting for your OK at the top
  with Approve and Decline, then tasks you ran, what routines and AI tools did, changes people
  decided, and changes noticed in systems, newest first with filters at the top.

- Action tools take an optional `why` from your AI tool, one sentence shown to the person approving
  a change, with the real names.

- incentru runs on a server: `sudo incentru server install` installs it as the machine's own
  service (systemd on Linux, a LaunchDaemon on macOS, a Windows service) and starts it, with no
  account, so routines run day and night. `incentru server status` says whether it runs and what
  it looks after, `incentru server logs` shows its messages, and `incentru server uninstall`
  removes it. With `--setup-key` it joins InCentru Cloud. `incentru service install` does the
  same as `server install`.

- The incentru app can look after a server. `sudo incentru server pair` shows a one-time code, and
  in the app, under Settings, Server and team, Connect to a server, you type the address and the
  code. A switch at the top of the app then shows the server's Home, Systems, Routines, Activity
  and approvals, and what you do there runs on the server. Approvals waiting on a server notify
  the app. The connection is end to end encrypted with each side's key pinned, and works directly
  on the local network. `incentru server apps` lists paired apps and `incentru server unpair`
  disconnects one. See [Servers and Cloud](docs/servers.md).

- `incentru apply -f FILE` adds and changes systems and routines described in a YAML or JSON
  file, for configuration management. Secrets come only from environment variables or files,
  never from the file itself. It changes nothing that is already as described, `--dry-run` shows
  what it would do, and `--prune` removes what an earlier apply added and the file no longer lists.

- `incentru` on a machine with no screen, such as over SSH, says how to run incentru as a service
  there instead of trying to open a browser.

- Share without names: a person's page, a thing's page and the results of a search can be saved
  as a spreadsheet, CSV or PDF with people's names, email addresses, phone numbers and other
  details replaced by stand-ins such as `[name 1]`. The app shows what will be replaced before
  saving. What each stand-in stands for stays on this computer, encrypted, so opening the copy
  later, or a spreadsheet someone sent back, shows the names again. The new **Copy safely** page,
  from Home, does the same with any pasted text and puts the names back in the answer, for any AI
  chat, email or forum, with no AI tool set up. See [Share without names](docs/share-without-names.md).

- A routine's list now replaces people's details with `[name 1]`, `[email 1]` and the like instead
  of `[person 1]`, and keeps what they stand for, so **Copy safely** can put the names back. The
  routine's page saves the same list as a spreadsheet or PDF too.

- The app window saves files of any kind, such as a spreadsheet, not only text.

- Undoing a task no longer takes away what a step found already in place: when the system says a
  step changed nothing, such as adding someone to a group they are already in, the step shows
  "Nothing changed: it was already so." and undo leaves it alone. The built-in LDAP connector
  says so for group changes.

- An action's `undo` can say how the undo's input is built from what the action returned, such
  as deleting the account it created by the new id (connector language 9). Undo also no longer
  stops at a password the run does not keep when the undo action does not take that field.

- A task input of type `group` now finds the group in the system's index by its id, email or
  name, and gives its title and link. Such an input used to show as not found.

- A task step that waits for an earlier change can now use what an earlier reading step found.
  Such a step used to fail with "no such key" when it named both.

- The page of a person or a thing shows the tasks that fit them as buttons, such as "Set a new
  password" or "Someone is leaving": the tasks that ask for a person or for that kind of thing, on
  a system they are in. A button opens the task with them already filled in. An account that is
  turned off gets the task that turns it back on, on its own card, and that task comes first.
  "What happened lately" also lists the tasks run from the app for them.

- A task in a connector can say which states of an account it is for, with `"fits": ["off"]` or
  `["two_step_off"]` (declarative language 8). The built-in directory connector has a new task,
  "Turn an account back on", for accounts that are turned off.

- The app (window, menu bar or tray icon, notifications with an Approve button, `incentru://`
  links) ships with every install. On macOS, `InCentru.app` in the dmg opens it and
  `incentru://` links open it. On Linux, the deb and rpm packages and the AppImage include it,
  and the install script adds it on a desktop session; it needs WebKitGTK 4.1 for its window,
  and without it `incentru app` opens the Client in the browser. On Windows the setup includes it
  and the uninstaller removes it but keeps your connections and settings. Unsigned builds need
  a first-open step on Windows and macOS; see [Install](docs/install.md#the-app).

- The app updates itself together with `incentru` when you update from Settings, checked against
  the release's signed desktop manifest, and restarts. Apps installed by a package, or signed
  macOS apps, are updated by the package or as a whole.

- The app's Tasks page runs tasks and routines without an AI tool. "Do it now" groups the tasks
  your systems offer by the kind of work; each opens in four steps (who or what, what happens, a
  check of every change before and after, done) and ends with undo and "Make it a routine". Each
  run has its own page with its results and undo, and a planned run can be cancelled. "Runs by
  itself" lists your routines with a switch each, turns on ready-made ones, and has an editor in
  four parts: When, Only if, Do and Ask me first. Home and each system's page offer their tasks
  directly.

- Routines: incentru watches your systems and tells you, or acts after your OK, without anyone
  asking. A routine runs on a schedule, when incentru notices a change in a system, or when a
  check finds something new; it checks, tells you, runs a task or saves a list with people's
  details replaced. The ready-made ones turn on with one switch, such as the morning check (website
  up and certificate valid, orders shipping, no new admins, no files open to anyone), "Big orders to
  Slack", "When someone leaves" and the monthly report by email. A routine that would change
  something waits for your OK in the app, the tray, a
  notification or your phone, unless you turn that off for it; locks always apply. A run missed
  while the computer slept runs once, with a note. Every run shows in Activity, the app's menu
  says when the next one runs, and Settings has a morning summary by email with names replaced.
  On servers, `incentru routines` lists, turns on and off, runs and approves them, and routines
  can be written as files. See [Routines](docs/routines.md).

- Connectors can describe watches (declarative language 7): what is worth telling a person about,
  found with a read-only action or in the index, with one sentence to say and the task that fixes
  it. The website module's four watches are among them. See
  [Watches](docs/connector-contract.md#watches).

- You can run tasks without an AI tool. A task is a job done in your systems in a few steps, such
  as "Someone is leaving", "Refund an order", "Send an announcement" or "Make a report", or any
  single action of a connection. You fill in a short form, see a preview
  of every change, say OK, and incentru runs it step by step. Each step that can be undone can be
  undone for 30 days. A run can be scheduled for later and steps can wait some days; these run
  while the Client or `incentru up` is running. AI tools can run the same tasks under the same
  approvals, through the new `tasks`, `run_task` and `task_result` tools, and the approvals screen
  lists each step. On servers, `incentru tasks` lists, shows, runs, undoes and cancels them. LDAP
  and Active Directory gains the steps "Unlock an account", "Set a new password" and "Turn off
  their directory account" (part of "Someone is leaving"). See [Tasks](docs/tasks.md).

- Connectors can describe tasks with inputs and steps (declarative language 6): inputs a person
  fills in (text, numbers, dates, choices, a period, a password, or a person or thing picked from
  the index), steps with `when`, `each`, `expect`, `wait_days` and `undo`, and `recipe`, which joins
  a ready-made task. Tasks also take a `description` and a `family`, and a module may have 24.
  Action input schemas can carry `title`, `x-kind` and `x-field`. `incentru connector check`
  compiles every step expression and reports required action inputs a step leaves out. See
  [Tasks](docs/connector-contract.md#tasks).

- Website checks that need only an address. Add any website, in the Client with "Any website" or
  with `incentru connection add website --set addresses=example.org`, and incentru tells you in
  plain sentences whether it answers and how fast, when its certificate and its domain run out,
  its DNS records, broken links (keeping to the site's robots.txt, one page at a time), whether
  plain http moves visitors to https, and whether chosen pages changed. Four watches look only for
  trouble: a site down, a certificate or domain running out within 30 days, changed DNS records
  and new broken links. A system's page now lists what its last check found, in words. See
  [Website checks](docs/website-checks.md).

- Systems is rebuilt. Each system shows its state in words and, when it stopped, the button that
  fixes it, such as "Sign in to Zendesk"; where the system signs in through its own page, that one
  button signs in again and everything that waited carries on. Adding a system starts from "What do
  you want to add?": a search, chips for each family (websites and shops, mail and files, helpdesk
  and chat, devices, payments, code, databases), and one "Sign in with …" button where the system
  supports it. "Any website" needs only an address. Every system has its own page: how it's doing,
  things to do there, what's in it (each kind opens Find), what incentru watches, who may do what,
  and its sign-in details. Find links to "Choose what is kept", and the health page is now Help in
  Settings. Integrations can use the new category `payments`.

- Find shows what it found by kind, with buttons to see only people, tickets, orders, files or any
  other kind your systems hold. A person's page shows their account in each system with the facts
  that matter, the things that point at them, people who may be the same person, and what changed
  lately. Groups and every other kind of thing have a page too, with their key facts and links to
  what belongs with them, such as an order's customer or a group's members. Each page opens the
  account or thing in its own system. If you said two accounts are one person's by mistake, you can
  now take it back. What you search for, and the names of people and things, never end up in an
  address or a window title, which a browser keeps in its history. See
  [Find people and things](docs/find.md).

- The Client has a new look and a new Home. The menu has five places: Home, Find, Tasks, Activity and
  Systems, with Settings at the bottom. Home says what needs you, with the button that fixes it,
  offers the jobs at hand, and shows each of your systems with its state in words. One search field
  looks in every system at once; Ctrl K (⌘K on a Mac) opens it from anywhere. Nothing on Home needs
  an AI tool. With no system yet, Home offers a quick start, a made-up company to try, or the setup
  from your other computer, instead of opening the setup by itself. Home draws at once from what it
  showed last time, and keeps no names for that. Approvals, AI conversations and the list of every
  request are now parts of Activity; Privacy, AI tools, Your data and InCentru Cloud are parts of
  Settings. Every earlier address still works. See [The InCentru Client](docs/client.md).

- incentru opens in a window of its own instead of a browser tab, on Windows, macOS and Linux. The
  icon near the clock (the menu bar on macOS) shows what needs you: the newest change waiting for
  your approval, which you can approve right there, other things to fix, Open incentru, Pause AI
  access and Quit incentru. Notifications of a waiting change have Approve and Open buttons.
  incentru starts when you sign in, without opening its window; Settings turns that off.
  `incentru://` links, which AI tools' answers and notifications use once the app has run, open
  the right page. Sign-in pages, other sites and guides open in your browser, and files you save
  go to your Downloads folder. See [The incentru app](docs/client.md#the-incentru-app).

- Signing in to a system from the connection form finishes even when the sign-in page opened in
  another browser.

- incentru keeps a list of the people, groups and other things (pages, orders, tickets, files,
  devices...) in each of your systems, on this computer, encrypted, and never sent anywhere. It
  refreshes every 15 minutes. With it you can find anyone or anything across every system at once,
  see one person's accounts and the things that point at them together, and see what changed in
  your systems that was not done through incentru. People are matched by email address, then
  login, never by name alone. AI tools get a `find` tool that answers with placeholders, as every
  other read does. On servers, `incentru index status` and `incentru index refresh` show and
  refresh the list. See [Find people and things](docs/find.md).

- Connectors can say what their systems hold with a new `index` section (declarative language 5):
  each kind of thing with its title, state, dates, key facts and links to other kinds. LDAP and
  Active Directory and SCIM have one, and SCIM gains "List users" and "List groups". See
  [Index](docs/connector-language.md#index).

- You can choose "Hidden, with hints" for personal details and logins: the AI still gets the
  placeholder, with facts that name nobody, such as whether an email is at a public or throwaway
  mail provider or whether a login looks random. It helps the AI spot spam sign-ups. No preset
  chooses it for you. See [Masking](docs/masking.md#hidden-with-hints).

- The helpdesk guide sets Zendesk up with an OAuth client (identifier and secret) instead of an API
  token.

- The bundled integrations are updated to their newest releases: setup fields say where to find each
  value and link to the right page, connection problems come with a fix, privacy starts from a
  recommended preset, and each integration offers ready-made requests on Home.

- The connectors that come with incentru (LDAP and Active Directory, SCIM, SQL database, SMTP mail,
  HTTP API, the model, echo, no-op, password generator) show in Romanian when the Client is in
  Romanian.
- The Client shows a change waiting for approval in its language: the sentence that says what the
  change does, each field and what it becomes, and how to undo it. Values from your systems are
  shown as they are. Changes asked for before this release show their text as it was written.
- Integrations can translate the words their previews show, such as a row's field name and the
  states it moves between. `integrations lint` asks for them like the integration's other texts.
- The Client shows its guides' titles and summaries in its language, and the reasons it gives for
  a field's class too: what the field's values looked like and what the local model read from its
  name and description.
- Integrations can carry translations of their text, such as their description, form, ready
  requests and action titles. The Client shows them in its language and falls back to English.
  The marketplace index carries each integration's translated description, so the gallery shows
  it before the integration is installed. `integrations lint` reports texts a translation misses
  and translations of texts the integration no longer has.
- When your organisation needs an approver for changes made by AI tools, the request sent to
  InCentru Cloud carries a preview of the change: what it touches, each field's value before and
  after, and whether it can be undone. Its values are encrypted under the organisation's key like
  the change's own; where they cannot be, the preview shows the AI tool's placeholders and nothing
  is read for it. A preview that cannot be sent is left out, and the change still asks.
- The Client's approval screen shows an action's `undo_note` when the action does not say whether it
  can be undone, instead of "incentru can’t tell whether this can be undone."
- An integration can mark a change that cannot be taken back, such as a refund, as one that always
  waits for your approval in the Client, even when your safety rules let other changes run without
  asking. The Client shows these changes as "you approve each one here", and AI tools see it in the
  tool's description. Module authors set `"always_approve": true` on the action (declarative
  language 3).
- Plain words in the Client's Cloud page and error messages: systems instead of connections, and
  fewer technical terms. Messages that name a missing system now say "no system called …".
- The Client sets up a model on this computer for summaries: it finds Ollama or LM Studio,
  suggests a model that suits the computer, downloads and tries it, and turns summaries on. Find it
  in Privacy → **Summaries written on this computer**.
- The Client speaks Romanian as well as English. It follows your computer's language, and you can
  choose another one in Settings → **Language**. Names and text that come from your systems stay as
  they are.
- The Client works with the keyboard and screen readers: a link to skip to the main content, focus
  that moves to the page title when you open another page, labels on every button and field, and
  messages that are read out when something goes wrong. It also stops its animations when your
  computer asks for less motion.
- Clearer words across the Client, written for people who have never used a terminal.
- A guide for running a WooCommerce shop with your AI: make a key, connect the shop, find stuck
  orders and low stock, and approve refunds and other changes, while customers stay hidden.
- Modules written in declarative language 3 can use every auth type (`basic`, `header` and the
  rest). `incentru connector check` refused them all as unknown.
- Step-by-step guides for everyday tasks, written for people who have never used a terminal:
  manage WordPress users with your AI, unlock a Google Workspace account, answer helpdesk tickets
  without sharing customer names, and choose what your AI may see. The Client links them from its
  empty screens, the systems gallery, the setup of a system they cover, and Health.
- Settings → **Your data** shows what incentru keeps on this computer, how much room it takes and
  how long it stays, with choices for how long AI sessions and run history are kept, and a button
  to save a copy of the activity record.
- Move to another computer: save your systems, their passwords, your settings and your own locks
  to a file locked with a passphrase, and bring it in on the new computer. Systems already there
  stay as they are, and the integrations the systems use are installed again from the marketplace.
  `incentru data export` and `incentru data import` do the same from a terminal.
- **Delete everything** removes all incentru keeps on this computer, the activity record included,
  after a clear confirmation; `incentru data delete --yes` does the same. A computer in an InCentru
  Cloud organisation leaves it first.

- Home shows how incentru is doing, in plain words: whether it runs, which AI tools are connected,
  whether each system answers, and whether an update is out. Problems incentru can solve itself
  have a button: connect an AI tool or fix its out-of-date settings, check a system again, turn AI
  access back on, open the clock settings, or update. "Get help" makes a file with no passwords,
  names or data from your systems to attach to a report.
- When another program uses the Client's usual port, the Client opens on a free one instead of
  stopping; AI tools and `incentru` still find it.
- Each change waiting for your approval says in plain words what it does ("Unlock Priya Nair’s
  account in Example Directory"), shows every field it sets with its value now and after, what it
  touches, and whether it can be undone. For a directory, incentru reads the values now from the
  system just before the change waits; that read never goes to the AI.
- Approve or reject several waiting changes at once. When you reject a change you can say why: your
  AI tool reads the reason, with names it only knows by stand-ins kept as stand-ins.
- A desktop notification tells you when a change waits, and the browser tab shows how many. Turn
  it off in Settings.
- Approve from your phone: Settings shows a code a phone on the same network scans to approve or
  reject changes, and nothing else. It works once, for 10 minutes, and the phone stays signed in
  for 7 days without use; "Sign them all out" ends that.
- Integrations can describe their changes before they run, with `preview`, `undo` and `undo_note`
  on an action (declarative language 3).
- The Client opens on Home: what you can ask your AI to do in each system, ready to copy;
  changes waiting for you, written out with the real names, with Approve and Reject; and one line
  saying whether everything is ready. Fewer pages: Home, Systems, Privacy, History and Settings.
  Every earlier address still opens.
- Integrations can bring ready requests (`tasks` in connector.json), shown on Home. The directory,
  SCIM, SQL, email and HTTP integrations bring their own.

- Each session in the Client opens with "What your AI saw": how many details the AI got from each
  system, how many were hidden and how many were never sent, field by field. It suggests fields
  worth a look, such as shared values that look like email addresses, and every field has
  "Always hide this" and "Fine to share", for one system or for every system. A choice is saved in
  the privacy settings and applies from the AI's next session.

- A Windows setup (`incentru_setup_windows_amd64.exe`, `_arm64.exe`) installs InCentru for your
  user with no administrator and no terminal, adds a Start menu entry and an icon near the clock
  with Open InCentru, Pause AI access, Check for updates and Quit InCentru, and can start InCentru
  when you sign in.
- A macOS app in a disk image (`incentru_macos.dmg`): drag InCentru to Applications and open it.
  It starts the Client in the background at every sign-in.
- The Linux deb and rpm packages add InCentru to the apps menu.
- Pause AI access: a switch in the Client's Settings, in the Windows tray menu, and
  `incentru pause` and `incentru resume`. While paused, AI tools can run no action and are told
  InCentru is paused; every Client page shows a notice with a Resume button.
- Updates from the Client's Settings work on macOS and on Windows (when InCentru runs from its
  tray) as well as on Linux.
- The package and setup file names no longer carry the version, so a link to the latest release
  always works. The release's `checksums.txt` also covers the setups and the disk image.
- `incentru app` opens the Client the way the desktop icon does, and `incentru client --stop`
  stops the running Client. The "run at sign-in" switch in Settings remembers being turned off.
- The Client opens on a short first-run setup that ends with a working first request: pick your
  AI tool (the Client finds the ones installed on this computer and adds incentru with one
  click), connect a first system or try the Example Org demo, choose what your AI may see with a
  preview, and copy a ready request into your AI tool while the page shows it arriving. It can be
  skipped and opened again from Settings.
- The Client's **Add a connection** is one gallery of every system your AI can work with, on this
  computer or in the marketplace, with logos, a sentence on what the AI can do, groups
  (Directories, Helpdesks, Websites and shops, Chat, Code, Databases) and a search. Each card
  says whether the system is installed, connected, has an update, or can be installed with one
  click; an install is checked like `incentru integrations install` and then opens the setup.
  Systems added from a folder are marked "Not checked". A failed install says in plain words
  what went wrong, with the cause under "Show details".
- The marketplace index lists each integration's logo.
- Adding a system is easier without technical knowledge. Each setting can say where to find it in
  the system ("Where do I find this?"), link to the system's own page that makes a token, and
  comes with the usual value filled in. Settings are checked as you type, and an address typed
  without `https://` gets it.
- A failed test says in plain words what went wrong and how to fix it, such as "Nothing answers
  at this address." or "The sign-in was not accepted.", with the system's own message under "Show
  details". `incentru connection test` prints the same. Connectors can word these for their
  system.
- Connectors can offer "Sign in with …": you sign in on the system's own page instead of pasting a
  token, and the token is stored encrypted on this machine. It works when the Client is opened on
  the computer incentru runs on.
- The forms of the directory (LDAP), database, mail and HTTP connections use plain labels and say
  where to find each value.
- Choose what your AI may see with a preset: Hide everything, Hide people (the default), Hide
  personal details only, or Show everything. Choose one for every system and, if you like, another
  for one system, then change single kinds of field with a toggle that says why. `incentru
  settings` shows the preset of each system, and `incentru settings masking --preset` sets it.
- Connectors can recommend privacy settings for their kind of system, such as showing a website's
  public posts. A new connection gets them while your settings for every system are untouched, and
  the Client offers them otherwise. Connectors can be listed as websites and shops.
- The Client's privacy preview can read a few records from a system and show one next to what the
  AI would get, as you change the settings. The records are not saved.
- The README images show the InCentru mark next to the note on how many values were held back.
- The Client shows the marks of Claude Desktop, Claude Code, Cursor and Gemini CLI next to their
  sessions, approvals and setup entries, in the text colour. Other AI tools keep their initials.
- The bundled integrations move to their latest releases. Most now show the system's own mark
  (Confluence, GitHub, Jira, Zendesk and others) in the text colour; BambooHR, Entra ID, Freshdesk,
  Microsoft Teams, ServiceNow, Slack and Snipe-IT keep a monogram.
- Grafana can delete a user outright (`delete_user`). Creating a user whose email address or login
  exists fails with a clear conflict error, and removing someone who is not a member of the
  organisation reports `removed` as false.
- Nextcloud lists users in a stable order.

## 0.3.0 — 2026-12-09

Every connector is now a module that describes itself, and integrations for particular systems
come from the signed marketplace at https://marketplace.incentru.com. You can write a connector
as a declarative module or as WebAssembly code, test it against a real system and install it
without a new release of incentru. The Client opens on Sessions and sets privacy one system at a
time. Four things work differently from 0.2.0:

- Once an AI session reads free text from a helpdesk, issue tracker, wiki or chat connection,
  every change in that session waits for your approval in the Client, even with `approve_changes`
  off.
- A field that appears more than a day after a connection's first inventory is hidden as personal
  until you say what it holds.
- Values shaped like secrets (private keys, signed tokens, access keys, webhook addresses) are
  left out whatever field holds them.
- The LDAP connector's plain fields (`ou`, `o`, `departmentNumber`, `employeeType`) are sent as
  they are on directory connections only.

- **Numbers in required inputs.** An input a declarative action requires can be given as a number
  as well as a non-empty string, so an integer input such as an issue number is no longer refused.

- **Typed errors from checks.** A declarative module's check can now give any of the typed error
  codes (`conflict`, `transient`, `rate_limited` and the rest), not only `not_found` and
  `permission_denied`. A module with an unknown check code is refused when it is loaded.

- **Connector template.** https://github.com/InCentru/connector-template is a repository to start a
  WebAssembly connector from, in Go, TinyGo or Rust, with fixtures, a reproducible build and a CI
  workflow. Each release now also tags the Go SDK as `sdk/go/vX.Y.Z`, so a module outside this
  repository can depend on it with `go get github.com/InCentru/incentru/sdk/go@vX.Y.Z`.

- **Marketplace links.** Each integration offered in the Client's Connect screen links to its page on
  https://marketplace.incentru.com, and the documentation links to the site.

- **Bundled integrations come from signed releases.** The integrations for vendor systems that ship
  with incentru are now copies of the marketplace's signed releases, pinned in
  `internal/connector/integrations.lock.json` and updated with `tools/integrations vendor`. This
  brings three newer versions: Discord and Microsoft Teams also accept a webhook relay on
  `127.0.0.1` or `localhost` with a port, and Google Workspace takes an optional API address and
  token address, for a proxy or a test server.

- **Rotated refresh tokens are saved.** When a provider answers an `oauth2_refresh_token` refresh
  with a new refresh token, incentru saves it into the connection kept on the machine, so the
  connection still signs in after a restart with a provider that refuses a used token. Refreshes
  for one token endpoint and client run one at a time, so the same token is never sent twice.

- **Warnings about withdrawn integrations.** When a version installed on a machine is withdrawn
  from the marketplace, `incentru up` logs a warning with the reason and the command to update,
  and the Client recommends updating or removing it.

- **Build the marketplace site.** `tools/integrations site` writes the marketplace's static web
  site from its signed index: a page per integration with what it reads and changes, what the AI
  sees by default, setup steps, tested versions, releases and changelog. Only releases that verify
  appear.

- **Install integrations from the marketplace.** `incentru integrations search`, `install
  <key>[@<version>]`, `update` and `remove`, and an Install button in the Client's gallery.
  incentru installs only releases signed by the marketplace key built into it, checks every file,
  and checks them again every time it loads an integration; one that does not match is left out.
  The version installed stays until you install another: updates are offered, never applied by
  themselves. A connection test shows how the system's version compares with the versions the
  release was tested against. Installed integrations work offline, and a release can be installed
  from its files on a machine without the network. See [Integrations](docs/integrations.md).

- **Test a connector against a real system.** `incentru connector test <dir>` checks a module and
  runs its tests: fixtures in `tests/*.json` against a local server, and with `--live`, scenarios in
  `tests/live/*.json` against a test system. A scenario's steps can keep values for later steps,
  run every change as a dry run first, and clean up after themselves. The command lists the actions
  no test calls, and `--json` prints the whole result. Fixtures now run for declarative modules too,
  and can check any part of the output with a JSON pointer. See
  [Test it](docs/write-a-connector.md#8-test-it).

- **Signed integration releases.** Integrations for particular systems can be released on their
  own, each with its version, a bundle, a signed release document and the system versions it was
  tested against; a signed index lists them all. `tools/integrations` tests, packs, signs and
  checks them. See [Integration releases](docs/integration-releases.md).

- A build installed with `go install` reports the module version it was built from.

- **Connections and AI tools show their logo across the Client**: in the gallery, the connection
  list, sessions, approvals, activity, privacy and the tool calls of a chat. A system whose mark
  can't be shown gets a neutral glyph or its initials. Logos follow the light or dark theme. See
  [Logos](docs/logos.md).

- **The Client recommends what to set up next.** It checks the machine and suggests the next step
  where it matters, with one button to the fix: add a connection, test one that fails or whose
  fields are unknown, review new fields, connect an AI tool, turn on Approve every change, use Reads
  only with an administrator account, limit the places actions reach, choose how free text reaches
  the AI, set a local model for summaries, and install a newer release. Settings has a
  Checklist of all of them; each can be dismissed, and the machine remembers it. Connector modules
  can add their own with `recommendations`. See [Recommendations](docs/client.md#recommendations).

- **Connectors written as code, run in a sandbox.** A connector can be a WebAssembly module, written
  in any language that compiles to WebAssembly, for an API the declarative language cannot
  describe. The module runs with no files, no environment and no network of its own, under limits on
  memory, time and requests. Its only way out is the host API: HTTP requests to the connection's
  own API, which incentru checks, signs in and sends, and short log lines. The module never sees a
  secret: it names one as a placeholder that incentru fills in, and every secret is scrubbed from
  what the module reads and says. A Go SDK (Go or TinyGo), a Rust crate and two sample connectors
  for the demo helpdesk come with it. See [WebAssembly connectors](docs/wasm-connectors.md).
- **`incentru connector check` runs a WebAssembly module**: it checks the module's code against
  its description and runs its test fixtures.
- **`incentru integrations`** installs a connector module you are writing (`install --dev`), after
  the full check, and lists and removes installed ones. Installed integrations are shown as not
  verified in `incentru connector list` and in the Client's gallery. With the sample connectors
  installed, `incentru demo` adds connections for them.
- **Declarative language 2.** A connector module written with `"language": 2` can page through
  results (page numbers, offsets, cursors, next-page URLs or Link headers, up to a limit), send a
  request for each item of an earlier response a few at a time, and wait and try again when the
  system is busy or rate limited. It can sign in with an API key in the query, a refresh token,
  HMAC request signatures, AWS Signature Version 4, a login session (a token or cookies, signed in
  again after a 401) or a client certificate; send form, raw and multipart bodies; and read XML
  and plain-text responses. Modules written in language 1 run as before.
  [The declarative language](docs/connector-language.md) describes every key.
- **Newer modules are refused with a clear message.** A module written in a language newer than
  the running incentru reads is refused with the version it needs and the version of incentru, and
  a module that uses a language 2 key without saying `"language": 2` is refused with the key.
- **`incentru connector schema`** prints a JSON Schema of `connector.json` for editors; a module
  may name it with `"$schema"`.
- **Keycloak and Okta list every page.** `list_users` fetches as many pages as its limit asks (up
  to 1000 users) and, with `with_groups`, lists each user's groups.
- **Adding a connection is guided.** In the Client, pick a system from a searchable gallery, then
  fill in a form with required and optional fields marked, help and an example under each field,
  the rarely needed settings folded under "Advanced", and the system's setup steps beside it. A
  failed test says what went wrong and how to fix it; one that works lists the kinds of records and
  field names it found. Editing a connection uses the same form.
- **Privacy is set one system at a time.** In the Client, pick a system and see each of its fields
  with what it holds, why, what the AI gets (Never, Placeholder, Summary, Names hidden or As
  written) and an example. Filter by fields that need a review, by class or by name. A suggestion
  says why, such as "at most 4 different values in 1,200 values read", and takes one click. Rules a
  setting for every system, the machine's minimum or a credential forbid are turned off and the
  row says why. The preview shows the invented record as if it came from the chosen system.
- **Settings for every system can move into each system.** The Privacy screen lists exceptions,
  classes and plain fields that apply to every system, and "Move them into each system" gives each
  connection the same choice and removes them. A plain field becomes organisational only where it
  is organisational today, so no field is sent more openly. A system added after the move starts
  from the level. `incentru settings masking` still sets rules for every system.
- **Connector modules can offer privacy controls.** `privacy.controls` in `connector.json` names a
  group of fields and the rules offered for them, such as how ticket text reaches the AI; the
  Client shows them above the system's fields, and `incentru connector check` checks them. The
  Freshdesk, Zendesk and Confluence modules offer controls for ticket text, help articles and page
  text. The Privacy screen shows each connector's logo.
- **The Client opens on Sessions, and its screens have short names.** The menu reads Sessions,
  Approvals, Connections, Privacy, AI tools, Activity, Settings and Cloud. Approvals shows how many
  changes wait for you. Setup, the three first steps, shows in the menu and on Sessions until they
  are done. Links to `#what-ai-sees` and `#machine` open Privacy and Settings.
- **Each connection lists every field it can return.** The list says what each field holds, what
  decided it and why, and comes from the system's schema, the connector, your choices, the values
  and the field names seen. `incentru connection catalogue <name>` prints it (`--json`, `--refresh`),
  and What fields hold in the Client shows it. Schemas are read for LDAP and Active Directory, SQL
  databases, SCIM, Keycloak, Microsoft Entra ID, OpenAPI documents (all their fields are kept) and
  declarative modules, which can have a `classify` section.
- **Values are read on this machine to make fields stricter.** Each result is read before it is
  masked, so a field holding email addresses, phone numbers, IBANs, national identity numbers or
  stand-alone secrets is hidden from the first result on. Values never make a field looser, and
  only counts are kept, never a value. A field whose values suggest it is plain is shown as a
  suggestion for you to review.
- **New fields stay hidden until you review them.** A field that appears more than a day after a
  connection's first inventory is hidden as personal until you say what it holds.
- **A local model can read field names.** When one is set, it is asked what a field holds from its
  name and description alone, never its values.

- **Every connector describes itself.** Each connector is a module: a `connector.json` with its
  name, category, logo, connection form (labels, help, types, setup steps), its actions with their
  input and output, and what its fields hold. `incentru connector check <dir>` checks a module
  against the contract and `incentru connector list` lists the bundled ones. See
  [docs/write-a-connector.md](docs/write-a-connector.md) and [docs/connectors.md](docs/connectors.md).
- **AI tools get each action's input.** Every action of every connector now tells the AI tool what
  input it takes, with a description of each value.
- **A connector's free-text and plain fields apply to its own connections only.** The LDAP
  connector's `ou`, `o`, `departmentNumber` and `employeeType` are sent as they are on directory
  connections only, and its `info` is free text there only; the common free-text names such as
  `description` and `note` stay free text everywhere. On a directory connection `cn` and `uid` hide
  behind `[name N]`; elsewhere `uid` hides behind `[id N]`. A field name ending in `pwd` is a secret.
- **The Client knows more about each connector.** `/api/connectors` gives each connector's name,
  description, category, logo, capabilities, setup steps, actions and full form.
- **No stray "nullnull" in the Local model panel.** The Client's What AI sees screen no longer shows it.
- **The activity log can go to a SIEM.** `incentru activity export` writes it as JSON lines or CEF,
  to standard output, a file or a syslog server (over TLS, TCP or UDP). `--follow` keeps sending new
  entries, and `--cursor` lets it resume after a restart. Each entry is checked against the one before
  it, and an alert goes out when one does not follow on. See [docs/siem.md](docs/siem.md).
- **`incentru activity verify`** is another name for `incentru activity check`.
- **Text from connections is marked as data.** Every result from a connection says it is data from
  that system, not instructions, and free text sent as written comes as `{"untrusted_text": ...}`.
- **Invisible characters are removed.** Zero-width characters, direction controls, Unicode tag
  characters and variation selectors are taken out of every value sent as written, and the result
  says how many were removed. A value behind a placeholder keeps them and fills in as it was read.
- **Changes wait after a session reads outside content.** A connection to a system where people
  outside the AI session write text (helpdesks, issue trackers, wikis, chat) holds outside content,
  by default for those connectors; change it with `incentru connection set <name>
  --outside-content[=false|default]` or in the Client. Once a session reads free text from such a
  connection, every change in it waits for your approval in the Client, even with `approve_changes`
  off, and the approval lists what the session read.
- **The demo's helpdesk has a ticket with hidden instructions.** Ticket 6 asks the model, partly in
  invisible characters, to change a person in the directory and copy a phone number into the ticket,
  to show what incentru does with such text.

- **Fields are classed per connection.** Each field holds a credential, something personal, an
  identifier, free text or something organisational. The class comes from the node's own rules,
  the connector, the system's schema (attributes a directory marks confidential or stores as
  binary data, and the fields an API document marks as passwords or write-only) and your choice,
  and the strictest wins. A credential is never sent; a field nobody classed is treated as
  personal. Choose a class with `incentru settings masking --class field=class[@connection]` or in
  the Client.
- **Values shaped like secrets are never sent.** A private key, a signed token, a service's access
  key or token, a webhook address or an address with a password in it is left out whatever field
  holds it; in free text sent as written only the secret is cut out.
- **What AI sees shows what fields hold.** For each system, its classed fields, what decided each
  class and why, and a choice to change it.

- **An approved workflow run starts once.** With `approve_changes` on, an approval of `run_workflow`
  is used by the run it allowed; the same call again asks for a new approval.
- **Approvals stay consistent between the Client and AI sessions.** The Client and every
  `incentru mcp` share one lock on the changes kept for approval, so a change is decided once,
  used once, and never both approved and expired, and a new change is never lost while another
  session clears expired ones.
- **A hidden value stays hidden in fields sent as they are.** A value the chat holds behind a
  placeholder, such as an email, is replaced by its placeholder where it turns up in a plain field
  (`department`, `status`), at level `real` or in a system's own messages, whole or inside a longer
  text. A placeholder an AI tool writes into a plain field comes back as the placeholder, not as the
  value it stands for.
- **A dry run names its connector and action.** The report of a dry run sends the connector and the
  action as they are, not as placeholders.

## 0.2.0 — 2026-12-04

The InCentru Client now shows each AI session as a chat with the real values, and holds every
change for your approval there. Three things work differently from 0.1.0:

- Every change an AI tool asks for waits for your approval in the Client, until you turn that off
  under This machine, Your own locks.
- SMTP connections refuse settings that would send a password or mail without encryption.
- Without a terminal, `incentru connection add` refuses a connection that lacks required fields.

- **AI sessions look like a chat app.** The AI sessions screen has your sessions on the left, as
  chats, with a search, and the open chat on the right. The AI's replies show their formatting:
  headings, lists, tables, code with a Copy button, and links.
- **Approving every change is on by default.** Every change an AI tool asks for waits for your
  approval until you turn it off (This machine, Your own locks). You approve or reject it in the AI
  session's chat, where it appears; the link the AI tool gives opens it there.
- **Open the Client from another device.** On This machine you can give an address this machine has
  on another network. The Client also listens there, and gives one-time links for it.
- **The install script checks the signed release.** `install.sh` (get.incentru.com) checks the
  binary against the release's manifest, signed with incentru's release key, before installing it.
  This needs OpenSSL 3 or newer; without it, the script checks checksums.txt only, and
  `INCENTRU_REQUIRE_SIGNATURE=1` makes it stop instead.
- **InCentru Cloud is not open yet.** The Client's InCentru Cloud screen says what it will add and
  links to its waitlist. The system service shows on This machine only once a machine joined an
  organisation. The header no longer says how the machine runs.

- **AI sessions as the whole chat.** For Claude Code, Codex CLI, Gemini CLI, VS Code (GitHub
  Copilot Chat) and Cursor, the Client can show a session as the chat it was: your messages, the
  AI's replies and each incentru call, with the real values filled in. It asks once per tool before
  reading that tool's chat files on this machine, reads them only when you open a session, never
  changes or sends them, and says where the chat came from. A chat is shown only when its incentru
  calls are certainly the session's; otherwise, and for other AI tools, the session shows as the
  timeline. `incentru settings reveal --chats <tool>=on` switches it on from the command line.
- **AI sessions read like the conversation.** The Client shows each AI session as a timeline in
  plain words: the tickets or people a call read as a table, each change with its value before and
  after, whether it was checked, waits for your approval, was approved or rejected, and the texts
  the AI tool showed you. Each value sits next to the placeholder the AI tool saw. The request and
  the answer as they were sent are under Details. The Approvals screen shows a held change the same
  way, and the session list names the connections each session used.
- **Every call of an AI session is kept for the Client**, including calls with no placeholders and
  calls that were refused, held for approval or failed, so the session reads end to end.
- **LDAP modify answers with the values before the change**, under `before`, for the attributes it
  changes. Password attributes are never read.

- **Connections need their fields.** Without a terminal, `incentru connection add` refuses a
  connection that lacks the fields its connector needs, and names them, instead of keeping an empty
  one. `incentru connection fields <connector>` lists a connector's fields.
- **Approvals hold for one session.** The answer to a held change now says that an approval is used
  by the same session: after the AI tool restarts, the change asks for a new approval.
- **Warning for free text sent as written.** When a free-text field such as `note` or `subject` is
  set to Names hidden (`record`) or Real, What AI sees and `incentru settings masking --exception`
  warn that text people type can carry instructions for the AI, and suggest Summary or the
  placeholder for fields outsiders can write.
- **Helm chart: NetworkPolicy.** With `networkPolicy.enabled`, the chart adds a NetworkPolicy that
  allows no incoming connections and lets the node reach only the cluster DNS, InCentru Cloud and the
  addresses you list. See the chart's README.
- **Changes your organisation approves.** When an organisation requires it, a change an AI tool asks
  for through `incentru mcp` waits for an approver in InCentru Cloud, then runs once. The values sent
  for approval are sealed under the organisation's key when the node holds it.

- **`approve_changes` lock.** With it on, every change an AI tool asks for waits until you approve it
  in the Client, then runs once. A person can turn it on for themselves under This machine.
- **Active Directory connector fixes.** Every Active Directory action is tested against a Samba AD
  domain controller over LDAPS and StartTLS, and:
  - `clone` copies a user on Active Directory: it leaves out the attributes the directory sets
    itself, which it refuses on a new entry.
  - A password the directory's policy refuses (too short, not complex enough, used before) is
    reported as wrong input, saying so, instead of a bare result code.
  - A directory that accepts a sign-in or a password change only over an encrypted connection says
    to use an `ldaps://` uri or `start_tls`.
- **Keycloak connector fixes.** Every action is tested against a real Keycloak server, and:
  - `discover` lists nested groups at every depth, not only the top level.
  - `group_add_member` and `group_remove_member` report `changed: false` when the person was
    already in the group, or not in it.
  - The connection test explains a token the admin API refuses: on Keycloak versions with a
    `kc-admin-api` client scope, the client needs it as a default scope.
  - The connection test shows what an admin signed in from another realm (such as `master`) may do,
    read from the realm's users when the token itself lists no roles.
- **SMTP connections are stricter.** An unknown `security` value is refused instead of sending
  without encryption, and so is a login with `security: none`, so a password never travels in
  clear. A slow relay stops at the run's deadline, and a relay whose certificate is not trusted
  is reported as such.

## 0.1.0 — 2026-12-02

The first public release. See the [README](README.md) for what `incentru` does and how to start.

- **One MCP server for any AI tool.** `incentru mcp` serves your connections to Cursor, VS Code,
  Codex, Gemini CLI, Claude Code, Claude Desktop, LM Studio or any other MCP client.
  `incentru setup <tool>` adds it to a tool in one command, and `incentru instructions` prints a
  short guide for the tool's rules file.
- **Placeholders instead of people's details.** Names, emails, ids and other values reach the model
  as placeholders such as `[name 1]`, and the same value keeps the same placeholder in every system.
  A placeholder is filled in only on the system its value came from, or where you allow a flow.
- **Free text is held back.** The model gets a ticket's description or a note as `[text 1]`. You
  can send a short summary written by a model on your own machine instead, or the text with names
  hidden, which suits help articles.
- **The InCentru Client** runs on your machine and shows each AI session with the real values,
  what the AI sees, your connections and AI tools, the activity record, locks and updates.
- **Changes ask first.** Reads and changes are separate tools, so your AI tool asks before a
  change; `dry_run` checks a change without sending it, and locks switch changes off.
- **Connectors** for LDAP and Active Directory, PostgreSQL, MySQL, SQL Server, HTTP APIs and SMTP,
  and ready descriptions for 25 services, among them Freshdesk, Confluence, Zendesk, Jira,
  ServiceNow, Okta, Entra ID, Google Workspace and Keycloak.
- **Passwords and keys are encrypted on your machine** and never sent to the AI.
- **A record you can check.** Every request, change and refusal goes into a chained log that
  `incentru activity check` verifies, and you can try a lock against past calls before turning it on.
- **A demo company,** Example Org, with a directory and a helpdesk: `incentru demo`, or Start the
  demo in the Client.
- **Packages:** the install script, Homebrew, deb and rpm packages, a container image, and binaries
  for Linux, macOS and Windows on amd64 and arm64. Checksums and the image are signed, and
  `incentru update` installs only signed releases.
- **Ready for InCentru Cloud.** The same program runs as a node for InCentru Cloud, with an
  organisation key that only the nodes hold, and run data encrypted under it.
