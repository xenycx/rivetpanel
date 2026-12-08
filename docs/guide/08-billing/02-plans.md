---
title: Plans
lede: Create the plans workspace owners choose from, decide what each one allows, and put a workspace on a plan by hand.
icon: layers
audience: admin
glance:
  - Monthly or yearly, in GEL, USD or EUR
  - Trials of up to 365 days
  - Empty limits use the default allowance
related: [billing/overview, teams/limits, billing/paying]
---

## What a plan is

A plan is a price, a billing interval and a workspace allowance. Workspace
owners see every plan that is offered and not archived on their workspace's
**Billing** page and choose one. Create plans in **Administration → Billing →
Plans → New plan**.

| Field | What it does |
| --- | --- |
| Name | Shown to owners and on invoices. 1–64 characters. |
| Description | One or two sentences under the name on the owner's page. |
| Price | `0` makes a free plan. Write `15` or `15.50`; up to two decimals. |
| Currency | GEL, USD or EUR. The bank charges in this currency. |
| Every | Month or year. A monthly plan renews on the same day each month; when that day does not exist, on the month's last day. |
| Free trial (days) | 0–365. A trial needs no payment to start. |
| Allowance | Apps, bots, game servers, web apps, sites, memory and CPU. Empty uses the default allowance. |
| Offered to workspace owners | Off makes a hidden plan only administrators can assign. |
| Archived | Existing subscribers keep it; nobody new can choose it. |
| Order | Plans are listed from the lowest number. |

> [!NOTE]
> Check which currencies your bank account accepts before offering USD or EUR.
> Card payments in another currency usually need the bank to enable it.

## How a plan's allowance applies

For each limit, a workspace gets the first value that is set:

1. The workspace's own allowance in **Administration → Workspaces**.
2. Its plan's limit.
3. The panel's default allowance.

So an empty limit on a plan means "the default allowance", and an allowance
you set on one workspace still wins over its plan. Limits are checked when
something is created, resized, moved or started. [enforced: panel] See
[How limits work](../06-teams/04-limits.md).

## Changing a plan

- **New limits** apply at once to every workspace on the plan.
- **A new price** applies from each subscription's next renewal. Owners are
  not told automatically; tell them before you raise a price.
- With Bank of Georgia, a saved card renews only the amount it was first
  saved with. After a price change, each workspace pays the next invoice once
  at checkout and its card is saved again. See
  [Bank of Georgia](04-bank-of-georgia.md#renewals-charge-a-fixed-amount).

To retire a plan, archive it. A plan can be deleted only if no subscription
has ever used it.

## Typical setup

| Plan | Price | Trial | Allowance |
| --- | --- | --- | --- |
| Free | 0 | — | 1 app, 512 MiB memory |
| Pro | 15 GEL / month | 14 days | 5 apps, 2 GiB memory, 1 CPU |
| Team | 45 GEL / month | 14 days | 20 apps, 8 GiB memory, 4 CPUs |

Set the default allowance to what a workspace without a plan should get. If
every workspace should choose a plan, keep the default small.

## Put a workspace on a plan by hand

In **Administration → Billing**, the form under **Subscriptions** gives a
workspace a plan without payment, for example a partner or a pilot customer.

1. Choose the workspace and the plan. Hidden plans are listed too.
2. Optionally set **First period (days)**. Empty uses the plan's interval.
3. Choose **Assign plan**. Any plan the workspace had ends now.

At the end of that period the plan renews as usual: a paid plan issues an
invoice the owner must pay. For a plan that is never charged, assign a hidden
free plan.

**End now** in the subscriptions table ends a workspace's plan at once,
without a refund. The workspace falls back to the default allowance.
