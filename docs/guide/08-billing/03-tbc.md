---
title: TBC Bank
lede: Become a TBC Bank online merchant, get the three credentials the panel needs, connect them, and take card payments with automatic renewals.
icon: card
audience: admin
glance:
  - Uses TBC's E-Commerce (tpay) API
  - Saved cards renew any amount
  - Callbacks only from TBC's 4 addresses
related: [billing/overview, billing/plans, billing/bank-of-georgia, operate/configuration]
---

## What you need

The TBC Bank provider takes card payments through TBC's online checkout. The
customer pays on TBC's page; TBC saves the card for later renewals and the
panel keeps only TBC's reference to it.

Before you start you need:

- A business registered in Georgia (a company or an individual entrepreneur)
  with a TBC Bank business account. The money from card payments is paid into
  it.
- A website the bank can review, with your prices, terms of service, refund
  policy, privacy policy and contact details. The panel's public address can
  be that website: publish the policies from
  [Legal pages](../07-operate/13-legal-pages.md).
- The panel reachable over `https` at its public URL.

> [!IMPORTANT]
> Onboarding, fees and which features TBC enables are agreed with the bank and
> can change. The steps below are how the process works at the time of
> writing; confirm details with TBC's e-commerce team.

## 1. Apply to become a merchant

1. Apply for online payments on TBC's merchant site, `tbcpayments.ge`, or
   through your TBC business banker. Choose online (e-commerce) payments.
2. Describe what you sell (hosting subscriptions), your website address and
   your expected monthly volume.
3. Ask for **recurring payments with saved cards** in the same application.
   The panel needs it for automatic renewals. Without it, customers can still
   pay each invoice at checkout, but renewals are never charged automatically.
4. Sign the agreement. TBC then gives you access to the merchant dashboard at
   `ecom.tbcpayments.ge`.

## 2. Get the credentials

The panel needs three values from two places.

| Panel field | Where it comes from |
| --- | --- |
| Client ID | Merchant dashboard (`ecom.tbcpayments.ge`) → **Website Management** → your website → **Details** |
| Client secret | Same page as the Client ID |
| API key (apikey) | Developer portal (`developers.tbcbank.ge`) → sign in → **My apps** → create an app → add the **E-Commerce** product → the app's key |

The Client ID and secret identify your website at TBC; the API key
identifies the app that calls TBC's API. Both are needed on every request.

> [!WARNING]
> The developer app's **App ID** and **Secret** are not the Client ID and
> Client secret. Only the app's **API key** is used. The Client ID and secret
> exist only once TBC has activated your merchant account, and TBC offers no
> sandbox for E-Commerce: without a merchant account the connection test
> cannot pass.

## 3. Connect TBC in the panel

1. Open **Administration → Billing → Payment providers** and choose **Set up**
   on **TBC Bank**.
2. Paste the API key, Client ID and Client secret. Secrets are encrypted
   before they are saved and are never shown again. [enforced: panel]
3. Choose **Save and test connection**. The panel asks TBC for an access token
   with your credentials; **answered** means they work.
4. Copy the **Callback URL** from the page,
   `https://your-panel/api/v1/billing/callback/tbc`. Give it to TBC (in the
   merchant dashboard where offered, or to your TBC contact) so TBC notifies
   the panel about payments.
5. Turn on **Offer to workspace owners** and save.

### Settings

| Setting | Default | What it does |
| --- | --- | --- |
| Payment methods | `card` | Comma-separated: `card`, `google_pay`, `apple_pay`, `internet_bank`, `qr`, `installment`. TBC must enable each one. |
| Checkout language | `KA` | TBC's page in Georgian or English. |
| Statement text | Empty | Up to 25 Latin characters on the customer's card statement. |
| Checkout lifetime (minutes) | `30` | How long TBC's payment page stays open. |
| Accept callbacks only from TBC's addresses | On | See [Callbacks](#callbacks). |

When a payment also saves the card for renewals, TBC offers only card (and
Google Pay where TBC allows it) on its page, even if you list other methods.
TBC does not save a card paid by QR, Apple Pay or installments.

## 4. Test before going live

1. Create a hidden plan with a small price, for example 1 GEL.
2. Put a test workspace on it through checkout from the workspace's
   **Billing** page and pay with a real card.
3. Check that you come back to the Billing page with **Payment received**, the
   card appears under **Saved cards**, and the payment shows in TBC's merchant
   dashboard.
4. Refund it with **Refund…** under **Payments** in **Administration →
   Billing**, and check the refund at TBC.
5. Optionally, assign the workspace the same plan with a **First period** of 1
   day (see [Plans](02-plans.md#put-a-workspace-on-a-plan-by-hand)). The next
   day an invoice is issued; pay it at checkout, and the following renewal
   charges the saved card. Try the whole cycle quickly with
   [Test payments](05-bank-transfer-and-testing.md#test-payments) first.

TBC may keep a new merchant in a test mode with a low amount limit until it
approves the integration. Ask TBC what applies to your account and when it
switches to live payments.

## How payments work with TBC

| Step | What the panel does |
| --- | --- |
| Checkout | Creates a TBC payment with your panel's return and callback addresses and asks TBC to save the card. The customer pays on TBC's page. |
| Return | When the customer comes back, the panel asks TBC for the payment's status. |
| Card saved | TBC returns a recurring card reference; the panel encrypts it and keeps the masked number. |
| Renewal | Charges the saved card through TBC's recurring payment, without the customer. |
| Add a card | Owners can save a card without paying, through a 0 GEL TBC checkout. |
| Refund | Sends a full or partial cancellation to TBC. |
| Remove a card | Asks TBC to delete the saved card, then forgets it. |

## Callbacks

TBC sends a notification to the callback URL when a payment changes. TBC does
not sign it, so the panel:

- accepts it only from TBC's published addresses, 193.104.20.44,
  193.104.20.45, 185.52.80.44 and 185.52.80.45, while **Accept callbacks only
  from TBC's addresses** is on [enforced: panel], and
- never trusts its content: it only takes the payment id from it and asks TBC
  for the real status. [enforced: panel]

If the panel is behind a reverse proxy, the panel sees the proxy's address
instead of TBC's and refuses every callback. Set `RIVET_PROXY_HEADER` (for
example to `X-Forwarded-For`) so the panel reads the caller's address from the
proxy; it is honoured only for a proxy on the same host. See
[Install](../07-operate/01-install.md#client-addresses-behind-a-proxy). If you
cannot pass the address through, turn the setting off: payments are still
confirmed by asking TBC, but anyone could then make the panel ask TBC about a
payment early.

Payments are also checked every minute while they are waiting, so a lost
callback only delays a payment.

## Troubleshooting

| Problem | What to check |
| --- | --- |
| Test connection fails with 400 | TBC refused the Client ID or secret. Use the ones from `ecom.tbcpayments.ge` → **Website Management** → **Details**, not the developer app's App ID and Secret. |
| Test connection fails with 401 or 403 | The API key is wrong, inactive, or belongs to an app without the E-Commerce product. |
| Test connection times out | The server cannot reach `api.tbcbank.ge` on port 443. Allow it if outgoing traffic is filtered. |
| "Banks need an https address" | Set the panel's public URL to its `https` address. |
| Payment stays **Waiting** | TBC's page was not finished, or the callback was refused. Check the panel log for `billing: refused callback`. |
| Renewal fails with an error about recurring payments | TBC has not enabled recurring payments for your website. Ask TBC to enable them. |
| Renewal shows **Needs checking** | The connection dropped while the card was charged. Look the payment up in TBC's dashboard, then choose **It was paid** or **It failed** under **Payments that need checking**. |

## Going live checklist

- Recurring payments are enabled by TBC.
- Your website shows prices, terms, refund policy and contact details.
- The callback URL is registered with TBC and uses `https`.
- A 1 GEL payment, a refund and a renewal worked end to end.
- **Billing → Settings** has your business name, tax ID and address.
