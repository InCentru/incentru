# Mailboxes

incentru can read a mailbox, such as the shared office address or the one your website's contact
form writes to. Your AI tool can count and find messages, read them, turn form messages into a
table, and read a supplier's price list sent as a spreadsheet. incentru only reads unless you allow
changes, and it never deletes mail. Sending mail is done with the SMTP connector.

## Set up email from your address

In the incentru app, choose **Add a system** and type your email address, or choose **Mailbox** or
**SMTP mail**. incentru finds the mail servers, and for a large provider shows how to make an app
password and links to the page for it. Paste the password and press **Set up email**. That sets up
sending and, if you tick it, reading the mailbox. incentru sends a test email to the same address;
when that can't be sent, nothing is added.

On a server:

```sh
incentru connection email office@example.org --read
```

`--tell` also has what can't wait and the morning summary come to the address. `--yes` accepts mail
servers on another domain than the address, which incentru otherwise asks you to confirm.

incentru looks in this order, and asks no other service:

1. its own list of large providers, by the address's domain or by the mail servers (MX) in its DNS;
2. the domain's SRV records ([RFC 6186](https://www.rfc-editor.org/rfc/rfc6186));
3. the settings the domain publishes for mail programs (`autoconfig`), then those of the domain its
   mail goes to. They are read over https only.

What large providers allow:

| Provider | What you need |
|---|---|
| Gmail and Google Workspace | An app password, which needs 2-Step Verification. The person who manages a work account may have switched app passwords off. |
| Yahoo Mail, AOL, iCloud Mail, Fastmail, Yandex Mail, Infomaniak | An app password. For iCloud Mail on your own domain, Apple may want your iCloud address as the user name: set it up by hand if the password is refused. |
| GMX, WEB.DE, mail.com, Zoho Mail, Orange | Your password, once access for mail programs is switched on in the settings |
| Microsoft 365 | No password: a connected system that can send mail for the address does it |
| Outlook.com, Hotmail, Proton Mail, Tuta | Programs can't sign in with a password. Use another address, a chat or your phone. |

## Add a mailbox by hand

In the incentru app, choose **Add a system**, then **Mailbox** and **Set it up by hand**, and give:

- **Incoming mail server (IMAP)**: your mail provider's help pages list it, often `imap.` followed
  by the provider's domain, such as `imap.example.org`.
- **Email address or user name**: what you sign in to the mailbox with.
- **Password or app password**: see below.

On a server, the same works from the command line:

```sh
incentru connection add mailbox --name office-mail --set host=imap.example.org \
  --set username=office@example.org --secret password
incentru connection test office-mail
```

```
works
  ok   Signed in
  ok   214 messages in INBOX, 18 unread
  ok   Reads only: incentru changes nothing
```

### App passwords

Most mail services with two-step sign-in don't let programs sign in with your own password. Make an
**app password** for incentru in your account's security settings and use that. It stays on this
computer, encrypted, and you can withdraw it at any time.

Mailboxes that only allow a Microsoft or Google sign-in and offer no app password, such as many
Microsoft 365 mailboxes, can't be read this way: this connector signs in with a password only.

### More settings

- **Port** and **Encryption**: 993 with TLS unless your provider says otherwise; 143 with STARTTLS
  is also offered. incentru never reads mail over an unencrypted connection.
- **Folder**: the folder read when none is named, INBOX unless you change it.
- **Let incentru mark messages read and move them**: off unless you turn it on. Off, incentru
  opens folders read-only and reading a message leaves it unread.
- **New mail to watch for**: words in the sender or subject the New mail watch looks for, such as a
  supplier's name or "Order form".

## What it can do

| Action | What it does |
| --- | --- |
| List folders (`folders`) | Each folder with how many messages it holds and how many are unread. |
| Count messages (`count`) | How many messages match: by sender, recipient, subject, dates or unread. |
| Find messages (`find`) | The messages that match, newest first, with date, sender, subject, size and attachments. It reads no message text. |
| Read a message (`read`) | One message's text and the list of its attachments. |
| Read form messages (`records`) | The "Name: value" lines of each message, such as those a website's contact form sends, so your AI can put them in a table. |
| Read a spreadsheet attachment (`attachment_rows`) | The rows of a CSV or Excel file attached to a message. |
| Mark messages read (`mark_read`) | Only when changes are allowed. |
| Move messages (`move`) | Only when changes are allowed and the server can move messages in one step. |

Your AI tool reads the names of a spreadsheet's columns. An attachment whose first row has an email address, a phone
number or an account number is read as one without headings. List attachments that start with other data, such as people's
names, under **Spreadsheets without column headings**. See [Column names](spreadsheets.md#column-names).

Ready-made tasks: **How much unread mail?**, **Find mail from someone**, and **List this week's
form messages as a table**, which you give to your AI tool.

## Watch

**New mail** tells you about messages that arrived since the last check, only those from the
senders or with the words you watch for, if you set any. The first check only notes what is
there. incentru remembers the highest message number it saw in each folder, in the `mailbox`
folder of its state directory, never a message.

## What your AI sees

Senders' and recipients' names and addresses get placeholders at the recommended privacy setting.
Subjects and message text are written by people outside your organisation, so they are treated as
free text: kept back at the recommended setting, or sent with the names in them hidden at **Hide
personal details only**. Dates, sizes and counts reach your AI as they are. See
[Masking](masking.md).
