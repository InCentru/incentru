# Privacy

What incentru sends, to whom, and what it keeps. It covers the app and the `incentru` program.

incentru has no telemetry, no analytics and no crash reports. It needs no account. The people who make it
don't get your data, your sign-ins, the names of your systems or how you use it, unless you join
[InCentru Cloud](#if-you-join-incentru-cloud).

It does make connections. Whoever is at the other end sees your internet address, as with any connection.

## By itself

While the app runs, and that includes its icon next to the clock:

- **github.com, for a new version.** At most every 10 minutes it reads the latest release's signed list
  of files, and compares your computer's clock with the server's. It sends no version and nothing that
  identifies you or your computer. GitHub's [privacy
  statement](https://docs.github.com/en/site-policy/privacy-policies/github-general-privacy-statement)
  applies. It installs nothing until you choose to update. To stop both requests, turn off **Check for
  updates automatically** in Settings. **Updates** in Settings then still checks when you open it.
- **Your own systems.** It tests that each connection still works, signing in with the details you gave.
  It looks through each system for [Find](find.md) every 15 minutes, or less often where its integration
  says so, which you can turn off for each system. It runs the [routines](routines.md) that are switched on. A website you add in the app is asked
  every 15 minutes whether it answers, until you switch that off.
- **For a website you added**, its domain's name servers and the registry the domain is registered with.
  To find the registry it reads a public list at `data.iana.org`. A check of the website's links also
  asks the websites they lead to. Those requests name incentru and its version.
- **Servers you paired** with the app, directly or through the relay you chose. A relay, also the one
  InCentru Cloud runs, sees the internet addresses at both ends but can't read the traffic.

`incentru up`, the program on a server, looks through your systems and runs routines in the same way. If
an integration from the marketplace is installed, it reads the marketplace's list at github.com once a
day, to warn you when a version was withdrawn. A server set up for pairing answers apps that look for it
on the local network, with its name. On a server that joined InCentru Cloud, updates come from there.

`incentru mcp`, which an AI tool starts, connects to a system when the AI tool uses it.

## When you ask

- **Do something in a system**, from a form, a task or an AI tool: that system.
- **Update incentru:** the files come from github.com.
- **Open the page to add a system or a system's own page, or install or update an integration:** the
  marketplace's list and the integration come from github.com. Opening a page fetches the list only when
  the one kept on your computer is more than a day old. **Systems**, **Settings** and **Find or do** fetch it the
  same way, to say what can be updated, unless **Check for updates automatically** is off.
- **Add a system by its web address:** that website, and the one it sends visitors to.
- **Add a mailbox by its email address:** for a provider incentru doesn't know, the name servers of the
  address's domain and the settings page mail programs look for at that domain and at its mail provider.
  The domain itself is asked with the whole address, because some answer differently for each; the
  provider only with the domain. The password goes only to the mail servers.
- **Check up a website:** the website, its name servers and its registry, and some of the other websites
  it links to.
- **Sign in with Google, Microsoft or another provider:** that provider, straight from your computer.
- **Messages to your phone:** ntfy.sh, a public service, or an ntfy server of your own. Email and chat
  messages go through the system you chose. People's names and email addresses are replaced; names of
  systems and addresses of websites are not.
- **Approvals on your phone:** the app answers your phone on your own network.
- **The activity record to your log system:** the server you name (see [Sending the activity log to a
  SIEM](siem.md)).
- **A local model:** the model program on your computer or your own network. incentru can ask that
  program to download a model.
- **Links** to the documentation, the marketplace and the website open in your browser.

## Your AI tool

An AI tool you connect gets results with people and other hidden values replaced by placeholders, as
[Masking](masking.md) describes. The tool sends what it gets, and what you type into it, to its own
provider, under that provider's terms. incentru itself sends nothing to an AI provider.

## If you join InCentru Cloud

Joining is your choice and needs a setup key. incentru then sends InCentru Cloud this machine's name,
system and version, which kinds of system it can connect to, the connections you choose to bring in, how
busy it is, its locks, what state each run is in, and numbers that show whether its activity record was
changed. The data of runs is encrypted with your organisation's key before it leaves.

A server also sends the names of the systems it holds, what their integrations can do, and the names and key
fingerprints of its paired apps. On your own computer this is off until you turn it on, and
`incentru settings organisation-systems off` turns it off anywhere.
[Sharing local system names](cloud.md#sharing-local-system-names) says more.

An organisation can also collect [the records of your AI sessions](oversight.md), only with a setting its administrators
sign. The app then says so on every page, and shows on each session what was sent and who opened its names. The records are
encrypted with your organisation's key and hold placeholders instead of names. What you and your AI tool write to each
other is not in them.

Some things InCentru Cloud can read, such as the tool calls of its assistant chats. [The security
model](security-model.md#incentru-cloud-when-enrolled) lists them.

## What stays on your computer

Your connections, settings, activity record, [the record of each AI session](client.md#session-records)
and the list of people and things for Find are kept in one folder: `%APPDATA%\incentru` on Windows, `~/Library/Application Support/incentru` on macOS,
`~/.config/incentru` on Linux. A server keeps them in `/var/lib/incentru`, on macOS in
`/Library/Application Support/incentru`. Passwords and what was read from your systems are encrypted
with a key kept in the same folder, so protect the folder as you would the passwords. The [security
model](security-model.md#the-machine-incentru-runs-on) lists what is in it, file by file.

On Windows, the app shows its pages with Microsoft Edge WebView2, which Microsoft provides and updates
under its own [privacy statement](https://privacy.microsoft.com/privacystatement).

A [file you give your AI tool](files.md) is copied there too, encrypted, and removed after 24 hours.

## Remove everything

1. To delete what incentru keeps, use **Settings → Your data → Delete everything**, or `incentru data
   delete --yes`.
2. Then uninstall it: **Installed apps** on Windows, the Trash on macOS, or your package manager. On a
   server, `sudo incentru server uninstall --purge` does both.

Uninstalling alone keeps your connections and settings, in case you install incentru again. What incentru
did in your systems, and what other services received, stays with them.

## Questions

Ask in an [issue](https://github.com/InCentru/incentru/issues), or, if it should not be public, as
[SECURITY.md](../SECURITY.md) describes.
