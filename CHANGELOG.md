# Changelog

All notable RivetPanel changes are recorded here. The project follows
[Semantic Versioning](https://semver.org/spec/v2.0.0.html); `VERSION` is the
authoritative current version.

## Unreleased

### Planned

- **Payment provider page**: fix the layout (the Callback URL, Status and
  Connects to cards overflow the right edge and the page scrolls sideways),
  and turn the setup into guided steps: credentials, callback URL, test,
  turn on. Payment methods become checkboxes; advanced options are grouped.
- **Invoices and payments for administrators**: manual invoices, edit or void
  open invoices, discounts and credits, mark paid with a reference, resend
  and PDF download, filters, paging and CSV export; full and partial refunds
  from the list, retry a failed payment, a per-workspace billing view, plan
  and renewal changes from the admin side, and a revenue and overdue
  overview.
- **More payment providers** so billing does not depend on one bank's
  approval: candidates to evaluate are other Georgian gateways (such as
  Flitt, Payze and Keepz) and international ones (Stripe, Paddle or Lemon
  Squeezy, PayPal), with bank transfer kept as the fallback.
- **Easy deploy of a private app with a web address** (found deploying
  Budgetting to budget.xenyc.ge, 2026-12-13). Today a server app on a custom
  domain needs either a GitHub repo (`/sites/from-repo`) or a *public*
  container image (Compose stack + `POST /bots/:id/web-addresses`). What
  doesn't work, and should:
  - **Private registry images:** there is no registry login, so a stack using
    a private `ghcr.io` image fails with "the image could not be pulled".
    Add per-workspace registry credentials (ghcr.io via the linked GitHub
    account first, then Docker Hub and any `user + token`).
  - **Uploaded apps can't get a web address:** a `go`/`rust` bot deployed by
    zip upload is refused by `web-addresses` ("only container apps get a web
    address this way"). Allow web addresses (port, health path, max body,
    custom domain) on any bot.
  - **Push an image straight to the panel:** a `docker save`/OCI tarball
    upload, or a built-in registry endpoint (`docker push
    panel.xenyc.ge/<app>`), so nothing has to be public or on GitHub.
  - **Go apps with a frontend build:** the Go preset can't run `npm run
    build` before `go build` (an embedded SPA in `web/dist`). Allow a
    Dockerfile build from the repo, or Node in the Go build image.
  - **API rough edges met on the way:** `POST /sites` ignores everything but
    `name`/`slug` and can't make an app site; `PATCH /sites/:id` refuses
    `mode: app`; `POST /bots/:id/site` makes a Discord-style "page" site;
    `PATCH /bots/:id` refuses `image_ref` and `entrypoint` for containers; a
    stack volume shared by two services is copied per service, so services
    can't share a secrets file. Errors say only "invalid JSON body" for
    unknown fields; name the field instead.
  - Goal: one screen and one API call — "deploy this image or binary, at
    this domain, with Postgres" — without making anything public.

## 1.26.2 - 2026-12-15

### Changed

- **Host files** updates live: the open folder is re-read every few seconds
  and when you return to the tab, so files added or removed on the server (by
  an app, a shell or the AI assistant) appear without reloading. Deleting,
  renaming and creating folders update the view in place, keeping your
  selection, measured sizes and the open file. The **Refresh** button is gone.

## 1.26.1 - 2026-12-15

### Changed

- **Host files** opens as a folder view: folder and file icons with item
  counts (or sizes after **Show folder sizes**), file-type badges, a lock on
  protected items and a link mark on symbolic links. Click selects, a
  double-click opens; Open, Download, Rename and Delete act on the selection,
  with Enter, Backspace, F2 and Delete as keys. Links to folders open like
  folders. Sort by name, size or date, and switch to the list view
  (remembered per browser).
- **AI chat** no longer lists every tool call: a run shows one line with what
  it is doing now, and **Show all steps** opens the history, where repeated
  calls of the same tool read as one line with a count (×12).
- **Free up space with AI** answers with an interactive card: disk and Docker
  figures, a table of what can go and why, and checkboxes to pick what to
  delete; **Delete selected** still asks for approval. `host_disk_usage`
  measures several folders in one call and reports the disk's free space, so
  a scan takes a few calls instead of dozens.

## 1.26.0 - 2026-12-15

### Added

- **Host files** (Administration → Host files): administrators with the new
  **Host files and disk space** permission (`host.files`) can browse every
  file on the panel's host, measure folder sizes, find the largest files,
  view and edit text files, download, create folders, rename and delete.
  It is off until the host's `/` is mounted into the panel (compose volume
  `/:/hostfs` with `RIVET_HOST_ROOT=/hostfs`), and covers the panel's own
  host only.
- **Free up space with AI**: the AI assistant gets disk-space tools
  (`host_disk_usage`, `host_largest_files`, `docker_disk_usage`,
  `docker_cleanup`, `host_delete`). It sees paths and sizes, never file
  contents, and asks before every deletion or cleanup, Autopilot included.
- **Docker disk** tab under Administration → Host: images, containers,
  volumes and build cache with what removing unused ones would free, and a
  **Remove unused images** button.

### Fixed

- Deleting an app now removes its Docker image (and other unused tags of the
  same repository, such as older date-stamped builds) when no other app or
  container uses it. Before, images of apps that ran their own image stayed
  on disk forever.
- Pulling a container app's image again, or moving it to another image, no
  longer leaves the previous image behind.
- Runtime, build and add-on images no app uses (such as `golang:…-alpine`
  after a build) and untagged images older than an hour are removed every 6
  hours; panel images older than the current and the previous version are
  removed 5 minutes after the panel starts. Images any container uses are
  never removed, and nothing is removed by force. `RIVET_IMAGE_CLEANUP=0`
  (or `rivet-agent -image-cleanup=false` on a node) turns this off.

### Security

- Host file changes are refused for `/` and top-level folders, system
  locations (`/etc`, `/usr`, `/boot`, `/proc`, `/sys`, `/dev`, `/run`, …),
  Docker's and containerd's data, anything in or holding a folder a running
  container has mounted, running Compose project folders, the panel's
  database, keys and workspaces, and any path through a symbolic link. When
  the panel cannot tell which folders containers use (or cannot identify its
  own container), it changes nothing. The AI's panel API tool
  cannot reach the host file or Docker cleanup routes, and every change is
  in the audit log. The `/:/hostfs` mount gives the panel a read-write view
  of the whole host; grant `host.files` only to host administrators.

## 1.25.0 - 2026-12-09

### Added

- **Mailbox** (Administration → Mailbox): read the email sent to the panel's
  addresses, such as `support@`, and reply or write from them. Mail arrives
  through a Mailgun route that forwards each message to the panel; replies go
  out through the panel's Mailgun account and stay threaded with the
  customer's messages. Inbox, Sent, Archive and Spam folders, search, unread
  counts, attachments (kept up to 10 MB each) and in-panel or email
  notifications for new mail. New permission **Mailbox** (`mailbox.use`);
  addresses, sender name, signature and the Mailgun signing key are set by
  panel settings managers. Migration `0080` adds the message tables.

### Security

- Forwarded mail must carry a valid Mailgun signature no older than 15
  minutes, and each signature is accepted once. Received HTML is shown only
  in a sandbox without scripts or remote images, and attachments are always
  downloaded, never displayed.

## 1.24.0 - 2026-12-09

### Added

- **Billing (module, Off by default).** Administrators create plans with a
  price (GEL, USD or EUR), a monthly or yearly interval, an optional trial and
  their own workspace allowance; workspace owners choose a plan, pay and
  manage saved cards on the workspace's new **Billing** page. Subscriptions
  renew every period, retry failed renewals on a configurable schedule (1, 3
  and 7 days by default) and are then suspended. Invoices are numbered per
  year, keep the seller and buyer details they were issued with and have a
  printable page.
- **Payment provider extensions for TBC Bank and Bank of Georgia**, set up in
  **Administration → Billing → Payment providers** with a connection test and
  a callback address to give the bank. Customers pay on the bank's page; the
  panel keeps only the bank's encrypted card reference. Both support automatic
  renewals and full or partial refunds. A **Bank transfer** provider issues
  invoices an administrator marks paid, and a development-only **Test
  payments** provider tries the whole cycle without a bank.
- **Detailed guides** under **Billing** in the documentation: how billing
  works, plans, becoming a TBC Bank or Bank of Georgia merchant and
  connecting it, bank transfer and testing, and paying for a workspace.
- New permission **Manage billing** (`billing.manage`) and notification
  category **Billing**.
- **Legal pages: Terms of Service, Privacy Policy and Refund Policy** at
  `/terms`, `/privacy` and `/refunds`, edited and published from
  **Administration → Legal pages**. Built-in drafts describe how the panel's
  plans, renewals, cancellation and refunds work and are filled with the
  business details you enter (shared with the invoice seller). Once
  published they are linked from the landing page, the sign-in and sign-up
  pages, the help center and each workspace's Billing page. They stay off
  until an administrator publishes them.

### Changed

- A workspace's allowance now resolves from its own allowance, then its
  billing plan, then the panel default; the usage view labels plan limits
  **Billing plan**.

### Security

- Payment provider secrets and saved-card references are encrypted with the
  panel's key and re-encrypted on key rotation. Bank callbacks are never
  trusted for the result: the panel asks the bank for each payment's status.
  TBC callbacks are accepted only from TBC's published addresses and Bank of
  Georgia callbacks must carry a valid RSA signature. A reported amount or
  currency that does not match the invoice marks the payment for manual
  checking instead of paid.

## 1.23.1 - 2026-12-08

### Fixed

- **Database reads no longer fail with "tuple concurrently updated".** When
  the table viewer sent several reads at once (the table list and its rows),
  each one altered the PostgreSQL `rivet_reader` role at the same moment and
  PostgreSQL rejected one of them; on MariaDB a read could also lose its
  password to a parallel read. The reader account is now set up once per
  database at a time, reused for up to two minutes, renewed automatically if
  it stops working, and PostgreSQL setups also take an advisory lock.

### Security

- **SQL reads no longer receive the add-on's password.** The reader account
  is set up in a separate short client run; the read runs only with the
  reader's expiring password.

## 1.23.0 - 2026-12-04

### Added

- **Customize a bot's public page in Page studio.** Pick a theme (Midnight,
  Daylight, Visitor's system, Aurora, Paper, Terminal, Ember), a typeface,
  background, corner style, spacing and full or compact numbers. Add up to
  four buttons and four live numbers to the hero, hide the "Powered by" line,
  rename the widget section, show groups as tabs or one long page, reorder,
  hide or choose the first group, and per widget: hide it, rename it, change
  its width, draw charts as bars, line or area, or feature it. Hidden widgets
  and groups are removed on the server, so their data is never sent to
  visitors. Fonts are served from the page's own address.
- **Public pages update live.** While a visitor has the page open it reads
  the bot's widgets every 30 seconds and changed numbers roll to their new
  value; each card shows when the bot last updated it. Pages can opt out
  with "On reload".

### Fixed

- **Every widget kind now renders properly on public pages.** Line and area
  charts were drawn as bars (a ping chart showed one solid block), donuts and
  heatmaps were bars too, tables had no headers and stopped at 8 rows,
  Markdown showed as raw text, large numbers were unformatted, and all-zero
  charts showed flat stubs. They now have real line/area charts with hover
  readings, ranked bars, donuts with legends, heatmaps, tables with headers
  and up to 50 rows, gauges and formatted numbers, with clear empty states.
- **Public pages open on Overview** (or the group you choose) instead of the
  alphabetically first group.
- **Page studio's live preview loads.** The panel's content security policy
  blocked framing the separate Sites origin, so the preview was blank.

### Changed

- Database migration `0078` adds the page layout to sites. Existing pages
  keep their theme, accent, custom HTML and CSS, and the `W` global, widget
  classes and `data-widget` attributes custom code relies on.

## 1.22.0 - 2026-11-28

### Added

- **Download as zip in the file manager.** A new download button in the
  explorer toolbar saves the folder you are in (the whole workspace at the
  root) as one zip. Every file and folder's menu now has **Download as zip**,
  and site drafts in Bot Sites can be downloaded the same way. Zips of the
  workspace root put its files at the top level of the archive.

## 1.21.1 - 2026-11-27

### Fixed

- **Save changes in the Data tab's row editor now saves.** The editor was a
  form, and the panel frames extension pages in a sandbox that blocks form
  submission, so pressing **Save changes** did nothing. It is now a plain
  button (database browser 1.3.1).
- **A table no longer opens as "This table has no rows" while its rows
  load.** Opening a table reads its rows and its columns at the same time;
  when the columns answered first, the grid was redrawn with the previous
  table's answer, which showed "no rows" (or the previous table's rows) for
  several seconds. The grid and the row editor now use only the answer that
  belongs to the open table.

## 1.21.0 - 2026-11-27

### Added

- **Edit rows in the Data tab without writing SQL.** In the database browser
  extension (1.3.0), double-click a cell of a PostgreSQL, MariaDB or SQLite
  table that has a primary key, or open a row and press **Edit**, change the
  values (with a **NULL** box for nullable columns) and save. The editor reads
  the row again exactly, so `NULL`, empty text and long values are what they
  really are, and saves one `UPDATE` of only the changed columns. That update
  still runs only after you confirm it in the panel dialog, and it leaves a
  row alone if someone changed it since you opened it. Keys, generated
  columns, binary values and tables without a primary key stay read-only.

### Fixed

- **Spikes on the host charts are visible at long ranges.** The memory and
  disk charts no longer pin their axis to the machine's total, which pressed
  a 15 GiB line with 3 GiB jumps into a flat strip at the bottom of a 72 GiB
  axis; they fit the values in view and name the total in the title. Event
  markers no longer cover the 30-day charts like a barcode: markers that
  would overlap merge into one flag that lists the events on hover, their
  lines sit behind the data, and a crowded range shows only the flags.
- **Host charts no longer go blank after a while.** A refresh with no new
  samples reported the memory and disk totals as zero and replaced the real
  ones; a request that never answered (a dropped connection, a laptop waking
  from sleep) stopped every later refresh while the time window kept moving,
  until the charts were empty. Requests now give up after 25 seconds and are
  retried, and a window whose data has fallen behind is loaded again.
- **Load average, disk I/O and swap show over long ranges.** Ranges older than
  the raw samples (8 days and more, such as 30 days) read hourly rollups that
  did not keep these, so those charts were empty. Rollups now keep them
  (migration `0077`); hours still covered by raw samples are filled in at
  upgrade, and older hours show as gaps.

## 1.20.1 - 2026-11-23

### Fixed

- Hovering over a monitoring chart no longer makes the page jump. The
  crosshair is shared, so every chart's legend used to gain a timestamp and
  change width at once, re-wrapping and resizing every card. The legend now
  keeps its time slot (showing the latest sample's time when you are not
  hovering) and gives each value the width of its widest reading.

## 1.20.0 - 2026-11-23

### Added

- **Find out what caused a CPU spike.** The Host page now records each app's
  CPU, memory, network, disk I/O and process count every 15 seconds (kept 48
  hours) and the busiest processes on the machine every minute, each tied to
  the app it belongs to (kept 7 days). A spike, host CPU at or above
  `RIVET_SPIKE_CPU_PCT` (80 % by default) for 10 seconds, is saved with its
  peak and the apps and processes behind it (kept 30 days) and shaded on the
  CPU chart. New **CPU by app** and **memory by app** stacked charts, deploy,
  restart, crash and backup markers on every chart, a spike list, a live
  **Processes** card, and a **What happened here?** drawer for any moment you
  click, with a button that asks the AI assistant about it. An app's
  Analytics tab gains the same 15-second charts and **Processes inside this
  app**.
- **Grafana-style charts.** Monitoring and analytics charts are drawn on
  canvas (uPlot): one crosshair across every chart, drag to zoom all of them,
  double-click to reset, click a legend entry to hide a series or Alt-click
  to isolate it, ranges from 5 minutes to 30 days or an exact span, a refresh
  picker (off to 1 minute) and a **Live** mode that streams a host point every
  2 seconds. The range is kept in the address so links open the same view.
- **AI assistant load debugging.** New read-only tools (`metrics_query`,
  `list_spikes`, `explain_load`, `top_processes`, `cpu_by_app`) let the
  assistant say which app or process caused a spike, with times and shares,
  and answer with charts and tables through new A2UI `TimeSeries` and `Table`
  components.

### Changed

- Charts no longer go blank or jump when they refresh: the previous data
  stays while new data loads, each refresh fetches only new points, and the
  Host page stopped reloading its history every 15 seconds and on every app
  change. The panel Analytics page no longer reloads on every change in the
  panel, and the Nodes strip loads nodes in parallel and pauses in hidden
  tabs.
- `compose.yaml` mounts the host's `/proc` and `/sys/fs/cgroup` read-only at
  `/host/proc` and `/host/cgroup` and sets `RIVET_HOST_PROC` and
  `RIVET_HOST_CGROUP`. Add the same to an existing compose file to see host
  processes; without them the panel falls back to Docker's statistics and
  per-app process lists.
- Migration `0076` adds the `container_samples`, `process_snapshots` and
  `load_spikes` tables. It is additive.
- Remote nodes report their busiest processes through a new agent endpoint;
  update `rivet-agent` to 1.20.0 for process attribution there. Spike
  detection runs only on the panel's own machine.

### Security

- Process lists shorten command lines to 160 characters and replace the
  app's environment values and anything that looks like a secret; process
  environments are never read. Host-wide monitoring needs `system.view`; an
  app's series and processes need console access to that app.

## 1.19.0 - 2026-11-22

### Added

- **Interactive views in the AI assistant (A2UI).** The assistant can answer
  with a small interface drawn by the panel instead of prose: a deploy plan
  to adjust and confirm, a status board with metrics and badges, choices to
  pick from, a short form. Buttons send the choice and the form values back
  as your next message (shown as a chip). When the assistant updates a view
  you can see, it moves into the newest turn and its parts glide to their new
  values (View Transitions; instant with reduced motion). Views survive a
  reload. It speaks [A2UI](https://a2ui.org) v1.0 through a new `show_ui`
  tool, with the basic catalog plus Heading, Metric, Badge, Code and Link.

### Security

- Every A2UI view is validated on the server before it is drawn: catalog
  components and functions only, no Video or Audio, images only from panel
  addresses, links only to panel paths or `https://`, and no obscured fields
  (secrets keep using the secure input card). A button press is accepted only
  for a button the chat actually showed, with its event name and at most 8 KiB
  of values; the server writes the message and its timestamp. No migration:
  views are rebuilt from stored tool calls.

## 1.18.0 - 2026-11-14

### Added

- **Move a bot to another node.** Node managers move an existing bot from
  its Settings tab (**Node**): the bot stops, its files and all its database
  add-on data are copied to the chosen node, the panel switches it over only
  if nothing changed meanwhile, the old node's copy is deleted and the bot
  starts again if it was running. Any failure before the switch removes the
  partial copy and leaves the bot where it was. The move is a `move`
  operation (migration `0075`); `POST /api/v1/bots/:id/node` starts it.
  Remote nodes need the updated rivet-agent to copy add-on data (new agent
  routes for exporting and replacing it); bots without add-ons move with any
  agent. Game servers cannot move yet.

### Fixed

- **Repository analysis fills in the whole form.** The AI plan now sets the
  bot's name, start command, build, databases, values for non-secret
  variables, memory and CPU, and the form shows a **Filled in** summary with
  what still needs you instead of a block of prose. Filled fields are marked
  (**AI**, **Detected**, **Recipe**) until you change them. The form fills
  from the files first and the AI refines it in a second pass that reuses
  the downloaded branch.
- **"The AI did not return a plan" with DeepSeek and other reasoning
  models.** Plan requests now ask for a JSON object, get at least 16,384
  output tokens regardless of the provider's chat cap (4,096 left no room
  after reasoning), ignore `<think>` blocks, and ask once more when a reply
  is cut off, empty or unreadable. Providers that reject JSON mode are
  retried without it. Variables detected in the files that the AI left out
  are kept as optional instead of required.

## 1.17.0 - 2026-11-14

### Added

- **The AI assistant knows RivetPanel.** The whole guide is built into the
  panel, and the assistant searches it (`panel_docs`) and reads pages or
  sections (`read_doc`) before it explains a feature or acts on one it is
  unsure about, then links the page. `panel_info` shows it what this panel
  offers right now: version, enabled features and modules, the person's
  permissions, runtimes, add-on kinds, the image policy, workspaces and
  capacity. Its instructions now include a map of every page and an app's
  tabs, so it links to and opens the right place.

### Fixed

- A remote-node test could read a workspace before an expired transaction's
  rollback finished and fail on a slow machine; this failed the 1.16.1
  image build, so 1.16.1 was never published and its fixes ship in 1.17.0.

## 1.16.1 - 2026-11-14

### Changed

- **No output-token cap by default.** New AI providers let the model answer
  at full length (the field is empty and reads "No limit"; the panel sends no
  `max_tokens`), and the default request timeout is 5 minutes instead of 2.
  Existing providers keep their saved cap: clear the field under Tuning to
  remove it.
- Variables the assistant sets stay readable in the chat's step list unless
  their names look secret (tokens, keys, passwords, URLs), which stay hidden.
- The assistant can read environment templates (`.env.example`,
  `.env example`, `.env.sample`, `.env.template`, `.env.dist`) to learn every
  variable an app needs; real `.env` files stay protected and now say why
  instead of reporting a missing permission.
- A secure input card completes by itself when the requested variables are
  set on the Environment page (or through the API) instead of in the card,
  and the assistant carries on. It only opens that card for secrets an app
  cannot start without; optional keys are listed in its answer instead.

### Fixed

- A malformed tool call from the model (for example a power action with no
  action) failed the whole assistant run with "internal error"; now only that
  call fails and the model corrects itself.
- The assistant's tool descriptions named runtime ids that do not exist
  (`nodejs22`, `python312`); they now list the real ones, and site deploys
  default to `nodejs`.
- Paths under `/workspace` from the model now resolve to the app's files.

## 1.16.0 - 2026-11-14

### Added

- **The AI assistant now does the work.** Paste a GitHub repository, a Docker
  image or a compose file and it analyzes it, creates the app or site with
  the right runtime, commands, add-on databases and variables, starts it,
  waits for it and reads the console until it runs. It also installs
  one-click apps, sets and removes environment variables, starts, stops,
  restarts and kills apps, changes memory, CPU, start command, runtime,
  network, restart policy and backups, sends console commands, redeploys and
  deletes. A new panel API tool reaches everything else the pages can do
  (backups, schedules, domains, workspaces, notifications, profile and, for
  administrators, panel settings), always with the person's own permissions.
  It can also change the person's theme, accent colour and corner style and
  open pages for them. A button under each run opens what it deployed, and
  the page behind the chat refreshes after changes.

### Changed

- **Autopilot replaces Auto repair.** Choosing Autopilot is enough: no
  confirmation dialog, no envelope card to approve, and no bot or site needs
  to be open. The mode switch is always shown and remembered per browser.
  Ask first still stops on a card before every change, now including
  deploys, variables, settings and panel API writes.
- The assistant may switch between bots and sites within one run.
- Run limits are higher: 40 rounds, 30 minutes, 12 diagnostics, 24 apply
  attempts, 8 restarts, 48 changed files, 4 MiB retained output, and a new
  limit of 40 panel actions per run.
- The "AI can make mistakes" footer under the message box is gone.

### Security

- The assistant's panel API calls run in-process with a one-request token and
  can never reach sign-in, passwords, two-step sign-in, passkeys, sessions,
  API keys and tokens, linked identities, the email address, account
  deletion or its own approvals. Secret values it sets are stored as
  `[hidden]` in the chat's tool records and every action is in the activity
  log.

## 1.15.0 - 2026-11-14

### Added

- **Custom domains route themselves in Traefik.** The sites listener serves
  Traefik dynamic configuration at `/.well-known/rivetpanel/traefik`, with a
  router per verified custom domain. Point Traefik's HTTP provider at it and a
  domain such as `maps.example.com` works as soon as it is verified, even when
  a catch-all rule sends the rest of `*.example.com` elsewhere; no more
  editing the proxy's files per domain. Only loopback and trusted proxies can
  read it.


## 1.14.0 - 2026-11-14

### Added

- **Web addresses for any container.** A container started from an image had
  no way to be opened in a browser: its published ports bind to the server
  only. **Add a web address** on its Overview, or **Web address** when
  creating it, now creates a site that forwards to the container's port, on
  a sites domain or one of your domains (for example `maps.example.com`). The
  container restarts once to join the sites network.
- **Websites on the Overview.** The Websites section lists each site with its
  status and address, where before it showed only a count.
- **Domain management.** Settings → Domains lists the site addresses each
  domain verified, can make one domain the default for new sites, re-checks
  verified domains on demand and keeps the TXT record at hand. Adds
  migration `0074`.

### Changed

- Site lists and the Overview show a site's first verified custom domain as
  its address, with the default address as a tooltip.
- An app's web addresses list verified custom domains first.
- A site created on one of your domains keeps that exact name there; when the
  name is taken on the sites domain, only the default address gets a suffix.

### Fixed

- **DNS checks no longer see stale records.** Verification asks the domain's
  own nameservers, so a TXT record you just added or corrected is seen at
  once instead of after the server's DNS cache expires. A record holding
  another value is now reported with the value found and the value expected.


## 1.13.0 - 2026-11-14

### Added

- **Your domains.** Prove a domain once under **Settings → Domains** with a
  single TXT record (`_rivetpanel-verify.example.com`) holding your own
  token, then pick it next to the address when creating a site: the site is
  served at `<address>.example.com` at once, as well as at its default
  address. Domains belong to your account, so every site you make, in any
  workspace, can use them; other accounts cannot. Up to 50 per account,
  re-checked every six hours.
- **Web addresses on the app page.** An app's Overview now lists where it
  answers on the web: the default address and every custom domain of the site
  it runs behind (or of a bot's public page), as links, with domains still
  waiting for DNS marked, and a link to the site's settings.

### Changed

- **One DNS record verifies a whole domain.** A custom domain at or under one
  of your proven domains is verified as soon as it is added, and the site
  page then shows only the routing record. A custom domain verified with your
  record on its registrable domain adds that domain to your list. This stops
  DNS zones filling up with a TXT record per site. Per-domain records created
  before this release keep verifying, including at the re-check. Adds
  migration `0073`.

## 1.12.0 - 2026-11-14

### Added

- **Ticket attachments.** Drop files on the new-ticket form or the reply box,
  paste a screenshot, or use **Attach**: each file uploads at once with a
  progress bar. Pictures (PNG, JPEG, GIF, WebP) show in the thread and open in
  a full-window viewer with arrow-key navigation; PDF, text and log files,
  ZIP/GZIP archives and MP4/WebM videos download. Up to 10 files of 10 MB per
  message. Migration 0072 adds the attachment table.
- **A formatting bar and preview for ticket messages**: bold, italic, code,
  links, quotes, lists and code blocks, with `Ctrl+B`/`I`/`E`/`K` shortcuts
  and lists that continue on `Enter`. Numbered lists now render as numbered.
- **Automatic reply and usual response time** (staff queue → **Tools**, needs
  `tickets.manage`). New tickets can get an instant reply from the support
  team with `{name}`, `{ticket}`, `{subject}` and `{response_time}`
  placeholders; requesters see "usually answered within …" on the new-ticket
  form and on their unanswered ticket. Audited as `support.settings`.
- **Resizable support panes.** Drag the divider between the ticket list and
  the open ticket, or the edge of the ticket panel; widths are kept per
  browser, with keyboard resizing and double-click to reset.
- **When a ticket was opened** now shows in list rows, a sortable **Opened**
  table column and board card tooltips, and as relative time on the ticket.
- **Live updates across the panel.** Tickets, replies, app status, sites,
  stacks, the activity log, analytics, administration lists and the
  notification bell update without a reload, through one Server-Sent Events
  stream per tab (`GET /api/v1/live`). Hints carry no data; pages re-fetch
  through the normal, permission-checked API. Timed refreshes stay as a
  fallback.

### Security

- Attachment types are read from the file's bytes (SVG and HTML are refused),
  files are served with `nosniff` and a sandboxing content policy, only
  pictures display inline, and a file is readable only by those who can read
  its message (internal notes' files by staff only).

## 1.11.1 - 2026-11-13

### Fixed

- **The activity summary no longer fails with an error** when a time window
  or filter holds only events without an app or site name (add-on queries,
  deleted apps and sites). It now falls back to the app's current name, or
  shows none, instead of returning a server error.
- **Add-on query events now record the app's name**, like every other app
  action, and **app and site deletions record the name of what was removed**.
  Migration 0071 fills in the missing names on existing events whose app or
  site still exists.
- **Server error lines in the panel log show the right request path.** A kept
  log line could later show the path of an unrelated request (for example a
  static `/_app/immutable/...` file).

## 1.11.0 - 2026-11-13

### Added

- **Administrators can sign in as any user in one step.** **Sign in as** on
  **Administration → Users** (each row and each account's page), **Sign in as
  a user…** in the account menu and Ctrl+K (a search: type a name, press
  Enter), and `as bob` in Ctrl+K open the panel as that account at once, with
  no password or confirmation. A banner stays on every page with **Return to
  your account**, which ends it and opens that user's administration page.
  The administrator's own session stays signed in meanwhile.
- **Account switcher.** **Add another account** in the account menu keeps the
  current account signed in and opens the sign-in page; up to 9 accounts stay
  signed in on one browser and switch from the account menu, Ctrl+K or the
  sign-in page. **Sign out** now signs out only the active account and moves
  to the next; **Sign out of all accounts** signs out every one.

### Security

- Impersonation is limited to built-in administrators using a browser session,
  never targets administrators or disabled accounts, gives only the account's
  own permissions, cannot change the account's password, two-step sign-in,
  passkeys, connections, sessions, keys, tokens, email, profile or email
  preferences, lasts at most 2 hours, and stops at once when the
  administrator is disabled, deleted or loses the role. Start and end are
  recorded in both accounts' Activity, audited changes name the
  administrator (`admin as user`), and the account's owner sees and can sign
  out the session under **Settings → Security**. Migration `0070` adds
  `sessions.impersonator_id`.

## 1.10.0 - 2026-11-13

### Changed

- **Variables and configuration can change while an app runs.** Saving
  environment variables, the start command, runtime, memory, CPU, process
  limit, outbound network access, build or release command, game server
  settings or a telemetry key no longer needs a stopped app. The change is
  saved at once and the running container is kept; the app shows **Restart to
  apply saved changes** next to its power controls until the next start,
  restart or crash recovery applies it. A new name, restart policy or backup
  setting takes effect immediately and leaves nothing to restart for.
  Published ports, services (add-ons), backup restores, a site app's port and
  game server settings that reinstall the server software still need a
  stopped app. The bot API adds `restart_pending`. Migration `0069` adds two
  columns to `bots`; remote nodes should run the same agent version so a
  pending change is not applied early by an older agent.

## 1.9.1 - 2026-11-13

### Fixed

- **The container image builds again.** 1.9.0 generates its documentation
  pages from `docs/guide/` and `CHANGELOG.md` at build time, but the
  Dockerfile's web stage copied only `web/`, so the image build failed and no
  1.9.0 image was published. The web stage now copies both. 1.9.1 contains
  everything listed under 1.9.0.

## 1.9.0 - 2026-11-13

### Added

- **A new documentation guide.** The in-panel docs (`/docs`) are rebuilt
  from one Markdown source, `docs/guide/`, which GitHub shows as well: 53
  pages in seven sections (Get started, Apps, Game servers, Websites,
  Observe, Teams and access, Operate) instead of one 30-section page. Each
  page has its own address (`/docs/<section>/<page>`), headings, tables,
  numbered steps, callouts and figures, a section rail, an "On this page"
  list that follows your reading, previous and next links, and an Edit this
  page link. The hub has a search field (also `/` from any docs page) that
  finds sections, not just pages; Ctrl+K finds every page by its title and
  headings. Security controls and limits carry a badge saying which layer
  enforces them (panel, Docker, host, or not enforced). What's new is built
  from this changelog. The docs work signed out too, at every address.
  `docs/README.md` is generated from the guide (`make docs-index`), and
  `docs/guide/WRITING.md` describes the conventions.
- **Diagrams in the documentation.** Eight new figures explain how things fit
  together, where reading it in prose is hard. The new figures cover how the
  panel, Docker, the sites listener and remote nodes connect (Core concepts),
  a service's private network (Services) and a stack's network (Containers),
  and how a game server's port reaches players (Ports). They also show a
  site's releases and rollback (Publishing), the single sign-on exchange
  (Sign-in), node enrollment (Remote nodes) and the safe order of an app
  restore (Backups). The bot page and security figures are redrawn to match.
  The figures are drawn from the panel's own colours, follow light and dark
  theme, and lay out vertically on narrow screens instead of shrinking.
  On GitHub each figure shows a picture of itself (`docs/guide/figures`,
  refreshed with `make docs-figures`).

- While merging the old guides, about thirty statements were checked against
  the code and corrected, for example the telemetry push limit (64 KiB, not
  16), the starting port of each game type, current tab names (Overview,
  Services, Variables, Deployments) and that GitHub and Discord sign-in are
  configured under Administration → Panel settings without a restart.

- **Activity is one timeline.** The Activity page merges what people changed
  and long-running work (builds, deployments, backups, restores) into one
  stream grouped by day, and every entry says who did it: people show their
  picture, while schedules, GitHub pushes, the panel and the AI operator have
  their own marks, so automatic activity is never mistaken for a person. Apps
  and sites show their logos. Entries read as sentences ("Nino restarted
  music-bot"), failures and running work are marked, and build output opens
  in place.
- **Time windows and a zoomable chart.** Choose 1 hour to 90 days or exact
  dates; a chart of the window stacks what people did over what happened
  automatically, with failures underneath. Drag across it (or click a bar,
  or use the arrow keys and Enter) to zoom in, and step back out.
- **Activity filters**: everyone, people only or automatic only; by person,
  app or site, kind (power and crashes, deployments, backups, files,
  variables, settings, sharing, accounts, administration, AI operator,
  extensions), result (succeeded, failed, refused, in progress, cancelled)
  and free-text search. Filters combine and stay in the address, so a view
  can be bookmarked or shared.
- **Activity report.** Beside the timeline: how much was done by people
  versus automatically (by schedules, GitHub pushes, the panel and the AI
  operator), most active people, busiest apps, what kind of activity, and a
  weekday-by-hour grid. Any row narrows the timeline.
- **Activity CSV export** of the filtered timeline, up to 10,000 rows.
- **More is recorded.** Automatic schedule runs (including skipped, missed
  and refused runs), schedule **Run now**, app crashes (at most once a minute
  per app) and an app giving up after repeated crashes now appear in
  Activity. The new endpoints are `GET /api/v1/activity`,
  `/activity/stats`, `/activity/people` and `/activity/export`; the existing
  `/operations` and `/activity/changes` are unchanged.
- A new guide page, **Observe → Activity**, documents the timeline, filters,
  report, export, visibility and retention.

### Fixed

- **Board cards can be dragged again everywhere.** Cards are now picked up
  with the mouse, a pen or a touch long-press (native drag did not work on
  touch screens), and the board works in My tickets too: requesters can drag
  their own ticket to Closed or a resolved one back to Open, staff who manage
  tickets can move it anywhere. Columns a card cannot go to are dimmed while
  it is carried, Esc or a drop elsewhere returns it, and the board scrolls
  sideways near its edges.
- The ticket panel of the table and board layouts always closes, even in a
  background tab, and layout switches and re-sorts are never held back by a
  tab that is not painting.

### Changed

- Database migration `0068` records who performed each change (person,
  schedule, panel or AI operator). It is additive; existing entries count as
  people's, except AI operator actions, which are marked as such.
- **Support uses the whole window.** The Support page (split, table and
  board) is no longer held to the centered 1360 px column, the split list
  grows a little on wide screens, and the page header is smaller.
- **Motion pass.** A dropped card glides into its new column, Undo glides it
  back, and the column count ticks; table rows slide to their new order when
  re-sorted; switching layouts fades through; the ticket panel slides in and
  out; status badges change color smoothly; reactions pop, a saved edit
  flashes and a removed message fades to its line. Every animation has a
  reduced-motion alternative and is skipped where the browser has no View
  Transitions.
- `make check` now also runs `make docs-check`, which checks the guide's
  front matter, icons, figures and links. Building the web interface needs
  the new development dependencies `marked` and `@types/node` (build time
  only; nothing is added to what the browser loads).
- Comments in the deployment and systemd examples, and links inside the
  panel, now point at the matching guide pages.
- Links to the old single page (`/docs#sites`, `/docs#health` and the rest)
  open the page that took the section over.

### Removed

- The separate guides `docs/features.md`, `deployment.md`, `container.md`,
  `containers.md`, `agents.md`, `sites.md`, `game-servers.md`, `isolation.md`,
  `auth.md`, `oauth.md`, `email.md`, `backup.md`, `logs.md`, `widgets.md`,
  `workspaces.md`, `permissions.md`, `support.md`, `extensions.md`,
  `ai-operator.md`, `automation.md`, `architecture.md` and `footprint.md`:
  their content is in `docs/guide/` (see `docs/README.md` for the map). The
  notes on testing one-click apps moved to `tests/apps/README.md`.

## 1.8.0 - 2026-11-13

### Added

- **Ticket keys.** Every ticket is shown as `RT-000042` (six digits) in lists,
  notifications, email and the activity log, and `/support/RT-000042` opens
  it. The API accepts the key wherever it takes a ticket id and returns it
  as `key`.
- **Ticket layouts for everyone.** Settings → Appearance → Support tickets (or
  the switcher on the Support page) chooses Split (list and ticket side by
  side, now also for My tickets), Table (sortable columns, tickets open in a
  slide-over panel), Board (a column per status; staff drag cards to change
  status, with Undo) or Classic list. Narrow windows and phones keep the
  list.
- **Jira-style ticket page and details.** The ticket page shows the
  conversation beside a Details sidebar (status, assignee picker with
  pictures, requester, priority, labels, category, linked app, watchers,
  dates). Status lozenges, priority marks, avatars and label chips highlight
  people and states across every layout, and tickets assigned to you are
  marked.
- **Richer conversations.** Markdown in messages, quote and copy-link
  actions, editing your own messages (with history for the author and
  staff), removing messages (the text and its history are deleted; staff who
  manage tickets can remove any message), reactions (Agree, Thanks, Seen,
  Solved it) and @mentions of colleagues in internal notes, which notify
  them.
- **Support team tools.** Requesters edit the subject, category and linked
  app of an open ticket and staff at any time (every change is recorded).
  Staff-only colored labels with a queue filter, shared saved replies
  (inserted with `/` or a button), and Watch to follow a ticket and get its
  notifications. The queue filters by assignee, watching and labels.

### Changed

- Database migration 0067 adds message edit and removal fields, reactions,
  revisions, labels, saved replies and watchers. It is additive; no existing
  data changes.
- The list of staff for assignment now returns pictures; notifications for
  requester replies, notes and status changes also reach a ticket's watchers.

## 1.7.0 - 2026-11-13

### Added

- **Support triage desk.** On a wide window the staff queue
  (`/support?queue=all`) shows the tickets and the selected ticket's thread
  side by side, without leaving the page, and keeps the selected ticket in
  the address. It is driven from the keyboard: J/K to move, R to reply, N for
  an internal note, 1–4 to set the status (with Undo), A to take the ticket,
  / to search, Ctrl+Enter to send. Status, priority and assignment change on
  screen at once and roll back if the server refuses. Moving between tickets
  slides the selection and the thread in the direction of travel, or simply
  swaps them with reduced motion or without View Transitions. Narrow windows
  and phones keep the list-and-page flow.
- Ticket lists (yours and the queue) have status tabs with live counts, an
  instant search by subject, number, app and (for staff) email, and an
  assignee filter (anyone, me, nobody). Open tickets show how long they have
  had no activity, amber after 4 hours and red after 24.

### Changed

- The ticket reply box stays docked at the bottom of the window, sends with
  Ctrl+Enter, shows a sent reply in the thread at once (restoring the text if
  sending fails), keeps an unsent draft per ticket while the panel tab stays
  open, and turns amber in internal-note mode so a note cannot be mistaken
  for a reply. Threads are grouped by day. Staff set the status with a
  four-way switch instead of a drop-down.

## 1.6.0 - 2026-11-09

### Added

- **Full screen for the Data tab.** A button at the top right of the database
  browser lets it fill the panel's window (not the browser's full screen), with
  the panel's own bar above it naming the extension and offering **Exit full
  screen**; Esc also returns. The page keeps its state, and the change
  confirmation still opens on top. Extension pages can ask for the same with
  the new `expand` bridge message. The built-in extension moves to 1.2.0 and
  updates itself.

## 1.5.0 - 2026-11-09

### Added

- Clipboard Vault is available as a one-click app: a private vault for pasted
  text, screenshots and files. It installs Clipboard Vault 3.0
  (`ghcr.io/xenycx/clipboard-vault:3.0.0`, amd64 and arm64): one container of
  about 192 MiB with its SQLite database, files and daily snapshots in one
  `data` volume. The setup token for the first administrator is generated and
  shown after install. The template is listed as unavailable on panels that do
  not allow `ghcr.io`. Stacks installed from the earlier three-service template
  (2.x) keep running unchanged; moving one to 3.0 is a one-time import described
  in Clipboard Vault's DEPLOYMENT.md.
- **SQLite in the database browser.** The Data tab now finds SQLite databases
  (`.db`, `.sqlite`, `.sqlite3`, `.db3`, `.s3db`, `.sl3`) in an app's files,
  including a container app's volumes, so apps such as Clipboard Vault, Gitea
  or Gotify can be browsed without a database add-on. Pick a file, browse its
  tables and run SQL. Reads run in a disposable client container
  (`python:3.11-alpine`, pulled on first use) without a network, as the file's
  owner, with the app's files mounted **read-only** and the file opened
  read-only with `query_only`, so a read cannot change anything. **Run as
  change…** mounts them writable only after you confirm the exact statement and
  file in the panel dialog, and runs every statement in one transaction that is
  rolled back on error. Queries stop after 10 seconds; `ATTACH` is refused.
  Works while the app is stopped too. Apps on remote nodes are not supported
  yet. The built-in extension moves to 1.1.0 and updates itself on panels that
  have it installed.

### Changed

- **Redesigned Data tab.** Every database of an app, add-ons and SQLite files
  alike, is listed in one place, with a filterable list of its tables. Tables
  open straight into their rows with page-by-page browsing, row counts and
  sorting by any column; a **Columns** view shows each table's columns and
  types, and **SQL** keeps the query editor with recent queries. Clicking a
  row shows every value in full (JSON formatted) with copy buttons, results
  copy as CSV, and **Run as change…** is set apart from **Run** with a note on
  what each does.

## 1.4.0 - 2026-11-08

### Added

- **Workspace logos.** A workspace can have its own logo like bots and sites:
  click the picture beside its name on Settings → Workspaces (or
  Administration → Workspaces) to upload, replace or remove it. Whoever may
  rename the workspace may change it; every member sees it in the switcher
  and the workspace lists. API:
  `GET`/`PUT`/`DELETE /api/v1/workspaces/{id}/logo`; workspace objects carry
  `logo_url`. Changes are audited (`workspace.logo_set`,
  `workspace.logo_remove`).
- **New picture for generated logos.** Bots, containers, game servers, sites,
  workspaces and accounts without an image of their own can draw a different
  generated picture with **New picture** (bot and site Settings, a workspace's
  logo menu, Settings → Profile, and an account's page in Administration →
  Users). The choice is stored and seen by everyone; it needs the same right as
  changing that item's logo, people change their own picture and `users.manage`
  anyone's, and each request is audited. Existing pictures do not change.
  Migration `0066` adds the workspace logo columns and a `logo_variant` to
  bots, sites, workspaces and accounts.
- **How limits work.** One vocabulary everywhere: **app size** (one app's
  memory, CPU and processes, enforced by Docker), **workspace allowance**
  (what one workspace may hold, enforced by the panel on create, resize and
  move; the panel-wide value is the **default allowance**), **node budget**
  (`RIVET_NODE_MEMORY_BYTES`, enforced by the panel at start) and **node
  maximum** (the largest app size a node accepts). A four-row legend sits on
  Panel settings → Default allowance and in the in-product guide; other limit
  surfaces link to it.
- Every allowance value now shows its source: Built-in, Environment, Panel
  default or This workspace (`source` on `GET /api/v1/admin/limits` now
  includes `builtin`; workspace allowance views add `sources` and, for
  administrators, `default_sources`). Empty fields say what they inherit
  ("Inherits 10 · Built-in") instead of showing a grey value.
- Create forms (bot, game server, container, Compose, site) name the
  workspace they create in, name the bound that limits memory and CPU
  ("Limited by the workspace memory allowance: 1.8 of 2 GiB used" or the node
  maximum), and warn when the new app would not fit in the node budget left
  on its node: it is still created, but its start is refused.
  `GET /api/v1/me/capacity` takes `?node=` and reports `node_budget` to every
  member; for administrators the `node` block adds the node maximum and the
  node's measured memory.
- **Run an image** has a CPU field, and its memory and CPU pickers are capped
  by the workspace allowance and node maximum like the other create forms.

### Changed

- **Administration → Workspaces → a workspace** now lists its apps, members and
  sites before the allowance and placement forms, counts "Apps running" and
  "Memory assigned" instead of "Bots running" and "Memory", and links back to
  "Workspaces" so the link no longer reads like the switcher's "All workspaces".
- **Workspace switcher.** Each workspace row shows its logo and your role
  ("Owner" rather than "owner"); the current choice is marked with a check and
  announced as the selected option, and with All workspaces selected the button
  shows the first two workspace logos, also in the collapsed sidebar. Screen
  readers now hear the current workspace ("Workspace: Acme") on the button.
  Its All workspaces row shows the same two logos, typing a letter in the open
  menu (and in every other menu) jumps to the next row starting with it, and
  with a single workspace the switcher shows that workspace instead of
  offering All workspaces.
- **Workspace scope is stated.** Overview and Apps name the chosen workspace
  beside their title with **Show all workspaces**; Activity, which is not
  filtered, says "Showing all workspaces" while one is chosen.
- **Go to (Ctrl+K) switches workspaces.** Workspaces have their own group and
  scope: **Switch to …** changes the workspace (opening the Overview from
  pages that do not follow it), **Show all workspaces** returns to all, and
  "… settings" opens the workspace's settings.
- **Administration → Workspaces table fits the page.** The name takes the
  spare width (full name on hover) with kind and owner on a muted second line
  instead of an Owner column; numbers and "Active" stay on one line; Limits
  and Node share one column shown on wide screens, and Members and Sites hide
  on narrow ones, so nothing scrolls sideways at common widths.
- **Settings → Workspaces cards** say who a workspace belongs to once ("Your
  personal workspace", "Team · you own it") instead of repeating "Personal" or
  "Owner · owned by you", show Memory (formerly "RAM") and last activity on
  every card, and keep their actions on one row aligned to the card bottom.
  "Selected" and the owner's role use the accent colour instead of the green
  running colour. The workspace page's back link reads **Your workspaces**,
  and its texts say apps rather than bots.
- Containers and Compose services count toward the allowance labelled
  **Bots and containers** (formerly "Bots") everywhere: forms, meters,
  invitations, refusals and the guide. Counting is unchanged.
- Built-in administrators now see their workspace's allowance and room in
  the create forms, marked "(you are exempt as an administrator)", instead of
  nothing; they are still never refused. `GET /api/v1/me/capacity` reports
  the workspace's allowance for them as well (`exempt` stays true). The
  always-false `exempt` field is gone from workspace allowance views.
- Administration → Host → Capacity lists every limit with the value in
  effect now and its source, including the built-in 10 sites, 1 GiB minimum
  free disk, one concurrent build and the node maximum as capped by the
  node's memory. Panel settings → Default allowance states the per-account
  ceiling next to Team workspaces per account.
- CPU reads in cores everywhere ("2 cores", not "2 CPU"); "No limit" is the
  one wording for unlimited; memory figures say what they count ("Memory
  assigned to all apps" versus "reserved by running apps").
- Log retention sizes are labelled MiB (they always were mebibytes) and the
  archive limit is shown in GiB correctly.
- Limit refusals use the new names and say how to recover; the node budget
  refusal reads "not enough room in this node's memory budget".

### Fixed

- The command palette lists a personal workspace without a stored name as
  "Personal" instead of a blank entry.
- With a workspace chosen, every Overview number follows it: Running,
  Memory reserved, CPU reserved and Apps counted every workspace before
  (administrators saw host usage). With all of several workspaces shown,
  reservations are summed without a meter instead of being measured against
  the personal workspace's allowance.
- When the workspace list cannot be loaded, the switcher says so and offers
  **Try again** instead of showing "All workspaces" over an empty list.
- The built-in default of 10 sites per workspace is no longer labelled as
  coming from the environment, and Host → Capacity no longer shows unset or
  0 values as "unlimited" where the effective value differs.
- `RIVET_BACKUP_MAX_BYTES` is described as the largest app a backup will
  archive, not a "workspace".

## 1.3.0 - 2026-11-08

### Added

- **Share a bot's Configuration on its own.** The bot's **Access** tab and
  invitation links have a new **Configuration** right next to Console,
  Start / stop, Files and Env vars. It opens the Configuration tab (runtime,
  start command, entrypoint, build command, auto-restart) without giving Full
  admin, so the person cannot rename the bot or change its limits, network or
  backups. The account's role still caps it: it counts when the role has
  "Configuration and startup" (`bots.configure`) or all four basic rights.
  Migration `0065` rebuilds the sharing and invitation tables to allow the new
  right; existing grants are unchanged.

### Changed

- **Generated logos for everything without a picture.** Bots, containers,
  workspaces, sites, accounts and one-click apps that have no logo of their own
  now get a DiceBear picture instead of initials, runtime tags, status dots or
  a generic box or globe: robots for bots, Disco patterns for workspaces,
  shapes for containers and apps, Glass gradients for sites and Thumbs for
  people. Each one is drawn in the browser from the item's ID, so it stays the
  same after a rename and nothing is requested from a third party. Uploaded
  logos and profile pictures, Discord bot avatars and site favicons still take
  priority, and an image that fails to load falls back to the generated one.
  Game servers without a custom logo keep their game's icon.

## 1.2.0 - 2026-11-08

### Added

- **"Configuration and startup" role permission (`bots.configure`).** A
  custom role can now let its accounts open a bot's **Configuration** tab and
  change the runtime, start command, entrypoint, build command and
  auto-restart without also granting console, power, files and environment
  variables. It applies on bots the account owns or has full access to (owner,
  workspace owner or admin, or a full-access share); it never widens a
  partial share. Name, limits, network and backups still need full access, as
  do game servers, containers and site apps. Existing roles keep exactly what
  they could do. Migration `0064` adds the permission to the built-in User
  role, which already had this through its other permissions.

## 1.1.3 - 2026-11-08

### Added

- **Move files and folders in the file manager.** Each row's menu has
  **Move to…**, which opens a folder browser with a destination field that also
  accepts a typed path such as `/lib/core`; missing folders are created. Rows
  can also be dragged onto a folder, the "Up one folder" row or a breadcrumb.
  Every move and rename confirms with **Undo**. Works for bot, game server and
  site-draft files.
- **Rename accepts a path.** Typing `data/.env.example` (or `data/` to keep
  the name) moves the item into that folder, creating it if needed. A leading
  `/` starts at the workspace root and `..` goes up a folder; the dialog shows
  where it will land before you confirm and preselects the name without its
  extension.

### Fixed

- **Moving or renaming no longer silently overwrites a file.** The file API's
  move now refuses a destination that already exists with a 409 and a clear
  message instead of replacing it. Typing a bare folder name in Rename explains
  how to move into that folder instead. SFTP rename behaviour is unchanged.

## 1.1.2 - 2026-11-08

### Changed

- **The landing page covers everything the panel runs.** The public home
  page leads with "Everything you run, riveted to one panel", shows a bot, a
  game server, a Compose stack and a website in its preview, and has new
  **Containers** (one-click apps, Compose stacks, the container terminal) and
  **Websites** (static sites, static builds, web apps, custom domains)
  sections with matching navigation links. Page title, description and footer
  now mention containers and websites.
- **Rewritten README with illustrated headers.** The GitHub README is now a
  guided introduction (what it runs, why people pick it, a quick start, the
  boundaries it does not enforce, and a documentation map) with a hero banner,
  a "what it runs" overview and a "how it fits together" diagram. The images
  and their SVG sources live in `docs/readme/`. Known limitations are unchanged
  and still listed, condensed, under "Honest about the boundaries".

## 1.1.1 - 2026-11-08

### Added

- **Create files inside new folders in one step.** The file manager's
  **New file** dialog accepts a path such as `src/index.js` and creates the
  missing `src` folder along with the file; **New folder** likewise accepts
  nested paths such as `src/lib`. Paths stay inside the current app's files:
  leading slashes, backslashes, `.` and `..` are refused. Renaming still takes
  a single name.

### Changed

- **Packages tab waits for a manifest.** On a bot whose project has no
  dependency manifest yet (`package.json` for Node.js, `requirements.txt` or
  `pyproject.toml` for Python, `Cargo.toml`, `go.mod`), or whose runtime the
  package manager does not support, the Packages tab is greyed out with a
  tooltip saying what to create. Creating the file in Files enables the tab
  without reloading the page; links straight to `?tab=packages` still open it.
- **"Stop the bot to change these settings" moved into the page header.** On
  Configuration, Variables, Network, Services and Settings the warning now sits
  as a compact line beside the power buttons instead of a large banner above
  the section, and no longer repeats its own Stop button.

## 1.1.0 - 2026-11-08

### Added

- **Backups for every site.** Sites built or run from GitHub have a Backups
  tab on the site page (Data → Backups) with the same **Automatic backups**
  on/off switch, manual backups, verify, download and restore as other apps;
  they were already backed up on the panel's schedule. Sites made from
  uploaded or edited files now get backups too: a **Backups** card archives
  the published files on the panel's backup schedule (`RIVET_BACKUP_INTERVAL`,
  only when the site changed, keeping `RIVET_BACKUP_KEEP`) or on demand (up to
  10 manual backups), with its own on/off switch for site admins, download as
  `.tar.gz`, and restore as a new release (the current one stays for
  rollback). Archives live under `RIVET_BACKUP_DIR/sites/` and are removed with
  the site. Migration `0063` adds `sites.auto_backup` and `site_backups`; API:
  `GET`/`POST /api/v1/sites/{id}/backups`, `PUT /api/v1/sites/{id}/auto-backup`,
  `GET …/backups/{backup}/download`, `POST …/backups/{backup}/restore` and
  `DELETE …/backups/{backup}`.
- **One-click apps**: Apps → Containers (also Templates → Apps and New →
  Container → One-click app) has a searchable catalog of self-hosted apps: 25
  apps, Actual Budget, CyberChef, Excalidraw, Flarum, Ghost, Gitea, Gotify,
  Herdr, IT-Tools, linkding, Mealie, Memos, Miniflux, n8n, Navidrome, ntfy,
  PrivateBin, SearXNG, Stirling-PDF, Umami, Uptime Kuma, Vaultwarden, Vikunja,
  Wiki.js and ZeroClaw. Choose an app, give it a name and a web address (or a
  port), and install: its database, admin account, passwords and secret keys
  are set up on the server, and the app page shows an Open button, the sign-in
  values behind Show and the first steps. Apps are reviewed Compose templates
  installed through the normal Compose import, so they run under the same
  container isolation; images are pinned to exact versions. Each app was
  installed, opened, restarted and removed on a test panel before release.
  Migration `0062` adds `stacks.template_id` and the `routable` and
  `cap_add_json` columns of `bot_containers`.
- **Web addresses for containers**: a one-click app installed with a web
  address is a site that forwards to its web container, with the site's
  HTTPS, custom domains and health check. Deleting the site keeps the app;
  deleting the app removes its addresses.
- **Terminal tab** for container apps: an interactive shell (or the app's own
  command, such as Herdr) inside the running container, as the container's
  own user. Owners and app administrators only; every opened terminal is in
  the audit log as `bot.terminal`.
- API: `GET /api/v1/app-templates`, `POST /api/v1/app-templates/{id}/install`
  and the WebSocket `GET /api/v1/bots/{id}/terminal`; stacks gain
  `template_id`, `template`, `url` and `site_id`.

### Security

- Built-in app templates may give a container back a few Linux capabilities
  (only CHOWN, SETUID, SETGID, DAC_OVERRIDE and FOWNER). Pasted Compose files
  and the API still cannot add any; the Docker adapter drops anything outside
  that list, `no-new-privileges` and the read-only root filesystem stay, and
  changing the image to another repository removes them.

### Fixed

- Deleting a stack no longer leaves its Docker network behind. Leaked
  networks used up Docker's address pools (about 30 on a default daemon),
  after which no new stack could start ("all predefined address pools have
  been fully subnetted"). The runner now also removes idle stack networks it
  created; `docs/containers.md` explains how to allow more networks.
- A container whose start fails because Docker no longer finds it (or a
  network it uses) is now recreated on the next attempt instead of failing
  with "no such container" on every retry.
- A container's in-memory writable paths are now owned by the container's
  user, so a non-root image (nginx's cache folders, for example) can write to
  them whatever the owner of that folder in the image.

### Removed

- The panel no longer sets a 48 MiB soft memory limit for itself, and the
  "under 50 MB idle" target is gone from the README, the welcome page, the
  social preview image, the systemd unit (`GOMEMLIMIT=48MiB`) and
  `docs/footprint.md`. Operators who want a ceiling can still set
  `GOMEMLIMIT` or a systemd `MemoryMax`.

### Changed

- Container apps may now set `PATH` and `LD_*` variables (for example
  linkding's `LD_SUPERUSER_NAME`). They stay reserved for bots and other
  language-runtime apps, where they could get around the runtime's command
  allowlist; a container already runs the image and command its owner chose.
  `RIVET_*` stays reserved everywhere.
- **Automatic backups have a clear on/off switch** on each app's Backups tab.
  They stay on by default for new and existing apps; turning them off (with a
  confirmation) stops only the panel's scheduled backups for that app.
  Existing backups are kept, and manual backups and the app's own backup
  schedules keep working. The switch replaces the small "Include in scheduled
  backups" checkbox and still needs app admin access. Panel-wide, setting
  `RIVET_BACKUP_INTERVAL` to `0` turns automatic backups off for every app.
- The Backups tab now says when an app's own backup schedule takes the place
  of the panel's automatic backups, instead of showing a next due time that
  would never run. The backup health response gains `own_schedule`.

## 1.0.5 - 2026-11-07

### Added

- **Containers** (preview module `containers`, on by default): run any image
  from a registry the administrator allows (`RIVET_CONTAINER_REGISTRIES`,
  default Docker Hub, GHCR and Quay) as an app with its own console, files,
  variables, published ports, persistent volumes, backups, schedules and
  limits. New → Container → **Docker image**. An empty command keeps the
  image's own; **Pull again** under Configuration fetches a newer image for a
  moving tag. Containers run as a non-root user with a read-only root
  filesystem and no capabilities; folders an image writes to are declared
  as volumes (kept in the app's files and backups) or small in-memory
  writable paths. Images above `RIVET_CONTAINER_MAX_IMAGE_BYTES` (2 GiB by
  default) are refused after the pull. See `docs/containers.md`.
- **Compose stacks**: New → Container → **Compose stack** imports a
  `docker-compose.yml` (with an optional `.env`) as a stack of container
  apps that reach each other by service name on a private network. A
  preview lists every service with its image, ports, volumes, variables and
  dependencies and every option the panel changes or refuses before
  anything is created; services wait for the ones they depend on before
  starting, and the stack page starts, stops, restarts or deletes them all.
- **Apps** (`/apps`): one list for bots, game servers, containers (with
  their stacks) and websites, with kind filters; the sidebar's Bots, Game
  servers, Sites and Templates entries are replaced by **Apps**, and the old
  `/bots`, `/servers` and `/sites` addresses open the matching filter.
  **New** (`/new`) asks what you are running and lists every way to start.
- Custom roles can be given access to a single extension. Each installed
  extension has its own permission, shown in Administration → Roles under
  **Extensions** as "Use <extension name>" (`ext:<extension id>`).
  Extensions mark the nav items, pages and user routes it opens with
  `"perm": "extension"` (or `"ext:<own id>"`) in their manifest. Built-in
  administrators always hold these permissions, delegated role managers can
  grant only the ones they hold, and the list is empty while the extensions
  module is off.
- API: `/api/v1/containers`, `/api/v1/bots/{id}/container`,
  `/api/v1/stacks` (import with `dry_run`, power, rename, delete);
  `/auth/me` reports `containers` and `site_builds` features; bot responses
  carry `container` settings for container apps.

### Changed

- App pages use one tab registry: the same concept has the same name for
  every kind — **Overview** (was Manage), **Deployments** (was Deploy),
  **Configuration** (was Startup, Build and run), **Variables** (was Env),
  **Services** (was Databases or Add-ons; Modrinth items are Mods or
  Plugins). Pages with more than seven tabs show groups (Overview, Code,
  Configuration, Services, Data, Observability) with the open group's tabs
  in a second row, and Settings and Access behind a gear. A site's web app
  shows the same tabs. Old `?tab=` links keep working.
- The Overview lists bots, game servers and containers and how many
  websites are live, in the same order as Apps.
- The New menu shows only the kinds of apps (Bot, Game server, Container,
  Website) with a link to the New page; account and administration chores
  moved to the New page and Go to. The duplicate "Upload a ZIP" entry (it
  opened the same form as "Empty bot") is merged into **Empty bot**.
- Websites no longer read as static-only: the New menu offers **Website →
  From GitHub** (static files, a static build or a running web app) when
  the panel can build sites, the Websites list shows its GitHub action
  disabled with the reason when it cannot, and the Sites module is described
  as hosting static files, static builds and running web apps.
- Server types are called "Server type" everywhere; "Pterodactyl egg"
  appears only where an egg is imported.
- Headings have a clearer type scale, long explanations wrap at a readable
  line length, and the in-product documentation no longer nests cards.
- The sidebar's **Settings** opens your profile, the first settings page;
  the account menu's second entry is **Appearance**, where it always led.
- Extension pages are served only to accounts that may see a nav item
  opening them. Pages opened by a bot tab or by no nav item behave as
  before. Manifests that name another extension's `ext:` permission are
  refused.
- Workspace limits count container apps with bots.
- Database migration `0061_containers` rebuilds the `bots` table (every
  column is copied; the kind and runtime checks gain `container` and
  `image`) and adds `stacks` and `bot_containers`. Back up before upgrading,
  as with every release; downgrading needs the backup.

### Fixed

- The in-product documentation names the version it ships with instead of
  0.9.0, counts seven runtimes and three site modes, and summarizes 1.0. The
  README, documentation index and implementation status no longer state
  stale version numbers (0.5.0, 0.6.1, 0.9.0); `VERSION` is authoritative.
- Module descriptions no longer promise features that do not exist: LDAP
  (Extended identity), translations (Support and content) and workload
  transfer (Remote nodes). Game servers now mention Steam server types.
- The new-site page no longer says GitHub sign-in is required to build sites
  from repositories; it names the real requirement, the Docker runner.
- A bot's setup checklist no longer asks you to press Start when there is no
  Start button: it says the panel has no Docker runner, or that someone with
  power access has to start it.
- Default-limit descriptions in Administration → Environment no longer say
  administrator-owned workspaces are exempt; only built-in administrators
  are, and other members are bounded in any workspace. The environment
  group "Static sites" is now "Sites".
- Page titles inside a header block (Templates and others) use the page
  title size like every other page.
- `RIVET_MAX_SITES_PER_USER` is documented as the per-workspace fallback
  limit it has been since 0.8.0; `docs/features.md` no longer says remote
  port probing is local-only.

### Security

- `docs/isolation.md` now matches the code: site web apps also mount `/data`;
  game servers publish their allocations on all addresses by default; build,
  install and release commands run through `sh -c`; game server images come
  from blueprints, including imported Pterodactyl eggs, so the
  `blueprints.manage` permission can choose any image the host runs; and all
  site web apps share one routable apps network on which they can reach each
  other. Workspace and node limits are described as application admission
  rules rather than missing. Operators hosting untrusted users should review
  the Game servers and Site web apps sections.
- Container apps add a new exposure: the image's supply chain. The registry
  allowlist is checked at creation and again before every pull; Compose
  imports refuse privileged mode, added capabilities, security options,
  devices, sysctls, host namespaces, the Docker socket and builds. Stack
  networks are internal (no route out). Treat container apps as
  trusted-tenant until egress and disk quotas are enforced.
- Uninstalling an extension removes its permission from every role and API
  client, so reinstalling it (or a different extension with the same id)
  starts with nobody holding it.

## 1.0.2 - 2026-11-07

### Fixed

- Node.js bots no longer get stuck after a dependency version is changed in
  Packages (or by editing `package.json` directly). When `package-lock.json`
  no longer matches `package.json`, `npm ci` refuses to install; the build now
  logs a warning and runs `npm install` once instead, which updates
  `package-lock.json` in the workspace so later builds use `npm ci` again.
  Previously every build failed until the lockfile was fixed by hand. Other
  `npm ci` failures still fail the build. Imported Node projects and Node
  site apps whose build command the panel generated get the same fallback
  for new imports; existing custom build commands run as written.
- A failed npm build now shows npm's error code and reason (for example
  `Invalid: lock file's discord.js@14.27.0 does not satisfy
  discord.js@14.28.1`) instead of the tail of npm's usage text, with a hint
  when `package.json` and `package-lock.json` are out of sync.
- Builds that fail are no longer retried in a tight loop. A build that ran
  and failed waits 15 seconds, then 30, and after failing the same way three
  times in a row stops retrying until the bot is started, restarted or
  edited; the bot's error says so. Previously the same failing build ran
  about five times in 25 seconds and kept going.

## 1.0.1 - 2026-11-07

### Added

- Navigation keeps its place: in browsers with View Transitions, opening a
  bot or game server from a list morphs its row (icon and name) into the page
  header and back, the active section tab and sidebar indicators slide to
  their new item, and the content fades through while the sidebar and top bar
  hold still. Other browsers navigate instantly as before; with reduced
  motion the pieces fade in place instead of travelling.
- Live readings move with the data: Overview capacity numbers and a bot's
  live usage strip roll only the digits that changed, meters glide to their
  new level, status pills change colour smoothly, and work in progress
  visibly runs (the hatched state rail moves, the busy status glyph turns).

### Changed

- Extension review no longer marks permissions as "Sensitive" or "Review".
  It opens with how the exact bundle is contained (where it comes from and
  its SHA-256, its sandbox limits, the internet hosts it can reach, and that
  uninstalling removes everything it stored), then lists permissions grouped
  by what they touch, each with the extension's reason and the safeguard the
  panel enforces on every use. The extensions list shows each extension's
  internet reach instead of a count of sensitive capabilities. The API's
  capability `risk` field is replaced by `area` and `guard`.

### Security

- Database browser reads can no longer change data. A read could switch its
  own PostgreSQL or MariaDB session back to read-write (for example
  `SET TRANSACTION READ WRITE; DELETE …`) and so write without the
  confirmation dialog. SQL reads now run as a separate `rivet_reader`
  database account with only read rights, re-created with a new expiring
  password for every query; writes still run only after confirmation.
- The change-confirmation dialog shows exactly the statement that runs and
  names the app: fields another database kind would read are dropped, and a
  statement too long to show in full cannot be confirmed.
- A custom extension page that loads another document (navigates away) is
  removed, and the panel stops answering it, so code from another address
  can never call the extension's routes.
- Signed public extension requests are accepted once: replayed Discord
  interactions and repeated HMAC deliveries are refused before any extension
  code runs. Page traffic can no longer use up the rate budget of an
  extension's public endpoints.
- Extension HTTPS redirects are held to the first request's rules (port 443,
  no credentials in the address); a manifest can no longer send a secret
  `application_id` setting as a basic-auth user to a host it was not
  allowed for; `bot.identity` on a person's behalf now requires access to the
  bot; and `identity.discord` works only for verified public requests, jobs
  and events, never in a request a signed-in person made.

### Fixed

- Missing spaces in about forty generated sentences across the interface,
  such as "31.0 GiBon this node", "not measured· limit 0.5 cores", "Built in·
  1 sensitive capability" and "stored on the panel.This panel has no…", in
  bot settings, usage, extensions, nodes, status page, support, logs and
  others.
- The Administration and Settings section lists scroll on their own when
  taller than the window, so every section stays reachable, and the wheel
  over them no longer scrolls the page behind; the main sidebar likewise
  keeps its scrolling to itself.
- On phones, rows with an action beside their text (password, passkeys, SFTP
  and automation keys, API clients, extensions, users and others) now move
  the action below the text instead of squeezing the text into a narrow
  column, and panel log lines put the time and level above a full-width
  message.
- Save and apply in Panel settings and Logs and retention is now a sticky
  bar with its own surface (and, for logs, an unsaved-changes note) instead
  of a floating button that covered form fields while scrolling.

## 1.0.0 - 2026-11-07

### Added

- **Extensions** (preview module, off by default; turn it on under
  Administration → Modules). Extensions are signed WebAssembly bundles that
  run sandboxed inside the panel with only the capabilities an administrator
  grants at installation, and can add sidebar pages, bot tabs, bot overview
  cards, scheduled jobs, reactions to bot state changes and signed webhooks.
  Administration → Extensions installs, reviews, configures, upgrades, rolls
  back (the three newest versions are kept) and uninstalls them; a version
  that asks for more capabilities waits for a new review. Uploaded bundles
  must be signed by a publisher key an administrator trusts (revoking a key
  stops the extensions it signed); built-in ones ship with the panel. New
  `extensions.manage` permission for turning extensions on and off and
  changing their settings; installing and trusting keys stay with built-in
  administrators. `RIVET_EXTENSIONS_SAFE_MODE=1` starts the panel without
  running extension code. Writing extensions: `docs/extensions.md`, the Go
  SDK in `extensions/sdk` and the new `rivet-ext` tool (keygen, pack, sign,
  verify, inspect).
- **Discord bot insights** extension: a Discord card on each bot's overview
  with the bot user, application, approximate server count, invite link and
  token state, refreshed every 30 minutes. It keeps the bot's Discord name
  and avatar current and notifies the owner once per token when Discord
  rejects it. It works only on bots someone who manages their variables
  switched it on for, and never sees the token: the panel attaches it.
- **Discord ChatOps** extension: `/status`, `/logs`, `/start`, `/stop`,
  `/restart` and `/deploy` in a Discord server through Discord's signed HTTP
  interactions (no gateway connection). Commands run as the panel account
  linked to the Discord user, with that person's current permissions and only
  the scopes they allowed under the new Settings → Extensions page; changes
  need a confirmation button only that person can press, within a minute,
  once. A ChatOps page in the sidebar shows the endpoint URL and registers the
  commands.
- **Database browser** extension: a Data tab on bots with PostgreSQL,
  MariaDB, Redis or MongoDB add-ons to browse tables, keys and collections
  and run queries. Queries run read-only in a disposable, capability-free
  client container on the bot's private network; a change runs only after
  the exact statement is confirmed in a panel dialog. Queries are logged by
  kind and hash, never by text. Needs permission to manage the bot's
  environment; apps on remote nodes are not supported yet.

- The file explorer can sort a folder by name, size, date modified or type,
  in either direction, with folders first or mixed in. Names sort naturally
  (`file2` before `file10`) and the choice is remembered per browser. File
  listings now include each entry's modification time, which also reaches
  SFTP clients for bots on remote nodes; nodes running an older agent show no
  time until they are upgraded.

### Changed

- The panel binary is about 7 MB larger (the WebAssembly runtime and the
  built-in extensions). With the extensions module off, memory use is
  unchanged; each extension in use adds about 35 MB, or about 115 MB under the
  systemd unit, whose `MemoryDenyWriteExecute` setting forces the slower
  interpreter. Unused extensions are unloaded after ten minutes
  (`docs/footprint.md`).
- `make build` and the container image also build the built-in extensions
  (`make extensions`).

### Security

- Extension code has no files, environment variables, sockets or Docker
  access; memory is capped per extension, every call has a deadline, and
  every host call is checked against the granted capabilities, the acting
  person's permissions, per-bot switches and per-person consent. Extension
  HTTPS requests go only to the hosts the manifest lists, never to private,
  local or metadata addresses. Secret settings are encrypted and write-only.
  Public endpoints verify Discord or HMAC signatures before any extension code
  runs. Custom extension pages run in a sandboxed frame with an opaque origin,
  no cookies and no network, and the panel's own pages now state
  `frame-src 'self'` explicitly.

## 0.9.1 - 2026-11-05

### Changed

- The web interface downloads about a third of what it did. The build now
  writes brotli and gzip copies of every script, stylesheet and page, and
  the panel sends the smallest one the browser accepts, so a typical page
  moves about 120 KB instead of 375 KB. Proxies in front of the panel pass
  the encoded files through unchanged. The binary is about 1.8 MB larger.
- Bot and game server pages load only the code for the open tab. The other
  tabs download when first opened, so these pages fetch about 125 KB of
  script instead of 575 KB and show their first content about 350 ms sooner
  on a phone connection. If a tab's code cannot be fetched, usually because
  the panel was updated while the page was open, the tab offers a reload.
- The smallest reading text is 12px. Section labels, table headers, status
  pills, tags, setting keys and similar small print grew from 11px; only
  decorative initials, keyboard hints and count badges stay smaller.
- The sidebar collapses and expands at once instead of animating its width,
  which reflowed the whole page on every frame.
- With "reduce motion" turned on in the operating system, menus and dialogs
  fade in instead of appearing abruptly, nothing slides or scales, and the
  pulsing live indicators hold still.
- Every two-to-four-way toggle (activity views, support views, time ranges,
  log levels, template filters, module states, editor and repository-source
  tabs) uses one style: the chosen option is a recessed chip. Before, the same
  control appeared in six different looks, including a solid black and a
  solid accent version.
- Text carets, native range and progress controls and scrollbars follow the
  theme and accent instead of browser defaults.
- Toast icons and links use the same state colors as consoles and logs.

### Fixed

- Light-theme state colors meet WCAG AA contrast. The running, warning and
  failed colors are slightly deeper, and the tinted pills and step numbers
  built from them use a paler tint on light surfaces, so "Running",
  "Attention" and "Failed" labels read at 4.5:1 or better on the page canvas
  and in tables. The Teal accent uses the same deeper green. Dark theme is
  unchanged.
- Text on consoles, logs, code samples and the AI change preview is readable
  in the light theme. These surfaces are dark in both themes but used the
  light theme's grey, green, amber and red, which measured about 3:1; they
  now use their own palette at 6:1 or better.
- The phone menu works from the keyboard and with screen readers. Opening it
  moves focus inside, Tab stays within it, Escape or a tap beside it closes
  it, focus returns to the menu button, and the page behind is inert while
  it is open.
- Placeholder text in fields meets 4.5:1 in both themes, including the
  documentation search and the console input.
- The documentation fits phone screens: long variable names wrap, and the
  telemetry and CSS code samples scroll inside their box instead of being cut
  off on the right.
- Top-bar buttons on touch screens accept taps across a 44px-tall area.
- Empty-state headings follow the section they sit in, so screen-reader
  heading navigation no longer jumps a level (for example under Pending
  invitations, Knowledgebase articles and the new server wizard).
- Support and Notifications fit phone screens: the page description no
  longer wraps one word per line beside the buttons, and ticket subjects are
  no longer cut to a few letters.
- "Delete read" on Notifications is disabled when there is nothing to delete,
  matching "Mark all read".
- Ticket priority menus read "Low", "Normal", "High" and "Urgent" instead of
  lowercase values.
- The workspace card's statistics no longer run together or split a value
  over two lines; long bot names show in full on hover.
- Administration → Host no longer jumps while it loads. The usage tiles keep
  their place until the first numbers arrive, instead of a "Collecting the
  first samples" line that was shown during every load and then pushed the
  history charts off screen.

## 0.9.0 - 2026-10-29

### Added

- **The built-in User role is editable.** Administration → Roles opens it for
  built-in administrators: switch resource permissions off or on for every
  account that holds it, and for every invitee given it later, or press
  **Restore defaults**. Changes apply on each account's next request. The
  Administrator role stays fixed and holds every permission; the User role
  cannot be deleted, renamed or edited by a delegated role manager. Accounts
  created by an invitation or by single sign-on get the stored User role's
  permissions. Enforced by the panel application, like every role.
- **Rename workspaces with a permission.** New resource permission
  `workspaces.rename` lets a workspace owner or admin rename the workspace,
  the personal one included. Personal workspaces can now be renamed; the
  stored name shows everywhere (the switcher, lists, create forms) with a
  Personal badge.
- **Manage every workspace without being an administrator.** New
  administration permission `workspaces.manage`: list, rename and delete any
  workspace and manage its members from Administration → Workspaces
  (`workspaces.view` still only reads). A workspace's limits stay with
  built-in administrators and its node pin with `nodes.manage`.
- **Delete a workspace with everything in it.** Administration → Workspaces
  → a workspace → Delete workspace removes its sites, apps (containers,
  files, backups and add-ons) and memberships after you type the workspace's
  name (`POST /api/v1/admin/workspaces/{id}/delete` with `{"confirm": name}`,
  audited as `admin.workspace_delete` with the counts). Personal workspaces
  are refused (delete the account instead), as is a workspace with an app on
  an offline remote node (the message names it, and nothing is changed).
  While removals are still finishing, the request fails with a message to try
  again. Renaming any workspace from Administration is
  `PATCH /api/v1/admin/workspaces/{id}`, audited as `admin.workspace_rename`.
  Members still delete only empty team workspaces.
- **Invitations carry the account's setup.** Besides the address, an
  invitation can set the role (User, a custom role, or Administrator for
  built-in administrators), limits for the invitee's personal workspace
  (built-in administrators only), the node that workspace's new apps go to
  (`nodes.manage`), and a team workspace to join as admin, developer or
  viewer (the inviter must administer it). Expiry is 1 to 30 days (it was 14).
  The setup is applied in the same transaction that creates the account;
  a role, node or workspace deleted in the meantime is skipped. Administration
  → Users lists pending invitations with their setup and who created them, and
  an invitation can be revoked. The register page names the role and the
  workspace being joined, and the invitation email says so too. Creating and
  revoking invitations and registering from one are in the activity log
  (`admin.invite_create`, `admin.invite_revoke`, `account.register`).
  `POST /api/v1/admin/account-invites` takes `quota`, `node_id`,
  `workspace_id` and `workspace_role`; the list returns the setup;
  `POST /registration/preview` returns only `role_name` and
  `workspace_name` beside the address, never limits or nodes.
- **Choose where apps run.** A workspace can be pinned to a node
  (Administration → Workspaces → a workspace → Limits & placement,
  `PUT /api/v1/admin/workspaces/{id}/node`, `nodes.manage`, audited as
  `admin.workspace_node`), and the panel has a default node (Administration →
  Nodes → **Use for new apps**, `PUT /api/v1/nodes/default`, audited as
  `admin.node_default`; `GET /nodes` items carry `default`). A new app goes to
  the node chosen in the form (only `nodes.manage` holders choose), else the
  workspace's pin, else the panel default, else this host. Existing apps stay
  where they are. Creating an app on an offline node is refused with a message
  that names the node. This is a fixed rule, not capacity-based scheduling.
  Web app units stay on this host.
- **Create forms show where the app will run.** With the agents module on,
  accounts that manage nodes see node cards in the bot and game server forms
  (location, local or remote, online state, hostname, memory use, CPU, running
  apps, per-app maximum, Default and Pinned badges), whether or not they are
  administrators. Everyone else sees "Your apps run on …".
  `GET /api/v1/placement?workspace=` answers that for any member without
  telemetry, and the app header shows the node's name to everyone with access.
- **Room in the create forms.** The bot, game server, site and new-site forms
  and an app's resource settings show how much of the workspace's limits is
  left and cap memory and CPU at the smaller of the node's maximum and that
  room. Creating is disabled when nothing is left.
- **Memory and CPU come from presets.** The limits forms pick memory (256 MiB,
  512 MiB, 1 to 32 GiB) and CPU (0.5 to 8 cores) from presets, or a custom
  value with a unit, instead of raw numbers.

### Changed

- **Limit exemption follows the acting administrator, not the workspace
  owner.** A built-in administrator is still never refused by a workspace
  limit, wherever they create, resize, move or transfer. Every other member
  of a workspace is now bounded by its limits even when an administrator owns
  it; before, such members were unlimited. `GET /me/capacity` reports
  `exempt` for the calling account, and the limits views
  (`GET /workspaces/:id/limits`, the admin quota view) never report an
  exemption. After upgrading, members of administrator-owned workspaces are
  bounded by the panel defaults until that workspace gets its own limits.
- Custom roles gain `workspaces.rename` on upgrade, so nobody loses the
  ability to rename workspaces they administer. Invitations and single
  sign-on check the stored User role when deciding what a delegated account
  manager may hand out.
- Creating an app on a node that is offline is refused with a message that
  names the node.

### Fixed

- The dashboard's capacity follows the selected workspace instead of always
  showing the personal one.
- Accounts that hold `nodes.manage` without the Administrator role never saw
  the node choice in the create forms, and it appeared only when more than one
  node existed.
- The in-product documentation named an old version.

### Removed

- The **One bot only** button on the limits forms. Set Bots to 1 and Game
  servers, Web apps and Sites to 0 to get the same result.

Upgrading: database migrations `0057` to `0059` are additive. `0057` writes
the User role's permission list into its role row (every resource permission
plus `workspaces.rename`) and adds `workspaces.rename` to custom roles, so
every account keeps exactly the abilities it had. `0058` adds nullable setup
columns to invitations and `0059` a nullable node pin to workspaces; invitation
links created before the upgrade keep working and carry no setup. Apps are not
moved, and no workspace is pinned or has a default node until an administrator
chooses one. Members of workspaces owned by administrators are now bounded by
the panel's default limits (see Changed); check Panel settings → Default
limits if that matters on your panel.

## 0.8.0 - 2026-10-28

### Changed

- **Limits belong to workspaces, not accounts.** Every member's apps and
  sites in a workspace now count together. Administration → Workspaces → a
  workspace → Limits sets its own limits for bots, game servers, web apps,
  apps in total, sites, memory and, new, CPU cores; a usage bar shows each
  limit. The admin workspace list has a Limits column, and members see their
  workspace's usage and limits under Settings → Workspaces. The panel-wide
  defaults (`RIVET_MAX_BOTS_PER_USER`, `RIVET_MAX_SITES_PER_USER`,
  `RIVET_USER_MEMORY_BYTES`) now apply to each workspace. Refusals name the
  workspace. `GET /api/v1/me/capacity` takes `?workspace=` and reports that
  workspace (the personal one by default). Workspaces owned by administrators
  are exempt.

  Upgrading: database migration `0056` copies each account's limits onto its
  personal workspace and removes the per-account limits table. Those limits
  now cover the personal workspace only; apps the account creates in team
  workspaces count against those workspaces. The defaults also apply per
  workspace, so an account that owns team workspaces can hold more in total
  than before. Lower **Team workspaces per account** under Panel settings →
  Default limits, or set limits on those team workspaces, if that matters on
  your panel.
- Text that covers bots, game servers and web apps now says "app": the admin
  Host, Analytics, Users, Workspaces, Nodes, Logs, Status and Roles pages, the
  dashboard, settings, activity, notification categories and backup
  messages.

- **Simpler administration.** The sidebar groups its 20 sections under
  People, Hosting, Monitoring and Panel; Host and Single sign-on have their
  own icons. Panel settings is ordered General, Sign-in (with a link to
  single sign-on), Email, Limits and AI, and the unverified-email
  permissions sit behind "Advanced". The Environment page collapses less
  common groups and marks `RIVET_MAX_BOTS_PER_USER`,
  `RIVET_MAX_SITES_PER_USER`, `RIVET_USER_MEMORY_BYTES` and
  `RIVET_TELEMETRY_RETENTION` as **Managed** by the page that owns them.
  Values saved for them earlier on the Environment page keep working as the
  fallback. Environment help text says "app" where any app is meant.

- Container images publish sooner after a push: the image builds while the
  tests run and is pushed from the build cache once both pass. Nothing is
  published unless its tests pass. A newer push to a branch cancels the run
  still in progress; release tags always finish.

### Added

- **Default limits** under Panel settings: apps, bots, game servers, web
  apps, sites, memory, CPU and team workspaces per account for every
  workspace, applied at once without a restart. They replace typing
  `RIVET_MAX_*` values on the Environment page.
- **Module switches.** Administration → Modules turns each module Off,
  Preview or On, saves `RIVET_MODULES` and offers a restart, instead of
  editing the raw string.
- Moving an app or a site into another workspace, and transferring an app
  (it lands in the recipient's personal workspace), are refused when that
  workspace has no room. Raising an app's CPU is checked like memory.
- Default limits can be set in the panel (`GET`/`PUT /api/v1/admin/limits`,
  audited as `admin.limits`). They apply at once; the environment variables
  remain the fallback. **Team workspaces per account** (20 when unset, 0 to
  stop users creating team workspaces) bounds how many sets of defaults one
  account can hold.

### Removed

- Per-account limits: Administration → Users → Limits and
  `/api/v1/admin/users/{id}/quota`. The account page links to its personal
  workspace's limits instead.

### Fixed

- The workspace memory figure counted running bots only, without add-ons,
  and disagreed with the limits. It now counts every app's memory with its
  add-ons, the same figure the limits use.
- On the admin Host page, game servers and web apps link to their own pages
  instead of the bot page.
- The dashboard counts web apps against the apps limit.
- Admin Analytics shows a Web apps count and labels web apps as "web app"
  instead of "site".
- Status messages no longer say "The bot crashed" for game servers and web
  apps.

## 0.7.0 - 2026-10-28

### Added

- **Delete accounts.** Administration → Users → Delete account… removes an
  account permanently, after typing its address, with everything it owns:
  bots and game servers (files, backups and databases), sites, the
  workspaces it owns, keys, tokens, notifications, support tickets and its
  quota. The account is signed out at once and the activity log keeps the
  history. Only built-in administrators can delete accounts; administrators
  must be changed to user first, and an account whose team workspace holds
  other people's bots or sites is refused until they are moved out.

- **Per-account quotas.** Administrators can give one account its own limits
  under Administration → Users → the account → Limits: bots, game servers and
  web apps (each counted on its own), apps in total, sites and memory. A set
  field replaces the panel-wide default (`RIVET_MAX_BOTS_PER_USER`,
  `RIVET_MAX_SITES_PER_USER`, `RIVET_USER_MEMORY_BYTES`) for that account
  only; an empty field keeps the default and 0 allows none. **One bot only**
  limits an account to a single bot and nothing else. Stopped apps count
  until deleted. Lowering a quota never stops or deletes anything; it only
  refuses new apps, sites and memory. A bot cannot be transferred to an
  account whose quota has no room for it. Quota changes are recorded in the
  activity log, and `GET /api/v1/me/capacity` now also reports usage by kind
  and the limits that apply. Database migration `0055` adds the
  `user_quotas` table; with no quota rows every account behaves as before.

### Fixed

- Two bot, game server or site creations sent at the same moment could both
  pass the per-account limit. The check now runs in the same database
  transaction as the creation.

## 0.6.1 - 2026-10-14

### Fixed

- The branch of an already linked repository could not be changed: the
  Branch list under Deployments → Repository settings offered only the
  current branch until the repository was picked again. It now lists the
  repository's branches as soon as the settings open (bots, servers and
  sites from GitHub).

## 0.6.0 - 2026-10-14

### Added

- **Sites from GitHub: static builds and apps.** Sites → From GitHub creates a
  site from a repository (private ones through the connected GitHub account)
  and proposes how to host it after reading the branch: **static files**,
  a **static build** (Vite, SvelteKit adapter-static, Astro, Next.js export,
  Nuxt generate) that runs on the server on every deployment and publishes
  its output folder as a release, or an **app**: a server process (Node.js
  and TypeScript with Express, Hono, Fastify, SvelteKit adapter-node,
  Next.js, Nuxt or Astro; PHP and Laravel; FastAPI, Flask, Django; Go; Rust)
  that receives every request for the site's addresses. Pushes deploy
  automatically through a webhook or by polling. Apps get variables, a
  persistent `/data` folder (kept across deployments and included in
  backups), the PostgreSQL/MariaDB/Redis/MongoDB add-ons, logs, an HTTP health
  check that restarts them after three failures, and an optional release
  command (database migrations) that runs before each start. The site page
  gains Deployments, Logs, Variables, Add-ons, Files and Build and run tabs
  for these sites; a failed build keeps the live release. API:
  `POST /sites/analyze`, `POST /sites/from-repo`, `GET /site-presets`,
  `GET /sites/by-app/{app}`, and `POST /sites/{id}/deploy` accepts a commit.
- **PHP runtime** (`php`, FrankenPHP with PHP 8.4), used by PHP and Laravel
  site apps. Composer runs when `composer.json` exists. Because the image's
  binary carries a file capability that cannot run under
  no-new-privileges, the build copies it into the checkout and the app runs
  the copy.
- New settings: `RIVET_APPS_NETWORK` (the Docker network apps run on, default
  `rivetpanel-apps`; a containerised panel joins it at start and Diagnostics
  reports when it cannot), `RIVET_SITES_TRUSTED_PROXIES`,
  `RIVET_SITES_CLIENT_IP_HEADER` and `RIVET_SITES_MAX_BODY_BYTES`.
- **`_redirects` and `_headers` for static sites** (the Netlify / Cloudflare
  Pages formats). Rules are checked when a release is published (a bad line
  refuses the release and names the file and line) and applied when it is
  served: 301/302/303/307/308 redirects, `200` rewrites (for example
  `/* /index.html 200`), custom `404`/`410` pages, `:placeholder` and `*`
  splat matching, and extra response headers per path. An existing file
  wins over a rule unless the status ends in `!`. Headers that would break
  the listener (`Set-Cookie`, hop-by-hop headers, `Content-Length` and the
  like) are refused. Up to 1,000 rules per file.
- **Compressed static files.** Text assets (HTML, CSS, JS, JSON, SVG, fonts
  and similar) of 1 KiB or more are gzipped when a release is published and
  sent compressed to browsers that accept it. A site's own `.br` or `.gz`
  files next to the original (SvelteKit's `precompress`, Vite plugins) are
  preferred, brotli first.

### Changed

- **Static sites are cached properly.** Fingerprinted build output
  (`_app/immutable/`, `_astro/`, `_next/static/`, `_nuxt/` and hash-named
  files under `assets/`) is sent with a one-year `immutable` cache, so
  browsers and Cloudflare stop re-downloading it. Other assets keep a one-hour
  cache and may now be served stale for a day while they revalidate; HTML
  still revalidates on every visit. `_headers` can override any of this.

- **Memory and CPU limits follow each node's hardware.** The largest memory
  and CPU a bot or game server may be given are now the memory and CPU count
  of the node it runs on (the Docker daemon for the panel's own node, the
  agent's report for remote nodes). `RIVET_MAX_BOT_MEMORY_BYTES` and
  `RIVET_MAX_BOT_NANO_CPUS` are optional caps on top and are unset by
  default (previously 4 GiB / 4 CPUs; the example environment file set
  2 GiB). Operators who copied `RIVET_MAX_BOT_MEMORY_BYTES=2147483648` from
  the example should remove it to offer a node's full memory. The new-server
  form shows each node's maximums, lists the node choice above memory and
  CPU, and re-sizes the server when another node is chosen; the memory and
  CPU sliders now reach the maximum (the CPU slider stopped at 3.8 of 4).
- **Players are never sent to the panel's host name.** A game server's
  join address no longer falls back to the host the panel was opened on.
  Without a public address it uses the node's own IP (the address a remote
  node's agent connects from, or the `RIVET_AGENT_ADDRESS` host for the
  panel's node); otherwise the Connect block asks an administrator to set
  one. The panel's host is refused as a node public address. For a name,
  point a DNS-only (not Cloudflare-proxied) record at the node.

- **Migration `0054_web_apps`** rebuilds the `bots` and `sites` tables (to
  allow the `web` kind, the `php` runtime and the `app` site mode) and adds
  release commands, app settings, release commits and app health checks.
  Every row is copied by name and foreign keys are verified before the
  migration commits. Take a backup before upgrading, as for any release.

### Security

- App sites get only headers the sites listener checked:
  `X-Forwarded-For`, `X-Real-IP`, `X-Forwarded-Host` and
  `X-Forwarded-Proto` are rewritten, and incoming values (or the client
  address header) are believed only from `RIVET_SITES_TRUSTED_PROXIES`.
  Request bodies over the site's limit are refused before they reach the app.
- Builds of sites receive no secrets: only variables with public framework
  prefixes (`VITE_`, `PUBLIC_`, `NEXT_PUBLIC_`, `NUXT_PUBLIC_`, `REACT_APP_`,
  `GATSBY_`). A repository can never write into an app's `/data` folder
  (`.rivet-data` entries are skipped when deploying).
- A site's app unit cannot be deleted, given published ports, transferred,
  moved or unlinked from its repository through the bot API, and always runs
  on the panel's own node. Not enforced: isolation between apps on the
  shared apps network, which can reach each other's ports like bots on the
  default network.

### Fixed

- Saving a game server's memory or CPU failed with `command "/bin/sh" is not
  permitted for runtime java`: the save re-checked the server type's
  startup wrapper against the runtime's command list.
- A server saved with more CPUs than its node has (for example 2.3 on a
  2-CPU node) no longer fails to start with Docker's "range of CPUs is from
  0.01 to 2.00": the container gets the node's CPU count instead, and such a
  value can no longer be saved.
- Resource errors now read "memory must be between 1024 MiB and 3712 MiB …
  on this node" instead of raw byte and nano-CPU counts.

## 0.5.0 - 2026-10-05

### Added

- **Former BotPanel installations are recognised, never touched.** At start
  the panel logs a `WARNING` and Administration → Diagnostics (and
  `rivetpanel doctor`) shows "Former installation" when it finds `BOTPANEL_*`
  or `BOTFORGE_*` variables, the former data directory, a former database next
  to its own, or running containers with the former management label (whose
  bots would fight new ones over the same Discord token). New guide
  `docs/upgrading-from-0.4.md` covers stopping the old service, removing its
  containers, moving its data aside, the new SFTP host key and re-creating
  accounts and bots; `docs/deployment.md` gains "Upgrades and rollback"
  (backup first, migrations are forward-only, roll back by restoring the
  pre-upgrade backup with the previous binary).
- **`rivetpanel health`** checks the running panel's `/api/v1/healthz`; the
  container image uses it as its `HEALTHCHECK`, so `docker compose ps` shows
  `(healthy)`.
- **`deploy/container.env.example`**, a container-specific `.env` that keeps
  the image's listen address and data paths. The container guide no longer
  tells people to reuse the systemd example, whose loopback listen address and
  `/etc` key directory made the published port unreachable and lost the key
  created by `keygen`.
- The panel warns at start, and Diagnostics shows "Unencrypted public
  address", when it listens beyond loopback in production while
  `RIVET_PUBLIC_URL` is plain `http://` on a non-local host.

- **JVM arguments for Java game servers.** Every Minecraft type (including
  Velocity) has a **JVM arguments** box on its Startup page, passed to `java`
  right after the heap size as the new panel-provided variable
  `SERVER_JVM_ARGS`. One-click presets, editable afterwards: *Aikar's flags*
  (with the documented large-heap values above 12 GB), *ZGC (Java 21+, large
  heaps)* and *None*; the page shows the server's Java version and warns when
  a preset needs a newer Java. The options are validated strictly by the panel
  on save and again before each start: at most 2 KiB of whitespace-separated
  JVM options (`-XX:…`, `-X…`, `-D…`, `--add-opens=…` and similar,
  `-javaagent:` with a jar inside the server's files) made only of letters,
  digits and `. _ : + = , / @ % -`; `-Xmx`/`-Xms` and heap-sizing `-XX`
  options (the heap follows the memory limit), `-jar`/`-cp`/module paths,
  native agents, `-XX:OnError` and option files are refused with an
  explanation shown under the field. Changes can be made while the server
  runs and apply at its next start; until then the page shows **Restart to
  apply**. Same permission as the server's settings; audited as
  `game.jvm_args` with the preset name, never the options. New built-in
  blueprint revisions carry the setting; existing servers get it with
  **Update** on their Startup page. Velocity's `-XX:+UseG1GC` moved from its
  command line into its default JVM arguments (kept for servers that update).
  Custom and imported blueprints opt in with `startup.jvm_args: true` and
  `{{SERVER_JVM_ARGS}}` in the command (`startup.jvm_args_default` optional);
  `SERVER_JVM_ARGS` is now reserved. New `PUT /api/v1/bots/{id}/game/jvm-args`;
  migration `0053` adds three columns to `bots`.

- **Game servers show how players connect.** The Manage tab of a game
  server starts its side column with a **Connect** block: the join address
  with a copy button (the port is left out when it is the game's default,
  such as 25565 for Minecraft, and the full `host:port` is still copied),
  the query port when the game uses a separate one, and where to paste it
  (Minecraft: Multiplayer → Add Server; Valheim: Join IP; Rust:
  `client.connect`; other Steam games: the Steam server browser). The host
  is the allocation's alias, else its bound IP, else the node's **Public
  address** (Administration → Nodes, also for the local node), else the
  host the panel was opened on; a loopback or private address is shown with
  a note that players elsewhere cannot use it and where to set a public one.
  The servers list and the header strip use the same address. New `GET
  /api/v1/game-hosts` returns `{hosts: {node_id: public_address}}` (public
  addresses only) for any signed-in account.

- **One Templates page for bots, game servers and sites.** The sidebar's
  Templates entry (`/templates`, which used to list bot templates only) now
  has three tabs: **Bot templates** (with Create bot), **Game servers** (every
  server type you may create, built-in Minecraft and Steam types and
  Pterodactyl eggs imported by administrators, marked "Imported", each with
  its game icon, a short description and **Create server**, which opens the
  new-server wizard on that type; administrators also get **Import egg** and
  a link to Server types) and **Sites** (the five site templates with a
  framed, script-free preview, tags, page count and **Create site**, which
  asks for the name and address like the new-site form and publishes the
  template as the first release). One search box filters the page and points
  to matches in other tabs. Tabs and actions follow the enabled modules and
  the account's permissions (`bots.create`, `sites.create`,
  `blueprints.manage`). Sites → New site gained a **Start from** field with
  the same templates, the New menu a "Site from a template" entry, and Go to
  (Ctrl+K) a "New site from …" action per template plus the Templates tabs.
  Old links (`/templates`, `/templates?lang=`) keep working.

- **Site templates.** Five built-in static site starters written for
  RivetPanel ship inside the binary: a landing page, a docs and blog starter,
  a portfolio, a "coming soon" page and a game server community page whose
  status section reads this panel's public status page. `GET
  /api/v1/site-templates` lists them (id, name, description, tags, accent,
  theme, pages, file count and size, `status_widget`, `preview_url`);
  `GET /api/v1/site-templates/:id/preview[?page=]` renders a page as a
  sandboxed, script-free document the panel UI can frame; and `POST
  /api/v1/sites` accepts `template_id` to publish the template (with the site
  name filled in) as the site's first release through the normal release
  path, under the usual `sites.create` permission, site size limits and
  audit entry. A failed seed removes the half-created site. No migration;
  admin-authored site templates are not included yet.

- **Daily log files and a log archive job.** The panel now writes the console
  output of every bot and game server (local and on remote nodes) and its own
  log to one file per day under `logs/` next to the database. At the archive
  time (default 00:00, server time; time and time zone are configurable) each
  finished day is gzipped into `log-archive/<scope>/<YYYY-MM-DD>.log.gz`
  atomically (temporary file, fsync, rename, then the source is removed);
  missed days are caught up after a restart and an interrupted pass never
  archives a day twice. Archives older than the retention (default 30 days)
  and, optionally, the oldest archives beyond a total size cap are deleted.
  Console output is copied every few minutes (default 5) with a per-server
  cursor, so live viewing is unchanged and a capture resumes where it ended.
  Days can be listed and downloaded per server with the same access as its
  console (`GET /api/v1/bots/:id/logs/days[/:date]`) and for the panel log
  with `system.view` (`GET /api/v1/admin/logs/days[/:date]`). Settings, disk
  usage (live, archived and operation logs) and the last run are at
  `GET/PUT /api/v1/admin/log-archive` and `POST /api/v1/admin/log-archive/run`
  (`settings.manage` to change and run, read-only with `system.view`;
  changes and runs are recorded in the activity record). No migration; remote
  nodes need no upgrade (their output streams through the agent as for the
  console). **Administration → Logs and retention** (also in Ctrl+K) edits
  the archive time and time zone, retention, size limit, capture toggles and
  interval and the panel log file, with inline validation against the
  server's bounds; it shows live and archived disk use, build/backup output
  size, the last run and the next one, offers **Run archival now** with a
  confirmation, and lists the panel log's days with downloads. A server's
  Console tab has a **Log history** list: download any archived `.log.gz` and
  view or download the current day.
- **Retention of graph data is configurable** with the same settings: host and
  node telemetry plus bot telemetry samples (hours, default
  `RIVET_TELEMETRY_RETENTION`), analytics 5-minute/hourly/daily rows (default
  3/35/400 days) and status page samples (90-730 days), each within safe
  bounds and applied without a restart; set on the same administration page
  with plain-language help for each value.

- **Game icons.** Server types show a game icon in the new-server flow, the
  game server list, the overview, server pages and Administration → Server
  types (Minecraft, Fabric, Valheim and Steam icons from Dashboard Icons,
  Apache-2.0, and Paper, Folia, Velocity and Purpur icons from selfh.st/icons,
  CC BY 4.0, bundled with the web app; types without an icon of their own use
  their family's icon or a drawn fallback). Attribution and the licences are in
  `web/src/lib/assets/games/`.

- **Usage analytics (migration `0052`).** Bots and game servers have an
  Analytics tab with CPU, memory, network, uptime, crashes and starts,
  workspace size, deployments (succeeded/failed, average duration) and backups
  (succeeded/failed, size) over 1 hour to 90 days, with CSV export.
  Administration → Analytics shows panel-wide totals and trends: accounts,
  bots and servers by kind, resource use, uptime, deployments, backups, top
  consumers, nodes and locations (with `nodes.manage`) and ticket volume and
  first-reply time (with ticket access). New permission `analytics.view`
  (administrators; delegable): delegated viewers and API clients only see
  accounts they could manage and those accounts' bots; scoped API clients
  cannot open the overview. The panel samples bots once a minute (Docker or
  the agent, at most 100 running bots per pass) and stores 5-minute rows for
  3 days, hourly rollups for 35 days and daily rollups for 400 days in new
  tables `bot_usage`, `node_usage` and `usage_marks`; deployment and backup
  counts are taken from the operations history and survive its pruning. No
  agent protocol change and no new web dependency (the existing chart
  component is reused).
- **Steam game servers (SteamCMD).** New built-in server types for Valheim,
  Rust and Project Zomboid, installed and updated from Steam with an
  anonymous SteamCMD login in a separate install container (no Steam
  credentials are ever asked for or stored). Blueprints gain an
  `install.steamcmd` step (app id, optional beta branch, validate, time limit
  and a size watchdog), stop signals (`stop_signal: SIGINT`), consecutive
  port allocation (`ports.contiguous`), `SERVER_PORT_1`…`SERVER_PORT_10` for
  additional ports, INI config edits and the Steam A2S status query (players,
  name, map, version on the query port; local nodes only). Install scripts
  now see the server's declared variables. Running these games is subject to
  Steam's and each game's terms. See `docs/game-servers.md`.
- **Pterodactyl egg importer.** Administration → Server types → Import
  Pterodactyl egg converts a PTDL_v1/PTDL_v2 egg into a blueprint draft
  (images, startup, stop, variables and validation rules, install script,
  properties/INI/file config edits) and lists everything it could not map as
  warnings; the administrator reviews and edits the YAML before saving it as a
  custom server type. Eggs are untrusted: at most 512 KiB, nothing they link
  to is fetched, and their install scripts run only in the sandboxed install
  container as the unprivileged server user. Requires `blueprints.manage`.
- **In-panel notifications (migration `0048`).** A bell in the top bar shows
  the unread count (polled every 30 s while the tab is visible) and the latest
  notifications; `/notifications` lists, marks read, deletes and clears them.
  They come from the existing event paths: bot crashes and heartbeat alerts,
  deployments, backup failures, node agents offline for 2 minutes and back
  (accounts that manage nodes), sharing/transfers/workspace membership/accepted
  invitations, announcements and support tickets. Settings → Notifications
  turns each category on or off in the panel and by email. Each account keeps
  at most 200 notifications for 90 days. Only browser sessions can read the
  inbox (API clients are refused). See `docs/support.md`.
- **Support tickets (migration `0049`).** Support in the sidebar opens tickets
  (subject, category, priority, optionally a bot or server you can access),
  with threaded replies, statuses (open, pending, resolved, closed), staff
  assignment, internal staff notes never shown to the requester, notifications
  and email on replies, and an activity record. New permissions:
  `tickets.create` (built-in User role), `tickets.view_all` and
  `tickets.manage` (administrators; delegable through custom roles, limited
  to requesters the staff account outranks). Requesters only ever see their
  own tickets. No attachments.
- **Knowledgebase / help center (migration `0050`).** Staff with the new
  `kb.manage` permission write Markdown articles in categories
  (Administration → Knowledgebase) with draft/published state, ordering and
  per-article visibility: public, signed-in accounts, or support staff only.
  `/help` lists and searches what each reader may see; public articles are
  readable without an account only when the administrator turns on the public
  help center. The new-ticket form suggests related articles while the
  subject is typed. Markdown is rendered as text (raw HTML is shown, never
  run) and links other than `http(s)://` and panel paths are refused when
  saving. Changes are recorded in the activity log.
- **Public status page (migration `0051`).** With the new `status.manage`
  permission, Administration → Status page publishes `/status` (and
  `GET /api/v1/status`): chosen components (the panel, nodes, bots or game
  servers) under public names, states derived automatically from the panel,
  node connections, bot state and health checks, manual incidents with an
  update timeline, scheduled maintenance windows, and 90 daily uptime bars
  from 5-minute samples (90 days kept). The public view never includes
  internal ids, names, owners, addresses or errors, answers "not found" while
  disabled, and is rate-limited per client address. Subscriber notifications
  are not included yet.
- **Announcements to the notification inbox.** Administration → Announcements
  can post an announcement (as plain text) to the audience's inbox, with or
  without email, so it works on panels without Mailgun.

- **API clients (migration `0045`).** Settings → SFTP and API keys → API
  clients creates `rvc_` bearer tokens that use the same API as the panel,
  carrying only the permissions you choose from the role catalog (never more
  than your role holds; re-checked against your current role on every
  request), optionally limited to some bots and workspaces, with an expiry of
  up to a year or none. Tokens are shown once and stored hashed; last use is
  recorded; creation, revocation, changes made with a client and refusals are
  in the activity log. Administration → API clients lists every account's
  clients and lets account managers revoke them. See `docs/auth.md`.
- **Single sign-on with OpenID Connect (migration `0046`).** Administration →
  Single sign-on adds any OpenID Connect provider (issuer discovery checked on
  save, client secret stored encrypted). Sign-in uses PKCE, state and nonce
  and verifies the ID token's signature, issuer, audience and expiry. An
  identity links to an existing account automatically only when the provider
  says the address is verified (and never to accounts with administration
  permissions); otherwise people sign in another way and connect the provider
  under Settings → Connected accounts. Optional sign-up gives new accounts a
  chosen role (never Administrator). Two-step sign-in still applies.
- **Passkeys (migration `0047`).** Settings → Security → Passkeys registers,
  renames and removes passkeys (current password required to add). The sign-in
  page offers passwordless passkey sign-in, and accounts with two-step sign-in
  can use a passkey instead of the code. Passkeys need the panel address to be
  a host name.
- **Custom roles with named permissions (migration `0044`).** Administration
  → Roles creates roles from 25 permissions (13 for bots, servers, sites and
  workspaces, 12 for parts of the administration such as accounts, nodes,
  server types, allocations, panel settings, announcements and host
  monitoring). The built-in Administrator and User roles are kept unchanged as
  system roles, and existing accounts keep their behaviour. Roles are assigned
  on the Users page (or when adding a user) and apply on the account's next
  request. A custom role can delegate parts of the administration without
  making someone an administrator; delegates can never grant more than they
  hold. See `docs/permissions.md`.
- **Email verification.** New accounts confirm their address with a one-use
  link from Settings → Profile (sent automatically after registering from an
  invitation when email is set up); existing accounts and GitHub/Discord
  sign-ups count as verified. Changing your own address now needs your
  password and takes effect only when the new address is confirmed; the old
  address is notified. Administration → Panel settings can withhold chosen
  permissions from unverified accounts (off by default), and account managers
  can mark addresses verified by hand on panels without email. The Users page
  shows each account's role and verification state, and account managers can
  change an account's address there (it then needs verifying again).

- **Remote execution nodes (preview, migration `0042`).** The new
  `rivet-agent` binary enrolls with a one-use token, connects outward over
  mutually authenticated TLS, and runs assigned bots and Minecraft servers on
  its own Docker host. Lifecycle, console/stdin, live container statistics,
  files and Minecraft status queries route through the authenticated node
  connection. Administration → Nodes manages locations, enrollment commands,
  connection/capability state, public addresses, drain/enable state,
  certificate revocation and deletion; administrators can choose a node when
  creating an empty bot or game server. Manual, scheduled and pre-restore
  safety backups now stream remote workspaces into panel-managed backup
  storage; restore keeps the old remote workspace journaled until the panel
  confirms its database update. This advances the preview agent protocol to
  version 2, so existing agents must be upgraded with the panel. Release
  archives and container images now include the agent, with a systemd unit
  and installer documented in
  `docs/agents.md`.

- **GitHub deployment for bots on remote nodes (agent protocol 3).** A bot
  assigned to a connected `rivet-agent` node can link a public or private
  repository, deploy manually, and receive webhook or polled auto-deploys.
  The panel downloads the bounded (1 GiB) tarball and streams it to the
  assigned agent over the mutually authenticated node connection; it is never
  unpacked on the panel host. The agent validates and stages the whole
  archive, the panel re-checks that the bot still exists and that its
  repository link and node are unchanged, and only then does the agent swap
  the files. The previous files stay in the agent's journal until the panel
  has recorded the commit; a failed database update rolls them back, and a
  confirmation that never arrives (or an agent that crashes mid-swap) rolls
  back on the node. Deploys to an offline node are refused with a clear
  message, and polling waits until the agent reconnects (a webhook push
  delivered while the node is offline is recorded as a failed deployment).
  Administrators can now choose a connected node when creating a bot from
  GitHub. Remote restores and deployments share one transaction lifecycle.
  **The agent protocol advances to 3: upgrade the panel and every
  `rivet-agent` together**; an older agent is refused at connection time.
- **GitHub publish and push for bots on remote nodes (agent protocol 4).**
  Publish to a new repository and Push to GitHub now work for bots on a
  connected `rivet-agent` node. The node selects the files with the same
  `.gitignore`, dependency/metadata and `.env` exclusions and the same limits
  as local publishing (5,000 files, 200 MiB, 25 MiB per file); the panel reads
  only those files over the authenticated node connection, never copies the
  workspace to its own disk, and records the pushed commit so its webhook does
  not redeploy. Offline nodes are refused before a repository is created or a
  push is queued. **The agent protocol advances to 4: upgrade the panel and
  every `rivet-agent` together**; an older agent is refused at connection
  time.
- **Package manager and AI file tools for bots on remote nodes (agent
  protocol 5).** The visual package manager now lists and edits
  `package.json`, `requirements.txt`, `pyproject.toml`, `Cargo.toml` and
  `go.mod` on the bot's connected `rivet-agent` node. Each edit is written
  only if the manifest is still the version that was read; if someone changed
  it meanwhile the edit is refused with a "reload and try again" conflict
  instead of overwriting their change. The AI assistant's list, read, search,
  propose-change and Undo tools now work on remote bots with the same
  protected paths, 1 MiB per-file and per-run limits and secret redaction as
  local bots: a change is checked against the file revision the assistant
  read, swapped on the node through the same journaled transaction as remote
  restores and deployments, and kept reversible until the panel has recorded
  it; if the node never confirms, the change is rolled back and shown as not
  applied. Neither feature reads or writes the panel's own disk for a remote
  bot, and both are refused with a clear message while the node is offline.
  Isolated AI diagnostics remain local-only and are now refused for remote
  bots instead of running against the panel's copy. **The agent protocol
  advances to 5: upgrade the panel and every `rivet-agent` together.**
- **Template bots on remote nodes.** Administrators can now create a bot from
  a template on a connected `rivet-agent` node. The template files are
  written on that node in one create-only transaction through the agent's
  journal and committed only as the last creation step; if the node refuses
  the files or the commit cannot be confirmed, the change is rolled back and
  the half-created bot is removed through the agent's normal purge instead of
  being left behind looking healthy. Offline nodes are refused before
  anything is recorded, and nothing is written to the panel's own disk. The
  New bot page now offers connected nodes for templates. No protocol change
  (still 5).
- **Modrinth plugins and mods for game servers on remote nodes.** Installing
  from the Plugins/Mods page now works for a server on a connected node. The
  panel downloads the file into a temporary file, verifies the CDN allowlist,
  the 256 MiB limit, the declared size and the published SHA-512 over the
  whole file, and only then streams it to the node, which writes it
  atomically; the temporary file is removed immediately and nothing is
  written to the panel's copy of the server. Offline nodes are refused before
  downloading. No protocol change (still 5).
- **SFTP for bots and game servers on remote nodes.** The SFTP folder of a
  server on a connected `rivet-agent` node now lists, downloads, uploads,
  renames, creates and removes its files on that node. The panel still signs
  the user in, checks the files permission on every operation, applies the
  per-file size limit (`RIVET_SFTP_MAX_FILE_BYTES`) and pauses changes while a
  deployment or restore holds the server; the node's filesystem layer keeps
  every path inside the server's directory. Transfers pass through a private,
  already-deleted temporary file on the panel: an upload is sent to the node
  in one atomic write when the client closes the file (a write that only
  changes part of a file is refused if someone changed the file meanwhile),
  and an upload that hit the size limit is never sent. Remote listings show no
  modification times. A server whose node is offline answers with a clear
  "node is offline" error. No protocol change for SFTP.
- **Add-on states and logs for bots on remote nodes (agent protocol 6).** The
  Add-ons tab now shows the state, health and last log lines of database
  add-ons that run next to a bot on a connected node, read from that node's
  Docker through the agent (at most 500 lines and 1 MiB per request). The
  panel never asks its own runner about a remote bot, and add-on logs are
  refused with a clear message while the node is offline. **The agent
  protocol advances to 6: upgrade the panel and every `rivet-agent`
  together**; an older agent is refused at connection time.
- **Remote nodes are feature-complete (agent protocol 7, migration
  `0043`).** The AI assistant's isolated diagnostics (`run_diagnostic`) now
  work for bots and game servers on a connected node: the node checks the
  command against its own allowlist, copies a safe snapshot of the server's
  files and runs the same offline, resource-limited container on its own
  Docker (at most two at once per node); approvals, run limits and secret
  redaction stay on the panel. Agents report CPU, memory, load and the disk
  of their server volume: the panel records it for node charts, shows the
  node's free disk in a remote server's live stats (instead of the panel's)
  and refuses to stage a restore, GitHub deployment, AI change, template or
  large file (1 MiB or more, such as a Modrinth download or SFTP upload) when
  the payload plus 256 MiB would not fit on the node. A GitHub push that
  arrives while the server's node is offline is now remembered and deployed
  (the newest commit, once) when the agent reconnects; the Deploy tab shows
  the waiting push, and a push whose repository link changed meanwhile is
  dropped. Add-ons chosen when creating a server on a remote node are checked
  for that node before anything is saved; PostgreSQL, Redis, MongoDB and
  MariaDB run on agent nodes even when the panel has no Docker runner, and
  their data is deleted on the node when an add-on is removed or attached
  again. **The agent protocol advances to 7: upgrade the panel and every
  `rivet-agent` together**; an older agent is refused at connection time.
- **Busy ports are detected on remote nodes (agent protocol 8).** A game
  server created on, or given another allocation on, a `rivet-agent` node no
  longer receives a port that is already bound on that node (for example by
  another Minecraft server outside the panel): the agent bind-tests the
  candidate ports and the panel skips busy ones; if the node cannot answer,
  the allocation is refused rather than guessed. Starting a stopped remote
  game server whose port has since been taken is refused with the port and
  the reason instead of failing inside Docker on the node. The probe is a
  check, not a reservation, so a start can still fail if something binds the
  port in between. **The agent protocol advances to 8: upgrade the panel and
  every `rivet-agent` together**; a protocol 7 agent is refused at connection
  time with a version message.
- **Minecraft servers (preview, migration `0040`).** A new Game servers
  section creates and runs Minecraft Java servers next to Discord bots: Paper,
  Purpur, Vanilla, Fabric, Forge, NeoForge, Folia and the Velocity proxy. Pick
  a version from the provider's list, accept the Minecraft EULA and start. The
  first start downloads the server software from the official source and
  verifies its published checksum, picks the Java version the Minecraft
  release needs, and runs the Forge/NeoForge installer in a container. Game
  servers share the console, files, SFTP, backups, schedules, sharing and
  workspaces of bots. Stopping sends the server's own `stop` command and waits
  for the world to save. The server page shows the join address, players,
  version and message of the day; Startup changes settings, the version (which
  reinstalls the server software but keeps worlds) and the Java image.
- **Minecraft Players, Properties and Plugins/Mods pages.** Manage operators,
  the whitelist and bans and kick or ban online players; edit the common
  `server.properties` settings without touching the rest of the file; search
  Modrinth for plugins or mods that fit the server's loader and Minecraft
  version and install them with SHA-512 verification (migration `0041`
  records the installed version).
- **Task-chain schedules and console commands.** A schedule can run up to 20
  steps in order (console commands, start, stop, restart, kill, backup) with
  waits between them, for example a warned restart that announces it in chat,
  saves the world and restarts. Console commands can also be sent through the
  API (`POST /api/v1/bots/{id}/command`).
- **Archives in the file manager.** Download a folder (such as a world) as a
  zip, compress files or folders into a zip, and extract `.zip`, `.mrpack`,
  `.tar.gz`, `.tgz` and `.tar` archives already in a server's files. Extraction
  is staged (a rejected archive changes nothing), refuses links, absolute and
  `..` paths, and caps entries (200,000), total size (8 GiB), file size (4 GiB)
  and the zip compression ratio (200x).
- **Allocations.** Game servers get IP:port allocations published for TCP and
  UDP. New servers use a node's free pool ports, or the next free port from
  the type's default (25565), checked against other allocations, published bot
  ports and programs on the host. Administrators manage the pool and the
  addresses shown to players under Administration → Allocations; owners add
  ports and choose the primary one on the Network tab.
- **Server-type blueprints.** Game servers are defined by versioned YAML
  blueprints with immutable revisions. Built-in types update with RivetPanel
  without changing existing servers until their owner updates them.
  Administrators can hide, export and import blueprints under Administration →
  Server types (`docs/game-servers.md`).

- **Preview 1 node bootstrap foundation** (migrations `0038` and `0039`). Nodes now
  belong to locations and can declare the outbound `agent` transport. The
  database records agent protocol/certificate state and retains idempotent,
  deadline-bound commands until an agent acknowledges them, including safe
  replay after an interrupted connection. Operators can create, list and
  revoke single-use hashed enrollment tokens with `rivetpanel agent-token`.
  With `agents=preview`, a rate-limited enrollment endpoint validates an
  Ed25519/P-256/P-384 CSR and returns a 30-day, client-only certificate bound to
  the token's node identity; CSR subjects and SANs are ignored and the private
  key stays on the agent. The dedicated CA lives under
  `RIVET_KEY_DIR/agent-ca`. This bootstrap foundation is now used by the remote
  execution and certificate-lifecycle support described above.
- **Agent enrollment recovery.** `rivetpanel agent-token reissue NODE_ID`
  atomically replaces the previous token for a node that has no current
  certificate, and
  `rivetpanel agent-token discard NODE_ID` deletes such a placeholder node with
  its token. Both refuse enrolled nodes; `discard` also refuses nodes that own
  workloads.
- **Agent CA in installation backups.** `rivetpanel backup --include-keys` now
  includes the agent certificate authority (`keys/agent-ca/`, checksummed in
  the manifest) and `rivetpanel restore --restore-keys` restores it. Restore
  refuses to replace an existing CA without `--force`, and backups refuse an
  incomplete CA.

- **Preview module registry.** `RIVET_MODULES` accepts comma-separated
  `key=off|preview|stable` overrides, and authenticated clients can inspect the
  effective catalog through `GET /api/v1/modules`. Planned remote-node, game
  server, extended identity and support modules remain off until an operator
  explicitly enables them. The `extensions` entry is a backlog placeholder
  (not scheduled) with no routes or code behind it. Proxmox virtual machines
  are not planned and have no catalog entry.

- **Deploy any public GitHub repository without a GitHub connection.** New bot
  → Deploy from GitHub now has *Paste a link* (owner/name, a GitHub URL, or a
  `/tree/<branch>/<folder>` link) next to *My repositories*, with a repository
  card (description, stars, language, license). The bot's Deploy tab accepts
  pasted repositories too. A GitHub connection is still used when present
  (private repositories, higher rate limit).
- **Auto-deploy by polling** when no webhook can be installed (someone else's
  repository, no GitHub connection, or no public panel address): the branch is
  checked every five minutes and each new head is deployed once.
- **Start after the first deployment** for new GitHub bots, so they no longer
  stay stopped until the files arrive.
- **Analyze repository** in the creation flow: verified recipes for
  Red-DiscordBot and YAGPDB (offered as one-click *Popular open-source bots*),
  otherwise detection of the language, start command, build command (TypeScript,
  Yarn/pnpm, Go `cmd/<name>`, Maven/Gradle, Pipenv/Poetry), variables (from
  `.env.example`-style files and the code, with descriptions and secret flags),
  databases (client libraries, Prisma, docker-compose images), Dockerfile hints
  and resources, optionally **refined by the AI** provider. Suggestions only
  prefill the form and are validated again when the bot is created.
- **Add-ons**: PostgreSQL 17, Redis 7, MongoDB 7 and MariaDB 11 next to a bot,
  chosen at creation or on the new **Add-ons** tab. Each runs hardened like a
  bot, on a private per-bot network **without internet access** that only the
  bot reaches, by host name; the bot gets `DATABASE_URL`, `REDIS_URL`,
  `MONGODB_URI`, `MYSQL_URL` and friends automatically, generated passwords are
  sealed, the bot starts only after its add-ons are healthy, and add-on memory
  counts toward memory budgets. The tab shows state, health, data size, the
  connection variables and the add-on's log (migration `0036`). Add-on data is
  not included in backups.
- **`${NAME}` references in bot variables**, expanded when the container
  starts, for example `YAGPDB_PQPASSWORD=${POSTGRES_PASSWORD}`.
- **Custom build commands** (Startup → Build): shell commands that replace the
  language's default build step, run in the existing build container without
  the bot's variables (migration `0036`).
- **Logos for bots and sites** (migration `0037`): upload a custom logo (cropped
  and resized in the browser); bots otherwise show their Discord avatar, which
  **Get avatar from Discord** now fetches with the bot's own token (no SDK
  needed); sites otherwise show their release's favicon, or their bot's logo.
  The sites list shows site icons.

- **Email through Mailgun** (`docs/email.md`), off until an administrator
  configures it in Administration → Panel settings → Email (Mailgun) or with
  `RIVET_MAILGUN_API_KEY`, `RIVET_MAILGUN_DOMAIN`,
  `RIVET_MAILGUN_REGION` (`us` or `eu`) and `RIVET_MAIL_FROM`. The key is
  stored encrypted and never shown again; values in the environment file win
  and show as read-only. **Send test** checks the key, region and the domain's
  DNS verification and sends one message, with plain-language errors.
- **Forgot your password?** on the sign-in page: an emailed one-use link that
  expires after an hour, replaces any earlier link, and signs the account out
  everywhere when used. The request answers identically for unknown and
  disabled accounts, so it cannot be used to discover accounts, and the token
  travels in the URL fragment. It appears only when email and the panel address
  are both set (migration `0033`).
- **Invitation emails**: tick "Email the link to this address" when inviting a
  user. The invitation and its link are always created and shown; if the email
  cannot be sent the dialog says why.
- **Bot alerts by email** to the bot's owner, for the events that already post
  to Discord (crash, deploy, backup, stopped reporting). Switch it off in
  Settings → Profile → Email.
- **Security notices** by email when a password is changed or reset, or
  two-step sign-in is turned on or off. These cannot be switched off.
- **Announcements** (Administration → Announcements): write HTML news or a
  policy update, preview it in a sandboxed frame, send yourself a test (required
  before sending), then email every enabled account or administrators only. A
  *notice* reaches everyone in the audience; *news* skips accounts that turned
  off "Email me news and announcements" in Settings → Profile (migration
  `0034`). Messages go out in batches of up to 100 so each person sees only
  their own address, with a plain-text alternative, a footer saying why they
  received it, and scripts, frames, forms and event handlers stripped. Limits:
  80 KB of HTML, 1,000 recipients, one at a time and one a minute (tests
  exempt). Nothing is stored: no drafts, history or queue.
- Activity record entries for test emails, announcements, news and alert-email
  changes and password resets.
- **Change a site's address.** A site's Settings now edit its address
  (`<name>.<sites domain>`), and `PATCH /sites/{id}` accepts `slug` and
  `domain_id`. The move is immediate: the old address stops working and
  another site can take it, while verified custom domains keep working.
  Addresses follow the same rules as at creation and must be free on the
  chosen sites domain.
- **Several sites domains** (`docs/sites.md`). A site can live under any
  enabled sites domain, and a name is unique per domain, so
  `docs.sites.example.com` and `docs.pages.example.net` can be different
  sites.
  - Add domains with `RIVET_SITES_DOMAINS` (comma-separated, trusted).
  - Or add them at runtime in Administration → Sites and domains → Sites
    domains. These serve only after a `_rivetpanel-domain` TXT record proves
    control, and are re-checked every six hours.
  - Administrators choose the primary domain (the default for new sites), turn
    domains off, move every site from one domain to another (all or nothing),
    and remove unused ones.
  - The New site dialog and a bot's Public page let the creator pick the
    domain.
  - The panel's host, its parent domains and subdomains, overlapping sites
    domains, and custom domains under a sites domain are refused.
  - The reverse proxy still needs a route and a certificate for every sites
    domain. The guide shows a Traefik catch-all route and the Cloudflare
    origin-certificate steps.
- Activity record entries for sites-domain changes.

### Changed

- `compose.yaml` mounts the host directory `/var/lib/rivetpanel` instead of the
  `rivetpanel-data` named volume (see Fixed). The image keeps running as root
  inside its container, now documented with the reason (it hands workspaces to
  the bot user and drives the root-equivalent Docker socket), and the systemd
  unit is described as "RivetPanel: Discord bot and game server hosting panel".

- **Idle memory is back down: about 37 MiB instead of 43–45 MiB.** A fresh
  idle panel (production build, default modules, no bots) measured 43.0–45.2
  MiB RSS (20.6–22.9 MiB anonymous) and now 36.6–38.6 MiB (14.4–16.4 MiB
  anonymous) over three starts each; after a login and one running Node.js
  bot 42.3 → 39.5 MiB; with a running Velocity server 48.8 → 43.7 MiB. The
  panel now keeps its own heap out of transparent huge pages (on hosts with
  THP `always` the kernel had doubled the resident heap; setting `disablethp`
  in `GODEBUG` leaves this to the operator) and hands startup garbage back
  before listening; built-in regular expressions are compiled on first use
  instead of at start; the ~20 rate limiters share one store whose single
  cleanup goroutine runs only while it holds entries (previously one goroutine
  per limiter, each waking every second); the pruning jobs run from one
  goroutine; the in-memory panel log grows as lines arrive; UI files are
  streamed instead of copied into memory per request; and the Java-version
  check of a downloaded server jar no longer allocates a decompressor per jar
  entry (about 1 GB of short-lived allocations per Velocity install). Idle
  goroutines: 53 → 31. Not changed: binary pages (22–24 MiB, they follow the
  binary size), about 1 MiB per SQLite pool connection
  (`RIVET_DB_MAX_CONNS`), and the Argon2id login peak, which still reaches
  about 55 MiB for a moment. Details and method in `docs/footprint.md`.

- **Every icon now uses the new rivet logo.** The PNG favicons, `favicon.ico`,
  the iOS touch icon, the Android maskable icon and the social preview image
  were still the old design; they are regenerated from the new mark, and the
  preview image now mentions game servers. Ready-to-upload app icons for the
  GitHub OAuth app (512 px) and the Discord application (1024 px) are in
  `docs/branding/`. The one-off icon generator under `web/assets-src/` was
  removed; `web/static/favicon.svg` is the master logo.

- **Compact menus, section tabs and usage strip.** Every dropdown and
  context menu (account, row actions, Help & resources, a tab bar's "More",
  workspace switcher, the New menu) uses one compact style: 13px text,
  30px rows (36px on touch screens) and content-sized width. The signed-in
  e-mail is a caption, short hints such as shortcuts sit on the same line
  and longer ones (for example Kill's) become the tooltip; a disabled item
  still shows its reason underneath. The New menu and the Go to palette are
  tighter. A bot or server page's section tabs are smaller and share the
  whole row, moving into "More" only when they do not fit. The usage strip
  under the page header spreads across the full width (three columns, two on
  phones, when narrow), the Address item shows the full `host:port` like the
  Connect block, and Players reads **Offline** while the server is stopped.

- **Game servers no longer have a Health tab; notifications moved to
  Settings.** A game server's health is its process state plus the game
  query (players, latency and version in the header); the bot-only SDK
  heartbeat and TCP/HTTP probe are gone for game servers, and the API now
  refuses a probe for a game server (`PUT …/health-probe` → 400), returns it
  as disabled, never runs a stored one and ignores heartbeat rules and the
  deployment choice for it. Crash alerts still work for game servers. Both
  bots and game servers now choose notifications under **Settings →
  Notifications** (same `PUT /api/v1/bots/{id}/alerts` backend): the copy
  says they reach the owner's account (bell, email, the Discord channel the
  owner connected) and not a Discord bot; game servers offer crashes
  (including failed installs and starts) and backup failures in server
  wording. Bots keep the Health tab for the heartbeat and probe only; old
  `?tab=alerts` links of a game server open Settings.
- **Bot-only leftovers removed from game server pages.** Access
  permissions, Backups (server settings instead of environment variables, no
  `node_modules`), Schedules, Databases, Files, Settings (logo without the
  Discord avatar button, server wording, delete returns to Servers),
  Analytics (no deployments), status texts and the AI prompt now speak of
  the server. Operations of a game server are called **Installation** /
  "Installing" instead of Build (`bot_kind` is added to operation
  responses) and link to `/servers/…`; the command palette offers only a
  server's own sections. Bot ports (`PUT …/ports`) are refused for game
  servers, which publish their allocations. The Startup tab of a game server
  is open to accounts with "Change server settings" (its variables), as the
  API already allowed.
- **Host ports in use are skipped and reported, not crashed into.** New
  game servers, added ports, Pick a free port and the allocation pool skip
  ports that any running Docker container publishes (another panel or any
  other tool, seen through the Docker API even when published without a
  userland proxy) as well as pool ports taken since they were added.
  Administrators adding pool ports get busy ports skipped and listed
  (`skipped` in the response). A start onto a taken port is refused with
  "Port N is already used by container X. Choose another port in Network or
  stop that container."; when Docker itself reports "port is already
  allocated" or "address already in use" the bot or server shows **Port in
  use** (`state_reason: port_conflict`) and is not retried, not counted as a
  crash and not alerted until Start again or a changed port. A game server
  offers **Pick a free port** (`POST /api/v1/bots/{id}/allocations/pick-free`),
  which moves its primary allocation to the next free port and starts it
  again if it was meant to run. Remote nodes' port probe also reports
  Docker-published ports (no protocol change; still agent protocol 8).

- **Manage and Overview are one tab.** A bot's or game server's **Manage**
  tab now shows the console (a little shorter) with the status, the setup
  checklist, recent activity and log history below it, and a narrow side
  column with the source, backups and details; phones get one column,
  console first. `?tab=overview` links open Manage. Game servers say
  "Server ID" and show their server type and installed version (for example
  Paper 1.21.11) instead of "Uploaded files", activity reads "when it
  started" instead of "when the bot started", and the players field in the
  header uses the same state words as the status badge instead of saying
  "Starting" for a running server whose game has not answered yet. Bot
  DTOs gained `installed_version` for game servers.
- **Add-ons are now called Databases** in the interface and documentation
  (PostgreSQL, Redis, MongoDB and MariaDB). Plugins and mods stay a
  separate tab. API paths are unchanged.

- **Public pages follow the new design.** The product overview ("What
  RivetPanel does"), first-run setup, sign-in, registration, password reset,
  email confirmation, invitation, help center and status page use the same
  tokens as the panel: no glow, gradient, tilted preview or accent-coloured
  feature tiles; sign-in, registration, reset and email confirmation share
  one quiet panel; messages use the standard notice styles. The in-product
  documentation describes site templates, the Templates page, the new Java
  selection and the workspace-ownership fallback.

- **A quieter, more functional interface.** The overview drops its marketing
  banner for a plain "Overview" header with one **New** action, four capacity
  numbers with precise bars (host memory, CPU and disk for administrators;
  reserved memory, CPU and limits for everyone else; running out of total),
  and full-width tables of game servers and Discord bots with one quiet row
  when there are none. The full bot list with filters and batch power moved
  to a new **Bots** page (`/bots`); Game servers and Sites are tables too.
  The sidebar reads Overview, Game servers, Bots, Sites, Templates, Activity,
  Support, then Settings and Administration; the documentation, help center,
  status page, Automation API, Diagnostics and shortcuts sit in one **Help &
  resources** menu, and notifications stay on the bell. The floating Ask AI
  button is gone: the top-bar sparkle button (Ctrl+.) opens the assistant.
  Dark mode uses layered warm greys instead of near-black with orange glows,
  the light theme is neutral, labels are sentence case, and the accent is
  kept for primary actions, the active tab or page, focus and warnings
  (progress bars and charts are neutral).
- **Bot and server pages fit the screen.** Start, Restart, Stop and Kill sit
  in the page header (Adjust resources is under Settings); a waiting or failed
  state is one compact line; live usage and a game server's address and
  players share one strip; tabs that do not fit move into a **More** menu
  instead of a row that could not be scrolled with a mouse wheel; and on wide
  screens the console fills the rest of the window. Wizard footers (new game
  server, new bot) keep Back and Cancel on the left and the next step aligned
  to the right edge of the step.
- **The public status JSON may be read by hosted sites.** `GET
  /api/v1/status` now sends `Access-Control-Allow-Origin: *` so a site on
  the sites domain (for example the game community template) can show live
  status. The response is the same public, credential-free data as before.

- **The top bar's New menu creates everything, not only bots.** It lists what
  the account's role and the enabled modules allow: Discord bots (GitHub,
  template, ZIP upload, empty), game servers (Minecraft, Steam, every type),
  sites, workspaces, support tickets, API clients and keys, and for
  administrators invitations, nodes, server types, help articles, status
  incidents and announcements. Go to (Ctrl+K) offers the same "New …"
  actions, finds game servers (opening their server page) and lists every
  administration section a delegated role may open.
- **The overview covers game servers.** It counts running bots and servers,
  adds quick-create buttons for Minecraft and Steam servers and a strip of
  game servers (icon, address, state) above the bot list. The sidebar now
  reads Overview, Game servers, Bot templates, Sites, Activity,
  Notifications, Support, Settings and Administration, and Resources link the
  public status page when one is published. Roles holding only support,
  knowledgebase, status-page or analytics permissions now reach their
  administration sections (they were sent back to the overview).
- **New game server is a guided four-step flow** like New bot: pick a game
  from searchable, grouped cards with large icons; choose the version (latest
  stable first, pre-releases on request) and the game's everyday settings,
  with the rest under More options; set name, memory presets, CPU, workspace
  and node with plain-language help and the ports that will be reserved;
  review, accept the licence terms the game requires and create. Empty and
  error states explain what to do (no types enabled, module off, no
  permission, version list unavailable). Game servers can be starred as
  favourites from their list.
- **"What RivetPanel does" describes the whole product**: Discord bot hosting,
  Minecraft and Steam game servers, remote nodes, backups, schedules, SFTP,
  usage analytics, sites, workspaces and roles, OpenID Connect, passkeys, API
  clients, notifications, support tickets, the help center, the status page
  and the AI assistant, with preview modules marked as such.

- Bot alert, deployment and backup emails now follow the per-category
  notification preferences as well as the profile's Alert emails switch, and
  go only to verified email addresses (accounts created before verification
  existed count as verified). Discord alerts are unchanged.
- Custom roles created before this version do not include `tickets.create`;
  add it to let their accounts open support tickets.

- The `game_servers` module is now on by default as a preview; set
  `RIVET_MODULES=game_servers=off` to hide it. The main navigation lists Bots
  and Game servers separately.

- **The project is now RivetPanel.** The executable, Go module, web package,
  container image, services, SDKs, configuration prefix, data paths, container
  labels and DNS verification records use the new namespace. This is an
  intentional clean break: there are no compatibility aliases and **no upgrade
  path from BotPanel 0.4.0**, automatic or manual. A BotPanel 0.4.0 database,
  configuration or backup is never read or converted; accounts and bots are
  re-created (steps in `docs/upgrading-from-0.4.md`). The migration notes in
  this section apply to RivetPanel databases only.
- New databases carry a RivetPanel schema-family marker. A database containing
  tables without that marker (such as a BotPanel 0.4.0 database pointed to by
  `RIVET_DB_PATH`) is refused before the migration ledger or any application
  table is changed.

- The default Python build also installs packaged projects (`setup.py`, or a
  `pyproject.toml` with `[project]` or Poetry metadata) when there is no
  `requirements.txt`, and stops at the first failing step.
- The bot status bar keeps the status and power buttons on one row with the
  usage meters in an even grid below; unavailable power buttons are shown
  neutral instead of faded colors.
- Creating a bot from GitHub, configuring a repository, deploying and the
  deployment preview no longer require GitHub sign-in to be configured on the
  panel when the repository is public.

- **Migration `0035`** rebuilds the `sites` table: the panel-wide unique slug
  becomes unique per sites domain, and each site records its sites domain.
  Every release, custom domain and assistant chat is kept. On first start the
  host of `RIVET_SITES_BASE_URL` becomes the primary sites domain and
  existing sites are assigned to it, so every existing address stays the
  same. If that host later changes while it is still the primary domain, the
  domain and its sites follow it, as before. Back up the database before
  upgrading. A database migrated by this version is refused by older builds.
- Migrations that rebuild a table other tables reference can now run with
  foreign keys off (marker `-- rivetpanel:foreign-keys-off`). They run on a
  single connection, are checked with `PRAGMA foreign_key_check` before
  commit, and turn foreign keys back on afterwards.

### Security

- **Live log files are bounded.** Console output and the panel log could
  grow without limit until the day was archived (a noisy server could copy up
  to 32 MiB per capture pass, tens of GB a day, onto the database's disk). Each
  server's (and the panel log's) file is now capped per day (new setting
  **Daily file limit**, `max_day_mb`, default 256 MB): the whole lines that
  fit are kept, then one `[rivetpanel] log capped:` line, and the rest of that
  day is dropped (the live console still shows it); the log history marks the
  day **Capped**. Nothing is written and the console capture is skipped while
  free disk space is below `RIVET_MIN_FREE_DISK_BYTES` (the capture catches up
  later from Docker). The log size limit (`max_archive_mb`) now counts live
  files too, deleting the oldest archives to make room.
- **Production refuses the shared-uid fallback.** A panel that is neither root
  nor holds `CAP_CHOWN` no longer silently runs tenant containers as its own
  uid, the uid that owns `rivetpanel.db` and the key folder. The automatic
  fallback stays for `RIVET_ENV=development`; in production the panel refuses
  to start with an explanation unless the new `RIVET_ALLOW_SHARED_UID=1` is
  set, and Diagnostics then shows a warning (`rivetpanel doctor` reports the
  refusal as a failed check). `rivet-agent serve` behaves the same with the
  new `--allow-shared-uid` / `RIVET_AGENT_ALLOW_SHARED_UID=1`. **Upgrade
  note:** an unprivileged production install that relied on the fallback must
  set the opt-in, set `RIVET_CONTAINER_USER`/`RIVET_WORKSPACE_OWNER`, or run
  as root/with `CAP_CHOWN` (the packaged systemd units are unaffected).
- Port conflicts no longer reveal other tenants' containers: the error stored
  on a server, and the refusal shown to a non-administrator who starts it,
  say "already used by another container". The container's name stays in the
  panel log, the allocation views and for administrators (`allocations.manage`,
  `nodes.manage` or `system.view`).
- The panel sends `Strict-Transport-Security: max-age=31536000` (without
  `includeSubDomains`) in production when its public address is https.
- The pages' Content-Security-Policy no longer allows every inline script:
  `script-src` lists the SHA-256 hashes of the two inline scripts of the built
  page (theme setup and SvelteKit's start script), computed from the embedded
  files at runtime. A proxy that rewrites the panel's HTML breaks them.

- The container workflow publishes images (including `latest`) only after
  `go vet`, `go test`, the version/namespace checks and the web checks pass on
  the same commit, and a release tag must match `VERSION`. The Docker build
  context excludes `.env` files, `*.key` files, local development data and
  agent notes.

- API clients never act as administrators (even when an administrator made
  them), cannot manage passwords, two-step sign-in, passkeys, sessions, linked
  accounts, keys, tokens or clients, and a client limited to some bots or
  workspaces is refused (403) everywhere else, enforced in the authentication
  middleware and again in the bot and workspace services.
- Delegated `settings.manage` holders can only make a sign-on provider give
  new accounts a role whose permissions they hold, and a role a provider uses
  cannot be deleted.
- Role permissions are enforced by the server on every API route they cover,
  including the automation API, and the console, power, files and environment
  permissions also limit access through ownership, workspace roles and
  per-bot sharing (SFTP included), so a full-access share cannot give back
  what a role removes. Only administrators can make or change
  administrators, open the environment editor or change modules. A delegated
  account manager cannot change the role, address, verified flag or enabled
  state of an account holding administration permissions it lacks, so it
  cannot take over a broader delegate by changing its address and resetting
  the password. Creating, changing, deleting and assigning roles, verifying
  addresses and email changes are recorded in the activity log.
- Email verification links store only a SHA-256 hash of a 256-bit token, work
  once, expire after 24 hours, travel in the URL fragment and are rate
  limited (one a minute and five an hour per account, plus a per-IP-address
  confirm limit).

- SFTP no longer looks at the panel's own disk for a bot or game server that
  is assigned to a remote node. Previously the SFTP folder of a remote server
  was opened on the panel host, so a stale panel-local directory with the same
  id (for example from before the server was placed on a node) could have been
  listed, read or changed. Remote servers are now served only through their
  agent, refused while the node is offline, and refused outright when the
  agents module is off; the SFTP listener also starts only after node routing
  is configured.
- Agent certificate rotation now retires the superseded certificate: once an
  agent completes a connection with its renewed certificate, every older
  certificate of that node is revoked (reason `superseded`) instead of staying
  valid until its own expiry. A renewal that was issued but never used does
  not revoke the old certificate, so an agent that stopped before saving its
  renewal can still reconnect. Unit tests now cover forged, foreign-CA,
  expired, revoked, unknown, disabled-node and mismatched agent certificates,
  cross-node server access and agent-side renewal.
- Only administrators can choose the node for a new bot or game server;
  other users' servers are always placed on the panel's own node.
- Agent enrollment consumes the token, signs the node certificate and records
  its serial in one database transaction. A signer or database failure no
  longer burns the token or leaves an issued certificate unrecorded.
- Repository names whose owner or name is only dots (`a/..`) are refused
  everywhere a GitHub API path is built.
- Logos are validated (PNG or JPEG, 16–512 px, at most 256 KiB) and every logo
  or favicon is served only to people with access, sandboxed and with
  `nosniff`.

### Fixed

- Bot settings pages (Startup, Network) follow later changes of the bot while
  they have no unsaved edits, and build output, packages, access and the
  analytics layout reload when another bot is shown in the same view, instead
  of keeping the first bot's values (fixes the 16 `state_referenced_locally`
  warnings of `npm run check`).
- The browser end-to-end checks follow the current interface (overview,
  **Manage** tab after creation, workspace and tag filters on the bot list,
  favorites from the actions menu) and also cover the log settings page.
- `go test -race ./internal/api` runs in about 1¼ minutes instead of timing
  out: the tests start from one migrated template database instead of
  migrating a new database for every test.

- **The container image can run bots.** Bot workspaces, add-on data and
  diagnostic scratch directories were bind-mounted by their path inside the
  panel container, which the host's Docker daemon cannot see, so every start
  failed with "bind source path does not exist". The panel now identifies its
  own container at start and translates these paths through its mounts to
  host paths. The data directory must be a host directory (`compose.yaml` now
  mounts `/var/lib/rivetpanel:/var/lib/rivetpanel`; any host path works):
  Docker refuses such mounts from named volumes, so a named volume, or a data
  path on no mount at all, now stops the start with an explanation instead of
  failing every bot. **Existing container installs:** move the data out of the
  `rivetpanel-data` volume into a host directory before upgrading.
- **Remote nodes start under the systemd unit.** The unit keeps
  `/etc/rivetpanel` read-only, but the panel created the agent certificate
  authority there on first start with `agents` enabled and failed.
  `rivetpanel keygen` now creates the agent CA with the encryption key, and
  `rivetpanel keygen --agent-ca` creates only the CA for existing
  installations; the start error explains this. The key directory stays
  read-only to the service.
- `rivetpanel backup-verify` and `restore` recognise a BotPanel 0.4.0 backup
  and say that RivetPanel cannot restore it, instead of "manifest lacks a
  checksum for rivetpanel.db".
- `rivetpanel doctor` is read-only as documented: it opens the database
  read-only without migrations and no longer creates the database or data
  directories when a path is wrong; it reports them missing.
- Release archives put the binaries in `bin/`, where `deploy/install.sh` and
  `deploy/install-agent.sh` look for them, and no longer include the local
  implementation hand-off note. `install.sh` explains that `rivet-agent` is
  installed on remote nodes with `install-agent.sh`.
- The deployment guide described "no unauthenticated first-run setup
  endpoint"; it now documents the one-time setup code flow on `/setup`. The
  environment example no longer refers to a `rivetpanel` group that nothing
  creates (the file is root-owned, mode 0640).

- **"N crashes in a row" no longer sticks to a running server.** The
  persisted crash count was only written when a container exited, so a bot
  or game server that recovered (or was restarted explicitly) kept showing
  its old count while running. The count now clears after the run has been
  stable for a minute and starts at zero for every new generation (Start,
  Restart, configuration change). Setup retries (image, installation,
  build, create, start) have their own backoff counter and are never counted
  as crashes.

- **Velocity no longer crashes on start with `UnsupportedClassVersionError`.**
  Velocity 4.x is compiled for Java 25 (class file 69), but automatic Java
  selection had no requirement for the proxy (it does not follow Minecraft
  versions) and fell back to the blueprint's first image, Java 21 (class
  file 65). Java selection now takes the highest of the provider's declared
  minimum (PaperMC's Fill v3 API publishes one per version for Paper, Folia,
  Velocity and Waterfall), the Minecraft release's requirement and the
  class-file version of the downloaded jar, read while it streams in
  (`META-INF/` multi-release entries ignored), so any provider is covered. A
  Java image that is too old for the downloaded version (chosen by hand, or
  stored by an earlier automatic pick) is replaced by a new enough one at
  installation and the build output says so; the Velocity blueprint now
  lists Java 25 first. Existing Velocity servers that crashed this way start
  after **Reinstall**. Checked against the live providers: Velocity 4.2.0
  needs Java 25; Paper 26.3, Folia 26.2, Purpur 26.3, Fabric 26.3 and
  NeoForge 26.2.0.x resolve to Java 25, Forge 1.20.1 to Java 17.

- **Velocity is reachable on its port.** The Velocity blueprint maps the
  fixed container port 25577, but a new `velocity.toml` binds 25565, so a
  freshly created proxy listened on a port nothing was published to. It is
  now started with `--port {{SERVER_PORT}}` (supported since Velocity 1.1),
  which overrides the configured bind. Existing Velocity servers pick it up
  with **Update** on their Startup page (new blueprint revision).

- **Bots can write their workspace when the panel runs as a normal user.**
  When neither `RIVET_CONTAINER_USER` nor `RIVET_WORKSPACE_OWNER` is set and
  the panel is neither root nor holds `CAP_CHOWN`, it can no longer hand
  files to the default `65532:65532`; it now uses its own uid:gid for both,
  logs a warning, and Diagnostics shows an informational "Workspace
  ownership" check explaining it. Containers stay non-root but share the
  panel's uid on the host, so production should keep running the panel as
  root through the systemd unit (unchanged: root or `CAP_CHOWN` keeps the
  dedicated unprivileged user, and explicit settings are never overridden).
  Workspaces created earlier under another user are repaired where possible;
  otherwise Diagnostics and the start error name the `chown -R` to run.
  `rivet-agent serve` applies the same rule when `--user`/
  `--workspace-owner` and their environment variables are unset (agent
  protocol unchanged).

- Time-series charts (Host, node, bot/server usage and Analytics) let you
  read a spike again: the hover read-out now sits beside the hovered moment
  on the side that covers the fewest points instead of always above it, the
  nearest sample is picked anywhere in the plot's height (tap or drag on
  touch screens), and every series' point is marked. Y-axis labels such as
  "40 KiB/s" are no longer cut off at the left edge, and narrow charts show
  fewer time labels so they no longer overlap.
- The AI assistant could fail with "The provider rejected the request: Failed
  to deserialize the JSON body ... missing field content" after a tool call:
  an assistant turn that only called tools, and a tool that returned nothing
  (an empty file), were sent without a `content` field, which strict
  OpenAI-compatible providers (DeepSeek and others) reject. Every message now
  carries content, empty tool results are sent as a short placeholder, and
  the history sent to the provider is repaired first (every tool call gets
  exactly one result, a synthesized failure when it never produced one;
  orphan results and empty turns are dropped; calls without an id get one).
- An AI run could hang on a read-only tool (file reads on an unresponsive
  node, logs, web research) until the run's 20-minute limit. Such a call is
  now stopped after 90 seconds and the model and the person are told it
  timed out. Tool calls of a run that failed, was cancelled or was
  interrupted by a restart are closed as failed/cancelled instead of being
  shown as running forever, including calls stored before this fix.
- Workspaces deployed before the RivetPanel rename kept the old deploy
  manifest: the next deploy did not remove files the repository had dropped,
  and the AI assistant could read that internal file. The old manifest is now
  honoured once, replaced by the current one, skipped when pushing, and
  protected from the AI like the current one.

- Uploading files on the Files page never finished: the upload helper could
  not handle the panel's empty 204 answer, so the first file was written but
  the page stayed at 100 %, never refreshed and never sent the remaining
  files. Every selected file is now uploaded and the list refreshes (local
  and remote servers).
- The console of a server on a remote node stopped following its output for
  good when the node's agent disconnected, even after it reconnected. It now
  says once that the node is offline, keeps waiting for the same container
  and resumes from the last line when the agent is back.
- While a remote node was offline, the Files page showed "internal server
  error" and claimed the folder was empty. The panel now passes on its own
  "the server's node is offline" message (503 answers written by the panel
  are shown; other server errors stay private), and the page no longer shows
  the empty-folder hint when the folder could not be listed. Administrators
  also see "(node offline)" next to the node name on a server's page.
- Deleting a remote game server could fail with "internal server error"
  although the server was removed: the agent's reconciler and the panel's
  purge both tore it down, and the second removal of the already deleted row
  failed. Removing the row is now idempotent on agent nodes, as on the panel.
- The Deploy tab said "GitHub deployments are not set up" for bots deployed
  from a public repository when GitHub sign-in was not configured, hiding the
  repository, history, redeploy and rollback. Public-repository deployment
  now works there without sign-in; publishing and private repositories still
  need it and say so.
- Administration → Nodes now shows the per-node CPU, memory, disk and
  running-server metrics the documentation described, including the samples
  reported by remote agents.
- A console line that was refused (for example while the server was
  restarting) left its error on screen after later lines were delivered.
- Game servers that crash repeatedly are now described as "the server"
  instead of "the bot".
- Deleting an empty folder over SFTP on a remote server could delete a file
  that another session added to it a moment earlier, because the panel
  checked emptiness and then asked the node for a recursive delete. The node
  now deletes the folder only if it is empty at that moment.
- Removing an add-on from a bot on a remote node deleted nothing (the panel
  looked for the data on its own disk), so the data stayed on the node and an
  add-on attached again later could not open it with its new password.
- A webhook push for a bot whose node was offline was recorded as a failed
  deployment and lost; it now waits for the node (see Added).
- The agent's workspace creation route now answers 400 with "invalid server
  id" for a malformed id instead of an internal server error.
- Add-on data usage is no longer read from the panel's disk for a bot on a
  remote node (the data lives on the node).
- Creating a bot with a node selected (the administrator node picker on the
  new-bot page) no longer fails with "invalid JSON body"; the API now accepts
  `node_id` when creating a bot.
- A remote runner whose local Docker daemon was healthy but whose panel
  connection was unavailable now waits before retrying instead of spinning,
  flooding logs and repeatedly resynchronizing several times per millisecond.

- **Security:** setting a password with no session to keep did not sign the
  account out anywhere, because the SQL compared against NULL
  (`token_hash != NULL`). `rivetpanel reset-password`, which documents that it
  signs the account out everywhere, now really does; the new emailed reset
  relies on it. Sessions created before the fix are not affected by past resets
  retroactively: reset again, or use "sign out other sessions", if a past reset
  was meant to end a compromise.
- After the panel restarted, bots whose containers kept running showed
  "Running since" the restart time ("just now") instead of when the container
  actually started. Adopted containers now keep Docker's recorded start time;
  uptime shown before this fix corrects itself the next time the bot starts.
- Diagnostic containers left running by an interrupted AI diagnostic run are
  now removed after the 30-minute grace period. Docker's container list does
  not report start times for running containers, so these orphans were never
  cleaned up and kept running until removed by hand.

### Operational notes

- Idle memory is unchanged: email uses the standard library only, with no queue,
  connection pool or background goroutine (measured in `docs/footprint.md`).
  Sending is capped at 20 emails per recipient and 300 per hour; at most two
  sends run at once and extras are dropped and logged, not buffered.
- No Mailgun webhooks: bounces and complaints are not tracked, and nothing is
  retried. A Mailgun sandbox domain only delivers to authorized recipients.
- Migrations `0033` (`password_resets`, `users.email_alerts`) and `0034`
  (`users.email_news`) default to on, which only matters once Mailgun is
  configured and an administrator sends something.

## 0.4.0 - 2026-10-01

### Added

- **Host page rebuilt** (Administration → Host) as four tabs. *Resources* shows
  live CPU, memory (with cache and swap), load average, disk, network and disk
  throughput, with history charts for 1 hour to 30 days (averages with the
  peaks kept as dashed lines, hover read-outs), a disk-fill forecast, the
  machine (OS, kernel, CPU, uptime), the BotForge process (memory, goroutines,
  open files, request counts and errors, database size), the Docker runner
  (version, cgroups, containers, builds, queue) and storage per location with
  filesystem and inode use. A "needs attention" list calls out a nearly full
  disk, memory pressure, a Docker problem, an overloaded CPU or recent errors.
  *Bots* lists every bot with its CPU, memory against its limit, network,
  processes and workspace size, sortable and refreshed every 10 seconds.
  *Capacity* keeps the admission budgets and now shows each limit's current
  value and where it comes from. *Panel logs* tails the panel's own log from
  memory with level filter, search, live follow, expandable fields, copy and
  download; secrets, tokens and passwords are redacted before a line is kept.
  Host samples now also record load, swap, network and disk throughput
  (migration `0032`).
- **Environment page** (Administration → Environment): every `BOTPANEL_`
  variable with its description, default and source (default, environment file
  or set here), editable from the browser. Values are checked, including the
  whole configuration, before they are stored; secrets (the metrics token) are
  stored encrypted and never shown. Changes apply after a restart; the page
  shows what is waiting, and a **Restart panel** button (exit code 75, for
  systemd or a container restart policy) appears when a supervisor is
  detected. Variables read before the database opens or able to lock the panel
  out stay in the environment file (migration `0031`). `botpanel env` and
  `botpanel env reset` list and drop the saved values from the host if a bad
  save ever has to be undone; a saved set that no longer validates is ignored
  at start and reported on the page instead of stopping the panel.
- **Go to (Ctrl+K)** now finds everything: every page, your settings, every
  administration section, the Host tabs, panel logs, environment variables,
  AI provider and research settings, documentation sections, bots and their
  sections (`bluntly files`), sites, users, workspaces, AI chats and actions
  (Ask AI, new chat, new bot, switch theme, sign out). Several words narrow
  the search, Tab switches between scopes, `>` lists actions only, and an
  empty search lists everything grouped.

### Changed

- The AI settings in Panel settings use the full width: providers on the left,
  web research on the right, a guided provider form (presets for DeepSeek,
  OpenAI, OpenRouter or a custom endpoint, required fields marked, tuning and
  pricing folded away under an **Optional** heading) and an **Optional** tag on
  every field that can be skipped.
- Administration → Host moved its budgets table to the Capacity tab; the
  `/api/v1/nodes/:id/telemetry` samples gain `load1`, swap, network and disk
  throughput fields.

### Security

- Environment edits, restarts and panel-log reads are administrator-only, and
  edits and restarts are recorded in the activity log by variable name, never
  by value.

## 0.3.0 - 2026-10-01

### Added

- The AI assistant is now one panel-wide chat. **Ask AI** (bottom right of every
  page, the sparkle button in the header, or `Ctrl+.`) opens a compact
  chat window that follows you from page to page. Each message carries what you
  were looking at, shown as a chip you can dismiss: the bot or site, the tab or
  section, and the open file. The server authorizes the bot or site id itself
  and uses its real name. Chats are private to their creator, listed under a
  history button, and a failed bot shows **Ask AI why**.
- New assistant tools: `read_logs` (the bot's recent console output),
  `build_output` (recent builds and deployments with the tail of their log),
  and `list_targets` / `focus_target` so a chat started away from any bot can
  look at one of your bots. The assistant now has a full system prompt with a
  debugging method, safety rules, its limits and the current context.
- Runtime diagnostic allowlists now include version checks, syntax checks and
  running the bot's entry file (`node index.js`, `python main.py`, …), so
  startup, import and syntax errors show up. A refused command now returns the
  list of allowed commands and points to the file and log tools, and the
  `run_diagnostic` tool description lists the allowed prefixes for the bot's
  runtime.
- The bot page uses a new layout: an identity card with **Open Studio** and
  **Adjust resources**, one row of tabs, a status strip with live CPU, memory,
  disk and network readings and Start/Restart/Stop/Kill, and a terminal-style
  console as the default **Manage** tab.

- AI Operator incident workspaces for bots and sites, with encrypted
  OpenAI-compatible provider profiles (DeepSeek preset), configurable
  Risa/SearxNG research, private retained chats, streamed tool activity,
  Approval and bounded Auto repair modes, secure environment input, atomic
  revision-checked file changes with undo, and isolated offline diagnostics.
- The first AI provider and its API key can be configured in a new optional
  **AI operator** step of the `/setup` wizard.
- Administration → Panel settings can now edit, enable/disable, delete and
  re-key AI providers with every field (chat/models paths, context size, max
  output tokens, temperature, timeout, prices), discover models from the
  provider, and test the saved web-search settings.
- `GET /api/v1/ai/conversations/:id/runs` returns a conversation's latest runs
  with their tool calls and change sets. The AI workspace uses it to restore
  the active run, pending approvals, secure-input cards, change sets and Undo
  after a reload and after a run finishes.
- Model-initiated AI file applies, diagnostics, restarts and secure
  environment input are recorded in the activity log (`ai.file_apply`,
  `ai.diagnostic`, `ai.restart`, `ai.env_input`), in Auto mode too.

- Bot Sites: every Discord bot can now create one integrated public page from
  its **Public page** tab. Page Studio controls the headline, introduction,
  theme, accent, custom HTML and custom CSS; developers may explicitly publish
  safe declarative bot widgets while raw analytics, command usage, events,
  logs, configuration and account identity remain private.
- Site file workspaces: edit HTML, CSS, JavaScript and assets with the same
  explorer/editor experience as bot files. Changes stay in a private draft
  until **Publish draft** creates and activates an immutable release, so the
  normal release history and rollback workflow still applies.
- Generated bot pages and full custom-file sites can share the same address,
  domains and release history and switch modes without deleting either body of
  work. Widget markup exposes stable `data-widget` and `kind-*` CSS hooks.
- Team workspaces. Every account now has a personal workspace, and anyone can
  create team workspaces with owner, admin, developer, and viewer roles that
  apply to every bot and site in them, on top of per-bot sharing. A sidebar
  switcher scopes the overview, Sites, and new bots to one workspace; bots can
  be moved between workspaces.
- Administrator oversight: Administration now lists every workspace with its
  owner, members, running bots, memory, and sites, and shows each workspace's
  and each account's bots, sites, and recent deployments and operations.
- Static site hosting on a separate listener (`BOTPANEL_SITES_LISTEN`,
  `BOTPANEL_SITES_BASE_URL`): publish a ZIP or a GitHub branch, keep five
  immutable releases with instant rollback, single-page-app and clean-URL
  options, and custom 404 pages. Sites are served only on their own host names,
  never on the panel's origin, and dot-files are never served.
- Custom domains for sites, served only after DNS TXT ownership verification,
  with record instructions (CNAME or A/AAAA), periodic re-checks, and an
  on-demand TLS permission endpoint for Caddy. Administrators can suspend and
  restore any site.
- Publishing bots to GitHub: create a repository (personal or organization,
  private by default) from a bot's files and link the bot to it, or push the
  current files to the linked branch. Pushes use the acting user's own GitHub
  access, honor `.gitignore`, always exclude `.env` files, dependencies and
  `.git`, only upload changed files, show every file before anything is sent,
  are recorded as operations, and are never forced.
- Appearance setting for corner style (Square, Subtle, Default, Rounded).
  Square removes rounding everywhere, including badges and avatars.
- Migrations 24–26: workspaces and membership (with a personal workspace for
  every existing account and every bot moved into its owner's), the `publish`
  operation kind, and static sites, releases, and domains.

### Changed

- The AI operator tab on bots and the AI section on site pages are gone; the
  chat replaced them. The per-bot and per-site conversation endpoints still
  work and keep their target, and `GET`/`POST /api/v1/ai/conversations` list and
  create the new target-less chats (migration 0030 rebuilds the conversation
  table; existing chats, runs, tool calls and undo snapshots are preserved).
  Messages accept an optional `context` object, and a run records its own
  `bot_id`/`site_id`.
- Auto repair now needs a bot or site in view and its approval card names that
  target; a run cannot move to another bot after it starts.
- Bot page tabs were reorganised: the former Console tab is **Manage**
  (`?tab=console` and `?tab=ai` still open it), Deployments is **Deploy**,
  Environment is **Env**, and Public page is **Page**.
- AI web-search requests honour `HTTP(S)_PROXY` (the search origin is
  administrator-trusted); public page fetches still connect directly.
- AI run limits (diagnostics, apply attempts, lifecycle actions, changed
  files and bytes, retained tool output) are now enforced per run in both
  Approval and Auto mode; a call over a limit returns a tool error to the
  model. The Auto envelope lists the covered tools and the actual limits.
- The AI operator documentation, `/docs` page and Auto envelope no longer
  claim startup, deployment or site-publish actions; the operator has no such
  tools.
- AI tool-call rows use panel UUIDs; the provider's call id is kept in the new
  `provider_call_id` column (migration `0029_ai_tool_call_ids.sql`).
- The configured search base URL may include a path prefix
  (`<base>/search`).
- Renamed the bot Analytics tab to **Public page** and made Page Studio its
  default surface. Private telemetry, command activity, events and SDK setup
  remain available under **Private insights** in that tab.
- Reworked the in-product documentation into a visual guide with feature
  diagrams, callouts, runnable payload examples, privacy boundaries and a
  dedicated Bot Sites authoring flow.
- Redesigned the Settings pages: each setting's explanation sits beside its
  controls on wide screens and above them on narrow ones, the section
  navigation stays in view while scrolling, the password form is folded until
  needed, and sessions, keys, and tokens are grouped in cards. Most settings
  pages no longer need scrolling on a desktop screen.
- The account menu is reduced to Profile, Settings and Sign out; the theme
  stays one click away in the header.
- Checkboxes and radio buttons are drawn from the theme in both states instead
  of the browser's default (which rendered a flat grey box when unchecked).
- Dark-mode glows and focus shadows now follow the chosen accent color instead
  of always being orange.
- Transferring a bot moves it into the new owner's personal workspace, so the
  previous owner does not keep access through workspace membership.
- GitHub webhook deliveries for a commit the panel itself pushed no longer
  redeploy (and restart) the bot.
- The bot header is one compact bar (back, name, state, live usage, power
  controls) that stays in view under the top bar, so most bot sections fit a
  desktop screen without scrolling.
- Files is a workbench sized to the window: a foldable explorer with an icon
  toolbar, a full-height editor with a status bar, and a full-screen mode.
- Health & alerts shows the heartbeat, probe and notification state side by
  side, explains every probe setting, exposes the success threshold, links to
  the SDK setup and the expanded health guide, and hides probe timing until a
  probe type is chosen.
- Bot Settings, Startup and Access, and the administration Sites, Host, Panel
  settings and Diagnostics pages use the full width: explanations beside
  controls, stat tiles, sign-in providers side by side, a budgets table, and
  search and filters directly above the sites table.
- Lists, notices, metric tiles and status panels follow the corner-style
  preference instead of always being square.

### Fixed

- AI diagnostics always failed: the runner's reconciler mistook each
  diagnostic container (labelled with the bot id) for a stale duplicate of the
  bot and stopped it, so every run ended with exit code 137 and no output.
  Diagnostic containers are now left alone and orphaned ones are removed on the
  next resync.
- AI diagnostics failed with "mount path must be absolute" when the panel ran
  with a relative data directory (the default for `.dev-data`); the scratch
  directory is now resolved to an absolute path.
- The assistant could not debug a crashed bot because it had no way to see
  console or build output and its only command tool refused almost everything
  with "not allowed by the runtime policy"; see the new tools and allowlists
  under Added.
- `node --eval=…` and `--print=…` were not recognised as interpreter evaluation
  flags, and `python -c` was refused even after `-m pytest`.
- Every real AI run failed on its first provider request: tools without
  parameters were sent with `"required": null`, which DeepSeek (and other
  strict providers) reject. Found by testing against the live API.
- A provider's invalid-request reply (unknown model, rejected parameter) is
  now shown to the user instead of a generic failure.
- **Test search** reports a failing search service as a 502 with its reason
  instead of an internal error; a search key refused with 401/403 is skipped
  in favour of the next configured key.
- AI chat Markdown renders bold and italics, tables that follow a paragraph
  line, and level 4–6 headings; the transcript and run inspector scroll
  inside the workspace instead of growing the page.
- Saving AI web-research settings failed with "invalid JSON body" because the
  form sent back the read-only `key_count`/`key_set` fields, so search stayed
  disabled. The form now sends only its inputs, shows its own errors, and
  **Test search** waits until changes are saved (it tests saved settings).
- AI runs no longer fail with a storage error when a provider reuses a tool
  call id (such as `call_0`) across runs.
- An approval decided right after its card appeared could be lost, leaving
  the run waiting; decided approvals are no longer written back as pending
  when the run finishes. Deciding a call whose run is no longer waiting now
  returns a conflict.
- Finished AI run event streams are dropped from memory after five minutes.
- A data race between starting an AI run and returning it.
- Bot lists order bots created in the same millisecond deterministically
  (by name, then id), which also fixes a flaky test.
- A failed AI run now ends its live stream with an error event, so the
  workspace no longer shows the run as still working.
- AI provider error codes (for example rate-limit or authentication codes)
  are now read from provider responses instead of being lost.
- The session cap could evict the newest session instead of the oldest when
  several sessions were created in the same millisecond.
- The OAuth provider setup steps (administration settings and the setup
  wizard) no longer scroll sideways on phones.
- The workspace switcher in the collapsed sidebar opens beside the rail above
  the page instead of underneath page content, and row menus in rounded or
  scrolling lists are no longer clipped.
- `go.mod` now lists `golang.org/x/net`, `golang.org/x/mod`,
  `github.com/pkg/sftp`, and `github.com/docker/go-connections` as direct
  requirements.

### Deprecated

- `GET`/`POST /api/v1/bots/:id/ai/conversations` and
  `/api/v1/sites/:sid/ai/conversations` are superseded by
  `/api/v1/ai/conversations` with a message `context`. They keep working and
  are not scheduled for removal yet.

### Security

- Change-set diffs shown for AI file changes redact configured secret values;
  Undo still restores the exact original bytes.
- AI web research validates the address of every connection at dial time,
  covering DNS rebinding and redirects, and now also blocks carrier-grade NAT
  (`100.64.0.0/10`), reserved, NAT64 and 6to4 ranges. Research connections no
  longer go through an environment proxy. The administrator-configured search
  origin may be private (self-hosted SearxNG); page fetches stay public-only
  and search requests never follow a redirect to another origin.
- AI tools reauthorize every action, redact configured secret values, exclude
  credential paths, reject SSRF and shell execution, and run diagnostics in
  restricted Docker containers mounting only a private safe snapshot. The
  model receives environment names but never their values.

- Author HTML, CSS and scripts for generated bot pages execute only on the
  separate Sites origin. The panel preview is a cross-origin frame, and public
  widget publication is off by default and never includes private analytics.
- Site files never share the panel's origin; configurations where the panel
  could be addressed as a site host are refused at startup, and in production
  the panel's host may not be the sites domain itself.
- Custom domains cannot be the panel's host or its subdomains, and an
  unverified claim never reserves a domain.
- Workspace and site access checks are enforced by the application on every
  request; non-members receive `404` so identifiers cannot be probed.
- Hosted site files are not part of `botpanel backup` yet; back up
  `BOTPANEL_SITES_DIR` separately.

## 0.2.0 - 2026-10-01

### Added

- Added an in-house, searchable `/docs` experience and changed the product's
  Documentation link to stay inside BotForge.
- Expanded bot dashboards with groups/tabs, responsive spans, minimum heights,
  TTL expiry, stale states, safe Markdown, images, logs, code, key/value data,
  gauges, heatmaps, donuts, sparklines, and line/area charts.
- Added widget lifecycle controls: telemetry unpublish, an authenticated delete
  endpoint, and a dashboard Remove action.
- Added Discord identity reporting to the JavaScript and Python SDKs so a
  connected bot's Discord avatar appears in Fleet and Favorites, with runtime
  initials retained as the fallback.
- Added an opt-in, bearer-protected Prometheus `/metrics` endpoint for panel,
  database, aggregate bot, node, and health-probe measurements.
- Added per-bot TCP and HTTP health probes with startup grace, thresholds,
  loopback-only targets, persistent health state, and guarded restart-on-unhealthy.
- Added database migrations 21–23 for widget layouts/lifecycle, Discord
  identity, and health-probe configuration.
- Added a single authoritative `VERSION` file, synchronized frontend package
  metadata, and an automated consistency check (`make version-check`).

### Changed

- Increased widget updates per telemetry push from 24 to 48 and active widgets
  returned per bot to 240.
- Replaced silent widget coercion with field- and kind-specific validation
  errors, and corrected telemetry decode errors to list widgets, unpublish, and
  identity fields.
- Updated all SDK caps and added full widget layout/lifecycle helpers to the
  JavaScript and Python SDKs.
- Documented the metrics endpoint, widget schemas, health probes, and their
  operational and security boundaries.

### Security

- Discord bot tokens are not decrypted or reused for avatar lookup. Updated
  SDKs report a strictly validated Discord snowflake and CDN avatar URL only
  while their Discord client is ready.
- HTTP probes ignore environment proxies, reject redirects, and can only probe
  an existing published TCP port on `127.0.0.1`.
- Metrics are disabled unless configured with a token of at least 24 characters;
  bearer comparison is constant-time and metric labels omit bot/user identity.

### Known gaps

- The panel still directly owns the root-equivalent Docker socket; the planned
  privileged botrunner boundary has not been implemented.
- Egress, workspace disk/IO, and bandwidth policies are not kernel-enforced.
- Multi-node scheduling, PostgreSQL/PITR, external log shipping, SMTP,
  config-as-code, and the governance work remain planned. See
  `docs/implementation-status.md` for the complete checklist.

## 0.1.0 - 2026-10-01

### Added

- Initial BotForge release: single-host bot lifecycle management, six runtime
  recipes, hardened Docker containers, embedded Svelte interface, SQLite state,
  encrypted secrets, live console, deployments, backups, SFTP, OAuth, sharing,
  schedules, telemetry, and the automation API.
