# Look after a small shop

What you get, in about fifteen minutes:

- One page says which paid orders have not shipped and which products are running low.
- You refund an order from a short form that shows the order and the amount before any money moves.
- Every morning incentru checks that paid orders are shipping, and tells you what it found.

You don't need an AI tool, an account with us or a terminal.

**Want to look first?** Choose **Look around first** when incentru opens, or **Start
Example Org** on **Systems**. Everything below works there too: its shop is called `shop`. The
pictures show it.

## What you need

- A WooCommerce shop with an address that starts with `https://`.
- An account on it that is an administrator or a shop manager.

This guide is written for WooCommerce. incentru can connect Shopify too: choose it in step 2, and
follow the steps its form shows. Its tasks may differ from the ones here.

## 1. Check one setting of your shop

Sign in to your shop's admin area (usually `www.your-shop.org/wp-admin`) and open **Settings**, then
**Permalinks**. If **Plain** is chosen, choose any other setting and click **Save Changes**. Otherwise
leave it as it is.

## 2. Install incentru and connect the shop

1. [Download the app](../install.md#download) for your computer and open it.
2. Under the field, click **a shop**, then **WooCommerce**.
3. Type your **Shop address** and click **Sign in with WooCommerce**. Your shop opens in the browser.
4. Sign in there as an administrator or a shop manager and approve incentru. There is nothing to copy.
5. Close that page and come back to incentru. If the form is still open, click **Add WooCommerce**.
   Then click **Go on**.
6. Choose **Morning check** and click **Start with this**. At **Do you use an AI tool?** choose **Not now** and click
   **Open incentru**.

![The form to connect a WooCommerce shop in the first start](../images/guide-shop-connect.png)

WordPress makes a password for incentru alone. It is kept encrypted on your computer, and you can take
it back at any time: in WordPress, open **Users**, then **Profile**, and look under **Application
Passwords**. Beside Tasks, incentru says what it found in the shop.

### If your WordPress is older than 7.0

There you make a key instead. In the form, click **or make the password yourself**, then:

1. In your shop's admin area, open **WooCommerce**, **Settings**, **Advanced**, **REST API** and click
   **Add key**.
2. Type `incentru` as the description, choose your own account as the user, and set **Permissions**
   to **Read/Write**. With **Read**, incentru can look but not refund.
3. Click **Generate API key**. Keep the page open: the **Consumer secret** is shown only once.
4. Back in incentru, fill in **Consumer key** (starts with `ck_`) and **Consumer secret** (starts with
   `cs_`), and click **Check it**. When it passes, click **Add WooCommerce**.

## In the first week

### A check-up: what is stuck, what is running low

1. Open **Tasks**, then **Check-up**, and click **Check up** next to your shop.
2. Look for paid orders that have not shipped, and for products that are running low or sold out.
   Each point lists the orders or products, and says what to do.

![A check-up of a shop: one paid order has not shipped and four products are running low](../images/guide-shop-check-up.png)

For the same products with how many are left, open **Tasks** and click **See what is running low**.
**Save as a file** gives you the list for your supplier.

### A task: refund an order

1. Open **Tasks** and click **Refund an order**.
2. Under **Order**, type the order's number and click the order. Leave **Amount** empty to refund all of it,
   or type a part, such as `12.50`. Add a **Reason** if you like. Click **Next**.
3. Choose what happens. Tick **Tell the customer in a note on the order** if you want them to get
   one. Click **Next: check the changes**.
4. Check the order, the customer and the amount. Nothing has happened yet.
5. Click **Make the change**.

![The check step of Refund an order: order 1042, 50.90 EUR back through the credit card](../images/guide-shop-task.png)

A refund **can't be undone**. The money goes back the way the customer paid. Refunded items are not
put back in stock: use **Update stock after a delivery** for that.

### A routine: the morning check

**Morning check** runs every day at 08:00. For a shop it looks for paid orders that have not shipped, and
tells you what it found, or "All fine". If you chose it in the first start, it is already on.

To see it, open **Tasks**, then **By themselves**. Its last result is in its row. If it is not in
the list, find it under **Ready-made routines**, click **Turn on**, then **Turn it on**. To try it at
once, click it, then **Change**, then **Run it now**.

![Morning check turned on, with what its last run found](../images/guide-shop-routine.png)

It runs while your computer is on. It doesn't look at stock: for that, turn on **Products running
low** on your shop's page, under **What incentru watches here**. To get the results by email, open
**Settings**, then **How to reach you**.

## If something goes wrong

- **The check can't sign in.** Paste the whole key and secret again. If you no longer have the secret,
  click **Revoke** next to the key in WooCommerce and make a new one.
- **The check fails although the key is right.** The shop address must start with `https://`, and
  **Plain** must not be chosen under **Settings**, **Permalinks** in WordPress.
- **A refund fails with "This key can only read".** Make a new key with **Read/Write** and put it in
  the shop's settings in incentru.
- **Something else.** Open **Settings**, then **Help**: it says what is wrong and has a button for what
  incentru can fix.

To stop incentru using your shop, open **WooCommerce**, **Settings**, **Advanced**, **REST API** and
click **Revoke** under the `incentru` key.

## With an AI tool

You can ask for the same things in your own words, such as "which orders have waited more than three days?".
It sees stand-ins instead of your customers' names, and changes wait for your OK: see [AI tools](../ai-tools.md).
