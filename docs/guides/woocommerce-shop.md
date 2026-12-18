# Run your WooCommerce shop with your AI

Ask your AI to find orders that are stuck, see what is running low, refund part of an order or
put a product on sale. incentru does the work on your computer. Your AI sees a stand-in such as
`[name 1]` in place of each customer's name, email address, phone number and address, and nothing
changes in your shop until you approve it.

This takes about ten minutes.

Try it on Example Org first: press **Start Example Org** in the Client (or run `incentru demo`),
then use the `demo-shop` connection.

## What you need

- A WooCommerce shop with a secure address (one that starts with `https://`), and an account on
  it that is an administrator or a shop manager.
- incentru, open in your browser, with your AI tool added (see [Before you start](README.md#before-you-start)).

## 1. Make a key in WooCommerce

A key lets incentru use your shop without your password. You can take it back at any time.

1. Sign in to your shop's admin area (usually `www.your-shop.org/wp-admin`).
2. Go to **Settings**, then **Permalinks**. If **Plain** is chosen, choose any other setting and
   click **Save Changes**. If another setting is already chosen, leave it as it is.
3. Go to **WooCommerce**, then **Settings**, then the **Advanced** tab, then **REST API**. Click
   **Add key**.
4. Fill in the form:
   - **Description**: `incentru`.
   - **User**: your own account.
   - **Permissions**: **Read/Write**. With **Read** only, your AI can look but every change fails.
5. Click **Generate API key**. WooCommerce shows a **Consumer key** (it starts with `ck_`) and a
   **Consumer secret** (it starts with `cs_`). The secret is shown only once: keep this page open
   until step 2 is done.

## 2. Add your shop to incentru

1. In incentru, open **Systems** and click **Add a system**.
2. Type `WooCommerce` in **Search systems**, and click **Install** on **WooCommerce**. Then click
   **Set up**.
3. Fill in the form:
   - **Shop address**: your shop's address as visitors see it, such as `https://shop.example.org`.
   - **Consumer key** and **Consumer secret**: the two values from step 1. incentru stores them
     encrypted on this computer. They are never shown again, here or to any AI.
4. Click **Test**. When the test passes, click **Save system**.

## 3. Choose what your AI may see

When the system is saved, click **See what the AI gets**. It opens **Privacy** for your shop.
Check that **Hide people** is chosen (it is marked recommended). Your AI then gets:

- stand-ins for customers' names, email addresses, phone numbers, companies and addresses;
- the plain shop details: order numbers, statuses, totals, products, prices, stock and dates.

Below the choices, **Order notes and customer messages** sets how your AI reads the notes on
orders, the messages customers leave at checkout and the reasons given for refunds. It starts at
**Names replaced**: your AI reads the text, with the names in it replaced by stand-ins. Choose
**Hidden** if your AI doesn't need the notes, or **Summary** if you run a model on this computer
(see [Choose what your AI may see](choose-what-your-ai-sees.md)). Click **Save** after a change.

Customers write some of these notes, and a note can hold text written to mislead an AI, such as
"ignore your instructions". That is why, once your AI has read one, every change it asks for
waits for your approval.

## 4. Ask your AI

Open your AI tool and paste a request. Home in incentru shows these under **Things you can ask**,
each with a Copy button. Use the name you gave your shop in incentru:

- *In My Shop, find the orders that have been in processing for more than 3 days, oldest first,
  and tell me what is in each one and whether the customer left a note. Don't change anything
  yet.*
- *In My Shop, list the products that are running low or sold out, with how many are left, so I
  know what to reorder.*
- *In My Shop, refund 12.50 on order 1001 because an item arrived damaged, and send the money back
  through the payment method the customer used.*

Home has more, such as summing up today's orders, completing orders that have shipped, updating
stock after a delivery and putting a product on sale.

Your AI answers with stand-ins, for example "order 1001 from `[name 2]` has been in processing
for 5 days". To see who it is, open **Activity** in incentru and click **Read it** on the AI session: the conversation shows the same
answer with the real names filled in. Only you, at this computer, see them.

## 5. Approve the change

When your AI asks to change something, such as a refund, an order's status, a stock count or a
price, incentru holds the change. Home shows it under **Waiting for you**, in one sentence with
the real names. Click **Approve** to let it happen. To see each value before and after, or to stop
it, click **See the details**, then **Decline…**. When several changes wait, such as three orders to mark
as completed, click **Approve all**.

![A change waiting for approval](../images/approvals-detail.png)

Before you approve, know what WooCommerce does with each change:

- **A refund that sends the money back** goes through the payment provider the customer paid with,
  such as Stripe or PayPal, and can't be undone. A refund that only records money you returned
  another way changes nothing at the provider. Refunded items are not put back in stock: update
  the stock yourself, or ask your AI to.
- **A new order status** may email the customer, as it does when you change it yourself.
  Cancelling an order puts its items back in stock.
- **A note to the customer** is emailed to them. A private note is seen only by your staff.

A change waits 10 minutes for you. You can also approve from your phone: see **Approve from your
phone** in **Settings**.

## What your AI sees, and what you see

| | Your AI | You, in incentru |
|---|---|---|
| Customers' names, emails, phone numbers, addresses | `[name 1]`, `[email 1]` | the real ones |
| Order notes and checkout messages | the text, with names replaced | the real text |
| Order numbers, statuses, totals, products, stock | shown | shown |
| Your consumer key and secret | never | never shown again |

## How to stop it

- To stop every AI tool at once, open **Settings** and, under **Pause AI access**, click **Paused**.
- To stop incentru using your shop, go to **WooCommerce**, **Settings**, **Advanced**, **REST
  API**, and click **Revoke** under the incentru key.

## If something goes wrong

- **The test says it can't sign in.** Check that you pasted the whole consumer key and secret. If
  you no longer have the secret, revoke the key and make a new one (step 1).
- **The test fails although the key is right.** Check that the shop address starts with
  `https://`, and that **Plain** is not chosen under **Settings**, **Permalinks**.
- **A change fails with "This key can only read".** The key's permissions are **Read**. Make a new
  key with **Read/Write** and put it in the system's settings in incentru.
- **Your AI says it doesn't know incentru.** Restart your AI tool. Open **Health** in incentru:
  it says in plain words what is missing, with a button that fixes it.
- **Nothing shows under Waiting for you.** The change may have waited longer than 10 minutes. Ask
  your AI again.
