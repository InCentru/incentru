# How much AI usage incentru adds or saves

An AI model is paid for, or limited, by the text it reads and writes. This page compares that text for
five jobs on [Example Org's sample systems](commands.md), each done in several ways. In short:

- **An AI tool uses more through incentru, in all five jobs.** It also reads the tool definitions and
  instructions incentru sends, and takes a few more steps. It handles about 3 to 13 times as many tokens
  of new text as an AI tool that calls the systems' APIs itself when it loads tools on demand, and about
  3 to 17 times when it loads every tool at the start. Every request reads the conversation again, which
  widens the gap: over all requests it is about 6 to 18 times on demand, and 7 to 24 times with every
  tool loaded.
- **With few systems, incentru lists a tool for each action**, and an AI tool that loads every tool reads
  all of those definitions. See [the two tool lists](#the-two-tool-lists).
- **A task or routine that incentru runs without AI uses no AI at all.** That is where incentru saves:
  the weekly report, someone leaving and the daily check need no model.
- **An AI tool can write a job once, and incentru runs it again without AI.** Writing it usually costs more than
  doing the job once through incentru, and less in one case here. After that the job uses no AI. See
  [Writing a job once](#writing-a-job-once).
- **A script uses none either, once it is written.** For a check repeated every day, an AI tool
  that writes a script once costs little. incentru's routine saves you writing and looking after that
  script.

What incentru gives in return for the extra text is not in these numbers: the model works with
placeholders instead of people's data, never has a password, and changes nothing before you approve it.

## What was compared

The tables use **Hide people** so the AI can see plain fields such as status and dates. New
installations start with **Hide everything**. See [what each preset shows](masking.md).

| Job | What counts as done |
|---|---|
| Find a person and their tickets | Mei Chen's account is found, and all her helpdesk tickets. |
| Remove spam sign-ups | Spam accounts from the last 30 days are gone from the website, and every genuine account is still there. |
| Weekly report | Sales of the last 7 days and the week before, best sellers, posts, comments, and whether the website is up. |
| Someone is leaving | Mei Chen's directory account is locked, she is out of her groups, and she can't edit the website. incentru is told to use those two systems only. |
| A daily check, 30 days | The website answers, its certificate's end date, paid orders not shipped, and who the administrators are. |

Each is done in up to seven ways:

- **AI calls the APIs.** The AI tool has a shell and calls each system with `curl` or `ldapsearch`. It
  asks only for the fields it needs, filters on the server, and deletes several accounts in one
  command. It starts with short notes: addresses, and how to sign in.
- **AI writes a script.** The same, but one script does the work and prints a short answer.
- **AI through incentru, all tools loaded.** The AI tool gives the model every tool definition at the
  start of each session.
- **AI through incentru, tools loaded on demand.** The AI tool gives the model the names only, and the
  definitions of the tools it asks for.
- **AI writes a job for incentru**, with all tools loaded or on demand. The model asks for the format, writes
  the [job as steps](tasks.md#jobs-an-ai-tool-writes) and runs it once. This is done for two jobs, the weekly
  report and the spam sign-ups. The counts are for writing it and the first run.
- **incentru without AI.** You run a [task](tasks.md) or a [routine](routines.md).

The benchmark carries out every step on the running sample systems and checks the result.

## Results

**Requests** counts how often the model is called, the final answer included. The next five columns are
characters, counted exactly: **At the start** is tool definitions, instructions and notes; **Written**
is what the model writes to call tools; **Read** is what comes back; **New text** is the three together.
The last two columns are tokens, and estimates. **Over all requests** counts a text again each time
the model reads it, because every request sends the whole conversation again.

### Example Org as the demo starts it

12 people, 10 tickets, 4 spam sign-ups, 46 orders.

<!-- results: normal -->
| Job | How | Requests | Tool calls | At the start | Written | Read | New text | New text, tokens (estimate) | Over all requests, tokens (estimate) |
|---|---|--:|--:|--:|--:|--:|--:|--:|--:|
| Find a person and their tickets | AI calls the APIs | 3 | 2 | 537 | 371 | 154 | 1,062 | 500 | 1,300 |
|  | AI writes a script | 2 | 1 | 537 | 397 | 153 | 1,087 | 520 | 960 |
|  | AI through incentru, all tools loaded | 4 | 4 | 11,049 | 212 | 8,641 | 19,902 | 7,800 | 27,000 |
|  | AI through incentru, tools loaded on demand | 5 | 5 | 2,966 | 348 | 10,638 | 13,952 | 5,600 | 19,000 |
|  | incentru without AI | not run | | | | | | | |
| Remove spam sign-ups | AI calls the APIs | 3 | 2 | 537 | 352 | 893 | 1,782 | 860 | 2,000 |
|  | AI writes a script | 3 | 2 | 537 | 486 | 174 | 1,197 | 570 | 1,500 |
|  | AI through incentru, all tools loaded | 7 | 5 | 11,243 | 940 | 9,094 | 21,277 | 8,400 | 51,000 |
|  | AI through incentru, tools loaded on demand | 8 | 6 | 3,160 | 1,082 | 10,904 | 15,146 | 6,200 | 37,000 |
|  | AI writes a job for incentru, all tools loaded | 7 | 5 | 11,243 | 885 | 15,761 | 27,889 | 11,000 | 64,000 |
|  | AI writes a job for incentru, tools loaded on demand | 8 | 6 | 3,160 | 1,014 | 18,334 | 22,508 | 9,000 | 52,000 |
|  | incentru without AI | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| Weekly report | AI calls the APIs | 2 | 8 | 537 | 1,192 | 524 | 2,253 | 1,100 | 2,000 |
|  | AI writes a script | 2 | 1 | 537 | 713 | 338 | 1,588 | 770 | 1,400 |
|  | AI through incentru, all tools loaded | 3 | 3 | 11,049 | 113 | 10,003 | 21,165 | 8,400 | 19,000 |
|  | AI through incentru, tools loaded on demand | 4 | 4 | 2,966 | 213 | 12,099 | 15,278 | 6,200 | 14,000 |
|  | AI writes a job for incentru, all tools loaded | 4 | 3 | 11,049 | 876 | 16,877 | 28,802 | 11,000 | 33,000 |
|  | AI writes a job for incentru, tools loaded on demand | 5 | 4 | 2,966 | 976 | 18,973 | 22,915 | 9,200 | 26,000 |
|  | incentru without AI | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| Someone is leaving | AI calls the APIs | 4 | 5 | 537 | 1,028 | 379 | 1,944 | 960 | 2,700 |
|  | AI writes a script | 2 | 1 | 537 | 903 | 176 | 1,616 | 790 | 1,500 |
|  | AI through incentru, all tools loaded | 6 | 6 | 11,049 | 527 | 9,413 | 20,989 | 8,300 | 44,000 |
|  | AI through incentru, tools loaded on demand | 7 | 7 | 2,966 | 649 | 12,294 | 15,909 | 6,500 | 34,000 |
|  | incentru without AI | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| A daily check, 30 days | AI calls the APIs | 60 | 90 | 16,110 | 10,770 | 5,130 | 32,010 | 15,000 | 28,000 |
|  | AI writes a script | 2 | 1 | 537 | 499 | 106 | 1,142 | 550 | 1,000 |
|  | AI through incentru, all tools loaded | 120 | 240 | 331,470 | 14,820 | 280,350 | 626,640 | 250,000 | 800,000 |
|  | AI through incentru, tools loaded on demand | 150 | 270 | 88,980 | 18,240 | 316,710 | 423,930 | 170,000 | 540,000 |
|  | incentru without AI | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
<!-- end of results: normal -->

### A busier Example Org

300 people, 600 tickets, 60 spam sign-ups among 80, about 40 orders a week
(`incentru demo --size busy`).

<!-- results: busy -->
| Job | How | Requests | Tool calls | At the start | Written | Read | New text | New text, tokens (estimate) | Over all requests, tokens (estimate) |
|---|---|--:|--:|--:|--:|--:|--:|--:|--:|
| Find a person and their tickets | AI calls the APIs | 3 | 2 | 537 | 371 | 266 | 1,174 | 560 | 1,300 |
|  | AI writes a script | 2 | 1 | 537 | 397 | 265 | 1,199 | 570 | 1,000 |
|  | AI through incentru, all tools loaded | 4 | 4 | 11,049 | 212 | 9,147 | 20,408 | 8,000 | 27,000 |
|  | AI through incentru, tools loaded on demand | 5 | 5 | 2,966 | 348 | 11,144 | 14,458 | 5,800 | 20,000 |
|  | incentru without AI | not run | | | | | | | |
| Remove spam sign-ups | AI calls the APIs | 3 | 2 | 537 | 632 | 11,293 | 12,462 | 6,100 | 12,000 |
|  | AI writes a script | 3 | 2 | 537 | 766 | 3,847 | 5,150 | 2,500 | 5,400 |
|  | AI through incentru, all tools loaded | 8 | 6 | 11,243 | 6,850 | 23,529 | 41,622 | 18,000 | 94,000 |
|  | AI through incentru, tools loaded on demand | 9 | 7 | 3,160 | 7,019 | 25,805 | 35,984 | 16,000 | 79,000 |
|  | AI writes a job for incentru, all tools loaded | 7 | 5 | 11,243 | 885 | 17,932 | 30,060 | 12,000 | 68,000 |
|  | AI writes a job for incentru, tools loaded on demand | 8 | 6 | 3,160 | 1,014 | 20,505 | 24,679 | 10,000 | 56,000 |
|  | incentru without AI | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| Weekly report | AI calls the APIs | 2 | 8 | 537 | 1,192 | 610 | 2,339 | 1,200 | 2,000 |
|  | AI writes a script | 2 | 1 | 537 | 713 | 380 | 1,630 | 790 | 1,400 |
|  | AI through incentru, all tools loaded | 3 | 3 | 11,049 | 113 | 10,403 | 21,565 | 8,600 | 20,000 |
|  | AI through incentru, tools loaded on demand | 4 | 4 | 2,966 | 213 | 12,499 | 15,678 | 6,400 | 14,000 |
|  | AI writes a job for incentru, all tools loaded | 4 | 3 | 11,049 | 876 | 17,003 | 28,928 | 11,000 | 33,000 |
|  | AI writes a job for incentru, tools loaded on demand | 5 | 4 | 2,966 | 976 | 19,099 | 23,041 | 9,200 | 26,000 |
|  | incentru without AI | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| Someone is leaving | AI calls the APIs | 4 | 5 | 537 | 1,028 | 379 | 1,944 | 960 | 2,700 |
|  | AI writes a script | 2 | 1 | 537 | 903 | 176 | 1,616 | 790 | 1,500 |
|  | AI through incentru, all tools loaded | 6 | 6 | 11,049 | 527 | 9,413 | 20,989 | 8,300 | 44,000 |
|  | AI through incentru, tools loaded on demand | 7 | 7 | 2,966 | 649 | 12,294 | 15,909 | 6,500 | 34,000 |
|  | incentru without AI | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| A daily check, 30 days | AI calls the APIs | 60 | 90 | 16,110 | 10,770 | 9,030 | 35,910 | 17,000 | 30,000 |
|  | AI writes a script | 2 | 1 | 537 | 499 | 107 | 1,143 | 550 | 1,000 |
|  | AI through incentru, all tools loaded | 120 | 240 | 331,470 | 14,820 | 280,890 | 627,180 | 250,000 | 800,000 |
|  | AI through incentru, tools loaded on demand | 150 | 270 | 88,980 | 18,240 | 317,250 | 424,470 | 170,000 | 540,000 |
|  | incentru without AI | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
<!-- end of results: busy -->

### The two tool lists

The tables use the default tool list. They were measured on Example Org without its office suite, whose systems have 144 actions, so incentru
lists [general tools](ai-tools.md#the-short-tool-list) instead of one tool for each action. With 30
actions or fewer, or with `incentru mcp --tools all`, it lists them all. For Example Org's 144 actions, at
the normal size, that makes this difference:

| | General tools | A tool for each action |
|---|--:|--:|
| Tools listed | 13 | 154 |
| Tool definitions, characters | 6,117 | 119,182 |
| Find a person, all tools loaded, over all requests (estimate) | 23,000 | 140,000 |
| Find a person, loaded on demand, over all requests (estimate) | 19,000 | 20,000 |

The general tools take one more request the first time an action is used, to read what input it takes.
So with an AI tool that loads tools on demand they save little in a short job like this one.

### Writing a job once

The benchmark has the job written and run once, then saves it with `incentru tasks save`, adds new spam and
genuine sign-ups to the website, and runs the saved task again with `incentru tasks run`. It checks the result
both times. The second run calls no model.

Estimated tokens over all requests, from the tables above:

| Job | The job through incentru, each time | Writing it, once | Each time after that |
|---|--:|--:|--:|
| Weekly report, all tools loaded | 17,000 | 28,000 | 0 |
| Weekly report, loaded on demand | 13,000 | 23,000 | 0 |
| Spam sign-ups, all tools loaded | 44,000 | 55,000 | 0 |
| Spam sign-ups, loaded on demand | 35,000 | 47,000 | 0 |
| Spam sign-ups, busy, all tools loaded | 86,000 | 59,000 | 0 |
| Spam sign-ups, busy, loaded on demand | 77,000 | 51,000 | 0 |

- **The first time costs more, except on the busy website.** The model reads the format and what the actions take
  and give, about 7,000 characters for the spam job and 8,700 for the report. On the busy website it is
  cheaper at once: there the model writes a condition instead of 60 ids.
- **After two times it has cost less in total** than having the AI tool do the job through incentru twice.
- **An AI tool that calls the APIs itself needs less for longer.** It takes 12 to 14 weekly reports, 24 to 28 small
  spam jobs, or 5 busy ones, before writing the job once has cost less.
- **A script is still cheaper to write**, and also runs without the model afterwards.
- **The weekly report has a ready-made task**, which needs no writing at all. It is here because it is the same
  job in every row.
- **Every session pays a little for this**, also one that never writes a job: 371 characters more at the start
  with all tools loaded, and 187 on demand.

## Jobs done right with each privacy choice

What an AI tool can see also decides how well it works. One model, Qwen4-35B, did 18 everyday jobs on the sample
systems, three times with each of three choices:

| What the AI may see | Jobs done right | Median time of a job |
|---|---|---|
| **Hide everything**, as a new installation starts | 48 of 54 | 34 s |
| Hide everything, with the first suggested fields shown | 50 of 54 | 33 s |
| **Hide people** | 48 of 54 | 33 s |

The differences are too small to rank the choices: the same job can go right once and wrong the next time. They
show that this model does these jobs about as well when it starts with no values at all. Another model may not.

An answer tells the AI tool when a field it asked for by name, such as `status`, is hidden. The first row was run with
that note. Without it, another 54 runs with Hide everything gave 45. The second row was run without it, and with Hide
people it does not come up.

- **The jobs** are questions such as "Who in Example Org has no manager?", and changes such as unlocking an account,
  refunding an order, removing spam accounts and writing a job to run again next week.
- **The first suggested fields** were one or two plain fields of each system, such as `status` and `priority` on the
  helpdesk. All of them were shown before the job started. Privacy chooses what it suggests by what the fields hold, so
  it can offer you others.
- **Done right** means that the systems' own log has every change the job needs and no other, and that the answer says
  what is true there. An answer that only links to the page with the real values counts as wrong when it leaves out
  what was asked. A program played the person, approved every change the AI asked for, and never showed a field during
  a job.
- **Two jobs** need more than a preset and had the same extra settings each time: hints about sign-ups for the spam
  accounts, and the text of one ticket.

**What went wrong with Hide everything:** two of three refunds went to the wrong order, two answers about spam comments
and one about a certificate left out what was asked, and one job's summary left out the order numbers. With Hide people
two of three refunds failed too. What tells the right order is a note the customer wrote, and text people wrote is
hidden with all three choices and never suggested. So read what you approve: the approval shows the real order and amount.

## Read these with care

- **The steps are written down, not chosen by a model.** A real model may take more steps, or fewer, in
  every one of these ways. The steps follow what the server's instructions and the APIs ask for.
- **The spam example uses [Hidden, with hints](masking.md#hidden-with-hints).** A login can look
  like an ordinary word and still have the `promotional word` sign. incentru checks locally and
  gives the sign without the word. Other signs flag missing or matching display names and groups
  of sign-ups within minutes at similar mail providers. The steps here use only login shape and
  the promotional sign. Both the individual calls and the saved job remove all the example spam
  and leave every genuine account. These are signs, not proof. A real person can have a promotional
  word or digits in their login. Review the list before approving any removals.
- **A long list takes a second call.** The model gets the first 20 of the 83 subscribers, and then asks
  for the rest. It asks for three fields of each. It removes the 60 accounts in one call, which you
  approve once, and which the model then makes again: that list of ids is most of what it writes.
- **The spam job without AI needs you to look.** You read the list and give the task a word that the
  spam accounts have in common, once for each word.
- **The 30 days are one day multiplied by 30**, each day a new session. The script is the exception:
  it is written once, and runs without the model afterwards.
- **The job's steps are written down too.** The benchmark sends a job that is right the first time. A real model
  may need a second try, which costs more than shown.
- **"incentru without AI" is 0 because no model is called**, not because something was measured. The
  benchmark runs the task or routine and checks it. Finding a person is **not run** there: you do it
  with [Find](find.md) in the app, which has no command.
- **The weekly reports are not quite the same.** incentru's also has how long the website was up, and
  who joined and left.
- **Example Org's answers are shorter than a real website's or shop's.** That hardly matters here, as the
  API calls choose their fields. Calls that don't would read much more on a real system.
- **Left out, because it is the same or can't be counted**: your question, the final answer, what the
  model thinks, and the AI tool's own instructions and shell tool. Those instructions are read again
  with every request, so a way with more requests costs more than shown: with a tool that has long
  instructions of its own, much more. The [real sessions](#how-tokens-are-estimated) below show it.
- **Reading a text again is often cheaper.** Many providers charge less for text the model has just read,
  so *Over all requests* overstates the price of long sessions, mostly in the "all tools loaded" rows.
- **Text the model writes often costs more than text it reads**, several times more with many
  providers. The token columns count both the same, so where a way has much under *Written*, as
  incentru has in the busy spam job, they understate its price.
- Other MCP servers were not measured. They send tool definitions too.

## How tokens are estimated

Tokens are characters divided by a number that depends on the kind of text:

| Kind of text | Characters per token |
|---|--:|
| Tool definitions | 2.72 |
| Lists of connections and tasks | 2.58 |
| Instructions, notes and messages | 2.27 |
| Answers from incentru, with placeholders | 2.27 |
| Answers from the systems | 2.05 |
| Calls, commands and scripts | 1.92 |

They were measured on 23 December 2026 with Claude Sonnet 5.6 and one widely used AI tool: the
benchmark's own texts of each kind were sent in a session, and the tokens of an empty session taken off.
Other models cut text differently, so compare characters when you use another one.

**Checked against real sessions.** The same AI tool and model were asked once, in each of three ways, to
find Mei Chen and her tickets on the demo. These are single sessions, not averages, on a
smaller Example Org with 77 actions. The first column
is without the AI tool's own instructions and tools, as in the tables above:

| How | Requests | Read over all requests | With the AI tool's own instructions and tools |
|---|--:|--:|--:|
| AI calls the APIs | 3 | 2,802 | 117,969 |
| AI through incentru, all tools loaded | 6 | 30,616 | 260,812 |
| AI through incentru, tools loaded on demand | 6 | 25,380 | 146,364 |

The AI tool's own part was about 38,400 tokens for each request in the first two rows, and 20,200 in the
third, where it loads its own tools on demand too. That setting, not incentru, is why the third row's
total is close to the first's.

Both sessions through incentru took more requests than the steps in the tables: the model also wrote the
tickets out for the person with `show_user`, and called `connections` before it looked anything up. With
an AI tool whose own instructions are this long, the number of requests decides the total, more than
what incentru sends.

## What the app shows

People who use an AI tool with incentru see two lines about this in [the app](client.md). Each opens
to say how it was counted. When there is nothing to say, there is no line.

**Jobs done without AI**, on **Activity**, for the last 30 days. It counts the tasks you ran and the
routines' runs that worked, and gives an estimate of what asking an AI tool each time would have used:

- Each job counts as 500 tokens, whatever it was. That is the new text of the smallest job above that
  incentru also does without AI, one day of the daily check, done by an AI tool that calls the APIs
  itself. Reading a text again and the AI tool's own instructions are left out, so the figure is low for
  that. An AI tool that writes a script once and runs it again uses less over many days.
- A routine counts at most once a day. Nobody would ask an AI tool every 15 minutes.
- Left out: tasks an AI tool started, runs that failed, were stopped or were undone, routines that only
  sent a message or stopped at their condition, and reports you open in the app.
- The total is rounded down. The extra text of your AI sessions through incentru is not taken off it.

**What a session read**, on the page of an AI session: how many characters its calls read from your
systems, and how many reached the AI tool. Both are counted, not estimated. The second includes
incentru's instructions and its whole tool list, and every answer. Each text counts once, also when the
AI tool loads the tool list again for another chat. The line is there only when less reached the AI tool
than was read, and only while the whole session is kept. **It is not a saving by itself**: an AI tool that
calls the systems itself can also ask for less, as it does in the jobs above. In none of those five jobs
would the line show. It takes a session that reads long lists and gets a few rows of each.

## Run it yourself

From a checkout, with Go, `bash`, `curl` and `jq`:

```sh
go run ./tools/ai-usage            # print the tables
go run ./tools/ai-usage -write     # put them into this page
go run ./tools/ai-usage -json      # every text that was counted
go run ./tools/ai-usage -top 20    # the largest texts incentru sends
go run ./tools/ai-usage -tools all # with a tool for each action
```

It starts its own demo in a temporary directory, selects **Hide people**, touches none of your
systems and calls no model. The tests run it on the first table and fail when a count is more
than 5% off.
