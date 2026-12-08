---
title: Bank transfer and test payments
lede: Let workspaces pay invoices by bank transfer, and try the whole billing cycle in development mode without a bank.
icon: archive
audience: admin
glance:
  - Bank transfer works without a merchant account
  - Test payments exist only in development mode
related: [billing/overview, billing/tbc, billing/bank-of-georgia]
---

## Bank transfer

The **Bank transfer** provider needs no merchant agreement. A workspace that
chooses it gets an invoice with your payment instructions; it pays from its
bank, and an administrator marks the invoice paid when the money arrives.

### Set it up

1. Open **Administration → Billing → Payment providers** and choose **Set up**
   on **Bank transfer**.
2. Fill in **Payment instructions**: the recipient's name, IBAN, bank and SWIFT
   code, and that the invoice number goes in the transfer's purpose.
3. Set **Days to pay**, 14 by default. It sets each invoice's due date.
4. Turn on **Offer to workspace owners** and save.

Example instructions:

```text
Recipient: Example LLC
IBAN: GE00TB0000000000000000
Bank: TBC Bank (TBCBGE22)
Purpose: the invoice number, for example INV-2026-000012
```

### How it works

- Choosing a paid plan issues the first invoice and shows the instructions.
  The plan starts when the invoice is marked paid.
- Each renewal issues an invoice. There is no card to charge, so the
  subscription shows **Payment due** and follows the retry schedule; set it
  long enough for transfers to arrive, for example `7, 14`. See
  [Billing settings](01-overview.md#billing-settings).
- When money arrives, find the invoice in **Administration → Billing →
  Invoices** and choose **Mark paid**, with the bank's reference if you like.
  The plan starts or renews as if paid by card. [enforced: panel]
- Refunds of transfers are made from your bank, outside the panel.

## Test payments

**Test payments** is a pretend bank for trying billing end to end: checkout,
saved cards, renewals, declines, suspension and refunds. It never moves money.
It is offered only when the panel runs in development mode
(`RIVET_ENV=development`); a production panel neither lists nor accepts it.
[enforced: panel]

### Try the whole cycle

1. Run the panel in development mode with the module on:
   `RIVET_MODULES=billing=stable`.
2. Set up **Test payments** and turn it on.
3. Create a paid plan, then choose it on a workspace's **Billing** page.
4. The test bank's page offers **Approve** and **Decline**. Approve: you come
   back to **Payment received** and a test card is saved.
5. In **Administration → Billing**, assign the same plan with a **First
   period** of 1 day. The renewal job runs every minute, so the renewal is
   charged to the saved test card a day later.
6. Turn on **Decline automatic renewals** in the provider's settings to see
   **Payment due**, the retries and suspension.
7. Pay the open invoice from the Billing page to see the workspace recover.

Test payments keeps its payments in memory: restarting the panel forgets them,
and waiting payments made through it then stay unresolved.
