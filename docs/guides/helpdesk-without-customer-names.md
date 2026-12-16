# Answer helpdesk tickets without sharing customer names

Let your AI read your helpdesk tickets and draft the replies, while your customers' names, email
addresses and phone numbers stay on your computer. Your AI reads "`[name 1]` can't open her
invoice" instead of the real name. When it writes "Hello `[name 1]`", incentru puts the real name
back before the reply reaches your helpdesk, and nothing is sent until you approve it.

This guide works with Zendesk and Freshdesk. To try it first with invented customers, choose
**Try it on a made-up company first** on Home: it comes with a sample helpdesk.

## What you need

- A Zendesk or Freshdesk account with an agent or administrator login.
- An **OAuth client** (Zendesk) or **API key** (Freshdesk):
  - Zendesk: in the Admin Center, go to **Apps and integrations**, then **APIs**, then **OAuth
    clients**, and click **Add OAuth client**. Set **Client kind** to **Confidential** and leave
    **Scopes** empty. After you save, copy the **Secret**: Zendesk shows it only once.
  - Freshdesk: click your profile picture, then **Profile settings**. Your API key is on the right.
- incentru, open in your browser, with your AI tool added (see [Before you start](README.md#before-you-start)).

## 1. Add your helpdesk to incentru

1. In incentru, open **Systems** and click **Add a system**.
2. Click **Helpdesks** above the list, then click **Install** (if it shows) and **Set up** on
   Zendesk or Freshdesk.
3. Fill in the form:
   - Zendesk: **Account address**, the OAuth client's **Identifier** and its **Secret**.
   - Freshdesk: **Helpdesk address** and the **API key**.

   incentru stores the secret or key encrypted on this computer. It is never shown again, here or
   to any AI.
4. Click **Test**. When the test passes, click **Save system**.

## 2. Let your AI read tickets with names replaced

The recommended privacy choice, **Hide people**, hides everything people wrote, so your AI can't
read the tickets yet. Change that for tickets only:

1. When the system is saved, click **See what the AI gets**. It opens **Privacy** for your
   helpdesk.
2. Under **Ticket text** (in the Example Org sample, **Text people wrote**), choose **Names replaced**:
   your AI reads the ticket, with the names it holds replaced by stand-ins.
3. Check **What your AI gets** below it: one column shows what stays on this computer, the other
   what your AI gets. Click **See it on a real record** to check it with one of your own tickets.
4. Click **Save**.

![Text people wrote set to Names replaced, in the Example Org sample, with what the AI gets](../images/guide-helpdesk-privacy.png)

Anyone can write a ticket, and a ticket can hold text written to mislead an AI, such as "ignore
your instructions". That is why every change still waits for your approval. If you have a model
running on your own computer, **Summary** is safer still: your AI gets a short summary written on
this computer instead of the ticket itself.

## 3. Ask your AI

Paste a request into your AI tool, using the name you gave your helpdesk in incentru:

- *In Helpdesk, show me the open tickets from today and draft a friendly reply to each. Don't send
  anything yet.*
- *In Helpdesk, read the newest ticket about invoices and add a reply that explains where to find
  invoices in the customer portal.*

Your AI's drafts use stand-ins, such as "Hello `[name 1]`". In **Activity**, under **AI conversations**, the same conversation
shows the real names, to you only.

## 4. Approve each reply

When your AI asks to send a reply, incentru holds it. Home shows it under **Waiting for you**.
Click **Details**: the reply is shown as your customer will get it, with their real name. Click
**Approve** to send it, or **Reject…** to drop it. To approve several replies at once, open
**Approvals**, tick them and click **Approve** (it shows how many, such as **Approve 3**).

![Changes waiting for approval](../images/approvals-list.png)

## What your AI sees, and what you see

| | Your AI | You, in incentru |
|---|---|---|
| Customer names, emails, phone numbers | `[name 1]`, `[email 1]`, `[phone 1]` | the real ones |
| What the customer wrote | the text, names replaced | the text as written |
| Ticket status, priority, dates | shown | shown |
| Your OAuth client secret | never | never shown again |

A stand-in is the same throughout a conversation: `[name 1]` is always the same customer, so your
AI can still tell who wrote what.

## How to stop it

- To stop every AI tool at once, open **Settings** and, under **Pause AI access**, click **Paused**.
- To stop incentru using your helpdesk, delete the OAuth client in Zendesk, or reset the API key in
  Freshdesk.

## If something goes wrong

- **Your AI says it can only see `[text 1]`.** Ticket text is still **Hidden**. Do step 2 again.
- **A name slipped through in what your AI saw.** Open the conversation in **Activity**, under **AI conversations**, open
  **What your AI saw**, click **Change** next to the field and choose **Always hide this**. See [Choose what your AI may see](choose-what-your-ai-sees.md#fix-it-from-a-conversation).
- **The test says it can't sign in.** For Zendesk, check that the account address is the one in
  your Zendesk web address and that the Identifier and Secret are those of the OAuth client.
- **Your AI says it doesn't know incentru.** Restart your AI tool, then open **Health** in
  incentru: it says what is missing, with a button that fixes it.
