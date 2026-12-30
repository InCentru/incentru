# Clients

If you look after websites or systems for other people, put each system under the client it is
for. You then see one client at a time, and each client can get a report of their own systems.
If you look after only your own systems, you don't need this.

A client has a name and the email addresses its reports go to. A system is under one client, or
under none. Clients are kept on the computer or server that keeps the systems. AI tools and
InCentru Cloud are not told who your clients are.

## Add clients

In the app, open **Systems**, then **Clients**. Type a name under **Add a client** and choose
**Add**. On the client's page:

- **Choose its systems**: tick them and choose **Save**. A system that is under another client
  moves to this one.
- **Name and reports**: the client's name and **Where its reports go**, with email addresses
  separated by commas. incentru sends nothing until you turn on a routine that does.
- **Remove this client**: its systems stay in incentru, under no client.

A system's own page has a **Client** list too, and so does the form that adds a system, once you
have a client.

## One client at a time

Once you have a client, **Tasks**, **Waiting for you**, **Activity** and **Systems** have a **Client** list:
**All clients**, one of your clients, or **No client**. With one chosen, those pages show that
client's systems, and the changes that wait for your OK on them. Choose **All clients** to see
everything again.

On **Systems**, the systems that need you come first. The others are grouped by client, each
group with how many work and how many need you.

The client's page has **See activity** and **Do something**, which open **Activity** and
**Tasks** for that client. A task you open while a client is shown starts with that client's
systems ticked ([Tasks](tasks.md#one-task-on-several-systems)).

## Add many websites at once

Choose **Add a system**, then **Add many websites**. Pasting several addresses into the search
field of **Add a system** takes you there too.

1. **Paste the addresses**, one on each line, or rows copied from a spreadsheet, and choose
   **Next**. Or **Choose a spreadsheet**.
2. Check the list. incentru says which rows need correcting, which are in incentru already and
   which are in the list twice. Correct an address where it is, or **Leave out** a row.
3. Under **Client**, you can name one client for the rows that name none.
4. Choose **Add … websites**.

Each address becomes a system of its own. The routine **Tell me when the website is down** is
turned on for them, unless you turned it off before (see
[Website checks](website-checks.md#know-when-it-is-down)).

A spreadsheet needs a column of website addresses:

| Column | What it is |
| --- | --- |
| Address | The website, such as `example.org`. |
| Name | Optional. What incentru calls the system. Without it, the name comes from the address. |
| Client | Optional. A client that is not there yet is added. |
| Email | Optional. Where that client's reports go. It is taken for a new client, or for one that has no address yet. |

```
Address,Name,Client,Email
example.org,,Example Org,ana@example.org
example.com,shop,Example Org,
example.net,,,
```

A list holds at most 500 websites.

## A report for each client

Each client can get last month's report of their own systems by email, on the 1st of the month.
It holds only that client's systems, and people's names, email addresses, phone numbers and bank
account numbers in it are replaced, as in [a saved report](reports.md#saving-a-report). It has
the client's name in its title.

- For one client: **Send every month**, on the client's page.
- For every client: turn on the routine **A report for each client** in **Tasks → By themselves**.

The email goes through the email connection chosen under
[How to reach you](routines.md#how-to-reach-you), with the report as a PDF when that connection
can attach files. For a client with no address, the report goes to the addresses you gave the
routine, or else to your own from Settings. A client with no systems is left out.

**See the report** on the client's page shows it before anything is sent. After a run, the
routine's page lists a report for each client. Open one to read it, **Send again** or **Save the
report without names**. If one client's report fails, the others still go out, and the run says
which failed.

See [Reports](reports.md) for what is in a report.

## From the command line

```sh
incentru clients add "Example Org" --email ana@example.org --system website
incentru clients list
incentru clients set "Example Org" --system shop
incentru clients report "Example Org" --pdf report.pdf   # shows it, and sends it to nobody
incentru clients remove "Example Org"

incentru connection add website --name example-com --set addresses=example.com --client "Example Org"
incentru connection list --client "Example Org"
incentru connection add-many sites.csv --client "Example Org"
incentru tasks run every:website:up --client "Example Org"
```

`connection add-many` takes a text file of addresses or a spreadsheet (`.csv`, `.tsv` or
`.xlsx`). It shows every row and asks before it adds; `--yes` skips the question, and `--sheet`
picks a sheet of an Excel workbook. `incentru clients -h` lists every option.

A [setup file](client.md#move-to-another-computer) brings your clients too. In a file for
[`incentru apply`](servers.md#describe-systems-and-routines-in-a-file), a system can name its
`client`.
