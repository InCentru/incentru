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
- any email address, phone number, IBAN or Romanian personal numeric code (CNP);
- the fields your privacy settings hide from AI tools. A copy is stricter than what an AI tool
  sees: even when your AI may see people's details, a copy replaces them. Only fields that say
  nothing about a person, such as a state or a department, are kept as they are;
- values that look like a password or a key, which are left out.

A name incentru doesn't know from your systems, such as a person mentioned in a ticket who has
no account, can still be in the copy. **Read the copy before you send it.** A copy without names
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

## Your copies

**Your copies**, on the same page, lists the copies on this computer with what they were made of.
This list shows the real titles, because it never leaves your computer. **Forget** deletes a
copy's stand-ins for good: its files and answers can no longer get their names back.

The copies are kept in the `copies` folder of incentru's state directory, each one encrypted with
the key of this computer, like the [index](find.md) and the [secrets](secrets.md).
