# Check-up

Type a website's address and get one page that says what to fix now, what is worth doing and what
is fine. Each point says in plain words what it means, what to do and who can usually do it. There is
nothing to set up: no account, no sign-in and no AI tool.

![A check-up of Example Org's website](images/app-check-up.png)

## In the app

Open **Tasks**, then **Check-up**, type the address and press **Check**. The first findings show within
seconds, and a website takes up to about a minute. Then you can:

- **Save as a PDF** to send to whoever looks after the website;
- **Check again**, which says what was fixed since the last time and what is new;
- **Add this website**, so incentru can watch it.

The same page lists your systems. A website you added is checked the same way, and any other system by
what incentru can already ask it: whether it still works with incentru, and what its integration
watches, such as files open to anyone, old backups, accounts without a second step or orders that have
not shipped. A system's own page has **See what to fix** too.

To try it on made-up data, run `incentru demo` and check up its `website`.

## From the command line

```sh
incentru checkup example.org
incentru checkup example.org --pdf example.pdf
incentru checkup staff-directory --json
```

With an address, this works on a computer where incentru has never been set up, and leaves nothing
behind. On a server it checks the systems by the names you gave them.

## Every week

**Check every week**, on the page of a system's check-up, turns on the ready-made routine **Check-up**:
every Monday at 08:30 it checks all your systems and tells you only when something was fixed or is new.
On a server, use `incentru routines on check_up`. To check fewer systems, or once a month, change the
routine. See [Routines](routines.md).

## What is checked on a website

| What | Fix now | Worth doing |
| --- | --- | --- |
| Is it there | It does not answer, answers with an error, or has no page at the address | It takes long to answer |
| Certificate | It ran out or soon will, browsers do not trust it, it is for another address, or there is no https | Visitors who type the address without https are not led to it |
| Domain | The registration ran out or soon will | |
| Mail in your name | Anyone can send mail that looks like yours (SPF and DMARC) | False mail is only watched or partly stopped, or no mail signature (DKIM) was found |
| Search engines | The whole website is hidden from them | Some pages are hidden, or have no title or description |
| Pages | | Links that lead nowhere, and https pages that load parts over http |
| Versions | | An old WordPress or PHP, when the website shows which it runs |

The versions are compared with lists that come with incentru, so nothing is looked up for them.

What could not be checked is listed at the end, with why. It is never counted as fine, nor as fixed
when the check-up is compared with the one before. A website that turns programs away is listed there
too: it may work well for visitors.

Be careful with mail settings: a strict DMARC policy set before every sender is listed can lose real
mail. Start with a policy that only reports, as the page suggests.

## A polite visitor

A check-up only reads, and only the address you give. It reads at most 25 pages of a website, one at a
time and for at most 45 seconds, follows its `robots.txt`, and asks at most 30 links to other websites
whether they answer. It asks nothing that a browser or a mail service would not ask: no passwords are
tried and no holes are looked for. No other service is used, apart from the domain's name servers and
its registry. See [Website checks](website-checks.md#being-a-polite-visitor).

## What is kept

The last 24 check-ups of each website or system are kept on this computer, encrypted with its key.
**Delete this check-up** removes one. When a check-up of a system names people, **Save a copy** replaces
their names unless you choose otherwise, and so does the command line anywhere but on your screen.
