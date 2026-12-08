---
title: Legal pages
lede: Publish a Terms of Service, Privacy Policy and Refund Policy for your panel from built-in drafts, filled with your business details.
icon: file
audience: admin
glance:
  - 3 pages at /terms, /privacy and /refunds
  - Off until you publish them
  - Drafts match how billing works
related: [billing/overview, billing/tbc, billing/bank-of-georgia, operate/configuration]
---

## What you get

The panel serves three public pages:

| Page | Address |
| --- | --- |
| Terms of Service | `/terms` |
| Privacy Policy | `/privacy` |
| Refund Policy | `/refunds` |

Banks ask for these when you apply to take card payments, and customers
expect them before they pay. Each page starts as a built-in draft written for
a hosting service that bills through this panel: it describes plans, automatic
renewals, failed payments, suspension, cancellation at the end of the period,
card data staying with the bank, and Georgian law.

> [!IMPORTANT]
> The drafts are a starting point, not legal advice. Read them, change what
> does not match your business, and have a lawyer or accountant check them
> before you rely on them. Add a Georgian version if your customers need one.

## Publish the pages

1. Open **Administration → Legal pages**.
2. Fill in **Business details**: service name, business name, tax ID
   (identification code), contact email, registered address, phone, website
   and where the servers are. Empty **Website** uses the panel's public
   address.
3. Read each page under **Pages**. Edit it in the text box and use **Preview**
   to see it as visitors will.
4. Choose **Save changes**, then **Publish**.

Until you publish, the pages say they are not published and no links are
shown. **Unpublish** hides them again; your text is kept.

## Placeholders

The drafts use placeholders that the business details fill in when a page is
shown:

| Placeholder | Filled with |
| --- | --- |
| `{{service_name}}` | Service name |
| `{{business_name}}` | Business name |
| `{{tax_id}}` | Tax ID |
| `{{address}}` | Registered address |
| `{{email}}` | Contact email |
| `{{phone}}` | Phone |
| `{{website}}` | Website, or the panel's public address |
| `{{server_location}}` | Where the servers are |

A detail that is not set shows as a reminder in brackets, such as
`[business name not set]`, and the editor lists what is missing. The business
name, tax ID, address and email are the same values as the seller in
**Administration → Billing → Settings**, so invoices and the legal pages
always name the same business.

## Editing the text

Pages are Markdown: `##` headings, `-` lists, `**bold**`, links such as
`[Refund Policy](/refunds)` and tables. Raw HTML is shown as text, never run.
[enforced: panel] A page is at most 64 KiB.

Saving a page with the built-in draft's exact text, or choosing **Restore
draft**, returns it to the draft, so it follows improvements to the draft in
later versions. An edited page keeps your text.

Each page shows a **Last updated** date. It changes whenever the published
text changes, including when a business detail it names changes.

## Where the pages are linked

Once published, the pages are linked from:

- the footer of the landing page and the help center;
- the sign-in, sign-up and password reset pages, and sign-up says that
  creating an account accepts the Terms of Service;
- each workspace's **Billing** page, next to the plans.

Only people with the **Panel settings** permission (`settings.manage`) can
edit or publish them. [enforced: panel] Changes are recorded in the activity
log.
