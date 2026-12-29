# Who has access

![Who has access: someone who left Example Org and still has an account on its website](images/app-access.png)

**Systems**, then **Who has access**, shows everyone's accounts side by side: a row for each person, a
column for each system. In each place it says whether the account is on, whether it is an
administrator and through which group or role, whether it signs in with a second step, and the
last sign-in. What a system does not say is shown as **not known**, never as "no". What it says of
none of its accounts is told once, under the table: "website-admin
doesn't say: whether an account is on". Each filter says for how many other accounts it is not known.

The buttons above the table show only:

- **Left, still has access**: people who left, by your main list of people, and still have an
  account somewhere else.
- **Administrators** in any system.
- **No second step**: they can sign in without one.
- **Not signed in for 90 days**, by an account's last sign-in.
- **Off in one, not in another**: turned off in one system, with an account in another that is on, or
  may be.
- **Not in** your main list of people.

**Take access away** beside a person opens **Someone is leaving** for only the accounts the button above
the table found, such as the one without a second step. Their other accounts are left alone, and nothing
changes before you have seen every change and said OK.

Customers, subscribers and contacts are left out, unless you tick **Customers and contacts too**.

## Your main list of people

One system says who works with you: usually the staff directory or the HR system. When only one of
your systems can be it, incentru uses that one and says so; otherwise it asks. **Change** picks
another.

Someone is shown as left for one of three reasons, and the row says which:

- **Turned off in** the main list.
- **No longer in** the main list: incentru saw them there before. It remembers the people who
  disappear from a directory, identity or HR system, and from the main list.
- **Not in** the main list, **but has an address at** one of the domains its people have theirs at. This
  finds people who left before incentru was there. It may also be a shared mailbox, or someone who
  was never on the list: the words say only what incentru knows.

While the main list has not been read to its end, for example because it is longer than the system's
limit, only the first reason is used, and the page says so.

**Someone is leaving** opens that task with the person filled in. **This is fine** takes an account out
of the list for the reason shown, such as a shared mailbox; it comes back when there is another
reason, or when you choose **Check it again** below the table. The morning check looks for people who
left too (see [Routines](routines.md)).

On a server or in a script, `incentru access` prints the same table. It writes names on a terminal only: in
a file, or read by another program, they are replaced.

## One task for several people

Tick people in the table, on as many pages as you need, and choose a task from the bar at the bottom.
It is the same task as for one person, such as **Someone is leaving**, for up to 100 people at once.
You see every change first, person by person, and say OK once. When something fails for one person,
incentru goes on with the next, and the result says for whom it failed. Each step can be undone by
itself for 30 days. See [Tasks](tasks.md).

A task that asks for a password, or makes accounts, is for one person at a time. An AI tool can't
start a task for several people.

## Access reviews

![An access review: an answer for every account](images/app-access-review.png)

An access review is a list of who had access on a day, with your answer for every account.

1. In **Who has access**, choose who the review is about with the buttons and the list of systems, then
   **Start an access review**. The list is kept as it is now and does not change any more. Accounts that are
   turned off are not in it.
2. For each account choose **Keep** or **Remove**. **Keep all shown without an answer** fills in the
   rest of what you see. You can stop and go on later.
3. When every account has an answer, choose **Finish**. You can add who did the review. The answers
   can't be changed after that.
4. **Take access away** opens **Someone is leaving** for the people whose accounts you marked, only in
   the systems you marked. Over 100 people are done in rounds of 100. Accounts in a system without
   a part for that task are listed under **Do this by hand**, to tick when you have done them.

The review shows how many of the accounts are taken away. **Access reviews**, below the table, lists the
reviews you made and deletes them.

The routine **Access review** makes one every quarter and tells you when it is ready (see
[Routines](routines.md)).

## Save the result

**Save the result** on a review, and **Save this list** under the table, make a spreadsheet, a CSV file or
a PDF. It starts with the date, the main list of people, who did the review, the counts, and what
the systems did not say. A PDF holds up to 5,000 accounts.

- **Without names** replaces people's details, as in [Share without names](share-without-names.md).
- **With names** is the list as it is, for an auditor or your own files. incentru keeps no copy of it, and
  `with-names` is in the file's name.

## What is kept here

Reviews stay on this computer, locked with its own key, until you delete them. An AI tool can't read
them.
