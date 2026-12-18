# Mailboxes

incentru can read a mailbox, such as the shared office address or the one your website's contact
form writes to. Your AI tool can count and find messages, read them, turn form messages into a
table, and read a supplier's price list sent as a spreadsheet. incentru only reads unless you allow
changes, and it never deletes mail. Sending mail is done with the SMTP connector.

## Add a mailbox

In the InCentru Client, choose **Add a system**, then **Mailbox**, and give:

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
