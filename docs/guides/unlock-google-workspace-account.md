# Unlock a Google Workspace account

When someone in your organisation is locked out, ask your AI to let them back in. InCentru does
it on your computer. Your AI sees a stand-in such as `[name 1]` in place of the person's name and
email address, and nothing changes until you approve it.

"Locked out" means one of two things in Google Workspace:

- **The account is suspended**: an administrator or Google stopped it, and the person can't sign
  in at all. Your AI can **unsuspend** it.
- **The person forgot their password**: your AI can **set a new password**, which you then give
  to them.

## What you need

- A Google Workspace administrator account that can manage users.
- InCentru, open in your browser, with your AI tool added (see [Before you start](README.md#before-you-start)).
- A **service account key** for Google Workspace. This is the one technical part, done once. If
  someone else looks after your Google Cloud, send them the steps in
  [Google Workspace setup](../connectors.md#google_workspace); they give you a key file and the
  email of the administrator InCentru should act as.

## 1. Add Google Workspace to InCentru

1. In InCentru, open **Systems** and click **Add a system**.
2. Type `Google` in **Search systems**, and click **Set up** on **Google Workspace**.
3. Fill in the form:
   - **Service account key**: open the key file in a text editor, copy all of it and paste it
     here. InCentru stores it encrypted on this computer. It is never shown again, here or to
     any AI.
   - **Administrator to act as**: the administrator's email, such as `admin@example.org`.
4. Click **Test**. When the test passes, click **Save system**.

![Setting up Google Workspace in InCentru](../images/guide-google-workspace-setup.png)

InCentru then shows **What your AI may see**. Keep the recommended choice, **Hide people**.

## 2. Ask your AI

Open your AI tool and paste one of these, with the person's name and the name you gave Google
Workspace in InCentru:

- *In Google Workspace, Priya Nair can't sign in. Check whether her account is suspended and, if
  it is, unsuspend it.*
- *In Google Workspace, Priya Nair forgot her password. Set a new temporary password and make her
  change it when she next signs in.*

You type the real name. InCentru replaces it with a stand-in before your AI sees it, and puts the
real name back when the AI asks to act on it.

## 3. Approve the change

InCentru holds the change. Home shows it under **Waiting for you**, for example "Unsuspend
Priya Nair in Google Workspace". Click **Details** to see what changes, before and after, then
**Approve** or **Reject**.

![A change waiting for approval](../images/approvals-detail.png)

For a new password, your AI chooses a temporary one: ask it to tell you what it is. Give it to the person in a safe way, such as by phone. Because the
request asks Google to make them change it when they next sign in, the temporary password stops
working as soon as they do.

## What your AI sees, and what you see

| | Your AI | You, in InCentru |
|---|---|---|
| The person's name and email | `[name 1]`, `[email 1]` | the real ones |
| Whether the account is suspended | shown | shown |
| A temporary password | chooses it | it tells you |
| Your service account key | never | never shown again |

## How to stop it

- To stop every AI tool at once, open **Settings** and turn on **Pause AI access**.
- To stop InCentru using Google Workspace, delete the service account key in your Google Cloud
  project, or remove the system in InCentru's **Systems** page.

## If something goes wrong

- **The test says the key is not valid.** Paste the whole key file again, from the first `{` to
  the last `}`.
- **The test says it is not allowed.** The service account needs domain-wide delegation, and the
  administrator you gave must be able to manage users. Send
  [the setup steps](../connectors.md#google_workspace) to whoever looks after your Google Cloud.
- **Your AI says it can't find the person.** Ask it to search by email address instead of name.
- **Your AI says it doesn't know InCentru.** Restart your AI tool, then open **Health** in
  InCentru: it says what is missing, with a button that fixes it.
