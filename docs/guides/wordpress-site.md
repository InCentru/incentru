# Look after a WordPress site

What you get, in about fifteen minutes:

- incentru tells you when your website is down, and when it is back.
- One page says what to fix on the site, in plain words, and who can usually fix it.
- You find spam accounts, and remove them after seeing exactly what will go.

You don't need an AI tool, an account with us or a terminal.

**Want to look first?** Choose **Look around first** when incentru opens, or **Start
Example Org** on **Systems**. Everything below works there too: its website is called `website`, and
its WordPress is called `website-admin`. The pictures show it.

## What you need

- The address of your website.
- For the spam accounts: WordPress 5.6 or newer, an address that starts with `https://`, and an
  administrator account.

## 1. Install incentru and add your website

1. [Download the app](../install.md#download) for your computer and open it.
2. Type your website's address in the field and click **See what is there**.
3. Leave the website ticked and add it. There is nothing to sign in to: incentru looks at the site the way a visitor
   does. Click **Go on**.
4. Choose **Tell me when the website is down** and click **Start with this**.
5. At **Do you use an AI tool?** choose **Not now** and click **Open incentru**.

Beside Tasks, incentru says whether your website answers. Its page in **Systems** says until when its certificate is valid
and how long its domain is registered.

## 2. Connect WordPress

This lets incentru see and change the accounts on the site. You can skip it and still do the
check-up and the routine.

1. Open **Systems**, click **Add a system**, find **WordPress** and click **Sign in with WordPress**.
2. Type your **Site address** and click **Sign in with WordPress** again. Your site opens in the
   browser.
3. Sign in there as an administrator and approve incentru. There is nothing to copy.
4. Close that page and return to the app. incentru checks the sign-in and adds your site.

![The form to add WordPress, with the steps for making the password yourself beside it](../images/guide-site-connect.png)

WordPress makes a password for incentru alone. It is kept encrypted on your computer, it is not the
password you sign in with, and you can take it back at any time: in WordPress, open **Users**, then
**Profile**, and look under **Application Passwords**.

On a WordPress older than 7.0 you make that password yourself. Click **or make the password
yourself** in the form, follow the steps beside it and click **Add WordPress**.

## In the first week

### A check-up: see what to fix

1. Open **Tasks**, then **Check-up**, and click **Check up** next to your website. It takes up to a minute.
2. Read **Fix now** first. Each point says what it means, what to do and who can usually do it.
3. Click **Save as a PDF** to send the page to your hosting company or whoever looks after the site.

![A check-up of a website: the certificate runs out soon, and WordPress is old](../images/guide-site-check-up.png)

After something was fixed, **Check again** says what is better and what is new.

### A task: find spam accounts

1. Open **Tasks** and click **Find spam accounts**.
2. Under **When they signed up**, choose a period, such as **The last 30 days**. Click **Next**.
3. Leave **Remove these accounts** unticked and click **Next: check the changes**. You get the list
   of subscribers who signed up, and nothing changes.
4. Read the list. If all of them are spam, go **Back**, tick **Remove these accounts**, and look at
   the check again.
5. Click **Make the changes** only when every account on the list should go.

![The check step of Find spam accounts, listing the four accounts and their posts that would be removed](../images/guide-site-task.png)

Removing an account also deletes its posts and pages, and **can't be undone**. If real people are on
the list too, use **Username or email contains** on the first step to narrow it down.

### A routine: hear when the website is down

**Tell me when the website is down** looks every 15 minutes. It tells you once when the site stops
answering, and once when it is back. Adding the website turned it on.

To see it, open **Tasks**, then **By themselves**. Click it to see its switch. If it is not in the list, find
it under **Ready-made routines**, click **Turn on**, then **Turn it on**.

![The routine Tell me when the website is down, turned on](../images/guide-site-routine.png)

It looks only while your computer is on. To be told by email or on your phone, open **Settings**, then
**How to reach you**. To watch day and night, [run incentru on a server](../servers.md).

## If something goes wrong

- **WordPress doesn't show Application Passwords.** The site may not use `https://`, or a security
  plugin turned them off. Ask your hosting company.
- **The check can't sign in.** Check the username, and make a new application password. The account
  must be an administrator.
- **The check can't reach the site.** Open the same address in your browser to see whether it works.
- **Something else.** Open **Settings**, then **Help**: it says what is wrong and has a button for what
  incentru can fix.

To stop incentru using WordPress, open **Users**, then **Profile** in WordPress and click **Revoke**
next to `incentru`.

## Next

- [Manage the people on your WordPress site](wordpress-users.md): roles and new passwords.
- [Website checks](../website-checks.md) and [many websites for many clients](../clients.md).

## With an AI tool

You can ask for the same things in your own words, such as "which of last month's sign-ups look like spam?".
It sees stand-ins instead of names, and changes wait for your OK: see [AI tools](../ai-tools.md).
