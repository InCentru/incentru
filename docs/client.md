# The incentru app

The desktop app: what it shows, and how it handles real values.

The app is the way to look after your systems with incentru, with or without an AI tool. It opens in
its own window and sits in the tray (the menu bar on a Mac), starts when you sign in to your
computer, updates itself and tells you when something needs you. Where an AI tool has worked in your
systems, it also shows that work with the real values filled in. The app has four places, **Tasks**,
**Waiting for you**, **Activity** and **Systems**, and one box, **Find or do**. Wherever a system or an
AI tool appears, it carries its mark: the logo, a neutral glyph or its initials (see [Logos](logos.md)).

At the foot of the menu stand the AI tool in use and what it sees now, whether it is paused, the
button between dark and light, and **Settings**. The app looks like your computer until you press that
button, and then keeps your choice on this computer. **Settings**, **This app**, **Colours** has the way
back to **Like this computer**.

- **Find or do** opens the page **Find** with its button at the top of the menu or with **Ctrl K** (⌘K on a Mac). It
  finds the people and things of all your systems, your tasks, what your systems can do, and every page and setting.
  - Write a name, or what you mean: "contractors in finance", "new password for mei". Find says what it understood and
    what would narrow it (see [Find people and things](find.md)).
  - The arrows choose, and the chosen row stands beside the list with what can be done. Enter opens its page,
    Ctrl+Enter ticks a person, and Escape goes back to where you were.
  - Paste several names at once, one on each line or parted by semicolons or commas. incentru looks for each one,
    asks you who is meant when several fit, and leads on to what can be done for all of them.
  - The names you look for and find stay in memory. They are never written to the disk or the address.
  - Each person, group and thing has a page of its own. A page or a list of results can be saved without names, to
    send to someone (see [Share without names](share-without-names.md)). **Copy safely**, in Tasks, does the same with
    any text you paste, for any chat, email or forum, and puts the names back in the answer.
- **Waiting for you** holds all that needs you, and the menu says how many things that is, as the tray does:
  - the changes that wait for your OK, the newest first, with the real names. Showing the names is
    recorded as a reveal, and under `no_reveal` no names are shown;
  - how many changes wait on each server the app is paired with;
  - what a routine that tells you "here" found, until you press **Got it**;
  - each problem found in your systems or on this computer, with the button that fixes it. An AI tool
    that isn't connected is never listed: you don't need one.
- **Tasks** is where the app opens, and the place for everyday jobs in your systems. When your AI tools did
  the same job several times in the last 30 days and a task covers all of it, a card offers it (see
  [Jobs your AI tool repeats](tasks.md#jobs-your-ai-tool-repeats)). With no system yet, it offers three ways
  to start: **Quick start** (see [First start](#first-start)), a made-up company to try incentru on, or
  the setup you saved on another computer. Once you use an AI tool, it lists the ready
  requests your systems' integrations bring (see [Tasks](connector-contract.md#tasks)), each with
  a Copy button to paste it into your AI tool; a request that changes something says you approve it
  first when every change waits for approval. [Routines](routines.md) run tasks and checks by
  themselves; the app's menu says when the next one runs, and a change a routine asks for waits
  in **Waiting for you** like any other, under the routine's name. What a routine that tells you
  "here" found shows there too, until you press **Got it**.
- **Activity** is one list of everything that happened, newest first, grouped by day. Buttons at the
  top narrow it: **Everything**, **By you**, **By routines**, **By AI tools** and **Noticed in systems**. **Show older** reaches back 2, then 7, then 30 days.
  A line says what your AI tools did today. See Activity below. If you use an AI tool, a line
  under **Everything** says how many jobs your tasks and routines did without AI in the last 30 days,
  and about how many tokens asking an AI tool each time would have used. It opens to say how that is
  worked out, with **Copy** for a text with no names in it. See
  [What the app shows](ai-usage.md#what-the-app-shows).
- **Clients**: if you look after systems for others, **Tasks**, **Waiting for you**, **Systems** and
  **Activity** can show one client's at a time. See [Clients](clients.md).
- **Settings** is one page of groups of rows, each row with its value in words (see below).
  Every screen opened from Settings has a **Settings** link at the top to come back.

![Find: Priya Nair in the demo directory](images/app-find.png)

![A person's page: their account in each system, and the jobs you can do](images/app-person.png)

![Tasks: everyday jobs in a few clicks](images/app-tasks.png)

![A task at its check step: what changes, before anything does](images/app-task-preview.png)

![Activity](images/app-activity.png)

![Systems](images/app-systems.png)

![Settings](images/app-settings.png)

## First start

The first time you open the app, it asks three questions (`#start`). **Skip** is on each of them and opens the app;
**Finish setup** stays in Tasks until it is done or skipped, and goes on with the systems that are already connected. Beside the questions, the parts of the logo stand for your
answers.

1. **What should incentru look after first?** One field takes an address, the name of a system or an old script.

   ![What should incentru look after first?](images/first-start-what.png)

   - An address: incentru says what is there, and adds it.
   - A name, or a kind under the field, such as **a helpdesk**: choose the system and sign in. One from the marketplace is
     brought to this computer first. A link opens the step-by-step guide, when there is one.
   - A script, chosen or dropped anywhere in the window: incentru lists the systems it works with, each with its lines.
     What the script says of a sign-in is filled in, and you add the rest. The script stays in memory: a reload forgets it.

     ![The systems a script works with](images/first-start-script.png)

   - Add as many systems as you like. Sign-ins are encrypted on this computer and are never sent anywhere else.
   - **Look around first** opens Example Org, an invented company with a directory, a helpdesk, laptops, a chat, files, a website
     and a shop. While it is here, a line in Tasks says that it is invented and leads back to the questions.
   - **I have incentru on another computer** brings its setup from a file: see [Your data](#your-data).

2. **What should it do first?** The ready-made routines and tasks that fit what you connected, what your script does, or
   **Nothing yet**.

   ![What should it do first?](images/first-start-task.png)

   A routine is offered when at least one of its checks works with a system you connected. Its line names those checks.

3. **Do you use an AI tool?** The AI tools found on this computer (Claude Desktop, Claude Code, Cursor, VS Code, Codex, Gemini
   CLI, LM Studio), **Another one** (**An AI tool** when none is found), or **Not now**: everything in the app works without AI. **What you see** and **What your
   AI sees** show the same invented record both ways.

   ![Do you use an AI tool?](images/first-start-ai.png)

**Open incentru** adds incentru to the tool you picked, as `incentru setup <id> --write` does, and opens Tasks. The task you
chose stands beside it, and incentru looks once by itself: a routine is turned on and asks before each change (adding a website already turned on **Tell me when the website is down**), a task that
only looks shows its answer, and any other task is only previewed. Nothing is changed. When a routine finds nothing, it says
what it looked at. A script opens as the start of a task.

Settings, **Run the first questions again**, opens the questions once more; it only adds, and
changes nothing that is already set up. A routine you turned off stays off. While the demo runs or its connections are kept, Settings has
Stop and Remove for it. The demo starts again with the app until it is stopped.

## The pages in detail

The app draws at once from what it showed last time, then brings itself up to date. What it keeps for
that, in your browser, is the names and state of your systems, what the checks said, and counts:
never a person's name, what a change does or anything found in a system. A phone, or a browser on
another device, keeps nothing.

The other pages:

- **Waiting for you**: the page's title in the browser tab says how many things wait too, "(2) Tasks". With the `approve_changes` lock on (it is,
    until you turn it off), the changes AI tools asked for wait here. The list is on the left and the
    one you chose is next to it; in a narrow window it opens over the list. It says who asked and what
    changes, each value now and after, how long it has left, and why your AI tool asked, when it
    said why. A change waits 10 minutes for a decision, or a day when somebody else has to say yes.
  - **What you see** and **What your AI tool sees** show the same change twice: with the actual values, and with
    what the AI tool has of them. A value it doesn't have says "hidden". When both are alike, there is no such choice.
  - The steps of a task are one list. Each says what it does, in which system, each value now and after, and whether it
    can be taken back; choose that to read how. While the list is longer than the window, the answers stay at the bottom edge.
  - **Approve** lets the AI tool go ahead once, and the page says when it did and whether it worked. **Refuse** ends the
    request. **Tell it something** also ends it, and the AI tool reads your words and may ask again.
    After a task that can be undone, **Take it back** undoes it.
  - Requests of the same kind stand together as one line, such as "Unlock an account: 18 requests". One button approves
    those you ticked, once you have looked at each one that does more than its line says. If one fails, its row says why
    and the others go on.
  - A task that [stopped because too much would change](tasks.md#stop-when-too-much-would-change) shows how much it
    would change beside its last 30 runs, and each thing it would change. **Read the list again** looks again and changes nothing;
    when it is under the brake, **Run it now** runs the routine. **Leave it this time** changes nothing, **Change the brake** sets another number, and
    the last button makes all the changes, once you say yes a second time.
  - When a hidden field kept your AI tool from its work, the change offers to show it that field.
  - **How it got here** lists what the AI tool read and changed before it asked.
  - What you answered stays in the list, with your answer, until you leave the page. Nothing opens by itself: a link
    leads to the next one. A change that ended, or was answered on your phone, says so.

  ![Requests of the same kind, answered together](images/approvals-list.png)

  To show the value now, incentru reads it from the system just before the change waits (for a directory:
  the entry's account state, the attributes a change sets, or whether someone is in a group),
  with the time it read it. The read is recorded in Activity under "incentru" and its result never
  goes to the AI. When it can't read the values, it says so and shows only the new ones. An
  integration describes its own changes with `preview` (see
  [the declarative language](connector-language.md#showing-a-change-before-it-runs)); for others,
  such as a web request, the screen lists what the change sends. Below the table of a single change: whether it can be undone ("Can be undone. Set the old values back.", "Can’t be
  undone. A deleted entry can’t be brought back.", or that incentru can’t tell). Names and details are
  shown as they are, unless the owner keeps none (`no_reveal`), and opening a change is recorded
  as a reveal (how many values, never which). "See the conversation" opens the AI session that
  asked, when it is kept; its chat also has Approve and Decline on the change.

  ![A change as the AI tool sees it, and how it came to it](images/approvals-detail.png)

  What you write under **Tell it something** goes to the AI tool with its answer, so it can try something else. If they name someone the AI only knows
  by a stand-in, the AI reads the stand-in, not the name. The change then shows the words you gave.

  When a change starts waiting, the computer shows a notification, "A change waits for your
  approval", saying which AI tool asks for what kind of change in which system (never names or
  values, since a notification can show on a locked screen). Clicking it opens the change; in the
  incentru app it also has an **Approve** button, which approves that change from the notification
  and says "Approved. Your AI tool can go ahead once.". Several at once give one notification.
  Turn it off in Settings, **How to reach you**, where you can also be told by email, in a chat or on
  your phone (see [How to reach you](routines.md#how-to-reach-you)). Some computers can't show
  notifications, such as one with Linux and no desktop session.

  A change held because the AI session read outside content shows "Waits because this conversation
  read text from outside" with each system and time (the latest 10, with a count of earlier ones).
  In the session's chat, the change says which of the session's calls read such text, with links
  to them. Invisible characters in a held
  change's input, and in values filled in in a chat, are shown written out, as ⟨U+202E⟩.
- **Activity**:
  - The rows are the tasks you ran (with **Undo** when the system allows it), what your
    routines did, what your AI tools did, the changes people decided, the changes a safety rule
    stopped, and changes **noticed in systems** that were not made through incentru. **By AI tools**
    shows one row for each AI session and day: the tool, what it was for in the AI's own words, and
    what came of it. **Read it** opens the session's steps (see [Session records](#session-records)).
    **In detail** there shows the conversation, each call in plain words,
    with the real values behind the placeholders the AI tool received, shown only to the person at
    this machine (see Reveals below). The AI's replies are shown with their formatting: headings,
    lists, tables, code and links. A free text that went with a summary is shown as the original
    text next to the summary the AI got. For Claude Code, Codex CLI, Gemini CLI, VS Code and
    Cursor, a session can also be shown as the whole chat: your messages and the AI's replies with
    the real values (see Chats below). Requests of a session without a record are grouped, and **See the
    requests** lists them (tool, connection, action, whether it changed something, how many values
    were hidden; never the values).
  - At the bottom, a collapsed **AI sessions on this computer** section sets how long the real
    details of sessions are kept, whether your own messages show too, and deletes them all. A line says the activity record
    is intact, or what was changed in it.
  - A phone paired with this computer shows only the changes waiting and those answered in the last day.
  - The addresses `#activity`, `#activity/waiting` (also `you`, `routines`, `ai` and `noticed`),
    `#approvals`, `#approvals/<id>` (one change), `#sessions`, `#sessions/<id>` (the steps of one AI
    session) and `#sessions/<id>/<n>` (one of its calls in detail) open the matching part.
- **Systems** lists every system incentru looks after, each with its state in words (Working,
  Stopped or Not checked yet) and a line about it, such as "214 people and 3 groups. Listed 2 minutes
  ago." A stopped system says why in a sentence and has the button that fixes it, such as **Sign in
  to Zendesk** or **Try again**; **Why did this happen?** explains the check. Where the system signs
  in through its own page, **Sign in to …** signs in again at once, and everything that waited
  carries on. At the foot, **Start Example Org** starts a made-up company (a staff directory, a
  helpdesk that answers like Zendesk, laptops and licences like Snipe-IT, a chat like Mattermost,
  shared files, an office suite, a WordPress website and a WooCommerce shop, all invented, on this computer) to try
  things on. With more than 12 systems, or once you have a [client](clients.md), the page has
  those that need you first and the others in folded groups, with a search past 12. **Clients**
  opens your clients. With more than 40 systems, each round of checks tests the 40 tested longest
  ago.
- **Add a system** has **Add many websites**, for a list or a spreadsheet of addresses (see
  [Add many websites at once](clients.md#add-many-websites-at-once)). It asks "What do you want to add?" with a search field and chips for each family:
  Websites and shops; Mail, files and calendars; Helpdesk and chat; Devices; Customers and sales;
  Payments and accounting; Code; Databases and spreadsheets. A chip shows only when it has something in it. **Any website**
  comes first and needs only an address: incentru then checks that it answers and that its
  security certificate is valid. A system that signs in through its own page has a **Sign in with
  …** button: one press opens its sign-in page (in the incentru app, in your browser), and once you
  are signed in the system is added, checked and opened. A WordPress site and a Nextcloud need
  their address first; you then approve on their own page and copy nothing. WordPress leaves its
  page open after that: close it and come back to incentru. Where the button can't work, such as on
  a WordPress older than 7.0, the form says why and asks for the password. The others have **Set up**, which asks for
  the sign-in details, with "Where do I find this?", what to do in the system first, **Check it**
  and **Add …**. A system from the marketplace is installed first. Under the list, **Connect by
  address** connects anything with a web address and an API. The system's name, which AI tools and
  tasks use, is filled in for you and can be changed under **More**.
  Type an address in the search field, such as `example.org`, and press **See what is there**: incentru
  reads a few pages of that site and says what it is, such as "This is a WordPress site with a
  shop.". **Any website**, the systems it recognised and the parts of them are ticked, and one button adds
  them all. One approval on the site's page serves the site and its shop. A system that needs more than
  that has **Set up**, with its address filled in. One that is already added says so. incentru reads
  the address only when you press the button, and asks no other service about it.
  Type an email address and press **Set up this email** to send, and read, mail with only its password: see
  [Set up email from your address](mailboxes.md#set-up-email-from-your-address).

  ![An address typed in Add a system, and the systems found there](images/app-add-by-address.png)
- **A system's own page** is built from what its integration describes, so every system has one:
  - **How it's doing**: whether it answers and when it was checked, its version, and what the last
    check found, with **Check now**.
  - **What needs a fix**, when something does: why it stopped, what incentru may not do there and whom to
    ask, and advice. Advice about AI shows only once an AI tool is connected.
  - **What you can do**: the system's own tasks, then the ready-made ones it takes part in, then reports.
    **Everything you can do here**, folded, has every action of the system, under what it is about, such
    as orders or people, with what only looks beside what changes something. Each opens a form; a
    change shows what it will do and waits for your OK. What asks for something only a specialist
    knows, such as a query, is folded under **For experts**. While the read-only lock is on, the
    changes are greyed out.
    **Something missing? Add it** adds an action of your own, by form or with your AI tool, and lets you try it
    before you keep it. Your added actions are listed there too, with those your AI tool wrote that wait for you. See
    [Add an action it lacks](integrations.md#add-an-action-it-lacks).

    ![Everything you can do in a shop](images/app-system-actions.png)
  - **What's here**: how many of each kind of thing it holds (people, groups, tickets, pages…);
    each opens Find with that kind in that system.
  - **What incentru watches here**: the list of what's here, and each thing incentru can watch for, such as
    the website being down or new admins, with a switch and when it last looked. Turning one on makes
    a [routine](routines.md#on-one-system) for this system when no routine looks for it yet; turning it off
    leaves this system out of every routine.
  - **Settings**, folded: the client it is under, how many things to keep in the list, whether people
    outside can write text here, such as tickets or mail (once an AI session reads such text, every
    change it asks for waits for your OK, see [Outside content](connections.md#outside-content)), whether
    incentru may only look or also change things, and the **Sign-in details**: the same form as when
    adding it, where a secret that is set changes only with **Replace**. A system brought from another
    computer shows its details without changing them. With an AI tool connected, also what it sees
    and what it is told about the system. **Remove this system**, at the end, forgets its sign-in;
    nothing changes in the system itself.

  ![The directory form, with "Where do I find this?" open](images/connection-where.png)
  ![A failed test in plain words, with the details open](images/connection-test-failed.png)
  ![Signing in instead of pasting a token](images/connection-sign-in.png)
- **Privacy** starts at **Hide everything** on a new installation. A line for each system
  shows what your AI gets. Choose the line to edit it. When you add a system or your AI needs
  a hidden plain field, a suggestion says what it would get, such as "open, pending, closed".
  **Show** shares just that field on that system from the next call.
  **No thanks** stops that suggestion.
  - **For every system**: a preset of what the AI may see (Hide everything, Hide people, Hide
    personal details only, Show everything; see [Masking](masking.md#what-your-ai-may-see)).
    Other settings that apply to every system (made with
    `incentru settings masking`) are listed here: they keep applying, on top of
    each system's own choices, until "Move them into each system" gives each system the same choice
    and removes them. A field listed as identifying nobody becomes organisational only on the
    systems where it is organisational today, so the move never sends a field more openly. A system
    added after the move starts from the settings for every system.
  - **Systems**: pick a system by its connector's logo and name; a tag counts the fields that wait
    for a review. "What the AI may see from" the system offers "Same as every system" or a preset
    for it alone, what its connector recommends with "Use the recommended settings", and a toggle
    for each kind of field with the reason under it. "Field by field" opens a table that lists every field of the system's catalogue: what it holds (credential,
    personal, identifier, free text, organisational, or "As found"), why (System schema, Connector,
    You, Its values, Local model or Built in, with "N sources" when more than one speaks), what the
    AI gets (Never, Placeholder, Summary, Names hidden or As written) and an example of it. A choice
    there is for that system alone. A rule a setting for every system, this machine's minimum or a
    credential forbids is turned off, and the row says which. Filter by "Needs review" (new fields
    and fields whose values suggest a looser class), by class, or by name; fields the built-in list,
    the schema or nothing classes are folded behind "Show the N other fields". A new field has
    "Keep hidden" (personal on this system); a suggestion says why, such as "Looks organisational:
    at most 4 different values in 1,200 values read", with one button to take it. A connector can
    add its own controls above the table, such as how ticket text reaches the AI: choosing one sets
    the rule on each of its fields, for that system. The Systems screen links each connection
    here with "Fields and privacy", and `#privacy/<name>` opens a system directly.
  - **What your AI gets**, beside the choices (under them on a narrow screen; **Close** or Escape puts
    it away, and a button at the top brings it back): a live preview of a record, as it is on this
    computer and, with one press, as the AI would get it. "See it on one of your records" reads a few
    people from the chosen system, or records when it has no people (kept in the page only), and
    "Somebody else" shows the next one; otherwise the record is invented. When the system gives none, the
    page says why and what to do. Under Free text, the record's note is shown
    four ways (Placeholder, Summary, Names hidden, As written), and choosing one sets it for that
    system. Under it, "Summaries written on this computer" sets up the model that writes summaries
    (see [A local model for summaries](masking.md#a-local-model-for-summaries)). "Use another model
    server" sets any other one: saving tries it on an invented text and shows that text next to the
    summary the AI would get.
  - **Between systems**: the flows that let one kind of value go from one system to another.

  Choices are saved with Save. When an OpenAPI document is read for a connection, all its fields are
  kept with the connection, not only its credentials. See
  [Masking](masking.md#what-a-field-holds).
- **AI tools** (from Settings, Your AI tools): the tools found on this computer, each with an "Add incentru to it"
  button that does what `incentru setup <tool> --write` does, for every project or for one project
  folder, or runs the tool's own add command (`claude mcp add`, `code --add-mcp`). For any other MCP
  tool, the setup text with "Copy the setup". It can also put the
  `incentru instructions` guide in the tool's rules file (`~/.claude/CLAUDE.md`,
  `~/.codex/AGENTS.md`, `~/.gemini/GEMINI.md`, or the project's `AGENTS.md`, `CLAUDE.md` or
  `GEMINI.md`). Today's activity per tool.
  **Files your AI can work with** takes a spreadsheet, CSV, JSON or text file of up to 20 MB. You can also drop the file anywhere in
  the window. For each column it shows what kind of value it holds, how many cells are empty and how many values are different,
  with a switch for whether your AI sees the values or stand-ins. Below that you choose the systems where it may use the
  hidden values, save the file as Excel or CSV, or remove it. See [Files you give your AI tool](files.md).
- **Activity**: everything that happened, in one list: requests AI tools made (tool, connection,
  action, whether it changed something, how many values were hidden; never the values), what your
  routines did, and what the safety rules refused.
- **Settings**: one page of groups of rows. Each row shows its value in words; a switch that your
  organisation has set shows "Set by your organisation" and can't be changed here.
  - **AI tools (optional)**: **Your AI tools**, **What your AI may see** (the Privacy screen) and
    **Pause AI access** (a switch).
  - **Safety**: **Ask me before every change** and **Look but don't touch** (switches), and **More
    safety rules**, which opens the Safety screen (`#safety`) with every rule in force, who set it, and
    your own.
  - **Telling you**: **How to reach you** opens the screen that says where you hear about what can't
    wait and about the rest (see [How to reach you](routines.md#how-to-reach-you)). It also has
    approving from a phone and opening the app from another device (see below).
  - **Server and team**: **Run on a server**, and **InCentru Cloud**.
  - **Your data**: **Back up or move**, and **What incentru keeps** (see [Your data](#your-data)).
  - **This app**: **Language** (a list in the row), **Start when I sign in** (a switch, in the
    desktop app only), **Updates** (checks, and offers **Install the update** and [**Update everything**](integrations.md#update-everything)), **Check for updates
    automatically** (a switch), **Help** (opens
    Health and help) and **Run the first questions again**. On a machine that joined an
    organisation, also the system service (installing it needs an administrator, so the app shows
    the command). Stop and Remove for the demo show while it is kept.
- **InCentru Cloud** (from Settings): InCentru Cloud is not open yet. The screen says what it will add, with links
  to its page and its waitlist.

It is not InCentru Cloud and runs no actions. Nothing else starts it (`up`, the service and the Helm
chart never do).

## Tasks and routines

On this computer, **Tasks → Start from a script** accepts a file or pasted text, and a script file
dropped anywhere in the window starts there too. Review what the AI will see, correct the stand-ins
and choose connections. **Hand it to your AI** copies a request for any AI tool. With a connected
tool the button names it and keeps the copy for it to read, and **Copy it for another AI** copies the
request. The page then waits for the task, and shows its steps with the lines each comes from. [Walk through an
example](guides/replace-a-script.md). This page is unavailable when viewing a paired server.

**Tasks** is one table: each task's name, the script it took over from, when it runs, its last 14 runs and how the last one
ended. The more a run changed, the higher its bar. An amber bar is a run that stopped itself, and an outlined one a run that did not work. What waits for you is above the table.
**By themselves** shows your routines, with the ready-made ones under them. **When you run them** shows the others, then
everything your systems offer, grouped by the kind of work, and **Check-up**, which tells what to fix on a website or in a
system (see [Check-up](check-up.md)).

Choose a task to open it beside the table. The arrow keys go from one task to the next, Enter opens it and Escape closes it.

- It shows the steps, when the task runs, its [brake](tasks.md#stop-when-too-much-would-change), the systems it works on and where
  its result goes. A routine has its switch there.
- **Check now** looks at what the task would do and changes nothing. **Do these changes** then makes exactly the changes it
  showed, step by step, and **Take back** undoes them where that is possible.
- A task that needs something from you first, such as a person, opens on its own page with **Fill in and check**. There you can
  leave some of the changes out, and a task that works through a table takes
  [a file or pasted rows](tasks.md#give-a-task-its-rows).
- **Change** opens the task or the routine to edit it.

The page of a run says what changed, by kind, with what didn't work first. Open a thing to see its values before and after.

**New task** makes a task from steps you choose or from what you did lately, makes a routine, or opens a task from a file
([Making your own](tasks.md#making-your-own)). **Written by your AI tool** is there when an AI tool wrote a job for incentru:
save it to run it again without the AI tool ([Jobs an AI tool writes](tasks.md#jobs-an-ai-tool-writes)). None of this needs an
AI tool.
See [Tasks](tasks.md) and [Routines](routines.md).

## Guides

Step-by-step [guides](guides/README.md) open from the app: **Help** in Settings lists them all, each with a
line on what it is for. When the first start asks you to sign in to a shop, Google Workspace,
Microsoft 365 or a helpdesk, a link opens the guide for it. **Privacy** links to the one on what your AI
may see. They open on the web in a new tab.

## Its own window

Installed as an app (`incentru-tray`, beside `incentru`), incentru opens in a window of its own
instead of a browser tab: one window, which keeps its size for next time. Closing it hides it;
incentru keeps running, with an icon near the clock (the menu bar on macOS). Opening incentru
again, from the apps, a link or the icon, brings the same window back. The window shows only
incentru's own pages: other sites, guides and sign-in pages open in your browser, and files you
save, such as your setup or a diagnostics file, go to your Downloads folder.

![incentru in its own window](images/app-window.png)

The icon's menu shows what needs you:
- How many things need you, or "Nothing needs you right now.".
- The newest change that waits for your approval: who asks, what it does, **Approve** and **See
  details**.
- Up to three other things, such as "1 more change waits for your OK" or a system to sign in to
  again; each opens its page.
- **Make what I copied safe** and **Put the names back in what I copied**, for a text you copied in
  any app. See [From any app](share-without-names.md#from-any-app-the-menu-or-a-shortcut).
- **Open incentru**, **Pause AI access** (a checkbox, see below) and **Quit incentru**, which stops
  incentru until you open it again.

The app shows the notifications (see Activity above), with **Approve** for a single change and
**Open**. On Windows and Linux a click on the icon opens the window; on macOS it shows the menu.

`incentru://` links open the app at a page: `incentru://approvals/<id>`, `incentru://find`,
`incentru://settings` and so on, or `incentru://open`. Links from AI tools' answers and from notifications are of this
kind once the app has run on this computer, and the app's address otherwise. `incentru://on/<server>/approvals/<id>`
opens a page of a [server the app is paired with](servers.md#links-from-an-ai-tool-on-the-server). A link only ever
opens a page; nothing in a link can approve a change, except the notification's own Approve
button, which works once, for that change, within 30 minutes. `incentru://connect/<key>`, the button on an
integration's page at [marketplace.incentru.com](https://marketplace.incentru.com), opens the form that adds that
system. When its integration is not on this computer yet, the page offers it, and gets it only once you press **Set up**.

On Linux the window needs GTK 3 and WebKitGTK 4.1 (`libwebkit2gtk-4.1-0` on Debian and Ubuntu,
`webkit2gtk4.1` on Fedora, `webkit2gtk-4.1` on Arch Linux); without them `incentru app` opens the app in the browser. Where the
desktop shows no tray icons (GNOME without the AppIndicator extension), the window and the
notifications still work. On Windows the window uses WebView2, which comes with Windows 10 and 11.
Where it is missing, the app opens in the browser and a notification says so; install the
[WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/) and choose **Open incentru** again to get
the window.

## Pause AI access

While AI access is paused, AI tools can run no action: they get a message that InCentru is paused.
Turn it on with the **Pause AI access** switch in Settings (under AI tools), the app's menu, or
`incentru pause`; `incentru resume` ends it. While it lasts, every app page shows a notice with
a Resume button.

## Your data

**Settings → What incentru keeps** shows what incentru keeps on this computer, how much room each part takes
and how long it stays. Everything is in the state directory the page names.

- **Your systems and settings**: the connections, with their passwords encrypted under the
  computer's local key, the privacy choices and your own safety rules. Kept until you remove them.
- **AI sessions**: the steps of each session, for a year, and what the AI tool saw, so its answers can be read with the
  names and values filled in. Choose how long what it saw is kept (not at all, an hour, a day, a week or 30 days), or
  delete all of it now.
- **Changes to approve**: each waits 10 minutes; decided ones are kept for a day.
- **Activity record** and **Refused by your safety rules**: they keep the latest 2 MB each (the current
  file and one older file of 1 MB). Their entries are chained, so they can't be shortened or edited
  here; **Save a copy** downloads the record as it is kept, older entries first, which
  `incentru activity check` can still check. The size of the activity record includes the names of the
  actions AI tools ran in the last 35 days, kept to notice
  [jobs they repeat](tasks.md#jobs-your-ai-tool-repeats).
- **Run history**, on a computer in an InCentru Cloud organisation: how many days and megabytes.
- **Downloads**: updates and the marketplace's list.

### Move to another computer

**Save your setup** writes `incentru-setup-<date>.incentru`, encrypted with a passphrase of at least
12 characters that you choose. It holds the connections with their passwords, the privacy
choices, the local model and its key, your own locks, the tasks and routines you made, the actions you added to
integrations and the list of integrations the connections use. It leaves AI sessions, activity and refusal logs (including files set aside), approvals, run history and an organisation's
membership on this computer. Without the passphrase no one can open the file, not even you.

On the other computer, **Bring a setup in** (also offered on the first-run page, as "Bring my setup from another computer") opens
the file with its passphrase and shows what will change before anything does:

- Systems already there, by name, stay as they are; the others are added.
- The settings and your own locks come along only when the computer has no systems yet.
- Integrations the added systems use are installed from the marketplace. One installed from a
  folder is listed to add again by hand.
- Tasks and routines already there stay as they are; the others are added. Routines come in turned
  off, unless you tick **Turn its routines on here**, so that they don't run on two computers.
- Actions you added to integrations come along, listed as not checked by incentru. One already there stays as
  it is, and a computer that belongs to an organisation takes none.
- The passwords are encrypted again with the new computer's own key; keys never move.

The same works from a terminal with `incentru data export <file>` and `incentru data import <file>`
(`--preview` only shows what would change, `--routines-on` turns on the routines that were on).
To copy your setup to a server the app is connected to, use
[**Copy my setup**](home-server.md#move-your-setup-there) instead.

### Delete everything

**Delete everything** removes everything incentru keeps on this computer, including logs set aside,
after you tick "I understand this can't be undone". Your AI tools stay set up to use
incentru, and the open app stays open. AI access is paused while the files go; an AI tool
that calls right after starts a new activity record. On a computer in an organisation, leave the
organisation first: it keeps track of the activity record, so a deleted record would look like a
changed one. When the system service holds the state directory, only an administrator can delete
it. From a terminal: `incentru data delete --yes`.

## Work in progress

Run `incentru status` against the same state directory as the running program to see current work
and what is due next. The Client, the server and AI sessions share this information on this machine.
The Client API requires a full session and, where rules are in force, permission to manage the machine.

In the app, the line at the foot of the menu says what runs and how far it is, on every page. When several
things run, it names the one that began last and says how many more there are. When nothing runs, it says since when
everything has been read. Press it for **What incentru is doing**: what runs now, for whom and since when, with
**Stop** where stopping does no harm, what just ended, and what comes next by itself.
A page that waits for more than a moment says the same: what for, in which system and how far.

- `GET /api/doing` returns `now`, `just`, `next`, `problems` and a `revision`. Send that revision as
  `GET /api/doing?after=…` to wait for a change for up to 20 seconds. The answer is a fresh view.
- Each entry in `now` has an `id`, a description (`what`), who asked (`who` and `asked_by`), when it
  began (`since`), a `count` and whether it is `stoppable`. A task shows its current `step` and
  `system`. A list counts rows read so far. A task counts the current step, a task
  for a list its rows, and an update of integrations the current one. A `total` appears only when known.
  `of` names what is counted: `person`, `group`, `thing`, `row` or `step`.
- `read` is when the list read longest ago was read, so every other one is newer. It is missing while one has
  never been read.
- Send `{"id":"…"}` to `POST /api/doing/stop` to request cancellation of a stoppable entry.
  To read a stopped list again, use the usual `POST /api/index/refresh` with `{"system":"…"}`.
  Lists that were read whole before the stop are kept, and the one it was at is read from its start.
  Manage changes through the task.
- `just` describes recent activity, with `when`, a `state` (`finished`, `refused`,
  `waiting` or `failed`), the same in words (`outcome`) and the duration in `took_ms` if measured.
  In `next`, a time is when work becomes due. Checks that depend on opening the app may have no time.
  The `problems` table gives each problem a title and a suggested fix in the requested language.

Only work with a live writer appears. The descriptions use setup names and can include words typed in
Find. They contain no rows, action arguments or system replies. This view is not available through MCP.

## Comparing systems

`GET /api/compare/person/{id}` and `GET /api/compare/thing/{ref}`, with the ids `GET /api/find` gives,
[compare what each system says](find.md#compare-systems) of one person or thing:

- `several` is false when only one system has it; there are no `lines` then.
- `systems` say for each system whether it was `found`, `not_found` or is `not_known`, whether the account is
  `on` (`null` when that is not known), when it was `updated`, when incentru read it (`read_at`) and which system
  its details are `synced_from`.
- `lines` have a `state`: `same`, `different`, `only_in` when some systems have the detail or the group and
  others do not, or `not_known`. Each of the `values` is `known`, `empty` or `not_known`, or for a group `in`,
  `out` or `no_group`.
- A value has `can` when incentru can change it there, and `writers`, a sentence for each scheduled task that sets it
  too. A system that was just changed is `reading` until its list was read again.
- `task` is the [task](tasks.md#bring-someone-up-to-date) that makes the systems agree, when something can be changed. Its inputs
  are `person` or `ref`, `right` (the name of a system) and `details` (each the `detail` of a line).
- `alone` are the details only one of the systems has, and `said` the answers a person gave.

`POST /api/compare/pairs` saves what a person says is the same and answers with the new comparison. It takes
`person` or `thing`, and `what`: `value` (the values of a `line` mean the same), `apart` (the detail of a `line`
at a `side` is another one), `detail` (`a` and `b`, each a `side` and a `fact`, are the same detail), `thing`
(`other` is the ref of the same thing in another system) or `forget`, with the `id` of an answer to take back.
Under [rules](rules.md) only the owner of the computer may save an answer, or on a server who manages it.

## Asking the systems for a name

The lists Find reads can be an hour old or more. When nothing in them fits a name, Find asks
the systems themselves, all at the same time. The Client API does it with:

- `POST /api/find/ask` with `{"q":"ana popescu"}` starts it and answers at once. `systems` can name the
  ones to ask; without it, every system the person may see is asked. Of a longer search, only the name is
  asked for: `query` says what.
- The answer has an `id`, a `revision`, `done`, and each of the `systems` with its `state`: `asking`,
  `found`, `none`, `failed` or `cannot`, for a system whose integration does not say how to look for a name
  ([`find`](connector-language.md#index)). `what` and `says` are sentences to show, `took_ms` is how
  long the answer took and `problem` says why a system did not answer. Each system has 8 seconds, and
  one that is silent does not hold up the others.
- `GET /api/find/ask/{id}?after=<revision>` waits up to 20 seconds for the next answer.
  `POST /api/find/ask/{id}/stop` with `{}` stops it.
- What a system names is in its list from then on. `GET /api/find` marks it with `new`: the system, and in
  `made` when it was made, if the system says so. The mark goes when the list is next read.

The questions are also in `GET /api/doing` while they are under way. An AI tool's `find` never asks the
systems: it has their own actions for that.

## Health and help

**Help**, in Settings (also `#health`), opens **How incentru is doing**: four rows, each with a tick when all is well and an
exclamation mark when something needs you.

- **incentru**: it runs, and which version. It also says when AI access is paused, when this
  computer's clock is more than five minutes off (sign-ins and secure connections fail then), when
  phone access is off because another program uses its address, and when another program used
  incentru's usual port so the app opened on another one.
- **AI tools**: which tools are connected, and which have used incentru. It spots a tool that isn't
  connected yet and a tool whose settings point to another copy of incentru.
- **Your systems**: whether each system answers. It tells a system it can't reach (switched off, or
  another network) from one that no longer accepts the password or token.
- **Updates**: whether a newer version is out, or that the automatic check is off.

Problems incentru can solve itself have a button: **Fix it** or **Connect** writes the AI tool's
settings, **Try again** checks a system again, **Turn AI access back on**, **Open clock settings**
and **Update now**. Others link to the page where you fix them, such as **Sign in again** on the
system's page. Waiting for you and Systems show the same problems, each with its button.

The checks that reach your systems and the internet run when you open Waiting for you or Systems and at most every ten
minutes after that, and when you click **Check again**. Without internet access, the clock and
update rows say nothing is wrong rather than guess. The same goes for the clock when the automatic
check for updates is off.

Below the rows, the guides are in one list with a line on each, and **Report a problem** opens the place to report one.
**Copy details for a bug report** puts a short text on the clipboard to paste into a report:
incentru's version, this computer's system, how incentru runs, the AI tools by kind and
whether they are set up, each system as `system 1`, `system 2` with its connector and whether it
answers, and which Health rows need attention. It holds no passwords, tokens, addresses, names,
paths or data from your systems.

## Updates

In Settings, **Updates** checks the latest release's signed manifest. On Linux, macOS and Windows
(when incentru runs from its app) **Install the update** downloads the new version, checks that
it is genuine and restarts InCentru. When only the app's window is older than the rest, it brings the
window along. On a machine that joined an organisation, updates come from
the organisation instead.

While the app runs, it also looks for a newer version by itself, at most every ten minutes, and compares
the computer's clock with the release server's. **Check for updates automatically**, in Settings, turns
both off. **Updates** still checks when you open it, and **Check again** in Help then leaves both out.

## Starting at sign-in

The incentru app starts when you sign in, without opening its window, so it can tell you when
something needs you. Settings, **Start when I sign in**, turns that off and on again;
incentru remembers your choice.

![Start incentru when you sign in, in Settings](images/app-start-at-sign-in.png)

Without the app, opening incentru from the apps starts the app in the background at every
sign-in, and the switch under **Running in the background** turns that off. `incentru app` does what the desktop icon does: where the app is installed, it opens the app.

## Language

The app shows its text in your computer's language when it speaks it: English and Romanian
today. To choose another one, open Settings and pick it in the **Language** row; the choice is kept on
this computer, and desktop notifications use it too.

Some text stays as it comes: the names of your systems, what an integration calls its fields and
tasks, and messages that a system or your AI tool writes. To add a language, see
[Translating the app](translate.md).

## Accessibility

- Everything works with the keyboard. Press Tab from the top of a page to find **Skip to the main
  content**; when you open another page, focus moves to its title.
- Buttons, fields and icons have names that screen readers read out, and problems are announced
  when they happen.
- Text and controls keep enough contrast in the light and the dark theme.
- When your computer asks for less motion, the app stops its animations.

If something in the app is hard to use with a keyboard or a screen reader, please open an issue.

## With an AI tool

Everything below applies once an AI tool works on your systems through incentru. Without one, the app
needs none of it.

### Recommendations

The app checks how this machine is set up and recommends the next step where it matters: on
Activity while there is no AI session, on the page of the system concerned and on Privacy, and as
advice on each system's page. Each recommendation has one
button that opens the fix. It recommends:

| When | Button opens |
|---|---|
| there is no connection | Add a system |
| a connection failed its last test (tests run while the app runs) | the connection |
| no AI tool has used incentru and none has it in its settings | Your AI tools |
| incentru does not know a connection's fields yet: nothing read its schema or results, and it was not tested | the connection |
| a connection has new fields nobody reviewed | Privacy, at that connection |
| Approve every change is off | Safety, in Settings |
| Reads only is off and a connection signs in with an administrator account (`admin`, `root`, `Administrator`, `cn=admin,...`) | Safety, in Settings |
| a free-text field of a connection reaches the AI as written | Privacy, at that connection |
| a connection reaches a host on the internet and Only these places is off | Safety, in Settings |
| some free text is to be sent as a summary and no local model is set | Privacy |
| the last update check found a newer release (not on a node that joined an organisation) | Updates, in Settings |

A connector module can add its own, about one of its connection settings
([Recommendations](connector-contract.md#recommendations)). Dismiss hides a recommendation; this
machine remembers it in its settings. The
checks look only at this machine's settings, locks and files: they connect to nothing.

### Session records

Each `incentru mcp` process is one AI session, and incentru keeps a plain record of it: which AI tool it
was, when it began and ended, what it was for, and its steps in order. A step says what the AI tool looked
up or read and how many it found, what it tried, what was refused and why, what it asked to change, who
said yes or no, what changed, and what was taken back. Many equal steps in a row are one step with a
count.

- **No values.** The words come from the integrations' names for their actions. What a step was about is
  kept as placeholders. The session page fills in the real values while they are kept (see Reveals), and
  shows the placeholders after that.
- **What it was for** is one line from the AI tool, marked as the AI's own words. The server's
  instructions ask it to write the line without anybody's name. incentru keeps the line as it was written,
  for you, and a second copy in which it hides the values the session knows and what looks like personal
  data or a secret. A name that incentru does not know can stay in that copy. With the `no_reveal`
  lock, or when no real details are kept, only the second copy is kept.
- **Not in it**: what you and the AI tool wrote to each other.
- **Where**: `ai-sessions/<session id>.log` in the state directory, encrypted with the machine's
  local key. Records are kept for 365 days and 64 MiB at most, and the oldest go first. They are kept also when
  no real details are. **Delete** on a session deletes its record and its details, and so does Delete all.
- **An organisation can collect it**, without the values, only with a setting its administrators sign. The app then says so
  on every page. See [When an organisation collects AI session records](oversight.md).
- **A record, not a proof.** It tells what went through incentru, for the person it is about. Someone who
  can write to the state directory can delete it. The [activity log](#checking-the-records) is the
  one whose entries are chained.

### Reveals

The AI model gets placeholders and never a value. The person at the machine can still see what the
AI tool found or proposes, with the real values, in the app.

Every call of an AI session is kept on this machine for as long as you choose, including
calls that held no placeholder, calls that were refused, held for approval or failed: the call as the
AI tool sent it, the answer it got (with placeholders), the target system's own message about a
failure (which the AI tool does not get), and the real values behind exactly those placeholders.
Each line is encrypted (AES-GCM) with the machine's local key (`local.key`), bound to its session,
and written to `reveal/<session id>/` in the state directory (files 0600, directories 0700).

- **Links.** A result that hid values carries a second text part with a link to that call in the
  app, such as `http://127.0.0.1:7437/#sessions/xhnyje4d/1`, and the AI tool is told to offer it
  to the person. A dry run of a change says the person can check the change with the real values
  before approving it. The link holds only a session id and a call number: it means nothing on
  another machine and opens nothing without an app session. On a server, the link opens
  [the paired app](servers.md#links-from-an-ai-tool-on-the-server) instead.
- **`show_user`.** A read-only tool, listed only while reveals are on. It takes `text` (up to 32 KiB,
  with placeholders) and an optional `title`, keeps the text for the app and returns only a link.
  An AI tool uses it to put a plan such as "Set [name 1]'s manager to [name 2]." in front of the
  person with the real names. When the text holds something shaped like a placeholder that the
  session never gave, such as `[order_number 1]`, the page is kept, and the answer names it and says
  that the person sees it as it is written.
- **AI sessions on this computer**, at the bottom of Activity, has a keep-for control for the real
  details (Off, 1 hour, 1 day, 1 week) and Delete all. **In detail**, a session reads like the conversation, oldest first: the texts shown with `show_user`
  are the narrative, and each call is one entry in plain words with the real values, such as
  "Read 4 tickets where status is open" with a table of the tickets, "Found 3 people in
  staff-directory" with the people found and what was looked for, or "Changed Jonas Berg's manager".
  A change shows one row per field with the value before and after: the value the directory held
  just before an LDAP modify, or the value an earlier call of the session read, marked "as read at"
  its time. Its status says whether it was only checked (a dry run, with what the check found), is
  waiting for your approval (with a link to it), was approved, rejected or expired, or is done.
  Errors show the system's answer and its own message. "Show what the AI saw" puts the
  placeholder the AI tool saw, such as `[name 2]`, in place of each value, and back again; the value
  stays in its tooltip. Each entry says how many values the AI saw as placeholders and how many free texts were held
  back, and its Details show the request and the answer as they were sent, with placeholders and
  with the real values: nothing else on the screen is raw JSON. "Read a text from the AI tool" fills
  in any pasted text that holds placeholders with that session's values. Each session can be
  refreshed or cleared.
- **Chats.** For AI tools that keep their chats on this machine, the app can show a session as
  the whole chat: your messages, the AI's replies, and each incentru call as its timeline entry,
  with the real values filled in. It reads these tools' own chat files:

  | AI tool | `--chats` key | Chats read from |
  |---|---|---|
  | Claude Code | `claude-code` | `$CLAUDE_CONFIG_DIR/projects`, else `~/.claude/projects` |
  | Codex CLI | `codex` | `$CODEX_HOME/sessions`, else `~/.codex/sessions` (and `archived_sessions`) |
  | Gemini CLI | `gemini-cli` | `~/.gemini/tmp/*/chats` (`$GEMINI_CLI_HOME/.gemini` when set) |
  | VS Code (GitHub Copilot Chat and other chat agents) | `vscode` | `User/workspaceStorage/*/chatSessions` and `User/globalStorage/emptyWindowChatSessions` in VS Code's and VS Code Insiders' user data folder (`~/.config/Code`, `~/Library/Application Support/Code`, `%APPDATA%\Code`) |
  | Cursor | `cursor` | the database `User/globalStorage/state.vscdb` in Cursor's user data folder, opened read-only |

  It is off until you allow it, for each tool: in a session of that tool the app asks once
  ("Show chats from …", or "Not now"), **AI sessions on this computer** has a checkbox per tool, and
  `incentru settings reveal --chats claude-code=on,codex=off` sets it, after which `incentru
  settings` names the tools on its `reveals:` line. The app runs as you, so it reads the same
  folders, unless you set a variable such as `CLAUDE_CONFIG_DIR` only in your shell. It reads them
  only when you open a session: they are never changed, copied or sent anywhere, and the chat
  names the file it came from. The AI tool is known by the name its MCP client gives
  (`claude-code`, `codex-mcp-client`, `gemini-cli-mcp-client`, `Visual Studio Code`, `cursor-vscode`).
  A chat is shown only when it is certainly the session's: its incentru calls (the AI tools name
  them after the MCP server, such as `mcp__incentru__search` or `mcp_incentru_search`, so the
  server must be set up under the name `incentru`) are the session's calls, with the same input,
  in the same order and within two minutes of each other, and the app links in the answers name
  the session. When no chat fits, or more than one chat or session does, the session shows as the
  timeline. One session can span several chats (after `/clear`), shown in order; calls of the
  session that are in no chat, such as a subagent's, show with "Not in this chat". A placeholder
  in a message is filled in only when this session gave it out by then; others stay as they are.
  These chat files are the tools' own and change between versions: what the app cannot read
  shows as the timeline. Other AI tools, and chats in a web browser, show the timeline.
- **Keep time.** 24 hours by default. `incentru settings reveal --keep-hours N` sets it (0 to 720; 0
  switches reveals off and deletes what is kept), `incentru settings reveal --clear` deletes
  everything kept, and `incentru settings` prints a `reveals:` line (`kept 24 hours` or `off`).
  Expired files are deleted when `incentru mcp` starts and by the app.
- **Record.** Every reveal is written to `activity.log` as an entry for the tool "incentru Client",
  with `"reveal":"session"` (a session was opened), `"reveal":"chat"` (a session was shown as its
  chat), `"reveal":"text"` (a pasted text was filled in), `"reveal":"approval"` (a change waiting for
  approval was shown) or `"reveal":"job"` (a [job an AI tool wrote](tasks.md#jobs-an-ai-tool-writes) was shown)
  and `"revealed": N`, the number of distinct values shown, never the values. These entries do not
  count as AI requests in the app's figures for today.
- **Lock.** The `no_reveal` lock (see [Locks](locks.md#locks)) switches reveals off for the machine's owner.

The app shows values only from what AI tools received as placeholders; it does not read
connections' data itself.

#### What your AI saw

At the top of each session, "What your AI saw" says how many details the AI got from each system,
how many were hidden and how many were never sent, field by field. For each call, `incentru mcp`
counts what it did with each field's values (shared, hidden behind a stand-in such as `[name 1]`,
shared with the names in it hidden, summarised, or never sent) and keeps those counts with the call,
sealed like the rest of the line. Only field names and counts are kept, never values. A value
nested inside a field counts under that field. In a long list, only the rows the AI got count.

Below it, a session whose calls read more text than reached the AI tool says how much of each, in
characters. The line opens to say what is counted. See
[What the app shows](ai-usage.md#what-the-app-shows).

![What the AI saw in one session, by system](images/session-review.png)

**Worth a look.** Up to two corrections are suggested, never for a field you already chose, one
your organisation's minimum decides, or a password or key:

- **Always hide this**, when values the AI got as they were looked like personal details, judged on
  the whole value: email addresses, phone numbers, bank account numbers (IBAN) or national identity
  numbers. For example: "9 of the values your AI saw looked like email addresses."
- **Fine to share**, for a hidden field that holds a plain detail such as a status or a date.

Fields that hold personal details, identifiers, passwords or keys are never suggested for sharing.
"No thanks" declines sharing a field. "Not now" sets a suggestion to hide one aside until the page is reloaded.

**Change.** Every field has a **Change it** button. Its menu has two choices, each for one system or for
all of them:

- **Always hide this** gives the field a stand-in.
- **Fine to share** sends the field as it is, or, for free text, with the names of its record
  hidden.
- **Only on** a system sets the field's own choice for that system. It cannot loosen a choice made
  for every system; change that one for every system instead.
- **On every system** sets the field's choice for every system and replaces its choices on each one.

A choice is saved as the field's own choice in the privacy settings, where it appears under
Privacy, Field by field (see [Masking](masking.md)). The machine's minimum still applies, and
passwords and keys are never shared. A change applies from the AI's next call, even in a running session.

![Changing what the AI gets of one field](images/session-review-change.png)

`incentru mcp` keeps a log of what AI tools ask, `activity.log` in the state directory: the tool's
name, the connection and action, whether it was a change, and how many values were hidden. It holds
names and counts only, never inputs, results or values, and moves to `activity.log.1` at 1 MiB. The
app's counts come from it. Each line is numbered and holds the SHA-256 of the line before it; see
[Checking the records](#checking-the-records).

```sh
incentru                        # opens the app, starting it in the background if needed
incentru client --install       # runs it in the background for you, from now on and at sign-in
incentru client --uninstall     # stops and removes it, and signs every browser out
incentru client                 # runs it in this terminal, until Ctrl-C
incentru client --no-browser --port 8765
```

The install script and `incentru setup <tool> --write` set the app up to run in the background
for your user: a systemd user service on Linux (`systemctl --user status incentru-client`), a launch
node on macOS, and a sign-in entry on Windows. Where there is no such service manager, `incentru`
starts the app when it is needed, as do the AI sessions' links, and it keeps running until the
machine restarts. `incentru client --background` is the command the service runs: no browser and no
link printed. The app never runs as root, and `incentru up` never starts it.

It listens on 127.0.0.1:7437 by default; `--port N` chooses another and `--port 0` a free one. If a
app already runs for the same state directory, `incentru client` opens that one instead. While
it runs it records its port and a launch key in `client.json` in the state directory (readable by
you only), so the links AI tools hand out point at it and `incentru` can ask it for a new link.
The browser keeps its session in localStorage, so a link opened in another tab is signed in, and the
app keeps the sessions (as SHA-256 hashes, in `client-sessions.json`) across restarts, updates
and reboots. A session ends after 30 days without use; `incentru client --uninstall` ends them all.
A link opened without a session is remembered and opened once a one-time link has been used.

Its protections:
- It listens on 127.0.0.1, and on one more address only if you set one (below). Real values reach the
  browser only with a session.
- The link carries a one-time token in its fragment, which never reaches the server's logs or a
  Referer. The page trades it for a session once; the link then stops working, and an unused one
  expires after 10 minutes. Run `incentru` again for a new link. Only a process that can read
  `client.json` gets one.
- Every request must name `127.0.0.1:<port>`, `localhost:<port>` or the address you set as its Host,
  so a DNS-rebinding page cannot reach it.
- No cross-origin access: no CORS headers, requests from other origins are refused, and the API takes
  JSON with the session in an `Authorization` header only. A strict Content-Security-Policy applies.

#### Opening it from another device

On the How to reach you screen in Settings, Open from another device takes one IP address this machine has on another
network, such as a private network or a VLAN. The app then also listens there, on the same
port, at once and after every restart; leave the address empty to stop. "Make a link for another
device" gives a one-time link for that address, which works once within 10 minutes. Anyone on that
network who gets a link sees what the app shows, and the connection is not encrypted, so use a
network you trust, or forward the port over SSH as below.

#### Approve from your phone

On the How to reach you screen, Approve from your phone lets a phone on the same network approve or decline the
changes waiting for you, and nothing else:

1. Pick the address this computer has on your network (the list shows its private addresses; type
   any other under Open from another device) and save.
2. Click "Show a code for your phone" and scan the code with the phone's camera, or open the link
   under it. The code works once, for 10 minutes.
3. The phone opens a page with only the changes waiting for you, those answered in the last day and each
   change's detail, with the same answers. It checks for new changes every few seconds; it cannot show notifications. For those, set up the phone under
   [How to reach you](routines.md#how-to-reach-you).

![Approve from your phone](images/approvals-settings-phone.png)
![The approvals page on a phone](images/approvals-phone.png)

The phone can only see and decide changes waiting for approval. It cannot open your conversations,
your systems, Settings or anything else in the app, and the app refuses every other request
from it. It stays signed in for 7 days without use. The How to reach you screen shows how many phones can approve;
"Sign them all out" signs every one of them out and leaves the browsers on your computer signed in.

The connection is not encrypted: anyone on the network who can see its traffic could see what you
approve. Use it on your home or office network, not on public Wi-Fi.

Secrets typed into it are encrypted on the node as `connection add` encrypts them, and never shown again.
On a remote machine, forward the port over SSH and open the link locally:

```sh
ssh -L 7437:127.0.0.1:7437 server    # then, on the server: incentru (or incentru client --no-browser)
```

Run it as the user who owns the state directory (with `sudo -u incentru` for the service's), or
pass `--state-dir`. Joining an organisation enrols the node; restart `incentru up` (or
`sudo systemctl restart incentru`) to connect. On an enrolled node, InCentru Cloud's settings
take the place of the local ones while the node runs.

#### Checking the records

Each line of `activity.log` and `lock-refusals.jsonl` carries `seq`, its entry number counted from
the record's first entry (it carries on in the new file when the record moves to `.1`), and `prev`,
the SHA-256 of the previous entry's exact bytes without its newline. The check compares both the
number and the hash.

```sh
incentru activity check
```

```
activity       intact: entries 313–5234 (1–312 rotated out)
               last entry: 2026-11-27 10:02 UTC, tool-a, hr find_person
               head activity:5234:9f2c…
lock-refusals  no entries
```

A power loss or a full disk can cut a write short. If the next whole entry still has the expected
number and hash, the entries fit together. An unreadable fragment at the end also counts as a cut
write unless a later entry shows a break. **Activity** reports it quietly, and the command exits 0
if that is all it found. `--json` lists the file, line and preceding entry number in `cut`.

When the log doesn't fit together, **Activity** and the command show where the entries stop
following one another, by time and tool when available, and how many entries fit again at the end.
**Details** gives the file, line number and the two entries. The command exits 1. Its JSON gives
the first `break`, its `kind` and the count `following`. The check can't tell why. Someone may
have edited the file or removed a line, or a very old incentru may have written to it. An entry
without a number after numbering began is a break.

To keep the evidence and carry on, choose **Start a new log** in **Activity**, or run
`incentru activity new` and type `yes` in the terminal for each broken record you want to set
aside. Only someone who can change settings can do this in the app. It is unavailable for intact
logs and to AI tools.

incentru keeps the old files in the same folder, for example `activity-until-2026-12-02.log` and
`activity-until-2026-12-02.log.1`, or `lock-refusals-until-2026-12-02.jsonl` and its `.1`. A second
start that day adds `-2` to the date. Nothing is deleted. The first entry names the system account,
the old file, the number of entries and the reason the check failed. It continues the last numbered
entry's number and hash, just as on rotation. Checks then cover the new record. The dated files
stay outside normal rotation.

On its own, the check cannot see a change to the last entry, the newest entries removed, the older
file removed (it looks like entries that rotated out), or the whole record written again with new
links. A head kept somewhere else covers those: keep the `head` line the command prints (in a ticket,
an email, another machine), and later run

```sh
incentru activity check --head activity:5234:9f2c…
```

It says whether the record still holds that entry unchanged, and exits 1 when it does not. A node
enrolled with InCentru Cloud reports each record's head when it connects, when the record grows (at
most once a minute) and at least once an hour, so the organisation holds heads the node alone cannot
take back. Only entry numbers and hashes are sent, never an entry.

To keep the entries themselves elsewhere, send the log to a SIEM with `incentru activity export
--follow`, which also raises an alert when an entry does not follow on. See [Sending the activity
log to a SIEM](siem.md).
