---
title: Bank of Georgia
lede: Register for Bank of Georgia online payments, connect the Client ID and secret, and take card payments with signed callbacks and automatic renewals.
icon: card
audience: admin
glance:
  - Uses BOG's Payments API (api.bog.ge)
  - Callbacks verified by RSA signature
  - Renewals repeat the first payment's amount
related: [billing/overview, billing/plans, billing/tbc]
---

## What you need

The Bank of Georgia provider takes card payments through Bank of Georgia's
online payment page. The customer pays there; the bank saves the card for
renewals and the panel keeps only the bank's reference to it.

Before you start you need:

- A business registered in Georgia with a Bank of Georgia business account
  (Business Manager access). Payments are paid into it.
- A website with your prices, terms of service, refund and privacy policies
  and contact details, for the bank's review. Publish the policies from
  [Legal pages](../07-operate/13-legal-pages.md).
- The panel reachable over `https` at its public URL.

> [!IMPORTANT]
> Onboarding, fees and enabled features are agreed with Bank of Georgia and
> can change. Confirm the details below with the bank's e-commerce team.

## 1. Register for online payments

1. Apply for online (e-commerce) payments in Business Manager, at a branch, or
   through your Bank of Georgia business banker.
2. Describe what you sell (hosting subscriptions), your website and expected
   volume.
3. Ask for **saved cards for recurring (subscription) payments**. The panel
   needs it for automatic renewals. Without it, customers pay each invoice at
   checkout.
4. Ask for **test (sandbox) access** if you want to try payments without real
   cards before going live.
5. After approval the bank issues a **Client ID** and **Client secret**.

Keep the Client secret somewhere safe until you paste it into the panel. The
panel encrypts it and never shows it again. [enforced: panel]

## 2. Connect Bank of Georgia in the panel

1. Open **Administration → Billing → Payment providers** and choose **Set up**
   on **Bank of Georgia**.
2. Paste the Client ID and Client secret.
3. Choose **Save and test connection**. The panel signs in at `oauth2.bog.ge`
   with your credentials; **answered** means they work.
4. Copy the **Callback URL**,
   `https://your-panel/api/v1/billing/callback/bog`. The panel sends it with
   every payment, so Bank of Georgia needs no separate registration; give it
   to the bank as well if they ask for one.
5. Turn on **Offer to workspace owners** and save.

### Settings

| Setting | Default | What it does |
| --- | --- | --- |
| Checkout language | `ka` | The bank's page in Georgian or English. |
| Checkout lifetime (minutes) | `30` | How long the payment page stays open, 2–1440. |
| Refuse unsigned callbacks | On | See [Callbacks are signed](#callbacks-are-signed). |
| Callback public key | Empty | Leave empty to use the key the panel ships with. |

## Renewals charge a fixed amount

Bank of Georgia renews a saved card by repeating the payment the card was
saved with: the same amount in the same currency. The panel records that
amount with the card and shows it under **Saved cards** as "renews 15.00 GEL
only". [enforced: panel]

When an invoice is for a different amount, for example after you change a
plan's price or the owner moves to another plan, the panel does not try the
card. The invoice stays open with the reason, and the owner pays it once at
checkout. That payment saves the card again for the new amount, so later
renewals are automatic again.

Bank of Georgia also cannot save a card without a payment, so owners cannot use
**Add a card** with it. The card used for the first payment, or for any
invoice paid at checkout, is saved.

## Callbacks are signed

Bank of Georgia signs every callback with its private key and sends the
signature in the `Callback-Signature` header. With **Refuse unsigned
callbacks** on, the panel checks the signature against the bank's public key
(SHA256withRSA) and refuses any callback that does not verify. [enforced:
panel]

Even a correctly signed callback is not trusted for the result: the panel
asks the bank for the payment's receipt and records what that says.
[enforced: panel] Payments still waiting are also checked every minute.

The panel ships the public key Bank of Georgia publishes in its documentation.
If the bank rotates it, paste the new PEM key into **Callback public key**.
Callbacks that fail the check are logged as `billing: refused callback`.

## 3. Test before going live

With sandbox access, run these with the bank's test cards; otherwise use a
real card and a small amount.

1. Create a hidden plan for 1 GEL and choose it on a test workspace's
   **Billing** page.
2. Pay on the bank's page and check you return to **Payment received** with
   the card under **Saved cards**.
3. Refund the payment with **Refund…** under **Payments** in
   **Administration → Billing** and check it in Business Manager.
4. Remove the saved card and check the bank no longer lists it.

## How payments work with Bank of Georgia

| Step | What the panel does |
| --- | --- |
| Checkout | Creates an order with your return and callback addresses, asks the bank to save the card for subscriptions, and sends the customer to the bank's page. The payment's id is the idempotency key, so a retried request cannot create a second order. |
| Return | Asks the bank for the order's receipt. |
| Card saved | The order's id becomes the saved card's reference; the panel encrypts it. |
| Renewal | Asks the bank to repeat the saved order for the same amount. |
| Refund | Sends a full or partial refund for the order. |
| Remove a card | Asks the bank to delete the saved card, then forgets it. |

> [!NOTE]
> How Bank of Georgia saves cards for subscriptions should be confirmed in its
> sandbox before going live. The panel sends both of the bank's documented ways
> to ask for it and logs a warning if one of them is refused.

## Troubleshooting

| Problem | What to check |
| --- | --- |
| Test connection fails with 401 | The Client ID and secret do not match, or online payments are not active yet. |
| Test connection times out | The server cannot reach `oauth2.bog.ge` or `api.bog.ge` on port 443. |
| Renewal: "charges the saved card only …" | The invoice amount differs from the card's saved amount. The owner pays it once at checkout. |
| Callbacks refused | The bank rotated its key: paste the new key. Check the log line for the reason. |
| Payment stays **Waiting** | The customer did not finish the bank's page; it expires after the checkout lifetime. |

## Going live checklist

- Saved cards for subscriptions are enabled by the bank.
- The panel's public URL uses `https`.
- A 1 GEL payment, refund and card removal worked end to end.
- **Billing → Settings** has your business name, tax ID and address.
