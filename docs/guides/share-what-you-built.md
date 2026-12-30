# Share what you built

You made a [task](../tasks.md#making-your-own) that others could use, or your AI tool
[added an action](../integrations.md#add-an-action-it-lacks) that an integration lacks. This guide shows how to offer it to
everybody who uses incentru. It takes about ten minutes and needs no AI tool.

You need a GitHub account, which is free. Without one, save the file in step 3 and give it to somebody who has one.

## 1. Open what you want to offer

- **A task:** open it, click **Change this task**, then **Offer it to everybody**, below its steps. Save your changes first.
- **An action you added:** open it under **Tasks**. Run it once if you haven't, so that incentru can make a test for
  it. Then click **Offer it to everybody** at the top.

Nothing has left your computer yet.

## 2. Check what would leave

The page shows all of it. incentru has already taken out what it recognises:

- names, logins and email addresses of the people in your connected systems, and your own list of words to hide;
- phone numbers, passwords and keys;
- web addresses, servers and folders of your own.

Where something was taken out of a text, you see a mark such as `[name]`. **Write the text again** so that it makes sense to
a stranger: "Close tickets for [name]" becomes "Close old tickets". Nothing can leave before every text is right.

Then **read the rest yourself**. incentru can't recognise a name that is in none of your systems, such as a
supplier's or a project's. Open **The other texts in it**, **The fixed values in it** and **The whole file**. If a fixed value
says something about you, change the task or the action first. When you have read it all, tick the box above the buttons.

The test of an action is made from what a run looked like: which fields came back, and whether each was a number or a
text. Its values are invented.

## 3. Send it

Click **Open GitHub**. GitHub gets the text as soon as its page opens, and nobody else sees it yet. On that page:

1. If GitHub asks you to **fork this repository**, say yes. It makes a copy under your name to send the change from.
2. If the large box is empty, paste. incentru copied the text when you clicked.
3. Click **Propose changes**, then **Create pull request**.

From then on it is **public**, with your GitHub name beside it. The first time, a comment asks you to accept the
contributor agreement: answer it as it says.

Or click **Save the file** to keep it, or to give it to somebody who can send it.

## What happens next

Somebody reads it and may ask you something on the same page. Once it is accepted, an action comes to everybody with the
next update of its integration. In a terminal,
`incentru integrations list` then says that the integration can do this itself, and you can remove yours.

## When it can't be offered

- **"Run it once, then offer it"**: the action hasn't run since it was added or changed.
- **"Offer that action first"**: the task uses an action that only you have. Once the integration has it, change the task
  to use it.
- **"isn't an integration of the marketplace"**: the action belongs to a plain web connection or to an integration you
  installed from a folder, so others have nothing to add it to.
- **"belongs to an organisation"**: what is made on a computer that an organisation manages is not offered from it.

From a terminal, `incentru tasks offer <task>` and `incentru integrations offer <integration> <action>` do the same.
