# Look after a helpdesk

What you get, in about fifteen minutes:

- One page says which tickets have waited too long and which customers were unhappy.
- When a colleague goes on holiday, one form passes all their tickets to someone else.
- Every Monday a report of last week's tickets goes out by email.

You don't need an AI tool, an account with us or a terminal.

**Want to look first?** Choose **Try it on a made-up company first** when incentru opens, or **Start
Example Org** on **Systems**. Everything below works there too: its helpdesk is called `helpdesk`. The
pictures show it.

## What you need

This guide works with Zendesk and Freshdesk.

- **Zendesk:** an administrator. In the Admin Center, open **Apps and integrations**, **APIs**, **OAuth
  clients** and click **Add OAuth client**. Name it `incentru`, set **Client kind** to **Confidential** and
  leave **Scopes** empty. Click **Save** and copy the **Secret**: Zendesk shows it only once.
- **Freshdesk:** an agent who may edit tickets. Click your profile picture, then **Profile Settings**. The
  **API Key** is on the right.

incentru works in the helpdesk as that person. To tell its changes from yours, make a user for it first.

## 1. Install incentru and connect the helpdesk

1. [Download the app](../install.md#download) for your computer and open it.
2. Under the field, click **a helpdesk**.
3. Click **Zendesk** or **Freshdesk**, and fill in the form:
   - Zendesk: **Account address**, **OAuth client identifier** and **OAuth client secret**.
   - Freshdesk: **Helpdesk address** and **API key**.
4. Click **Check it**. When it passes, click **Add Zendesk** or **Add Freshdesk**, then **Go on**.
5. Choose **Nothing yet** as the first task. At **Do you use an AI tool?** choose **Not now** and click **Open
   incentru**.

![The form to connect Zendesk in the first start](../images/guide-helpdesk-connect.png)

The secret or key is kept encrypted on your computer and is never shown again.

## In the first week

### A check-up: who is waiting

1. Open **Tasks**, then **Check-up**, and click **Check up** next to your helpdesk.
2. Start with the tickets that have waited over a day (in Freshdesk, those past their due date), then
   the bad ratings of the last week. Answer the oldest first.

![A check-up of a helpdesk: five tickets have waited over a day and one customer gave a bad rating](../images/guide-helpdesk-check-up.png)

### A task: hand someone's tickets to a colleague

1. Open **Tasks** and click **Hand someone's tickets to a colleague**.
2. Say whose tickets they are and who takes them over. With Zendesk, type each name and click the person.
   With Freshdesk, type the email address each agent signs in with. Click **Next: check the changes**.
3. Read the list of tickets. Nothing has changed yet.
4. Click **Make the change**.

![The check step: one ticket goes from Hana Sato to Mei Chen](../images/guide-helpdesk-task.png)

Only tickets that are still open or waiting move, up to 100 at once in Zendesk and 30 in Freshdesk. If there
are more, run the task again. Keep the list: **Undo** doesn't give these tickets back, so
when your colleague returns you assign them again in the helpdesk. Running the task the other way round
would hand over all of the other person's tickets, their own too.

### A routine: the weekly helpdesk report

The report is sent by email, so incentru needs a way to send one:

1. Open **Settings**, then **How to reach you**, and click **Use my email address**. Type it and click
   **Continue**. For most providers your address and a password are enough: see [Set up email](../mailboxes.md#set-up-email-from-your-address).
2. Open **Tasks**, then **By themselves**. Under **Ready-made routines**, find **Weekly helpdesk report**
   and click **Turn on**.
3. Type the addresses under **Send to** and click **Turn it on**.

![Turning on the Weekly helpdesk report, with the address it goes to](../images/guide-helpdesk-routine.png)

On Mondays at 09:00 it sends last week's tickets, compared with the week before. People's names and
addresses are replaced, so you can send it to anyone. It runs while your computer is on.

To see the report now, open **Tasks** and click **Weekly helpdesk report**. **Morning check**, which Quick
start turned on, also tells you every day about tickets that wait.

## If something goes wrong

- **Zendesk doesn't accept the sign-in.** The account address must be the one you open Zendesk at, such as
  `https://example.zendesk.com`. Check that the identifier and the secret belong to the same OAuth client.
- **Freshdesk doesn't accept the key.** Copy it again while signed in as that agent. The key stops working
  when the agent is deactivated.
- **The report didn't arrive.** Open **Tasks**, **By themselves**, click the routine, then **Change**: **Lately** says what
  happened.
- **Something else.** Open **Settings**, then **Help**: it says what is wrong and has a button for what
  incentru can fix.

To stop incentru using your helpdesk, delete the OAuth client in Zendesk, or reset the API key in
Freshdesk.

## Next

- [Share a ticket without your customer's name](helpdesk-without-customer-names.md).

## With an AI tool

You can ask it to read the open tickets and draft the replies, and you approve each one before it is sent.
It sees stand-ins instead of your customers' names: see [AI tools](../ai-tools.md).
