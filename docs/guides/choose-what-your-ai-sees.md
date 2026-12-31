# Choose what your AI may see

incentru stands between your AI tool and your systems. Every time your AI reads something, incentru
decides on your computer what the AI gets: the value itself, a stand-in such as `[name 1]`, a short
summary, or nothing. This guide shows how to choose, how to check, and how to correct it later.

Passwords and keys are never sent to any AI, whatever you choose.

## 1. Pick a starting point

You start with **Hide everything**. New systems follow your choice for every system. Updates
keep the choices you already have: if you installed version 0.4.4 or earlier, you started with
**Hide people**.

Open **Privacy**. When you add a system, you may see one or two suggestions, with the values
your AI would get. Suppose your AI
counts tickets and reports four with `[value 1]` and two with `[value 2]`. It cannot tell which
group is open. Click **Show** for `status` on the helpdesk and ask it to count again. It can now
see “open” and “closed”. Names and messages stay hidden. **No thanks** stops that suggestion
for this system. You can change your mind under **Field by field**.

When the AI runs into a hidden field, it can give you a link to that field. Privacy explains
what it tried. Only you can show the field. To change the starting point for all systems,
choose one of the four presets.

- **Hide everything**: your AI sees field names and how many records there are, no values. It can
  still count, compare and plan.
- **Hide people**: names, emails, phone numbers, addresses, logins and text people
  wrote are replaced by stand-ins such as `[name 1]`. Plain fields such as status, dates and
  departments are shown.
- **Hide personal details only**: names, emails, phone numbers and addresses are replaced. Logins
  and ids are shown, and text people wrote is shown with the names it holds replaced.
- **Show everything (I trust this AI)**: your AI sees the data as it is.

Click one and click **Save**. Your AI gets the new choice from its next call.

![The four choices on the Privacy page](../images/privacy-presets.png)

## 2. Check before it reaches your AI

Beside the choices, **What your AI gets** shows one record: **On this computer** as it is, **Your
AI** as your AI gets it. It starts with an invented person. Click **See it on one of your records**
to check it with one of your own people or records; it is read on this computer and not sent to any AI.

![A record on this computer and what the AI gets](../images/privacy-preview.png)

## 3. Choose differently for one system

A website and a helpdesk may need different choices. On the Privacy page, click a system to
choose for it alone. Each kind of detail has its own setting:

- **Hidden**: replaced by a stand-in such as `[name 1]`.
- **Summary**: a short summary written on this computer by a model you run yourself, with names
  replaced. It needs a model on this computer; see **Local model** on the same page.
- **Names replaced**: shown, with the names it holds replaced by stand-ins.
- **Shown**: shown as it is.
- **Left out**: not sent at all.

Some systems add their own settings, such as **Ticket text** for a helpdesk (see
[Answer helpdesk tickets without sharing customer names](helpdesk-without-customer-names.md)).

![The settings for one system](../images/privacy-system.png)

## Fix it from a conversation

After your AI has worked with a system, open **Activity**, click **Read it** on the AI session, and open **What your
AI saw**. It lists every detail your AI got from each system, and how it got it.

- Under **Worth a look**, incentru suggests details you may want to treat differently. Click
  **Always hide this** or **Fine to share**, or **No thanks** to decline sharing it.
- To change any other detail, click **Change** next to it, choose **Always hide this** or
  **Fine to share**, and then **Only on** that system (the button names it) or **On every system**.

The change is saved in your privacy settings, and your AI gets it from its next call.

![What your AI saw in one conversation](../images/session-review.png)

## Questions

- **Can my AI still do useful work if it sees stand-ins?** Yes. A stand-in is the same throughout
  a conversation, so `[name 1]` is always the same person. When your AI asks to act on `[name 1]`,
  incentru puts the real name back on your computer before it reaches your system.
- **Who sees the real values?** You, at this computer, in **Activity**. Your AI
  tool and the company behind its model don't.
- **Where can I read the details?** [Masking](../masking.md) explains every
  setting.
