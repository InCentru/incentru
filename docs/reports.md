# Reports

"How did the month go?" The numbers usually sit in several systems: orders in the shop, tickets in
the helpdesk, the website's uptime, people who joined or left. A report gathers them on one page,
compares each number with the period before, and needs no AI tool.

## The ready-made reports

| Report | Period | What it shows |
| --- | --- | --- |
| Monthly report | Last month | Every system that adds to reports: orders and sales, tickets, the website, people, devices. |
| Weekly helpdesk report | Last week | Tickets opened and solved in your helpdesk systems. |
| Website report | Last 30 days | How often each website was up and how fast it answered. |

You can choose another period before it runs: this month, last month, last week, the last 7 or 30
days, or two dates.

Each part of a report appears once its system is added: a shop adds orders, a helpdesk adds
tickets, and so on. A report is listed in **Tasks**, under Reports, as soon as one of your systems
adds to it.

## Reading a report

Open the report in **Tasks**, check the period and choose **Next: see the results**. The page shows
one panel per system:

- **Figures**, such as "Orders: 120", with what they were in the period before and how they moved
  underneath: "was 98 · +22 (+22%)". A figure that is not a number is shown as it is.
- **Short lists**, such as the oldest open tickets or the times the website was down, at most 10
  rows each. An empty list says "Nothing in this period".
- A quiet line under a system that could not be read, with the reason.

With four or more websites, they share one panel: a table with a row for each website, and their
lists together. A website that could not be read keeps its own panel.

To compare, incentru reads each system twice: once for the period and once for the period before.
Both reads only read, and both appear in Activity.

### People

The Monthly report has a People part when incentru keeps a list of the people in your systems
([Find people and things](find.md)). It counts the people who joined and left, and the accounts
turned off, from the changes incentru noticed in your systems, each person once even when they
are in several systems. It knows only the changes it saw, so the counts start from when incentru
began keeping the list, and are as fresh as its last look at each system.

### Website uptime

Uptime comes from incentru's own checks of the website. The routine
**Tell me when the website is down**, on from the start for a website you add in the app, makes incentru
check all day. See [Website checks](website-checks.md#uptime).

## Saving a report

**Save as PDF** and **Save as a spreadsheet** save the page as a file in Downloads. In the file,
names, email addresses, phone numbers and bank account numbers are replaced by stand-ins such as
[name 1], so you can send it on. The computer that made it can put the names back: open the file
in **Copy safely** ([Share without names](share-without-names.md)). Read the file before you send
it: a name incentru does not know from your systems can still be in it.

## Reports by email

**Make it a routine** sends a report by email on a schedule. Two routines are ready:

- **Monthly report**, on the 1st of the month at 09:00;
- **Weekly helpdesk report**, on Mondays at 09:00.

Turn one on in **Tasks → By themselves** and say who gets it. The email has the report in plain words, with
people's details replaced, and the same report attached as a PDF when your email connection can
attach files (the SMTP connection can). To add that connection, your address and its password are
enough: see [Set up email from your address](mailboxes.md#set-up-email-from-your-address). The email goes through the connection chosen for the email
summary. See [Routines](routines.md).

## A report for each client

If you keep your systems by [client](clients.md), each client can get last month's report of their
own systems, and nothing about anyone else's. Choose **Send every month** on a client's page, or
turn on the routine **A report for each client** for all of them. See
[A report for each client](clients.md#a-report-for-each-client).

## From an AI tool

An AI tool can run the same reports with `run_task`, such as
`{"task": "recipe:report", "inputs": {"period": "last_month"}}`. It gets the page. Figures
go as numbers, compared with the period before, and so do counts in a list, such as how many of a
product were sold. Names and other values that can identify someone are placeholders, and a field
that the system's integration says identifies nobody, such as a product, goes as it is. Your own
masking choices apply here too ([Masking](masking.md)).

On a server, the command line prints the page:

```sh
incentru tasks run recipe:report --input period=last_month
incentru tasks run recipe:helpdesk_report --json
```

## For connector authors

A module adds to the reports with a task that joins the recipe `report` and only reads:

```json
{"key": "tickets_report", "title": "Tickets", "recipe": "report", "family": "helpdesk",
 "steps": [
   {"key": "count", "title": "Count the tickets", "action": "count_tickets",
    "input": {"from": "input.period.from", "to": "input.period.to"},
    "show": {"label": "Tickets", "rows": "[out]", "columns": [
      {"label": "Opened", "value": "out.opened"},
      {"label": "Solved", "value": "out.solved"}]}},
   {"key": "oldest", "title": "List the oldest open tickets", "action": "oldest_open",
    "show": {"label": "Oldest open tickets", "rows": "out.tickets", "columns": [
      {"label": "Subject", "value": "row.subject"},
      {"label": "Opened", "value": "row.created"}]}}
 ]}
```

- `family` says which ready-made reports show the task: `helpdesk` for the Weekly helpdesk report,
  `website` for the Website report. Without it, the module's `category` decides. Every task that
  joins `report` is in the Monthly report.
- A `show` with `value` is one figure; a `show` whose `rows` is a list written out, such as `[out]`,
  is one figure per column; any other table is a list.
- Give numbers as numbers, or as text such as "1,204", "99.9%" or "€ 120": incentru compares them
  with the period before. Other values are shown without a comparison.
- Read the period from `input.period.from` and `input.period.to` (dates, both days included), so
  the second read gets the period before.

See [the connector contract](connector-contract.md) for tasks and recipes.
