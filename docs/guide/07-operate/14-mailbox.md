---
title: Mailbox
lede: Read the email sent to your support address and answer it from the panel, through the same Mailgun account the panel sends with.
icon: inbox
audience: admin
glance:
  - Mail arrives through a Mailgun route
  - Replies go out from the mailbox address, threaded
  - Remote images and scripts in mail are never loaded
related: [operate/email, operate/legal-pages, observe/notifications]
---

## What the mailbox is for

The mailbox gives the panel an inbox for addresses such as `support@` or
`billing@`, for example the contact address on your
[legal pages](13-legal-pages.md). Open it under **Administration → Mailbox**.

- **Inbox, Sent, Archive and Spam** folders, with search and unread counts.
- **Conversations**: a reply, and the customer's answer to it, appear
  together under the first message.
- **Reply and write** from any mailbox address. Your sender name and
  signature are added.
- **Notifications**: new mail notifies everyone with the Mailbox permission,
  in the panel and, if they choose, by email (category **Mailbox**).

The panel does not run a mail server. Mailgun receives the mail for your
domain and forwards each message to the panel over HTTPS.

## Set it up

You need [email](06-email.md) working first: the mailbox sends replies with
the same Mailgun key, domain and region.

1. In your DNS, point the receiving domain's **MX** records at Mailgun
   (`mxa.eu.mailgun.org` and `mxb.eu.mailgun.org` for an EU account). Mailgun
   shows the exact records under **Domains → DNS records**.
2. In Mailgun, open **Sending → Webhooks** and copy the **HTTP webhook
   signing key**.
3. In the panel, open **Administration → Mailbox → Settings**. Enter the
   mailbox addresses, a sender name, an optional signature and the signing
   key, then save. The dialog then shows the route to create.
4. In Mailgun, open **Receiving → Create route**:
   - Expression type **Custom**, expression
     `match_recipient("support@example.com")` (one `match_recipient` per
     address, joined with `or`).
   - Action **Forward** to `https://your-panel/api/v1/mailbox/inbound`.
   - Optionally add **Store** (without a notify URL) so Mailgun keeps a copy
     for 3 days.
5. Send a message to the address. It appears in the Inbox within seconds.

> [!IMPORTANT]
> The panel must be reachable from the internet at its public address, and
> **Panel settings → Panel address** must be set, for Mailgun to deliver.

## How messages are checked

- Every forwarded message must carry Mailgun's signature made with your
  signing key, no older than 15 minutes, and used only once. Anything else is
  refused.
- Mail to an address that is not in the list is refused and Mailgun does not
  retry it.
- A message Mailgun retries is stored once.
- Messages Mailgun's spam filter flags go to **Spam** without a notification.

## Reading mail safely

Messages open as plain text when they have a text version. **Show
formatted** displays the HTML version in a sandbox: scripts do not run, and
remote images (often used to track who opened a message) are never loaded.
Links open in a new tab.

Attachments are always downloaded, never opened in the panel.

## Limits

| Limit | Value |
| --- | --- |
| Mailbox addresses | 20 |
| Attachment kept | 10 MB per file, 20 MB per message; larger files are listed as not kept |
| Recipients when sending | 1 address in To, up to 10 in Cc |
| Message you write | About 60,000 characters, plain text, no attachments |
| Sending rate | Shared with all panel email: 20 per recipient and 300 in total per hour |

## Who can use it

| Task | Permission |
| --- | --- |
| Read, reply, write, archive, delete | **Mailbox** (`mailbox.use`) |
| Addresses, sender name, signature, signing key | **Panel settings** (`settings.manage`) |

Built-in administrators can do both. Deleting a message removes it and its
attachments from the panel for good. Mail is stored in the panel database,
so it is included in panel backups. Sending, deleting and settings changes are
recorded in the audit log.
