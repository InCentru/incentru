# How much AI usage incentru adds or saves

An AI model is paid for, or limited, by the text it reads and writes. This page compares that text for
five jobs on [Example Org's sample systems](commands.md), each done in several ways. In short:

- **An AI tool uses more through incentru, in all five jobs.** It also reads the tool definitions and
  instructions incentru sends, and takes a few more steps. It handles about 2 to 5 times as many tokens
  of new text as an AI tool that calls the systems' APIs itself when it loads tools on demand, and about
  2 to 7 times when it loads every tool at the start. Every request reads the conversation again, which
  widens the gap: over all requests it is about 4 to 10 times on demand, and 5 to 12 times with every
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

| Job | What counts as done |
|---|---|
| Find a person and their tickets | Mei Chen's account is found, and all her helpdesk tickets. |
| Remove spam sign-ups | Spam accounts from the last 30 days are gone from the website, and every genuine account is still there. |
| Weekly report | Sales of the last 7 days and the week before, best sellers, posts, comments, and whether the website is up. |
| Someone is leaving | Mei Chen's directory account is locked, she is out of her groups, and she can't edit the website. |
| A daily check, 30 days | The website answers, its certificate's end date, paid orders not shipped, and who the administrators are. |

Each is done in up to seven ways:

- **AI calls the APIs.** The AI tool has a shell and calls each system with `curl` or `ldapsearch`. It
  asks only for the fields it needs, filters on the server, and deletes several accounts in one
  command. It starts with short notes: addresses, how to sign in, and the helpdesk's API.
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

12 people, 6 tickets, 4 spam sign-ups, 46 orders.

<!-- results: normal -->
| Job | How | Requests | Tool calls | At the start | Written | Read | New text | New text, tokens (estimate) | Over all requests, tokens (estimate) |
|---|---|--:|--:|--:|--:|--:|--:|--:|--:|
| Find a person and their tickets | AI calls the APIs | 3 | 2 | 1,417 | 262 | 413 | 2,092 | 960 | 2,500 |
|  | AI writes a script | 2 | 1 | 1,417 | 361 | 153 | 1,931 | 890 | 1,700 |
|  | AI through incentru, all tools loaded | 4 | 4 | 8,337 | 227 | 7,313 | 15,877 | 6,200 | 21,000 |
|  | AI through incentru, tools loaded on demand | 5 | 5 | 2,550 | 363 | 9,174 | 12,087 | 4,900 | 16,000 |
|  | incentru without AI | not run | | | | | | | |
| Remove spam sign-ups | AI calls the APIs | 3 | 2 | 1,417 | 352 | 893 | 2,662 | 1,200 | 3,200 |
|  | AI writes a script | 3 | 2 | 1,417 | 486 | 174 | 2,077 | 960 | 2,700 |
|  | AI through incentru, all tools loaded | 7 | 5 | 8,337 | 838 | 7,388 | 16,563 | 6,600 | 39,000 |
|  | AI through incentru, tools loaded on demand | 8 | 6 | 2,550 | 980 | 9,062 | 12,592 | 5,200 | 31,000 |
|  | AI writes a job for incentru, all tools loaded | 7 | 5 | 8,337 | 866 | 9,551 | 18,754 | 7,500 | 44,000 |
|  | AI writes a job for incentru, tools loaded on demand | 8 | 6 | 2,550 | 995 | 11,597 | 15,142 | 6,100 | 36,000 |
|  | incentru without AI | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| Weekly report | AI calls the APIs | 2 | 8 | 1,417 | 1,192 | 524 | 3,133 | 1,500 | 2,700 |
|  | AI writes a script | 2 | 1 | 1,417 | 713 | 338 | 2,468 | 1,200 | 2,200 |
|  | AI through incentru, all tools loaded | 3 | 3 | 8,337 | 113 | 7,667 | 16,117 | 6,400 | 15,000 |
|  | AI through incentru, tools loaded on demand | 4 | 4 | 2,550 | 213 | 9,236 | 11,999 | 4,900 | 12,000 |
|  | AI writes a job for incentru, all tools loaded | 4 | 3 | 8,337 | 876 | 10,985 | 20,198 | 8,000 | 24,000 |
|  | AI writes a job for incentru, tools loaded on demand | 5 | 4 | 2,550 | 976 | 12,554 | 16,080 | 6,500 | 19,000 |
|  | incentru without AI | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| Someone is leaving | AI calls the APIs | 4 | 5 | 1,417 | 1,028 | 379 | 2,824 | 1,300 | 4,200 |
|  | AI writes a script | 2 | 1 | 1,417 | 903 | 176 | 2,496 | 1,200 | 2,300 |
|  | AI through incentru, all tools loaded | 6 | 6 | 8,337 | 389 | 8,277 | 17,003 | 6,800 | 35,000 |
|  | AI through incentru, tools loaded on demand | 7 | 7 | 2,550 | 511 | 10,631 | 13,692 | 5,600 | 29,000 |
|  | incentru without AI | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| A daily check, 30 days | AI calls the APIs | 60 | 90 | 42,510 | 10,770 | 5,130 | 58,410 | 27,000 | 51,000 |
|  | AI writes a script | 2 | 1 | 1,417 | 499 | 106 | 2,022 | 940 | 1,800 |
|  | AI through incentru, all tools loaded | 120 | 240 | 250,110 | 14,820 | 234,000 | 498,930 | 200,000 | 620,000 |
|  | AI through incentru, tools loaded on demand | 150 | 270 | 76,500 | 18,240 | 266,280 | 361,020 | 150,000 | 460,000 |
|  | incentru without AI | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
<!-- end of results: normal -->

### A busier Example Org

300 people, 600 tickets, 60 spam sign-ups among 80, about 40 orders a week
(`incentru demo --size busy`).

<!-- results: busy -->
| Job | How | Requests | Tool calls | At the start | Written | Read | New text | New text, tokens (estimate) | Over all requests, tokens (estimate) |
|---|---|--:|--:|--:|--:|--:|--:|--:|--:|
| Find a person and their tickets | AI calls the APIs | 3 | 2 | 1,417 | 262 | 933 | 2,612 | 1,200 | 2,700 |
|  | AI writes a script | 2 | 1 | 1,417 | 361 | 265 | 2,043 | 940 | 1,800 |
|  | AI through incentru, all tools loaded | 4 | 4 | 8,337 | 227 | 7,858 | 16,422 | 6,500 | 21,000 |
|  | AI through incentru, tools loaded on demand | 5 | 5 | 2,550 | 363 | 9,719 | 12,632 | 5,100 | 17,000 |
|  | incentru without AI | not run | | | | | | | |
| Remove spam sign-ups | AI calls the APIs | 3 | 2 | 1,417 | 632 | 11,293 | 13,342 | 6,500 | 13,000 |
|  | AI writes a script | 3 | 2 | 1,417 | 766 | 3,847 | 6,030 | 2,900 | 6,600 |
|  | AI through incentru, all tools loaded | 8 | 6 | 8,337 | 6,746 | 18,821 | 33,904 | 15,000 | 75,000 |
|  | AI through incentru, tools loaded on demand | 9 | 7 | 2,550 | 6,915 | 20,961 | 30,426 | 13,000 | 66,000 |
|  | AI writes a job for incentru, all tools loaded | 7 | 5 | 8,337 | 866 | 11,076 | 20,279 | 8,100 | 47,000 |
|  | AI writes a job for incentru, tools loaded on demand | 8 | 6 | 2,550 | 995 | 13,122 | 16,667 | 6,800 | 39,000 |
|  | incentru without AI | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| Weekly report | AI calls the APIs | 2 | 8 | 1,417 | 1,192 | 610 | 3,219 | 1,500 | 2,800 |
|  | AI writes a script | 2 | 1 | 1,417 | 713 | 380 | 2,510 | 1,200 | 2,200 |
|  | AI through incentru, all tools loaded | 3 | 3 | 8,337 | 113 | 7,750 | 16,200 | 6,400 | 15,000 |
|  | AI through incentru, tools loaded on demand | 4 | 4 | 2,550 | 213 | 9,319 | 12,082 | 4,900 | 12,000 |
|  | AI writes a job for incentru, all tools loaded | 4 | 3 | 8,337 | 876 | 11,111 | 20,324 | 8,100 | 24,000 |
|  | AI writes a job for incentru, tools loaded on demand | 5 | 4 | 2,550 | 976 | 12,680 | 16,206 | 6,600 | 19,000 |
|  | incentru without AI | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| Someone is leaving | AI calls the APIs | 4 | 5 | 1,417 | 1,028 | 379 | 2,824 | 1,300 | 4,200 |
|  | AI writes a script | 2 | 1 | 1,417 | 903 | 176 | 2,496 | 1,200 | 2,300 |
|  | AI through incentru, all tools loaded | 6 | 6 | 8,337 | 389 | 8,277 | 17,003 | 6,800 | 35,000 |
|  | AI through incentru, tools loaded on demand | 7 | 7 | 2,550 | 511 | 10,631 | 13,692 | 5,600 | 29,000 |
|  | incentru without AI | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| A daily check, 30 days | AI calls the APIs | 60 | 90 | 42,510 | 10,770 | 9,030 | 62,310 | 29,000 | 53,000 |
|  | AI writes a script | 2 | 1 | 1,417 | 499 | 107 | 2,023 | 940 | 1,800 |
|  | AI through incentru, all tools loaded | 120 | 240 | 250,110 | 14,820 | 233,700 | 498,630 | 200,000 | 620,000 |
|  | AI through incentru, tools loaded on demand | 150 | 270 | 76,500 | 18,240 | 265,980 | 360,720 | 150,000 | 460,000 |
|  | incentru without AI | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
<!-- end of results: busy -->

### The two tool lists

The tables are with incentru's default settings. Example Org's systems have 77 actions, so incentru
lists [general tools](ai-tools.md#the-short-tool-list) instead of one tool for each action. With 30
actions or fewer, or with `incentru mcp --tools all`, it lists them all. For Example Org's 77 actions, at
the normal size, that makes this difference:

| | General tools | A tool for each action |
|---|--:|--:|
| Tools listed | 13 | 87 |
| Tool definitions, characters | 6,117 | 71,649 |
| Find a person, all tools loaded, over all requests (estimate) | 21,000 | 85,000 |
| Find a person, loaded on demand, over all requests (estimate) | 16,000 | 15,000 |

The general tools take one more request the first time an action is used, to read what input it takes.
So with an AI tool that loads tools on demand they save nothing in a short job like this one.

### Writing a job once

The benchmark has the job written and run once, then saves it with `incentru tasks save`, adds new spam and
genuine sign-ups to the website, and runs the saved task again with `incentru tasks run`. It checks the result
both times. The second run calls no model.

Estimated tokens over all requests, from the tables above:

| Job | The job through incentru, each time | Writing it, once | Each time after that |
|---|--:|--:|--:|
| Weekly report, all tools loaded | 15,000 | 24,000 | 0 |
| Weekly report, loaded on demand | 12,000 | 19,000 | 0 |
| Spam sign-ups, all tools loaded | 39,000 | 44,000 | 0 |
| Spam sign-ups, loaded on demand | 31,000 | 36,000 | 0 |
| Spam sign-ups, busy, all tools loaded | 75,000 | 47,000 | 0 |
| Spam sign-ups, busy, loaded on demand | 66,000 | 39,000 | 0 |

- **The first time costs more in three of the four cases.** The model reads the format and what the actions take
  and give, about 3,700 characters for the spam job and 5,400 for the report. Only on the busy website is it
  cheaper at once: there the model writes a condition instead of 59 ids.
- **After two times it has cost less in total** than having the AI tool do the job through incentru twice.
- **An AI tool that calls the APIs itself needs less for longer.** It takes 7 to 9 weekly reports, 12 to 14 small
  spam jobs, or 3 to 4 busy ones, before writing the job once has cost less.
- **A script is still cheaper to write**, and also runs without the model afterwards.
- **The weekly report has a ready-made task**, which needs no writing at all. It is here because it is the same
  job in every row.
- **Every session pays a little for this**, also one that never writes a job: 371 characters more at the start
  with all tools loaded, and 187 on demand.

## Read these with care

- **The steps are written down, not chosen by a model.** A real model may take more steps, or fewer, in
  every one of these ways. The steps follow what the server's instructions and the APIs ask for.
- **Spam sign-ups do not end the same way.** Through incentru the model sees placeholders, with a few
  facts when you choose [Hidden, with hints](masking.md#hidden-with-hints), as here. One spam account
  has a name that looks like words, and the hints don't give it away, so it stays. Reading the real
  names, the other ways remove them all. The job the model writes uses the same hints, so it misses that account
  too, and would miss one like it every week. Look through the list now and then, or add a condition.
- **A long list takes a second call.** The model gets the first 20 of the 83 subscribers, and then asks
  for the rest. It asks for three fields of each. It removes the 59 accounts in one call, which you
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
find Mei Chen and her tickets on the demo. These are single sessions, not averages. The first column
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

- Each job counts as 890 tokens, whatever it was. That is the new text of the smallest job above that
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

It starts its own demo in a temporary directory, touches none of your systems and calls no model. The
tests run it on the first table and fail when a count is more than 5% off.
