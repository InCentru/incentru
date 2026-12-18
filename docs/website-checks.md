# Website checks

incentru can keep an eye on any website from its address alone. There is no account to make and
no key to find: it looks at the site the way a visitor does. It tells you, in plain sentences,
whether the site answers, when its certificate and its domain run out, which DNS records it has
and which links on it are broken.

## Try it on Example Org first

Run `incentru demo`, or press **Start Example Org** in the Client. Then use the `demo-website`
connection: it checks Example Org's made-up website, including a certificate that runs out soon.

## Add a website

In the InCentru Client, choose **Add a system**, then **Any website**, and type the address, such
as `example.org`. You can add several websites to one system: put each address on its own line, or
separate them with commas.

On a server, the same works from the command line:

```sh
incentru connection add website --name example-org --set addresses=example.org
incentru connection test example-org
```

The test says how fast each site answers and when its certificate runs out:

```
works
  ok   example.org answers in 0.4 seconds
  ok   The certificate for example.org runs out on 3 March (in 76 days)
```

An address without `https://` is read as `https://`. Add `http://` in front to check a site that
has no https at all.

If a private authority signed the site's certificate, as it often does for a site inside a
company, open **Advanced** and paste that authority's certificate (PEM) into **Certificate
authority** (`ca_cert`). incentru then trusts it for this connection.

## What it checks

Your AI tool can ask for each of these, and each answers with sentences such as the ones shown.

| Check | What it tells you |
| --- | --- |
| Check that a website is up (`status`) | Whether the site answers, its status code, how long it took and where it ends up after redirects. For an https site it also tries the plain `http://` address: "http://example.org/ does not move visitors to https" means visitors who type the address without https stay on an unprotected page. |
| Read the certificate (`certificate`) | Who issued the site's certificate, when it runs out, the names it covers, and whether browsers trust it: "The certificate for example.org runs out on 3 March (in 76 days)". |
| Read the domain registration (`domain`) | When the domain was registered, when the registration runs out and with which registrar, asked from the domain's registry over RDAP: "example.org is registered until 3 March 2027, with Example Registrar". Some registries do not publish this; incentru then says so. |
| Read the DNS records (`dns`) | The A, AAAA and CNAME records of the site's name, and the MX, TXT, NS and CAA records of its domain, with what changed since the DNS watch last ran. |
| Find broken links (`broken_links`) | Reads the site's pages and checks every link on them: "Checked 48 pages of example.org: 2 broken links". Each broken link comes with the page it is on. |
| Tell how often a website was up (`uptime`) | For a period, the share of incentru's checks that found each site up, how many checks there were, the average time to answer and each time the site was down, with how long. |
| Check pages for changes (`page_changes`) | For the pages you chose under **Pages to watch for changes**: whether the text a visitor sees changed since the last check. |

A link is broken when the page it points to is not found (404), is gone (410), gives a server error
(500 and above) or does not answer.

## Watches

Four checks look only for trouble, so a routine or your morning check can ask "is anything wrong?"
and get a short answer. Each gives `found` (yes or no), `count`, the `items` it found and `says`.

- **Website down** (`watch_down`): sites that do not answer, or answer with a server error.
- **Certificate or domain running out** (`watch_expiring`): certificates and domain registrations
  that run out within 30 days (or the number of days you give), and certificates browsers would not
  accept.
- **DNS records changed** (`watch_dns_changed`): records added or removed since this watch last
  ran.
- **New broken links** (`watch_new_broken_links`): broken links this watch has not reported before.

The DNS and broken-link watches remember what they saw, so the next run reports only what is new.
Their first run only remembers. A dry run moves them on too.

## Uptime

incentru measures uptime from its own checks: every time it checks that a site is up (the
`status` check or the **Website down** watch), it counts the check, whether the site answered and
how long it took. A time the site does not answer lasts until the next check that finds it up
again. These counts are kept for 400 days, on this computer only.

So uptime is only as good as how often incentru checks. Turn on the routine that tells you when a
website is down, and incentru checks all day. The Website report and the website part of the
Monthly report show the share of checks that found the site up, how many checks there were, how
many times it was down and its average answer time ([Reports](reports.md)).

## Being a polite visitor

When it looks for broken links, incentru:

- reads the site's `robots.txt` and never opens a page it asks visitors to leave alone (the rules
  for `incentru`, or else the rules for everyone), and reads no pages at all, saying so, when it
  asks to be left alone entirely;
- reads one page at a time, at least a second apart, or slower when `robots.txt` asks for a
  `Crawl-delay` (up to 10 seconds);
- stays on the site's own address, and checks links to other sites with a single light request
  each, at most 200 of them;
- reads 50 pages of each site unless you choose another number (up to 500), and stops after 5
  minutes;
- introduces itself as `incentru-website-check`, with a link to this project.

## What incentru remembers

The DNS records and broken links the watches saw, and a fingerprint of each watched page (not the
page itself), are kept in small files in the `website` folder of incentru's state directory,
readable only by the account incentru runs as. Nothing leaves your computer except the requests to
the websites, their name servers and their domain registries.

To find a domain's registry, incentru reads IANA's list at `https://data.iana.org/rdap/dns.json`
once a day. If you keep incentru to an [egress allowlist](locks.md), add `data.iana.org` and the
registries of your domains to it, or the domain check will say it could not ask. The CAA records
are asked straight from each domain's name servers, so with an allowlist they are read only when
those servers are on it; the other records come from your computer's usual DNS resolver.

## What your AI sees

The sentences, addresses, records and dates are about websites, not people, so they reach your AI
tool as they are. The recommended privacy setting is **Hide personal details only**. See
[Masking](masking.md).
