# How much AI usage incentru adds or saves

An AI model is paid for, or limited, by the text it reads and writes. This page compares that text for
five jobs on [Example Org's sample systems](commands.md), each done in several ways. In short:

- **An AI tool uses more through incentru, in all five jobs.** It also reads the tool definitions and
  instructions incentru sends, and longer answers. When it loads tools on demand, it handles about 7
  to 11 times as many tokens of new text as one that calls the systems' APIs itself. When it loads
  every tool at the start, it is 12 times or more, and in most jobs the tool definitions are the
  larger part. Every request reads the conversation again, which widens the gap in most jobs: over all
  requests it is about 8 to 18 times on demand, and 23 to 65 times with every tool loaded.
- **A task or routine that incentru runs without AI uses no AI at all.** That is where incentru saves:
  the weekly report, someone leaving and the daily check need no model.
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

Each is done in up to five ways:

- **AI calls the APIs.** The AI tool has a shell and calls each system with `curl` or `ldapsearch`. It
  asks only for the fields it needs, filters on the server, and deletes several accounts in one
  command. It starts with short notes: addresses, how to sign in, and the helpdesk's API.
- **AI writes a script.** The same, but one script does the work and prints a short answer.
- **AI through incentru, all tools loaded.** The AI tool gives the model every tool definition at the
  start of each session.
- **AI through incentru, tools loaded on demand.** The AI tool gives the model the names only, and the
  definitions of the tools it asks for.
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
|  | AI through incentru, all tools loaded | 3 | 3 | 99,251 | 131 | 10,389 | 109,771 | 41,000 | 120,000 |
|  | AI through incentru, tools loaded on demand | 4 | 4 | 6,395 | 244 | 13,414 | 20,053 | 7,900 | 22,000 |
|  | incentru without AI | not run | | | | | | | |
| Remove spam sign-ups | AI calls the APIs | 3 | 2 | 1,417 | 352 | 893 | 2,662 | 1,200 | 3,200 |
|  | AI writes a script | 3 | 2 | 1,417 | 486 | 174 | 2,077 | 960 | 2,700 |
|  | AI through incentru, all tools loaded | 5 | 8 | 99,251 | 907 | 13,184 | 113,342 | 43,000 | 200,000 |
|  | AI through incentru, tools loaded on demand | 6 | 9 | 6,395 | 1,050 | 16,095 | 23,540 | 9,500 | 42,000 |
|  | incentru without AI | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| Weekly report | AI calls the APIs | 2 | 8 | 1,417 | 1,192 | 524 | 3,133 | 1,500 | 2,700 |
|  | AI writes a script | 2 | 1 | 1,417 | 713 | 338 | 2,468 | 1,200 | 2,200 |
|  | AI through incentru, all tools loaded | 3 | 3 | 99,251 | 89 | 30,997 | 130,337 | 49,000 | 130,000 |
|  | AI through incentru, tools loaded on demand | 4 | 4 | 6,395 | 189 | 32,619 | 39,203 | 16,000 | 34,000 |
|  | incentru without AI | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| Someone is leaving | AI calls the APIs | 4 | 5 | 1,417 | 1,028 | 379 | 2,824 | 1,300 | 4,200 |
|  | AI writes a script | 2 | 1 | 1,417 | 903 | 176 | 2,496 | 1,200 | 2,300 |
|  | AI through incentru, all tools loaded | 6 | 6 | 99,251 | 371 | 27,944 | 127,566 | 48,000 | 270,000 |
|  | AI through incentru, tools loaded on demand | 7 | 7 | 6,395 | 493 | 30,351 | 37,239 | 15,000 | 77,000 |
|  | incentru without AI | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| A daily check, 30 days | AI calls the APIs | 60 | 90 | 42,510 | 10,770 | 5,130 | 58,410 | 27,000 | 51,000 |
|  | AI writes a script | 2 | 1 | 1,417 | 499 | 106 | 2,022 | 940 | 1,800 |
|  | AI through incentru, all tools loaded | 60 | 150 | 2,977,530 | 4,680 | 317,820 | 3,300,030 | 1,200,000 | 2,300,000 |
|  | AI through incentru, tools loaded on demand | 90 | 180 | 191,850 | 11,310 | 423,840 | 627,000 | 250,000 | 450,000 |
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
|  | AI through incentru, all tools loaded | 3 | 3 | 99,251 | 131 | 10,934 | 110,316 | 41,000 | 120,000 |
|  | AI through incentru, tools loaded on demand | 4 | 4 | 6,395 | 244 | 13,959 | 20,598 | 8,200 | 22,000 |
|  | incentru without AI | not run | | | | | | | |
| Remove spam sign-ups | AI calls the APIs | 3 | 2 | 1,417 | 632 | 11,293 | 13,342 | 6,500 | 13,000 |
|  | AI writes a script | 3 | 2 | 1,417 | 766 | 3,847 | 6,030 | 2,900 | 6,600 |
|  | AI through incentru, all tools loaded | 5 | 120 | 99,251 | 15,517 | 75,290 | 190,058 | 77,000 | 300,000 |
|  | AI through incentru, tools loaded on demand | 6 | 121 | 6,395 | 15,660 | 78,201 | 100,256 | 44,000 | 140,000 |
|  | incentru without AI | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| Weekly report | AI calls the APIs | 2 | 8 | 1,417 | 1,192 | 610 | 3,219 | 1,500 | 2,800 |
|  | AI writes a script | 2 | 1 | 1,417 | 713 | 380 | 2,510 | 1,200 | 2,200 |
|  | AI through incentru, all tools loaded | 3 | 3 | 99,251 | 89 | 31,410 | 130,750 | 49,000 | 130,000 |
|  | AI through incentru, tools loaded on demand | 4 | 4 | 6,395 | 189 | 33,032 | 39,616 | 16,000 | 34,000 |
|  | incentru without AI | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| Someone is leaving | AI calls the APIs | 4 | 5 | 1,417 | 1,028 | 379 | 2,824 | 1,300 | 4,200 |
|  | AI writes a script | 2 | 1 | 1,417 | 903 | 176 | 2,496 | 1,200 | 2,300 |
|  | AI through incentru, all tools loaded | 6 | 6 | 99,251 | 371 | 27,944 | 127,566 | 48,000 | 270,000 |
|  | AI through incentru, tools loaded on demand | 7 | 7 | 6,395 | 493 | 30,351 | 37,239 | 15,000 | 77,000 |
|  | incentru without AI | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| A daily check, 30 days | AI calls the APIs | 60 | 90 | 42,510 | 10,770 | 9,030 | 62,310 | 29,000 | 53,000 |
|  | AI writes a script | 2 | 1 | 1,417 | 499 | 107 | 2,023 | 940 | 1,800 |
|  | AI through incentru, all tools loaded | 60 | 150 | 2,977,530 | 4,680 | 317,940 | 3,300,150 | 1,200,000 | 2,300,000 |
|  | AI through incentru, tools loaded on demand | 90 | 180 | 191,850 | 11,310 | 423,960 | 627,120 | 250,000 | 450,000 |
|  | incentru without AI | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
<!-- end of results: busy -->

## Read these with care

- **The steps are written down, not chosen by a model.** A real model may take more steps, or fewer, in
  every one of these ways. The steps follow what the server's instructions and the APIs ask for.
- **Spam sign-ups do not end the same way.** Through incentru the model sees placeholders, with a few
  facts when you choose [Hidden, with hints](masking.md#hidden-with-hints), as here. One spam account
  has a name that looks like words, and the hints don't give it away, so it stays. Reading the real
  names, the other ways remove them all.
- **The busy spam job needs a setting.** The model gets the first 20 items of a long list, so with the
  default setting it can't see all 83 subscribers and can't finish. The numbers are with
  `incentru mcp --rows 100`. Each removal is then a call of its own, held until you approve it and
  made again: 118 of the 120 calls.
- **The spam job without AI needs you to look.** You read the list and give the task a word that the
  spam accounts have in common, once for each word.
- **The 30 days are one day multiplied by 30**, each day a new session. The script is the exception:
  it is written once, and runs without the model afterwards.
- **"incentru without AI" is 0 because no model is called**, not because something was measured. The
  benchmark runs the task or routine and checks it. Finding a person is **not run** there: you do it
  with [Find](find.md) in the app, which has no command.
- **The weekly reports are not quite the same.** incentru's also has how long the website was up, and
  who joined and left. But through incentru the model gets the number sold of each best seller as a
  placeholder, so it can give their order and not the figures. You see the figures in the app.
- **Example Org's answers are shorter than a real website's or shop's.** That hardly matters here, as the
  API calls choose their fields. Calls that don't would read much more on a real system.
- **Left out, because it is the same or can't be counted**: your question, the final answer, what the
  model thinks, and the AI tool's own instructions and shell tool. Those instructions are read again
  with every request, so a way with more requests costs a little more than shown.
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
| AI through incentru, all tools loaded | 3 | 118,638 | 233,805 |
| AI through incentru, tools loaded on demand | 5 | 24,370 | 125,305 |

The AI tool's own part was 38,389 tokens for each request in the first two rows, and 20,187 in the
third, where it loads its own tools on demand too. That setting, not incentru, is why the third row's
total is close to the first's.

## Run it yourself

From a checkout, with Go, `bash`, `curl` and `jq`:

```sh
go run ./tools/ai-usage            # print the tables
go run ./tools/ai-usage -write     # put them into this page
go run ./tools/ai-usage -json      # every text that was counted
go run ./tools/ai-usage -top 20    # the largest texts incentru sends
```

It starts its own demo in a temporary directory, touches none of your systems and calls no model. The
tests run it on the first table and fail when a count is more than 5% off.
