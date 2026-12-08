---
title: How billing works
lede: Turn on billing, understand how plans, subscriptions, invoices and payments fit together, and know what the panel enforces when a workspace does not pay.
icon: card
audience: admin
glance:
  - Off until you turn the module on
  - Card numbers never reach the panel
  - 3 retries before suspension by default
related: [billing/plans, billing/tbc, billing/bank-of-georgia, billing/bank-transfer-and-testing, billing/paying, teams/limits]
---

## What billing does

Billing lets you charge workspaces for what they may hold. You create
**plans** (a price plus a workspace allowance), turn on at least one
**payment provider**, and workspace owners choose a plan on their workspace's
**Billing** page. The panel then issues invoices, charges saved cards at each
renewal, retries failed renewals and suspends workspaces that stay unpaid.

Customers pay on the bank's own payment page. The panel never sees or stores a
card number: it keeps the bank's reference to a saved card, encrypted, and the
masked number the bank returns. [enforced: panel]

## Turn billing on

Billing is a module and is **Off** until you switch it on.

1. Open **Administration → Modules** and set **Billing** to **Preview** or
   **On**, then restart the panel when the page offers it. From the host, set
   `RIVET_MODULES=billing=stable` instead.
2. Set the panel's public URL to its `https` address in **Administration →
   Panel**. Banks send customers back to it and send payment notifications to
   it; outside development mode, payments refuse to start without `https`.
3. Open **Administration → Billing → Settings** and fill in the seller details
   printed on invoices.
4. Publish your Terms of Service, Privacy Policy and Refund Policy from
   **Administration → Legal pages**. Banks review them when you apply, and
   customers see them before paying. See
   [Legal pages](../07-operate/13-legal-pages.md).
5. Create your plans in **Administration → Billing → Plans**. See
   [Plans](02-plans.md).
6. Set up a payment provider in **Administration → Billing → Payment
   providers**: [TBC Bank](03-tbc.md), [Bank of Georgia](04-bank-of-georgia.md)
   or [Bank transfer](05-bank-transfer-and-testing.md).

Only people with the **Manage billing** permission (`billing.manage`) see
**Administration → Billing**. Built-in administrators have it. [enforced: panel]
Workspace owners manage their own workspace's plan, cards and billing details;
other members see the plan but cannot change it. [enforced: panel]

## Payment providers are extensions

Each payment provider is a built-in extension with its own settings form, a
connection test and a guide. The panel ships four:

| Provider | Takes cards | Automatic renewals | Refunds | Notes |
| --- | --- | --- | --- | --- |
| TBC Bank | Yes | Yes, any amount | Full and partial | Callbacks accepted only from TBC's addresses |
| Bank of Georgia | Yes | Yes, the first payment's amount only | Full and partial | Callbacks must carry the bank's signature |
| Bank transfer | No | No | Outside the panel | An administrator marks each invoice paid |
| Test payments | Pretend | Yes | Yes | Development mode only; never moves money |

Provider secrets (API keys, client secrets) are encrypted with the panel's key
before they are stored and are never shown again; the form only says whether
one is saved. [enforced: panel] Rotating the panel's key re-encrypts them with
the other secrets.

The providers are written in Go and compiled into the panel rather than
installed as [extensions](../07-operate/09-extensions.md). A payment provider
needs secrets, outgoing calls to the bank and a public callback address, which
the extension sandbox deliberately does not give to third-party code.

## The life of a subscription

| State | Shown as | What it means |
| --- | --- | --- |
| `trialing` | Trial | A free trial; no payment yet. At its end the first invoice is charged to a saved card or must be paid. |
| `active` | Active | Paid up. Renews at the end of each period. |
| `past_due` | Payment due | A renewal failed. The panel tries again and the owner can pay the invoice. |
| `suspended` | Suspended | Still unpaid after the last retry. The workspace may not grow. |
| `canceled` | Ended | Over. The workspace falls back to the default allowance. |

### Starting a plan

- **A free plan** starts at once.
- **A paid plan with a trial** starts at once as a trial, without a payment.
  A provider must still be chosen, because the first invoice is charged
  through it.
- **A paid plan** issues the first invoice and sends the owner to the bank's
  page. The subscription starts when the bank confirms the payment, and the
  card is saved for renewals.
- **With bank transfer**, the first invoice stays open and the plan starts
  when an administrator marks it paid.

### Renewals

A minute-by-minute job renews every subscription whose period has ended. It
issues the period's invoice and charges the saved card. If the card is
declined, missing, or the provider cannot charge it, the invoice stays open,
the subscription shows **Payment due**, and the owner is notified.

Failed renewals are tried again after the days set in **Administration →
Billing → Settings → Failed renewals**: 1, 3 and 7 days after the renewal date
by default. After the last failure the subscription is **suspended**. Paying
the open invoice at any point, by card or by an administrator marking it paid,
makes the subscription active again for a new period.

### Plan changes and cancellations

- Moving to another paid plan takes effect at the next renewal; the next
  invoice uses the new price. During a trial the switch happens at once.
- Moving to a free plan takes effect at once and ends the paid period without
  a refund.
- Cancelling stops renewals. The plan stays until the end of the paid period,
  and the owner can resume until then.
- There is no proration: a change never produces a partial charge or credit.
  [not enforced]

## What suspension enforces

A workspace's plan sets its allowance. The allowance a workspace gets is, in
order: its own allowance set in **Administration → Workspaces**, then its
plan's limits, then the panel's default allowance. Each limit is resolved
separately, and the workspace's Usage section shows **Billing plan** next to
limits that come from its plan. [enforced: panel]

A **suspended** workspace may not grow: creating apps, sites or servers and
raising memory or CPU are refused with a message that names the unpaid
invoice. [enforced: panel] Apps that are already running keep running, and
members keep access to their files and data. Stopping apps on suspension is
not done. [not enforced]

> [!NOTE]
> A workspace with **Payment due** is not limited yet. Limits change only when
> it is suspended or its plan ends.

## How the panel knows a payment succeeded

The panel never trusts a notification by itself. When a bank's callback
arrives, or a customer returns from the payment page, the panel asks the bank
for the payment's status and records what the bank answers. [enforced: panel]
Payments still waiting are asked about every minute, and a checkout nobody
finished is given up after a week.

Callbacks are also checked before anything else happens: TBC's must come from
TBC's published addresses and Bank of Georgia's must carry a valid signature.
[enforced: panel] The amount and currency the bank reports must match the
invoice; if they do not, the payment is marked **Needs checking** instead of
paid.

A payment can end up **Needs checking** when the bank's answer is unclear, for
example when the connection drops while a saved card is charged. The panel
does not retry it, so the card cannot be charged twice. It is listed under
**Payments that need checking** in **Administration → Billing**: check the
payment in the bank's merchant dashboard, then choose **It was paid** or
**It failed**.

## Invoices

Invoices are numbered per year: `INV-2026-000001`, `INV-2026-000002` and so
on, with the prefix set in **Billing → Settings**. Each invoice keeps the
seller and buyer details it was issued with, so later changes do not rewrite
old invoices. Owners and billing administrators open a printable page for any
invoice and can save it as PDF from the browser.

Invoices carry no VAT line, and the panel does not produce Georgian tax
invoices (e-invoices on rs.ge). Issue those from your accounting system if you
need them. [not enforced]

An administrator can **void** an open invoice (nothing is owed) and **refund**
a card payment in full or in part. A refund is sent to the bank and recorded
on the invoice. [enforced: panel]

## Notifications

Billing notifications use the **Billing** category. Workspace owners are told
when a plan starts, changes or ends, when an invoice is issued, when a payment
is received, when a renewal fails and when the plan is suspended. People with
**Manage billing** are told about payments that need checking. Members choose how they
receive them in **Settings → Notifications**.

## Billing settings

| Setting | Default | What it does |
| --- | --- | --- |
| Business name, tax ID, address, email | Empty | The seller block on every new invoice |
| Number prefix | `INV` | 1–12 capital letters and digits |
| Note at the bottom | Empty | Printed on every new invoice |
| Try again after (days) | `1, 3, 7` | Retry schedule for failed renewals; `none` suspends at once |

## Limits of this version

- No renewal reminder before a card is charged. [not enforced]
- No proration or credits on plan changes. [not enforced]
- No VAT calculation or Georgian e-invoices. [not enforced]
- Suspension blocks growth only; it does not stop running apps. [not enforced]
- One currency per plan. A workspace pays in its plan's currency.
