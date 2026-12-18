# Manage your WordPress users with your AI, safely

Ask your AI to find spam accounts, give someone editor rights or reset a password on your
WordPress site. incentru does the work on your computer. Your AI sees a stand-in such as
`[name 1]` in place of each person's name and email address, and nothing changes on your site
until you approve it.

This takes about ten minutes.

Try it on Example Org first: press **Start Example Org** in the Client (or run `incentru demo`),
then use the `demo-wordpress` connection.

## What you need

- A WordPress site, version 5.6 or newer, and an administrator account on it.
- incentru, open in your browser, with your AI tool added (see [Before you start](README.md#before-you-start)).

## 1. Make an application password in WordPress

An application password lets incentru sign in to your site without your real password. You can
take it back at any time.

1. Sign in to your site's admin area (usually `www.your-site.org/wp-admin`).
2. Go to **Users**, then **Profile**.
3. Scroll down to **Application Passwords**. Type `incentru` as the name and click **Add New
   Application Password**.
4. WordPress shows the new password once. Copy it now.

If you don't see Application Passwords, your site may not use a secure (`https://`) address, or a
security plugin may turn them off. Ask whoever runs your hosting.

## 2. Add your site to incentru

1. In incentru, open **Systems** and click **Add a system**.
2. Type `WordPress` in **Search systems**, and click **Install** on **WordPress**. Then
   click **Set up**.
3. Fill in the form:
   - **Site address**: your site's address, such as `www.example.org`.
   - **WordPress username**: the name you sign in with. The account must be an administrator.
   - **Application password**: the password from step 1. incentru stores it encrypted on this
     computer. It is never shown again, here or to any AI.
4. Click **Test**. When the test passes, click **Save system**.

## 3. Choose what your AI may see

When the system is saved, click **See what the AI gets**. It opens **Privacy** for your site.
Check that **Hide people** is chosen (it is marked recommended): your AI gets stand-ins for names,
email addresses and usernames, and sees plain details such as roles and sign-up dates.

If you want your AI to judge spam by the usernames, choose **Hide personal details only**:
usernames are shown, names and email addresses stay hidden. You can change this at any time (see
[Choose what your AI may see](choose-what-your-ai-sees.md)).

## 4. Ask your AI

Open your AI tool and paste a request. Home in incentru shows these under **Things you can ask**,
each with a Copy button. Use the name you gave your site in incentru:

- *In My Site, list the subscribers who signed up in the last 30 days and tell me which look like
  spam accounts. Don't remove anyone yet.*
- *In My Site, make Jordan Example an editor.*
- *In My Site, give Jordan Example's account a new temporary password.*

Your AI answers with stand-ins, for example "`[name 3]` and `[name 7]` signed up within a minute
of each other and have never logged in". To see who they are, open **Activity** in incentru and click **Read it** on the AI session: the
conversation shows the same answer with the real names filled in. Only you, at this computer, see
them.

## 5. Approve the change

When your AI asks to change something, such as a role, a password or removing an account,
incentru holds the change. Home shows it under **Waiting for you**, in one sentence with the real
names. Click **Approve** to let it happen. To see each value before and after, or to stop it,
click **See the details**, then **Decline…**.

![A change waiting for approval](../images/approvals-detail.png)

For a new password, your AI chooses a temporary one: ask it to tell you what it is. Give it to the person by phone or in person, and ask them to change it after they sign in.

A change waits 10 minutes for you. You can also approve from your phone: see **Approve from your
phone** in **Settings**.

## What your AI sees, and what you see

| | Your AI | You, in incentru |
|---|---|---|
| Names, emails, usernames | `[name 1]`, `[email 1]` | the real ones |
| Roles, sign-up dates | shown | shown |
| Your application password | never | never shown again |

## How to stop it

- To stop every AI tool at once, open **Settings** and, under **Pause AI access**, click **Paused**.
- To stop incentru using your site, go to WordPress, **Users**, **Profile**, and click **Revoke**
  next to the incentru application password.

## If something goes wrong

- **The test says it can't sign in.** Check the username, and make a new application password:
  the one you pasted may have a missing character. The account must be an administrator.
- **The test says it can't reach the site.** Check the site address, and try it in your browser.
- **Your AI says it doesn't know incentru.** Restart your AI tool. Open **Health** in incentru:
  it says in plain words what is missing, with a button that fixes it.
- **Nothing shows under Waiting for you.** The change may have waited longer than 10 minutes. Ask
  your AI again.
