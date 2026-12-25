# Look after an office on Google Workspace or Microsoft 365

What you get, in about half an hour, most of it spent in Google's or Microsoft's own settings:

- One page says what to look at in your staff accounts.
- When someone leaves, one form closes their accounts in every system you connected.
- Every Monday incentru lists what to tidy up.

You don't need an AI tool or an account with us.

**Want to look first?** Choose **Try it on a made-up company first** when incentru opens, or **Start
Example Org** on **Systems**. Example Org has no Google or Microsoft account: its `staff-directory`,
helpdesk, chat, devices and website stand in for them. Apart from the two forms, the pictures show it.

## What you need

- **Google Workspace:** a super administrator, and a service account key.
- **Microsoft 365:** an administrator who can register an application and accept its permissions,
  such as a Global Administrator.

Making the key or registering the application is the one technical part, done once. If someone else
looks after it for you, send them step 1.

## 1. Prepare the sign-in

**Google Workspace.** Follow [Google Workspace setup](../connectors.md#google_workspace). You end up
with a key file and the email address of the administrator incentru acts as. Allow only the parts you
want incentru to use.

**Microsoft 365.** Register one application, and use it for two systems in incentru: **Microsoft 365**
(mail, OneDrive, Teams) and **Entra ID** (the staff accounts). Follow
[Entra ID setup](../connectors.md#entra_id), and add the permissions **Microsoft 365** lists beside its
form in incentru. You end up with a **Directory (tenant) ID**, an **Application (client) ID** and a
**Client secret**.

## 2. Install incentru and connect

1. [Download the app](../install.md#download) for your computer and open it.
2. Choose **Quick start**, click **Google Workspace** or **Microsoft 365**, then **Next**.

**Google Workspace:**

3. Open the key file in a text editor, copy all of it and paste it under **Service account key**.
4. Type the administrator's address under **Administrator to act as**. Leave **Customer ID** as it is.
5. Click **Check it**, then **Add Google Workspace**, then **Next**.

![The Google Workspace form in Quick start](../images/guide-office-google-connect.png)

**Microsoft 365:**

3. Click **Set up**. incentru downloads the integration, then shows the form.
4. Paste the two IDs and the secret's **Value**. Click **Check it**, then **Add Microsoft 365**, then
   **Next**.

![The Microsoft 365 form in Quick start](../images/guide-office-microsoft-connect.png)

At **Do you use an AI tool?** leave **No, not now** and click **Finish**. The key or secret is kept
encrypted on your computer and is never shown again.

**Microsoft 365 only: add the staff accounts.**

1. Open **Systems**, click **Add a system**, find **Entra ID** and click **Set up**.
2. Fill in the same three values and click **Add Entra ID**.
3. The Entra ID integration that comes with the app can't take part in the task and the routine below.
   A newer one can. To get it, open a terminal, type this line and restart incentru:

   ```sh
   incentru integrations update entra_id
   ```

## In the first week

### A check-up: see what needs attention

1. Open **Tasks**, then **Check-up**, and click **Check up** next to the system.
2. Read **Fix now** first, then **Worth doing**. Each point names the accounts or files, and says what to do.

| System | What it looks for |
|---|---|
| Google Workspace | new administrators, accounts without 2-step sign-in, accounts unused for 90 days, files anyone can open, storage nearly full |
| Microsoft 365 | mailboxes and OneDrives that are nearly full |
| Entra ID, updated | paid licences nobody uses, and app sign-ins that end soon |

With several systems connected, it also says when someone who left in one still has an account in
another. What a system doesn't tell is listed under **Could not be checked**.

![A check-up on Example Org: someone who left still has an account on the website](../images/guide-office-check-up.png)

### A task: someone is leaving

1. Open **Tasks** and click **Someone is leaving**.
2. Under **Who is leaving**, type a name and click the person. Choose who takes over their work, if
   someone does. Click **Next**.
3. Untick what should not happen. In Google Workspace the account is suspended, not deleted, and the
   person is removed from their groups. Giving their Drive files to the person who takes over is off
   until you tick it. Click **Next: check the changes**.
4. Read every line. Nothing has changed yet.
5. Click **Make the changes**.

![The check step of Someone is leaving on Example Org: six changes in the chat, devices, helpdesk and staff directory](../images/guide-office-task.png)

To do it on their last day, choose **Later** under **When?** on the first step. If it was a mistake, click
**Undo** at the end or, for 30 days, in **Activity**. Files that were handed over may not come back
that way: the check marks what can't be undone.

### A routine: the weekly tidy-up

1. Open **Tasks**, then **Runs by itself**.
2. If **Weekly tidy-up** is in the list with its switch on, Quick start turned it on for you. If not,
   find it under **Ready-made routines**, click **Turn on**, then **Turn it on**.

![Turning on the Weekly tidy-up](../images/guide-office-routine.png)

Every Monday at 08:30 it tells you about accounts without 2-step sign-in or unused for 90 days (Google
Workspace), and paid licences nobody uses (Entra ID, updated). It only looks, and never changes
anything. It runs while your computer is on. To get the results by email, open **Settings**, then **How to
reach you**.

## If something goes wrong

- **Google says the key is not valid.** Paste the whole file again, from the first `{` to the last `}`.
- **Google says it is not allowed.** The service account needs domain-wide delegation with the scopes in
  the setup steps, and the administrator must be able to manage users.
- **Microsoft doesn't accept the secret.** Copy the secret's **Value**, not its **Secret ID**, and check that
  it has not expired.
- **Microsoft says it is not allowed.** An administrator still has to click **Grant admin consent** on the
  application's **API permissions** page.
- **Something else.** Open **Settings**, then **Help**: it says what is wrong and has a button for what
  incentru can fix.

To stop incentru using your accounts, delete the service account key in Google Cloud, or the client
secret in the Microsoft Entra admin center.

## Next

- [Unlock a Google Workspace account](unlock-google-workspace-account.md).
- [Who has access](../access.md): everyone's accounts side by side.

## With an AI tool

You can ask for the same things in your own words, such as "who has not signed in since summer?".
It sees stand-ins instead of names, and changes wait for your OK: see [AI tools](../ai-tools.md).
