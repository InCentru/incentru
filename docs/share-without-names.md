# Share without names

Sometimes you need to send a list or a page to someone else: a supplier, a colleague in another
team, a forum, or an AI chat in your browser. incentru can save a copy of it with people's names,
email addresses and other details replaced by stand-ins such as `[name 1]`. What each stand-in
stands for stays on your computer, locked, so the names can be put back when the copy, or an
answer to it, comes back.

This works without an AI tool and without an account.

![A person's page with "Save a copy without names" open](images/share-person.png)

## Save a copy without names

1. Open a person's page, a thing's page (a ticket, an order, a group…) or the results of a search
   on Find.
2. Choose **Save a copy without names** (on Find: **Save these results without names**).
3. Read **What will be replaced**: how many names, email addresses, phone numbers and other
   details get stand-ins, which fields are left out (such as passwords) and which are kept as
   they are (such as a department or a state). A few rows show how the copy will look.
4. Choose **Spreadsheet (Excel)**, **CSV** or **PDF**. The file goes to your Downloads folder.
   Its name says what it is and when it was made, such as `person-without-names-2026-12-18.pdf`,
   never who is in it.

A list saved by a routine is a copy too: on the routine's page, **Save a copy without names**
under a run saves the same list as a spreadsheet, CSV or PDF.

[Who has access](access.md#save-the-result) and an access review are saved the same way. Only those two can
also be saved with names.

## What gets replaced

incentru replaces what it can recognise:

- the names, email addresses and logins of the people in your systems, as incentru knows them;
- [your own words](#your-own-words): names of clients, projects or places you always want replaced;
- any email address, phone number, IBAN or Romanian personal numeric code (CNP);
- the fields your privacy settings hide from AI tools. A copy is stricter than what an AI tool
  sees: even when your AI may see people's details, a copy replaces them. Only fields that say
  nothing about a person, such as a state or a department, are kept as they are;
- values that look like a password or a key, which are left out.

A name that is in no system and not in your own words, such as a person mentioned in a ticket who
has no account, stays in the copy. **Read the copy before you send it.** A copy without names
is not anonymous: someone who knows the people may still recognise them from what is left.

## Put the names back

The same stand-in always means the same person within one copy, so an answer can refer to
`[name 1]` and you will know who is meant.

- **A file comes back.** Open **Copy safely** (from Home), then **Open a copy you saved** and
  choose the file. It also works with a spreadsheet or CSV file someone changed and sent back.
  incentru shows it with the names back, and **Save with names** saves that version on your
  computer.
- **An answer in words comes back.** Paste it under **Paste the answer** on **Copy safely** and
  choose **Put the names back**. incentru finds the copy it belongs to, or you can choose it.
  Stand-ins written a little differently, such as `[Name 1]` or `[name1]`, still work. Stand-ins
  that are not from that copy are listed.

Only the computer that made a copy can put the names back. A PDF says so at the foot of every
page.

## Copy safely: text for any chat

![Copy safely with a copy and an answer](images/share-copy-safely.png)

**Copy safely** works with any text, with any AI chat in a browser, a forum or an email, with no
AI tool set up and no subscription:

1. Paste the text under **Your text** and choose **Make a safe copy**.
2. Check the copy (stand-ins are highlighted), then **Copy** it and paste it where you need it.
3. When the answer comes, paste it under **Paste the answer** and choose **Put the names back**.

![An opened copy with the names put back](images/share-open.png)

The page works with no system connected too: then only your own words and what incentru recognises
by its shape, such as an email address, are replaced.

## From any app: the menu or a shortcut

With [the incentru app](client.md#its-own-window) you don't need to open the page. Copy the text
where it is, then choose **Make what I copied safe** in the menu of incentru's icon, and paste.
A notification says what was replaced: "3 names and 2 email addresses replaced". When the answer
comes, copy it, choose **Put the names back in what I copied**, and paste it where you want to
read it.

- incentru reads what you copied only when you ask, never by itself, and writes nothing of it in
  its logs or notifications.
- What you paste is plain text: the formatting of a web page or a document goes, because the names
  are in it too. When you copied a picture or a file, nothing changes.
- While incentru works, a short text takes the place of what you copied, so the names cannot be
  pasted by mistake. If something goes wrong, what you copied comes back and incentru says that it
  still has the names.
- Texts you make safe one after the other belong together: the same person keeps the same stand-in,
  so you can go on with one chat. After 12 hours without one, the next text starts again at
  `[name 1]`.

**A shortcut does the same.** Turn on **Copy safely with a shortcut** under **This app** in Settings. It is
off until you do. The keys are Ctrl+Alt+Shift+C to make it safe and Ctrl+Alt+Shift+V to put the
names back (Ctrl+Option+Cmd+C and V on a Mac), and you can change them. Copy the text first: the
shortcut does not copy it for you.

| System | What to know |
|---|---|
| Windows | The new text stays out of the clipboard Windows shares with your other computers. |
| macOS | macOS may ask whether incentru may paste from other apps: allow it, or incentru cannot read what you copied. The new text stays on this Mac. |
| Linux with X11 | Pasting with the middle mouse button still gives what you selected, with the names: use Ctrl+V. |
| Linux with Wayland | A small incentru window opens for a few seconds, because Wayland gives the clipboard only to the window you are in. Your desktop may ask you to allow the shortcut, and may choose other keys. |

Where the desktop offers no shortcuts, Settings says so. You can then set one yourself in the
desktop's keyboard settings, for the commands `incentru-tray --copy safe` and `incentru-tray --copy
back`. On Linux both are also in the menu that opens with a right click on incentru among your apps.

A clipboard manager that keeps what you copy also keeps the original text.

## Your own words

Under **Your own words** on **Copy safely**, list the names of clients, projects or places that
should always be replaced, one on each line, and choose **Save**. They are replaced in every copy,
list and report made without names, also when no system is connected. The names and email addresses
of [your clients](clients.md) are replaced too, without being listed.

- A word is replaced where it stands as a whole word, whatever its capitals: with `Ana` in the
  list, "ANA" is replaced and "Anabel" is not. A word of two letters is replaced only as you wrote
  it, so `IT` leaves "it" alone.
- Other forms of a name are other words: add them on their own line.
- The list has up to 500 words or names of up to 80 characters. It stays on this computer, and a
  [setup file](client.md#move-to-another-computer) carries it.
- What your AI tools read from your systems follows [Privacy](masking.md), not this list.

## Your copies

**Your copies**, on the same page, lists the copies on this computer with what they were made of.
This list shows the real titles, because it never leaves your computer. **Forget** deletes a
copy's stand-ins for good: its files and answers can no longer get their names back.

The copies are kept in the `copies` folder of incentru's state directory, each one encrypted with
the key of this computer, like the [index](find.md) and the [secrets](secrets.md).
