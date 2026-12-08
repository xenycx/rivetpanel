<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { api, ApiError } from '$lib/api/client';
	import { can, session } from '$lib/session.svelte';
	import { confirmDialog } from '$lib/ui/dialogs.svelte';
	import { toast } from '$lib/ui/toast.svelte';
	import Dialog from '$lib/components/ui/Dialog.svelte';
	import EmptyState from '$lib/components/ui/EmptyState.svelte';
	import Icon, { type IconName } from '$lib/components/ui/Icon.svelte';
	import Notice from '$lib/components/ui/Notice.svelte';
	import Skeleton from '$lib/components/ui/Skeleton.svelte';

	type Addr = { name: string; address: string };
	type Attachment = { id: string; name: string; content_type: string; size: number; kept: boolean };
	type Mail = {
		id: string; direction: 'in' | 'out'; folder: Folder; mailbox: string; from: Addr; to: Addr[]; cc: Addr[]; reply_to: string;
		subject: string; snippet: string; text?: string; html?: string; status: string; failure?: string; spam: boolean; read: boolean;
		created_at_ms: number; attachments: Attachment[];
	};
	type Folder = 'inbox' | 'sent' | 'archive' | 'spam';
	type List = { messages: Mail[]; unread: Record<string, number>; total: Record<string, number>; addresses: string[]; more: boolean };
	type Settings = { addresses: string[]; display_name: string; signature: string; webhook_key_set: boolean; inbound_url: string; mail_ready: boolean; mail_domain: string };

	const folders: { id: Folder; label: string; icon: IconName }[] = [
		{ id: 'inbox', label: 'Inbox', icon: 'inbox' },
		{ id: 'sent', label: 'Sent', icon: 'send' },
		{ id: 'archive', label: 'Archive', icon: 'archive' },
		{ id: 'spam', label: 'Spam', icon: 'alert' }
	];
	const manage = $derived(session.user?.role === 'admin' || can('settings.manage'));
	const msg = (e: unknown) => (e instanceof ApiError ? e.message : 'The request failed.');

	let folder = $state<Folder>('inbox');
	let search = $state('');
	let list = $state<List | null>(null);
	let error = $state('');
	let settings = $state<Settings | null>(null);
	let openId = $state('');
	let thread = $state<Mail[]>([]);
	let opened = $state<Mail | null>(null);
	let loadingMore = $state(false);
	const formatted = $state<Record<string, boolean>>({});

	async function load(more = false) {
		const q = new URLSearchParams({ folder });
		if (search.trim()) q.set('q', search.trim());
		if (more && list?.messages.length) q.set('before', String(list.messages[list.messages.length - 1].created_at_ms));
		try {
			const r = await api<List>('GET', `/mailbox/messages?${q}`);
			list = more && list ? { ...r, messages: [...list.messages, ...r.messages] } : r;
			error = '';
		} catch (e) {
			error = msg(e);
		}
	}
	async function loadSettings() {
		try {
			settings = await api<Settings>('GET', '/mailbox/settings');
		} catch {
			/* the list shows the error */
		}
	}
	onMount(() => {
		load();
		loadSettings();
		const m = page.url.searchParams.get('m');
		if (m) open(m);
		const t = setInterval(() => {
			if (document.visibilityState === 'visible') load();
		}, 30000);
		return () => clearInterval(t);
	});

	function pick(f: Folder) {
		folder = f;
		list = null;
		load();
	}
	async function open(id: string) {
		openId = id;
		try {
			const r = await api<{ message: Mail; thread: Mail[] }>('GET', `/mailbox/messages/${id}`);
			opened = r.message;
			thread = r.thread;
			if (list) {
				const i = list.messages.findIndex((m) => m.id === id);
				if (i >= 0 && !list.messages[i].read) {
					list.messages[i].read = true;
					list.unread[list.messages[i].folder] = Math.max(0, (list.unread[list.messages[i].folder] ?? 1) - 1);
				}
			}
			goto(`?m=${id}`, { replaceState: true, keepFocus: true, noScroll: true });
		} catch (e) {
			toast(msg(e), 'fail');
			openId = '';
		}
	}
	function close() {
		openId = '';
		opened = null;
		goto('?', { replaceState: true, keepFocus: true, noScroll: true });
	}
	async function move(m: Mail, to: Folder) {
		try {
			await api('PATCH', `/mailbox/messages/${m.id}`, { folder: to });
			toast(to === 'inbox' ? 'Moved to Inbox' : to === 'spam' ? 'Marked as spam' : 'Archived');
			close();
			load();
		} catch (e) {
			toast(msg(e), 'fail');
		}
	}
	async function markUnread(m: Mail) {
		await api('PATCH', `/mailbox/messages/${m.id}`, { read: false }).catch((e) => toast(msg(e), 'fail'));
		close();
		load();
	}
	async function remove(m: Mail) {
		const ok = await confirmDialog({ title: 'Delete this message?', body: 'It is removed from the panel for good, with its attachments. Other messages in the conversation stay.', confirmLabel: 'Delete', tone: 'danger' });
		if (!ok) return;
		try {
			await api('DELETE', `/mailbox/messages/${m.id}`);
			toast('Message deleted');
			close();
			load();
		} catch (e) {
			toast(msg(e), 'fail');
		}
	}

	// Compose and reply.
	let composing = $state(false);
	let sending = $state(false);
	let draft = $state({ from: '', to: '', cc: '', subject: '', text: '', reply_to_id: '' });
	function compose() {
		draft = { from: list?.addresses[0] ?? '', to: '', cc: '', subject: '', text: '', reply_to_id: '' };
		composing = true;
	}
	function reply(m: Mail) {
		const them = m.direction === 'in' ? m.reply_to || m.from.address : (m.to[0]?.address ?? '');
		const quoted = (m.text ?? m.snippet).split('\n').map((l) => '> ' + l).join('\n');
		const when = new Date(m.created_at_ms).toLocaleString();
		draft = {
			from: m.mailbox, to: them, cc: '', reply_to_id: m.id,
			subject: /^re:/i.test(m.subject) ? m.subject : `Re: ${m.subject}`,
			text: `\n\nOn ${when}, ${m.from.name || m.from.address} wrote:\n${quoted}`
		};
		composing = true;
	}
	const split = (s: string) => s.split(/[,;\s]+/).map((x) => x.trim()).filter(Boolean);
	async function send(e: SubmitEvent) {
		e.preventDefault();
		sending = true;
		try {
			await api('POST', '/mailbox/messages', { ...draft, to: split(draft.to), cc: split(draft.cc) });
			toast('Sent', 'success');
			composing = false;
			if (opened) open(opened.id);
			load();
		} catch (err) {
			toast(msg(err), 'fail');
		} finally {
			sending = false;
		}
	}

	// Settings.
	let setupOpen = $state(false);
	let savingSetup = $state(false);
	let setup = $state({ addresses: '', display_name: '', signature: '', webhook_key: '' });
	function editSetup() {
		if (!settings) return;
		setup = { addresses: settings.addresses.join(', '), display_name: settings.display_name, signature: settings.signature, webhook_key: '' };
		setupOpen = true;
	}
	async function saveSetup(e: SubmitEvent) {
		e.preventDefault();
		savingSetup = true;
		try {
			const body: Record<string, unknown> = { addresses: split(setup.addresses), display_name: setup.display_name, signature: setup.signature };
			if (setup.webhook_key.trim()) body.webhook_key = setup.webhook_key.trim();
			settings = await api<Settings>('PUT', '/mailbox/settings', body);
			toast('Mailbox settings saved', 'success');
			setupOpen = false;
			load();
		} catch (err) {
			toast(msg(err), 'fail');
		} finally {
			savingSetup = false;
		}
	}
	const routeExpr = $derived(settings?.addresses.length ? settings.addresses.map((a) => `match_recipient("${a}")`).join(' or ') : 'match_recipient("support@your-domain")');
	function copy(t: string) {
		navigator.clipboard.writeText(t).then(() => toast('Copied'));
	}

	// Received HTML is shown in a sandbox: no scripts, no same-origin access,
	// and no remote images (they track opens).
	function srcdoc(html: string) {
		return `<!doctype html><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src data:; style-src 'unsafe-inline'; font-src data:"><base target="_blank"><style>body{font:14px/1.5 system-ui,sans-serif;margin:0;color:#222;background:#fff;word-wrap:break-word}img{max-width:100%}</style>${html}`;
	}
	function who(a: Addr) {
		return a.name ? `${a.name} <${a.address}>` : a.address;
	}
	function when(ms: number) {
		const d = new Date(ms);
		const today = new Date().toDateString() === d.toDateString();
		return today ? d.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' }) : d.toLocaleDateString(undefined, { month: 'short', day: 'numeric' });
	}
	function size(n: number) {
		return n < 1024 ? `${n} B` : n < 1 << 20 ? `${(n / 1024).toFixed(0)} KB` : `${(n / (1 << 20)).toFixed(1)} MB`;
	}
</script>

<svelte:head><title>Mailbox · Administration</title></svelte:head>

<div class="mb-1 flex flex-wrap items-baseline justify-between gap-2">
	<h2 class="text-section">Mailbox</h2>
	<a class="link text-small" href="/docs/operate/mailbox">How the mailbox works</a>
</div>
<p class="mb-4 max-w-prose text-small text-muted">Email sent to the panel's addresses, such as the support address on your legal pages, and the replies sent from here.</p>

{#if settings && (!settings.addresses.length || !settings.webhook_key_set || !settings.mail_ready)}
	<Notice tone="warn" class="mb-4">
		{#if !settings.mail_ready}Sending is not set up: add the Mailgun key, domain and sender in Panel settings.{:else if !settings.addresses.length}No mailbox address yet.{:else}The Mailgun webhook signing key is not set, so forwarded mail is refused.{/if}
		{#if manage}<button class="link ml-1" onclick={editSetup}>Set up the mailbox</button>{/if}
	</Notice>
{/if}

<div class="mb-4 flex flex-wrap items-center gap-2">
	<nav class="flex flex-1 flex-wrap gap-1" aria-label="Folders">
		{#each folders as f (f.id)}
			<button class="flex items-center gap-2 rounded px-3 py-1.5 text-small {folder === f.id ? 'bg-paper-2 font-medium text-ink' : 'text-muted hover:text-ink'}" aria-current={folder === f.id ? 'page' : undefined} onclick={() => pick(f.id)}>
				<Icon name={f.icon} size={14} />{f.label}
				{#if list?.unread[f.id]}<span class="pill" data-tone="action">{list.unread[f.id]}</span>{/if}
			</button>
		{/each}
	</nav>
	{#if manage}<button class="btn btn-sm btn-quiet" onclick={editSetup}><Icon name="gear" size={14} />Settings</button>{/if}
	<button class="btn btn-sm btn-primary" onclick={compose} disabled={!list?.addresses.length}><Icon name="pencil" size={14} />Write</button>
</div>

<div class="grid gap-4 xl:grid-cols-[minmax(0,22rem)_minmax(0,1fr)]">
	<section class="min-w-0 {openId ? 'hidden xl:block' : ''}" aria-label="Messages">
		<form class="mb-2" onsubmit={(e) => { e.preventDefault(); list = null; load(); }}>
			<input class="field" type="search" placeholder="Search {folders.find((f) => f.id === folder)?.label.toLowerCase()}" bind:value={search} />
		</form>
		{#if error}<Notice tone="fail" live>{error}</Notice>{/if}
		{#if !list && !error}
			<Skeleton rows={6} />
		{:else if list && list.messages.length === 0}
			<EmptyState title={search ? 'Nothing matches' : folder === 'inbox' ? 'No mail yet' : 'Empty'}>
				{folder === 'inbox' && !search ? 'Messages to the mailbox addresses arrive here.' : ''}
			</EmptyState>
		{:else if list}
			<ul class="card divide-y divide-rule-soft overflow-hidden">
				{#each list.messages as m (m.id)}
					<li>
						<button class="block w-full px-3 py-2.5 text-left hover:bg-paper-2 {openId === m.id ? 'bg-paper-2' : ''}" onclick={() => open(m.id)}>
							<span class="flex items-baseline gap-2">
								{#if !m.read}<span class="size-2 shrink-0 rounded-full bg-action" aria-label="Unread"></span>{/if}
								<span class="min-w-0 flex-1 truncate text-small {m.read ? '' : 'font-semibold'}">{m.direction === 'out' ? `To ${m.to[0]?.address ?? ''}` : m.from.name || m.from.address}</span>
								<span class="shrink-0 text-small text-muted tabular-nums">{when(m.created_at_ms)}</span>
							</span>
							<span class="block truncate text-small {m.read ? 'text-muted' : 'text-ink'}">{m.subject || '(no subject)'}</span>
							<span class="block truncate text-small text-muted">{#if m.status === 'failed'}<span class="text-fail">Not sent · </span>{/if}{m.snippet}</span>
						</button>
					</li>
				{/each}
			</ul>
			{#if list.more}<button class="btn btn-sm mt-2 w-full justify-center" disabled={loadingMore} onclick={async () => { loadingMore = true; await load(true); loadingMore = false; }}>Older messages</button>{/if}
		{/if}
	</section>

	<section class="min-w-0 {openId ? '' : 'hidden xl:block'}" aria-label="Message">
		{#if !openId}
			<div class="card grid h-48 place-items-center text-small text-muted">Choose a message to read it.</div>
		{:else if !opened}
			<Skeleton rows={6} />
		{:else}
			<button class="btn btn-sm btn-quiet mb-2 xl:hidden" onclick={close}>Back to {folders.find((f) => f.id === folder)?.label}</button>
			<h3 class="mb-2 text-lg font-semibold break-words">{opened.subject || '(no subject)'}</h3>
			<div class="mb-3 flex flex-wrap items-center gap-2">
				<button class="btn btn-sm btn-primary" onclick={() => reply(thread[thread.length - 1]?.direction === 'in' ? thread[thread.length - 1] : opened!)}><Icon name="reply" size={14} />Reply</button>
				{#if opened.direction === 'in' && opened.folder !== 'archive'}<button class="btn btn-sm" onclick={() => move(opened!, 'archive')}><Icon name="archive" size={14} />Archive</button>{/if}
				{#if opened.direction === 'in' && opened.folder !== 'inbox'}<button class="btn btn-sm" onclick={() => move(opened!, 'inbox')}><Icon name="inbox" size={14} />To Inbox</button>{/if}
				{#if opened.direction === 'in' && opened.folder !== 'spam'}<button class="btn btn-sm btn-quiet" onclick={() => move(opened!, 'spam')}>Spam</button>{/if}
				{#if opened.direction === 'in'}<button class="btn btn-sm btn-quiet" onclick={() => markUnread(opened!)}>Mark unread</button>{/if}
				<button class="btn btn-sm btn-quiet" onclick={() => remove(opened!)} aria-label="Delete message"><Icon name="trash" size={14} /></button>
			</div>
			<ol class="grid gap-3">
				{#each thread as m (m.id)}
					<li class="card p-4 {m.id === opened.id ? 'ring-1 ring-action/40' : ''}">
						<div class="mb-3 flex flex-wrap items-baseline gap-x-3 gap-y-1 text-small">
							<span class="font-medium">{who(m.from)}</span>
							<span class="text-muted">to {m.to.map((a) => a.address).join(', ') || m.mailbox}{#if m.cc.length}, cc {m.cc.map((a) => a.address).join(', ')}{/if}</span>
							<span class="flex-1"></span>
							<span class="text-muted tabular-nums">{new Date(m.created_at_ms).toLocaleString()}</span>
						</div>
						{#if m.status === 'failed'}<Notice tone="fail" class="mb-3">Not sent: {m.failure}</Notice>{/if}
						{#if m.spam}<Notice tone="warn" class="mb-3">Mailgun marked this as spam. Links and images are not loaded.</Notice>{/if}
						{#if m.html && (formatted[m.id] || !m.text?.trim())}
							<iframe title="Message from {m.from.address}" class="w-full rounded border border-rule-soft bg-white" style="height:480px" sandbox="allow-popups allow-popups-to-escape-sandbox" referrerpolicy="no-referrer" srcdoc={srcdoc(m.html)}></iframe>
						{:else}
							<pre class="whitespace-pre-wrap break-words font-sans text-small">{m.text}</pre>
						{/if}
						{#if m.html && m.text?.trim()}
							<button class="link mt-2 text-small" onclick={() => (formatted[m.id] = !formatted[m.id])}>{formatted[m.id] ? 'Show plain text' : 'Show formatted (remote images stay blocked)'}</button>
						{/if}
						{#if m.attachments.length}
							<ul class="mt-3 flex flex-wrap gap-2">
								{#each m.attachments as a (a.id)}
									<li>
										{#if a.kept}
											<a class="btn btn-sm" href="/api/v1/mailbox/messages/{m.id}/attachments/{a.id}" download={a.name}><Icon name="paperclip" size={14} />{a.name} <span class="text-muted">{size(a.size)}</span></a>
										{:else}
											<span class="pill" title="Too large to keep">{a.name} · {size(a.size)} · not kept</span>
										{/if}
									</li>
								{/each}
							</ul>
						{/if}
					</li>
				{/each}
			</ol>
		{/if}
	</section>
</div>

<Dialog bind:open={composing} title={draft.reply_to_id ? 'Reply' : 'New message'} size="lg">
	<form id="mail-form" class="grid gap-3" onsubmit={send}>
		<div class="grid gap-3 sm:grid-cols-2">
			<label class="block"><span class="label">From</span>
				<select class="field" bind:value={draft.from} required>{#each list?.addresses ?? [] as a (a)}<option>{a}</option>{/each}</select>
			</label>
			<label class="block"><span class="label">To</span><input class="field" type="email" required bind:value={draft.to} placeholder="name@example.com" /></label>
		</div>
		<label class="block"><span class="label">Cc (optional)</span><input class="field" bind:value={draft.cc} placeholder="Separate addresses with commas" /></label>
		<label class="block"><span class="label">Subject</span><input class="field" required maxlength="200" bind:value={draft.subject} /></label>
		<label class="block"><span class="label">Message</span><textarea class="field font-sans" rows="12" required bind:value={draft.text}></textarea>
			{#if settings?.signature}<span class="mt-1 block text-small text-muted">Your signature is added below the message.</span>{/if}
		</label>
	</form>
	{#snippet footer()}
		<button class="btn" type="button" onclick={() => (composing = false)}>Cancel</button>
		<button class="btn btn-primary" form="mail-form" disabled={sending}><Icon name="send" size={14} />{sending ? 'Sending…' : 'Send'}</button>
	{/snippet}
</Dialog>

<Dialog bind:open={setupOpen} title="Mailbox settings" description="Mail reaches the panel through a Mailgun route that forwards it here." size="lg">
	<form id="setup-form" class="grid gap-4" onsubmit={saveSetup}>
		<label class="block"><span class="label">Mailbox addresses</span><input class="field" bind:value={setup.addresses} placeholder="support@example.com, billing@example.com" />
			<span class="mt-1 block text-small text-muted">Addresses on your Mailgun receiving domain{settings?.mail_domain ? ` (sending domain: ${settings.mail_domain})` : ''}. Mail to other addresses is refused.</span></label>
		<div class="grid gap-3 sm:grid-cols-2">
			<label class="block"><span class="label">Sender name</span><input class="field" maxlength="100" bind:value={setup.display_name} placeholder="Example Support" /></label>
			<label class="block"><span class="label">Mailgun webhook signing key</span><input class="field" type="password" autocomplete="off" bind:value={setup.webhook_key} placeholder={settings?.webhook_key_set ? 'Saved; enter a new one to replace it' : 'From Mailgun → Webhooks'} /></label>
		</div>
		<label class="block"><span class="label">Signature</span><textarea class="field" rows="3" maxlength="2000" bind:value={setup.signature} placeholder="Example Support · example.com"></textarea></label>
		{#if settings}
			<div class="grid gap-2 rounded border border-rule-soft p-3 text-small">
				<p class="font-medium">In Mailgun → Receiving → Create route</p>
				<p>Expression type <b>Custom</b>, expression:</p>
				<div class="flex items-center gap-2"><code class="min-w-0 flex-1 truncate">{routeExpr}</code><button type="button" class="btn btn-sm btn-quiet" onclick={() => copy(routeExpr)} aria-label="Copy the expression"><Icon name="copy" size={14} /></button></div>
				<p>Action <b>Forward</b> to:</p>
				<div class="flex items-center gap-2"><code class="min-w-0 flex-1 truncate">{settings.inbound_url}</code><button type="button" class="btn btn-sm btn-quiet" onclick={() => copy(settings!.inbound_url)} aria-label="Copy the address"><Icon name="copy" size={14} /></button></div>
				<p class="text-muted">Optional: add a second action, <b>Store</b> without a notify URL, so Mailgun also keeps a copy for 3 days.</p>
			</div>
		{/if}
	</form>
	{#snippet footer()}
		<button class="btn" type="button" onclick={() => (setupOpen = false)}>Cancel</button>
		<button class="btn btn-primary" form="setup-form" disabled={savingSetup}>Save</button>
	{/snippet}
</Dialog>
